package compile

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

// p2cFakeRepo 覆盖 Neo4j 同步与 Wiki 输入测试所需的仓储方法。
type p2cFakeRepo struct {
	interfaces.CompileRepository
	space     *types.CompileSpace
	assets    map[string]*types.CompileAsset
	sources   []*types.CompileSource
	revision  *types.CompileAssetRevision
	entities  []*types.CompileEntityRevision
	relations []*types.CompileRelationRevision
	created   []*types.CompileSource
	updated   []*types.CompileAsset
}

func newP2CFakeRepo() *p2cFakeRepo {
	return &p2cFakeRepo{
		space:  &types.CompileSpace{ID: "space-1", TenantID: 1, Name: "测试空间", Visibility: types.CompileSpaceVisibilityWorkspace, CreatedBy: "u1"},
		assets: map[string]*types.CompileAsset{},
	}
}

func p2cCtx() context.Context {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	return types.WithCaller(ctx, types.Caller{TenantID: 1, UserID: "u1", Role: types.TenantRoleOwner})
}

func (r *p2cFakeRepo) GetSpace(context.Context, uint64, string) (*types.CompileSpace, error) {
	return r.space, nil
}

func (r *p2cFakeRepo) GetAsset(_ context.Context, _ uint64, id string) (*types.CompileAsset, error) {
	asset, ok := r.assets[id]
	if !ok {
		return nil, repository.ErrCompileNotFound
	}
	return asset, nil
}

func (r *p2cFakeRepo) UpdateAsset(_ context.Context, asset *types.CompileAsset) error {
	r.updated = append(r.updated, asset)
	return nil
}

func (r *p2cFakeRepo) GetAssetRevision(context.Context, uint64, string, int) (*types.CompileAssetRevision, error) {
	return r.revision, nil
}

func (r *p2cFakeRepo) ListEntitySnapshots(context.Context, uint64, string, string) ([]*types.CompileEntityRevision, error) {
	return r.entities, nil
}

func (r *p2cFakeRepo) ListRelationSnapshots(context.Context, uint64, string, string) ([]*types.CompileRelationRevision, error) {
	return r.relations, nil
}

func (r *p2cFakeRepo) ListSources(context.Context, uint64, string) ([]*types.CompileSource, error) {
	return r.sources, nil
}

func (r *p2cFakeRepo) CreateSource(_ context.Context, source *types.CompileSource) error {
	r.created = append(r.created, source)
	return nil
}

type p2cFakeKBService struct {
	interfaces.KnowledgeBaseService
	kbs map[string]*types.KnowledgeBase
}

func (s *p2cFakeKBService) GetKnowledgeBaseByID(_ context.Context, id string) (*types.KnowledgeBase, error) {
	if kb, ok := s.kbs[id]; ok {
		return kb, nil
	}
	return nil, errors.New("kb not found")
}

type p2cFakeChunkRepo struct {
	interfaces.ChunkRepository
	chunks []*types.Chunk
}

func (r *p2cFakeChunkRepo) ListChunksByIDOnly(context.Context, []string) ([]*types.Chunk, error) {
	return r.chunks, nil
}

type p2cFakeWikiProvider struct {
	pages map[string]*types.WikiPage
}

func (p *p2cFakeWikiProvider) GetPageBySlug(_ context.Context, _ string, slug string) (*types.WikiPage, error) {
	if page, ok := p.pages[slug]; ok {
		return page, nil
	}
	return nil, errors.New("page not found")
}

func (p *p2cFakeWikiProvider) ListAllPages(_ context.Context, _ string) ([]*types.WikiPage, error) {
	out := make([]*types.WikiPage, 0, len(p.pages))
	for _, page := range p.pages {
		out = append(out, page)
	}
	return out, nil
}

type p2cFakeGraphSyncer struct {
	syncCalls   int
	deleteCalls int
	lastKBIDs   []string
	lastNodes   []*types.CompileGraphSyncNode
	lastRels    []*types.CompileGraphSyncRelation
	err         error
}

func (s *p2cFakeGraphSyncer) SyncCompileGraph(
	_ context.Context, _ string, kbIDs []string,
	nodes []*types.CompileGraphSyncNode, relations []*types.CompileGraphSyncRelation,
) error {
	s.syncCalls++
	s.lastKBIDs = kbIDs
	s.lastNodes = nodes
	s.lastRels = relations
	return s.err
}

func (s *p2cFakeGraphSyncer) DeleteCompileGraph(context.Context, string) error {
	s.deleteCalls++
	return nil
}

func newSyncTestService() (*Service, *p2cFakeRepo, *p2cFakeGraphSyncer) {
	repo := newP2CFakeRepo()
	now := time.Now()
	asset := &types.CompileAsset{
		ID: "asset-1", TenantID: 1, SpaceID: "space-1", Kind: types.CompileAssetKindKnowledgeGraph,
		Status: types.CompileAssetStatusPublished, CurrentVersion: 1, PublishedAt: &now,
		SourceRefs: types.StringArray{"kb:kb-1", "doc:d1|文档1"},
	}
	repo.assets[asset.ID] = asset
	repo.revision = &types.CompileAssetRevision{ID: "rev-1", AssetID: asset.ID, Version: 1}
	repo.entities = []*types.CompileEntityRevision{
		{
			ID: "e1", AssetID: asset.ID, StableKey: "产品:产品A", EntityType: "产品", Name: "产品A",
			Properties: types.JSON(`{"price":"100元/月"}`), Confidence: 0.95,
			SourceRefs: types.StringArray{"doc:d1|文档1"}, ChunkRefs: types.StringArray{"c1", "c2"},
		},
		{
			ID: "e2", AssetID: asset.ID, StableKey: "套餐:基础版", EntityType: "套餐", Name: "基础版",
			Properties: types.JSON(`{"price":"100元/月"}`), Confidence: 0.9,
			SourceRefs: types.StringArray{"doc:d1|文档1"}, ChunkRefs: types.StringArray{"c2"},
		},
	}
	repo.relations = []*types.CompileRelationRevision{
		{
			ID: "r1", AssetID: asset.ID, StableKey: "has_package|a", RelationType: "has_package",
			SourceEntityKey: "产品:产品A", TargetEntityKey: "套餐:基础版",
		},
	}
	syncer := &p2cFakeGraphSyncer{}
	svc := &Service{
		repo:        repo,
		graphSyncer: syncer,
		kbService: &p2cFakeKBService{kbs: map[string]*types.KnowledgeBase{
			"kb-1": {ID: "kb-1", TenantID: 1, Type: types.KnowledgeBaseTypeDocument},
		}},
		chunkRepo: &p2cFakeChunkRepo{chunks: []*types.Chunk{
			{ID: "c1", KnowledgeID: "d1"},
			{ID: "c2", KnowledgeID: "d1"},
		}},
	}
	return svc, repo, syncer
}

func TestSyncAssetToNeo4j(t *testing.T) {
	svc, repo, syncer := newSyncTestService()
	ctx := p2cCtx()

	// 未开启 NEO4J_ENABLE 时拒绝
	t.Setenv("NEO4J_ENABLE", "false")
	_, err := svc.SyncAssetToNeo4j(ctx, "asset-1")
	require.Error(t, err)
	require.Equal(t, 0, syncer.syncCalls)

	t.Setenv("NEO4J_ENABLE", "true")
	resp, err := svc.SyncAssetToNeo4j(ctx, "asset-1")
	require.NoError(t, err)
	require.True(t, resp.Synced)
	require.Equal(t, 2, resp.Nodes)
	require.Equal(t, 1, resp.Relations)
	require.Equal(t, []string{"kb-1"}, resp.KnowledgeBases)
	require.Equal(t, 1, syncer.syncCalls)
	require.Equal(t, []string{"kb-1"}, syncer.lastKBIDs)
	require.Len(t, syncer.lastNodes, 2)
	require.Equal(t, "d1", syncer.lastNodes[0].KnowledgeID)
	require.Equal(t, "产品", syncer.lastNodes[0].EntityType)
	require.Contains(t, syncer.lastNodes[0].Attributes, "price: 100元/月")
	require.Equal(t, []string{"c1", "c2"}, syncer.lastNodes[0].Chunks)
	require.Len(t, syncer.lastRels, 1)
	require.Equal(t, "has_package", syncer.lastRels[0].RelationType)
	require.Equal(t, "产品A", syncer.lastRels[0].SourceName)
	require.Equal(t, "基础版", syncer.lastRels[0].TargetName)

	// 未发布资产不允许同步
	asset := repo.assets["asset-1"]
	asset.Status = types.CompileAssetStatusDraft
	_, err = svc.SyncAssetToNeo4j(ctx, "asset-1")
	require.Error(t, err)
	require.Contains(t, err.Error(), "publish")

	// 下线资产时清理已同步图谱
	asset.Status = types.CompileAssetStatusPublished
	_, err = svc.OfflineAsset(ctx, "asset-1")
	require.NoError(t, err)
	require.Equal(t, 1, syncer.deleteCalls)
}

func TestWikiCompileInputResolutionAndValidation(t *testing.T) {
	svc, repo, _ := newSyncTestService()
	ctx := p2cCtx()
	page := &types.WikiPage{
		ID: "p1", TenantID: 1, KnowledgeBaseID: "kb-1", Slug: "entity/产品A", Title: "产品A",
		PageType: types.WikiPageTypeEntity, Status: types.WikiPageStatusPublished, Version: 2,
		Content: "产品A是标准版产品。\n\n提供基础版与专业版。", Summary: "产品A摘要",
		CategoryPath: types.StringArray{"产品"},
	}
	page2 := &types.WikiPage{
		ID: "p2", TenantID: 1, KnowledgeBaseID: "kb-1", Slug: "concept/定价", Title: "定价",
		PageType: types.WikiPageTypeConcept, Status: types.WikiPageStatusPublished, Version: 1,
		Content: "定价策略说明", CategoryPath: types.StringArray{"概念"},
	}
	svc.wikiRepo = &p2cFakeWikiProvider{pages: map[string]*types.WikiPage{
		page.Slug: page, page2.Slug: page2,
	}}
	svc.kbService = &p2cFakeKBService{kbs: map[string]*types.KnowledgeBase{
		"kb-1": {
			ID: "kb-1", TenantID: 1, Type: types.KnowledgeBaseTypeDocument,
			IndexingStrategy: types.IndexingStrategy{WikiEnabled: true},
		},
	}}
	repo.sources = []*types.CompileSource{{
		ID: "src-1", TenantID: 1, SpaceID: "space-1", KBID: "kb-1",
		ScopeType: types.CompileScopeTypeWiki, ScopeIDs: types.StringArray{"entity/产品A"},
	}}
	docs, err := svc.resolveSourceDocs(ctx, "space-1")
	require.NoError(t, err)
	require.Len(t, docs, 1)
	require.NotNil(t, docs[0].WikiPage)
	require.Equal(t, "wiki:"+page.ID, docs[0].Knowledge.ID)
	require.Equal(t, "wiki:kb-1:entity/产品A@v2|产品A", compileSourceDocRefFor(docs[0]))
	chunks, err := svc.loadSourceDocChunks(ctx, docs[0])
	require.NoError(t, err)
	require.NotEmpty(t, chunks)
	require.True(t, len(chunks) >= 2)
	require.Equal(t, "wp-"+page.ID+"-0", chunks[0].ID)
	require.Equal(t, types.ChunkTypeWikiPage, chunks[0].ChunkType)

	// 目录范围命中 CategoryPath 下的页面
	repo.sources[0].ScopeIDs = types.StringArray{"概念"}
	docs, err = svc.resolveSourceDocs(ctx, "space-1")
	require.NoError(t, err)
	require.Len(t, docs, 1)
	require.Equal(t, "p2", docs[0].WikiPage.ID)

	// AddSource 校验：wiki 范围命中、未知 slug 拒绝、未启用 wiki 拒绝
	req := &types.AddCompileSourceRequest{KBID: "kb-1", ScopeType: types.CompileScopeTypeWiki, ScopeIDs: []string{"entity/产品A"}}
	created, err := svc.AddSource(ctx, "space-1", req)
	require.NoError(t, err)
	require.Equal(t, types.CompileScopeTypeWiki, created.ScopeType)
	_, err = svc.AddSource(ctx, "space-1", &types.AddCompileSourceRequest{
		KBID: "kb-1", ScopeType: types.CompileScopeTypeWiki, ScopeIDs: []string{"entity/不存在"},
	})
	require.Error(t, err)
	svc.kbService = &p2cFakeKBService{kbs: map[string]*types.KnowledgeBase{
		"kb-1": {ID: "kb-1", TenantID: 1, Type: types.KnowledgeBaseTypeDocument},
	}}
	_, err = svc.AddSource(ctx, "space-1", req)
	require.Error(t, err)

	// Wiki 来源状态：页面版本变化标记已过期，页面缺失标记来源缺失
	now := time.Now()
	asset := &types.CompileAsset{
		ID: "asset-w", TenantID: 1, SpaceID: "space-1", Kind: types.CompileAssetKindOntology,
		Status: types.CompileAssetStatusPublished, PublishedAt: &now,
		SourceRefs: types.StringArray{"wiki:kb-1:entity/产品A@v2|产品A", "wiki:kb-1:concept/缺失@v1|缺失"},
	}
	svc.wikiRepo = &p2cFakeWikiProvider{pages: map[string]*types.WikiPage{
		page.Slug: {ID: "p1", Slug: page.Slug, Version: 3},
	}}
	require.NoError(t, svc.refreshSourceState(ctx, asset))
	state := decodeSourceState(t, asset)
	require.Contains(t, state.MissingDocs, "wiki:kb-1:concept/缺失@v1|缺失")
	require.Contains(t, state.UpdatedDocs, "wiki:kb-1:entity/产品A@v2|产品A")
}

func decodeSourceState(t *testing.T, asset *types.CompileAsset) types.CompileSourceState {
	t.Helper()
	var state types.CompileSourceState
	require.NoError(t, json.Unmarshal(asset.SourceState, &state))
	return state
}

func TestWikiHelpers(t *testing.T) {
	require.True(t, wikiPageMatchesScope(&types.WikiPage{Slug: "entity/产品A"}, "entity/产品A"))
	require.True(t, wikiPageMatchesScope(&types.WikiPage{Slug: "entity/产品A"}, "entity"))
	require.True(t, wikiPageMatchesScope(&types.WikiPage{Slug: "entity/x", CategoryPath: types.StringArray{"产品", "套餐"}}, "产品"))
	require.False(t, wikiPageMatchesScope(&types.WikiPage{Slug: "entity/产品A"}, "concept"))
	require.False(t, wikiPageMatchesScope(&types.WikiPage{Slug: "entity/产品A"}, ""))

	kbID, slug, version, ok := parseCompileWikiRef("wiki:kb-1:entity/产品A@v3|产品A")
	require.True(t, ok)
	require.Equal(t, "kb-1", kbID)
	require.Equal(t, "entity/产品A", slug)
	require.Equal(t, 3, version)
	_, _, _, ok = parseCompileWikiRef("doc:123")
	require.False(t, ok)

	chunks := buildWikiCompileChunks(&types.WikiPage{ID: "p1", Title: "标题", Content: "第一段\n\n第二段"})
	require.Len(t, chunks, 2)
	require.Equal(t, "wp-p1-0", chunks[0].ID)
	require.Equal(t, "wp-p1-1", chunks[1].ID)
}
