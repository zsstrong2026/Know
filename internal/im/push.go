package im

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ErrWeChatTokenExpired reports that the platform rejected a proactive push
// because the bot credential is no longer valid (WeChat errcode -14, or a
// "session timeout" response). Callers surface this to an administrator
// instead of retrying: only re-issuing the credential helps.
var ErrWeChatTokenExpired = errors.New("im push: bot token expired")

// ErrWeChatSessionExpired reports that WeChat iLink refused a proactive push
// because the conversation context is stale (ret=-2 prepare failed). Unlike an
// expired bot credential (-14), this recovers as soon as the user sends any
// message to the bot in WeChat, which refreshes the persisted context_token.
var ErrWeChatSessionExpired = errors.New("im push: 微信会话已过期，请在微信给助手发一条消息激活会话")

// errEmptyPushText 拦截空文案：推一条空消息既无意义，又会被平台静默丢弃。
var errEmptyPushText = errors.New("im push: empty text")

// channelsLoader is the narrow slice of *im.Service that PushService needs:
// resolve a live adapter for one (tenant, platform) pair. Keeping it narrow lets
// scheduled pushers (reminders, SOP progress) depend on this package without
// dragging in channel IDs or the full service surface.
type channelsLoader interface {
	ChannelAdapter(ctx context.Context, tenantID uint64, platform string) (Adapter, bool)
	// ChannelAdapterByID 返回指定渠道 id 的在线适配器（按绑定渠道精确路由用）。
	ChannelAdapterByID(ctx context.Context, tenantID uint64, channelID string) (Adapter, bool)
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
	// dedupe 是幂等兜底：同一来源的同一文案只发一次（见 push_dedupe.go）。
	dedupe *pushDedupe
	// audit 供每个推送分支落审计；nil 时跳过（审计失败不影响推送）。
	audit types.PushLogWriter
	// contextTokens 读取入站消息持久化的平台上下文令牌（微信 iLink 主动推送必带）。
	contextTokens interfaces.IMContextTokenStore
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
		dedupe:   newPushDedupe(nil),
	}
}

// WithPolicy 覆盖打扰策略；容器启动时按配置注入。
func (s *PushService) WithPolicy(p PushPolicy) *PushService {
	if s != nil {
		s.policy = p
	}
	return s
}

// WithAudit 注入推送审计写入；未注入时审计为 no-op。
func (s *PushService) WithAudit(a types.PushLogWriter) *PushService {
	if s != nil {
		s.audit = a
	}
	return s
}

// WithContextTokenStore 注入平台上下文令牌存储；未注入时主动推送不带 context_token。
func (s *PushService) WithContextTokenStore(store interfaces.IMContextTokenStore) *PushService {
	if s != nil {
		s.contextTokens = store
	}
	return s
}

// incomingForPush 构造主动推送用的合成入站消息；有持久化 context_token 时一并带上。
// 微信 iLink 在会话空闲后会要求 sendmessage 带 context_token，缺失会返回 prepare failed。
func (s *PushService) incomingForPush(
	ctx context.Context, tenantID uint64, platform, channelID, imUserID string,
) *IncomingMessage {
	incoming := &IncomingMessage{Platform: Platform(platform), UserID: imUserID}
	if s == nil || s.contextTokens == nil {
		return incoming
	}
	token, err := s.contextTokens.FindContextToken(ctx, tenantID, platform, channelID, imUserID)
	if err != nil {
		logger.Warnf(ctx, "[IM] 读取 context_token 失败：platform=%s user=%s err=%v", platform, imUserID, err)
		return incoming
	}
	if token = strings.TrimSpace(token); token != "" {
		incoming.Extra = map[string]string{"context_token": token}
	}
	return incoming
}

// WithRedis 让每日预算与推送幂等标记在多副本间共享；rdb 为 nil 时退回进程内实现。
func (s *PushService) WithRedis(rdb *redis.Client) *PushService {
	if s != nil {
		s.budget = newPushBudget(rdb)
		s.dedupe = newPushDedupe(rdb)
	}
	return s
}

// PushReminder 推送用户显式设置的提醒（受免打扰与每日预算约束）。
func (s *PushService) PushReminder(ctx context.Context, tenantID uint64, platform, imUserID, text string) error {
	return s.push(ctx, tenantID, platform, imUserID, PushKindReminder, text, types.PushRef{})
}

// PushProgress 推送长任务的实质进展或终态（受免打扰与每日预算约束）。
func (s *PushService) PushProgress(ctx context.Context, tenantID uint64, platform, imUserID, text string) error {
	return s.push(ctx, tenantID, platform, imUserID, PushKindProgress, text, types.PushRef{})
}

// PushApproval 推送需要用户授权的动作：穿透免打扰，也不占每日预算。
func (s *PushService) PushApproval(ctx context.Context, tenantID uint64, platform, imUserID, text string) error {
	return s.push(ctx, tenantID, platform, imUserID, PushKindApproval, text, types.PushRef{})
}

// PushReminderWithRef / PushProgressWithRef / PushApprovalWithRef 是带来源引用的入口，
// 供待办提醒与 SOP 回传标注 source，便于审计页回溯。
func (s *PushService) PushReminderWithRef(ctx context.Context, tenantID uint64, platform, imUserID, text string, ref types.PushRef) error {
	return s.push(ctx, tenantID, platform, imUserID, PushKindReminder, text, ref)
}

func (s *PushService) PushProgressWithRef(ctx context.Context, tenantID uint64, platform, imUserID, text string, ref types.PushRef) error {
	return s.push(ctx, tenantID, platform, imUserID, PushKindProgress, text, ref)
}

func (s *PushService) PushApprovalWithRef(ctx context.Context, tenantID uint64, platform, imUserID, text string, ref types.PushRef) error {
	return s.push(ctx, tenantID, platform, imUserID, PushKindApproval, text, ref)
}

// PushApprovalToUser 按平台用户 id 查 active IM 绑定并推送审批类消息（穿透免打扰、不占日限额）。
// 未绑定或用户为空时静默返回 nil；供自动化待审批、智能体挂起与审批中心巡检等复用。
func (s *PushService) PushApprovalToUser(
	ctx context.Context, tenantID uint64, userID, text string, ref types.PushRef,
) error {
	if s == nil || s.bindings == nil {
		return nil
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil
	}
	binding, err := s.bindings.FindActiveBindingByUser(ctx, tenantID, userID)
	if err != nil {
		return err
	}
	if binding == nil || strings.TrimSpace(binding.Platform) == "" || strings.TrimSpace(binding.IMUserID) == "" {
		return nil
	}
	return s.PushApprovalWithRef(ctx, tenantID, binding.Platform, binding.IMUserID, text, ref)
}

// push 是三种入口的共同实现：先过打扰策略与绑定/通道检查，再发送并记账。
// 每个退出分支都落一条审计（经 s.record），把「为什么没收到」也记下来。
func (s *PushService) push(
	ctx context.Context, tenantID uint64, platform, imUserID string, kind PushKind, text string, ref types.PushRef,
) error {
	base := types.PushLogEntry{
		TenantID: tenantID, Platform: platform, IMUserID: imUserID,
		Kind: string(kind), Text: text, Ref: ref, CreatedAt: s.now(),
	}
	if s == nil || s.bindings == nil || s.channels == nil {
		return nil
	}
	if strings.TrimSpace(text) == "" {
		s.record(ctx, base, types.PushOutcomeEmptyText, "")
		return errEmptyPushText
	}
	now := s.now()
	base.CreatedAt = now
	// 免打扰放在最前：夜间被拦下的提醒不该先查绑定、更不该占用预算。
	if s.policy.suppresses(kind, now) {
		s.record(ctx, base, types.PushOutcomeQuietHours, "")
		return ErrPushQuietHours
	}

	binding, err := s.bindings.FindActiveBinding(ctx, tenantID, platform, imUserID)
	if err != nil {
		s.record(ctx, base, types.PushOutcomeSendError, err.Error())
		return err
	}
	if binding == nil {
		// Unbound user: no inbox, nothing to deliver.
		s.record(ctx, base, types.PushOutcomeUnbound, "")
		return nil
	}
	base.OwnerID = binding.UserID
	// 优先走用户绑定时记录的渠道（同一平台可能有多个机器人/渠道）；绑定渠道
	// 不在线或未记录时再退回按平台取任意在线渠道，兼容存量绑定。
	adapter, channelID, ok := s.resolveAdapter(ctx, tenantID, platform, binding.ChannelID)
	if !ok || adapter == nil {
		// No live channel on this instance; another replica may own it or the
		// channel may be stopped. Not an error for a scheduled push.
		s.record(ctx, base, types.PushOutcomeNoChannel, "")
		return nil
	}
	base.ChannelID = channelID

	// 预算只在确认能送达之后检查，避免白白吃掉用户当天的额度。
	var budgetKey string
	if s.policy.counts(kind) {
		budgetKey = s.policy.budgetKey(tenantID, platform, imUserID, now)
		if err := s.budget.check(ctx, s.policy.day(now), budgetKey, s.policy.dailyLimit); err != nil {
			s.record(ctx, base, types.PushOutcomeDailyLimit, "")
			return err
		}
	}

	// 幂等兜底：同一来源的同一文案只真正发一次，挡住调度器重跑、多副本并发与调用方
	// 重试造成的重复打扰。命中时按成功返回（不是错误），避免调用方据此无限重试。
	dedupeKey := pushDedupeKey(tenantID, platform, imUserID, kind, ref, text)
	if !s.dedupe.claim(ctx, dedupeKey) {
		s.record(ctx, base, types.PushOutcomeDuplicate, "")
		return nil
	}

	incoming := s.incomingForPush(ctx, tenantID, platform, channelID, imUserID)
	if err := adapter.SendReply(ctx, incoming, &ReplyMessage{Content: text, IsFinal: true}); err != nil {
		// 发送失败归还占位，让下一轮巡检还能重试同一条提醒。
		s.dedupe.release(ctx, dedupeKey)
		if isExpiredCredentialError(err) {
			s.record(ctx, base, types.PushOutcomeTokenExpired, "")
			return ErrWeChatTokenExpired
		}
		// 会话过期（ret=-2 prepare failed）单独标记：不是机器人凭证失效，等用户
		// 在微信给助手发一条消息刷新 context_token 后，下一轮重试即可送达。
		if isSessionExpiredError(err) {
			s.record(ctx, base, types.PushOutcomeSessionExpired, err.Error())
			return fmt.Errorf("%w: %v", ErrWeChatSessionExpired, err)
		}
		s.record(ctx, base, types.PushOutcomeSendError, err.Error())
		return err
	}
	if budgetKey != "" {
		s.budget.commit(ctx, s.policy.day(now), budgetKey)
	}
	s.record(ctx, base, types.PushOutcomeSent, "")
	return nil
}

// resolveAdapter 按绑定渠道精确选适配器，失败时退回按平台选；返回实际渠道 id（回退时为空）。
func (s *PushService) resolveAdapter(
	ctx context.Context, tenantID uint64, platform, preferredChannelID string,
) (Adapter, string, bool) {
	if id := strings.TrimSpace(preferredChannelID); id != "" {
		if adapter, ok := s.channels.ChannelAdapterByID(ctx, tenantID, id); ok && adapter != nil {
			return adapter, id, true
		}
	}
	adapter, ok := s.channels.ChannelAdapter(ctx, tenantID, platform)
	return adapter, "", ok
}

// record 落一条审计。audit 为 nil 时跳过；截断正文避免单条日志过大。
func (s *PushService) record(ctx context.Context, e types.PushLogEntry, outcome, detail string) {
	if s == nil || s.audit == nil {
		return
	}
	e.Outcome = outcome
	e.Detail = clipRunes(detail, 200)
	e.Text = clipRunes(e.Text, 2000)
	s.audit.WritePushLog(ctx, e)
}

// clipRunes 按字符截断（超长追加省略号）。
func clipRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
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

// isSessionExpiredError recognises iLink's stale-conversation rejection
// (ret=-2 prepare failed). The sentinel is preferred; the substring fallback
// keeps alternative adapters working.
func isSessionExpiredError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrWeChatSessionExpired) {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "prepare failed")
}
