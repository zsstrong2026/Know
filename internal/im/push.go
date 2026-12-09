package im

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ErrWeChatTokenExpired reports that the platform rejected a proactive push
// because the bot credential is no longer valid (WeChat errcode -14, or a
// "session timeout" response). Callers surface this to an administrator
// instead of retrying: only re-issuing the credential helps.
var ErrWeChatTokenExpired = errors.New("im push: bot token expired")

// errEmptyPushText 拦截空文案：推一条空消息既无意义，又会被平台静默丢弃。
var errEmptyPushText = errors.New("im push: empty text")

// channelsLoader is the narrow slice of *im.Service that PushService needs:
// resolve a live adapter for one (tenant, platform) pair. Keeping it narrow lets
// scheduled pushers (reminders, SOP progress) depend on this package without
// dragging in channel IDs or the full service surface.
type channelsLoader interface {
	ChannelAdapter(ctx context.Context, tenantID uint64, platform string) (Adapter, bool)
}

// PushService sends proactive messages from the server to an IM user, outside
// any inbound conversation. It is shared by reminders and later SOP progress
// notifications.
//
// Every push is gated on an active account binding: an IM user who never bound
// a WeKnora account has no inbox to push into, so pushing is a silent no-op
// rather than an error. The same applies when no channel for that
// (tenant, platform) is running on this instance — a scheduled job on any
// replica must not fail just because another replica owns the long connection.
//
// 三种推送入口共用一套打扰策略（免打扰时段 + 每日预算），见 push_policy.go。
type PushService struct {
	bindings interfaces.IMBindingRepository
	channels channelsLoader
	policy   PushPolicy
	budget   *pushBudget
	// clock 只为测试注入时间；生产走 time.Now。
	clock func() time.Time
}

// NewPushService builds the push bridge. Both arguments are required for any
// message to be delivered.
func NewPushService(bindings interfaces.IMBindingRepository, channels channelsLoader) *PushService {
	return &PushService{
		bindings: bindings,
		channels: channels,
		policy:   DefaultPushPolicy(),
		budget:   newPushBudget(nil),
	}
}

// WithPolicy 覆盖打扰策略；容器启动时按配置注入。
func (s *PushService) WithPolicy(p PushPolicy) *PushService {
	if s != nil {
		s.policy = p
	}
	return s
}

// WithRedis 让每日预算在多副本间共享；rdb 为 nil 时退回进程内计数。
func (s *PushService) WithRedis(rdb *redis.Client) *PushService {
	if s != nil {
		s.budget = newPushBudget(rdb)
	}
	return s
}

// PushReminder 推送用户显式设置的提醒（受免打扰与每日预算约束）。
func (s *PushService) PushReminder(ctx context.Context, tenantID uint64, platform, imUserID, text string) error {
	return s.push(ctx, tenantID, platform, imUserID, PushKindReminder, text)
}

// PushProgress 推送长任务的实质进展或终态（受免打扰与每日预算约束）。
func (s *PushService) PushProgress(ctx context.Context, tenantID uint64, platform, imUserID, text string) error {
	return s.push(ctx, tenantID, platform, imUserID, PushKindProgress, text)
}

// PushApproval 推送需要用户授权的动作：穿透免打扰，也不占每日预算。
func (s *PushService) PushApproval(ctx context.Context, tenantID uint64, platform, imUserID, text string) error {
	return s.push(ctx, tenantID, platform, imUserID, PushKindApproval, text)
}

// push 是三种入口的共同实现：先过打扰策略与绑定/通道检查，再发送并记账。
func (s *PushService) push(
	ctx context.Context, tenantID uint64, platform, imUserID string, kind PushKind, text string,
) error {
	if s == nil || s.bindings == nil || s.channels == nil {
		return nil
	}
	if strings.TrimSpace(text) == "" {
		return errEmptyPushText
	}
	now := s.now()
	// 免打扰放在最前：夜间被拦下的提醒不该先查绑定、更不该占用预算。
	if s.policy.suppresses(kind, now) {
		return ErrPushQuietHours
	}

	binding, err := s.bindings.FindActiveBinding(ctx, tenantID, platform, imUserID)
	if err != nil {
		return err
	}
	if binding == nil {
		// Unbound user: no inbox, nothing to deliver.
		return nil
	}
	adapter, ok := s.channels.ChannelAdapter(ctx, tenantID, platform)
	if !ok || adapter == nil {
		// No live channel on this instance; another replica may own it or the
		// channel may be stopped. Not an error for a scheduled push.
		return nil
	}

	// 预算只在确认能送达之后检查，避免白白吃掉用户当天的额度。
	var budgetKey string
	if s.policy.counts(kind) {
		budgetKey = s.policy.budgetKey(tenantID, platform, imUserID, now)
		if err := s.budget.check(ctx, s.policy.day(now), budgetKey, s.policy.dailyLimit); err != nil {
			return err
		}
	}

	incoming := &IncomingMessage{Platform: Platform(platform), UserID: imUserID}
	if err := adapter.SendReply(ctx, incoming, &ReplyMessage{Content: text, IsFinal: true}); err != nil {
		if isExpiredCredentialError(err) {
			return ErrWeChatTokenExpired
		}
		return err
	}
	if budgetKey != "" {
		s.budget.commit(ctx, s.policy.day(now), budgetKey)
	}
	return nil
}

// now 统一取时钟，测试可替换。
func (s *PushService) now() time.Time {
	if s != nil && s.clock != nil {
		return s.clock()
	}
	return time.Now()
}

// isExpiredCredentialError recognises platform responses that mean the bot
// credential died rather than the push being transiently undeliverable.
func isExpiredCredentialError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "session timeout") || strings.Contains(msg, "-14")
}
