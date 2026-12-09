package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/service/workbench"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

// WorkbenchItemCandidateHandler 归档识别候选池的 HTTP 入口。
//
// 候选是「归档后识别、尚未确认」的事项；确认写入仍走前端 BlockSuite 事务，
// 这里只负责候选的存取与状态回写。
type WorkbenchItemCandidateHandler struct {
	service *workbench.Service
}

// NewWorkbenchItemCandidateHandler 构造 handler。
func NewWorkbenchItemCandidateHandler(service *workbench.Service) *WorkbenchItemCandidateHandler {
	return &WorkbenchItemCandidateHandler{service: service}
}

// Save POST /api/v1/workbench/item-candidates
// 归档后把识别结果写入候选池；按来源 + 指纹幂等。
func (h *WorkbenchItemCandidateHandler) Save(c *gin.Context) {
	var req types.WorkbenchItemCandidateSaveRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewValidationError("Invalid request data").WithDetails(err.Error()))
		return
	}
	result, err := h.service.SaveItemCandidates(c.Request.Context(), &req)
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}

// List GET /api/v1/workbench/item-candidates?status=pending
func (h *WorkbenchItemCandidateHandler) List(c *gin.Context) {
	rows, err := h.service.ListItemCandidates(c.Request.Context(), c.Query("status"))
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": rows}})
}

// Count GET /api/v1/workbench/item-candidates/count
// 角标专用：只返回待确认数量。
func (h *WorkbenchItemCandidateHandler) Count(c *gin.Context) {
	count, err := h.service.CountItemCandidates(c.Request.Context())
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"pending": count}})
}

// Consume POST /api/v1/workbench/item-candidates/consume
// 前端确认写入事项表后回写状态；只有 pending 行会被更新。
func (h *WorkbenchItemCandidateHandler) Consume(c *gin.Context) {
	var req types.WorkbenchItemCandidateConsumeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewValidationError("Invalid request data").WithDetails(err.Error()))
		return
	}
	consumed, err := h.service.ConsumeItemCandidates(c.Request.Context(), req.Items)
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"consumed": consumed}})
}

// Dismiss POST /api/v1/workbench/item-candidates/dismiss
func (h *WorkbenchItemCandidateHandler) Dismiss(c *gin.Context) {
	var req types.WorkbenchItemCandidateIDsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewValidationError("Invalid request data").WithDetails(err.Error()))
		return
	}
	dismissed, err := h.service.DismissItemCandidates(c.Request.Context(), req.IDs)
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"dismissed": dismissed}})
}

// Reopen POST /api/v1/workbench/item-candidates/reopen
// 撤销确认：consumed → pending，配合前端删除刚写入的行。
func (h *WorkbenchItemCandidateHandler) Reopen(c *gin.Context) {
	var req types.WorkbenchItemCandidateIDsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewValidationError("Invalid request data").WithDetails(err.Error()))
		return
	}
	reopened, err := h.service.ReopenItemCandidates(c.Request.Context(), req.IDs)
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"reopened": reopened}})
}
