package compile

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

// p1bFakeRepo 只实现合并 / 拆分与增量计算用到的仓储方法，其余方法由内嵌接口兜底。
type p1bFakeRepo struct {
	interfaces.CompileRepository
	space     *types.CompileSpace
	asset     *types.CompileAsset
	entities  map[string]*types.CompileEntity
	relations map[string]*types.CompileRelation

	mergedTarget     *types.CompileEntity
	mergedDeleted    string
	mergedSavedRels  []*types.CompileRelation
	mergedDeletedRel []string
	createdEntity    *types.CompileEntity
	splitSavedRels   []*types.CompileRelation
	splitDeletedRels []string
}

func newP1BFakeRepo() *p1bFakeRepo {
	return &p1bFakeRepo{
		space:     &types.CompileSpace{ID: "space-1", TenantID: 1, Visibility: types.CompileSpaceVisibilityWorkspace},
		asset:     &types.CompileAsset{ID: "asset-1", TenantID: 1, SpaceID: "space-1", Kind: types.CompileAssetKindOntology},
		entities:  map[string]*types.CompileEntity{},
		relations: map[string]*types.CompileRelation{},
	}
}

func (r *p1bFakeRepo) GetSpace(context.Context, uint64, string) (*types.CompileSpace, error) {
	return r.space, nil
}

func (r *p1bFakeRepo) GetAsset(context.Context, uint64, string) (*types.CompileAsset, error) {
	return r.asset, nil
}

func (r *p1bFakeRepo) GetEntity(_ context.Context, _ uint64, id string) (*types.CompileEntity, error) {
	e, ok := r.entities[id]
	if !ok {
		return nil, repository.ErrCompileNotFound
	}
	return e, nil
}

func (r *p1bFakeRepo) ListEntities(
	_ context.Context, _ uint64, _ string, filter types.CompileInstanceFilter,
) ([]*types.CompileEntity, int64, error) {
	if filter.Page > 1 {
		return nil, int64(len(r.entities)), nil
	}
	out := make([]*types.CompileEntity, 0, len(r.entities))
	for _, e := range r.entities {
		out = append(out, e)
	}
	return out, int64(len(out)), nil
}

func (r *p1bFakeRepo) ListRelations(
	_ context.Context, _ uint64, _ string, filter types.CompileInstanceFilter,
) ([]*types.CompileRelation, int64, error) {
	if filter.Page > 1 {
		return nil, int64(len(r.relations)), nil
	}
	out := make([]*types.CompileRelation, 0, len(r.relations))
	for _, rel := range r.relations {
		out = append(out, rel)
	}
	return out, int64(len(out)), nil
}

func (r *p1bFakeRepo) ListEntitiesByStableKeys(
	_ context.Context, _ uint64, _ string, keys []string,
) ([]*types.CompileEntity, error) {
	want := map[string]struct{}{}
	for _, k := range keys {
		want[k] = struct{}{}
	}
	var out []*types.CompileEntity
	for _, e := range r.entities {
		if _, ok := want[e.StableKey]; ok {
			out = append(out, e)
		}
	}
	return out, nil
}

func (r *p1bFakeRepo) MergeEntityWorkspace(
	_ context.Context, _ uint64, target *types.CompileEntity, deleteEntityID string,
	relations []*types.CompileRelation, deleteRelationIDs []string,
) error {
	r.mergedTarget = target
	r.mergedDeleted = deleteEntityID
	r.mergedSavedRels = relations
	r.mergedDeletedRel = deleteRelationIDs
	return nil
}

func (r *p1bFakeRepo) SplitEntityWorkspace(
	_ context.Context, _ uint64, entity *types.CompileEntity,
	relations []*types.CompileRelation, deleteRelationIDs []string,
) error {
	r.createdEntity = entity
	r.splitSavedRels = relations
	r.splitDeletedRels = deleteRelationIDs
	return nil
}

func p1bCtx() context.Context {
	return context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
}

func TestDiffSourceDocsWatermark(t *testing.T) {
	now := time.Now()
	docs := []*compileSourceDoc{
		{Knowledge: &types.Knowledge{ID: "d1", UpdatedAt: now.Add(-2 * time.Hour)}}, // 未变更
		{Knowledge: &types.Knowledge{ID: "d2", UpdatedAt: now}},                     // 已更新
		{Knowledge: &types.Knowledge{ID: "d3", UpdatedAt: now}},                     // 新增
	}
	wm := types.CompileSourceWatermark{Docs: map[string]string{
		"d1": now.Add(-2 * time.Hour).Format(time.RFC3339Nano),
		"d2": now.Add(-3 * time.Hour).Format(time.RFC3339Nano),
	}}
	added, updated := diffSourceDocs(docs, wm)
	require.Len(t, added, 1)
	require.Equal(t, "d3", added[0].Knowledge.ID)
	require.Len(t, updated, 1)
	require.Equal(t, "d2", updated[0].Knowledge.ID)

	changed := appendUniqueDocs(added, updated)
	require.Len(t, changed, 2)
	require.Equal(t, "d3", changed[0].Knowledge.ID)
	require.Equal(t, "d2", changed[1].Knowledge.ID)

	require.Empty(t, decodeSourceWatermark(nil).Docs)
	require.True(t, decodeSourceWatermark(nil).Docs != nil)
}

func TestMergeEntitiesRewiresAndDedupesRelations(t *testing.T) {
	repo := newP1BFakeRepo()
	target := &types.CompileEntity{
		ID: "e-a", TenantID: 1, AssetID: "asset-1", StableKey: "product:a",
		EntityType: "Product", Name: "产品A", Label: "产品A",
		Properties:   mapToJSON(map[string]interface{}{"code": "A-1"}),
		ReviewStatus: types.CompileReviewStatusApproved,
	}
	source := &types.CompileEntity{
		ID: "e-b", TenantID: 1, AssetID: "asset-1", StableKey: "product:b",
		EntityType: "Product", Name: "产品B", Label: "产品B",
		Aliases:      types.StringArray{"B 别名"},
		Properties:   mapToJSON(map[string]interface{}{"code": "B-1", "extra": "yes"}),
		ReviewStatus: types.CompileReviewStatusApproved,
	}
	other := &types.CompileEntity{
		ID: "e-c", TenantID: 1, AssetID: "asset-1", StableKey: "product:c",
		EntityType: "Product", Name: "产品C", Label: "产品C",
	}
	repo.entities = map[string]*types.CompileEntity{"e-a": target, "e-b": source, "e-c": other}
	// r-dup: B -> C，合并后与已有 A -> C 重复，应合并证据并删除 r-dup
	repo.relations["r-dup"] = &types.CompileRelation{
		ID: "r-dup", TenantID: 1, AssetID: "asset-1", StableKey: "product_linked|product:b->product:c",
		RelationType: "product_linked", SourceEntityID: "e-b", TargetEntityID: "e-c",
		ChunkRefs: types.StringArray{"chunk-b"}, ReviewStatus: types.CompileReviewStatusApproved,
	}
	// r-keep: A -> C 已存在，接收 r-dup 的证据
	repo.relations["r-keep"] = &types.CompileRelation{
		ID: "r-keep", TenantID: 1, AssetID: "asset-1", StableKey: "product_linked|product:a->product:c",
		RelationType: "product_linked", SourceEntityID: "e-a", TargetEntityID: "e-c",
		ChunkRefs: types.StringArray{"chunk-a"}, ReviewStatus: types.CompileReviewStatusApproved,
	}
	// r-move: C -> B，合并后应重连为 C -> A
	repo.relations["r-move"] = &types.CompileRelation{
		ID: "r-move", TenantID: 1, AssetID: "asset-1", StableKey: "product_linked|product:c->product:b",
		RelationType: "product_linked", SourceEntityID: "e-c", TargetEntityID: "e-b",
		ReviewStatus: types.CompileReviewStatusApproved,
	}

	svc := &Service{repo: repo}
	resp, err := svc.MergeEntities(p1bCtx(), "asset-1", &types.MergeCompileEntitiesRequest{
		SourceEntityID: "e-b", TargetEntityID: "e-a",
	})
	require.NoError(t, err)
	require.Equal(t, 1, resp.MovedRelations)
	require.Equal(t, 1, resp.MergedRelations)
	require.Equal(t, "e-b", repo.mergedDeleted)
	require.Equal(t, types.CompileReviewStatusPending, resp.Entity.ReviewStatus)
	require.Contains(t, resp.Entity.ReviewNote, "合并自 产品B")
	require.Contains(t, resp.Entity.Aliases, "产品B")
	require.Contains(t, resp.Entity.Aliases, "B 别名")
	// 目标已有属性优先，来源缺失属性补齐
	props := decodeStringMap(resp.Entity.Properties)
	require.Equal(t, "A-1", props["code"])
	require.Equal(t, "yes", props["extra"])

	require.Equal(t, []string{"r-dup"}, repo.mergedDeletedRel)
	byID := map[string]*types.CompileRelation{}
	for _, rel := range repo.mergedSavedRels {
		byID[rel.ID] = rel
	}
	require.Contains(t, byID["r-keep"].ChunkRefs, "chunk-b")
	require.Equal(t, "product_linked|product:c->product:a", byID["r-move"].StableKey)
	require.Equal(t, "e-a", byID["r-move"].TargetEntityID)
}

func TestSplitEntityCreatesEntityAndMovesRelation(t *testing.T) {
	repo := newP1BFakeRepo()
	orig := &types.CompileEntity{
		ID: "e-a", TenantID: 1, AssetID: "asset-1", StableKey: "product:a",
		EntityType: "Product", Name: "产品A", Label: "产品A",
		SourceRefs: types.StringArray{"doc:1|定价"},
		ChunkRefs:  types.StringArray{"chunk-1"},
		Confidence: 0.9, ReviewStatus: types.CompileReviewStatusApproved,
	}
	other := &types.CompileEntity{
		ID: "e-c", TenantID: 1, AssetID: "asset-1", StableKey: "product:c",
		EntityType: "Product", Name: "产品C", Label: "产品C",
	}
	repo.entities = map[string]*types.CompileEntity{"e-a": orig, "e-c": other}
	repo.relations["r-1"] = &types.CompileRelation{
		ID: "r-1", TenantID: 1, AssetID: "asset-1", StableKey: "product_linked|product:a->product:c",
		RelationType: "product_linked", SourceEntityID: "e-a", TargetEntityID: "e-c",
		ReviewStatus: types.CompileReviewStatusApproved,
	}

	svc := &Service{repo: repo}
	resp, err := svc.SplitEntity(p1bCtx(), "asset-1", &types.SplitCompileEntityRequest{
		EntityID: "e-a", Name: "产品A-新", RelationIDs: []string{"r-1"},
	})
	require.NoError(t, err)
	require.Equal(t, "e-a", orig.ID)
	require.Equal(t, "产品A-新", resp.Entity.Name)
	require.NotNil(t, repo.createdEntity)
	require.Equal(t, "产品A-新", repo.createdEntity.Name)
	require.Equal(t, "Product", repo.createdEntity.EntityType)
	require.Equal(t, types.CompileReviewStatusPending, repo.createdEntity.ReviewStatus)
	require.Equal(t, []string{"chunk-1"}, []string(repo.createdEntity.ChunkRefs))
	require.Len(t, repo.splitSavedRels, 1)
	moved := repo.splitSavedRels[0]
	require.Equal(t, repo.createdEntity.ID, moved.SourceEntityID)
	require.Equal(t, CompileEntityStableKey("Product", "产品A-新"), repo.createdEntity.StableKey)
	require.Equal(t, CompileRelationStableKey("product_linked", repo.createdEntity.StableKey, other.StableKey), moved.StableKey)

	// 同名实体已存在时拒绝拆分
	ctx := p1bCtx()
	repo.entities["dup"] = &types.CompileEntity{ID: "dup", StableKey: CompileEntityStableKey("Product", "产品C")}
	_, err = svc.SplitEntity(ctx, "asset-1", &types.SplitCompileEntityRequest{EntityID: "e-a", Name: "产品C"})
	require.Error(t, err)
	var appErr interface{ Error() string }
	require.True(t, errors.As(err, &appErr))
	require.True(t, strings.Contains(err.Error(), "already exists"))
}
