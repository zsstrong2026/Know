package compile

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

// p1cFakeRepo 只实现图谱资产与图谱视图用到的仓储方法。
type p1cFakeRepo struct {
	interfaces.CompileRepository
	space      *types.CompileSpace
	assets     map[string]*types.CompileAsset
	entities   []*types.CompileEntity
	relations  []*types.CompileRelation
	lastFilter types.CompileInstanceFilter
}

func newP1CFakeRepo() *p1cFakeRepo {
	return &p1cFakeRepo{
		space:  &types.CompileSpace{ID: "space-1", TenantID: 1, Name: "测试空间", Visibility: types.CompileSpaceVisibilityWorkspace},
		assets: map[string]*types.CompileAsset{},
	}
}

func (r *p1cFakeRepo) GetSpace(context.Context, uint64, string) (*types.CompileSpace, error) {
	return r.space, nil
}

func (r *p1cFakeRepo) GetAsset(_ context.Context, _ uint64, id string) (*types.CompileAsset, error) {
	a, ok := r.assets[id]
	if !ok {
		return nil, repository.ErrCompileNotFound
	}
	return a, nil
}

func (r *p1cFakeRepo) ListAssets(_ context.Context, _ uint64, _ string) ([]*types.CompileAsset, error) {
	out := make([]*types.CompileAsset, 0, len(r.assets))
	for _, a := range r.assets {
		out = append(out, a)
	}
	return out, nil
}

func (r *p1cFakeRepo) CreateAsset(_ context.Context, asset *types.CompileAsset) error {
	r.assets[asset.ID] = asset
	return nil
}

func (r *p1cFakeRepo) ListSources(context.Context, uint64, string) ([]*types.CompileSource, error) {
	return nil, nil
}

func (r *p1cFakeRepo) ListEntities(
	_ context.Context, _ uint64, _ string, filter types.CompileInstanceFilter,
) ([]*types.CompileEntity, int64, error) {
	r.lastFilter = filter
	if filter.Page > 1 {
		return nil, int64(len(r.entities)), nil
	}
	return r.entities, int64(len(r.entities)), nil
}

func (r *p1cFakeRepo) ListRelations(
	_ context.Context, _ uint64, _ string, filter types.CompileInstanceFilter,
) ([]*types.CompileRelation, int64, error) {
	if filter.Page > 1 {
		return nil, int64(len(r.relations)), nil
	}
	return r.relations, int64(len(r.relations)), nil
}

func TestEnsureGraphAssetCreatesAndReuses(t *testing.T) {
	repo := newP1CFakeRepo()
	svc := &Service{repo: repo}
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))

	asset, err := svc.ensureGraphAsset(ctx, repo.space, &types.CreateCompileRunRequest{Prompt: "构建产品图谱"})
	require.NoError(t, err)
	require.Equal(t, types.CompileAssetKindKnowledgeGraph, asset.Kind)
	require.Contains(t, asset.Name, "知识图谱")
	require.Equal(t, types.CompileAssetStatusDraft, asset.Status)

	// 再次构建复用同一图谱资产
	again, err := svc.ensureGraphAsset(ctx, repo.space, &types.CreateCompileRunRequest{})
	require.NoError(t, err)
	require.Equal(t, asset.ID, again.ID)

	// 显式目标必须是 knowledge_graph 资产
	other := &types.CompileAsset{ID: "ontology-1", SpaceID: repo.space.ID, Kind: types.CompileAssetKindOntology}
	repo.assets[other.ID] = other
	_, err = svc.ensureGraphAsset(ctx, repo.space, &types.CreateCompileRunRequest{TargetAssetID: other.ID})
	require.Error(t, err)
	require.Contains(t, err.Error(), "knowledge_graph")
}

func TestGetAssetGraphBuildsNodesEdgesAndDegrees(t *testing.T) {
	repo := newP1CFakeRepo()
	asset := &types.CompileAsset{
		ID: "graph-1", TenantID: 1, SpaceID: "space-1",
		Kind: types.CompileAssetKindKnowledgeGraph, Name: "产品图谱",
	}
	repo.assets[asset.ID] = asset
	mkEntity := func(id, typ, name string) *types.CompileEntity {
		return &types.CompileEntity{
			ID: id, AssetID: asset.ID, StableKey: CompileEntityStableKey(typ, name),
			EntityType: typ, Name: name, Label: name, Properties: types.JSON(`{}`),
			ReviewStatus: types.CompileReviewStatusApproved,
		}
	}
	repo.entities = []*types.CompileEntity{
		mkEntity("e1", "产品", "产品A"),
		mkEntity("e2", "价格", "100元/月"),
		mkEntity("e3", "企业", "客户甲"),
	}
	repo.relations = []*types.CompileRelation{
		{ID: "r1", AssetID: asset.ID, StableKey: "has_price|a", RelationType: "has_price", SourceEntityID: "e1", TargetEntityID: "e2"},
		{ID: "r2", AssetID: asset.ID, StableKey: "priced_for|a", RelationType: "priced_for", SourceEntityID: "e2", TargetEntityID: "e3"},
		// 悬空关系：端点不在实体集合中，应被过滤
		{ID: "r3", AssetID: asset.ID, StableKey: "dangling|x", RelationType: "dangling", SourceEntityID: "e1", TargetEntityID: "missing"},
	}
	svc := &Service{repo: repo}
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))

	resp, err := svc.GetAssetGraph(ctx, asset.ID, types.CompileGraphQuery{Status: types.CompileReviewStatusApproved})
	require.NoError(t, err)
	require.Equal(t, types.CompileReviewStatusApproved, repo.lastFilter.Status)
	require.Len(t, resp.Nodes, 3)
	require.Len(t, resp.Edges, 2)
	require.Equal(t, 3, resp.TotalNodes)
	// 限流截断：按类型 + 稳定键排序后取前 2 个节点，仅保留两端都在集合内的边
	limited, err := svc.GetAssetGraph(ctx, asset.ID, types.CompileGraphQuery{Limit: 2})
	require.NoError(t, err)
	require.Len(t, limited.Nodes, 2)
	require.LessOrEqual(t, len(limited.Edges), 1)
	degree := map[string]int{}
	for _, n := range resp.Nodes {
		degree[n.ID] = n.Degree
	}
	require.Equal(t, 1, degree["e1"])
	require.Equal(t, 2, degree["e2"])
	require.Equal(t, 1, degree["e3"])

	// Schema 资产不支持图谱视图
	schemaAsset := &types.CompileAsset{ID: "schema-1", SpaceID: "space-1", Kind: types.CompileAssetKindOntologySchema}
	repo.assets[schemaAsset.ID] = schemaAsset
	_, err = svc.GetAssetGraph(ctx, schemaAsset.ID, types.CompileGraphQuery{})
	require.Error(t, err)
}

func TestGraphTemplatePromptAndInstanceKinds(t *testing.T) {
	require.NotEmpty(t, graphBuildPrompt)
	require.Contains(t, graphBuildPrompt, `"entities"`)
	require.True(t, isCompileInstanceKind(types.CompileAssetKindKnowledgeGraph))
	require.True(t, isCompileInstanceKind(types.CompileAssetKindOntology))
	require.False(t, isCompileInstanceKind(types.CompileAssetKindOntologySchema))
}
