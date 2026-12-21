// sop_ai.go 是 AI 助手端点：事项拆解、事项分析（建会话）、澄清生成、流程编排。
//
// 全部是「助手」而不是「自动执行」：
//   - 拆解/澄清只产出建议，落库的澄清也只是 open 状态等人工答复；
//   - 编排只产出草稿 DTO，应用与否由前端逐条确认后走模板 PUT；
//   - 分析返回会话 id，前端自行订阅会话 SSE（与普通对话同一套流）。
package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/service/sop"
	"github.com/Tencent/WeKnora/internal/types"
)

// BreakdownItems 事项拆解：返回建议子事项（不落库）。
func (h *SOPHandler) BreakdownItems(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.ai == nil {
		return
	}
	var req struct {
		ProjectID   string `json:"project_id"`
		Title       string `json:"title"`
		Description string `json:"description"`
		// Instruction 是用户的追问或「直接给结果」提示，拼在描述后面。
		Instruction string `json:"instruction"`
		// AgentID 拆解使用的智能体；空=跟随工作区默认模型。
		AgentID string `json:"agent_id"`
		// SessionID 上一轮梳理的助手会话：带回来才能让模型看到此前问答。
		SessionID string `json:"session_id"`
	}
	if !sopBindJSON(c, &req) {
		return
	}
	items, err := h.ai.Breakdown(c.Request.Context(), tenantID, req.ProjectID, sop.ItemDraft{
		Title: req.Title, Description: req.Description, Instruction: req.Instruction,
		AgentID: req.AgentID, SessionID: req.SessionID,
	})
	if err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

// sopMatchTemplateRequest 独立模板匹配请求：未梳理（draft）或基于已有梳理结果（breakdown）。
type sopMatchTemplateRequest struct {
	ProjectID   string        `json:"project_id"`
	Title       string        `json:"title"`
	Description string        `json:"description"`
	Kind        string        `json:"kind"`
	Attachments []string      `json:"attachments"`
	Goal        string        `json:"goal"`
	Acceptance  string        `json:"acceptance"`
	SubItems    []sop.SubItem `json:"sub_items"`
	Basis       string        `json:"basis"`
	AgentID     string        `json:"agent_id"`
}

// MatchTemplate 独立模板匹配：返回三态结论（matched / no_template / out_of_boundary），不落库。
func (h *SOPHandler) MatchTemplate(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.ai == nil {
		return
	}
	var req sopMatchTemplateRequest
	if !sopBindJSON(c, &req) {
		return
	}
	res, err := h.ai.MatchTemplate(c.Request.Context(), tenantID, sop.TemplateMatchInput{
		ProjectID: req.ProjectID, Title: req.Title, Description: req.Description, Kind: req.Kind,
		Attachments: req.Attachments, Goal: req.Goal, Acceptance: req.Acceptance,
		SubItems: req.SubItems, Basis: req.Basis, AgentID: req.AgentID,
	})
	if err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

// sopAnalyzeItemRequest 事项分析请求（首轮分析与追问共用同一端点）。
type sopAnalyzeItemRequest struct {
	ItemID    string `json:"item_id"`
	SessionID string `json:"session_id"`
	Query     string `json:"query"`
	Stream    bool   `json:"stream"`
}

// AnalyzeSopItem 为事项跑一次分析（或继续追问）并返回结论正文 + 会话 id。
//
// 请求带 query 时视为同一会话的追问（session_id 复用首轮上下文）；不带 query
// 则是首轮分析，正文同时回写事项 domain_data.ai_analysis。
// 带 stream=true 时走 AnalyzeSopItemStream（边生成边推送，可随时停止）。
func (h *SOPHandler) AnalyzeSopItem(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.ai == nil {
		return
	}
	var req sopAnalyzeItemRequest
	if !sopBindJSON(c, &req) {
		return
	}
	if strings.TrimSpace(req.ItemID) == "" {
		sopAbort(c, sopClientf("请选择要分析的事项"))
		return
	}
	if req.Stream {
		h.analyzeItemStream(c, tenantID, req)
		return
	}
	// 分析是一次完整问答（含模型往返），用请求上下文但按需放宽超时由调用方决定；
	// 这里保持与其它 AI 端点一致的 ctx 口径。
	var (
		result *sop.ItemAnalysis
		err    error
	)
	if strings.TrimSpace(req.Query) != "" {
		result, err = h.ai.FollowUpItemAnalysis(
			c.Request.Context(), tenantID, req.ItemID, req.SessionID, req.Query)
	} else {
		result, err = h.ai.AnalyzeItem(c.Request.Context(), tenantID, req.ItemID)
	}
	if err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}

// analyzeItemStream 流式分析：先开流再跑模型，逐块推送 delta，结束推 done。
//
// 带 query 时是追问（复用 session_id 的上下文），不带是首轮分析。
// 客户端断开（用户点「停止」）时 ctx 自动取消，模型停止生成；首轮分析会把
// 已生成的部分作为结论回写事项，因此停止不会白跑。
func (h *SOPHandler) analyzeItemStream(c *gin.Context, tenantID uint64, req sopAnalyzeItemRequest) {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	onDelta := func(delta sop.StreamDelta) {
		if delta.Content != "" {
			writeSOPEvent(c, "delta", gin.H{"text": delta.Content})
		}
	}
	var (
		result *sop.ItemAnalysis
		err    error
	)
	if strings.TrimSpace(req.Query) != "" {
		result, err = h.ai.FollowUpItemAnalysisStream(
			c.Request.Context(), tenantID, req.ItemID, req.SessionID, req.Query, onDelta)
	} else {
		result, err = h.ai.AnalyzeItemStream(c.Request.Context(), tenantID, req.ItemID, onDelta)
	}
	if err != nil {
		writeSOPEvent(c, "error", gin.H{"message": err.Error()})
		return
	}
	writeSOPEvent(c, "done", gin.H{
		"session_id": result.SessionID,
		"content":    result.Content,
	})
}

// writeSOPEvent 写一帧 SSE 并 flush；返回 false 表示连接已断（无需再写）。
func writeSOPEvent(c *gin.Context, name string, data gin.H) bool {
	payload, err := json.Marshal(data)
	if err != nil {
		return false
	}
	if _, err := fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", name, payload); err != nil {
		return false
	}
	if f, ok := c.Writer.(http.Flusher); ok {
		f.Flush()
	}
	return c.Request.Context().Err() == nil
}

// GenerateItemClarifications 让 AI 生成待澄清问题（落库 open/ai）。
func (h *SOPHandler) GenerateItemClarifications(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.ai == nil {
		return
	}
	var req struct {
		ItemID string `json:"item_id"`
	}
	if !sopBindJSON(c, &req) {
		return
	}
	if strings.TrimSpace(req.ItemID) == "" {
		sopAbort(c, sopClientf("请选择事项"))
		return
	}
	list, err := h.ai.GenerateClarifications(c.Request.Context(), tenantID, req.ItemID)
	if err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": list})
}

// resolveAIInventory 解析 AI 编排/评审使用的资源清单：技能/MCP 由服务端真实配置决定，
// 角色列表来自真实角色仓储（未注入或为空时退回前端传入的清单）。
func (h *SOPHandler) resolveAIInventory(
	c *gin.Context, tenantID uint64, payload sopInventoryPayload,
) (sop.Inventory, error) {
	inv := sop.Inventory{
		Agents: payload.Agents, CLIs: payload.CLIs, Models: payload.Models,
	}
	if h.inventory != nil {
		real, err := h.inventory.Inventory(c.Request.Context(), tenantID)
		if err != nil {
			return sop.Inventory{}, err
		}
		inv.Skills, inv.MCPs, inv.Enforce = real.Skills, real.MCPs, true
		inv.RoleScopes = real.RoleScopes
		// 角色清单以服务端为准（含空清单）：不回落到前端传入的 agents，
		// 避免前端或模型把内置智能体/已删除角色带进编排校验。
		inv.Agents = real.Agents
	} else {
		inv.Skills, inv.MCPs = payload.Skills, payload.MCPs
	}
	return inv, nil
}

// ReviewSopFlow 生成前评审：先反馈流程问题与待确认项，不产出流程定义。
//
// 「先检查反馈、再确认生成」的第一段：前端把评审卡展示给用户，用户答复/确认且
// Ready=true 后再带 session_id 调 OrchestrateSop(flow) 生成草稿。
func (h *SOPHandler) ReviewSopFlow(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.ai == nil {
		return
	}
	var req struct {
		Instruction string              `json:"instruction"`
		SessionID   string              `json:"session_id"`
		Inventory   sopInventoryPayload `json:"inventory"`
	}
	if !sopBindJSON(c, &req) {
		return
	}
	if strings.TrimSpace(req.Instruction) == "" {
		sopAbort(c, sopClientf("请先描述你想要的流程"))
		return
	}
	inv, err := h.resolveAIInventory(c, tenantID, req.Inventory)
	if err != nil {
		sopAbort(c, err)
		return
	}
	review, err := h.ai.ReviewFlowPlan(c.Request.Context(), tenantID, req.Instruction, req.SessionID, inv)
	if err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": review})
}

// OrchestrateSop 流程/节点编排：返回草稿（永不落库）。
//
// flow 模式产出整份定义草稿 + 警告清单；node 模式把模型给出的 ops 逐条校验后
// 应用到传入定义副本，返回 applied/skipped 与合并后的草稿。
// session_id 可选：传入评审阶段建立的会话，让生成时能看到此前与用户确认的要点。
func (h *SOPHandler) OrchestrateSop(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.ai == nil {
		return
	}
	var req struct {
		TemplateID  string               `json:"template_id"`
		Mode        string               `json:"mode"`
		Instruction string               `json:"instruction"`
		SessionID   string               `json:"session_id"`
		NodeID      string               `json:"node_id"`
		Definition  *types.SopDefinition `json:"definition"`
		Inventory   sopInventoryPayload  `json:"inventory"`
	}
	if !sopBindJSON(c, &req) {
		return
	}
	if err := validateOrchestrateMode(req.Mode); err != nil {
		sopAbort(c, err)
		return
	}
	// 自定义定义优先；否则从模板草稿读（模板不存在时 404）。
	def := types.SopDefinition{}
	if req.Definition != nil {
		def = *req.Definition
	} else if strings.TrimSpace(req.TemplateID) != "" && h.templates != nil {
		tpl, err := h.templates.Get(c.Request.Context(), tenantID, req.TemplateID)
		if err != nil {
			sopFail(c, err, "模板不存在")
			return
		}
		def = tpl.Definition
	}
	// 清单由服务端从真实配置读取（技能/MCP 不再信任前端传参）。
	inv, err := h.resolveAIInventory(c, tenantID, req.Inventory)
	if err != nil {
		sopAbort(c, err)
		return
	}
	// 提示词清单：node 模式按目标节点所选角色的技能范围收窄，AI 只能看到该角色可用的技能；
	// flow 模式保留全量并附带角色范围说明，由模型按角色约束选择。
	promptInv := inv
	if req.Mode == sop.OrchestrateModeNode && strings.TrimSpace(req.NodeID) != "" {
		for i := range def.Nodes {
			if def.Nodes[i].ID == req.NodeID {
				promptInv = sop.ScopedInventoryForNode(inv, &def.Nodes[i])
				break
			}
		}
	}
	prompt := req.Instruction + "\n\n" + sop.InventoryPromptBlock(promptInv)

	if req.Mode == sop.OrchestrateModeFlow {
		// flow 模式：模型输出整份定义；这里只做解析与校验，不自动落库。
		runner, ok := h.aiRunner()
		if !ok {
			sopAbort(c, sopClientf("AI 助手未就绪"))
			return
		}
		system, _ := sop.OrchestrateSystemPrompt(sop.OrchestrateModeFlow)
		text, _, err := runner.Ask(c.Request.Context(), sop.AIRequest{
			TenantID: tenantID, SessionID: strings.TrimSpace(req.SessionID),
			System: system, Prompt: prompt,
		})
		if err != nil {
			sopAbort(c, sopClientf("AI 生成失败：%v", err))
			return
		}
		draft, err := h.ai.ParseFlowDraftWithInventory(c.Request.Context(), text, inv)
		if err != nil && errors.Is(err, sop.ErrSopAIOutputInvalid) {
			// 模型输出可能因超过输出长度上限被截断（unexpected end of JSON input）：
			// 换新会话再试一次，明确要求精简输出，避免把截断的 JSON 直接抛给用户。
			retrySystem := system + "\n注意：上一次输出 JSON 不完整（疑似因内容过长被截断）。" +
				"请重新输出完整且精简的 JSON：节点不超过 6 个，task_prompt 不超过 100 字，extra_rules 不超过 60 字，acceptance_criteria 不超过 3 条。"
			retryText, _, retryErr := runner.Ask(c.Request.Context(), sop.AIRequest{
				TenantID: tenantID,
				System:   retrySystem,
				Prompt:   prompt,
			})
			if retryErr == nil {
				draft, err = h.ai.ParseFlowDraftWithInventory(c.Request.Context(), retryText, inv)
			}
		}
		if err != nil {
			if errors.Is(err, sop.ErrSopAIOutputInvalid) {
				sopAbort(c, fmt.Errorf("AI 输出内容不完整（可能超过长度上限被截断），请精简需求或减少步骤后重试"))
				return
			}
			sopAbort(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "data": draft})
		return
	}

	// node 模式：模型输出 ops；逐条校验后应用到定义副本。
	runner, ok := h.aiRunner()
	if !ok {
		sopAbort(c, sopClientf("AI 助手未就绪"))
		return
	}
	system, _ := sop.OrchestrateSystemPrompt(sop.OrchestrateModeNode)
	text, _, err := runner.Ask(c.Request.Context(), sop.AIRequest{
		TenantID: tenantID, SessionID: strings.TrimSpace(req.SessionID),
		System: system, Prompt: prompt,
	})
	if err != nil {
		sopAbort(c, sopClientf("AI 生成失败：%v", err))
		return
	}
	res, err := h.ai.ApplyNodeOps(c.Request.Context(), def, text, inv)
	if err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

// sopInventoryPayload 编排清单的请求形状（与 sop.Inventory 对齐）。
type sopInventoryPayload struct {
	Agents []sop.InventoryItem `json:"agents"`
	CLIs   []string            `json:"clis"`
	Models []sop.InventoryItem `json:"models"`
	Skills []string            `json:"skills"`
	MCPs   []string            `json:"mcps"`
}

// validateOrchestrateMode 校验模式（非法值 400 白话）。
func validateOrchestrateMode(mode string) error {
	if _, err := sop.OrchestrateSystemPrompt(mode); err != nil {
		return sopClientf("模式只能是 flow 或 node")
	}
	return nil
}
