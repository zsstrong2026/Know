// sop_runs.go 是运行相关的 HTTP 端点：创建、列表、统计、详情聚合、SSE 直播、
// 产物预览/下载、节点日志，以及全部人工操作（重试/暂停/恢复/取消/补充上下文/
// 审批四操作/答复）。
//
// 关键口径：
//   - 租户必填：运行仓储把 tenantID==0 当引擎内部跨租户直通，HTTP 入口一律拒绝；
//   - SSE 只推事件本身，不负责补历史：前端断线重连后靠 GET /runs/:id 重新对齐；
//   - 产物与日志路径一律经 SafeWorkspacePath 解析，绝不允许逃出运行工作区。
package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/application/service/sop"
	"github.com/Tencent/WeKnora/internal/application/service/sop/engine"
	"github.com/Tencent/WeKnora/internal/types"
)

// sopRunDetail 运行详情聚合 DTO（前端一次拿齐运行/节点/产物）。
type sopRunDetail struct {
	Run       *types.SopRun       `json:"run"`
	NodeRuns  []types.SopNodeRun  `json:"node_runs"`
	Artifacts []types.SopArtifact `json:"artifacts"`
	// ProjectContext 本次运行注入的任务书「项目现状」文本（T64 写入，本任务留空）。
	ProjectContext string `json:"project_context"`
}

// sopCreateRunRequest 创建运行的请求体。
type sopCreateRunRequest struct {
	TemplateID   string         `json:"template_id"`
	ItemID       string         `json:"item_id"`
	Input        map[string]any `json:"input"`
	TriggerKind  string         `json:"trigger_kind"`
	TriggerRefID string         `json:"trigger_ref_id"`
	// FromSchedule 定时页的「立即运行」传 true：豁免「终态事项不可触发」，
	// 但仍要求事项在定时清单内且已闭环（见 RunService.Create）。
	FromSchedule bool `json:"from_schedule"`
}

// CreateRun 从已发布模板创建运行。
func (h *SOPHandler) CreateRun(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.runs2 == nil {
		return
	}
	var req sopCreateRunRequest
	if !sopBindJSON(c, &req) {
		return
	}
	// 大项/已有子项的父项不能直接触发（spec 全局约束 21：避免父子双轨执行）。
	// 手动事项（template_mode=none）同样拒绝触发：必须先绑定模板。
	if h.items != nil && req.ItemID != "" {
		if err := h.items.EnsureNotBigParent(c.Request.Context(), tenantID, req.ItemID); err != nil {
			sopAbort(c, err)
			return
		}
		if it, err := h.items.Get(c.Request.Context(), tenantID, req.ItemID); err == nil && it != nil &&
			types.NormalizeSopTemplateMode(it.TemplateMode, it.TemplateID) == types.SopTemplateModeNone {
			sopAbort(c, sop.ErrSopItemManualNotLaunchable)
			return
		}
	}
	run, err := h.runs2.Create(c.Request.Context(), tenantID, sopUserID(c), sop.CreateRunInput{
		TemplateID: req.TemplateID, ItemID: req.ItemID, Input: req.Input,
		TriggerKind: req.TriggerKind, TriggerRefID: req.TriggerRefID,
		FromSchedule: req.FromSchedule,
	})
	if err != nil {
		sopFail(c, err, "模板不存在")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": run})
}

// ListRuns 列运行（?project_id&item_id&status&trigger_kind&keyword&started_from&started_to&page&page_size）。
//
// 默认只回最近 7 天、每页 50 条由前端显式传参，后端不强制默认值：同一个端点还被
// 事项看板/项目设置用来取「最近一次运行」，强制截断会让这些调用取到空。
func (h *SOPHandler) ListRuns(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.runs2 == nil {
		return
	}
	page := atoiOr(c.Query("page"), 1)
	pageSize := atoiOr(c.Query("page_size"), 0)
	list, total, err := h.runs2.ListPaged(c.Request.Context(), tenantID, types.SopRunFilter{
		ProjectID:     c.Query("project_id"),
		ItemID:        c.Query("item_id"),
		Status:        c.Query("status"),
		TriggerKind:   strings.TrimSpace(c.Query("trigger_kind")),
		Q:             strings.TrimSpace(c.Query("keyword")),
		StartedAfter:  sopDayBound(c.Query("started_from"), false),
		StartedBefore: sopDayBound(c.Query("started_to"), true),
	}, page, pageSize)
	if err != nil {
		sopFail(c, err, "")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true, "data": list, "total": total,
		"page": page, "page_size": pageSize,
	})
}

// sopDayBound 解析时间范围边界：支持 YYYY-MM-DD（按本地日界补 00:00 / 23:59:59）与 RFC3339。
// 解析失败返回 nil，等于该侧不限——时间范围是筛选项，不该因格式问题让整个列表报错。
func sopDayBound(raw string, endOfDay bool) *time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if t, err := time.ParseInLocation("2006-01-02", raw, time.Local); err == nil {
		if endOfDay {
			t = t.Add(24*time.Hour - time.Nanosecond)
		}
		return &t
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return &t
	}
	return nil
}

// RunStats 运行统计摘要。
func (h *SOPHandler) RunStats(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.runs2 == nil {
		return
	}
	stats, err := h.runs2.Stats(c.Request.Context(), tenantID, c.Query("project_id"))
	if err != nil {
		sopFail(c, err, "")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": stats})
}

// GetRun 运行详情（run + 节点运行 + 产物）。
func (h *SOPHandler) GetRun(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.runs2 == nil || h.runs == nil {
		return
	}
	run, err := h.runs2.Get(c.Request.Context(), tenantID, c.Param("id"))
	if err != nil {
		sopFail(c, err, "运行不存在")
		return
	}
	nodes, err := h.runs.ListNodeRuns(c.Request.Context(), tenantID, run.ID)
	if err != nil {
		sopFail(c, err, "")
		return
	}
	arts, err := h.runs.ListArtifacts(c.Request.Context(), tenantID, run.ID)
	if err != nil {
		sopFail(c, err, "")
		return
	}
	if nodes == nil {
		nodes = []types.SopNodeRun{}
	}
	if arts == nil {
		arts = []types.SopArtifact{}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": sopRunDetail{
		Run: run, NodeRuns: nodes, Artifacts: arts, ProjectContext: run.ProjectContext,
	}})
}

// RunEvents SSE 直播：订阅该运行的事件，15s 一次心跳。
func (h *SOPHandler) RunEvents(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.runs == nil || h.hub == nil {
		return
	}
	runID := c.Param("id")
	if _, err := h.runs.GetRun(c.Request.Context(), tenantID, runID); err != nil {
		sopFail(c, err, "运行不存在")
		return
	}
	ch, unsub := h.hub.Subscribe(runID)
	defer unsub()

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		sopAbort(c, sopClientf("当前连接不支持事件流"))
		return
	}
	// 首帧：告诉前端订阅已就绪（也顺带把缓冲刷出去）。
	fmt.Fprint(c.Writer, ": connected\n\n")
	flusher.Flush()

	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			body, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			fmt.Fprintf(c.Writer, "data: %s\n\n", body)
			flusher.Flush()
		case <-ping.C:
			fmt.Fprint(c.Writer, ": ping\n\n")
			flusher.Flush()
		}
	}
}

// ListRunArtifacts 列某运行的产物（含历史尝试）。
func (h *SOPHandler) ListRunArtifacts(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.runs == nil {
		return
	}
	list, err := h.runs.ListArtifacts(c.Request.Context(), tenantID, c.Param("id"))
	if err != nil {
		sopFail(c, err, "运行不存在")
		return
	}
	for i := range list {
		list[i].Path = filepath.ToSlash(list[i].Path)
	}
	if list == nil {
		list = []types.SopArtifact{}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": list})
}

// DownloadArtifact 产物预览/下载：?download=1 走附件下载，否则按媒体类型 inline。
func (h *SOPHandler) DownloadArtifact(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.runs == nil {
		return
	}
	run, err := h.runs.GetRun(c.Request.Context(), tenantID, c.Param("id"))
	if err != nil {
		sopFail(c, err, "运行不存在")
		return
	}
	art, err := h.runs.GetArtifact(c.Request.Context(), tenantID, c.Param("aid"))
	if err != nil {
		sopFail(c, err, "产物不存在")
		return
	}
	if art.RunID != run.ID {
		// 产物属于别的运行：当作不存在（不泄露别的运行有没有这个 id）。
		sopFail(c, gorm.ErrRecordNotFound, "产物不存在")
		return
	}
	ws := &engine.Workspace{Root: strings.TrimSpace(run.WorkspaceDir)}
	full, err := engine.SafeWorkspacePath(ws, art.Path)
	if err != nil {
		c.Error(sopClientf("产物路径非法"))
		return
	}
	if _, statErr := os.Stat(full); statErr != nil {
		// 文件不在磁盘上：按 404 处理（statErr 是 os 包错误，sopFail 认不出）。
		sopFail(c, gorm.ErrRecordNotFound, "产物文件不存在")
		return
	}
	if c.Query("download") == "1" {
		c.FileAttachment(full, path.Base(art.Path))
		return
	}
	if media := strings.TrimSpace(art.MediaType); media != "" {
		c.Header("Content-Type", media)
	}
	c.File(full)
}

// IngestArtifact 把产物归档进知识库（可选 body {kb_id}）。
func (h *SOPHandler) IngestArtifact(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.ingest == nil {
		return
	}
	var req struct {
		KBID string `json:"kb_id"`
	}
	if !sopBindJSON(c, &req) {
		return
	}
	art, err := h.ingest.IngestArtifact(c.Request.Context(), tenantID, sopUserID(c),
		c.Param("id"), c.Param("aid"), req.KBID)
	if err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": art})
}

// NodeLogs 节点历史日志：默认取最近一次尝试的 jsonl，退化为 .log。
func (h *SOPHandler) NodeLogs(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.runs == nil {
		return
	}
	run, err := h.runs.GetRun(c.Request.Context(), tenantID, c.Param("id"))
	if err != nil {
		sopFail(c, err, "运行不存在")
		return
	}
	nodeID := c.Param("nid")
	nr, err := h.runs.GetNodeRun(c.Request.Context(), tenantID, run.ID, nodeID)
	if err != nil {
		sopFail(c, err, "步骤不存在")
		return
	}
	attempt := atoiOr(c.Query("attempt"), nr.Attempt)
	if attempt < 1 {
		attempt = 1
	}
	ws := &engine.Workspace{Root: strings.TrimSpace(run.WorkspaceDir)}
	for _, name := range []string{
		fmt.Sprintf("logs/%s-attempt-%d.jsonl", safeNodeSegment(nodeID), attempt),
		fmt.Sprintf("logs/%s-attempt-%d.log", safeNodeSegment(nodeID), attempt),
	} {
		full, pathErr := engine.SafeWorkspacePath(ws, name)
		if pathErr != nil {
			continue
		}
		if _, statErr := os.Stat(full); statErr == nil {
			c.Header("Content-Type", "text/plain; charset=utf-8")
			c.File(full)
			return
		}
	}
	sopAbort(c, sopClientf("该节点暂无日志"))
}

// safeNodeSegment 把节点 id 收敛为可安全放进文件名的单段（与引擎落盘口径一致）。
func safeNodeSegment(id string) string {
	out := []rune(strings.TrimSpace(id))
	for i, r := range out {
		ok := r < 128 && (r == '.' || r == '_' || r == '-' ||
			(r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z'))
		if !ok {
			out[i] = '_'
		}
	}
	s := strings.Trim(string(out), ".")
	if s == "" {
		return "_"
	}
	return s
}

// ---- 运行级操作 ----

// RetryRun 整体重试失败/取消的运行。
func (h *SOPHandler) RetryRun(c *gin.Context) {
	if !h.runOpReady(c) {
		return
	}
	if err := h.engine.Retry(c.Request.Context(), sopTenantID(c), c.Param("id")); err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"ok": true}})
}

// PauseRun 请求暂停。
func (h *SOPHandler) PauseRun(c *gin.Context) {
	if !h.runOpReady(c) {
		return
	}
	if err := h.engine.Pause(c.Request.Context(), sopTenantID(c), c.Param("id")); err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"ok": true}})
}

// ResumeRunPaused 恢复已暂停的运行。
func (h *SOPHandler) ResumeRunPaused(c *gin.Context) {
	if !h.runOpReady(c) {
		return
	}
	if err := h.engine.Resume(c.Request.Context(), sopTenantID(c), c.Param("id")); err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"ok": true}})
}

// CancelRun 取消运行（向下传播到子运行由引擎处理）。
func (h *SOPHandler) CancelRun(c *gin.Context) {
	if !h.runOpReady(c) {
		return
	}
	if err := h.engine.Cancel(c.Request.Context(), sopTenantID(c), c.Param("id")); err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"ok": true}})
}

// AddRunHumanContext 追加一条人工上下文（下轮任务书可见）。
func (h *SOPHandler) AddRunHumanContext(c *gin.Context) {
	if !h.runOpReady(c) {
		return
	}
	var req struct {
		Text   string `json:"text"`
		NodeID string `json:"node_id"`
	}
	if !sopBindJSON(c, &req) {
		return
	}
	if err := h.engine.AddHumanContext(c.Request.Context(), sopTenantID(c),
		c.Param("id"), req.Text, "manual", req.NodeID); err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"ok": true}})
}

// runOpReady 校验引擎与租户就绪（运行级操作都走这条路）。
func (h *SOPHandler) runOpReady(c *gin.Context) bool {
	tenantID := sopTenantID(c)
	if tenantID == 0 {
		return false
	}
	if h.engine == nil {
		sopAbort(c, sopClientf("运行引擎未就绪"))
		return false
	}
	return true
}

// ---- 节点级人工操作 ----

// sopApprovalActorAllowed 校验当前用户能否处理该审批节点：
// 节点配置了 approver_user_ids 时，只有指定审批人或空间管理员/所有者可操作；
// 未配置时保持原有行为（任何可访问该运行的成员均可处理）。
func (h *SOPHandler) sopApprovalActorAllowed(c *gin.Context) bool {
	if h.runs2 == nil {
		return true
	}
	run, err := h.runs2.Get(c.Request.Context(), sopTenantID(c), c.Param("id"))
	if err != nil || run == nil {
		return true // 交给引擎按「运行不存在」报错
	}
	nodeID := strings.TrimSpace(c.Param("nid"))
	var node *types.SopNode
	for i := range run.WorkflowSnapshot.Nodes {
		if run.WorkflowSnapshot.Nodes[i].ID == nodeID {
			node = &run.WorkflowSnapshot.Nodes[i]
			break
		}
	}
	if node == nil || len(node.ApproverUserIDs) == 0 {
		return true
	}
	uid := strings.TrimSpace(sopUserID(c))
	for _, allowed := range node.ApproverUserIDs {
		if strings.TrimSpace(allowed) == uid && uid != "" {
			return true
		}
	}
	if types.TenantRoleFromContext(c.Request.Context()).HasPermission(types.TenantRoleAdmin) {
		return true
	}
	sopAbort(c, sopClientf("该步骤仅指定审批人或空间管理员可处理"))
	return false
}

// ApproveNode 审批通过。
func (h *SOPHandler) ApproveNode(c *gin.Context) {
	if !h.runOpReady(c) || !h.sopApprovalActorAllowed(c) {
		return
	}
	var req struct {
		Comment string `json:"comment"`
	}
	if !sopBindJSON(c, &req) {
		return
	}
	if err := h.engine.Approve(c.Request.Context(), sopTenantID(c),
		c.Param("id"), c.Param("nid"), req.Comment, sopUserID(c)); err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"ok": true}})
}

// RejectNode 打回（目标可空：按节点模板的 reject_to）。
func (h *SOPHandler) RejectNode(c *gin.Context) {
	if !h.runOpReady(c) || !h.sopApprovalActorAllowed(c) {
		return
	}
	var req struct {
		Comment  string `json:"comment"`
		RejectTo string `json:"reject_to"`
	}
	if !sopBindJSON(c, &req) {
		return
	}
	if err := h.engine.Reject(c.Request.Context(), sopTenantID(c),
		c.Param("id"), c.Param("nid"), req.Comment, sopUserID(c), req.RejectTo); err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"ok": true}})
}

// ReworkNode 补充信息重跑当前节点。
func (h *SOPHandler) ReworkNode(c *gin.Context) {
	if !h.runOpReady(c) || !h.sopApprovalActorAllowed(c) {
		return
	}
	var req struct {
		Comment string `json:"comment"`
	}
	if !sopBindJSON(c, &req) {
		return
	}
	if err := h.engine.ReworkCurrent(c.Request.Context(), sopTenantID(c),
		c.Param("id"), c.Param("nid"), req.Comment, sopUserID(c)); err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"ok": true}})
}

// TerminateNode 终止运行（节点失败 + 运行收口）。
func (h *SOPHandler) TerminateNode(c *gin.Context) {
	if !h.runOpReady(c) || !h.sopApprovalActorAllowed(c) {
		return
	}
	var req struct {
		Comment string `json:"comment"`
	}
	if !sopBindJSON(c, &req) {
		return
	}
	if err := h.engine.Terminate(c.Request.Context(), sopTenantID(c),
		c.Param("id"), c.Param("nid"), req.Comment, sopUserID(c)); err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"ok": true}})
}

// AnswerNode 答复挂起步骤（pending_input）。
func (h *SOPHandler) AnswerNode(c *gin.Context) {
	if !h.runOpReady(c) {
		return
	}
	var req struct {
		Answer string `json:"answer"`
	}
	if !sopBindJSON(c, &req) {
		return
	}
	if err := h.engine.AnswerPrompt(c.Request.Context(), sopTenantID(c),
		c.Param("id"), c.Param("nid"), req.Answer); err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"ok": true}})
}
