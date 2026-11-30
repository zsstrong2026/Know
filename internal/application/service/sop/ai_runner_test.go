package sop

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
)

// stubModels 返回预置模型清单。
type stubModels struct{ models []*types.Model }

func (s stubModels) ListModels(_ context.Context) ([]*types.Model, error) {
	return s.models, nil
}

// 助手角色必须自带模型：合成的角色不属于 AgentQA 的内置回退名单，
// 模型为空会直接以「未配置模型」失败（SSE 500 的根因）。
func TestQARunnerAgentFillsModelAndDisablesTools(t *testing.T) {
	runner := NewQARunner(QADeps{
		Models: stubModels{models: []*types.Model{
			{ID: "m-other", Type: types.ModelTypeEmbedding, Status: types.ModelStatusActive},
			{ID: "m-chat", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
		}},
	})
	agent, err := runner.agent(context.Background(), AIRequest{TenantID: 7, System: "只输出 JSON"})
	require.NoError(t, err)

	require.Equal(t, "m-chat", agent.Config.ModelID)
	require.Equal(t, uint64(7), agent.TenantID)
	require.False(t, agent.IsBuiltin, "非内置，AgentQA 才不会再走内置回退分支")
	require.Equal(t, "none", agent.Config.KBSelectionMode)
	require.Empty(t, agent.Config.AllowedTools)
	require.Equal(t, types.AssistantAccessReadOnly, agent.Config.AccessLevel)
	require.Contains(t, agent.Config.SystemPrompt, "只输出 JSON")
}

// 角色自带模型时保留原值，不被工作区默认覆盖。
func TestQARunnerAgentKeepsConfiguredModel(t *testing.T) {
	runner := NewQARunner(QADeps{
		Role:   &types.CustomAgent{Config: types.CustomAgentConfig{ModelID: "role-model"}},
		Models: stubModels{models: []*types.Model{{ID: "m-chat", Type: types.ModelTypeKnowledgeQA}}},
	})
	agent, err := runner.agent(context.Background(), AIRequest{TenantID: 1})
	require.NoError(t, err)
	require.Equal(t, "role-model", agent.Config.ModelID)
}

// 工作区没有可用聊天模型时保持为空：让 AgentQA 自己报「模型未配置」。
func TestQARunnerAgentLeavesModelEmptyWithoutCandidates(t *testing.T) {
	runner := NewQARunner(QADeps{Models: stubModels{}})
	agent, err := runner.agent(context.Background(), AIRequest{TenantID: 1})
	require.NoError(t, err)
	require.Empty(t, agent.Config.ModelID)
}

// stubAgents 按 id 返回预置智能体；未命中返回错误（模拟已删除/跨租户）。
type stubAgents struct{ agents map[string]*types.CustomAgent }

func (s stubAgents) GetAgentByID(_ context.Context, id string) (*types.CustomAgent, error) {
	if agent, ok := s.agents[id]; ok {
		return agent, nil
	}
	return nil, ErrSopAIAgentUnavailable
}

// 用户选了智能体时借用它的模型与提示词，但知识库/工具/技能一律不继承。
func TestQARunnerAgentUsesSelectedAgentOnlyForPromptAndModel(t *testing.T) {
	role := &types.CustomAgent{ID: "a1", Config: types.CustomAgentConfig{
		ModelID:         "m-agent",
		SystemPrompt:    "你是资深需求分析师",
		KBSelectionMode: "all",
		AllowedTools:    []string{"edit"},
	}}
	runner := NewQARunner(QADeps{
		Agents: stubAgents{agents: map[string]*types.CustomAgent{"a1": role}},
		Models: stubModels{models: []*types.Model{{ID: "m-chat", Type: types.ModelTypeKnowledgeQA}}},
	})
	agent, err := runner.agent(context.Background(), AIRequest{TenantID: 1, AgentID: "a1"})
	require.NoError(t, err)
	require.Equal(t, "m-agent", agent.Config.ModelID, "智能体自带模型优先")
	require.Contains(t, agent.Config.SystemPrompt, "资深需求分析师")
	require.Equal(t, "none", agent.Config.KBSelectionMode)
	require.Empty(t, agent.Config.AllowedTools)
	require.Equal(t, types.AssistantAccessReadOnly, agent.Config.AccessLevel)
}

// 智能体已删除时给出可照做的业务错误，而不是内部 500。
func TestQARunnerAgentRejectsUnavailableAgent(t *testing.T) {
	runner := NewQARunner(QADeps{Agents: stubAgents{agents: map[string]*types.CustomAgent{}}})
	_, err := runner.agent(context.Background(), AIRequest{TenantID: 1, AgentID: "gone"})
	require.ErrorIs(t, err, ErrSopAIAgentUnavailable)
}
