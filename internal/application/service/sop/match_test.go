package sop

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
)

// newMatchTestService 装配带真实模板仓储（sqlite 内存库）+ stub 模型的匹配服务。
func newMatchTestService(t *testing.T, texts ...string) (*AIService, *stubRunner) {
	t.Helper()
	db := newItemTestDB(t)
	require.NoError(t, db.AutoMigrate(&types.SopTemplate{}, &types.SopTemplateRevision{}))
	runner := &stubRunner{texts: texts}
	ai := NewAIService(runner, stubItemAPI{}, &stubClarifications{}).
		WithTemplates(repository.NewSopTemplateRepo(db))
	return ai, runner
}

func seedMatchTemplate(
	t *testing.T, svc *AIService, name, status string, def types.SopDefinition,
) *types.SopTemplate {
	t.Helper()
	tpl := &types.SopTemplate{
		TenantID: 1, Name: name, Status: status, Definition: def,
	}
	require.NoError(t, svc.templates.Create(context.Background(), tpl))
	return tpl
}

func testDefinition() types.SopDefinition {
	return types.SopDefinition{
		Nodes: []types.SopNode{
			{ID: "n1", Name: "生成", Type: types.SopNodeTypeAgent, ArtifactOutputs: []types.SopArtifactOutput{
				{Name: "分析报告", Path: "out/report.md", MediaType: "text/markdown"},
			}},
			{ID: "n2", Name: "确认", Type: types.SopNodeTypeApproval},
		},
		Edges:               []types.SopEdge{{ID: "e1", Source: "n1", Target: "n2", When: "success"}},
		InputSchema:         []string{"title", "description", "attachments"},
		OnSuccessItemStatus: "in_review",
	}
}

func TestBuildTemplateCapabilitySummary(t *testing.T) {
	tpl := types.SopTemplate{ID: "tpl-1", Name: "评审流程", Description: "d", Definition: testDefinition()}
	sum := BuildTemplateCapabilitySummary(tpl)
	require.Equal(t, tpl.ID, sum.TemplateID)
	require.Equal(t, TemplateShapeReviewLoop, sum.Skeleton.Shape)
	require.Equal(t, 2, sum.Skeleton.NodeCount)
	require.True(t, sum.Skeleton.HasHumanGate)
	require.Equal(t, []string{"title", "description", "attachments"}, sum.InputRequired)
	require.Len(t, sum.Outputs, 1)
	require.Equal(t, "分析报告", sum.Outputs[0].Name)
	require.Equal(t, "in_review", sum.OnSuccessItemStatus)
}

func TestMatchTemplateThreeStatesAndNormalization(t *testing.T) {
	ctx := context.Background()
	ai, runner := newMatchTestService(t, "")
	published := seedMatchTemplate(t, ai, "评审流程", types.SopTemplateStatusPublished, testDefinition())
	draft := seedMatchTemplate(t, ai, "草稿流程", types.SopTemplateStatusDraft, testDefinition())

	input := TemplateMatchInput{
		ProjectID: "p1", Title: "需求评审", Description: "想法", Basis: TemplateBasisBreakdown,
	}

	// 1) matched：主选有效；缺少附件按部分匹配标注；草稿模板不参与候选。
	runner.texts = []string{`{"template_match":{"status":"matched","reason":"有 1 个模板可覆盖",
		"primary_template_id":"` + published.ID + `","primary_reason":"骨架一致",
		"alternative_template_ids":[{"template_id":"` + draft.ID + `","reason":"草稿不可用"}],
		"closest_template_id":"","closest_diffs":[],"suggested_shape":"review_loop"}}`}
	res, err := ai.MatchTemplate(ctx, 1, input)
	require.NoError(t, err)
	require.Equal(t, TemplateMatchStatusMatched, res.Status)
	require.NotNil(t, res.Primary)
	require.Equal(t, "评审流程", res.Primary.Name)
	require.Empty(t, res.Alternatives, "草稿模板不能进入备选")
	require.Equal(t, []TemplateMissingInput{{Key: "attachments", Label: "附件"}}, res.Primary.MissingInputs)
	require.Equal(t, 1, res.TemplateCount)

	// 2) no_template：给出最接近模板与差异。
	runner.texts = []string{`{"template_match":{"status":"no_template","reason":"库内没有匹配模板",
		"closest_template_id":"` + published.ID + `","closest_diffs":["模板要求人工确认"]}}`}
	res, err = ai.MatchTemplate(ctx, 1, input)
	require.NoError(t, err)
	require.Equal(t, TemplateMatchStatusNoTemplate, res.Status)
	require.Nil(t, res.Primary)
	require.Empty(t, res.Alternatives)
	require.NotNil(t, res.Closest)
	require.Equal(t, []string{"模板要求人工确认"}, res.Closest.Diffs)

	// 3) out_of_boundary：原因标签与建议码由服务端映射，忽略非法建议。
	runner.texts = []string{`{"template_match":{"status":"out_of_boundary","reason":"需要条件分支",
		"primary_template_id":"` + published.ID + `",
		"out_of_boundary":{"reasons":[{"code":"unsupported_capability","detail":"需要条件分支"}],
		"suggestions":["bogus","create_without_template"]}}}`}
	res, err = ai.MatchTemplate(ctx, 1, input)
	require.NoError(t, err)
	require.Equal(t, TemplateMatchStatusOutOfBoundary, res.Status)
	require.Nil(t, res.Primary, "超出边界时不得保留主选")
	require.NotNil(t, res.OutOfBoundary)
	require.Len(t, res.OutOfBoundary.Reasons, 1)
	require.Equal(t, "需要模板暂不支持的能力", res.OutOfBoundary.Reasons[0].Label)
	require.Equal(t, []string{"create_without_template"}, res.OutOfBoundary.Suggestions)
}

func TestMatchTemplatePromotesValidAlternativeAndEmptyLibrary(t *testing.T) {
	ctx := context.Background()
	ai, runner := newMatchTestService(t, "")
	// 空库：不调用模型，直接返回 no_template + library_empty。
	res, err := ai.MatchTemplate(ctx, 1, TemplateMatchInput{Title: "事项"})
	require.NoError(t, err)
	require.Equal(t, TemplateMatchStatusNoTemplate, res.Status)
	require.True(t, res.LibraryEmpty)
	require.Empty(t, runner.calls)

	published := seedMatchTemplate(t, ai, "评审流程", types.SopTemplateStatusPublished, testDefinition())
	// 主选编造了不存在的 id，但备选有效：提升为备选。
	runner.texts = []string{`{"template_match":{"status":"matched","reason":"",
		"primary_template_id":"ghost","primary_reason":"编造",
		"alternative_template_ids":[{"template_id":"` + published.ID + `","reason":"可用的备选"}]}}`}
	res, err = ai.MatchTemplate(ctx, 1, TemplateMatchInput{Title: "事项"})
	require.NoError(t, err)
	require.Equal(t, TemplateMatchStatusMatched, res.Status)
	require.NotNil(t, res.Primary)
	require.Equal(t, published.ID, res.Primary.TemplateID)
	require.Empty(t, res.Alternatives)
}

func TestBreakdownCarriesTemplateMatchFromSameResponse(t *testing.T) {
	ctx := context.Background()
	ai, runner := newMatchTestService(t, "")
	published := seedMatchTemplate(t, ai, "评审流程", types.SopTemplateStatusPublished, testDefinition())
	runner.texts = []string{`{"phase":"breakdown","goal":"目标","acceptance":"验收","sub_items":[{"title":"子项"}],
		"template_match":{"status":"matched","reason":"匹配","primary_template_id":"` + published.ID + `","primary_reason":"一致"}}`}
	card, err := ai.Breakdown(ctx, 1, "p1", ItemDraft{Title: "事项", Description: "想法"})
	require.NoError(t, err)
	require.Equal(t, BreakdownPhaseBreakdown, card.Phase)
	require.NotNil(t, card.TemplateMatch)
	require.Equal(t, published.ID, card.TemplateMatch.Primary.TemplateID)
	require.Contains(t, runner.calls[0].System, "候选流程模板清单")
	require.Contains(t, runner.calls[0].System, published.ID)
}
