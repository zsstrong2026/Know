package workbench

import (
	"context"
	"testing"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 追问阶段：模型给了问题就按 clarify 返回，轮次 +1，且不返回方案字段。
func TestPlan_ClarifyRound(t *testing.T) {
	content := "```json\n" +
		`{"phase":"clarify","questions":[{"question":"预算上限是多少？","guess":"约 5 万"},` +
		`{"question":"多久要上线？","guess":"本季度末"}]}` + "\n```"
	models := &fakeModels{
		model:  &fakeChat{modelID: "m1", chunks: []string{content}},
		models: []*types.Model{{ID: "m1", Type: types.ModelTypeKnowledgeQA}},
	}
	svc := newInlineService(models, &fakeAgents{}, nil)

	card, err := svc.Plan(inlineCtx(), types.WorkbenchAIPlanRequest{
		Goal:          "想上线一个内部工具，但人手不够",
		UseKnowledge:  boolPtr(false),
	})
	require.NoError(t, err)
	require.NotNil(t, card)
	assert.Equal(t, types.WorkbenchAIPlanPhaseClarify, card.Phase)
	assert.Equal(t, 1, card.Round, "追问后轮次加一，前端下一轮带回来")
	require.Len(t, card.Questions, 2)
	assert.Equal(t, "预算上限是多少？", card.Questions[0].Question)
	assert.Nil(t, card.Goal, "追问阶段不应带目标")
	assert.Empty(t, card.Tasks)
}

// 方案阶段：目标与子事项齐全时按 plan 返回，非法日期与优先级被清洗。
func TestPlan_PlanPhaseNormalizesFields(t *testing.T) {
	content := `{"phase":"plan","goal":{"title":"  上线内部工具  ","summary":"季度内可用",` +
		`"due":"2026-13-40","priority":"p0"},"tasks":[` +
		`{"title":"梳理需求","due":"2026-12-10","priority":"P1"},` +
		`{"title":"  ","due":"2026-12-11"},` +
		`{"title":"选型","due":"bad","priority":"紧急"}],` +
		`"acceptance":"工具上线并被 10 人使用","markdown":"# 决策"}`

	models := &fakeModels{
		model:  &fakeChat{modelID: "m1", chunks: []string{content}},
		models: []*types.Model{{ID: "m1", Type: types.ModelTypeKnowledgeQA}},
	}
	svc := newInlineService(models, &fakeAgents{}, nil)

	card, err := svc.Plan(inlineCtx(), types.WorkbenchAIPlanRequest{
		Goal:         "想上线一个内部工具",
		Round:        1,
		UseKnowledge: boolPtr(false),
	})
	require.NoError(t, err)
	require.NotNil(t, card)
	assert.Equal(t, types.WorkbenchAIPlanPhasePlan, card.Phase)
	require.NotNil(t, card.Goal)
	assert.Equal(t, "上线内部工具", card.Goal.Title)
	assert.Equal(t, "", card.Goal.Due, "非法日期必须清空")
	assert.Equal(t, "P0", card.Goal.Priority, "优先级统一大写")
	require.Len(t, card.Tasks, 2, "空标题子事项应被丢弃")
	assert.Equal(t, "梳理需求", card.Tasks[0].Title)
	assert.Equal(t, "", card.Tasks[1].Due)
	assert.Equal(t, "", card.Tasks[1].Priority)
	assert.Equal(t, "# 决策", card.Markdown)
}

// 轮次到上限时，即使模型还在追问也必须强制出方案。
func TestPlan_ForcePlanAtRoundLimit(t *testing.T) {
	content := `{"phase":"plan","goal":{"title":"目标"},"tasks":[{"title":"做一件事"}]}`
	models := &fakeModels{
		model:  &fakeChat{modelID: "m1", chunks: []string{content}},
		models: []*types.Model{{ID: "m1", Type: types.ModelTypeKnowledgeQA}},
	}
	svc := newInlineService(models, &fakeAgents{}, nil)

	card, err := svc.Plan(inlineCtx(), types.WorkbenchAIPlanRequest{
		Goal:         "困境",
		Round:        types.WorkbenchAIPlanMaxRounds,
		UseKnowledge: boolPtr(false),
	})
	require.NoError(t, err)
	assert.Equal(t, types.WorkbenchAIPlanPhasePlan, card.Phase)
}

// 强制出方案但模型仍只给追问：按方案卡校验失败，返回 2410 让前端重试。
func TestPlan_ForcePlanWithoutGoalFails(t *testing.T) {
	content := `{"phase":"clarify","questions":[{"question":"还要问吗？"}]}`
	models := &fakeModels{
		model:  &fakeChat{modelID: "m1", chunks: []string{content}},
		models: []*types.Model{{ID: "m1", Type: types.ModelTypeKnowledgeQA}},
	}
	svc := newInlineService(models, &fakeAgents{}, nil)

	_, err := svc.Plan(inlineCtx(), types.WorkbenchAIPlanRequest{
		Goal:         "困境",
		Round:        1,
		ForcePlan:    true,
		UseKnowledge: boolPtr(false),
	})
	require.Error(t, err)
	assert.Equal(t, int(apperrors.ErrWorkbenchStreamBroken), int(mustAppError(t, err).Code))
}

// 困境为空直接拒绝，不消耗模型调用。
func TestPlan_RejectsEmptyGoal(t *testing.T) {
	svc := newInlineService(&fakeModels{}, &fakeAgents{}, nil)
	_, err := svc.Plan(inlineCtx(), types.WorkbenchAIPlanRequest{Goal: "   "})
	require.Error(t, err)
	assert.Equal(t, int(apperrors.ErrBadRequest), int(mustAppError(t, err).Code))
}

// 历史里非法角色与空内容被丢弃，超长历史只保留最近若干条。
func TestPlan_NormalizesHistory(t *testing.T) {
	req := types.WorkbenchAIPlanRequest{
		Goal: "困境",
		History: []types.WorkbenchAIPlanMessage{
			{Role: "system", Content: "不该保留"},
			{Role: "user", Content: "  "},
			{Role: "USER", Content: " 我的答复 "},
			{Role: "assistant", Content: "追问"},
		},
	}
	req.Normalize()
	require.Len(t, req.History, 2)
	assert.Equal(t, "user", req.History[0].Role)
	assert.Equal(t, "我的答复", req.History[0].Content)
	assert.Equal(t, "assistant", req.History[1].Role)
}

func boolPtr(value bool) *bool { return &value }

// fakeProfileReader 是画像读取的桩，用于断言规划提示词是否带上画像。
type fakeProfileReader struct {
	facts []ProfileFact
	err   error
	calls int
}

func (f *fakeProfileReader) ReadProfileFacts(
	_ context.Context, _ uint64, _ string,
) ([]ProfileFact, error) {
	f.calls++
	return f.facts, f.err
}

// 画像可用时进入提示词：已确认条目不标注，待确认条目带上标记，且系统提示包含追问规则。
func TestPlan_InjectsProfileFacts(t *testing.T) {
	content := `{"phase":"clarify","questions":[{"question":"你现在是一个人推进吗？","guess":"是"}]}`
	model := &fakeChat{modelID: "m1", chunks: []string{content}}
	models := &fakeModels{
		model:  model,
		models: []*types.Model{{ID: "m1", Type: types.ModelTypeKnowledgeQA}},
	}
	reader := &fakeProfileReader{facts: []ProfileFact{
		{Domain: types.ProfileDomainPerson, Name: "沟通偏好", Value: `"结论先行"`},
		{Domain: types.ProfileDomainResource, Name: "资源约束", Value: `["单人开发","没有测试"]`, Unconfirmed: true},
	}}
	svc := newInlineService(models, &fakeAgents{}, nil).WithProfileReader(reader)

	_, err := svc.Plan(inlineCtx(), types.WorkbenchAIPlanRequest{
		Goal:         "想上线一个内部工具，但人手不够",
		UseKnowledge: boolPtr(false),
	})
	require.NoError(t, err)
	assert.Equal(t, 1, reader.calls)
	require.NotEmpty(t, model.lastMessages)

	system := model.lastMessages[0]
	assert.Equal(t, "system", system.Role, "系统提示必须真的发给模型")
	assert.Contains(t, system.Content, "追问只问画像里没有的")

	user := model.lastMessages[len(model.lastMessages)-1]
	assert.Equal(t, "user", user.Role)
	assert.Contains(t, user.Content, "【人】")
	assert.Contains(t, user.Content, "沟通偏好：结论先行")
	assert.Contains(t, user.Content, "资源约束：单人开发、没有测试（待确认）")
}

// 画像读取失败只降级为「没有画像」，规划照常返回追问。
func TestPlan_ProfileReadFailureDoesNotBlock(t *testing.T) {
	content := `{"phase":"clarify","questions":[{"question":"还要问吗？","guess":"要"}]}`
	model := &fakeChat{modelID: "m1", chunks: []string{content}}
	models := &fakeModels{
		model:  model,
		models: []*types.Model{{ID: "m1", Type: types.ModelTypeKnowledgeQA}},
	}
	svc := newInlineService(models, &fakeAgents{}, nil).
		WithProfileReader(&fakeProfileReader{err: assert.AnError})

	card, err := svc.Plan(inlineCtx(), types.WorkbenchAIPlanRequest{
		Goal:         "困境",
		UseKnowledge: boolPtr(false),
	})
	require.NoError(t, err)
	assert.Equal(t, types.WorkbenchAIPlanPhaseClarify, card.Phase)
	assert.NotContains(t, model.lastMessages[len(model.lastMessages)-1].Content, "用户画像",
		"读取失败时不应凭空生成画像段")
}
