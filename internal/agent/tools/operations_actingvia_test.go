package tools

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// TestOperationIdentityWithheldWhenActingVia covers the IM identity binding
// gate: a bound IM user answers as the real web_user principal, but the run is
// acting via IM, so the operations management tools stay withheld.
func TestOperationIdentityWithheldWhenActingVia(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	ctx = context.WithValue(ctx, types.UserIDContextKey, "user-a")
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "user-a"})
	ctx = types.WithCaller(ctx, types.Caller{TenantID: 1, UserID: "user-a", Role: types.TenantRoleContributor})
	ctx = types.WithAuditAgentAction(ctx, types.AuditAgentAction{ActingVia: "im:ch-1"})

	_, ok := OperationIdentityFromContext(ctx)
	require.False(t, ok)
}

// TestOperationIdentityAllowedWithoutActingVia keeps the in-person web user
// path working.
func TestOperationIdentityAllowedWithoutActingVia(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	ctx = context.WithValue(ctx, types.UserIDContextKey, "user-a")
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "user-a"})
	ctx = types.WithCaller(ctx, types.Caller{TenantID: 1, UserID: "user-a", Role: types.TenantRoleContributor})

	_, ok := OperationIdentityFromContext(ctx)
	require.True(t, ok)
}
