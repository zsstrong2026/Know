// IM 待办 HTTP 入口（子项目 B / Task 8）：候选确认、镜像同步、拉取并应用变更。
//
// 与其它工作台个人资源同一口径：owner 只从 ctx 取，路径与 query 里都没有
// owner 参数；登录身份缺失一律 401。handler 只做参数绑定与响应封装，
// 归属校验与状态机都在服务层（workbench.AIService）。
package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service/workbench"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

// todoService 是 handler 依赖的最小能力面：只包含本车道用到的五个动作。
// 用窄接口而不是 *workbench.AIService，测试里用假实现即可，不必装配模型与仓储。
type todoService interface {
	ListTodoCandidates(ctx context.Context) ([]*types.WorkbenchTodoCandidate, error)
	MarkTodoCandidate(ctx context.Context, id, status string) error
	SyncTodoMirror(ctx context.Context, itemID string, rows []workbench.MirrorRow) error
	ListTodoUpdates(ctx context.Context, itemID string) ([]*types.WorkbenchTodoUpdate, error)
	// MarkTodoUpdateApplied 需要 itemID 才能列出本人待应用集合并校验归属，
	// 因此比「只给 id」多一个参数（见 todo_api.go 的说明）。
	MarkTodoUpdateApplied(ctx context.Context, itemID, id string) error
	ListTodoMirrors(ctx context.Context) ([]*types.WorkbenchTodoMirror, error)
	ListTodoUpdatesAll(ctx context.Context) ([]*types.WorkbenchTodoUpdate, error)
}

// WorkbenchTodoHandler 待办候选 / 镜像 / 变更的 HTTP 入口。
type WorkbenchTodoHandler struct {
	svc todoService
	// pushLog 供记录页读推送审计；nil 时该端点返回空列表。
	pushLog pushLogReader
	// sopRuns 供记录页「运行」分类读取本人发起的 SOP 运行；nil 时返回空。
	sopRuns sopRunReader
}

// sopRunReader 是 SOP 运行读取的最小接口（适配器在 container 组装）。
type sopRunReader interface {
	ListMyRuns(ctx context.Context, tenantID uint64, userID string, limit int) ([]SopRunBrief, error)
}

// SopRunBrief 是记录页用的运行摘要。
// 除标识与时间外补齐「这是什么运行」的人类可读信息：
// 关联事项标题、SOP 模板名、触发来源，便于记录页直接辨认。
type SopRunBrief struct {
	ID           string    `json:"id"`
	Status       string    `json:"status"`
	ItemID       string    `json:"item_id"`
	// ItemNo / ItemTitle 取自 SOP 事项（sop_items），记录页据此显示「SEC-003 需求调研」。
	ItemNo       string    `json:"item_no,omitempty"`
	ItemTitle    string    `json:"item_title,omitempty"`
	TemplateID   string    `json:"template_id,omitempty"`
	TemplateName string    `json:"template_name,omitempty"`
	TriggerKind  string    `json:"trigger_kind,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// pushLogReader 是审计读取的最小接口（*repository.PushLogRepository 满足）。
type pushLogReader interface {
	ListByOwner(ctx context.Context, tenantID uint64, ownerID string, days, limit int) ([]repository.PushLogView, error)
}

// NewWorkbenchTodoHandler 构造 handler；*workbench.AIService 满足 todoService。
func NewWorkbenchTodoHandler(svc *workbench.AIService) *WorkbenchTodoHandler {
	return &WorkbenchTodoHandler{svc: svc}
}

// WithPushLog 注入推送审计读取；未注入时 ListPushes 返回空列表。
func (h *WorkbenchTodoHandler) WithPushLog(r pushLogReader) *WorkbenchTodoHandler {
	h.pushLog = r
	return h
}

// WithSopRuns 注入 SOP 运行读取；未注入时「运行」分类返回空列表。
func (h *WorkbenchTodoHandler) WithSopRuns(r sopRunReader) *WorkbenchTodoHandler {
	h.sopRuns = r
	return h
}

// syncMirrorRequest 是镜像同步的请求体。
type syncMirrorRequest struct {
	ItemID string          `json:"item_id"`
	Rows   []syncMirrorRow `json:"rows"`
}

// syncMirrorRow 是上报的一行镜像。remind_at 用 RFC3339 字符串，缺省为零值
// （该行不参与提醒，只作镜像）。
type syncMirrorRow struct {
	RowID    string    `json:"row_id"`
	Title    string    `json:"title"`
	Status   string    `json:"status"`
	Priority string    `json:"priority"`
	DueDate  string    `json:"due_date"`
	RemindAt time.Time `json:"remind_at"`
}

// candidateItem 是候选列表的响应元素：暴露前端确认所需的字段。patch_json 是
// 用户本人的候选补丁，前端需它才能在确认后 applyDatabasePatch 落库，故随列表
// 一并下发（raw_text 仍不下发）。
type candidateItem struct {
	ID         string          `json:"id"`
	ItemID     string          `json:"item_id"`
	Title      string          `json:"title"`
	Confidence float64         `json:"confidence"`
	CreatedAt  time.Time       `json:"created_at"`
	PatchJSON  json.RawMessage `json:"patch_json,omitempty"`
}

// ListCandidates GET /api/v1/workbench/todo/candidates
func (h *WorkbenchTodoHandler) ListCandidates(c *gin.Context) {
	rows, err := h.svc.ListTodoCandidates(c.Request.Context())
	if err != nil {
		h.fail(c, err)
		return
	}
	items := make([]candidateItem, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		items = append(items, candidateItem{
			ID:         row.ID,
			ItemID:     row.ItemID,
			Title:      candidateTitle(row.PatchJSON),
			Confidence: row.Confidence,
			CreatedAt:  row.CreatedAt,
			PatchJSON:  json.RawMessage(row.PatchJSON),
		})
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": items}})
}

// ConsumeCandidate POST /api/v1/workbench/todo/candidates/:id/consume
func (h *WorkbenchTodoHandler) ConsumeCandidate(c *gin.Context) {
	h.markCandidate(c, types.WorkbenchTodoConsumed)
}

// DismissCandidate POST /api/v1/workbench/todo/candidates/:id/dismiss
func (h *WorkbenchTodoHandler) DismissCandidate(c *gin.Context) {
	h.markCandidate(c, types.WorkbenchTodoDismissed)
}

// markCandidate 是两个候选动作的共同实现：路径 id + 目标状态。
func (h *WorkbenchTodoHandler) markCandidate(c *gin.Context, status string) {
	id := c.Param("id")
	if err := h.svc.MarkTodoCandidate(c.Request.Context(), id, status); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"id": id, "status": status}})
}

// SyncMirror POST /api/v1/workbench/todo/mirror
func (h *WorkbenchTodoHandler) SyncMirror(c *gin.Context) {
	var req syncMirrorRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewValidationError("Invalid request data").WithDetails(err.Error()))
		return
	}
	rows := make([]workbench.MirrorRow, 0, len(req.Rows))
	for _, row := range req.Rows {
		rows = append(rows, workbench.MirrorRow{
			RowID:    row.RowID,
			Title:    row.Title,
			Status:   row.Status,
			Priority: row.Priority,
			DueDate:  row.DueDate,
			RemindAt: row.RemindAt,
		})
	}
	if err := h.svc.SyncTodoMirror(c.Request.Context(), req.ItemID, rows); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"synced": len(rows)}})
}

// ListMyRuns GET /api/v1/workbench/todo/runs
//
// 记录页「运行」分类：本人发起的 SOP 运行摘要。
func (h *WorkbenchTodoHandler) ListMyRuns(c *gin.Context) {
	if h.sopRuns == nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": []any{}}})
		return
	}
	caller := types.CallerFromContext(c.Request.Context())
	if caller.TenantID == 0 || caller.UserID == "" || types.IsSyntheticUserID(caller.UserID) {
		c.Error(apperrors.NewUnauthorizedError("requires a real user"))
		return
	}
	items, err := h.sopRuns.ListMyRuns(c.Request.Context(), caller.TenantID, caller.UserID, 50)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": items}})
}

// ListMirrors GET /api/v1/workbench/todo/mirror
func (h *WorkbenchTodoHandler) ListMirrors(c *gin.Context) {
	rows, err := h.svc.ListTodoMirrors(c.Request.Context())
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": rows}})
}

// ListAllUpdates GET /api/v1/workbench/todo/updates/all
func (h *WorkbenchTodoHandler) ListAllUpdates(c *gin.Context) {
	rows, err := h.svc.ListTodoUpdatesAll(c.Request.Context())
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": rows}})
}

// ListUpdates GET /api/v1/workbench/todo/updates?item_id=
func (h *WorkbenchTodoHandler) ListUpdates(c *gin.Context) {
	rows, err := h.svc.ListTodoUpdates(c.Request.Context(), c.Query("item_id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": rows}})
}

// MarkUpdateApplied POST /api/v1/workbench/todo/updates/:id/applied?item_id=
//
// item_id 是必需的：仓储的 MarkUpdate 只按 id 更新，服务层要靠它列出本人的
// 待应用集合并确认这条 id 属于调用者（见 todo_api.go）。
func (h *WorkbenchTodoHandler) MarkUpdateApplied(c *gin.Context) {
	id := c.Param("id")
	itemID := c.Query("item_id")
	if itemID == "" {
		c.Error(apperrors.NewValidationError("item_id is required"))
		return
	}
	if err := h.svc.MarkTodoUpdateApplied(c.Request.Context(), itemID, id); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"id": id, "status": types.WorkbenchTodoApplied}})
}

// fail 把服务层错误交给统一错误中间件；非 AppError 一律折成 500。
//
// callerScope 的 unauthorized 本身就是 AppError（1001/401），因此「缺身份 → 401」
// 不需要 handler 额外判断，避免在这里复制一份身份规则。
func (h *WorkbenchTodoHandler) fail(c *gin.Context, err error) {
	if _, ok := apperrors.IsAppError(err); ok {
		c.Error(err)
		return
	}
	c.Error(apperrors.NewInternalServerError("Failed to process workbench todo request").
		WithDetails(err.Error()))
}

// candidateTitle 从候选的 add_row 补丁里取标题。补丁是识别车道写下的，
// 结构固定；解析失败就返回空串（前端显示「未命名」），不让列表整体失败。
func candidateTitle(patch types.JSON) string {
	var parsed types.WorkbenchAIDatabasePatch
	if err := json.Unmarshal([]byte(patch), &parsed); err != nil {
		return ""
	}
	for _, op := range parsed.Ops {
		if op.Op == types.WorkbenchAIDatabaseOpAddRow {
			return op.Title
		}
	}
	return ""
}

// ListPushes GET /api/v1/workbench/todo/pushes?days=7
//
// 推送审计：读本人最近 days 天的推送尝试（含被拦下的）。数据由 PushService 经
// PushLogWriter 落库；未注入仓储时返回空列表。
func (h *WorkbenchTodoHandler) ListPushes(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	if h.pushLog == nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": []any{}}})
		return
	}
	caller := types.CallerFromContext(c.Request.Context())
	if caller.TenantID == 0 || caller.UserID == "" || types.IsSyntheticUserID(caller.UserID) {
		c.Error(apperrors.NewUnauthorizedError("profile requires a real user"))
		return
	}
	items, err := h.pushLog.ListByOwner(c.Request.Context(), caller.TenantID, caller.UserID, days, 100)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": items}})
}
