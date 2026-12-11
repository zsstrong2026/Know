package workbench

import (
	"context"
	"strings"
	"testing"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---- 桩 ----

// fakeChat 是只回固定文本的 Chat 实现；script 为空时返回一段固定内容。
type fakeChat struct {
	modelID string
	chunks  []string
	errResp bool
	failNow bool
	// lastMessages 记录最近一次请求的消息，供断言系统提示内容。
	lastMessages []chat.Message
}

func (f *fakeChat) Chat(_ context.Context, messages []chat.Message, _ *chat.ChatOptions) (*types.ChatResponse, error) {
	f.lastMessages = append([]chat.Message(nil), messages...)
	return &types.ChatResponse{Content: strings.Join(f.chunks, "")}, nil
}

func (f *fakeChat) ChatStream(
	_ context.Context, messages []chat.Message, _ *chat.ChatOptions,
) (<-chan types.StreamResponse, error) {
	if f.failNow {
		return nil, assert.AnError
	}
	f.lastMessages = append([]chat.Message(nil), messages...)
	out := make(chan types.StreamResponse, len(f.chunks)+2)
	go func() {
		defer close(out)
		for _, chunk := range f.chunks {
			out <- types.StreamResponse{ResponseType: types.ResponseTypeAnswer, Content: chunk}
		}
		if f.errResp {
			out <- types.StreamResponse{ResponseType: types.ResponseTypeError, Content: "boom", Done: true}
			return
		}
		out <- types.StreamResponse{
			ResponseType: types.ResponseTypeAnswer,
			Done:         true,
			Usage:        &types.TokenUsage{PromptTokens: 10, CompletionTokens: 5},
		}
	}()
	return out, nil
}

func (f *fakeChat) GetModelName() string { return f.modelID }
func (f *fakeChat) GetModelID() string   { return f.modelID }

// fakeModels 只实现内联车道用到的两个方法；modelID 为空表示“无可用模型”。
type fakeModels struct {
	model  *fakeChat
	models []*types.Model
}

func (m *fakeModels) GetChatModel(_ context.Context, modelID string) (chat.Chat, error) {
	if m.model == nil || (modelID != "" && modelID != m.model.modelID) {
		return nil, assert.AnError
	}
	return m.model, nil
}

func (m *fakeModels) ListModels(_ context.Context) ([]*types.Model, error) {
	return m.models, nil
}

// fakeAgents 按 id 返回预置智能体；未命中返回错误（服务层转 2400）。
type fakeAgents struct {
	byID map[string]*types.CustomAgent
}

func (a *fakeAgents) GetAgentByID(_ context.Context, id string) (*types.CustomAgent, error) {
	if agent, ok := a.byID[id]; ok {
		return agent, nil
	}
	return nil, assert.AnError
}

// inlineRepo 只为 item 归属校验提供 GetItemMeta。
type inlineRepo struct {
	interfaces.WorkbenchRepository
	owned map[string]bool
}

func (r *inlineRepo) GetItemMeta(
	_ context.Context, _ uint64, _ string, id string,
) (*types.WorkbenchItem, error) {
	if !r.owned[id] {
		return nil, assert.AnError
	}
	return &types.WorkbenchItem{ID: id}, nil
}

func inlineCtx() context.Context {
	ctx := context.Background()
	ctx = context.WithValue(ctx, types.TenantIDContextKey, uint64(1))
	ctx = context.WithValue(ctx, types.UserIDContextKey, "user-a")
	return ctx
}

// mustAppError 断言 err 是 *AppError，供各用例直接读 code。
func mustAppError(t *testing.T, err error) *apperrors.AppError {
	t.Helper()
	appErr, ok := apperrors.IsAppError(err)
	require.True(t, ok, "expected *AppError, got %T: %v", err, err)
	return appErr
}

func newInlineService(models aiModelProvider, agents aiAgentProvider, repoTenants map[string]bool) *AIService {
	return NewAIService(&inlineRepo{owned: repoTenants}, models, agents, nil)
}

// collectInline 消费完整条通道，返回拼接正文、是否收到 done、是否收到 error。
func collectInline(t *testing.T, stream <-chan types.StreamResponse) (string, bool, bool) {
	t.Helper()
	var text strings.Builder
	done, failed := false, false
	for resp := range stream {
		switch resp.ResponseType {
		case types.ResponseTypeAnswer:
			text.WriteString(resp.Content)
			if resp.Done {
				done = true
			}
		case types.ResponseTypeError:
			failed = true
		}
	}
	return text.String(), done, failed
}

// ---- 用例 ----

// 六个 action 全部能跑通并返回正文；未选智能体时用租户默认模型。
func TestInlineStream_AllActionsSucceed(t *testing.T) {
	models := &fakeModels{
		model:  &fakeChat{modelID: "model-1", chunks: []string{"结果"}},
		models: []*types.Model{{ID: "model-1", Type: types.ModelTypeKnowledgeQA, IsDefault: true}},
	}
	svc := newInlineService(models, &fakeAgents{}, map[string]bool{})

	for _, action := range []string{"polish", "continue", "translate", "summarize", "outline", "custom"} {
		t.Run(action, func(t *testing.T) {
			stream, err := svc.InlineStream(inlineCtx(), types.InlineAIRequest{
				Action: action, Text: "原文", Stream: true,
			})
			require.NoError(t, err)
			text, done, failed := collectInline(t, stream)
			assert.Equal(t, "结果", text)
			assert.True(t, done, "正常结束必须发 done")
			assert.False(t, failed)
		})
	}
}

// action 不在白名单 → 400（不是 2411 也不是 2402）。
func TestInlineStream_RejectsUnknownAction(t *testing.T) {
	svc := newInlineService(&fakeModels{model: &fakeChat{modelID: "m"}}, &fakeAgents{}, nil)
	_, err := svc.InlineStream(inlineCtx(), types.InlineAIRequest{Action: "rewrite", Text: "x"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "action must be one of")
}

// 空文本 → 400，不把全空白选区当合法输入。
func TestInlineStream_RejectsEmptyText(t *testing.T) {
	svc := newInlineService(&fakeModels{model: &fakeChat{modelID: "m"}}, &fakeAgents{}, nil)
	_, err := svc.InlineStream(inlineCtx(), types.InlineAIRequest{Action: "polish", Text: "   "})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "text is required")
}

// 超长正文 → 2402/413，details 带 limit 与 actual。
func TestInlineStream_RejectsOversizeText(t *testing.T) {
	svc := newInlineService(&fakeModels{model: &fakeChat{modelID: "m"}}, &fakeAgents{}, nil)
	_, err := svc.InlineStream(inlineCtx(), types.InlineAIRequest{
		Action: "polish",
		Text:   strings.Repeat("字", types.WorkbenchAITextMaxRunes+1),
	})
	require.Error(t, err)
	appErr := mustAppError(t, err)
	assert.Equal(t, int(apperrors.ErrWorkbenchTooLarge), int(appErr.Code))
	assert.Equal(t, int64(types.WorkbenchAITextMaxRunes), appErr.Details.(map[string]any)["limit"])
}

// 无可用模型 → 9008/409，而不是 500。
func TestInlineStream_NoModel(t *testing.T) {
	svc := newInlineService(&fakeModels{models: []*types.Model{}}, &fakeAgents{}, nil)
	_, err := svc.InlineStream(inlineCtx(), types.InlineAIRequest{Action: "polish", Text: "x"})
	require.Error(t, err)
	assert.Equal(t, int(apperrors.ErrWorkbenchNoModel), int(mustAppError(t, err).Code))
}

// item_id 非本人条目 → 9000（不是 403）。
func TestInlineStream_RejectsForeignItem(t *testing.T) {
	models := &fakeModels{
		model:  &fakeChat{modelID: "model-1"},
		models: []*types.Model{{ID: "model-1", Type: types.ModelTypeKnowledgeQA}},
	}
	svc := newInlineService(models, &fakeAgents{}, map[string]bool{"mine": true})
	_, err := svc.InlineStream(inlineCtx(), types.InlineAIRequest{
		Action: "polish", Text: "x", ItemID: "someone-else",
	})
	require.Error(t, err)
	assert.Equal(t, int(apperrors.ErrWorkbenchNotFound), int(mustAppError(t, err).Code))
}

// 智能体不存在 → 9000；存在时用它的模型与提示词。
func TestInlineStream_AgentResolution(t *testing.T) {
	models := &fakeModels{
		model:  &fakeChat{modelID: "agent-model"},
		models: []*types.Model{{ID: "agent-model", Type: types.ModelTypeKnowledgeQA}},
	}
	agents := &fakeAgents{byID: map[string]*types.CustomAgent{
		"a1": {
			ID: "a1",
			Config: types.CustomAgentConfig{
				ModelID:      "agent-model",
				SystemPrompt: "你是严谨的编辑",
				Temperature:  0.5,
			},
		},
	}}
	svc := newInlineService(models, agents, nil)

	stream, err := svc.InlineStream(inlineCtx(), types.InlineAIRequest{
		Action: "polish", Text: "x", AgentID: "a1",
	})
	require.NoError(t, err)
	_, done, failed := collectInline(t, stream)
	assert.True(t, done)
	assert.False(t, failed)

	_, err = svc.InlineStream(inlineCtx(), types.InlineAIRequest{
		Action: "polish", Text: "x", AgentID: "missing",
	})
	require.Error(t, err)
	assert.Equal(t, int(apperrors.ErrWorkbenchNotFound), int(mustAppError(t, err).Code))
}

// 上游在流中途报错 → 保留已生成正文并给出 error 帧（9010 语义）。
func TestInlineStream_UpstreamErrorMidStream(t *testing.T) {
	models := &fakeModels{
		model:  &fakeChat{modelID: "m", chunks: []string{"前半"}, errResp: true},
		models: []*types.Model{{ID: "m", Type: types.ModelTypeKnowledgeQA}},
	}
	svc := newInlineService(models, &fakeAgents{}, nil)
	stream, err := svc.InlineStream(inlineCtx(), types.InlineAIRequest{Action: "polish", Text: "x"})
	require.NoError(t, err)
	text, done, failed := collectInline(t, stream)
	assert.Equal(t, "前半", text, "已生成的正文不能被丢弃")
	assert.True(t, failed, "中断必须有 error 帧")
	assert.False(t, done, "中断不应再发 done")
}

// 模型调用在开流前就失败 → 9010/502（普通错误，不是流内错误）。
func TestInlineStream_ModelCallFailsBeforeStream(t *testing.T) {
	models := &fakeModels{
		model:  &fakeChat{modelID: "m", failNow: true},
		models: []*types.Model{{ID: "m", Type: types.ModelTypeKnowledgeQA}},
	}
	svc := newInlineService(models, &fakeAgents{}, nil)
	_, err := svc.InlineStream(inlineCtx(), types.InlineAIRequest{Action: "polish", Text: "x"})
	require.Error(t, err)
	assert.Equal(t, int(apperrors.ErrWorkbenchStreamBroken), int(mustAppError(t, err).Code))
}

// 流式输出要剥掉“以下是润色后的文本：”这类开场白，且不能吞掉正文。
func TestForwardInlineStream_StripsNoisePrefix(t *testing.T) {
	upstream := make(chan types.StreamResponse, 3)
	upstream <- types.StreamResponse{ResponseType: types.ResponseTypeAnswer, Content: "以下是"}
	upstream <- types.StreamResponse{ResponseType: types.ResponseTypeAnswer, Content: "润色后的文本："}
	upstream <- types.StreamResponse{ResponseType: types.ResponseTypeAnswer, Content: "改好了"}
	close(upstream)

	out := make(chan types.StreamResponse, 8)
	go func() {
		defer close(out)
		forwardInlineStream(context.Background(), upstream, out, "m", "")
	}()

	text, done, failed := collectInline(t, out)
	assert.Equal(t, "改好了", text)
	assert.True(t, done)
	assert.False(t, failed)
}

// 前缀扣住期间不能丢内容：不命中开场白时必须原样放行。
func TestPrefixTrimmer_PassesThroughWhenNoMatch(t *testing.T) {
	trimmer := &prefixTrimmer{}
	got := trimmer.push("这是") + trimmer.push("一段正文") + trimmer.flush()
	assert.Equal(t, "这是一段正文", got)
}

// ---- 技能当改写风格 ----

// fakeSkills 返回预置的可用技能行；configID 不匹配时返回空，模拟「换了运行环境」。
type fakeSkills struct {
	rows     []*types.TenantSkillEntity
	configID string
	calls    int
}

func (f *fakeSkills) ListUsableSkills(
	_ context.Context, _ uint64, configID string,
) []*types.TenantSkillEntity {
	f.calls++
	if configID != f.configID {
		return nil
	}
	return f.rows
}

func newSkillService(t *testing.T, action string, skillNames []string) (*AIService, *fakeChat, *fakeSkills) {
	t.Helper()
	model := &fakeChat{modelID: "m", chunks: []string{"结果"}}
	models := &fakeModels{
		model:  model,
		models: []*types.Model{{ID: "m", Type: types.ModelTypeKnowledgeQA}},
	}
	agents := &fakeAgents{byID: map[string]*types.CustomAgent{
		"a1": {
			ID: "a1",
			Config: types.CustomAgentConfig{
				ModelID:         "m",
				SystemPrompt:    "你是编辑",
				SandboxConfigID: "cfg-1",
			},
		},
	}}
	skills := &fakeSkills{configID: "cfg-1", rows: []*types.TenantSkillEntity{
		{Name: "brand-tone", Description: "品牌文风", Instructions: "短句、克制。", Status: types.SkillStatusReady, Enabled: true},
		{Name: "other", Description: "别的", Instructions: "不要用。", Status: types.SkillStatusReady, Enabled: true},
	}}
	svc := newInlineService(models, agents, nil).WithSkills(skills)
	stream, err := svc.InlineStream(inlineCtx(), types.InlineAIRequest{
		Action: action, Text: "原文", AgentID: "a1", SkillNames: skillNames,
	})
	require.NoError(t, err)
	_, _, _ = collectInline(t, stream)
	return svc, model, skills
}

// 改写动作带技能时，系统提示里出现「只被选中的那一份」说明。
func TestInlineStream_PolishInjectsSelectedSkillGuide(t *testing.T) {
	_, model, skills := newSkillService(t, types.WorkbenchAIActionPolish, []string{"brand-tone"})
	require.Greater(t, skills.calls, 0)
	require.NotEmpty(t, model.lastMessages)
	system := model.lastMessages[0].Content
	assert.Contains(t, system, "brand-tone")
	assert.Contains(t, system, "短句、克制。")
	assert.NotContains(t, system, "不要用。", "没选的技能不能进提示词")
}

// 非改写动作即使带了技能名也不注入：总结/翻译/纠错的输出契约是固定的。
func TestInlineStream_NonRewriteActionIgnoresSkills(t *testing.T) {
	_, model, skills := newSkillService(t, types.WorkbenchAIActionSummarize, []string{"brand-tone"})
	assert.Zero(t, skills.calls, "非改写动作不该去读技能清单")
	system := model.lastMessages[0].Content
	assert.NotContains(t, system, "brand-tone")
}

// 技能名不在可用集合里（拼错、被删、越权）时静默忽略，改写照常进行。
func TestInlineStream_UnknownSkillIsIgnored(t *testing.T) {
	_, model, _ := newSkillService(t, types.WorkbenchAIActionPolish, []string{"not-exist"})
	system := model.lastMessages[0].Content
	assert.NotContains(t, system, "not-exist")
	assert.Contains(t, system, "你是编辑", "智能体人格仍然生效")
}

// 未注入技能来源时请求里的技能名被忽略，改写保持原行为。
func TestInlineStream_NoSkillProviderKeepsRewriteWorking(t *testing.T) {
	model := &fakeChat{modelID: "m", chunks: []string{"结果"}}
	agents := &fakeAgents{byID: map[string]*types.CustomAgent{
		"a1": {ID: "a1", Config: types.CustomAgentConfig{ModelID: "m", SandboxConfigID: "cfg-1"}},
	}}
	svc := newInlineService(&fakeModels{
		model:  model,
		models: []*types.Model{{ID: "m", Type: types.ModelTypeKnowledgeQA}},
	}, agents, nil)

	stream, err := svc.InlineStream(inlineCtx(), types.InlineAIRequest{
		Action: "polish", Text: "原文", AgentID: "a1", SkillNames: []string{"brand-tone"},
	})
	require.NoError(t, err)
	text, done, failed := collectInline(t, stream)
	assert.Equal(t, "结果", text)
	assert.True(t, done)
	assert.False(t, failed)
}
