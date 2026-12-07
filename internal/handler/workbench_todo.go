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
	"time"

	"github.com/gin-gonic/gin"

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
}

// WorkbenchTodoHandler 待办候选 / 镜像 / 变更的 HTTP 入口。
type WorkbenchTodoHandler struct {
	svc todoService
}

// NewWorkbenchTodoHandler 构造 handler；*workbench.AIService 满足 todoService。
func NewWorkbenchTodoHandler(svc *workbench.AIService) *WorkbenchTodoHandler {
	return &WorkbenchTodoHandler{svc: svc}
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
