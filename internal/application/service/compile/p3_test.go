package compile

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

type p3FakeRepo struct {
	*p2cFakeRepo
	entities  map[string]*types.CompileEntity
	relations map[string]*types.CompileRelation
}

func (r *p3FakeRepo) GetEntity(_ context.Context, _ uint64, id string) (*types.CompileEntity, error) {
	if entity, ok := r.entities[id]; ok {
		return entity, nil
	}
	return nil, repository.ErrCompileNotFound
}

func (r *p3FakeRepo) GetRelation(_ context.Context, _ uint64, id string) (*types.CompileRelation, error) {
	if rel, ok := r.relations[id]; ok {
		return rel, nil
	}
	return nil, repository.ErrCompileNotFound
}

type p3FakeSkillStatus struct {
	items []*types.CompileSkillInstallation
}

func (f *p3FakeSkillStatus) ListSkillInstallations(
	context.Context, uint64, string,
) ([]*types.CompileSkillInstallation, error) {
	return f.items, nil
}

func TestParseCompileFiles(t *testing.T) {
	svc := &Service{}
	ctx := p2cCtx()
	resp, err := svc.ParseCompileFiles(ctx, []*types.CompileUploadFile{
		{Name: "notes.md", Content: []byte("# 标题\n正文")},
		{Name: "schema.yaml", Content: []byte("objects: []\n")},
		{Name: "bad.exe", Content: []byte("x")},
		{Name: "empty.txt", Content: nil},
	})
	require.NoError(t, err)
	require.Len(t, resp.Files, 4)
	require.Equal(t, "text", resp.Files[0].Kind)
	require.Contains(t, resp.Files[0].Text, "标题")
	require.Equal(t, "schema", resp.Files[1].Kind)
	require.Contains(t, resp.Files[1].Text, "objects")
	require.NotEmpty(t, resp.Files[2].Error)
	require.NotEmpty(t, resp.Files[3].Error)

	_, err = svc.ParseCompileFiles(ctx, nil)
	require.Error(t, err)
	tooMany := make([]*types.CompileUploadFile, CompileMaxUploadFiles+1)
	for i := range tooMany {
		tooMany[i] = &types.CompileUploadFile{Name: "a.txt", Content: []byte("a")}
	}
	_, err = svc.ParseCompileFiles(ctx, tooMany)
	require.Error(t, err)
	// 超过 20MB 的单文件返回逐文件错误，不影响其他文件
	big := make([]byte, CompileMaxUploadFileBytes+1)
	oversize, err := svc.ParseCompileFiles(ctx, []*types.CompileUploadFile{
		{Name: "big.txt", Content: big},
		{Name: "ok.txt", Content: []byte("ok")},
	})
	require.NoError(t, err)
	require.Contains(t, oversize.Files[0].Error, "20MB")
	require.Equal(t, "ok", oversize.Files[1].Text)
}

func TestGetInstanceEvidenceChunksConflictsAndWiki(t *testing.T) {
	base := newP2CFakeRepo()
	now := time.Now()
	asset := &types.CompileAsset{
		ID: "asset-1", TenantID: 1, SpaceID: "space-1", Kind: types.CompileAssetKindOntology,
		Status:     types.CompileAssetStatusDraft,
		SourceRefs: types.StringArray{"kb:kb-1", "doc:d1|文档1", "wiki:kb-1:entity/product-a@v2|产品A"},
	}
	base.assets[asset.ID] = asset
	repo := &p3FakeRepo{
		p2cFakeRepo: base,
		entities: map[string]*types.CompileEntity{
			"e1": {
				ID: "e1", AssetID: asset.ID, EntityType: "产品", Name: "产品A",
				Confidence: 0.8, ReviewStatus: types.CompileReviewStatusPending,
				SourceRefs: types.StringArray{"doc:d1|文档1", "wiki:kb-1:entity/product-a@v2|产品A"},
				ChunkRefs:  types.StringArray{"c1", "wp-p1-0", "missing-chunk"},
				Conflicts:  types.JSON(`[{"attribute":"price","chosen":"100","candidates":[{"value":"100","evidence_count":2,"confidence":0.9}]}]`),
			},
		},
		relations: map[string]*types.CompileRelation{},
	}
	svc, _, _ := newSyncTestService()
	svc.repo = repo
	svc.knowledgeService = &p2aFakeKnowledgeService{docs: map[string]*types.Knowledge{
		"d1": {ID: "d1", Title: "文档1"},
	}}
	svc.chunkRepo = &p2cFakeChunkRepo{chunks: []*types.Chunk{
		{ID: "c1", KnowledgeID: "d1", KnowledgeBaseID: "kb-1", Content: "切片正文", StartAt: 0, EndAt: 4},
		// 不属于资产来源知识库的切片必须被过滤
		{ID: "foreign", KnowledgeID: "d9", KnowledgeBaseID: "kb-9", Content: "越权切片"},
	}}
	svc.wikiRepo = &p2cFakeWikiProvider{pages: map[string]*types.WikiPage{
		"entity/product-a": {
			ID: "p1", Slug: "entity/product-a", Title: "产品A", Version: 2,
			Content: "产品A段落一\n\n产品A段落二",
		},
	}}
	ctx := p2cCtx()

	resp, err := svc.GetInstanceEvidence(ctx, asset.ID, "entity", "e1")
	require.NoError(t, err)
	require.Equal(t, "产品A", resp.Name)
	require.Len(t, resp.Conflicts, 1)
	require.Equal(t, "price", resp.Conflicts[0].Attribute)
	require.Len(t, resp.Chunks, 2)
	require.Equal(t, "chunk", resp.Chunks[0].Source)
	require.Equal(t, "文档1", resp.Chunks[0].KnowledgeTitle)
	require.Equal(t, "切片正文", resp.Chunks[0].Content)
	require.Equal(t, "wiki", resp.Chunks[1].Source)
	require.Equal(t, "entity/product-a", resp.Chunks[1].WikiSlug)
	require.Equal(t, 2, resp.Chunks[1].WikiVersion)
	require.Contains(t, resp.MissingChunks, "missing-chunk")

	// 越权切片与未知实例校验
	_, err = svc.GetInstanceEvidence(ctx, asset.ID, "entity", "not-exist")
	require.Error(t, err)
	_, err = svc.GetInstanceEvidence(ctx, asset.ID, "badkind", "e1")
	require.Error(t, err)
	// 实例不属于资产时拒绝
	repo.entities["other"] = &types.CompileEntity{ID: "other", AssetID: "other-asset"}
	_, err = svc.GetInstanceEvidence(ctx, asset.ID, "entity", "other")
	require.Error(t, err)
	_ = now
}

func TestGetSkillStatusAndPublishedInfos(t *testing.T) {
	repo := newP2BFakeRepo()
	repo.addSpace(&types.CompileSpace{ID: "s1", TenantID: 10, Name: "空间一", Visibility: types.CompileSpaceVisibilityWorkspace})
	repo.addAsset(&types.CompileAsset{
		ID: "a1", TenantID: 10, SpaceID: "s1", Kind: types.CompileAssetKindOntology,
		Name: "资产一", Status: types.CompileAssetStatusPublished,
	})
	repo.skills[10] = map[string]*types.CompileSkill{
		"sk1": {ID: "sk1", TenantID: 10, SpaceID: "s1", CatalogID: "cat-1", Name: "compile-a"},
	}
	svc := newP2BService(repo)
	svc.skillStatus = &p3FakeSkillStatus{items: []*types.CompileSkillInstallation{
		{SkillID: "i2", SandboxConfigID: "cfg-b", Status: "ready", Version: "1.0.0"},
		{SkillID: "i1", SandboxConfigID: "cfg-a", Status: "failed", Error: "installer error", ServedVersion: "0.9.0"},
	}}
	ctx := p2bCtx(10, "u1", types.TenantRoleOwner)

	status, err := svc.GetSkillStatus(ctx, "sk1")
	require.NoError(t, err)
	require.Equal(t, "cat-1", status.CatalogID)
	require.Len(t, status.Installations, 2)
	require.Equal(t, "cfg-a", status.Installations[0].SandboxConfigID)
	require.Equal(t, "failed", status.Installations[0].Status)
	require.Equal(t, "0.9.0", status.Installations[0].ServedVersion)
	require.Equal(t, "ready", status.Installations[1].Status)

	// 未注册目录的 Skill 返回空安装列表
	repo.skills[10]["sk2"] = &types.CompileSkill{ID: "sk2", TenantID: 10, SpaceID: "s1", CatalogID: ""}
	empty, err := svc.GetSkillStatus(ctx, "sk2")
	require.NoError(t, err)
	require.Empty(t, empty.Installations)

	// 全局发布资产列表带空间名
	infos, err := svc.ListPublishedAssetInfos(ctx, "")
	require.NoError(t, err)
	require.Len(t, infos, 1)
	require.Equal(t, "a1", infos[0].Asset.ID)
	require.Equal(t, "空间一", infos[0].SpaceName)
}
