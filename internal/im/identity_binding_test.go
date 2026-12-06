package im

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// TestWithIMIdentityBoundInjectsRealUser proves 方案 B: once an IM user has an
// active binding, the context carries the real web user identity (Caller +
// web_user Principal + ActingVia) instead of the synthetic system-<tenant>
// IM user, so downstream authorization sees the actual account.
func TestWithIMIdentityBoundInjectsRealUser(t *testing.T) {
	svc, _ := newBinding(t, true)
	s := &Service{binding: svc}
	code, _, err := svc.GenerateCode(context.Background(), 42, "user-a")
	require.NoError(t, err)
	res, err := svc.Consume(context.Background(), 42, string(PlatformWeChat), "wx-1", "ch-1", code)
	require.NoError(t, err)
	require.True(t, res.Bound)

	ctx := s.withIMIdentity(context.Background(),
		&IMChannel{ID: "ch-1", TenantID: 42}, &IncomingMessage{Platform: PlatformWeChat, UserID: "wx-1"})

	uid, ok := types.UserIDFromContext(ctx)
	require.True(t, ok)
	require.Equal(t, "user-a", uid) // 真实用户，而非 system-42
	require.False(t, types.IsSyntheticUserID(uid))

	p, ok := types.PrincipalFromContext(ctx)
	require.True(t, ok)
	require.Equal(t, types.PrincipalWebUser, p.Type)
	require.Equal(t, "user-a", p.ID)
	require.Equal(t, "im:ch-1", p.ActingVia)

	caller := types.CallerFromContext(ctx)
	require.Equal(t, uint64(42), caller.TenantID)
	require.Equal(t, "user-a", caller.UserID)
	require.Equal(t, types.TenantRoleContributor, caller.Role)

	require.True(t, types.IsMCPOAuthNonInteractive(ctx))
	require.Equal(t, types.TenantRoleContributor, types.TenantRoleFromContext(ctx))

	require.Equal(t, "im:ch-1", types.ActingViaFromContext(ctx))
}

// TestWithIMIdentityUnboundKeepsSynthetic guards the unbound path: without an
// active binding the context must stay byte-for-byte equivalent to the old
// behaviour (synthetic system-<tenant> user + im_user Principal).
func TestWithIMIdentityUnboundKeepsSynthetic(t *testing.T) {
	svc, _ := newBinding(t, true)
	s := &Service{binding: svc}
	ctx := s.withIMIdentity(context.Background(),
		&IMChannel{ID: "ch-1", TenantID: 42}, &IncomingMessage{Platform: PlatformWeChat, UserID: "wx-2"})

	uid, ok := types.UserIDFromContext(ctx)
	require.True(t, ok)
	require.Equal(t, "system-42", uid)
	require.True(t, types.IsSyntheticUserID(uid))

	p, ok := types.PrincipalFromContext(ctx)
	require.True(t, ok)
	require.Equal(t, types.PrincipalIMUser, p.Type)
	require.Equal(t, "42:ch-1:wechat:wx-2", p.ID)

	require.Equal(t, types.TenantRoleViewer, types.TenantRoleFromContext(ctx))
	require.Empty(t, types.ActingViaFromContext(ctx))
}
