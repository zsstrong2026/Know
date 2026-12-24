// item_schedule.go 是事项级定时调度：把「已闭环的 SOP 样板」按频率自动重复执行。
//
// 与项目级批量触发（trigger.go）互斥的两套语义，别混：
//   - 准入：事项已完成/已关闭（闭环样板）+ 最近一次主线运行成功（主线=非定时触发的轮次）；
//   - 派发：trigger_kind = item_schedule；成功/失败计数按「加入定时后的全部轮次」记（含手动）；
//   - 重叠：上一轮还在 queued/running/waiting/paused 时只跳过本次，不排补跑；
//   - 止损：连续失败 3 次自动暂停并发通知，人工恢复后计数清零；
//   - 解耦：定时运行不推进事项状态机，事项闭环不是暂停条件（闭环恰恰是准入前提）；
//     反过来，事项被重开回 todo 时自动暂停定时，原因记为 reopen。
//
// 两阶段挂载：加入清单（schedule_status=unconfigured）→ 配频率（enabled）。
// 未加入的事项 schedule_status 为空串，走原有单次执行路径，行为完全不变。
package sop

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// systemTriggerUser 定时派发在事项没有可用归属人时写进 run.CreatedBy 的系统占位账号。
// 正常情况优先写事项归属人（定时负责人 → 负责人 → 创建者），这样运行会出现在
// Myra 记录页的「运行」分类，审批/终态通知也能找到真实收件人。
const systemTriggerUser = "system"

// 事项定时的业务错误（handler 按其映射 HTTP 状态码）。
var (
	// ErrSopScheduleItemNotFound 事项不存在或不属于当前租户。
	ErrSopScheduleItemNotFound = errors.New("事项不存在或无权访问")
	// ErrSopScheduleNotEligible 最近一次主线运行没跑通，不能加进定时清单。
	ErrSopScheduleNotEligible = errors.New("该事项最近一次执行未成功，暂不能加入定时")
	// ErrSopScheduleNotClosed 事项还没闭环（未完成/未关闭），不能作为定时样板。
	ErrSopScheduleNotClosed = errors.New("请先将事项完成并闭环，再加入定时")
	// ErrSopScheduleNoTemplate 没有关联模板，自动运行无从发起。
	ErrSopScheduleNoTemplate = errors.New("该事项未关联 SOP 模板，不能加入定时")
	// ErrSopScheduleAlreadyJoined 已在定时清单中（含待配置态）。
	ErrSopScheduleAlreadyJoined = errors.New("该事项已在定时清单中")
	// ErrSopScheduleNotJoined 不在定时清单中，频率配置无从落库。
	ErrSopScheduleNotJoined = errors.New("该事项不在定时清单中")
	// ErrSopScheduleCancelled 事项已取消，不能再启用定时。
	ErrSopScheduleCancelled = errors.New("事项已取消，不能启用定时")
	// ErrSopScheduleNoConfig 启用前必须先给频率。
	ErrSopScheduleNoConfig = errors.New("请先配置运行频率")
)

// SopScheduleNotifier 定时事项的系统通知（连败止损、派发失败等）。
//
// 与引擎的 Notify 不同：收件人必须由调用方给出——定时运行的 CreatedBy 是 system，
// 反查运行创建者只会找到「system」这个不存在的用户，通知会被直接丢弃。
type SopScheduleNotifier func(
	ctx context.Context, tenantID uint64, userID, itemID, title, body string)

// ItemScheduleDeps 事项调度器的外部依赖。
type ItemScheduleDeps struct {
	Items     interfaces.SopItemRepository
	Projects  interfaces.SopProjectRepository
	Runs      interfaces.SopRunRepository
	RunSvc    *RunService
	Templates interfaces.SopTemplateRepository
	// Notify 可空：为空时只记日志，不影响暂停动作落地。
	Notify SopScheduleNotifier
}

// ItemScheduleService 事项级定时的读写与派发。
type ItemScheduleService struct {
	d ItemScheduleDeps
}

// NewItemScheduleService 构造事项调度服务。
func NewItemScheduleService(d ItemScheduleDeps) *ItemScheduleService {
	return &ItemScheduleService{d: d}
}

// Join 把事项加进定时清单（第一阶段：待配置）。
//
// 准入两条：a) 事项已闭环（done/closed）——只有验收通过的成果才适合作为样板重复产出；
// b) 最近一次主线运行成功——避免拿跑不通的定义去挂频率，天天产出失败轮次。
func (s *ItemScheduleService) Join(
	ctx context.Context, tenantID uint64, itemID, owner string,
) (*types.SopItem, error) {
	it, err := s.mustGet(ctx, tenantID, itemID)
	if err != nil {
		return nil, err
	}
	if it.ScheduleStatus != "" {
		return nil, ErrSopScheduleAlreadyJoined
	}
	if strings.TrimSpace(s.templateFor(ctx, it)) == "" {
		return nil, ErrSopScheduleNoTemplate
	}
	if types.IsSopItemScheduleBlocked(it.Status) {
		return nil, ErrSopScheduleCancelled
	}
	if !types.IsSopItemScheduleReady(it.Status) {
		return nil, ErrSopScheduleNotClosed
	}
	status, hasRun, err := s.latestMainRunStatus(ctx, tenantID, itemID)
	if err != nil {
		return nil, err
	}
	if !hasRun || status != types.SopRunSucceeded {
		return nil, ErrSopScheduleNotEligible
	}
	now := time.Now()
	it.ScheduleStatus = types.SopItemScheduleUnconfigured
	it.ScheduleAddedAt = &now
	it.ScheduleOwner = firstNonEmptyStr(strings.TrimSpace(owner), it.Owner)
	it.ScheduleTimezone = "Asia/Shanghai"
	if err := s.d.Items.UpdateSchedule(ctx, it); err != nil {
		return nil, err
	}
	return it, nil
}

// Leave 把事项移出定时清单：只清空调度列，事项本体与运行历史都不动。
func (s *ItemScheduleService) Leave(ctx context.Context, tenantID uint64, itemID string) (*types.SopItem, error) {
	it, err := s.mustGet(ctx, tenantID, itemID)
	if err != nil {
		return nil, err
	}
	if it.ScheduleStatus == "" {
		return nil, ErrSopScheduleNotJoined
	}
	clearItemSchedule(it)
	if err := s.d.Items.UpdateSchedule(ctx, it); err != nil {
		return nil, err
	}
	return it, nil
}

// Configure 配置频率并启用（第二阶段）：校验 → 落库 → 算出下次运行时刻。
//
// 人工改过频率就把止损计数清零：连败是「这套配置」的账，换了配置不该继续背着。
func (s *ItemScheduleService) Configure(
	ctx context.Context, tenantID uint64, itemID string, spec types.SopItemScheduleSpec,
) (*types.SopItem, error) {
	it, err := s.mustGet(ctx, tenantID, itemID)
	if err != nil {
		return nil, err
	}
	if it.ScheduleStatus == "" {
		return nil, ErrSopScheduleNotJoined
	}
	if types.IsSopItemScheduleBlocked(it.Status) {
		return nil, ErrSopScheduleCancelled
	}
	spec.Normalize()
	now := time.Now()
	if err := types.ValidateSopItemScheduleSpec(&spec, now); err != nil {
		return nil, err
	}
	next, err := NextItemScheduleRun(&spec, now)
	if err != nil {
		return nil, err
	}
	it.ScheduleMode = spec.Mode
	it.ScheduleIntervalKey = spec.IntervalKey
	it.ScheduleCron = spec.Cron
	it.ScheduleTimezone = spec.Timezone
	it.ScheduleOnceAt = spec.OnceAt
	it.ScheduleNextRunAt = next
	it.ScheduleConsecutiveFails = 0
	// 配好频率即视为恢复：清掉上一次的暂停原因，避免旧原因一直挂在列表上。
	it.SchedulePauseReason = ""
	it.ScheduleStatus = types.SopItemScheduleEnabled
	if o := strings.TrimSpace(spec.Owner); o != "" {
		it.ScheduleOwner = o
	}
	if err := s.d.Items.UpdateSchedule(ctx, it); err != nil {
		return nil, err
	}
	return it, nil
}

// SetEnabled 暂停/恢复定时；恢复时按当前时刻重算下次运行，不补跑暂停期间的槽。
func (s *ItemScheduleService) SetEnabled(
	ctx context.Context, tenantID uint64, itemID string, enabled bool,
) (*types.SopItem, error) {
	it, err := s.mustGet(ctx, tenantID, itemID)
	if err != nil {
		return nil, err
	}
	if it.ScheduleStatus == "" {
		return nil, ErrSopScheduleNotJoined
	}
	if !enabled {
		it.ScheduleStatus = types.SopItemSchedulePaused
		it.ScheduleNextRunAt = nil
		it.SchedulePauseReason = types.SopItemSchedulePauseManual
		if err := s.d.Items.UpdateSchedule(ctx, it); err != nil {
			return nil, err
		}
		return it, nil
	}
	if types.IsSopItemScheduleBlocked(it.Status) {
		return nil, ErrSopScheduleCancelled
	}
	if it.ScheduleMode == "" {
		return nil, ErrSopScheduleNoConfig
	}
	spec := specFromItem(it)
	next, err := NextItemScheduleRun(spec, time.Now())
	if err != nil {
		return nil, err
	}
	it.ScheduleStatus = types.SopItemScheduleEnabled
	it.ScheduleNextRunAt = next
	it.ScheduleConsecutiveFails = 0
	it.SchedulePauseReason = ""
	if err := s.d.Items.UpdateSchedule(ctx, it); err != nil {
		return nil, err
	}
	return it, nil
}

// RecordRunResult 在运行收口后维护成功次数与连败止损。
//
// 口径：加入定时清单之后的所有轮次都算（含手动立即运行、API 触发）——它们都是这套
// 节奏的产出；加入前的历史轮次属于事项主线，不计入定时节奏的账。
func (s *ItemScheduleService) RecordRunResult(ctx context.Context, run *types.SopRun) {
	if run == nil || run.ItemID == "" {
		return
	}
	it, err := s.d.Items.GetByID(ctx, run.TenantID, run.ItemID)
	if err != nil || it == nil || it.ScheduleStatus == "" {
		return
	}
	// 起点是 schedule_added_at：加入之前跑过的轮次不记账。
	if it.ScheduleAddedAt != nil && run.CreatedAt.Before(*it.ScheduleAddedAt) {
		return
	}
	now := time.Now()
	if run.Status == types.SopRunSucceeded {
		it.ScheduleSuccessCount++
		it.ScheduleConsecutiveFails = 0
	} else if run.Status == types.SopRunFailed {
		it.ScheduleConsecutiveFails++
	}
	// 运行跨过了下一个槽（跑得比频率还久）：从收口时刻重算，绝不按漏掉的槽补跑。
	if it.ScheduleStatus == types.SopItemScheduleEnabled && it.ScheduleMode != "" {
		spec := specFromItem(it)
		if next, err := NextItemScheduleRun(spec, now); err == nil {
			if it.ScheduleNextRunAt == nil || !it.ScheduleNextRunAt.After(now) {
				it.ScheduleNextRunAt = next
			}
		}
	}
	paused := false
	if run.Status == types.SopRunFailed && it.ScheduleConsecutiveFails >= types.SopItemScheduleFailLimit {
		it.ScheduleStatus = types.SopItemSchedulePaused
		it.ScheduleNextRunAt = nil
		it.SchedulePauseReason = types.SopItemSchedulePauseFails
		paused = true
	}
	if err := s.d.Items.UpdateSchedule(ctx, it); err != nil {
		log.Printf("[sop-item-schedule] 事项 %s 回写调度统计失败：%v", it.ID, err)
		return
	}
	if paused {
		s.notify(ctx, it, "定时已自动暂停",
			fmt.Sprintf("事项「%s」连续 %d 次自动运行失败，定时已暂停，请排查后手动恢复。",
				it.Title, it.ScheduleConsecutiveFails))
	}
}

// Tick 跑一轮：为到点的事项派发运行；单条失败不影响其它事项。
//
// 注意不要在这里加「事项闭环就暂停」：闭环是加入定时的前提，不是停止条件。
func (s *ItemScheduleService) Tick(ctx context.Context) {
	if s.d.Items == nil {
		return
	}
	list, err := s.d.Items.ListScheduleItems(ctx)
	if err != nil {
		log.Printf("[sop-item-schedule] 读取定时清单失败：%v", err)
		return
	}
	now := time.Now()
	for i := range list {
		it := &list[i]
		if it.ScheduleStatus != types.SopItemScheduleEnabled {
			continue
		}
		if it.ScheduleNextRunAt == nil {
			// 补算：老数据或恢复后没写 next，先算出来，下一轮再派发。
			next, err := NextItemScheduleRun(specFromItem(it), now)
			if err != nil {
				log.Printf("[sop-item-schedule] 事项 %s 计算下次运行失败：%v", it.ID, err)
				continue
			}
			it.ScheduleNextRunAt = next
			s.saveSchedule(ctx, it)
			continue
		}
		if it.ScheduleNextRunAt.After(now) {
			continue
		}
		s.dispatch(ctx, it, now)
	}
}

// templateFor 按模板方式解析定时运行使用的模板：
// custom 用事项模板；default 回落项目默认模板；none（手动事项）不可加入定时/派发。
func (s *ItemScheduleService) templateFor(ctx context.Context, it *types.SopItem) string {
	if it == nil {
		return ""
	}
	mode := types.NormalizeSopTemplateMode(it.TemplateMode, it.TemplateID)
	switch mode {
	case types.SopTemplateModeNone:
		return ""
	case types.SopTemplateModeCustom:
		return strings.TrimSpace(it.TemplateID)
	case types.SopTemplateModeDefault:
		if s.d.Projects != nil {
			if proj, err := s.d.Projects.GetByID(ctx, it.TenantID, it.ProjectID); err == nil && proj != nil {
				return strings.TrimSpace(proj.DefaultTemplateID)
			}
		}
		return ""
	}
	return ""
}

// dispatch 为一条到期事项发起运行；重叠、失败都在这里落地，不向外抛错。
func (s *ItemScheduleService) dispatch(ctx context.Context, it *types.SopItem, now time.Time) {
	next, err := NextItemScheduleRun(specFromItem(it), now)
	if err != nil {
		log.Printf("[sop-item-schedule] 事项 %s 计算下次运行失败：%v", it.ID, err)
		return
	}
	// once 模式到点即一次性结束：先置暂停再派发，避免运行期间被下一轮 tick 重复派发。
	onceMode := it.ScheduleMode == types.SopScheduleModeOnce
	active, err := s.d.Runs.CountActiveRunsByItem(ctx, it.TenantID, it.ID)
	if err != nil {
		log.Printf("[sop-item-schedule] 事项 %s 查询在途运行失败：%v", it.ID, err)
		return
	}
	if active > 0 {
		// 重叠只跳过本次：把 next 推到下一个槽，不排队补跑。
		it.ScheduleNextRunAt = next
		if onceMode {
			it.ScheduleStatus = types.SopItemSchedulePaused
			it.ScheduleNextRunAt = nil
			it.SchedulePauseReason = types.SopItemSchedulePauseOnce
		}
		markSkip(it, now, types.SopItemScheduleSkipOverlap)
		s.saveSchedule(ctx, it)
		return
	}
	if _, err := s.d.RunSvc.Create(ctx, it.TenantID, firstNonEmptyStr(itemScheduleOwnerUser(it), systemTriggerUser), CreateRunInput{
		TemplateID:   s.templateFor(ctx, it),
		ItemID:       it.ID,
		TriggerKind:  types.SopRunTriggerItemSchedule,
		TriggerRefID: it.ID,
		// 定时轮次不受事项终态约束：闭环正是定时生效的前提，运行不推进事项状态。
		FromSchedule: true,
	}); err != nil {
		// 竞态窗口：上一轮刚过重叠检查、还没落库统计时人工又拉起一轮。
		// 与「重叠」同义，推到下一槽即可，别把定时停掉。
		if errors.Is(err, ErrSopItemRunInFlight) {
			it.ScheduleNextRunAt = next
			if onceMode {
				it.ScheduleStatus = types.SopItemSchedulePaused
				it.ScheduleNextRunAt = nil
				it.SchedulePauseReason = types.SopItemSchedulePauseOnce
			}
			markSkip(it, now, types.SopItemScheduleSkipOverlap)
			s.saveSchedule(ctx, it)
			return
		}
		// 模板下架/定义不合法这类错误重试也不会好：直接暂停并通知，避免每 30s 刷日志。
		it.ScheduleStatus = types.SopItemSchedulePaused
		it.ScheduleNextRunAt = nil
		it.SchedulePauseReason = types.SopItemSchedulePauseDispatch
		s.saveSchedule(ctx, it)
		s.notify(ctx, it, "定时已自动暂停", fmt.Sprintf("事项「%s」自动运行发起失败：%v", it.Title, err))
		return
	}
	it.ScheduleLastRunAt = &now
	if onceMode {
		it.ScheduleStatus = types.SopItemSchedulePaused
		it.ScheduleNextRunAt = nil
		it.SchedulePauseReason = types.SopItemSchedulePauseOnce
	} else {
		it.ScheduleNextRunAt = next
	}
	s.saveSchedule(ctx, it)
}

func (s *ItemScheduleService) saveSchedule(ctx context.Context, it *types.SopItem) {
	if err := s.d.Items.UpdateSchedule(ctx, it); err != nil {
		log.Printf("[sop-item-schedule] 事项 %s 回写调度信息失败：%v", it.ID, err)
	}
}

// markSkip 记下「最近一次被跳过」的时间与原因（只保留最近一次，不做历史明细）。
func markSkip(it *types.SopItem, at time.Time, reason string) {
	it.ScheduleSkipAt = &at
	it.ScheduleSkipReason = reason
}

// SopScheduleSkip 一条「被跳过」留痕（运行记录页顶部提示条）。
type SopScheduleSkip struct {
	ItemID      string     `json:"item_id"`
	No          string     `json:"no"`
	Title       string     `json:"title"`
	At          time.Time  `json:"at"`
	Reason      string     `json:"reason"`
	ReasonLabel string     `json:"reason_label"`
	NextRunAt   *time.Time `json:"next_run_at"`
}

// SopScheduleSkipWindow 提示条只回看最近 24 小时（原型文案：「昨日有 N 条定时被跳过」）。
const SopScheduleSkipWindow = 24 * time.Hour

// RecentSkips 列出最近 24 小时被跳过的定时事项，供运行记录页提示条与「查看原因」使用。
func (s *ItemScheduleService) RecentSkips(
	ctx context.Context, tenantID uint64,
) ([]SopScheduleSkip, error) {
	if s.d.Items == nil {
		return []SopScheduleSkip{}, nil
	}
	list, err := s.d.Items.ListRecentScheduleSkips(ctx, tenantID, time.Now().Add(-SopScheduleSkipWindow))
	if err != nil {
		return nil, err
	}
	out := make([]SopScheduleSkip, 0, len(list))
	for i := range list {
		it := &list[i]
		if it.ScheduleSkipAt == nil {
			continue
		}
		label := types.SopItemScheduleSkipReasonLabels[it.ScheduleSkipReason]
		if label == "" {
			label = it.ScheduleSkipReason
		}
		out = append(out, SopScheduleSkip{
			ItemID: it.ID, No: it.No, Title: it.Title, At: *it.ScheduleSkipAt,
			Reason: it.ScheduleSkipReason, ReasonLabel: label, NextRunAt: it.ScheduleNextRunAt,
		})
	}
	return out, nil
}

func (s *ItemScheduleService) notify(ctx context.Context, it *types.SopItem, title, body string) {
	if s.d.Notify == nil {
		return
	}
	user := firstNonEmptyStr(it.ScheduleOwner, it.Owner, it.CreatedBy)
	if user == "" {
		return
	}
	s.d.Notify(ctx, it.TenantID, user, it.ID, title, body)
}

// mustGet 读取事项（不存在时报业务错误，而不是把 nil 往上抛）。
func (s *ItemScheduleService) mustGet(ctx context.Context, tenantID uint64, itemID string) (*types.SopItem, error) {
	if strings.TrimSpace(itemID) == "" {
		return nil, ErrSopScheduleItemNotFound
	}
	it, err := s.d.Items.GetByID(ctx, tenantID, itemID)
	if err != nil || it == nil {
		return nil, ErrSopScheduleItemNotFound
	}
	return it, nil
}

// latestMainRunStatus 读事项最近一轮「主线」运行的状态（准入判定用）。
//
// 排除 item_schedule：定时轮次是这份样板被重复产出的结果，不能反过来证明样板本身合格；
// 否则一旦定时跑成功过，后续哪怕人工主线一直失败，准入也会放行。
func (s *ItemScheduleService) latestMainRunStatus(
	ctx context.Context, tenantID uint64, itemID string,
) (string, bool, error) {
	runs, err := s.d.Runs.ListRuns(ctx, tenantID, types.SopRunFilter{
		ItemID:              itemID,
		ExcludeTriggerKinds: []string{types.SopRunTriggerItemSchedule},
	}, 1, 1)
	if err != nil {
		return "", false, err
	}
	if len(runs) == 0 {
		return "", false, nil
	}
	return runs[0].Status, true, nil
}

// PauseForReopen 事项被重开（闭环样板不再成立）时暂停定时。
//
// 样板内容要改，意味着此前验收的成果已失效；继续按原频率产出，会让「定时产物建立在
// 已验收成果之上」这个前提失真。重新验收闭环后，用户在定时清单点「恢复」即可。
func (s *ItemScheduleService) PauseForReopen(ctx context.Context, tenantID uint64, itemID string) {
	it, err := s.d.Items.GetByID(ctx, tenantID, itemID)
	if err != nil || it == nil || it.ScheduleStatus == "" {
		return
	}
	if it.ScheduleStatus == types.SopItemSchedulePaused &&
		it.SchedulePauseReason == types.SopItemSchedulePauseReopen {
		return
	}
	it.ScheduleStatus = types.SopItemSchedulePaused
	it.ScheduleNextRunAt = nil
	it.SchedulePauseReason = types.SopItemSchedulePauseReopen
	s.saveSchedule(ctx, it)
}

// NextItemScheduleRun 计算 after 之后的下一次运行时刻。
//
// interval/cron 直接复用项目级触发的同一套实现（档位与 cron 语义完全一致），
// once 只有一次：after 之前说明过期，返回 nil 交给调用方暂停。
func NextItemScheduleRun(spec *types.SopItemScheduleSpec, after time.Time) (*time.Time, error) {
	if spec == nil {
		return nil, fmt.Errorf("定时配置为空")
	}
	if spec.Mode == types.SopScheduleModeOnce {
		if spec.OnceAt == nil || !spec.OnceAt.After(after) {
			return nil, nil
		}
		t := *spec.OnceAt
		return &t, nil
	}
	cfg := &types.SopTriggerConfig{
		Mode:        spec.Mode,
		IntervalKey: spec.IntervalKey,
		Cron:        spec.Cron,
		Timezone:    spec.Timezone,
	}
	return NextTriggerRun(cfg, after)
}

// specFromItem 把事项上的调度列还原成配置（用于重算下次运行）。
func specFromItem(it *types.SopItem) *types.SopItemScheduleSpec {
	return &types.SopItemScheduleSpec{
		Mode:        it.ScheduleMode,
		IntervalKey: it.ScheduleIntervalKey,
		Cron:        it.ScheduleCron,
		Timezone:    it.ScheduleTimezone,
		OnceAt:      it.ScheduleOnceAt,
		Owner:       it.ScheduleOwner,
	}
}

// clearItemSchedule 把 12 个调度列全部清空（移出定时清单）。
func clearItemSchedule(it *types.SopItem) {
	it.ScheduleStatus = ""
	it.ScheduleMode = ""
	it.ScheduleIntervalKey = ""
	it.ScheduleCron = ""
	it.ScheduleTimezone = ""
	it.ScheduleOnceAt = nil
	it.ScheduleLastRunAt = nil
	it.ScheduleNextRunAt = nil
	it.ScheduleConsecutiveFails = 0
	it.ScheduleSuccessCount = 0
	it.ScheduleOwner = ""
	it.ScheduleAddedAt = nil
}

const itemScheduleTickInterval = 30 * time.Second

// ItemScheduleScheduler 单实例进程内调度循环（与 TriggerScheduler 同构）。
type ItemScheduleScheduler struct {
	svc    *ItemScheduleService
	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

// NewItemScheduleScheduler 构造调度器。
//
// 只接收服务实例（而不是再造一份 deps）：引擎的运行收口回调与 HTTP 端点必须复用
// 同一个实例，否则成功次数与连败计数会写在两套内存状态上。
func NewItemScheduleScheduler(svc *ItemScheduleService) *ItemScheduleScheduler {
	return &ItemScheduleScheduler{svc: svc}
}

// Service 暴露内部服务，供 handler 与运行收口回调复用同一实例。
func (s *ItemScheduleScheduler) Service() *ItemScheduleService { return s.svc }

// Start 启动调度循环（幂等）。
func (s *ItemScheduleScheduler) Start(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.done = make(chan struct{})
	go func() {
		defer close(s.done)
		ticker := time.NewTicker(itemScheduleTickInterval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				s.svc.Tick(runCtx)
			}
		}
	}()
}

// Stop 停止调度循环并等待当前 tick 收尾。
func (s *ItemScheduleScheduler) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	done := s.done
	s.cancel, s.done = nil, nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			log.Printf("[sop-item-schedule] 调度循环 30s 内未退出，交由进程结束")
		}
	}
}
