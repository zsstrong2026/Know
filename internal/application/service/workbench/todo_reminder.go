// 待办到期提醒调度（子项目 B / Task 6）：扫描到期镜像，向绑定主人的 IM 推一条提醒。
//
// 设计口径：
//   - 只做「取数 → 过滤 → 认领 → 推送 → （失败则归还）」，不解析 Y.Doc、不查表格；
//     镜像本身就是前端算好的纯字段。
//   - 逐行失败不中止整批：一条推不出去不该拖累后面 49 条。
//   - 先按行原子认领（ClaimReminder，CAS reminders_sent），赢了才推：多副本同时扫到
//     同一行时只有一份会推出去。推送失败（含 token 过期）用 ReleaseReminder 把名额
//     还回去，下一轮还能重试；成功不用再 Bump，认领本身已经计数。
package workbench

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/im"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const (
	// todoReminderBatch 是单轮最多处理的镜像条数。分批而不是全量：一轮推送量
	// 受平台频控限制，宁可 5 分钟后再取下一批，也不要把长连接压满。
	todoReminderBatch = 50
	// todoReminderMaxTitleRunes 限制标题进正文的长度，避免一条超长待办把消息
	// 撑到平台侧截断（截断点不可控，不如自己截）。
	todoReminderMaxTitleRunes = 100
	// todoReminderNoDue 用于截止日期缺失时的正文占位。
	todoReminderNoDue = "未设截止"
)

// 不需要提醒的镜像状态。DueMirrors 已在 SQL 层排除这些终态（防批次饥饿），
// 这里的二次过滤是保险：大小写/拼写漂移的脏数据仍会被挡住。
var todoReminderSkipStatuses = map[string]struct{}{
	"done":      {},
	"cancelled": {},
	"canceled":  {},
}

// TodoPusher 是提醒调度需要的推送能力面：只发一类「用户显式设置的提醒」，
// 让测试不必构造完整的 *im.PushService；免打扰与每日预算由推送实现负责。
type TodoPusher interface {
	PushReminder(ctx context.Context, tenantID uint64, platform, imUserID, text string) error
	// PushReminderWithRef 是带来源引用的版本，审计页据此回溯到具体镜像行。
	PushReminderWithRef(ctx context.Context, tenantID uint64, platform, imUserID, text string, ref types.PushRef) error
}

// TodoNotifications 是站内兜底与通知偏好所需的窄接口
// （真实实现 = notificationprefs.Service）。
type TodoNotifications interface {
	Enabled(ctx context.Context, tenantID uint64, userID string, category types.NotificationCategory) bool
	NotifyOnce(ctx context.Context, n *types.Notification)
}

// TodoReminderDeps 是一次提醒调度需要的全部依赖。
type TodoReminderDeps struct {
	Todo     interfaces.WorkbenchTodoRepository
	Bindings interfaces.IMBindingRepository
	Pusher   TodoPusher
	// Notifications 可选：未注入时保持旧行为（没有绑定就跳过，不落站内）。
	Notifications TodoNotifications
}

// RunTodoReminders 扫描一批到期镜像并推送提醒。
//
// 返回 nil 覆盖所有「单行失败」情形：未装配依赖、取数失败之外的逐行问题都只记日志。
// 取数失败会返回错误——那是整批拿不到，调用方需要知道本轮没跑。
func (s *AIService) RunTodoReminders(ctx context.Context, now time.Time) error {
	if s == nil || s.todoReminders == nil {
		return nil
	}
	deps := s.todoReminders
	if deps.Todo == nil || deps.Bindings == nil || deps.Pusher == nil {
		// 依赖不全时按「功能未启用」处理，不自造错误。
		return nil
	}

	rows, err := deps.Todo.DueMirrors(ctx, now, todoReminderBatch)
	if err != nil {
		return fmt.Errorf("list due workbench mirrors: %w", err)
	}
	if len(rows) == 0 {
		return nil
	}

	pushed := 0
	for _, row := range rows {
		if row == nil {
			continue
		}
		// 已办/已取消的行不该再打扰。DueMirrors 已在 SQL 里排除终态，这里再挡一次
		// （大小写/拼写漂移的脏数据，以及绕过 DueMirrors 的实现）。
		if _, skip := todoReminderSkipStatuses[strings.ToLower(strings.TrimSpace(row.Status))]; skip {
			continue
		}
		// 没有提醒时间的行是脏数据：推它等于立刻骚扰。
		if row.RemindAt.IsZero() {
			continue
		}
		// 用户关闭了待办提醒：仍认领名额（让这条到期行退出队列，避免占住批量窗口），
		// 但不落站内通知、也不发微信。
		enabled := deps.Notifications == nil ||
			deps.Notifications.Enabled(ctx, row.TenantID, row.OwnerID, types.NotificationCategoryTodoReminder)
		// 个人微信绑定只决定是否额外发一条微信；没有绑定时仍由站内通知兜底。
		binding, err := deps.Bindings.FindActiveBindingByUser(ctx, row.TenantID, row.OwnerID)
		if err != nil {
			logger.Warnf(ctx, "workbench todo reminder: lookup binding failed: tenant=%d owner=%s mirror=%s err=%v",
				row.TenantID, row.OwnerID, row.ID, err)
			binding = nil
		}
		hasInbox := binding != nil &&
			strings.TrimSpace(binding.Platform) != "" && strings.TrimSpace(binding.IMUserID) != ""
		// 兼容未接线站内兜底的部署形态：没有绑定且没有站内通道时保持旧行为（跳过、不认领）。
		if !hasInbox && deps.Notifications == nil {
			continue
		}

		text := todoReminderText(row.Title, row.DueDate)
		// 先认领再推：CAS 抢到名额的副本才推送，其余副本直接跳过这一行。
		won, err := deps.Todo.ClaimReminder(ctx, row.ID, row.RemindersSent)
		if err != nil {
			logger.Warnf(ctx, "workbench todo reminder: claim failed: tenant=%d mirror=%s err=%v",
				row.TenantID, row.ID, err)
			continue
		}
		if !won {
			// 别的副本已经认领（或计数已变）：不重复推。
			continue
		}
		if !enabled {
			// 用户关闭了待办提醒：本轮静默消费掉这次提醒，不落库也不推送。
			continue
		}
		if deps.Notifications != nil {
			deps.Notifications.NotifyOnce(ctx, &types.Notification{
				TenantID: row.TenantID, UserID: row.OwnerID,
				Kind: types.NotificationTodoReminder, Title: "待办提醒", Body: text,
				Link: "/platform/assistant/overview", SourceType: "todo_mirror", SourceID: row.ID,
			})
		}
		if !hasInbox {
			// 没有个人微信绑定：站内已兜底，认领名额保留，不再每轮重推。
			continue
		}
		ref := types.PushRef{SourceType: "todo_mirror", SourceID: row.ID}
		if pushErr := deps.Pusher.PushReminderWithRef(ctx, row.TenantID, binding.Platform, binding.IMUserID, text, ref); pushErr != nil {
			// 推失败就把名额还回去：这一轮不计数，下一轮还能重试。
			if relErr := deps.Todo.ReleaseReminder(ctx, row.ID); relErr != nil {
				logger.Warnf(ctx, "workbench todo reminder: release failed: tenant=%d mirror=%s err=%v",
					row.TenantID, row.ID, relErr)
			}
			switch {
			case errors.Is(pushErr, im.ErrPushQuietHours):
				// 免打扰时段不打扰用户，等窗口结束后由下一轮补发。
				logger.Infof(ctx, "workbench todo reminder: quiet hours, defer to next round: tenant=%d mirror=%s",
					row.TenantID, row.ID)
			case errors.Is(pushErr, im.ErrPushDailyLimit):
				// 当日预算用尽：仍然归还名额，次日预算重置后还能补发。
				logger.Warnf(ctx, "workbench todo reminder: daily push budget exhausted: tenant=%d mirror=%s",
					row.TenantID, row.ID)
			case isTodoReminderTokenExpired(pushErr):
				logger.Warnf(ctx, "workbench todo reminder: bot token expired, release slot: tenant=%d mirror=%s err=%v",
					row.TenantID, row.ID, pushErr)
			default:
				logger.Warnf(ctx, "workbench todo reminder: push failed: tenant=%d mirror=%s err=%v",
					row.TenantID, row.ID, pushErr)
			}
			continue
		}
		// 认领时已经计数，成功路径不再 Bump。
		pushed++
	}

	// 只记规模，不记标题与正文（日志口径同 §11.9）。
	logger.Infof(ctx, "workbench todo reminder: due=%d pushed=%d", len(rows), pushed)
	return nil
}

// todoReminderText 拼提醒正文。截止日期是前端算好的短字符串，空值给占位文案
// 而不是留一个空括号。
func todoReminderText(title, due string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "未命名待办"
	}
	title = clipRunes(title, todoReminderMaxTitleRunes)
	due = strings.TrimSpace(due)
	if due == "" {
		due = todoReminderNoDue
	}
	return fmt.Sprintf("⏰ 待办提醒：%s（截止 %s）", title, due)
}

// isTodoReminderTokenExpired 认出「凭据死了」这一类推送错误。判定口径与
// im.PushService 折叠 ErrWeChatTokenExpired 的条件保持一致，并额外接受原样透出的
// 平台报文（-14 / session timeout），这样换成别的推送实现也不用改这里。
func isTodoReminderTokenExpired(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, im.ErrWeChatTokenExpired) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "session timeout") || strings.Contains(msg, "-14")
}
