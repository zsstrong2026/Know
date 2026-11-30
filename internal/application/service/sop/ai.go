// ai.go 是 SOP 的 AI 助手能力：事项拆解、事项分析会话、澄清生成、流程/节点编排。
//
// 三条硬口径：
//   - 草稿-only：AI 产出永远不落库。编排只返回定义草稿，「应用」由前端逐条确认后
//     走 PUT 保存——让模型直接改线上流程是事故来源，不是效率；
//   - 清单校验：节点编排里出现的 agent/cli/model/skill/mcp 必须在当前可用清单内，
//     不在就跳过并附白话原因（模型编造 id 是常态）；
//   - 派生化字段不接收：gate_commands 一律按定义重算，AI 写了也覆盖。
package sop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/service/sop/engine"
	"github.com/Tencent/WeKnora/internal/application/service/sop/executor"
	"github.com/Tencent/WeKnora/internal/types"
)

// 编排模式。
const (
	OrchestrateModeFlow = "flow"
	OrchestrateModeNode = "node"
)

// AI 层的业务错误。
var (
	ErrSopAIModeInvalid   = errors.New("模式只能是 flow 或 node")
	ErrSopAIOutputInvalid = errors.New("AI 返回的内容无法解析")
	// ErrSopAINoModel 工作区没有任何可用聊天模型：提示去配置，而不是重试。
	ErrSopAINoModel = errors.New("工作区还没有配置聊天模型：请先在「模型管理」里设置默认模型，再让助手拆解")
	// ErrSopAIAgentUnavailable 选中的智能体已删除或不属于当前空间：让用户重选。
	ErrSopAIAgentUnavailable = errors.New("所选智能体不可用（可能已被删除或不属于当前空间），请重新选择或改用默认智能体")
)

// Runner 是 AI 能力的执行依赖（真实实现 = AgentQA + 会话/消息服务，T26 接线）。
//
// 只声明一个方法：一次问答拿最终文本（流式直播由底层事件总线负责）。
type Runner interface {
	// Ask 跑一次问答并返回最终正文；sessionID 非空时复用该会话。
	Ask(ctx context.Context, req AIRequest) (text string, sessionID string, err error)
}

// AIRequest 一次 AI 助手的问答请求。
type AIRequest struct {
	TenantID  uint64
	SessionID string // 复用会话（追问/多轮编排）
	System    string // 额外的角色约束
	Prompt    string
	// AgentID 指定本次使用的智能体；空表示用工作区默认模型与助手基础提示词。
	AgentID string
}

// AIService AI 助手能力集合。
type AIService struct {
	runner Runner
	items  ItemServiceAPI
	extras interface {
		AddClarification(ctx context.Context, c *types.SopItemClarification) error
	}
}

// ItemServiceAPI 是 AI 层需要的事项读能力（真实实现 = *ItemService）。
type ItemServiceAPI interface {
	Get(ctx context.Context, tenantID uint64, id string) (*types.SopItem, error)
	ListAttachments(ctx context.Context, tenantID uint64, itemID string) ([]types.SopItemAttachment, error)
}

// NewAIService 构造 AI 助手服务；extras 可 nil（澄清落库能力缺失时直接失败）。
func NewAIService(runner Runner, items ItemServiceAPI, extras interface {
	AddClarification(ctx context.Context, c *types.SopItemClarification) error
},
) *AIService {
	return &AIService{runner: runner, items: items, extras: extras}
}

// ItemDraft 事项初稿（拆解输入）。
type ItemDraft struct {
	Title       string
	Description string
	// Instruction 用户的追问或「直接给结果」提示；空=首次拆解。
	Instruction string
	// AgentID 拆解使用的智能体；空=跟随工作区默认模型。
	AgentID string
}

// SubItem 拆解产出的一条建议子事项。
type SubItem struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Priority    string `json:"priority,omitempty"`
	Executor    string `json:"executor,omitempty"`
}

// BreakdownCard 拆解卡：目标 + 建议子事项 + 验收口径。
//
// 与前端 `SopBreakdownCard` 一一对应，前端直接把结果渲染成勾选卡片，
// 不需要再从中抠 JSON。
type BreakdownCard struct {
	Goal       string    `json:"goal"`
	SubItems   []SubItem `json:"sub_items"`
	Acceptance string    `json:"acceptance"`
}

// breakdownSystemPrompt 拆解助手的输出契约：只要一个卡片 JSON。
const breakdownSystemPrompt = "你是需求拆解助手。只输出一个 JSON 对象，不要解释、不要用 Markdown 代码块。" +
	"格式为 {\"goal\":\"这一步要达成的目标\",\"sub_items\":[{\"title\":\"...\",\"description\":\"...\"," +
	"\"priority\":\"P1\"}],\"acceptance\":\"怎么算做完\"}。" +
	"子事项要独立可交付，3–8 条，标题不超过 40 字。"

// Breakdown 把一条初稿拆成拆解卡（目标 / 子事项 / 验收口径）。
func (s *AIService) Breakdown(
	ctx context.Context, tenantID uint64, projectID string, draft ItemDraft,
) (*BreakdownCard, error) {
	title := strings.TrimSpace(draft.Title)
	if title == "" {
		return nil, ErrSopItemTitleRequired
	}
	prompt := fmt.Sprintf("项目：%s\n需求标题：%s\n需求描述：%s", projectID, title, draft.Description)
	if instruction := strings.TrimSpace(draft.Instruction); instruction != "" {
		prompt += "\n补充要求：" + instruction
	}
	text, _, err := s.runner.Ask(ctx, AIRequest{
		TenantID: tenantID,
		System:   breakdownSystemPrompt,
		Prompt:   prompt,
		AgentID:  strings.TrimSpace(draft.AgentID),
	})
	if err != nil {
		return nil, err
	}
	return parseBreakdownCard(text)
}

// parseBreakdownCard 解析拆解卡；模型偶尔只给数组，按「子事项列表」兼容。
func parseBreakdownCard(text string) (*BreakdownCard, error) {
	raw := extractJSON(text)
	var card BreakdownCard
	if err := json.Unmarshal([]byte(raw), &card); err == nil && len(card.SubItems) > 0 {
		return normalizeCard(&card), nil
	}
	var items []SubItem
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, fmt.Errorf("%w：%v", ErrSopAIOutputInvalid, err)
	}
	return normalizeCard(&BreakdownCard{SubItems: items}), nil
}

// normalizeCard 过滤空标题并截断过长文案。
func normalizeCard(card *BreakdownCard) *BreakdownCard {
	filtered := make([]SubItem, 0, len(card.SubItems))
	for _, it := range card.SubItems {
		it.Title = strings.TrimSpace(it.Title)
		if it.Title == "" {
			continue
		}
		it.Title = truncateRunes(it.Title, 60)
		filtered = append(filtered, it)
	}
	card.Goal = strings.TrimSpace(card.Goal)
	card.Acceptance = strings.TrimSpace(card.Acceptance)
	card.SubItems = filtered
	return card
}

// AnalyzeItem 为事项建/复用分析会话，返回会话 id（前端转订阅会话 SSE）。
//
// 上下文 = 事项字段 + 附件文本 + 项目 KB 说明（由调用方拼进 Prompt 的部分在
// buildItemContext 里）。会话描述带 SOP 标记，首页对话列表会隐藏它们。
func (s *AIService) AnalyzeItem(ctx context.Context, tenantID uint64, itemID string) (string, error) {
	item, err := s.items.Get(ctx, tenantID, itemID)
	if err != nil {
		return "", err
	}
	atts, _ := s.items.ListAttachments(ctx, tenantID, itemID)
	prompt := buildItemContext(item, atts)
	_, sessionID, err := s.runner.Ask(ctx, AIRequest{
		TenantID:  tenantID,
		SessionID: "",
		System: "你是 SOP 工作台的分析助手。基于下面的事项与附件回答用户追问；" +
			"信息不足时先列 1–3 个最关键的问题，每个问题附上你的推测答案。",
		Prompt: prompt,
	})
	if err != nil {
		return "", err
	}
	return sessionID, nil
}

// buildItemContext 把事项与附件拼成分析上下文（附件只取抽取文本，限量）。
func buildItemContext(item *types.SopItem, atts []types.SopItemAttachment) string {
	var b strings.Builder
	fmt.Fprintf(&b, "事项编号：%s\n标题：%s\n状态：%s\n优先级：%s\n来源：%s\n",
		item.No, item.Title, item.Status, item.Priority, types.SopSourceLabel(item.Source))
	if desc := strings.TrimSpace(item.Description); desc != "" {
		fmt.Fprintf(&b, "描述：%s\n", desc)
	}
	for i, a := range atts {
		if i >= 5 { // 附件过多时只取前 5 个，避免上下文失控
			break
		}
		text := strings.TrimSpace(a.TextContent)
		if text == "" {
			fmt.Fprintf(&b, "附件：%s（%s，未抽取正文）\n", a.Name, a.MediaType)
			continue
		}
		fmt.Fprintf(&b, "附件：%s\n%s\n", a.Name, truncateRunes(text, 4000))
	}
	return strings.TrimRight(b.String(), "\n")
}

// GenerateClarifications 让 AI 生成待澄清问题并落库（status=open, source=ai）。
func (s *AIService) GenerateClarifications(
	ctx context.Context, tenantID uint64, itemID string,
) ([]types.SopItemClarification, error) {
	if s.extras == nil {
		return nil, errors.New("澄清写入通道未就绪")
	}
	item, err := s.items.Get(ctx, tenantID, itemID)
	if err != nil {
		return nil, err
	}
	atts, _ := s.items.ListAttachments(ctx, tenantID, itemID)
	text, _, err := s.runner.Ask(ctx, AIRequest{
		TenantID: tenantID,
		System: "你是需求澄清助手。只输出 JSON 数组，元素是 {\"question\":\"...\",\"guess\":\"你的推测答案\"}，" +
			"最多 3 条，问最关键、问了就能开工的问题；不要重复需求里已写清的内容。",
		Prompt: buildItemContext(item, atts),
	})
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Question string `json:"question"`
		Guess    string `json:"guess"`
	}
	if err := json.Unmarshal([]byte(extractJSON(text)), &raw); err != nil {
		return nil, fmt.Errorf("%w：%v", ErrSopAIOutputInvalid, err)
	}
	out := make([]types.SopItemClarification, 0, len(raw))
	for _, q := range raw {
		question := strings.TrimSpace(q.Question)
		if question == "" {
			continue
		}
		if guess := strings.TrimSpace(q.Guess); guess != "" {
			question = question + "（推测答案：" + guess + "）"
		}
		c := &types.SopItemClarification{
			TenantID: tenantID, ItemID: itemID, Question: question,
			Status: types.SopClarificationStatusOpen, Source: "ai",
		}
		if err := s.extras.AddClarification(ctx, c); err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, nil
}

// FlowDraft 整份流程草稿（flow 模式产出，永不自动发布）。
type FlowDraft struct {
	Definition types.SopDefinition `json:"definition"`
	Warnings   []string            `json:"warnings"`
	// Notes 是「已替你做的修正」说明（如自动串联连线），与 warnings 的问题清单区分开。
	Notes  []string `json:"notes,omitempty"`
	Status string   `json:"status"` // 恒为 draft
}

// ParseFlowDraft 解析整份定义 JSON 草稿：归一化 → 重算派生命令 → 校验（允许缺执行器）。
func (s *AIService) ParseFlowDraft(_ context.Context, raw string) (*FlowDraft, error) {
	var def types.SopDefinition
	if err := json.Unmarshal([]byte(extractJSON(raw)), &def); err != nil {
		return nil, fmt.Errorf("%w：%v", ErrSopAIOutputInvalid, err)
	}
	types.NormalizeSopDefinition(&def)
	types.EnsureSopDefinitionSlices(&def)
	engine.RefreshDerived(&def)
	// 草稿允许缺执行器（用户还没选角色）；其余结构问题逐条作为 warnings 返回，
	// 不阻塞——前端要在画布上标出问题，而不是让整份草稿「解析失败」。
	warnings := engine.ValidateDefinition(&def, true)
	notes := chainMissingEdges(&def)
	return &FlowDraft{Definition: def, Warnings: warnings, Notes: notes, Status: "draft"}, nil
}

// chainMissingEdges 模型只给节点不给连线时，按节点顺序补一条主干，
// 避免画布上是一盘散沙；补了什么作为 note 返回，让用户自己确认上下游。
func chainMissingEdges(def *types.SopDefinition) []string {
	if def == nil || len(def.Edges) > 0 || len(def.Nodes) < 2 {
		return nil
	}
	for i := 0; i+1 < len(def.Nodes); i++ {
		from, to := def.Nodes[i].ID, def.Nodes[i+1].ID
		if from == "" || to == "" {
			continue
		}
		def.Edges = append(def.Edges, types.SopEdge{
			ID: from + "->" + to, Source: from, Target: to, When: "success",
		})
	}
	if len(def.Edges) == 0 {
		return nil
	}
	return []string{"AI 没有给出步骤之间的连线，已按步骤顺序自动串联，请在画布上确认上下游关系"}
}

// Inventory 影响编排可选的执行器/模型/技能/MCP 清单（来自当前租户配置）。
type Inventory struct {
	Agents     []InventoryItem
	CLIs       []string
	Models     []InventoryItem
	Skills     []string
	MCPs       []string
	RejectToBy []string // 允许的打回目标节点 id（按节点逐个校验时由调用方给）
}

// InventoryItem 清单项（id + 展示名）。
type InventoryItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// NodeOp 一条节点编排指令。
type NodeOp struct {
	Op     string                     `json:"op"` // set|add_node|remove_node|add_edge|remove_edge
	NodeID string                     `json:"node_id"`
	Fields map[string]json.RawMessage `json:"fields"`
	FromID string                     `json:"from_id"`
	ToID   string                     `json:"to_id"`
	EdgeID string                     `json:"edge_id"`
}

// OpSkip 被跳过的一条指令与白话原因。
type OpSkip struct {
	Op     string `json:"op"`
	Reason string `json:"reason"`
}

// ApplyOpsResult 编排应用结果（草稿，永不落库）。
type ApplyOpsResult struct {
	Definition types.SopDefinition `json:"definition"`
	Applied    []string            `json:"applied"`
	Skipped    []OpSkip            `json:"skipped"`
}

// ApplyNodeOps 把模型给出的节点编排指令逐条校验后应用到定义副本。
//
// 清单校验（不在清单里的引用一律跳过）：executor.agent_id / cli_kind / model /
// skills / mcp；结构校验：node_id 必须存在（add_node 除外）、打回目标必须是上游。
func (s *AIService) ApplyNodeOps(
	_ context.Context, def types.SopDefinition, opsJSON string, inv Inventory,
) (*ApplyOpsResult, error) {
	var payload struct {
		Ops []NodeOp `json:"ops"`
	}
	if err := json.Unmarshal([]byte(extractJSON(opsJSON)), &payload); err != nil {
		return nil, fmt.Errorf("%w：%v", ErrSopAIOutputInvalid, err)
	}
	work := def // 值拷贝：ops 只改副本，调用方的定义不受影响
	res := &ApplyOpsResult{Applied: []string{}, Skipped: []OpSkip{}}
	for _, op := range payload.Ops {
		if reason := applyNodeOp(&work, op, inv); reason != "" {
			res.Skipped = append(res.Skipped, OpSkip{Op: op.Op, Reason: reason})
			continue
		}
		res.Applied = append(res.Applied, op.Op+"@ "+op.NodeID)
	}
	types.NormalizeSopDefinition(&work)
	engine.RefreshDerived(&work)
	res.Definition = work
	return res, nil
}

// applyNodeOp 应用单条指令；返回非空字符串表示跳过原因（白话）。
func applyNodeOp(def *types.SopDefinition, op NodeOp, inv Inventory) string {
	switch op.Op {
	case "set":
		idx := indexNode(def, op.NodeID)
		if idx < 0 {
			return "节点不存在：" + op.NodeID
		}
		return applyNodeFields(&def.Nodes[idx], op.Fields, def, inv)
	case "add_node":
		// 新节点只接受 id/name/type/task_prompt；执行器等配置必须走 set 再校验。
		node := types.SopNode{ID: op.NodeID, Type: types.SopNodeTypeAgent}
		if reason := applyNodeFields(&node, op.Fields, def, inv); reason != "" {
			return reason
		}
		if strings.TrimSpace(node.ID) == "" {
			return "新节点缺少 id"
		}
		if indexNode(def, node.ID) >= 0 {
			return "节点 id 已存在：" + node.ID
		}
		def.Nodes = append(def.Nodes, node)
		return ""
	case "remove_node":
		idx := indexNode(def, op.NodeID)
		if idx < 0 {
			return "节点不存在：" + op.NodeID
		}
		def.Nodes = append(def.Nodes[:idx], def.Nodes[idx+1:]...)
		// 连带删掉相关连线，避免留下悬空边
		edges := def.Edges[:0]
		for _, e := range def.Edges {
			if e.Source != op.NodeID && e.Target != op.NodeID {
				edges = append(edges, e)
			}
		}
		def.Edges = edges
		return ""
	case "add_edge":
		if indexNode(def, op.FromID) < 0 || indexNode(def, op.ToID) < 0 {
			return "连线两端必须都是已有节点"
		}
		for _, e := range def.Edges {
			if e.Source == op.FromID && e.Target == op.ToID {
				return "这条连线已经存在"
			}
		}
		id := op.EdgeID
		if id == "" {
			id = op.FromID + "-" + op.ToID
		}
		def.Edges = append(def.Edges, types.SopEdge{ID: id, Source: op.FromID, Target: op.ToID})
		return ""
	case "remove_edge":
		edges := def.Edges[:0]
		found := false
		for _, e := range def.Edges {
			if e.ID == op.EdgeID || (op.FromID != "" && e.Source == op.FromID && e.Target == op.ToID) {
				found = true
				continue
			}
			edges = append(edges, e)
		}
		def.Edges = edges
		if !found {
			return "要删除的连线不存在"
		}
		return ""
	default:
		return "不认识的指令：" + op.Op
	}
}

// indexNode 返回节点下标（不存在 -1）。
func indexNode(def *types.SopDefinition, id string) int {
	for i := range def.Nodes {
		if def.Nodes[i].ID == id {
			return i
		}
	}
	return -1
}

// applyNodeFields 把 fields 合并进节点并做清单校验（只认白名单字段）。
func applyNodeFields(
	node *types.SopNode, fields map[string]json.RawMessage, def *types.SopDefinition, inv Inventory,
) string {
	// 先落 type：后续字段是否适用取决于节点类型（map 遍历无序，不能放到循环里）。
	if raw, ok := fields["type"]; ok {
		_ = json.Unmarshal(raw, &node.Type)
	}
	for key, raw := range fields {
		if key == "type" {
			continue
		}
		// 按类型裁剪字段：人工关口不接收任务书/交付物，脚本不接收智能体字段。
		if !fieldAllowedForNodeType(node.Type, key) {
			continue
		}
		switch key {
		case "name":
			_ = json.Unmarshal(raw, &node.Name)
		case "task_prompt":
			_ = json.Unmarshal(raw, &node.TaskPrompt)
		case "extra_rules":
			_ = json.Unmarshal(raw, &node.ExtraRules)
		case "on_failure":
			_ = json.Unmarshal(raw, &node.OnFailure)
		case "reject_to":
			_ = json.Unmarshal(raw, &node.RejectTo)
		case "carry_over":
			_ = json.Unmarshal(raw, &node.CarryOver)
		case "skills":
			_ = json.Unmarshal(raw, &node.Skills)
		case "mcp":
			_ = json.Unmarshal(raw, &node.MCP)
		case "max_attempts":
			_ = json.Unmarshal(raw, &node.MaxAttempts)
		case "max_reworks":
			_ = json.Unmarshal(raw, &node.MaxReworks)
		case "timeout_minutes":
			_ = json.Unmarshal(raw, &node.TimeoutMinutes)
		case "executor":
			if reason := applyExecutor(&node.Executor, raw, inv); reason != "" {
				return reason
			}
		case "artifact_outputs":
			_ = json.Unmarshal(raw, &node.ArtifactOutputs)
		case "script":
			_ = json.Unmarshal(raw, &node.Script)
		case "approver_hint":
			_ = json.Unmarshal(raw, &node.ApproverHint)
		case "child_template_id":
			_ = json.Unmarshal(raw, &node.ChildTemplateID)
		case "preview_entry":
			_ = json.Unmarshal(raw, &node.PreviewEntry)
		case "approval_timeout_hours":
			_ = json.Unmarshal(raw, &node.ApprovalTimeoutHours)
		case "approval_timeout_action":
			_ = json.Unmarshal(raw, &node.ApprovalTimeoutAction)
		default:
			// gate_commands 等派生字段与未知字段一律忽略（由 RefreshDerived 重算）。
		}
	}
	// 打回目标必须是上游（或自身）：模型常随手填一个邻居。
	// 人工关口没有 on_failure，但其默认打回目标同样必须是上游。
	if node.RejectTo != "" {
		ancestors := engine.Ancestors(def, node.ID)
		if node.OnFailure == types.SopOnFailureReject && node.RejectTo != node.ID && !ancestors[node.RejectTo] {
			return "打回目标必须是上游步骤：" + node.RejectTo
		}
		if node.Type == types.SopNodeTypeApproval && !ancestors[node.RejectTo] {
			return "打回目标必须是上游步骤：" + node.RejectTo
		}
	}
	return ""
}

// fieldAllowedForNodeType 判断某字段是否适用于该节点类型。
//
// 这是「节点类型明确定义」在 AI 应用侧的落点：approval 只允许确认说明与打回/超时，
// script 只允许脚本正文与产物，sop 只允许子模板与产物，agent 才允许任务书/技能/MCP/执行器。
func fieldAllowedForNodeType(nodeType, field string) bool {
	switch nodeType {
	case types.SopNodeTypeScript:
		switch field {
		case "name", "on_failure", "reject_to", "max_attempts", "max_reworks", "timeout_minutes", "script", "artifact_outputs":
			return true
		}
	case types.SopNodeTypeApproval:
		switch field {
		case "name", "approver_hint", "reject_to", "approval_timeout_hours", "approval_timeout_action":
			return true
		}
	case types.SopNodeTypeSOP:
		switch field {
		case "name", "on_failure", "reject_to", "max_reworks", "child_template_id", "artifact_outputs":
			return true
		}
	case types.SopNodeTypePreview:
		switch field {
		case "name", "on_failure", "reject_to", "max_attempts", "max_reworks", "timeout_minutes",
			"script", "preview_entry", "artifact_outputs":
			return true
		}
	default: // agent（含历史数据缺省 type）
		switch field {
		case "name", "task_prompt", "extra_rules", "on_failure", "reject_to", "carry_over",
			"skills", "mcp", "max_attempts", "max_reworks", "timeout_minutes", "executor", "artifact_outputs":
			return true
		}
	}
	return false
}

// applyExecutor 校验并应用执行器配置（清单白名单）。
func applyExecutor(exec *types.SopNodeExecutor, raw json.RawMessage, inv Inventory) string {
	// 模型把执行器写成字符串时（如 "executor":"工程师"）语义不明，跳过而不是清空原有配置。
	if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 && trimmed[0] == '"' {
		var s string
		_ = json.Unmarshal(trimmed, &s)
		switch strings.TrimSpace(s) {
		case "", types.SopExecutorPlatformAgent, types.SopExecutorCLI, "agent":
			// 能归一成 kind 的写法继续走结构体解析
		default:
			return "执行器要写成对象，例如 {\"kind\":\"platform_agent\",\"agent_id\":\"...\"}"
		}
	}
	var next types.SopNodeExecutor
	if err := json.Unmarshal(raw, &next); err != nil {
		return "执行器配置无法解析"
	}
	if next.Kind == types.SopExecutorPlatformAgent || next.Kind == "" {
		if next.AgentID != "" && !hasInventoryItem(inv.Agents, next.AgentID) {
			return "执行角色不存在：" + next.AgentID
		}
	}
	if next.Kind == types.SopExecutorCLI {
		if next.CLIKind != "" && !hasString(inv.CLIs, next.CLIKind) {
			return "不支持的本地 CLI：" + next.CLIKind
		}
	}
	if next.Model != "" && !hasInventoryItem(inv.Models, next.Model) {
		return "模型不存在：" + next.Model
	}
	*exec = next
	// 技能与 MCP 是节点级字段，单独校验。
	return ""
}

// hasInventoryItem 判断 id 是否在清单里（清单为空视为「未提供」，不做限制）。
func hasInventoryItem(items []InventoryItem, id string) bool {
	if len(items) == 0 {
		return true
	}
	for _, it := range items {
		if it.ID == id {
			return true
		}
	}
	return false
}

// hasString 判断字符串是否在清单里（清单为空不做限制）。
func hasString(items []string, v string) bool {
	if len(items) == 0 {
		return true
	}
	for _, s := range items {
		if s == v {
			return true
		}
	}
	return false
}

// ValidateInventoryRefs 校验节点上的技能/MCP 是否都在清单内（返回白话原因）。
func ValidateInventoryRefs(node *types.SopNode, inv Inventory) string {
	for _, skill := range node.Skills {
		if !hasString(inv.Skills, skill) {
			return "技能不存在：" + skill
		}
	}
	for _, mcp := range node.MCP {
		if !hasString(inv.MCPs, mcp) {
			return "MCP 服务不存在：" + mcp
		}
	}
	return ""
}

// OrchestrateSystemPrompt 是编排两模式的系统提示（导出供 handler 拼给 AgentQA）。
func OrchestrateSystemPrompt(mode string) (string, error) {
	switch mode {
	case OrchestrateModeFlow:
		return "你是 SOP 流程编排助手。只输出一份定义 JSON：{\"nodes\":[...],\"edges\":[...]}。" +
			"节点类型只有五种，配置面必须按类型收敛：" +
			"agent（智能体执行）写 executor、task_prompt、skills、mcp、artifact_outputs；" +
			"script（确定性脚本）只写 script（Shell 正文），不要写 task_prompt/skills/mcp；" +
			"approval（人工关口）只写 approver_hint（需要确认什么）和 reject_to（确认不通过默认打回），" +
			"不要写 task_prompt/artifact_outputs/executor/on_failure；" +
			"sop（子流程）写 child_template_id，artifact_outputs 表示交给下一步的产物；" +
			"preview（预览构建）写 script（构建命令）与 preview_entry（入口页相对路径，如 out/index.html）。" +
			"规则：gate_commands 是派生字段不要输出；carry_over 默认 true；" +
			"artifact_outputs 必须是数组，元素写成对象 {\"name\":\"报告\",\"path\":\"out/report.md\",\"media_type\":\"text/markdown\",\"required\":true,\"check\":{\"type\":\"exists\"}}，" +
			"不要写成字符串；executor 同样必须是对象；" +
			"agent/script/sop/preview 的 on_failure 只能取 loop|reject|fail|human，取 reject 时必须同时给 reject_to（上游节点 id）。", nil
	case OrchestrateModeNode:
		return "你是 SOP 节点编排助手。只输出 {\"ops\":[...]}，op 只能是 set|add_node|remove_node|add_edge|remove_edge。" +
			"改字段前先看节点 type，只改该类型适用的字段：" +
			"agent→executor/task_prompt/extra_rules/skills/mcp/artifact_outputs；" +
			"script→script/artifact_outputs；" +
			"approval→approver_hint/reject_to/approval_timeout_hours/approval_timeout_action；" +
			"sop→child_template_id/artifact_outputs；" +
			"preview→script/preview_entry/artifact_outputs。" +
			"executor.agent_id / cli_kind / model / skills / mcp 必须来自给定清单，不要编造。" +
			"artifact_outputs 的元素必须写成对象（{\"name\":...,\"path\":...}），不要写成字符串路径。", nil
	default:
		return "", ErrSopAIModeInvalid
	}
}

// extractJSON 从模型输出里取 JSON 片段：兼容 ```json 代码块与前后废话。
func extractJSON(text string) string {
	s := strings.TrimSpace(text)
	if i := strings.Index(s, "```"); i >= 0 {
		s = s[i+3:]
		if j := strings.Index(s, "```"); j >= 0 {
			s = s[:j]
		}
		s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "json"))
	}
	// 再按首个 { 或 [ 起、最后一个 } 或 ] 止裁剪。
	startObj, startArr := strings.Index(s, "{"), strings.Index(s, "[")
	start := -1
	switch {
	case startObj >= 0 && (startArr < 0 || startObj < startArr):
		start = startObj
	case startArr >= 0:
		start = startArr
	}
	if start < 0 {
		return s
	}
	end := strings.LastIndexAny(s, "}]")
	if end < start {
		return s
	}
	return s[start : end+1]
}

// truncateRunes 按 rune 截断（避免切坏多字节字符）。
func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	rs := []rune(s)
	if len(rs) <= max {
		return s
	}
	return string(rs[:max]) + "…"
}

// 编译期占位：执行器包的事件常量在 handler SSE 端使用。
var _ = executor.StreamEventTextDelta
