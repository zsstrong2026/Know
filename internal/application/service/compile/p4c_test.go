package compile

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type p4cFakeRepo struct {
	interfaces.CompileRepository
	spaces   map[uint64][]*types.CompileSpace
	assets   map[string]*types.CompileAsset
	revision map[string]*types.CompileAssetRevision
	entities []*types.CompileEntityRevision
}

func newP4CFakeRepo() *p4cFakeRepo {
	now := time.Now()
	space := &types.CompileSpace{
		ID: "space-1", TenantID: 10, Name: "产品编译空间",
		Visibility: types.CompileSpaceVisibilityWorkspace, CreatedBy: "u1",
	}
	asset := &types.CompileAsset{
		ID: "asset-1", TenantID: 10, SpaceID: space.ID, Kind: types.CompileAssetKindOntology,
		Name: "产品本体", Status: types.CompileAssetStatusPublished, CurrentVersion: 1,
		CreatedBy: "u1", UpdatedAt: now,
	}
	rev := &types.CompileAssetRevision{ID: "rev-1", TenantID: 10, AssetID: asset.ID, Version: 1}
	return &p4cFakeRepo{
		spaces:   map[uint64][]*types.CompileSpace{10: {space}},
		assets:   map[string]*types.CompileAsset{asset.ID: asset},
		revision: map[string]*types.CompileAssetRevision{asset.ID: rev},
		entities: []*types.CompileEntityRevision{{
			ID: "e1", AssetID: asset.ID, RevisionID: rev.ID, EntityType: "产品", Name: "产品A",
			Label: "产品A", StableKey: "product-a", Confidence: 0.9,
			SourceRefs: types.StringArray{"doc:d1|产品定价"}, ChunkRefs: types.StringArray{"c1"},
		}},
	}
}

func (r *p4cFakeRepo) ListSpaces(_ context.Context, tenantID uint64, _ string) ([]*types.CompileSpace, error) {
	return r.spaces[tenantID], nil
}

func (r *p4cFakeRepo) GetSpace(_ context.Context, tenantID uint64, id string) (*types.CompileSpace, error) {
	for _, space := range r.spaces[tenantID] {
		if space.ID == id {
			return space, nil
		}
	}
	return nil, repository.ErrCompileNotFound
}

func (r *p4cFakeRepo) ListAssets(_ context.Context, tenantID uint64, spaceID string) ([]*types.CompileAsset, error) {
	out := make([]*types.CompileAsset, 0)
	for _, asset := range r.assets {
		if asset.TenantID == tenantID && asset.SpaceID == spaceID {
			out = append(out, asset)
		}
	}
	return out, nil
}

func (r *p4cFakeRepo) ListSources(_ context.Context, _ uint64, _ string) ([]*types.CompileSource, error) {
	return nil, nil
}

func (r *p4cFakeRepo) ListSharedSpaceAccess(
	_ context.Context, _ uint64, _ string,
) ([]*types.CompileSpaceShareAccess, error) {
	return nil, nil
}

func (r *p4cFakeRepo) GetAsset(_ context.Context, tenantID uint64, id string) (*types.CompileAsset, error) {
	asset := r.assets[id]
	if asset == nil || asset.TenantID != tenantID {
		return nil, repository.ErrCompileNotFound
	}
	return asset, nil
}

func (r *p4cFakeRepo) GetAssetRevision(
	_ context.Context, tenantID uint64, assetID string, version int,
) (*types.CompileAssetRevision, error) {
	rev := r.revision[assetID]
	if rev == nil || rev.TenantID != tenantID || rev.Version != version {
		return nil, repository.ErrCompileNotFound
	}
	return rev, nil
}

func (r *p4cFakeRepo) ListEntitySnapshots(
	_ context.Context, _ uint64, _ string, _ string,
) ([]*types.CompileEntityRevision, error) {
	return r.entities, nil
}

func (r *p4cFakeRepo) ListRelationSnapshots(
	_ context.Context, _ uint64, _ string, _ string,
) ([]*types.CompileRelationRevision, error) {
	return nil, nil
}

func (r *p4cFakeRepo) ListEntities(
	_ context.Context, _ uint64, _ string, _ types.CompileInstanceFilter,
) ([]*types.CompileEntity, int64, error) {
	return nil, 0, nil
}

func (r *p4cFakeRepo) ListRelations(
	_ context.Context, _ uint64, _ string, _ types.CompileInstanceFilter,
) ([]*types.CompileRelation, int64, error) {
	return nil, 0, nil
}

func setupP4CMetricsService(t *testing.T) (*Service, *p4cFakeRepo, context.Context) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.CompileUsageEvent{}))
	metricsRepo := repository.NewCompileMetricsRepository(db)
	repo := newP4CFakeRepo()
	svc := &Service{repo: repo}
	svc.SetMetricsRepository(metricsRepo)
	ctx := p2bCtx(10, "u1", types.TenantRoleOwner)
	return svc, repo, ctx
}

func TestCompileMetricsEndToEndAggregation(t *testing.T) {
	svc, _, ctx := setupP4CMetricsService(t)
	restCtx := types.WithCompileUsageMeta(ctx, types.CompileUsageMeta{
		Source: types.CompileUsageSourceREST, ToolName: "query_asset",
	})
	// 成功命中
	resp, err := svc.QueryAsset(restCtx, "asset-1", &types.CompileQueryRequest{Query: "产品A"})
	require.NoError(t, err)
	require.Equal(t, 1, resp.TotalEntities)
	// Agent 工具查询：成功但无结果
	agentQueryCtx := types.WithCompileUsageMeta(ctx, types.CompileUsageMeta{
		Source: types.CompileUsageSourceAgent, ToolName: "compile_query_entities", SessionID: "sess-1",
	})
	_, err = svc.QueryAsset(agentQueryCtx, "asset-1", &types.CompileQueryRequest{Query: "不存在"})
	require.NoError(t, err)
	// Agent 工具调用（列表，空间维度不归属单个空间，只在租户级指标中计数）
	agentCtx := types.WithCompileUsageMeta(ctx, types.CompileUsageMeta{
		Source: types.CompileUsageSourceAgent, ToolName: "compile_list_assets", SessionID: "sess-1",
	})
	assets, err := svc.ListPublishedAssets(agentCtx, "")
	require.NoError(t, err)
	require.Len(t, assets, 1)
	// 无上下文来源的内部调用不记入指标
	_, err = svc.QueryAsset(ctx, "asset-1", &types.CompileQueryRequest{Query: "产品A"})
	require.NoError(t, err)
	// Agent 引用率两轮：命中且引用 / 命中但无引用
	require.NoError(t, svc.RecordAgentCompileTurn(ctx, "sess-1", true, true))
	require.NoError(t, svc.RecordAgentCompileTurn(ctx, "sess-1", true, false))

	metrics, err := svc.GetCompileMetrics(ctx, types.CompileMetricsQuery{SpaceID: "space-1", Days: 7})
	require.NoError(t, err)
	require.Equal(t, 2, metrics.QueryCount)
	require.InDelta(t, 1.0, metrics.SuccessRate, 1e-9)
	require.InDelta(t, 0.5, metrics.NoResultRate, 1e-4)
	require.GreaterOrEqual(t, metrics.AvgLatencyMs, 0.0)
	require.Len(t, metrics.BySource, 2)
	require.Len(t, metrics.ByTool, 2)
	require.Len(t, metrics.TopAssets, 1)
	require.Equal(t, "asset-1", metrics.TopAssets[0].AssetID)
	require.Equal(t, "产品本体", metrics.TopAssets[0].AssetName)
	require.Equal(t, 2, metrics.TopAssets[0].QueryCount)
	require.Equal(t, 2, metrics.AgentTurns)
	require.Equal(t, 2, metrics.AgentHitTurns)
	require.Equal(t, 1, metrics.AgentCitedTurns)
	require.Equal(t, 1, metrics.AgentNoCitationTurns)
	require.InDelta(t, 0.5, metrics.AgentCitationRate, 1e-9)
	require.NotNil(t, metrics.Quality)
	require.Equal(t, 1, metrics.Quality.AssetCount)

	// 租户级指标包含列表工具调用
	tenantMetrics, err := svc.GetCompileMetrics(ctx, types.CompileMetricsQuery{Days: 7})
	require.NoError(t, err)
	require.Equal(t, 3, tenantMetrics.QueryCount)
	require.Len(t, tenantMetrics.ByTool, 3)
	require.Len(t, tenantMetrics.Trend, 7)

	// 租户隔离：其他租户看不到租户 10 的事件
	otherCtx := p2bCtx(20, "u2", types.TenantRoleOwner)
	otherMetrics, err := svc.GetCompileMetrics(otherCtx, types.CompileMetricsQuery{Days: 7})
	require.NoError(t, err)
	require.Equal(t, 0, otherMetrics.QueryCount)
	require.Equal(t, 0, otherMetrics.AgentTurns)

	// 筛选来源
	onlyAgent, err := svc.GetCompileMetrics(ctx, types.CompileMetricsQuery{
		SpaceID: "space-1", Source: types.CompileUsageSourceAgent, Days: 7,
	})
	require.NoError(t, err)
	require.Equal(t, 1, onlyAgent.QueryCount)
}
