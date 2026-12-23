package sop

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
)

// stubRunner 按序返回预置文本（多轮追问/编排用）。
type stubRunner struct {
	texts  []string
	calls  []AIRequest
	failOn int
}

func (r *stubRunner) Ask(_ context.Context, req AIRequest) (string, string, error) {
	r.calls = append(r.calls, req)
	if r.failOn > 0 && len(r.calls) == r.failOn {
		return "", "", context.DeadlineExceeded
	}
	idx := len(r.calls) - 1
	if idx >= len(r.texts) {
		idx = len(r.texts) - 1
	}
	return r.texts[idx], "sess-1", nil
}

// stubItemAPI 返回预置事项与附件。
type stubItemAPI struct {
	item *types.SopItem
	atts []types.SopItemAttachment
}

func (s stubItemAPI) Get(_ context.Context, _ uint64, _ string) (*types.SopItem, error) {
	if s.item == nil {
		return nil, context.Canceled
	}
	return s.item, nil
}

func (s stubItemAPI) ListAttachments(
	_ context.Context, _ uint64, _ string,
) ([]types.SopItemAttachment, error) {
	return s.atts, nil
}

// stubClarifications 记录澄清落库。
type stubClarifications struct{ added []types.SopItemClarification }

func (c *stubClarifications) AddClarification(_ context.Context, cl *types.SopItemClarification) error {
	c.added = append(c.added, *cl)
	return nil
}

func validDef() types.SopDefinition {
	return types.SopDefinition{
		Nodes: []types.SopNode{
			{ID: "n0", Name: "分析", Type: types.SopNodeTypeAgent},
			{ID: "n1", Name: "实现", Type: types.SopNodeTypeAgent},
		},
		Edges: []types.SopEdge{{ID: "e1", Source: "n0", Target: "n1"}},
	}
}

func TestApplyNodeOpsValidatesInventory(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	inv := Inventory{
		Agents: []InventoryItem{{ID: "a1", Name: "工程师"}},
		CLIs:   []string{"zcode"},
		Models: []InventoryItem{{ID: "m1", Name: "默认"}},
		Skills: []string{"go-test"},
		MCPs:   []string{"know-kb"},
	}
	ops := `{"ops":[
		{"op":"set","node_id":"n1","fields":{"executor":{"kind":"platform_agent","agent_id":"a1"}}},
		{"op":"set","node_id":"n1","fields":{"executor":{"kind":"platform_agent","agent_id":"不存在"}}},
		{"op":"set","node_id":"nX","fields":{"name":"幽灵节点"}}
	]}`
	res, err := svc.ApplyNodeOps(context.Background(), validDef(), ops, inv)
	require.NoError(t, err)
	require.Len(t, res.Applied, 1)
	require.Len(t, res.Skipped, 2)
	require.Contains(t, res.Skipped[0].Reason, "执行角色不存在")
	require.Contains(t, res.Skipped[1].Reason, "节点不存在")
	require.Equal(t, "a1", res.Definition.Nodes[1].Executor.AgentID)
}

// 打回目标必须是上游；不是就跳过并说明。
func TestApplyNodeOpsRejectTargetMustBeUpstream(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	ops := `{"ops":[{"op":"set","node_id":"n0","fields":{"on_failure":"reject","reject_to":"n1"}}]}`
	res, err := svc.ApplyNodeOps(context.Background(), validDef(), ops, Inventory{})
	require.NoError(t, err)
	require.Empty(t, res.Applied)
	require.Len(t, res.Skipped, 1)
	require.Contains(t, res.Skipped[0].Reason, "上游")

	ok := `{"ops":[{"op":"set","node_id":"n1","fields":{"on_failure":"reject","reject_to":"n0"}}]}`
	res, err = svc.ApplyNodeOps(context.Background(), validDef(), ok, Inventory{})
	require.NoError(t, err)
	require.Len(t, res.Applied, 1)
}

// gate_commands 永不被 AI 直写：末尾按定义重算。
func TestApplyNodeOpsIgnoresGateCommands(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	def := validDef()
	def.Nodes[1].ArtifactOutputs = []types.SopArtifactOutput{{
		Name: "r", Path: "out/a.md", Check: types.SopArtifactCheck{Type: "exists"},
	}}
	ops := `{"ops":[{"op":"set","node_id":"n1","fields":{"gate_commands":["rm -rf /"],"name":"改名"}}]}`
	res, err := svc.ApplyNodeOps(context.Background(), def, ops, Inventory{})
	require.NoError(t, err)
	require.Equal(t, "改名", res.Definition.Nodes[1].Name)
	for _, cmd := range res.Definition.Nodes[1].GateCommands {
		require.NotContains(t, cmd, "rm -rf")
	}
	require.NotEmpty(t, res.Definition.Nodes[1].GateCommands, "派生命令按产物契约重算")
}

// 节点类型决定 AI 可写字段：人工关口拒收任务书/交付物，脚本拒收智能体字段。
func TestApplyNodeOpsRespectsNodeType(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	def := types.SopDefinition{
		Nodes: []types.SopNode{
			{ID: "n0", Name: "实现", Type: types.SopNodeTypeAgent},
			{ID: "n1", Name: "验收", Type: types.SopNodeTypeApproval},
			{ID: "n2", Name: "预览", Type: types.SopNodeTypePreview},
		},
		Edges: []types.SopEdge{{ID: "e1", Source: "n0", Target: "n1"}, {ID: "e2", Source: "n1", Target: "n2"}},
	}

	ops := `{"ops":[
		{"op":"set","node_id":"n1","fields":{"approver_hint":"确认可以交付","task_prompt":"做点什么","artifact_outputs":[{"name":"a","path":"out/a.md"}]}},
		{"op":"set","node_id":"n2","fields":{"script":"npm run build","preview_entry":"out/index.html","executor":{"kind":"platform_agent"}}}
	]}`
	res, err := svc.ApplyNodeOps(context.Background(), def, ops, Inventory{})
	require.NoError(t, err)

	approval := res.Definition.Nodes[1]
	require.Equal(t, "确认可以交付", approval.ApproverHint)
	require.Empty(t, approval.TaskPrompt, "人工关口不接收任务书")
	require.Empty(t, approval.ArtifactOutputs, "人工关口不产出交付物")

	preview := res.Definition.Nodes[2]
	require.Equal(t, "npm run build", preview.Script)
	require.Equal(t, "out/index.html", preview.PreviewEntry)
	require.Empty(t, preview.Executor.Kind, "预览构建不挂智能体执行器")
}

// 联网搜索只允许 agent 节点写入；其他类型忽略。
func TestApplyNodeOpsWebSearchAgentOnly(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	def := types.SopDefinition{
		Nodes: []types.SopNode{
			{ID: "n0", Name: "检索", Type: types.SopNodeTypeAgent},
			{ID: "n1", Name: "验收", Type: types.SopNodeTypeApproval},
		},
		Edges: []types.SopEdge{{ID: "e1", Source: "n0", Target: "n1"}},
	}
	ops := `{"ops":[
		{"op":"set","node_id":"n0","fields":{"web_search_enabled":true}},
		{"op":"set","node_id":"n1","fields":{"web_search_enabled":true}}
	]}`
	res, err := svc.ApplyNodeOps(context.Background(), def, ops, Inventory{})
	require.NoError(t, err)
	require.True(t, res.Definition.Nodes[0].WebSearchEnabled)
	require.False(t, res.Definition.Nodes[1].WebSearchEnabled)
}

// 增删节点/连线。
func TestApplyNodeOpsGraphEdits(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	ops := `{"ops":[
		{"op":"add_node","node_id":"n2","fields":{"name":"验收","type":"agent"}},
		{"op":"add_edge","from_id":"n1","to_id":"n2"},
		{"op":"remove_edge","edge_id":"e1"},
		{"op":"remove_node","node_id":"n0"}
	]}`
	res, err := svc.ApplyNodeOps(context.Background(), validDef(), ops, Inventory{})
	require.NoError(t, err)
	require.Len(t, res.Applied, 4)
	require.Len(t, res.Definition.Nodes, 2, "删掉 n0、加了 n2")
	require.Len(t, res.Definition.Edges, 1, "删 e1、加 n1→n2")
	require.Equal(t, "n1", res.Definition.Edges[0].Source)

	// 重复 id 被拒
	dup := `{"ops":[{"op":"add_node","node_id":"n1","fields":{"name":"重名"}}]}`
	res, err = svc.ApplyNodeOps(context.Background(), validDef(), dup, Inventory{})
	require.NoError(t, err)
	require.Contains(t, res.Skipped[0].Reason, "已存在")
}

// 草稿解析：归一化 + 派生命令 + warnings，状态恒为 draft。
func TestParseFlowDraftDraftOnly(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	raw := "```json\n{\"nodes\":[{\"id\":\"n1\",\"name\":\"分析\",\"type\":\"agent\",\"task_prompt\":\"x\"}],\"edges\":[]}\n```"
	draft, err := svc.ParseFlowDraft(context.Background(), raw)
	require.NoError(t, err)
	require.Equal(t, "draft", draft.Status)
	require.Len(t, draft.Definition.Nodes, 1)
	require.Equal(t, 3, draft.Definition.Nodes[0].MaxAttempts, "归一化补默认值")
	require.Empty(t, draft.Warnings, "草稿允许缺执行器，不应报错")

	// 结构性错误（打回缺目标）以警告形式返回给画布，而不是让整份草稿失败。
	bad := `{"nodes":[{"id":"n1","name":"坏","type":"agent","on_failure":"reject"}]}`
	draft, err = svc.ParseFlowDraft(context.Background(), bad)
	require.NoError(t, err)
	require.NotEmpty(t, draft.Warnings)
	require.Contains(t, draft.Warnings[0], "打回哪一步")
}

// 服务端真实清单生效时：草稿里 AI 编造的技能/MCP 被剥离并告警，名单内的保留。
func TestParseFlowDraftWithInventoryStripsUnknownRefs(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	inv := Inventory{
		Skills:  []string{"gzh-design"},
		MCPs:    []string{"know-kb", "github"},
		Enforce: true,
	}
	raw := `{"nodes":[{
		"id":"n1","name":"采集","type":"agent",
		"skills":["github-trending","gzh-design"],
		"mcp":["github","web-fetch"],
		"task_prompt":"抓取数据"
	}],"edges":[]}`
	draft, err := svc.ParseFlowDraftWithInventory(context.Background(), raw, inv)
	require.NoError(t, err)
	node := draft.Definition.Nodes[0]
	require.Equal(t, []string{"gzh-design"}, node.Skills, "不在清单的技能被剥离，清单内的保留")
	require.Equal(t, []string{"github"}, node.MCP, "不在清单的 MCP 被剥离")
	require.NotEmpty(t, draft.Warnings)
	require.Contains(t, strings.Join(draft.Warnings, "；"), "github-trending")
	require.Contains(t, strings.Join(draft.Warnings, "；"), "web-fetch")
}

// 全部引用都不存在时回退为继承默认（nil），而不是留空数组把能力全关。
func TestParseFlowDraftWithInventoryAllUnknownFallsBackToDefaults(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	inv := Inventory{Skills: []string{}, MCPs: []string{"know-kb"}, Enforce: true}
	raw := `{"nodes":[{
		"id":"n1","name":"采集","type":"agent",
		"skills":["ghost-skill"],
		"mcp":["ghost-mcp"],
		"task_prompt":"抓取数据"
	}],"edges":[]}`
	draft, err := svc.ParseFlowDraftWithInventory(context.Background(), raw, inv)
	require.NoError(t, err)
	node := draft.Definition.Nodes[0]
	require.Nil(t, node.Skills, "无有效技能时回退为角色默认（nil）")
	require.Equal(t, []string{"know-kb"}, node.MCP, "无有效 MCP 时回退为默认 MCP")
	require.NotEmpty(t, draft.Warnings)
}

// 能力缺口：结构化字段回传，同时转成白话 warnings（含补装引导）。
func TestParseFlowDraftWithCapabilityGaps(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	raw := `{"nodes":[{"id":"n1","name":"采集","type":"script","script":"curl https://api.github.com"}],
		"edges":[],
		"capability_gaps":[
			{"node_id":"采集","need":"GitHub MCP","reason":"当前没有启用的 MCP 服务","suggestion":"到 MCP 服务里配置 GitHub MCP"},
			{"node_id":"n1","need":"  "}
		]}`
	draft, err := svc.ParseFlowDraftWithInventory(context.Background(), raw,
		Inventory{Skills: []string{}, MCPs: []string{"know-kb"}, Enforce: true})
	require.NoError(t, err)
	require.Len(t, draft.CapabilityGaps, 1, "空 need 被过滤")
	gap := draft.CapabilityGaps[0]
	require.Equal(t, "n1", gap.NodeID, "节点名称映射回 id")
	require.Equal(t, "GitHub MCP", gap.Need)
	require.Contains(t, strings.Join(draft.Warnings, "；"), "能力缺口")
	require.Contains(t, strings.Join(draft.Warnings, "；"), "GitHub MCP")
	require.Contains(t, strings.Join(draft.Warnings, "；"), "平台设置")
}

// node 模式同样支持 capability_gaps 输出。
func TestApplyNodeOpsCapabilityGaps(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	payload := `{"ops":[{"op":"set","node_id":"n1","fields":{"name":"写作"}}],
		"capability_gaps":[{"node_id":"n1","need":"公众号排版技能","reason":"清单没有合适技能","suggestion":"安装 gzh-design"}]}`
	res, err := svc.ApplyNodeOps(context.Background(), validDef(), payload,
		Inventory{Skills: []string{}, MCPs: []string{"know-kb"}, Enforce: true})
	require.NoError(t, err)
	require.Len(t, res.CapabilityGaps, 1)
	require.Equal(t, "公众号排版技能", res.CapabilityGaps[0].Need)
	require.Contains(t, strings.Join(res.Warnings, "；"), "能力缺口")
}

// node 模式同样剥离未知技能/MCP 并在 warnings 里说明。
func TestApplyNodeOpsStripsUnknownInventoryRefs(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	inv := Inventory{Skills: []string{"gzh-design"}, MCPs: []string{"know-kb"}, Enforce: true}
	ops := `{"ops":[{"op":"set","node_id":"n1","fields":{
		"skills":["gzh-design","ghost-skill"],"mcp":["ghost-mcp"]
	}}]}`
	res, err := svc.ApplyNodeOps(context.Background(), validDef(), ops, inv)
	require.NoError(t, err)
	require.Len(t, res.Applied, 1)
	node := res.Definition.Nodes[1]
	require.Equal(t, []string{"gzh-design"}, node.Skills)
	require.Equal(t, []string{"know-kb"}, node.MCP, "未知 MCP 被移除后回退默认")
	require.NotEmpty(t, res.Warnings)
	require.Contains(t, strings.Join(res.Warnings, "；"), "ghost-skill")
	require.Contains(t, strings.Join(res.Warnings, "；"), "ghost-mcp")
}
func TestApplyNodeOpsToleratesStringExecutor(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	ops := `{"ops":[
		{"op":"set","node_id":"n1","fields":{"executor":"platform_agent"}},
		{"op":"set","node_id":"n0","fields":{"executor":"实现工程师"}}
	]}`
	res, err := svc.ApplyNodeOps(context.Background(), validDef(), ops, Inventory{})
	require.NoError(t, err)
	require.Len(t, res.Applied, 1)
	require.Equal(t, types.SopExecutorPlatformAgent, res.Definition.Nodes[1].Executor.Kind)
	require.Len(t, res.Skipped, 1)
	require.Contains(t, res.Skipped[0].Reason, "要写成对象")
	require.Empty(t, res.Definition.Nodes[0].Executor.Kind, "语义不明的字符串不清空/不猜配置")
}

// 模型只给节点不给连线：按顺序补主干并说明，避免画布上一盘散沙。
func TestParseFlowDraftChainsMissingEdges(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	raw := `{"nodes":[
		{"id":"n1","name":"分析","type":"agent"},
		{"id":"n2","name":"实现","type":"agent"},
		{"id":"n3","name":"验收","type":"approval"}
	],"edges":[]}`
	draft, err := svc.ParseFlowDraft(context.Background(), raw)
	require.NoError(t, err)
	require.Len(t, draft.Definition.Edges, 2, "三个节点应补两条主干连线")
	require.Equal(t, "n1", draft.Definition.Edges[0].Source)
	require.Equal(t, "n2", draft.Definition.Edges[0].Target)
	require.Equal(t, "n3", draft.Definition.Edges[1].Target)
	require.NotEmpty(t, draft.Notes)
	require.Contains(t, draft.Notes[0], "自动串联")
	require.Empty(t, draft.Warnings, "补连线是修正说明，不是待修问题")

	// 模型给了连线时不改写
	withEdges := `{"nodes":[{"id":"n1"},{"id":"n2"}],"edges":[{"source":"n1","target":"n2","when":"success"}]}`
	draft, err = svc.ParseFlowDraft(context.Background(), withEdges)
	require.NoError(t, err)
	require.Len(t, draft.Definition.Edges, 1)
	require.Empty(t, draft.Warnings)
	require.Empty(t, draft.Notes)
}

// AI 把打回/返工写成反向流转边时，服务端清理成环回边，保留主干且不再报环警告。
func TestParseFlowDraftStripsCycleEdges(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	raw := `{"nodes":[
		{"id":"n1","name":"分析","type":"agent"},
		{"id":"n2","name":"实现","type":"script"},
		{"id":"n3","name":"验收","type":"approval"}
	],"edges":[
		{"source":"n1","target":"n2"},
		{"source":"n2","target":"n3"},
		{"source":"n3","target":"n2"},
		{"source":"n3","target":"n1"},
		{"source":"n2","target":"n2"}
	]}`
	draft, err := svc.ParseFlowDraft(context.Background(), raw)
	require.NoError(t, err)
	require.Len(t, draft.Definition.Edges, 2, "只保留主干，反向边与自环都移除")
	require.Equal(t, "n1", draft.Definition.Edges[0].Source)
	require.Equal(t, "n3", draft.Definition.Edges[1].Target)
	require.NotEmpty(t, draft.Notes)
	require.Contains(t, draft.Notes[0], "已移除")
	for _, w := range draft.Warnings {
		require.NotContains(t, w, "循环依赖", "清理后不应再报环依赖警告")
	}
}

// 节点编排新增连线会成环时必须跳过并给出白话原因。
func TestApplyNodeOpsRejectsCycleEdge(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	ops := `{"ops":[
		{"op":"add_edge","from_id":"n1","to_id":"n0"},
		{"op":"add_edge","from_id":"n0","to_id":"n0"}
	]}`
	res, err := svc.ApplyNodeOps(context.Background(), validDef(), ops, Inventory{})
	require.NoError(t, err)
	require.Empty(t, res.Applied)
	require.Len(t, res.Skipped, 2)
	require.Contains(t, res.Skipped[0].Reason, "环依赖")
	require.Contains(t, res.Skipped[1].Reason, "自己")
	require.Len(t, res.Definition.Edges, 1, "原连线不受影响")
}

// 同一对节点间允许并存不同条件边（如 route 分支 + default），同条件重复才拦截；
// 删边按 edge_id 精确删，不误删同节点对的其他分支边。
func TestApplyNodeOpsParallelConditionalEdges(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	ops := `{"ops":[
		{"op":"add_edge","from_id":"n0","to_id":"n1","when":"route:ok"},
		{"op":"add_edge","from_id":"n0","to_id":"n1","when":"default"},
		{"op":"add_edge","from_id":"n0","to_id":"n1","when":"route:ng"},
		{"op":"add_edge","from_id":"n0","to_id":"n1","when":"route:ok"}
	]}`
	res, err := svc.ApplyNodeOps(context.Background(), validDef(), ops, Inventory{})
	require.NoError(t, err)
	require.Len(t, res.Applied, 3, "三种不同条件各加一条")
	require.Len(t, res.Skipped, 1, "同条件重复被拒")
	require.Contains(t, res.Skipped[0].Reason, "已经存在")
	edges := res.Definition.Edges
	require.Len(t, edges, 4, "原 e1 + 新增 3 条")
	ids := map[string]bool{}
	for _, e := range edges {
		require.False(t, ids[e.ID], "连线 id 必须唯一: %s", e.ID)
		ids[e.ID] = true
	}
	// 按 edge_id 只删一条，其余并行边保留
	var defaultEdge types.SopEdge
	for _, e := range edges {
		if e.When == "default" {
			defaultEdge = e
		}
	}
	require.NotEmpty(t, defaultEdge.ID)
	del := `{"ops":[{"op":"remove_edge","edge_id":"` + defaultEdge.ID + `"}]}`
	after, err := svc.ApplyNodeOps(context.Background(), res.Definition, del, Inventory{})
	require.NoError(t, err)
	require.Len(t, after.Definition.Edges, 3, "只删 default 那一条")
	for _, e := range after.Definition.Edges {
		require.NotEqual(t, "default", e.When)
	}
}

// 连线写成 from/to（模型常见写法）按 source/target 归一，否则画布上会缺连线。
func TestParseFlowDraftAcceptsFromToEdges(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	raw := `{"nodes":[{"id":"n1","type":"agent"},{"id":"n2","type":"agent"}],
		"edges":[{"from":"n1","to":"n2"}]}`
	draft, err := svc.ParseFlowDraft(context.Background(), raw)
	require.NoError(t, err)
	require.Len(t, draft.Definition.Edges, 1)
	require.Equal(t, "n1", draft.Definition.Edges[0].Source)
	require.Equal(t, "n2", draft.Definition.Edges[0].Target)
	require.Equal(t, "n1->n2", draft.Definition.Edges[0].ID)
}

// 拆解：解析拆解卡（目标/子事项/验收），过滤空标题；模型只给数组时也兼容。
func TestBreakdownParsesBreakdownCard(t *testing.T) {
	runner := &stubRunner{texts: []string{
		`{"goal":"把登录改造成 SSO","sub_items":[{"title":"子事项1","description":"x"},{"title":"  "}],"acceptance":"能单点登录"}`,
	}}
	svc := NewAIService(runner, stubItemAPI{}, &stubClarifications{})
	card, err := svc.Breakdown(context.Background(), 1, "p1", ItemDraft{Title: "大需求", Instruction: "直接给结果"})
	require.NoError(t, err)
	require.Equal(t, BreakdownPhaseBreakdown, card.Phase, "没有追问=直接给拆解结果")
	require.Equal(t, "把登录改造成 SSO", card.Goal)
	require.Equal(t, "能单点登录", card.Acceptance)
	require.Len(t, card.SubItems, 1, "空标题被过滤")
	require.Equal(t, "子事项1", card.SubItems[0].Title)
	require.Contains(t, runner.calls[0].System, "JSON 对象")
	require.Contains(t, runner.calls[0].Prompt, "直接给结果")

	// 只给数组时按子事项列表兼容
	runner.texts = []string{`[{"title":"只有数组"}]`}
	card, err = svc.Breakdown(context.Background(), 1, "p1", ItemDraft{Title: "大需求"})
	require.NoError(t, err)
	require.Len(t, card.SubItems, 1)
	require.Equal(t, "只有数组", card.SubItems[0].Title)
}

// 澄清阶段：模型只给追问时返回 phase=clarify，并把会话 id 交回前端续聊。
func TestBreakdownClarifyPhaseKeepsSession(t *testing.T) {
	runner := &stubRunner{texts: []string{
		`{"phase":"clarify","questions":[{"question":"目标用户是谁？","guess":"内部研发"},{"question":"上线时间？"}]}`,
	}}
	svc := NewAIService(runner, stubItemAPI{}, &stubClarifications{})
	card, err := svc.Breakdown(context.Background(), 1, "p1", ItemDraft{Title: "需求"})
	require.NoError(t, err)
	require.Equal(t, BreakdownPhaseClarify, card.Phase)
	require.Len(t, card.Questions, 2)
	require.Equal(t, "内部研发", card.Questions[0].Guess)
	require.Empty(t, card.SubItems, "澄清阶段不产出子事项")
	require.NotEmpty(t, card.SessionID, "会话 id 要回传，下一轮才能接着聊")

	// 第二轮带上会话 id：请求里要透传，模型才不会重复提问
	runner.texts = []string{`{"phase":"breakdown","goal":"g","recommend_split":true,"split_reason":"体量够大",` +
		`"sub_items":[{"title":"t"}],"acceptance":"a"}`}
	card, err = svc.Breakdown(context.Background(), 1, "p1", ItemDraft{
		Title: "需求", Instruction: "1. 内部研发 2. 下季度", SessionID: "sess-1",
	})
	require.NoError(t, err)
	require.Equal(t, BreakdownPhaseBreakdown, card.Phase)
	require.True(t, card.RecommendSplit)
	require.Equal(t, "体量够大", card.SplitReason)
	require.Equal(t, "sess-1", runner.calls[1].SessionID, "追问轮次要复用同一会话")
	require.Contains(t, runner.calls[1].Prompt, "已经问过的不要再问")
}

// 澄清生成：问句夹推测答案，落库为 open/ai。
func TestGenerateClarificationsPersistsOpen(t *testing.T) {
	runner := &stubRunner{texts: []string{
		`[{"question":"目标用户是谁？","guess":"内部研发"},{"question":"上线时间？","guess":""}]`,
	}}
	store := &stubClarifications{}
	item := &types.SopItem{ID: "i1", No: "TP-1", Title: "需求", Status: "todo"}
	svc := NewAIService(runner, stubItemAPI{item: item}, store)

	out, err := svc.GenerateClarifications(context.Background(), 1, "i1")
	require.NoError(t, err)
	require.Len(t, out, 2)
	require.Contains(t, out[0].Question, "推测答案：内部研发")
	require.NotContains(t, out[1].Question, "推测答案", "没有推测就不夹")
	require.Len(t, store.added, 2)
	for _, c := range store.added {
		require.Equal(t, types.SopClarificationStatusOpen, c.Status)
		require.Equal(t, "ai", c.Source)
	}
}

// 拆解：选中智能体时把 agent_id 透传到执行器（空=跟随工作区默认模型）。
func TestBreakdownPassesSelectedAgent(t *testing.T) {
	runner := &stubRunner{texts: []string{`{"goal":"g","sub_items":[{"title":"t"}]}`}}
	svc := NewAIService(runner, stubItemAPI{}, &stubClarifications{})

	_, err := svc.Breakdown(context.Background(), 1, "p1", ItemDraft{Title: "需求", AgentID: " a1 "})
	require.NoError(t, err)
	require.Equal(t, "a1", runner.calls[0].AgentID, "去掉首尾空白后透传")

	_, err = svc.Breakdown(context.Background(), 1, "p1", ItemDraft{Title: "需求"})
	require.NoError(t, err)
	require.Empty(t, runner.calls[1].AgentID)
}

// 分析会话：返回会话 id 与正文；上下文含事项字段与附件文本，会话带 item 归属标记。
func TestAnalyzeItemBuildsContext(t *testing.T) {
	runner := &stubRunner{texts: []string{"分析正文"}}
	item := &types.SopItem{ID: "i1", No: "TP-1", Title: "登录改造", Status: "in_progress", Description: "支持 SSO"}
	writer := &stubItemWriter{}
	svc := NewAIService(runner, stubItemAPI{item: item, atts: []types.SopItemAttachment{
		{Name: "需求.md", MediaType: "text/markdown", TextContent: "# SSO 需求"},
	}}, &stubClarifications{}).WithItemWriter(writer)

	res, err := svc.AnalyzeItem(context.Background(), 1, "i1")
	require.NoError(t, err)
	require.Equal(t, "sess-1", res.SessionID)
	require.Equal(t, "分析正文", res.Content, "分析正文要回给前端内联展示")
	prompt := runner.calls[0].Prompt
	require.Contains(t, prompt, "TP-1")
	require.Contains(t, prompt, "登录改造")
	require.Contains(t, prompt, "SSO 需求")
	require.Contains(t, runner.calls[0].SessionLabel, "item=i1", "会话要带事项归属标记，详情才能列出来")

	require.Equal(t, 1, writer.calls)
	require.Equal(t, "i1", writer.itemID)
	require.Equal(t, "分析正文", writer.content, "结论回写事项 domain_data")
}

// 回写通道未注入时分析照常返回正文（回写只影响详情页展示）。
func TestAnalyzeItemWithoutWriterStillReturnsContent(t *testing.T) {
	runner := &stubRunner{texts: []string{"正文"}}
	item := &types.SopItem{ID: "i1", No: "TP-1", Title: "需求"}
	svc := NewAIService(runner, stubItemAPI{item: item}, &stubClarifications{})
	res, err := svc.AnalyzeItem(context.Background(), 1, "i1")
	require.NoError(t, err)
	require.Equal(t, "正文", res.Content)
}

// 追问复用分析会话：只发用户问题，避免重复灌一遍事项上下文。
func TestFollowUpItemAnalysisReusesSession(t *testing.T) {
	runner := &stubRunner{texts: []string{"补充结论"}}
	item := &types.SopItem{ID: "i1", No: "TP-1", Title: "登录改造"}
	writer := &stubItemWriter{}
	svc := NewAIService(runner, stubItemAPI{item: item}, &stubClarifications{}).WithItemWriter(writer)

	res, err := svc.FollowUpItemAnalysis(context.Background(), 1, "i1", "sess-1", "验收标准怎么定？")
	require.NoError(t, err)
	require.Equal(t, "sess-1", res.SessionID)
	require.Equal(t, "补充结论", res.Content)
	require.Equal(t, "sess-1", runner.calls[0].SessionID, "追问必须复用同一会话")
	require.Equal(t, "验收标准怎么定？", runner.calls[0].Prompt, "追问只发用户问题")
	require.Equal(t, 0, writer.calls, "追问不回写整段分析结论")
}

// 会话 id 缺失时退回完整事项上下文，保证历史事项也能追问。
func TestFollowUpItemAnalysisWithoutSessionFallsBackToContext(t *testing.T) {
	runner := &stubRunner{texts: []string{"答复"}}
	item := &types.SopItem{ID: "i1", No: "TP-1", Title: "登录改造", Description: "支持 SSO"}
	svc := NewAIService(runner, stubItemAPI{item: item}, &stubClarifications{})

	_, err := svc.FollowUpItemAnalysis(context.Background(), 1, "i1", "", "还要补充什么？")
	require.NoError(t, err)
	require.Contains(t, runner.calls[0].Prompt, "支持 SSO")
	require.Contains(t, runner.calls[0].Prompt, "还要补充什么？")
	require.Contains(t, runner.calls[0].SessionLabel, "item=i1")
}

// 空追问直接拒绝：不要让模型凭空生成一轮回答。
func TestFollowUpItemAnalysisRejectsEmptyQuery(t *testing.T) {
	svc := NewAIService(&stubRunner{}, stubItemAPI{}, &stubClarifications{})
	_, err := svc.FollowUpItemAnalysis(context.Background(), 1, "i1", "sess-1", "  ")
	require.Error(t, err)
}

// 流式追问：增量逐块回调，最终正文与同步路径一致，且仍复用会话。
func TestFollowUpItemAnalysisStreamEmitsDeltas(t *testing.T) {
	runner := &streamStubRunner{chunks: []string{"补充", "结论"}}
	item := &types.SopItem{ID: "i1", No: "TP-1", Title: "登录改造"}
	svc := NewAIService(runner, stubItemAPI{item: item}, &stubClarifications{})

	var got []string
	res, err := svc.FollowUpItemAnalysisStream(
		context.Background(), 1, "i1", "sess-1", "验收标准怎么定？",
		func(d StreamDelta) { got = append(got, d.Content) })
	require.NoError(t, err)
	require.Equal(t, []string{"补充", "结论"}, got, "增量要逐块回调")
	require.Equal(t, "补充结论", res.Content)
	require.Equal(t, "sess-1", res.SessionID)
	require.Equal(t, "sess-1", runner.req.SessionID, "流式追问同样复用会话")
}

// 流式分析被用户停止：ctx 已取消但已有部分正文时按成功返回并保留内容。
func TestAnalyzeItemStreamKeepsPartialOnStop(t *testing.T) {
	runner := &streamStubRunner{chunks: []string{"一半"}, cancel: true}
	item := &types.SopItem{ID: "i1", No: "TP-1", Title: "登录改造"}
	writer := &stubItemWriter{}
	svc := NewAIService(runner, stubItemAPI{item: item}, &stubClarifications{}).WithItemWriter(writer)

	ctx, cancel := context.WithCancel(context.Background())
	res, err := svc.AnalyzeItemStream(ctx, 1, "i1", func(d StreamDelta) {
		if d.Content != "" {
			cancel() // 模拟用户点「停止」
		}
	})
	require.NoError(t, err, "停止不应报错")
	require.Equal(t, "一半", res.Content, "已生成内容要保留")

	// stubItemWriter 未实现真实落库；这里只确认内容已交给回写通道。
	require.Equal(t, "一半", writer.content)
}

// streamStubRunner 模拟流式执行器：逐块回调后返回拼接正文；cancel 时返回 ctx 错误。
type streamStubRunner struct {
	chunks []string
	cancel bool
	req    AIRequest
}

func (r *streamStubRunner) Ask(_ context.Context, req AIRequest) (string, string, error) {
	r.req = req
	return strings.Join(r.chunks, ""), "sess-1", nil
}

func (r *streamStubRunner) AskStream(
	ctx context.Context, req AIRequest, onDelta func(StreamDelta),
) (string, string, error) {
	r.req = req
	var b strings.Builder
	for _, chunk := range r.chunks {
		b.WriteString(chunk)
		onDelta(StreamDelta{Content: chunk})
	}
	if r.cancel {
		return b.String(), "sess-1", context.Canceled
	}
	return b.String(), "sess-1", nil
}

// stubItemWriter 记录分析结论回写。
type stubItemWriter struct {
	calls   int
	tenant  uint64
	itemID  string
	content string
}

func (w *stubItemWriter) SaveAIAnalysis(
	_ context.Context, tenantID uint64, itemID, content string,
) error {
	w.calls++
	w.tenant = tenantID
	w.itemID = itemID
	w.content = content
	return nil
}

// 编排模式：非法 mode 给固定白话错误（handler 映射 400）。
func TestOrchestrateModeValidation(t *testing.T) {
	_, err := OrchestrateSystemPrompt("bogus")
	require.ErrorIs(t, err, ErrSopAIModeInvalid)
	flow, err := OrchestrateSystemPrompt(OrchestrateModeFlow)
	require.NoError(t, err)
	require.Contains(t, flow, "gate_commands")
	require.Contains(t, flow, "严禁反向边")
	require.Contains(t, flow, "subprocess")
	node, err := OrchestrateSystemPrompt(OrchestrateModeNode)
	require.NoError(t, err)
	require.Contains(t, node, "清单")
}

// 模型输出常带代码块/前缀废话：提取器要能剥干净。
func TestExtractJSONToleratesMarkdown(t *testing.T) {
	require.JSONEq(t, `{"a":1}`, extractJSON("好的，如下：\n```json\n{\"a\":1}\n```\n希望有帮助"))
	require.JSONEq(t, `[{"b":2}]`, extractJSON("结果：[{\"b\":2}] 以上"))
}

// 生成前评审：ready 以「无待确认问题且无阻断问题」为准，不信任模型自相矛盾的 ready。
func TestNormalizeFlowReviewTightensReady(t *testing.T) {
	withQuestion := &FlowReview{
		Ready:     true,
		Summary:   "  流程  ",
		Steps:     []FlowReviewStep{{Name: " 分析 ", Type: "AGENT"}, {Name: "  ", Type: "script"}, {Name: "校验", Type: "weird"}},
		Questions: []FlowReviewQuestion{{Question: " 要审批吗？ ", Guess: " 需要 "}, {Question: "  "}},
	}
	normalizeFlowReview(withQuestion)
	require.False(t, withQuestion.Ready, "有待确认问题时不允许 ready")
	require.Equal(t, "流程", withQuestion.Summary)
	require.Len(t, withQuestion.Steps, 2)
	require.Equal(t, "agent", withQuestion.Steps[0].Type)
	require.Equal(t, "agent", withQuestion.Steps[1].Type, "未知类型归一为 agent")
	require.Len(t, withQuestion.Questions, 1)
	require.Equal(t, "要审批吗？", withQuestion.Questions[0].Question)
	require.Equal(t, "需要", withQuestion.Questions[0].Guess)

	withBlock := &FlowReview{
		Ready:  true,
		Issues: []FlowReviewIssue{{Level: "ERROR", Title: "条件分流不支持", Detail: "引擎不能按金额分支"}},
	}
	normalizeFlowReview(withBlock)
	require.False(t, withBlock.Ready, "有阻断问题时不允许 ready")
	require.Equal(t, ReviewIssueBlock, withBlock.Issues[0].Level)

	withWarn := &FlowReview{
		Ready:  true,
		Issues: []FlowReviewIssue{{Level: "", Title: "提示", Detail: "非阻断"}},
	}
	normalizeFlowReview(withWarn)
	require.True(t, withWarn.Ready, "只有提醒类问题可生成")
	require.Equal(t, ReviewIssueWarn, withWarn.Issues[0].Level)
}

// 评审系统提示必须明确「只评审不生成」以及核心检查口径。
func TestOrchestrateReviewPromptCoversChecks(t *testing.T) {
	prompt := OrchestrateReviewPrompt()
	require.Contains(t, prompt, "不要生成流程定义 JSON")
	require.Contains(t, prompt, "questions")
	require.Contains(t, prompt, "block")
	require.Contains(t, prompt, "script")
	require.Contains(t, prompt, "会话")
}
