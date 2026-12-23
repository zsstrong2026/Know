package compile

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

// p2aFakeKnowledgeService 只提供质量报告刷新来源状态所需的文档查询。
type p2aFakeKnowledgeService struct {
	interfaces.KnowledgeService
	docs map[string]*types.Knowledge
}

func (f *p2aFakeKnowledgeService) GetKnowledgeByID(_ context.Context, id string) (*types.Knowledge, error) {
	return f.docs[id], nil
}

// p2aFakeRepo 在 P1-C 假仓储基础上补齐创建空间能力。
type p2aFakeRepo struct {
	*p1cFakeRepo
	createdSpaces []*types.CompileSpace
}

func (r *p2aFakeRepo) CreateSpace(_ context.Context, space *types.CompileSpace) error {
	r.createdSpaces = append(r.createdSpaces, space)
	return nil
}

func TestGetQualityReportMetricsAndIssues(t *testing.T) {
	repo := newP1CFakeRepo()
	asset := &types.CompileAsset{
		ID: "asset-1", TenantID: 1, SpaceID: "space-1",
		Kind: types.CompileAssetKindOntology, Name: "产品本体实例",
		SourceRefs: types.StringArray{"doc:d1|文档1", "doc:d2|文档2"},
	}
	repo.assets[asset.ID] = asset
	repo.entities = []*types.CompileEntity{
		{
			ID: "e1", AssetID: asset.ID, EntityType: "产品", Name: "产品A",
			Confidence: 0.95, ReviewStatus: types.CompileReviewStatusApproved,
			SourceRefs: types.StringArray{"doc:d1|文档1"}, ChunkRefs: types.StringArray{"c1"},
		},
		{
			ID: "e2", AssetID: asset.ID, EntityType: "产品", Name: "产品B",
			Confidence: 0.7, ReviewStatus: types.CompileReviewStatusPending,
			QualityFlags: types.StringArray{"缺少必填属性: product_code"},
			Conflicts:    types.JSON(`[{"attribute":"price","chosen":"100"}]`),
			SourceRefs:   types.StringArray{"doc:d1|文档1"}, ChunkRefs: types.StringArray{},
		},
	}
	repo.relations = []*types.CompileRelation{
		{
			ID: "r1", AssetID: asset.ID, RelationType: "has_package", Name: "产品A-套餐1",
			Confidence: 0.9, ReviewStatus: types.CompileReviewStatusApproved,
			SourceRefs: types.StringArray{"doc:d2|文档2"}, ChunkRefs: types.StringArray{"c2"},
		},
		{
			ID: "r2", AssetID: asset.ID, RelationType: "has_package", Name: "产品B-套餐2",
			Confidence: 0.8, ReviewStatus: types.CompileReviewStatusPending,
			QualityFlags: types.StringArray{"关系端点未在证据中出现"},
			SourceRefs:   types.StringArray{"doc:d1|文档1"}, ChunkRefs: types.StringArray{"c3"},
		},
	}
	svc := &Service{
		repo: repo,
		knowledgeService: &p2aFakeKnowledgeService{docs: map[string]*types.Knowledge{
			"d1": {ID: "d1"}, "d2": {ID: "d2"},
		}},
	}
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))

	report, err := svc.GetQualityReport(ctx, asset.ID, types.CompileQualityReportQuery{})
	require.NoError(t, err)
	require.Equal(t, 2, report.EntityTotal)
	require.Equal(t, 1, report.EntityApproved)
	require.Equal(t, 1, report.EntityPending)
	require.Equal(t, 2, report.RelationTotal)
	require.Equal(t, 1, report.RelationApproved)
	require.Equal(t, 0.5, report.ReviewProgress)
	// 证据覆盖：4 条实例中 e2 缺少 chunk 证据
	require.Equal(t, 3, report.EvidenceCovered)
	require.Equal(t, 0.75, report.EvidenceCoverage)
	require.Equal(t, 0.8375, report.AverageConfidence)
	require.Equal(t, 2, report.LowConfidenceCount)
	require.Equal(t, 1, report.ConflictCount)
	require.Equal(t, 2, report.FlaggedCount)
	require.Equal(t, 2, report.QualityFlagCounts["缺少必填属性: product_code"]+report.QualityFlagCounts["关系端点未在证据中出现"])
	require.Equal(t, 2, report.SchemaCoveredDocs)
	require.Equal(t, 2, report.SchemaTotalDocs)
	require.Equal(t, 1.0, report.SchemaCoverage)
	require.Equal(t, 2, report.IssueTotal)
	require.Len(t, report.Issues, 2)
	require.Equal(t, "e2", report.Issues[0].ID)
	require.Equal(t, 1, report.Issues[0].Conflicts)
	require.False(t, report.Issues[0].HasEvidence)
	require.Contains(t, report.Issues[0].Reasons, "低置信度")
	require.Contains(t, report.Issues[0].Reasons, "属性冲突")
	require.Contains(t, report.Issues[0].Reasons, "缺少证据")
	require.Contains(t, report.Issues[0].Reasons, "质量提示")
	require.Equal(t, "r2", report.Issues[1].ID)
	require.Equal(t, "relation", report.Issues[1].Kind)

	// limit 仅截断清单，不改变低质量总数
	limited, err := svc.GetQualityReport(ctx, asset.ID, types.CompileQualityReportQuery{Limit: 1})
	require.NoError(t, err)
	require.Len(t, limited.Issues, 1)
	require.Equal(t, 2, limited.IssueTotal)

	// 阈值越高，低置信度实例越多
	strict, err := svc.GetQualityReport(ctx, asset.ID, types.CompileQualityReportQuery{LowConfidenceThreshold: 0.95})
	require.NoError(t, err)
	require.Equal(t, 3, strict.LowConfidenceCount)

	// 非法阈值校验
	_, err = svc.GetQualityReport(ctx, asset.ID, types.CompileQualityReportQuery{LowConfidenceThreshold: -0.1})
	require.Error(t, err)
}

func TestGetQualityReportSchemaAsset(t *testing.T) {
	repo := newP1CFakeRepo()
	templates := compileIndustryTemplates()
	schema := templates[0].Schema
	asset := &types.CompileAsset{
		ID: "schema-1", TenantID: 1, SpaceID: "space-1",
		Kind: types.CompileAssetKindOntologySchema, Name: "产品 Schema",
		Content: mustJSON(schema),
	}
	repo.assets[asset.ID] = asset
	svc := &Service{repo: repo}
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))

	report, err := svc.GetQualityReport(ctx, asset.ID, types.CompileQualityReportQuery{})
	require.NoError(t, err)
	require.Equal(t, len(schema.Objects), report.SchemaObjects)
	require.Equal(t, len(schema.Relations), report.SchemaRelations)
	require.Equal(t, 0, report.EntityTotal)
	require.NotNil(t, report.Issues)
	require.Empty(t, report.Issues)
}

func TestIndustryTemplatesAreValid(t *testing.T) {
	templates, err := (&Service{}).ListTemplates(context.Background())
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(templates), 2)
	seen := map[string]struct{}{}
	for _, tpl := range templates {
		require.NotEmpty(t, tpl.ID)
		require.NotEmpty(t, tpl.Name)
		require.NotEmpty(t, tpl.Description)
		require.NotEmpty(t, tpl.Scenario)
		require.NotEmpty(t, tpl.Goal)
		_, dup := seen[tpl.ID]
		require.False(t, dup, "duplicate template id: %s", tpl.ID)
		seen[tpl.ID] = struct{}{}
		require.NotNil(t, tpl.Schema)
		// 预置 Schema 必须能通过清洗且不丢失对象与关系（端点齐全、属性类型合法）
		clean := sanitizeCompileSchema(tpl.Schema)
		require.Len(t, clean.Objects, len(tpl.Schema.Objects), "template %s has invalid objects", tpl.ID)
		require.Len(t, clean.Relations, len(tpl.Schema.Relations), "template %s has invalid relations", tpl.ID)
		require.GreaterOrEqual(t, len(clean.Relations), 1)
	}
}

func TestCreateSpaceFromTemplate(t *testing.T) {
	fake := newP1CFakeRepo()
	repo := &p2aFakeRepo{p1cFakeRepo: fake}
	svc := &Service{repo: repo}
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))

	resp, err := svc.CreateSpaceFromTemplate(ctx, &types.CreateCompileSpaceFromTemplateRequest{TemplateID: "product_pricing"})
	require.NoError(t, err)
	require.Len(t, repo.createdSpaces, 1)
	require.Equal(t, "产品与定价", resp.Space.Name)
	require.Contains(t, resp.Space.Description, "产品")
	require.Equal(t, resp.Template.ID, "product_pricing")
	require.Equal(t, types.CompileAssetKindOntologySchema, resp.Asset.Kind)
	require.Equal(t, types.CompileAssetStatusDraft, resp.Asset.Status)
	require.Equal(t, resp.Space.ID, resp.Asset.SpaceID)
	require.Contains(t, resp.Asset.Name, "Schema")
	stored, ok := fake.assets[resp.Asset.ID]
	require.True(t, ok)
	schema, err := decodeSchema(stored.Content)
	require.NoError(t, err)
	require.Equal(t, len(resp.Template.Schema.Objects), len(schema.Objects))
	require.Equal(t, len(resp.Template.Schema.Relations), len(schema.Relations))

	// 自定义名称与可见性
	custom, err := svc.CreateSpaceFromTemplate(ctx, &types.CreateCompileSpaceFromTemplateRequest{
		TemplateID: "customer_support", Name: "售后知识域", Description: "客服资料编译", Visibility: types.CompileSpaceVisibilityPrivate,
	})
	require.NoError(t, err)
	require.Equal(t, "售后知识域", custom.Space.Name)
	require.Equal(t, types.CompileSpaceVisibilityPrivate, custom.Space.Visibility)

	// 未知模板与缺少模板 ID
	_, err = svc.CreateSpaceFromTemplate(ctx, &types.CreateCompileSpaceFromTemplateRequest{TemplateID: "not_exist"})
	require.Error(t, err)
	_, err = svc.CreateSpaceFromTemplate(ctx, &types.CreateCompileSpaceFromTemplateRequest{})
	require.Error(t, err)
}
