package sop

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
)

// staticInventory 是测试用固定清单实现。
type staticInventory struct {
	inv Inventory
	err error
}

func (s staticInventory) Inventory(context.Context, uint64) (Inventory, error) {
	return s.inv, s.err
}

// stubRoleLister 返回预置角色清单（用于验证角色技能范围加载）。
type stubRoleLister struct {
	roles []*types.CustomAgent
	err   error
}

func (s stubRoleLister) ListAgentsByTenantID(context.Context, uint64) ([]*types.CustomAgent, error) {
	return s.roles, s.err
}

// 真实清单：只收启用 MCP 与已安装且启用的技能，并包含内置默认 know-kb。
func TestRealInventoryFiltersDisabledResources(t *testing.T) {
	inv, err := NewRealInventory(
		stubMCPs{services: []*types.MCPService{
			{ID: "m1", Name: "github", Enabled: true},
			{ID: "m2", Name: "disabled-mcp", Enabled: false},
		}},
		stubSkills{names: []string{"github-trending", "gzh-design"}},
	).Inventory(context.Background(), 1)
	require.NoError(t, err)
	require.True(t, inv.Enforce, "真实清单必须标记为强制口径")
	require.Equal(t, []string{"github", types.SopDefaultMCPServer}, inv.MCPs)
	require.Equal(t, []string{"github-trending", "gzh-design"}, inv.Skills)
}

// 即使未提供服务端清单（Enforce=false），提示词也必须包含选型与能力缺口规则。
func TestInventoryPromptBlockIncludesGapGuidanceWithoutEnforce(t *testing.T) {
	block := InventoryPromptBlock(Inventory{})
	require.Contains(t, block, "不要填写 skills / mcp")
	require.Contains(t, block, "capability_gaps")
	require.Contains(t, block, "script 节点")

	withInv := InventoryPromptBlock(Inventory{
		Skills: []string{"gzh-design"}, MCPs: []string{"know-kb"}, Enforce: true,
	})
	require.Contains(t, withInv, "gzh-design")
	require.Contains(t, withInv, "capability_gaps")
}

// 能力缺口归一化：过滤空 need、去重、限量、截断超长字段。
func TestNormalizeCapabilityGaps(t *testing.T) {
	def := &types.SopDefinition{Nodes: []types.SopNode{{ID: "n1", Name: "采集"}}}
	long := strings.Repeat("长", maxCapabilityGapFieldRunes+50)
	gaps := []CapabilityGap{
		{NodeID: "采集", Need: "GitHub MCP"},
		{NodeID: "采集", Need: "GitHub MCP"}, // 重复
		{NodeID: "n1", Need: "  "},         // 空 need
		{NodeID: "n1", Need: long, Reason: long},
	}
	out := normalizeCapabilityGaps(gaps, def)
	require.Len(t, out, 2)
	require.Equal(t, "n1", out[0].NodeID, "节点名称映射回 id")
	require.LessOrEqual(t, len([]rune(out[1].Need)), maxCapabilityGapFieldRunes+1)
	require.LessOrEqual(t, len([]rune(out[1].Reason)), maxCapabilityGapFieldRunes+1)

	// 超过上限截断到 maxCapabilityGaps 条
	many := make([]CapabilityGap, 0, maxCapabilityGaps+5)
	for i := 0; i < maxCapabilityGaps+5; i++ {
		many = append(many, CapabilityGap{NodeID: "n1", Need: fmt.Sprintf("cap-%d", i)})
	}
	require.Len(t, normalizeCapabilityGaps(many, def), maxCapabilityGaps)
}

// 真实清单同时加载角色与角色技能范围；提示词展示可用角色及技能约束。
func TestRealInventoryLoadsAgentsAndRoleScopes(t *testing.T) {
	inv, err := NewRealInventory(
		stubMCPs{}, stubSkills{names: []string{"a", "b"}},
	).WithRoles(stubRoleLister{roles: []*types.CustomAgent{
		{ID: "r1", Name: "产品助理", Config: types.CustomAgentConfig{SkillsSelectionMode: "selected", SelectedSkills: []string{"a"}}},
		{ID: "r2", Name: "写作助手", Config: types.CustomAgentConfig{SkillsSelectionMode: "none"}},
	}}).Inventory(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, inv.Agents, 2)
	require.Contains(t, inv.RoleScopes, "r1")
	require.Equal(t, "selected", inv.RoleScopes["r1"].Mode)
	require.Equal(t, []string{"a"}, inv.RoleScopes["r1"].SelectedSkills)
	require.Equal(t, "none", inv.RoleScopes["r2"].Mode)

	block := InventoryPromptBlock(inv)
	require.Contains(t, block, "可用执行角色")
	require.Contains(t, block, "产品助理（r1）")
	require.Contains(t, block, "仅可用：a")
	require.Contains(t, block, "写作助手（r2）：不使用技能")
}

// 内置智能体（builtin-*）不得进入 SOP 执行角色清单与角色技能范围。
func TestRealInventoryExcludesBuiltinAgents(t *testing.T) {
	inv, err := NewRealInventory(stubMCPs{}, stubSkills{}).WithRoles(stubRoleLister{roles: []*types.CustomAgent{
		{ID: types.BuiltinSmartReasoningID, Name: "智能推理", IsBuiltin: true},
		{ID: "builtin-quick-answer", Name: "快速问答"},
		{ID: "r1", Name: "产品助理"},
	}}).Inventory(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, inv.Agents, 1)
	require.Equal(t, "r1", inv.Agents[0].ID)
	require.NotContains(t, inv.RoleScopes, types.BuiltinSmartReasoningID)
	require.NotContains(t, inv.RoleScopes, "builtin-quick-answer")
	require.NotContains(t, InventoryPromptBlock(inv), types.BuiltinSmartReasoningID)
}

// 真实清单口径下：空角色清单也不放行任意 agent_id；校验与执行器应用口径一致。
func TestBuiltinAgentRejectedByInventoryValidation(t *testing.T) {
	def := &types.SopDefinition{Nodes: []types.SopNode{{
		ID: "n1", Name: "分析", Type: types.SopNodeTypeAgent,
		Executor: types.SopNodeExecutor{Kind: types.SopExecutorPlatformAgent, AgentID: types.BuiltinSmartReasoningID},
	}}}
	inv := Inventory{Enforce: true, Agents: []InventoryItem{{ID: "r1", Name: "产品助理"}}}
	errs := ValidateDefinitionInventory(def, inv)
	require.NotEmpty(t, errs)
	require.Contains(t, errs[0], types.BuiltinSmartReasoningID)

	raw := []byte(`{"kind":"platform_agent","agent_id":"builtin-smart-reasoning"}`)
	var exec types.SopNodeExecutor
	reason := applyExecutor(&exec, raw, inv)
	require.NotEmpty(t, reason)
	require.Contains(t, reason, "执行角色不存在或不可用")

	// 空角色清单 + Enforce 也必须拒绝（不能按「空=不限制」放行）。
	emptyInv := Inventory{Enforce: true}
	require.NotEmpty(t, ValidateDefinitionInventory(def, emptyInv))
	var exec2 types.SopNodeExecutor
	require.NotEmpty(t, applyExecutor(&exec2, raw, emptyInv))

	// 正常自定义角色仍可通过。
	okRaw := []byte(`{"kind":"platform_agent","agent_id":"r1"}`)
	var exec3 types.SopNodeExecutor
	require.Empty(t, applyExecutor(&exec3, okRaw, inv))
	require.Equal(t, "r1", exec3.AgentID)
}

// 角色范围过滤：节点选了角色不允许的技能时会被移除、记为能力缺口，并在校验时报错。
func TestRoleScopeFiltersSkills(t *testing.T) {
	inv := Inventory{
		Skills:  []string{"a", "b"},
		MCPs:    []string{"know-kb"},
		Enforce: true,
		RoleScopes: map[string]RoleSkillScope{
			"r1": {AgentID: "r1", Name: "产品助理", Mode: "selected", SelectedSkills: []string{"a"}},
		},
	}
	def := &types.SopDefinition{Nodes: []types.SopNode{{
		ID: "n1", Name: "采集", Type: types.SopNodeTypeAgent,
		Executor: types.SopNodeExecutor{Kind: "platform_agent", AgentID: "r1"},
		Skills:   []string{"a", "b"},
		MCP:      []string{"know-kb"},
	}}}

	gaps := CollectDroppedInventoryGaps(def, inv)
	require.Len(t, gaps, 1)
	require.Equal(t, "技能：b", gaps[0].Need)
	require.Contains(t, gaps[0].Reason, "产品助理")

	notes := SanitizeInventoryRefs(def, inv)
	require.NotEmpty(t, notes)
	require.Contains(t, strings.Join(notes, "；"), "产品助理")
	require.Equal(t, []string{"a"}, def.Nodes[0].Skills, "越权技能被移除，合法技能保留")

	// 校验同样按角色范围拦截
	def.Nodes[0].Skills = []string{"a", "b"}
	errs := ValidateDefinitionInventory(def, inv)
	require.Len(t, errs, 1)
	require.Contains(t, errs[0], "产品助理")
	require.Contains(t, errs[0], "b")

	// 提示词按节点角色收窄技能
	scoped := ScopedInventoryForNode(inv, &def.Nodes[0])
	require.Equal(t, []string{"a"}, scoped.Skills)
	require.Nil(t, scoped.RoleScopes)
}

// 模型漏报能力缺口时的服务端兜底：无可用技能/外部 MCP 且任务明显联网时补缺口。
func TestFallbackCapabilityGaps(t *testing.T) {
	inv := Inventory{Skills: []string{}, MCPs: []string{"know-kb"}, Enforce: true}
	external := &types.SopDefinition{Nodes: []types.SopNode{{
		ID: "n1", Name: "采集", Type: types.SopNodeTypeAgent,
		TaskPrompt: "每天抓取 GitHub 上昨日升星最快的仓库",
		MCP:        []string{"know-kb"},
	}}}
	gaps := FallbackCapabilityGaps(external, inv, nil)
	require.Len(t, gaps, 1)
	require.Contains(t, gaps[0].Need, "外部")
	require.Equal(t, "n1", gaps[0].NodeID)

	// 非外部任务不补
	internal := &types.SopDefinition{Nodes: []types.SopNode{{
		ID: "n1", Name: "总结", Type: types.SopNodeTypeAgent, TaskPrompt: "总结昨天的会议纪要",
		MCP: []string{"know-kb"},
	}}}
	require.Empty(t, FallbackCapabilityGaps(internal, inv, nil))

	// 已有技能、外部 MCP 或开启联网搜索时不补
	hasSkill := &types.SopDefinition{Nodes: []types.SopNode{{
		ID: "n1", Type: types.SopNodeTypeAgent, Skills: []string{"gzh-design"},
		TaskPrompt: "抓取 GitHub 榜单", MCP: []string{"know-kb"},
	}}}
	require.Empty(t, FallbackCapabilityGaps(hasSkill, inv, nil))
	hasMCP := &types.SopDefinition{Nodes: []types.SopNode{{
		ID: "n1", Type: types.SopNodeTypeAgent, TaskPrompt: "抓取 GitHub 榜单", MCP: []string{"github"},
	}}}
	require.Empty(t, FallbackCapabilityGaps(hasMCP, inv, nil))
	hasWebSearch := &types.SopDefinition{Nodes: []types.SopNode{{
		ID: "n1", Type: types.SopNodeTypeAgent, TaskPrompt: "抓取 GitHub 榜单",
		MCP: []string{"know-kb"}, WebSearchEnabled: true,
	}}}
	require.Empty(t, FallbackCapabilityGaps(hasWebSearch, inv, nil))

	// 模型已报该节点「联网/外部能力」相关缺口时不重复补
	require.Empty(t, FallbackCapabilityGaps(external, inv,
		[]CapabilityGap{{NodeID: "n1", Need: "GitHub MCP"}}))
	// 仅报了无关缺口（如引用缺失技能）仍应补联网缺口
	require.Len(t, FallbackCapabilityGaps(external, inv,
		[]CapabilityGap{{NodeID: "n1", Need: "技能：ghost-skill"}}), 1)
}

// 解析链路兜底：模型只写了未知技能且没报缺口时，服务端补出缺口并进 warnings。
func TestParseFlowDraftFallbackGapsWhenModelOmits(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	inv := Inventory{Skills: []string{}, MCPs: []string{"know-kb"}, Enforce: true}
	raw := `{"nodes":[{"id":"n1","name":"采集","type":"agent",
		"skills":["ghost-skill"],"task_prompt":"每天抓取 GitHub 升星榜"}],"edges":[]}`
	draft, err := svc.ParseFlowDraftWithInventory(context.Background(), raw, inv)
	require.NoError(t, err)
	// 一条来自被清理的未知技能，一条来自联网任务兜底
	var needs []string
	for _, g := range draft.CapabilityGaps {
		needs = append(needs, g.Need)
	}
	require.Contains(t, strings.Join(needs, "、"), "技能：ghost-skill")
	require.Contains(t, strings.Join(needs, "、"), "联网/外部数据访问能力")
	require.Contains(t, strings.Join(draft.Warnings, "；"), "能力缺口")
}

// 清单校验：未知技能/MCP 逐条返回白话错误；内置默认 MCP 始终放行。
func TestValidateDefinitionInventory(t *testing.T) {
	def := &types.SopDefinition{Nodes: []types.SopNode{{
		ID: "n1", Name: "采集", Type: types.SopNodeTypeAgent,
		Skills: []string{"ghost-skill"},
		MCP:    []string{"know-kb", "ghost-mcp"},
	}}}
	errs := ValidateDefinitionInventory(def, Inventory{
		Skills: []string{"gzh-design"}, MCPs: []string{"know-kb"}, Enforce: true,
	})
	require.Len(t, errs, 2)
	require.Contains(t, errs[0], "ghost-skill")
	require.Contains(t, errs[1], "ghost-mcp")

	// 非强制清单（旧调用/测试）不校验。
	require.Empty(t, ValidateDefinitionInventory(def, Inventory{}))
}
