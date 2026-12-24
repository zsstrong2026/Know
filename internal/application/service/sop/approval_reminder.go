// approval_reminder.go 是审批中心的微信提醒兜底巡检。
//
// 审批中心本身只做只读聚合，不产生通知；事件驱动的推送已经覆盖 SOP 审批节点、
// 自动化待审批与智能体挂起。本巡检负责兜底：周期性扫描三类待办，只要某个待办的
// 对应文案还没有成功推送记录（im_push_log.sent），就补发一条审批微信推送。
//
// 去重口径：
//   - 先按（租户 + 用户 + 来源 + 文案）查推送审计，已成功发过则永久跳过，避免每轮
//     巡检反复提醒同一个待办；
//   - 事件推送与巡检必须使用同一份文案（approvalnotice 包），否则文案摘要不同会重复。
package sop

import (
	"context"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/approvalnotice"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/notificationprefs"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// ApprovalReminderPusher 是按平台用户 id 推送审批类 IM 消息的窄接口（真实实现 = im.PushService）。
type ApprovalReminderPusher interface {
	PushApprovalToUser(ctx context.Context, tenantID uint64, userID, text string, ref types.PushRef) error
}

// ApprovalSentChecker 查询某审批推送是否已经成功发过（真实实现 = repository.PushLogRepository）。
type ApprovalSentChecker interface {
	HasSentApproval(ctx context.Context, tenantID uint64, ownerID, sourceType, sourceID, text string) (bool, error)
}

// ApprovalReminderDeps 是巡检所需的全部依赖。
type ApprovalReminderDeps struct {
	DB     *gorm.DB
	Pusher ApprovalReminderPusher
	Sent   ApprovalSentChecker
	// Items 用于给 system 创建者（SOP 任务/定时派发）回落事项归属人；可 nil。
	Items interfaces.SopItemRepository
}

// ApprovalReminderService 周期性扫描审批中心待办并补发微信提醒。
type ApprovalReminderService struct {
	d ApprovalReminderDeps
}

// NewApprovalReminderService 构造巡检服务。
func NewApprovalReminderService(d ApprovalReminderDeps) *ApprovalReminderService {
	return &ApprovalReminderService{d: d}
}

// RunOnce 执行一轮全租户审批待办扫描。单类查询失败只记日志，不阻断其它类。
func (s *ApprovalReminderService) RunOnce(ctx context.Context, now time.Time) error {
	if s == nil || s.d.DB == nil || s.d.Pusher == nil {
		return nil
	}
	s.scanSOPPending(ctx)
	s.scanAgentPrompts(ctx, now)
	s.scanAutomationPending(ctx)
	return nil
}

// scanSOPPending 扫描等待人工处理的 SOP 节点（waiting_approval / pending_input）。
func (s *ApprovalReminderService) scanSOPPending(ctx context.Context) {
	var runs []types.SopRun
	if err := s.d.DB.WithContext(ctx).
		Where("status = ?", types.SopRunWaiting).
		Order("updated_at ASC").Limit(200).Find(&runs).Error; err != nil {
		logger.Warnf(ctx, "[sop-approval-reminder] 读取等待运行失败：%v", err)
		return
	}
	for i := range runs {
		run := &runs[i]
		var nrs []types.SopNodeRun
		if err := s.d.DB.WithContext(ctx).
			Where("run_id = ? AND status IN ?", run.ID,
				[]string{types.SopNodeWaitingApproval, types.SopNodePendingInput}).
			Find(&nrs).Error; err != nil {
			logger.Warnf(ctx, "[sop-approval-reminder] 运行 %s 读取等待节点失败：%v", run.ID, err)
			continue
		}
		for j := range nrs {
			title := sopNodeTitle(run, nrs[j].NodeID)
			// 同一运行同一时刻的待审批文案按节点标题生成；不同标题文案不同，可据此区分阶段。
			text := approvalnotice.SOPApprovalText(title, run.ID)
			ref := types.PushRef{SourceType: "sop_run", SourceID: run.ID}
			for _, userID := range s.sopRecipients(ctx, run, nrs[j].NodeID) {
				s.notifySOPApproval(ctx, run, userID, title, text, ref)
			}
		}
	}
}

// sopRecipients 与引擎提醒口径一致：优先指定审批人，未配置时退回运行创建者；
// 创建者是 system（SOP 任务/定时派发）时回落事项归属人，避免提醒无人可发。
func (s *ApprovalReminderService) sopRecipients(ctx context.Context, run *types.SopRun, nodeID string) []string {
	var configured []string
	for i := range run.WorkflowSnapshot.Nodes {
		n := &run.WorkflowSnapshot.Nodes[i]
		if n.ID == nodeID {
			configured = n.ApproverUserIDs
			break
		}
	}
	raw := append([]string{}, configured...)
	if len(raw) == 0 {
		if owner := RunOwnerUserID(ctx, s.d.Items, run); owner != "" {
			raw = append(raw, owner)
		}
	}
	return compactReminderUserIDs(raw)
}

// compactReminderUserIDs 去空白、去重并保持顺序。
func compactReminderUserIDs(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" || id == "system" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// scanAgentPrompts 扫描未闭合的智能体挂起提示；自动化与 SOP 内部提示由各自事件推送覆盖。
func (s *ApprovalReminderService) scanAgentPrompts(ctx context.Context, now time.Time) {
	var prompts []types.AgentPrompt
	if err := s.d.DB.WithContext(ctx).
		Where("status IN ?", []string{types.AgentPromptPending, types.AgentPromptSuspended}).
		Where("(expires_at IS NULL OR expires_at > ?)", now).
		Order("created_at ASC").Limit(200).Find(&prompts).Error; err != nil {
		logger.Warnf(ctx, "[sop-approval-reminder] 读取智能体提示失败：%v", err)
		return
	}
	if len(prompts) == 0 {
		return
	}
	sessionIDs := make([]string, 0, len(prompts))
	for i := range prompts {
		if id := strings.TrimSpace(prompts[i].SessionID); id != "" {
			sessionIDs = append(sessionIDs, id)
		}
	}
	type sessionRow struct {
		ID          string `gorm:"column:id"`
		Kind        string `gorm:"column:kind"`
		Description string `gorm:"column:description"`
	}
	sessions := map[string]sessionRow{}
	if len(sessionIDs) > 0 {
		var rows []types.Session
		if err := s.d.DB.WithContext(ctx).
			Select("id, kind, description").
			Where("id IN ?", sessionIDs).Find(&rows).Error; err == nil {
			for _, row := range rows {
				sessions[row.ID] = sessionRow{
					ID: row.ID, Kind: row.Kind, Description: row.Description,
				}
			}
		} else {
			logger.Warnf(ctx, "[sop-approval-reminder] 读取会话类型失败：%v", err)
		}
	}
	for i := range prompts {
		p := &prompts[i]
		if row, ok := sessions[p.SessionID]; ok {
			if row.Kind == types.SessionKindAutomation ||
				strings.HasPrefix(strings.TrimSpace(row.Description), strings.TrimSpace(types.SOPSessionMarker)) {
				continue
			}
		}
		userID := approvalnotice.UserIDFromPrompt(p.UserID)
		if userID == "" {
			continue
		}
		text := approvalnotice.AgentPromptApprovalText(p)
		ref := types.PushRef{SourceType: "agent_prompt", SourceID: p.ID}
		s.pushIfUnsent(ctx, p.TenantID, userID, text, ref)
	}
}

// scanAutomationPending 扫描自动化待审批运行。
func (s *ApprovalReminderService) scanAutomationPending(ctx context.Context) {
	type row struct {
		RunID        string `gorm:"column:run_id"`
		AutomationID string `gorm:"column:automation_id"`
		TenantID     uint64 `gorm:"column:tenant_id"`
		OwnerUserID  string `gorm:"column:owner_user_id"`
		Name         string `gorm:"column:name"`
	}
	var rows []row
	if err := s.d.DB.WithContext(ctx).Table("automation_runs AS r").
		Select("r.id AS run_id, r.automation_id, r.tenant_id, a.owner_user_id, a.name").
		Joins("JOIN automations AS a ON a.id = r.automation_id").
		Where("r.status = ? AND r.cancel_requested = ? AND a.deleted_at IS NULL",
			types.AutomationRunAwaitingApproval, false).
		Order("r.created_at ASC").Limit(200).Scan(&rows).Error; err != nil {
		logger.Warnf(ctx, "[sop-approval-reminder] 读取自动化待审批失败：%v", err)
		return
	}
	prefs := notificationprefs.New(s.d.DB)
	for _, r := range rows {
		// 自动化待审批分类被关闭：微信与站内都不再提醒。
		if !prefs.Enabled(ctx, r.TenantID, r.OwnerUserID, types.NotificationCategoryAutomationApproval) {
			continue
		}
		text := approvalnotice.AutomationApprovalText(r.Name, r.AutomationID, r.RunID)
		ref := types.PushRef{SourceType: "automation_run", SourceID: r.RunID}
		s.pushIfUnsent(ctx, r.TenantID, r.OwnerUserID, text, ref)
	}
}

// notifySOPApproval 落站内审批通知并补发微信提醒；分类开关关闭时两者都不做。
// 站内通知与微信推送各自幂等：站内按 (来源, 文案) 去重，微信按推送审计去重。
func (s *ApprovalReminderService) notifySOPApproval(
	ctx context.Context, run *types.SopRun, userID, title, text string, ref types.PushRef,
) {
	userID = strings.TrimSpace(userID)
	if userID == "" || userID == "system" {
		return
	}
	prefs := notificationprefs.New(s.d.DB)
	if !prefs.Enabled(ctx, run.TenantID, userID, types.NotificationCategorySOPApproval) {
		return
	}
	prefs.NotifyOnce(ctx, &types.Notification{
		TenantID: run.TenantID, UserID: userID,
		Kind:       types.NotificationSOPAwaitingApproval,
		Title:      "SOP 待审批：" + strings.TrimSpace(title),
		Body:       text,
		Link:       "/platform/sop/approvals",
		SourceType: ref.SourceType, SourceID: ref.SourceID,
	})
	s.pushIfUnsent(ctx, run.TenantID, userID, text, ref)
}

// pushIfUnsent 先确认对应审批文案尚未成功推送过，再补发；查询/推送失败只记日志。
func (s *ApprovalReminderService) pushIfUnsent(
	ctx context.Context, tenantID uint64, userID, text string, ref types.PushRef,
) {
	userID = strings.TrimSpace(userID)
	if userID == "" || userID == "system" {
		return
	}
	if s.d.Sent != nil {
		sent, err := s.d.Sent.HasSentApproval(ctx, tenantID, userID, ref.SourceType, ref.SourceID, text)
		if err != nil {
			logger.Warnf(ctx, "[sop-approval-reminder] 查询推送审计失败：tenant=%d user=%s err=%v",
				tenantID, userID, err)
		} else if sent {
			return
		}
	}
	if err := s.d.Pusher.PushApprovalToUser(ctx, tenantID, userID, text, ref); err != nil {
		logger.Warnf(ctx, "[sop-approval-reminder] 补发审批微信提醒失败：tenant=%d user=%s source=%s/%s err=%v",
			tenantID, userID, ref.SourceType, ref.SourceID, err)
	}
}
