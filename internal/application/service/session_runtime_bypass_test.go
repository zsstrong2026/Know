package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// TestRuntimeMayBypassAdminConsoleReadWebUserBoundIM guards 方案 B: a bound IM
// user runs as the real web_user, so the admin-only gate on channel sessions
// would otherwise lock it out of the IM session it is currently replying in.
// Only the narrow "web_user acting via im: + real IM platform" combination may
// bypass; everything else must stay closed.
func TestRuntimeMayBypassAdminConsoleReadWebUserBoundIM(t *testing.T) {
	// The IM runtime creates its session without an owner (repo.Get matches the
	// empty-owner row under the caller's tenant scope).
	session := &types.Session{ID: "s-1", TenantID: 42}

	tests := []struct {
		name       string
		ctx        context.Context
		imPlatform string
		want       bool
	}{
		{
			name: "bound IM user acting via its channel",
			ctx: types.WithPrincipal(context.Background(), types.Principal{
				Type: types.PrincipalWebUser, ID: "user-a", ActingVia: "im:ch-1",
			}),
			imPlatform: "wechat",
			want:       true,
		},
		{
			name: "web user acting in person has no IM bypass",
			ctx: types.WithPrincipal(context.Background(), types.Principal{
				Type: types.PrincipalWebUser, ID: "user-a",
			}),
			imPlatform: "wechat",
			want:       false,
		},
		{
			name: "IM attribution without an IM platform row stays closed",
			ctx: types.WithPrincipal(context.Background(), types.Principal{
				Type: types.PrincipalWebUser, ID: "user-a", ActingVia: "im:ch-1",
			}),
			imPlatform: "",
			want:       false,
		},
		{
			name: "non-IM acting-via does not open channel sessions",
			ctx: types.WithPrincipal(context.Background(), types.Principal{
				Type: types.PrincipalWebUser, ID: "user-a", ActingVia: "automation:a-1",
			}),
			imPlatform: "wechat",
			want:       false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, runtimeMayBypassAdminConsoleRead(tt.ctx, session, tt.imPlatform))
		})
	}
}
