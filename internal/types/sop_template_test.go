package types

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNormalizeSopDefinitionDefaults(t *testing.T) {
	def := &SopDefinition{Nodes: []SopNode{{ID: "n1", Name: "分析", Type: "agent",
		Executor: SopNodeExecutor{Kind: "platform_agent", AgentID: "a1"}}}}
	NormalizeSopDefinition(def)
	n := def.Nodes[0]
	if n.MaxAttempts != 3 || n.MaxReworks != 2 || n.LoopMaxIterations != 20 || n.TimeoutMinutes != 60 {
		t.Fatalf("budget defaults wrong: %+v", n)
	}
	if !n.CarryOver || n.OnFailure != "loop" {
		t.Fatalf("carry_over/on_failure defaults wrong: %+v", n)
	}
	if len(n.MCP) != 1 || n.MCP[0] != "know-kb" || n.Executor.KBScope != "project" {
		t.Fatalf("mcp/kb_scope defaults wrong: %+v", n)
	}
}

func TestNormalizeKeepsExplicitValues(t *testing.T) {
	def := &SopDefinition{Nodes: []SopNode{{ID: "n1", Type: "agent", MaxAttempts: 5, OnFailure: "reject",
		MCP: []string{}, Skills: []string{"a"}, Executor: SopNodeExecutor{Kind: "cli", CLIKind: "zcode", KBScope: "all"}}}}
	NormalizeSopDefinition(def)
	n := def.Nodes[0]
	if n.MaxAttempts != 5 || n.OnFailure != "reject" || n.Executor.KBScope != "all" {
		t.Fatalf("explicit values overwritten: %+v", n)
	}
	if n.MCP == nil || len(n.MCP) != 0 {
		t.Fatal("explicit empty mcp must stay empty (not reset to know-kb)")
	}
	if n.Skills == nil || len(n.Skills) != 1 {
		t.Fatal("skills subset must be preserved")
	}
}

// 已配置完整的节点上显式关掉「保留上轮产物」必须保留：carry_over 默认 true
// 只对「完全未配置」的节点生效（见 NormalizeSopDefinition 注释）。
func TestNormalizeKeepsExplicitCarryOverFalse(t *testing.T) {
	def := &SopDefinition{Nodes: []SopNode{{ID: "n1", Type: "agent", OnFailure: "loop",
		MaxAttempts: 3, MaxReworks: 2, LoopMaxIterations: 3, TimeoutMinutes: 60,
		MCP: []string{"know-kb"}, CarryOver: false}}}
	NormalizeSopDefinition(def)
	if def.Nodes[0].CarryOver {
		t.Fatal("explicit carry_over=false must be preserved")
	}
}

func TestNormalizeArtifactCheckDefaultExists(t *testing.T) {
	def := &SopDefinition{Nodes: []SopNode{{ID: "n1", Type: "agent",
		ArtifactOutputs: []SopArtifactOutput{{Name: "报告", Path: "out/a.md", Required: true}}}}}
	NormalizeSopDefinition(def)
	if got := def.Nodes[0].ArtifactOutputs[0].Check.Type; got != "exists" {
		t.Fatalf("artifact check type default = %q, want exists", got)
	}
}

// 交付物的 judge 默认口径：文本类且有路径默认参与内容校验；显式 false 保留；
// 非文本格式（未登记 media_type）不参与。
func TestArtifactJudgeDefault(t *testing.T) {
	def := &SopDefinition{Nodes: []SopNode{{ID: "n1", Type: "agent", ArtifactOutputs: []SopArtifactOutput{
		{Name: "报告", Path: "out/a.md", MediaType: SopMediaMarkdown},
		{Name: "旧数据", Path: "out/b.md"},
		{Name: "附件", Path: "out/c.json", MediaType: SopMediaJSON, Judge: sopBoolPtr(false)},
	}}}}
	NormalizeSopDefinition(def)
	outs := def.Nodes[0].ArtifactOutputs
	if !outs[0].JudgeEnabled() {
		t.Fatal("文本类且显式未设置的产物应默认参与内容校验")
	}
	if outs[1].JudgeEnabled() {
		t.Fatal("缺 media_type 的历史数据不应参与内容校验")
	}
	if outs[2].JudgeEnabled() {
		t.Fatal("显式 judge=false 必须保留")
	}
}

// 验收标准只属于智能体节点：其他类型即使带了也要清空，且恒为数组。
func TestAcceptanceCriteriaAgentOnly(t *testing.T) {
	def := &SopDefinition{Nodes: []SopNode{
		{ID: "a", Type: SopNodeTypeAgent, AcceptanceCriteria: []string{"报告需给出至少 3 个建议"}},
		{ID: "s", Type: SopNodeTypeScript, AcceptanceCriteria: []string{"不应生效"}},
		{ID: "n", Type: SopNodeTypeScript},
	}}
	NormalizeSopDefinition(def)
	if len(def.Nodes[0].AcceptanceCriteria) != 1 {
		t.Fatalf("agent 验收标准被误清空: %v", def.Nodes[0].AcceptanceCriteria)
	}
	if len(def.Nodes[1].AcceptanceCriteria) != 0 {
		t.Fatalf("script 节点的验收标准应清空: %v", def.Nodes[1].AcceptanceCriteria)
	}
	if def.Nodes[2].AcceptanceCriteria == nil {
		t.Fatal("验收标准应补为空数组而非 nil")
	}
}

// 联网搜索只属于智能体节点：其他类型即使带了 true 也会被关闭。
func TestWebSearchAgentOnly(t *testing.T) {
	def := &SopDefinition{Nodes: []SopNode{
		{ID: "a", Type: SopNodeTypeAgent, WebSearchEnabled: true},
		{ID: "s", Type: SopNodeTypeScript, WebSearchEnabled: true},
		{ID: "p", Type: SopNodeTypeApproval, WebSearchEnabled: true},
	}}
	NormalizeSopDefinition(def)
	if !def.Nodes[0].WebSearchEnabled {
		t.Fatal("agent 节点的联网搜索开关被误关闭")
	}
	if def.Nodes[1].WebSearchEnabled || def.Nodes[2].WebSearchEnabled {
		t.Fatal("非智能体节点的联网搜索开关应清空")
	}
}

func sopBoolPtr(v bool) *bool { return &v }

// 节点类型决定补默认的口径：人工关口不补失败策略，脚本/子流程不补知识库 MCP。
func TestNormalizeRespectsNodeTypeDefaults(t *testing.T) {
	def := &SopDefinition{Nodes: []SopNode{
		{ID: "a", Type: SopNodeTypeApproval},
		{ID: "s", Type: SopNodeTypeScript},
		{ID: "p", Type: SopNodeTypeSOP},
	}}
	NormalizeSopDefinition(def)
	if def.Nodes[0].OnFailure != "" {
		t.Fatalf("approval on_failure = %q, want empty", def.Nodes[0].OnFailure)
	}
	for _, n := range def.Nodes {
		if len(n.MCP) != 0 {
			t.Fatalf("%s node mcp = %v, want empty", n.Type, n.MCP)
		}
	}
}

// executor 的两种形状都要能解析：对象（前端契约）与字符串（模型常见的简写）。
func TestSopNodeExecutorToleratesString(t *testing.T) {
	var def SopDefinition
	raw := `{"nodes":[
		{"id":"n1","executor":{"kind":"cli","cli_kind":"zcode"}},
		{"id":"n2","executor":"platform_agent"},
		{"id":"n3","executor":"agent"},
		{"id":"n4","executor":""}
	]}`
	if err := json.Unmarshal([]byte(raw), &def); err != nil {
		t.Fatalf("string executor 不应导致整份定义解析失败: %v", err)
	}
	if def.Nodes[0].Executor.CLIKind != "zcode" {
		t.Fatalf("对象形状解析异常: %+v", def.Nodes[0].Executor)
	}
	if def.Nodes[1].Executor.Kind != SopExecutorPlatformAgent {
		t.Fatalf("platform_agent 未归一: %+v", def.Nodes[1].Executor)
	}
	if def.Nodes[2].Executor.Kind != SopExecutorPlatformAgent {
		t.Fatalf("agent 简写未归一: %+v", def.Nodes[2].Executor)
	}
	if def.Nodes[3].Executor.Kind != "" {
		t.Fatalf("空串应为未配置: %+v", def.Nodes[3].Executor)
	}
}

// 产物也常被模型简写成字符串（"out/report.md"）：按路径归一成结构体。
func TestSopArtifactOutputToleratesString(t *testing.T) {
	var def SopDefinition
	raw := `{"nodes":[{"id":"n1","artifact_outputs":[
		"out/report.md",
		{"name":"预览","path":"out/index.html","media_type":"text/html","required":true,"check":{"type":"contains","keyword":"<html>"}},
		{"name":"校验","path":"out/check.txt","check":"exists"}
	]}]}`
	if err := json.Unmarshal([]byte(raw), &def); err != nil {
		t.Fatalf("string artifact 不应导致整份定义解析失败: %v", err)
	}
	outs := def.Nodes[0].ArtifactOutputs
	if len(outs) != 3 {
		t.Fatalf("产物条数 = %d, want 3", len(outs))
	}
	if outs[0].Path != "out/report.md" || outs[0].Name != "report" || !outs[0].Required {
		t.Fatalf("字符串产物未按路径归一: %+v", outs[0])
	}
	if outs[1].Check.Keyword != "<html>" {
		t.Fatalf("对象形状解析异常: %+v", outs[1])
	}
	if outs[2].Check.Type != "exists" {
		t.Fatalf("check 字符串未归一: %+v", outs[2].Check)
	}

	// 归一后的空校验方式由 Normalize 补 exists，产物不会因缺 check 失效。
	NormalizeSopDefinition(&def)
	if def.Nodes[0].ArtifactOutputs[0].Check.Type != SopArtifactCheckExists {
		t.Fatalf("check.type 默认值未补: %+v", def.Nodes[0].ArtifactOutputs[0])
	}
}

// 连线写成 from/to 时按 source/target 归一（模型常见写法，前端 helpers 同口径）。
func TestSopEdgeAcceptsFromTo(t *testing.T) {
	var def SopDefinition
	raw := `{"edges":[
		{"from":"n1","to":"n2"},
		{"source":"n2","target":"n3","when":"success"},
		{"from":"n3","to":"n4","id":"e-custom"}
	]}`
	if err := json.Unmarshal([]byte(raw), &def); err != nil {
		t.Fatalf("from/to 连线不应解析失败: %v", err)
	}
	if def.Edges[0].Source != "n1" || def.Edges[0].Target != "n2" {
		t.Fatalf("from/to 未归一: %+v", def.Edges[0])
	}
	if def.Edges[0].ID != "n1->n2" {
		t.Fatalf("缺省 id 未补: %+v", def.Edges[0])
	}
	if def.Edges[1].Source != "n2" || def.Edges[1].Target != "n3" {
		t.Fatalf("source/target 形状解析异常: %+v", def.Edges[1])
	}
	if def.Edges[2].ID != "e-custom" {
		t.Fatalf("显式 id 不应被覆盖: %+v", def.Edges[2])
	}
}

// 同一对上下游并存多条条件边时，撞车的连线 id 必须被归一成唯一值（前端画布按 id 选中/编辑）。
func TestNormalizeSopDefinitionUniqueEdgeIDs(t *testing.T) {
	def := SopDefinition{
		Nodes: []SopNode{{ID: "a"}, {ID: "b"}},
		Edges: []SopEdge{
			{ID: "a->b", Source: "a", Target: "b", When: "route:infeasible"},
			{ID: "a->b", Source: "a", Target: "b", When: "default"},
			{Source: "a", Target: "b", When: "success"},
		},
	}
	NormalizeSopDefinition(&def)
	got := []string{def.Edges[0].ID, def.Edges[1].ID, def.Edges[2].ID}
	if got[0] != "a->b" || got[1] != "a->b#2" || got[2] != "a->b#3" {
		t.Fatalf("连线 id 归一结果 = %v", got)
	}
	// 幂等：再次归一不应改动已唯一的 id
	NormalizeSopDefinition(&def)
	if def.Edges[1].ID != "a->b#2" || def.Edges[2].ID != "a->b#3" {
		t.Fatalf("重复归一改动了 id: %+v", def.Edges)
	}
}

// definition 的 JSON 字段名是 engine/executor/handler/前端的共享契约，改名必须失败。
func TestSopDefinitionJSONContract(t *testing.T) {
	def := SopDefinition{
		Nodes: []SopNode{{
			ID: "n1", Name: "分析", Type: SopNodeTypeAgent,
			Executor:        SopNodeExecutor{Kind: SopExecutorPlatformAgent, AgentID: "a1", KBScope: "project"},
			Skills:          nil, // nil=角色全部，必须序列化成 null 而非 []
			MCP:             []string{"know-kb"},
			ArtifactOutputs: []SopArtifactOutput{{Name: "报告", Path: "out/a.md", MediaType: "text/markdown", Required: true, Check: SopArtifactCheck{Type: "exists"}}},
			OnFailure:       SopOnFailureLoop,
			MaxAttempts:     3, MaxReworks: 2, LoopMaxIterations: 3, CarryOver: true, TimeoutMinutes: 60,
			Position: SopPosition{X: 1, Y: 2},
		}},
		Edges:               []SopEdge{{ID: "e1", Source: "n0", Target: "n1", When: "success"}},
		InputSchema:         []string{"title"},
		OnSuccessItemStatus: "in_review",
	}
	raw, err := json.Marshal(def)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, key := range []string{
		`"nodes"`, `"edges"`, `"input_schema"`, `"on_success_item_status"`,
		`"executor"`, `"agent_id"`, `"kb_scope"`, `"task_prompt"`, `"task_refs"`,
		`"extra_rules"`, `"artifact_outputs"`, `"gate_commands"`, `"gate_extra"`,
		`"on_failure"`, `"reject_to"`, `"max_attempts"`, `"max_reworks"`,
		`"loop_max_iterations"`, `"carry_over"`, `"serial_group"`, `"timeout_minutes"`,
		`"position"`, `"media_type"`, `"required"`, `"check"`, `"when"`,
		`"x"`, `"y"`, `"skills":null`,
	} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("definition JSON 缺少契约字段 %s:\n%s", key, raw)
		}
	}
	// 可选字段零值不出现在 JSON 里（omitempty）
	for _, key := range []string{`"script"`, `"approver_hint"`, `"child_template_id"`, `"auto_ingest"`} {
		if strings.Contains(string(raw), key) {
			t.Fatalf("可选字段 %s 的空值不应序列化:\n%s", key, raw)
		}
	}
	// role_id 不可省略（null 表示「仅任务书」，是有语义的取值）
	if !strings.Contains(string(raw), `"role_id":null`) {
		t.Fatalf("executor.role_id 必须显式序列化为 null:\n%s", raw)
	}
}

// 模型常把 ID 列表写成对象数组（"mcp":[{"name":"know-kb"}]）：形状偏差不应让整份草稿解析失败。
func TestSopNodeToleratesObjectIDLists(t *testing.T) {
	var def SopDefinition
	raw := `{"nodes":[{"id":"n1","type":"agent",
		"skills":[{"id":"sk-1"},{"name":"sk-2"},"sk-3"],
		"mcp":[{"name":"know-kb","transport":"stdio"}],
		"task_refs":{"t1":true},
		"acceptance_criteria":[{"name":"报告需给出至少 3 个可执行建议"}]}]}`
	if err := json.Unmarshal([]byte(raw), &def); err != nil {
		t.Fatalf("对象数组形状不应导致整份定义解析失败: %v", err)
	}
	n := def.Nodes[0]
	if got := strings.Join(n.Skills, ","); got != "sk-1,sk-2,sk-3" {
		t.Fatalf("skills 归一结果 = %q", got)
	}
	if got := strings.Join(n.MCP, ","); got != "know-kb" {
		t.Fatalf("mcp 归一结果 = %q", got)
	}
	if got := strings.Join(n.TaskRefs, ","); got != "t1" {
		t.Fatalf("task_refs 归一结果 = %q", got)
	}
	if got := strings.Join(n.AcceptanceCriteria, ","); got != "报告需给出至少 3 个可执行建议" {
		t.Fatalf("acceptance_criteria 归一结果 = %q", got)
	}
	// 其余字段仍按默认解码。
	if n.ID != "n1" || n.Type != SopNodeTypeAgent {
		t.Fatalf("普通字段解析异常: %+v", n)
	}
}

// 模型把正文字段写成数组/对象（如 extra_rules: ["规则一","规则二"]）时，
// 不应让整份流程草稿解析失败，按行合并成字符串。
func TestSopNodeToleratesArrayTextFields(t *testing.T) {
	var def SopDefinition
	raw := `{"nodes":[{"id":"n1","type":"agent",
		"task_prompt":[{"text":"第一步做什么"},{"content":"产出报告"}],
		"extra_rules":["规则一","规则二"],
		"script":["echo a","echo b"],
		"approver_hint":["确认金额","确认时间"]}]}`
	if err := json.Unmarshal([]byte(raw), &def); err != nil {
		t.Fatalf("数组形状正文字段不应导致整份定义解析失败: %v", err)
	}
	n := def.Nodes[0]
	if got := n.TaskPrompt; got != "第一步做什么\n产出报告" {
		t.Fatalf("task_prompt 归一结果 = %q", got)
	}
	if got := n.ExtraRules; got != "规则一\n规则二" {
		t.Fatalf("extra_rules 归一结果 = %q", got)
	}
	if got := n.Script; got != "echo a\necho b" {
		t.Fatalf("script 归一结果 = %q", got)
	}
	if got := n.ApproverHint; got != "确认金额\n确认时间" {
		t.Fatalf("approver_hint 归一结果 = %q", got)
	}
}
