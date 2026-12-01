package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// 检索租户信息必须真的进到 ctx：深层检索工具只认 TenantInfoFromContext，
// 缺了它会以 "tenant information missing in context" 失败。
func TestWithRetrievalTenantInfoInjectsTenant(t *testing.T) {
	tenant := &types.Tenant{ID: 10000}

	got := withRetrievalTenantInfo(context.Background(), tenant, 10000)

	fromCtx, ok := types.TenantInfoFromContext(got)
	require.True(t, ok, "retrieval tenant info must reach the context")
	require.Equal(t, uint64(10000), fromCtx.ID)
}

// 同一租户已经在 ctx 里时不覆盖：保留调用方带来的完整配置（引擎、检索参数）。
func TestWithRetrievalTenantInfoKeepsExistingTenant(t *testing.T) {
	existing := &types.Tenant{ID: 7, Name: "existing"}
	ctx := context.WithValue(context.Background(), types.TenantInfoContextKey, existing)

	got := withRetrievalTenantInfo(ctx, &types.Tenant{ID: 7}, 7)

	fromCtx, ok := types.TenantInfoFromContext(got)
	require.True(t, ok)
	require.Same(t, existing, fromCtx, "an existing same-tenant value must not be replaced")
}

// ctx 里是另一个租户时必须换成检索租户：共享 Agent 场景下检索在 Agent 所属空间执行。
func TestWithRetrievalTenantInfoReplacesOtherTenant(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.TenantInfoContextKey,
		&types.Tenant{ID: 1, Name: "caller"})

	got := withRetrievalTenantInfo(ctx, &types.Tenant{ID: 2, Name: "agent owner"}, 2)

	fromCtx, ok := types.TenantInfoFromContext(got)
	require.True(t, ok)
	require.Equal(t, uint64(2), fromCtx.ID)
}

// nil 租户不改动 ctx：调用方没有可注入的信息时保持原样。
func TestWithRetrievalTenantInfoIgnoresNilTenant(t *testing.T) {
	ctx := context.Background()

	require.Equal(t, ctx, withRetrievalTenantInfo(ctx, nil, 3))
}
