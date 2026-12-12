package types

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ---- 常量：事项级定时状态（三态 + 空串=未加入）----
//
// 空串是「未加入定时清单」的唯一表示：不加新列做开关，靠 ScheduleStatus 是否为空区分，
// 未加入的事项走原有单次执行路径，行为完全不变。
const (
	// SopItemScheduleUnconfigured 已加入清单但还没配频率（两阶段挂载的第一阶段）。
	SopItemScheduleUnconfigured = "unconfigured"
	// SopItemScheduleEnabled 已启用：到点由 ItemScheduleService 发起运行。
	SopItemScheduleEnabled = "enabled"
	// SopItemSchedulePaused 已暂停：手动暂停、连续失败止损、样板重开或派发失败。
	// 注意：事项闭环（done/closed）不是暂停理由，闭环反而是加入定时的前提。
	SopItemSchedulePaused = "paused"
)

// ---- 常量：调度模式（interval 固定档位 / cron 表达式 / once 指定时刻）----
const (
	SopScheduleModeOnce = "once"
)

// SopItemScheduleFailLimit 连续失败达到该值自动暂停定时（成功一轮即清零）。
const SopItemScheduleFailLimit = 3

// ---- 常量：跳过原因（只记最近一次，运行记录页顶部提示条读它）----
const (
	// SopItemScheduleSkipOverlap 上一轮还在运行：跳过本次、不排队补跑，next 直接推到下一个槽。
	SopItemScheduleSkipOverlap = "overlap"
)

// SopItemScheduleSkipReasonLabels 跳过原因文案（提示条「查看原因」展开用）。
var SopItemScheduleSkipReasonLabels = map[string]string{
	SopItemScheduleSkipOverlap: "上一轮仍在运行，本轮不补跑",
}

// ---- 常量：暂停原因（只记最近一次，定时事项页悬停展示）----
const (
	// SopItemSchedulePauseManual 人工暂停。
	SopItemSchedulePauseManual = "manual"
	// SopItemSchedulePauseFails 连续失败达到阈值自动止损。
	SopItemSchedulePauseFails = "fails"
	// SopItemSchedulePauseReopen 闭环样板被重开（状态回到 todo），待重新验收。
	SopItemSchedulePauseReopen = "reopen"
	// SopItemSchedulePauseDispatch 派发失败且重试无意义（模板已下架、定义不合法等）。
	SopItemSchedulePauseDispatch = "dispatch"
	// SopItemSchedulePauseOnce 一次性定时已完成：不算异常，只是没有下一轮了。
	SopItemSchedulePauseOnce = "once"
)

// SopItemSchedulePauseReasonLabels 暂停原因中文文案。
var SopItemSchedulePauseReasonLabels = map[string]string{
	SopItemSchedulePauseManual:   "已手动暂停",
	SopItemSchedulePauseFails:    "连续失败达到 3 次，已自动暂停",
	SopItemSchedulePauseReopen:   "闭环样板已重开，待重新验收后恢复",
	SopItemSchedulePauseDispatch: "派发失败（模板或定义不可用），已自动暂停",
	SopItemSchedulePauseOnce:     "一次性执行已完成",
}

// SopItemScheduleStatusLabels 定时状态中文文案（顺序即看板统计带的顺序）。
var SopItemScheduleStatusLabels = map[string]string{
	SopItemScheduleUnconfigured: "待配置",
	SopItemScheduleEnabled:      "已启用",
	SopItemSchedulePaused:       "已暂停",
}

// ErrInvalidSopItemSchedule 事项定时配置校验失败的哨兵错误。
var ErrInvalidSopItemSchedule = errors.New("sop item schedule: invalid config")

// SopItemScheduleSpec 事项定时配置的请求体（PUT /sop/items/:id/schedule）。
//
// 只放「频率」相关字段：状态由服务端按动作（加入/暂停/恢复）推导，不由前端直接写。
type SopItemScheduleSpec struct {
	Mode        string     `json:"mode"`
	IntervalKey string     `json:"interval_key"`
	Cron        string     `json:"cron"`
	Timezone    string     `json:"timezone"`
	OnceAt      *time.Time `json:"once_at"`
	Owner       string     `json:"owner"`
}

// Normalize 补默认值：只补 timezone（与迁移列默认一致），模式与档位必须由调用方给全。
func (s *SopItemScheduleSpec) Normalize() {
	if s == nil {
		return
	}
	s.Mode = strings.TrimSpace(s.Mode)
	s.IntervalKey = strings.TrimSpace(s.IntervalKey)
	s.Cron = strings.TrimSpace(s.Cron)
	s.Timezone = strings.TrimSpace(s.Timezone)
	if s.Timezone == "" {
		s.Timezone = "Asia/Shanghai"
	}
}

// ValidateSopItemScheduleSpec 校验事项定时配置：
//   - mode ∈ interval|cron|once（与项目级触发配置同构，另加 once 指定时刻）；
//   - interval：interval_key 落在既有 5 档清单；
//   - cron：五段/描述符、可解析、相邻间隔 ≥ 5 分钟（复用项目级同一套限制）；
//   - once：once_at 必填且必须晚于当前时刻；
//   - timezone 可解析。
func ValidateSopItemScheduleSpec(s *SopItemScheduleSpec, now time.Time) error {
	if s == nil {
		return invalidSopItemSchedule("config is required")
	}
	loc := time.UTC
	if s.Timezone != "" {
		parsed, err := time.LoadLocation(s.Timezone)
		if err != nil {
			return invalidSopItemSchedule("unknown timezone %q", s.Timezone)
		}
		loc = parsed
	}
	switch s.Mode {
	case SopTriggerModeInterval:
		if !containsString(SopTriggerIntervalKeys, s.IntervalKey) {
			return invalidSopItemSchedule("unknown interval_key %q (want one of %s)",
				s.IntervalKey, strings.Join(SopTriggerIntervalKeys, "/"))
		}
	case SopTriggerModeCron:
		if err := validateSopTriggerCron(s.Cron); err != nil {
			return invalidSopItemSchedule("cron %q rejected: %s", s.Cron, strings.TrimPrefix(err.Error(), ErrInvalidSopTrigger.Error()+": "))
		}
	case SopScheduleModeOnce:
		if s.OnceAt == nil {
			return invalidSopItemSchedule("once mode needs once_at")
		}
		if !s.OnceAt.After(now.In(loc)) {
			return invalidSopItemSchedule("once_at must be in the future")
		}
	default:
		return invalidSopItemSchedule("unknown mode %q (want interval/cron/once)", s.Mode)
	}
	return nil
}

// SopItemScheduleLocation 取配置时区（空=UTC，与项目级触发同口径，避免宿主时区漂移）。
func SopItemScheduleLocation(name string) (*time.Location, error) {
	if strings.TrimSpace(name) == "" {
		return time.UTC, nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("%w: unknown timezone %q", ErrInvalidSopItemSchedule, name)
	}
	return loc, nil
}

// IsSopItemJoinedSchedule 判断事项是否已加入定时清单（未加入的走原有单次执行路径）。
func IsSopItemJoinedSchedule(it *SopItem) bool {
	return it != nil && it.ScheduleStatus != ""
}

// IsSopItemScheduleBlocked 判断事项是否处于「绝不能挂着定时」的状态。
//
// 只认取消：done/closed 是闭环样板，恰恰是加入定时的前提；backlog/todo 等
// 中间态也允许挂着（样板被重开时由服务层自动暂停，见暂停原因 reopen）。
func IsSopItemScheduleBlocked(status string) bool {
	return status == SopItemStatusCancelled
}

// IsSopItemScheduleReady 判断事项是否具备「可作为定时样板」的资格：已完成或已关闭。
func IsSopItemScheduleReady(status string) bool {
	return status == SopItemStatusDone || status == SopItemStatusClosed
}

// SopItemScheduleStatusLabel 定时状态中文映射；空串（未加入）返回「未加入」。
func SopItemScheduleStatusLabel(status string) string {
	if status == "" {
		return "未加入"
	}
	if l, ok := SopItemScheduleStatusLabels[status]; ok {
		return l
	}
	return status
}

func invalidSopItemSchedule(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidSopItemSchedule, fmt.Sprintf(format, args...))
}
