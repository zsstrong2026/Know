package compile

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

func TestListOfficialSkills(t *testing.T) {
	skills, err := (&Service{}).ListOfficialSkills(context.Background())
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(skills), 2+len(compileIndustryTemplates()))

	byID := map[string]*types.CompileOfficialSkill{}
	for _, skill := range skills {
		byID[skill.ID] = skill
		require.NotEmpty(t, skill.Name)
		require.NotEmpty(t, skill.Description)
		require.NotEmpty(t, skill.Usage)
		require.Contains(t, []string{types.CompileTemplateOntology, types.CompileTemplateGraph}, skill.Template)
	}
	require.Equal(t, types.CompileTemplateOntology, byID[officialSkillOntologyID].Template)
	require.Equal(t, types.CompileTemplateGraph, byID[officialSkillGraphID].Template)
	industry := byID[officialSkillIDPrefix+"template:product_pricing"]
	require.NotNil(t, industry)
	require.NotNil(t, industry.Schema)
	require.NotEmpty(t, industry.RecommendedPrompt)
	require.NotNil(t, findOfficialSkill(industry.ID))
	require.Nil(t, findOfficialSkill("cat-not-official"))
}

func TestFormatRunSkillInstructions(t *testing.T) {
	run := &types.CompileRun{}
	require.Empty(t, formatRunSkillInstructions(run))

	run.SourceSnapshot = mustJSON(types.CompileRunScope{
		Skills: []types.CompileRunSkill{
			{ID: "official:ontology", Name: "本体语义构建", Instructions: "先识别业务对象再识别关系"},
			{ID: "cat-1", Name: "自定义抽取", Instructions: "保留单位与口径"},
		},
	})
	text := formatRunSkillInstructions(run)
	require.Contains(t, text, "调用的 Skill 指令")
	require.Contains(t, text, "本体语义构建")
	require.Contains(t, text, "先识别业务对象再识别关系")
	require.Contains(t, text, "自定义抽取")
	require.Contains(t, text, "保留单位与口径")
}

type officialTestKnowledgeService struct {
	interfaces.KnowledgeService
	docs map[string][]*types.Knowledge
}

func (f *officialTestKnowledgeService) ListKnowledgeByKnowledgeBaseID(
	_ context.Context, kbID string,
) ([]*types.Knowledge, error) {
	return f.docs[kbID], nil
}

func TestResolveSourceDocsForRunFiltersBySourceIDs(t *testing.T) {
	repo := newP2CFakeRepo()
	repo.sources = []*types.CompileSource{
		{ID: "src-1", TenantID: 1, SpaceID: "space-1", KBID: "kb-1", ScopeType: types.CompileScopeTypeKB},
		{ID: "src-2", TenantID: 1, SpaceID: "space-1", KBID: "kb-2", ScopeType: types.CompileScopeTypeKB},
	}
	svc := &Service{
		repo: repo,
		kbService: &p2cFakeKBService{kbs: map[string]*types.KnowledgeBase{
			"kb-1": {ID: "kb-1", TenantID: 1, Type: types.KnowledgeBaseTypeDocument},
			"kb-2": {ID: "kb-2", TenantID: 1, Type: types.KnowledgeBaseTypeDocument},
		}},
		knowledgeService: &officialTestKnowledgeService{docs: map[string][]*types.Knowledge{
			"kb-1": {{ID: "d1", Title: "文档1"}},
			"kb-2": {{ID: "d2", Title: "文档2"}},
		}},
	}
	ctx := p2cCtx()

	// 未指定 source_ids：使用空间全部来源
	docs, err := svc.resolveSourceDocsForRun(ctx, &types.CompileRun{SpaceID: "space-1"})
	require.NoError(t, err)
	require.Len(t, docs, 2)

	// 指定 @ 引用的来源：只解析对应来源下的文档
	run := &types.CompileRun{
		SpaceID:        "space-1",
		SourceSnapshot: mustJSON(types.CompileRunScope{SourceIDs: types.StringArray{"src-2"}}),
	}
	docs, err = svc.resolveSourceDocsForRun(ctx, run)
	require.NoError(t, err)
	require.Len(t, docs, 1)
	require.Equal(t, "d2", docs[0].Knowledge.ID)

	// 不存在的来源 ID 报错
	_, err = svc.resolveCompileSourcesForIDs(ctx, "space-1", types.StringArray{"src-missing"})
	require.Error(t, err)
	require.True(t, strings.Contains(err.Error(), "invalid source_id"))
}

type officialTestSkillRegistrar struct {
	failCatalog string
}

func (f *officialTestSkillRegistrar) RegisterCatalogFromArchive(
	context.Context, uint64, []byte,
) (string, error) {
	return "", nil
}

func (f *officialTestSkillRegistrar) DeleteCatalog(context.Context, uint64, string) error {
	return nil
}

func (f *officialTestSkillRegistrar) ReadCatalogSkillMD(
	_ context.Context, _ uint64, catalogID string,
) (string, string, error) {
	if catalogID == f.failCatalog {
		return "", "", errors.New("not found")
	}
	return catalogID, "---\nname: " + catalogID + "\n---\n# 指令\n只抽取已审核口径的数据。", nil
}

func TestResolveSkillSnapshots(t *testing.T) {
	svc := &Service{skillRegistrar: &officialTestSkillRegistrar{failCatalog: "cat-missing"}}

	// 官方 Skill 直接取内置指令
	snapshots, err := svc.resolveSkillSnapshots(context.Background(), types.StringArray{officialSkillOntologyID})
	require.NoError(t, err)
	require.Len(t, snapshots, 1)
	require.Equal(t, officialSkillOntologyID, snapshots[0].ID)
	require.NotEmpty(t, snapshots[0].Instructions)

	// 工作区技能目录 Skill 读取 SKILL.md
	snapshots, err = svc.resolveSkillSnapshots(context.Background(), types.StringArray{"cat-custom"})
	require.NoError(t, err)
	require.Len(t, snapshots, 1)
	require.Equal(t, "cat-custom", snapshots[0].Name)
	require.Contains(t, snapshots[0].Instructions, "只抽取已审核口径的数据")

	// 目录中不存在的 Skill 拒绝创建任务
	_, err = svc.resolveSkillSnapshots(context.Background(), types.StringArray{"cat-missing"})
	require.Error(t, err)

	// 未配置技能目录读取能力时，非官方 Skill 拒绝
	_, err = (&Service{}).resolveSkillSnapshots(context.Background(), types.StringArray{"cat-custom"})
	require.Error(t, err)
}
