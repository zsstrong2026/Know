package interfaces

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// UserProfileRepository 持久化用户画像 facet 与增量刷新状态。
type UserProfileRepository interface {
	// ListFacets 列出某域（domain 为空=全部）的 facet。status 为空时只返回非 archived。
	ListFacets(ctx context.Context, tenantID uint64, ownerID, domain, status string) ([]*types.ProfileFacet, error)
	// GetFacet 按 (tenant, owner, id) 取单条；不存在返回 (nil, nil)。
	GetFacet(ctx context.Context, tenantID uint64, ownerID, id string) (*types.ProfileFacet, error)
	// UpsertFacet 在同一 (tenant,owner,domain,key) 上 supersede：旧 live 行归档、新行插入，
	// 同一事务内完成；返回落库后的 facet。
	UpsertFacet(ctx context.Context, f *types.ProfileFacet) (*types.ProfileFacet, error)
	// UpdateFacetValue 用户手改：只改 value（及自定义条目的 label）/confidence/updated_from，不动证据与指纹。
	UpdateFacetValue(ctx context.Context, tenantID uint64, ownerID, id, label, valueJSON string) error
	// ArchiveFacet 归档一条（解绑/遗忘后不再读取）。
	ArchiveFacet(ctx context.Context, tenantID uint64, ownerID, id string, at time.Time) error
	// ConfirmFacet 用户确认 pending→active，并标记为手动维护（后续刷新不降级、不覆盖）。
	ConfirmFacet(ctx context.Context, tenantID uint64, ownerID, id string) error

	GetRefreshState(ctx context.Context, tenantID uint64, ownerID, source string) (*types.ProfileRefreshState, error)
	// EnsureRefreshState 取或创建。
	EnsureRefreshState(ctx context.Context, tenantID uint64, ownerID, source string) (*types.ProfileRefreshState, error)
	// MarkDirty 只置 dirty 标记（来源完成时调用）。
	MarkDirty(ctx context.Context, tenantID uint64, ownerID, source string) error
	// ClaimRefresh 认领一批 dirty 且租约过期的行（写 inflight_at=now）。
	ClaimRefresh(ctx context.Context, now time.Time, leaseTTL time.Duration, limit int) ([]*types.ProfileRefreshState, error)
	// ReleaseRefresh 刷新结束：refreshAt 非空则清 dirty、写 last_refresh_at 与聚合同步水位 cursor；
	// refreshAt 为空只清 inflight（保留 dirty，供下轮重试）。
	ReleaseRefresh(ctx context.Context, ids []string, refreshAt *time.Time, cursor string) error
}
