package im

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// stubAdapter records what PushService sends so a test can assert on content
// without a real platform. It implements the full Adapter interface; the
// callback methods are unused by the push path.
type stubAdapter struct {
	sent []string
	err  error
}

func (s *stubAdapter) Platform() Platform { return PlatformWeChat }

func (s *stubAdapter) SendReply(_ context.Context, _ *IncomingMessage, reply *ReplyMessage) error {
	if s.err != nil {
		return s.err
	}
	s.sent = append(s.sent, reply.Content)
	return nil
}

func (s *stubAdapter) VerifyCallback(*gin.Context) error                    { return nil }
func (s *stubAdapter) ParseCallback(*gin.Context) (*IncomingMessage, error) { return nil, nil }
func (s *stubAdapter) HandleURLVerification(*gin.Context) bool              { return false }

// stubChannels answers ChannelAdapter with a fixed adapter, decoupled from any
// running *im.Service.
type stubChannels struct {
	a  Adapter
	ok bool
}

func (c stubChannels) ChannelAdapter(context.Context, uint64, string) (Adapter, bool) {
	return c.a, c.ok
}

func TestPushTextSendsToBoundUser(t *testing.T) {
	repo := newFakeRepo()
	require.NoError(t, repo.CreateBinding(context.Background(), &types.IMUserBinding{
		ID: "b1", TenantID: 1, Platform: "wechat", IMUserID: "wx-1", UserID: "u1",
		Status: types.IMBindingStatusActive,
	}))
	a := &stubAdapter{}
	ps := NewPushService(repo, stubChannels{a: a, ok: true})

	require.NoError(t, ps.PushText(context.Background(), 1, "wechat", "wx-1", "hello"))
	require.Equal(t, []string{"hello"}, a.sent)
}

func TestPushTextNoBindingNoSend(t *testing.T) {
	a := &stubAdapter{}
	ps := NewPushService(newFakeRepo(), stubChannels{a: a, ok: true})

	require.NoError(t, ps.PushText(context.Background(), 1, "wechat", "wx-9", "x"))
	require.Empty(t, a.sent)
}

// TestPushTextNoChannelNoSend covers a bound user on an instance that owns no
// adapter for the platform: the push is skipped, not treated as a failure.
func TestPushTextNoChannelNoSend(t *testing.T) {
	repo := newFakeRepo()
	require.NoError(t, repo.CreateBinding(context.Background(), &types.IMUserBinding{
		ID: "b1", TenantID: 1, Platform: "wechat", IMUserID: "wx-1", UserID: "u1",
		Status: types.IMBindingStatusActive,
	}))
	a := &stubAdapter{}
	ps := NewPushService(repo, stubChannels{a: a, ok: false})

	require.NoError(t, ps.PushText(context.Background(), 1, "wechat", "wx-1", "hello"))
	require.Empty(t, a.sent)
}

// TestPushTextTokenExpired maps the WeChat credential-death responses onto the
// sentinel so callers can notify an administrator.
func TestPushTextTokenExpired(t *testing.T) {
	for _, msg := range []string{"errcode -14: invalid token", "session timeout"} {
		repo := newFakeRepo()
		require.NoError(t, repo.CreateBinding(context.Background(), &types.IMUserBinding{
			ID: "b1", TenantID: 1, Platform: "wechat", IMUserID: "wx-1", UserID: "u1",
			Status: types.IMBindingStatusActive,
		}))
		ps := NewPushService(repo, stubChannels{a: &stubAdapter{err: errors.New(msg)}, ok: true})
		require.ErrorIs(t, ps.PushText(context.Background(), 1, "wechat", "wx-1", "x"), ErrWeChatTokenExpired)
	}
}
