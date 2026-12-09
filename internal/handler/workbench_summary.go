package handler

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/service/summary"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

// WorkbenchSummaryHandler 墨匣「总结」的 HTTP 入口。
// 所有端点都是个人资源：owner 由服务端从 ctx 取，路径与 query 都不接受 owner。
type WorkbenchSummaryHandler struct {
	service *summary.Service
}

// NewWorkbenchSummaryHandler 构造 handler。
func NewWorkbenchSummaryHandler(service *summary.Service) *WorkbenchSummaryHandler {
	return &WorkbenchSummaryHandler{service: service}
}

// ListPlans GET /api/v1/workbench/summaries/plans
func (h *WorkbenchSummaryHandler) ListPlans(c *gin.Context) {
	plans, err := h.service.ListPlans(c.Request.Context())
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"plans": plans}})
}

// GetPlan GET /api/v1/workbench/summaries/plans/:id
func (h *WorkbenchSummaryHandler) GetPlan(c *gin.Context) {
	plan, err := h.service.GetPlan(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": plan})
}

// CreatePlan POST /api/v1/workbench/summaries/plans
func (h *WorkbenchSummaryHandler) CreatePlan(c *gin.Context) {
	var req types.SummaryPlanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewValidationError("Invalid request data").WithDetails(err.Error()))
		return
	}
	plan, err := h.service.CreatePlan(c.Request.Context(), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": plan})
}

// UpdatePlan PUT /api/v1/workbench/summaries/plans/:id
func (h *WorkbenchSummaryHandler) UpdatePlan(c *gin.Context) {
	var req types.SummaryPlanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewValidationError("Invalid request data").WithDetails(err.Error()))
		return
	}
	plan, err := h.service.UpdatePlan(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": plan})
}

// DeletePlan DELETE /api/v1/workbench/summaries/plans/:id
func (h *WorkbenchSummaryHandler) DeletePlan(c *gin.Context) {
	if err := h.service.DeletePlan(c.Request.Context(), c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// Preview POST /api/v1/workbench/summaries/preview
func (h *WorkbenchSummaryHandler) Preview(c *gin.Context) {
	var req types.SummaryPreviewRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewValidationError("Invalid request data").WithDetails(err.Error()))
		return
	}
	result, err := h.service.Preview(c.Request.Context(), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}

// ListRuns GET /api/v1/workbench/summaries/runs?limit=
func (h *WorkbenchSummaryHandler) ListRuns(c *gin.Context) {
	limit := 0
	if raw := c.Query("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			limit = parsed
		}
	}
	runs, err := h.service.ListRuns(c.Request.Context(), limit)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"runs": runs}})
}

// GetRun GET /api/v1/workbench/summaries/runs/:id
func (h *WorkbenchSummaryHandler) GetRun(c *gin.Context) {
	run, err := h.service.GetRun(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": run})
}

// RunStream POST /api/v1/workbench/summaries/runs
//
// 同步 SSE：event: progress|delta|done|error + 单行 JSON data。
// 失败发生在开流前时仍返回普通 JSON（沿用工作台 AI 车道的约定）。
func (h *WorkbenchSummaryHandler) RunStream(c *gin.Context) {
	var req types.StartSummaryRunRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewValidationError("Invalid request data").WithDetails(err.Error()))
		return
	}

	started := false
	emit := func(event string, data map[string]any) bool {
		if !started {
			started = true
			c.Header("Content-Type", "text/event-stream")
			c.Header("Cache-Control", "no-cache")
			c.Header("Connection", "keep-alive")
			c.Header("X-Accel-Buffering", "no")
			c.Status(http.StatusOK)
		}
		return writeSummaryEvent(c, event, data)
	}

	run, err := h.service.Run(c.Request.Context(), &req, emit)
	if err != nil {
		if !started {
			h.fail(c, err)
			return
		}
		code := int(apperrors.ErrWorkbenchStreamBroken)
		if appErr, ok := apperrors.IsAppError(err); ok {
			code = int(appErr.Code)
		}
		emit("error", map[string]any{"code": code, "message": err.Error()})
		return
	}
	emit("done", map[string]any{
		"run_id": run.ID,
		"title":  run.Title,
		"status": run.Status,
	})
}

// writeSummaryEvent 写一帧 SSE；返回 false 表示连接已断开。
func writeSummaryEvent(c *gin.Context, event string, data map[string]any) bool {
	payload, err := json.Marshal(data)
	if err != nil {
		return false
	}
	if _, err := c.Writer.WriteString("event: " + event + "\ndata: " + string(payload) + "\n\n"); err != nil {
		return false
	}
	c.Writer.Flush()
	return c.Request.Context().Err() == nil
}

// fail 统一错误出口，与服务层保持同一套 AppError 语义。
func (h *WorkbenchSummaryHandler) fail(c *gin.Context, err error) {
	if _, ok := apperrors.IsAppError(err); ok {
		c.Error(err)
		return
	}
	c.Error(apperrors.NewInternalServerError("Failed to process workbench summary request").
		WithDetails(err.Error()))
}
