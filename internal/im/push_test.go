package im

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// stubAdapter records what PushService sends so a test can assert on content
// without a real platform. It implements the full Adapter interface; the
// callback methods are unused by the push path.
type stubAdapter struct {
	sent     []string
	incoming []*IncomingMessage
	err      error
}

func (s *stubAdapter) Platform() Platform { return PlatformWeChat }

func (s *stubAdapter) SendReply(_ context.Context, incoming *IncomingMessage, reply *ReplyMessage) error {
	if s.err != nil {
		return s.err
	}
	s.sent = append(s.sent, reply.Content)
	s.incoming = append(s.incoming, incoming)
	return nil
}

func (s *stubAdapter) VerifyCallback(*gin.Context) error                    { return nil }
func (s *stubAdapter) ParseCallback(*gin.Context) (*IncomingMessage, error) { return nil, nil }
func (s *stubAdapter) HandleURLVerification(*gin.Context) bool              { return false }

// stubChannels answers ChannelAdapter with a fixed adapter, decoupled from any
// running *im.Service.
type stubChannels struct {
	a       Adapter
	ok      bool
	byID    map[string]Adapter
}

func (c stubChannels) ChannelAdapter(context.Context, uint64, string) (Adapter, bool) {
	return c.a, c.ok
}

func (c stubChannels) ChannelAdapterByID(_ context.Context, _ uint64, channelID string) (Adapter, bool) {
	a, ok := c.byID[channelID]
	return a, ok
}

func boundPushService(t *testing.T, a *stubAdapter) *PushService {
	t.Helper()
	repo := newFakeRepo()
	require.NoError(t, repo.CreateBinding(context.Background(), &types.IMUserBinding{
		ID: "b1", TenantID: 1, Platform: "wechat", IMUserID: "wx-1", UserID: "u1",
		Status: types.IMBindingStatusActive,
	}))
	ps := NewPushService(repo, stubChannels{a: a, ok: true})
	// 固定在白天，避免测试结果随运行时刻变化。
	ps.clock = func() time.Time { return time.Date(2026, 12, 9, 14, 0, 0, 0, time.Local) }
	return ps
}

func TestPushProgressSendsToBoundUser(t *testing.T) {
	a := &stubAdapter{}
	ps := boundPushService(t, a)

	require.NoError(t, ps.PushProgress(context.Background(), 1, "wechat", "wx-1", "hello"))
	require.Equal(t, []string{"hello"}, a.sent)
}

// fakeTokenStore 内存版 context_token 存储。
type fakeTokenStore struct {
	token string
	calls int
}

func (f *fakeTokenStore) SaveContextToken(
	_ context.Context, _ uint64, _, _, _, token string,
) error {
	f.token = token
	return nil
}

func (f *fakeTokenStore) FindContextToken(
	_ context.Context, _ uint64, _, _, _ string,
) (string, error) {
	f.calls++
	return f.token, nil
}

// TestPushApprovalCarriesPersistedContextToken：主动推送必须带回入站消息持久化的
// context_token，否则 iLink 会返回 ret=-2 prepare failed。
func TestPushApprovalCarriesPersistedContextToken(t *testing.T) {
	a := &stubAdapter{}
	ps := boundPushService(t, a)
	ps.WithContextTokenStore(&fakeTokenStore{token: "ctx-token-1"})

	require.NoError(t, ps.PushApproval(context.Background(), 1, "wechat", "wx-1", "待审批"))
	require.Len(t, a.incoming, 1)
	require.Equal(t, "ctx-token-1", a.incoming[0].Extra["context_token"])
}

func TestPushNoBindingNoSend(t *testing.T) {
	a := &stubAdapter{}
	ps := NewPushService(newFakeRepo(), stubChannels{a: a, ok: true})

	require.NoError(t, ps.PushProgress(context.Background(), 1, "wechat", "wx-9", "x"))
	require.Empty(t, a.sent)
}

// TestPushNoChannelNoSend covers a bound user on an instance that owns no
// adapter for the platform: the push is skipped, not treated as a failure.
func TestPushNoChannelNoSend(t *testing.T) {
	a := &stubAdapter{}
	ps := boundPushService(t, a)
	ps.channels = stubChannels{a: a, ok: false}

	require.NoError(t, ps.PushProgress(context.Background(), 1, "wechat", "wx-1", "hello"))
	require.Empty(t, a.sent)
}

// TestPushTokenExpired maps the WeChat credential-death responses onto the
// sentinel so callers can notify an administrator.
func TestPushTokenExpired(t *testing.T) {
	for _, msg := range []string{"errcode -14: invalid token", "session timeout"} {
		a := &stubAdapter{err: errors.New(msg)}
		ps := boundPushService(t, a)
		require.ErrorIs(t, ps.PushProgress(context.Background(), 1, "wechat", "wx-1", "x"), ErrWeChatTokenExpired)
	}
}

// TestPushSessionExpiredAudit：iLink ret=-2 prepare failed 要单独记为 session_expired，
// 返回带激活提示的哨兵错误，供调用方日志与前端区分「会话过期」和普通发送失败。
func TestPushSessionExpiredAudit(t *testing.T) {
	a := &stubAdapter{err: errors.New("ilink api /ilink/bot/sendmessage returned ret=-2 errcode=0: prepare failed")}
	ps := boundPushService(t, a)
	audit := &recordingAudit{}
	ps.WithAudit(audit)

	err := ps.PushApproval(context.Background(), 1, "wechat", "wx-1", "待审批")
	require.ErrorIs(t, err, ErrWeChatSessionExpired)
	require.Contains(t, err.Error(), "发一条消息")
	require.Len(t, audit.entries, 1)
	require.Equal(t, types.PushOutcomeSessionExpired, audit.entries[0].Outcome)
}

// TestPushReminderBlockedInQuietHours 验证夜间提醒被拦下且不发送；
// 审批是唯一能穿透免打扰的类型。
func TestPushReminderBlockedInQuietHours(t *testing.T) {
	a := &stubAdapter{}
	ps := boundPushService(t, a)
	ps.clock = func() time.Time { return time.Date(2026, 12, 9, 23, 30, 0, 0, time.Local) }

	require.ErrorIs(t, ps.PushReminder(context.Background(), 1, "wechat", "wx-1", "提醒"), ErrPushQuietHours)
	require.Empty(t, a.sent)

	require.NoError(t, ps.PushApproval(context.Background(), 1, "wechat", "wx-1", "待授权"))
	require.Equal(t, []string{"待授权"}, a.sent)
}

// TestPushDailyLimit 验证每日预算只在成功送达后计数，且审批不占额度。
func TestPushDailyLimit(t *testing.T) {
	a := &stubAdapter{}
	ps := boundPushService(t, a)
	policy, err := ParsePushPolicy("off", 2)
	require.NoError(t, err)
	ps.WithPolicy(policy)

	require.NoError(t, ps.PushReminder(context.Background(), 1, "wechat", "wx-1", "第1条"))
	require.NoError(t, ps.PushReminder(context.Background(), 1, "wechat", "wx-1", "第2条"))
	require.ErrorIs(t, ps.PushReminder(context.Background(), 1, "wechat", "wx-1", "第3条"), ErrPushDailyLimit)
	require.Equal(t, 2, len(a.sent))

	// 审批不占预算，也不受上限影响。
	require.NoError(t, ps.PushApproval(context.Background(), 1, "wechat", "wx-1", "待授权"))
	require.Equal(t, 3, len(a.sent))
}

// recordingAudit 收集每次落库的审计，用于断言每个分支都写一条。
type recordingAudit struct{ entries []types.PushLogEntry }

func (r *recordingAudit) WritePushLog(_ context.Context, e types.PushLogEntry) {
	r.entries = append(r.entries, e)
}

func TestPushAuditRecordsEveryBranch(t *testing.T) {
	// 成功分支
	a := &stubAdapter{}
	ps := boundPushService(t, a)
	audit := &recordingAudit{}
	ps.WithAudit(audit)
	require.NoError(t, ps.PushReminderWithRef(context.Background(), 1, "wechat", "wx-1", "提醒",
		types.PushRef{SourceType: "todo_mirror", SourceID: "m1"}))
	require.Len(t, audit.entries, 1)
	require.Equal(t, types.PushOutcomeSent, audit.entries[0].Outcome)
	require.Equal(t, "u1", audit.entries[0].OwnerID)
	require.Equal(t, "todo_mirror", audit.entries[0].Ref.SourceType)

	// 未绑定分支：也应落审计
	ps2 := boundPushService(t, a)
	audit2 := &recordingAudit{}
	ps2.WithAudit(audit2)
	require.NoError(t, ps2.PushProgress(context.Background(), 1, "wechat", "wx-9", "x"))
	require.Len(t, audit2.entries, 1)
	require.Equal(t, types.PushOutcomeUnbound, audit2.entries[0].Outcome)

	// 免打扰分支
	ps3 := boundPushService(t, a)
	ps3.clock = func() time.Time { return time.Date(2026, 12, 9, 23, 0, 0, 0, time.Local) }
	audit3 := &recordingAudit{}
	ps3.WithAudit(audit3)
	require.ErrorIs(t, ps3.PushReminder(context.Background(), 1, "wechat", "wx-1", "提醒"), ErrPushQuietHours)
	require.Len(t, audit3.entries, 1)
	require.Equal(t, types.PushOutcomeQuietHours, audit3.entries[0].Outcome)
}

func TestPushAuditNilDoesNotPanic(t *testing.T) {
	ps := boundPushService(t, &stubAdapter{})
	// 未注入审计：推送照常，不 panic。
	require.NoError(t, ps.PushReminder(context.Background(), 1, "wechat", "wx-1", "提醒"))
}

// TestPushDedupeSameRefOnce 验证幂等兜底：同一来源的同一文案只真正发一次，
// 第二次按成功返回并记 duplicate 审计（不让调用方重试）。
func TestPushDedupeSameRefOnce(t *testing.T) {
	a := &stubAdapter{}
	ps := boundPushService(t, a)
	audit := &recordingAudit{}
	ps.WithAudit(audit)
	ref := types.PushRef{SourceType: "todo_mirror", SourceID: "m1"}

	require.NoError(t, ps.PushProgressWithRef(context.Background(), 1, "wechat", "wx-1", "进展 30%", ref))
	require.NoError(t, ps.PushProgressWithRef(context.Background(), 1, "wechat", "wx-1", "进展 30%", ref))
	require.Equal(t, []string{"进展 30%"}, a.sent)
	require.Len(t, audit.entries, 2)
	require.Equal(t, types.PushOutcomeSent, audit.entries[0].Outcome)
	require.Equal(t, types.PushOutcomeDuplicate, audit.entries[1].Outcome)

	// 换文案（进度推进）或换来源都不算重复。
	require.NoError(t, ps.PushProgressWithRef(context.Background(), 1, "wechat", "wx-1", "进展 60%", ref))
	require.NoError(t, ps.PushProgressWithRef(context.Background(), 1, "wechat", "wx-1", "进展 30%",
		types.PushRef{SourceType: "todo_mirror", SourceID: "m2"}))
	require.Equal(t, []string{"进展 30%", "进展 60%", "进展 30%"}, a.sent)
}

func TestPushRoutesByBindingChannelID(t *testing.T) {
	preferred, fallback := &stubAdapter{}, &stubAdapter{}
	repo := newFakeRepo()
	require.NoError(t, repo.CreateBinding(context.Background(), &types.IMUserBinding{
		ID: "b1", TenantID: 1, Platform: "wechat", IMUserID: "wx-1", UserID: "u1",
		ChannelID: "ch-2", Status: types.IMBindingStatusActive,
	}))
	ps := NewPushService(repo, stubChannels{
		a: fallback, ok: true, byID: map[string]Adapter{"ch-2": preferred},
	})
	ps.clock = func() time.Time { return time.Date(2026, 12, 9, 14, 0, 0, 0, time.Local) }
	audit := &recordingAudit{}
	ps.WithAudit(audit)

	require.NoError(t, ps.PushApproval(context.Background(), 1, "wechat", "wx-1", "待审批"))
	require.Equal(t, []string{"待审批"}, preferred.sent)
	require.Empty(t, fallback.sent, "命中绑定渠道时不得走平台默认渠道")
	require.Len(t, audit.entries, 1)
	require.Equal(t, "ch-2", audit.entries[0].ChannelID)
}

func TestPushFallsBackWhenBindingChannelOffline(t *testing.T) {
	fallback := &stubAdapter{}
	repo := newFakeRepo()
	require.NoError(t, repo.CreateBinding(context.Background(), &types.IMUserBinding{
		ID: "b1", TenantID: 1, Platform: "wechat", IMUserID: "wx-1", UserID: "u1",
		ChannelID: "ch-offline", Status: types.IMBindingStatusActive,
	}))
	ps := NewPushService(repo, stubChannels{a: fallback, ok: true})
	ps.clock = func() time.Time { return time.Date(2026, 12, 9, 14, 0, 0, 0, time.Local) }

	require.NoError(t, ps.PushApproval(context.Background(), 1, "wechat", "wx-1", "待审批"))
	require.Equal(t, []string{"待审批"}, fallback.sent)
}

func TestPushApprovalToUserLooksUpActiveBinding(t *testing.T) {
	a := &stubAdapter{}
	ps := boundPushService(t, a)

	require.NoError(t, ps.PushApprovalToUser(context.Background(), 1, "u1", "审批待办", types.PushRef{}))
	require.Equal(t, []string{"审批待办"}, a.sent)

	// 未绑定用户静默跳过。
	require.NoError(t, ps.PushApprovalToUser(context.Background(), 1, "nobody", "审批待办", types.PushRef{}))
	require.Equal(t, []string{"审批待办"}, a.sent)
}

// TestPushDedupeReleasesOnSendError 验证发送失败会归还占位，下一轮还能重试。
func TestPushDedupeReleasesOnSendError(t *testing.T) {
	a := &stubAdapter{err: errors.New("network down")}
	ps := boundPushService(t, a)
	ref := types.PushRef{SourceType: "sop_run", SourceID: "r1"}

	require.Error(t, ps.PushProgressWithRef(context.Background(), 1, "wechat", "wx-1", "进展", ref))
	a.err = nil
	require.NoError(t, ps.PushProgressWithRef(context.Background(), 1, "wechat", "wx-1", "进展", ref))
	require.Equal(t, []string{"进展"}, a.sent)
}
