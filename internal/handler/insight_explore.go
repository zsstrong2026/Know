package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

// ExploreOverview GET /api/v1/workbench/insights/explore/overview
func (h *WorkbenchInsightHandler) ExploreOverview(c *gin.Context) {
	overview, err := h.service.ListExploreOverview(c.Request.Context())
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": overview})
}

// CreateExploreDirection POST /api/v1/workbench/insights/explore/directions
func (h *WorkbenchInsightHandler) CreateExploreDirection(c *gin.Context) {
	var req types.InsightExploreDirectionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewValidationError("Invalid request data").WithDetails(err.Error()))
		return
	}
	dir, err := h.service.CreateExploreDirection(c.Request.Context(), req)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": dir})
}

// UpdateExploreDirection PUT /api/v1/workbench/insights/explore/directions/:id
func (h *WorkbenchInsightHandler) UpdateExploreDirection(c *gin.Context) {
	var req types.InsightExploreDirectionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewValidationError("Invalid request data").WithDetails(err.Error()))
		return
	}
	dir, err := h.service.UpdateExploreDirection(c.Request.Context(), c.Param("id"), req)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": dir})
}

// DeleteExploreDirection DELETE /api/v1/workbench/insights/explore/directions/:id
func (h *WorkbenchInsightHandler) DeleteExploreDirection(c *gin.Context) {
	if err := h.service.DeleteExploreDirection(c.Request.Context(), c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// RestoreBuiltinExploreDirections POST /api/v1/workbench/insights/explore/directions/restore-builtin
func (h *WorkbenchInsightHandler) RestoreBuiltinExploreDirections(c *gin.Context) {
	overview, err := h.service.RestoreBuiltinExploreDirections(c.Request.Context())
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": overview})
}

// ListExploreResults GET /api/v1/workbench/insights/explore/directions/:id/results
func (h *WorkbenchInsightHandler) ListExploreResults(c *gin.Context) {
	items, err := h.service.ListExploreResults(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

// GenerateExplore POST /api/v1/workbench/insights/explore/directions/:id/generate
func (h *WorkbenchInsightHandler) GenerateExplore(c *gin.Context) {
	var req types.InsightExploreGenerateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		// 允许空 body：默认不联网
		req = types.InsightExploreGenerateRequest{}
	}
	result, err := h.service.GenerateExplore(c.Request.Context(), c.Param("id"), req.Web)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"success": true, "data": result})
}

// GetExploreResult GET /api/v1/workbench/insights/explore/results/:id
func (h *WorkbenchInsightHandler) GetExploreResult(c *gin.Context) {
	result, err := h.service.GetExploreResult(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}

// CancelExploreResult POST /api/v1/workbench/insights/explore/results/:id/cancel
func (h *WorkbenchInsightHandler) CancelExploreResult(c *gin.Context) {
	if err := h.service.CancelExploreResult(c.Request.Context(), c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// DeleteExploreResult DELETE /api/v1/workbench/insights/explore/results/:id
func (h *WorkbenchInsightHandler) DeleteExploreResult(c *gin.Context) {
	if err := h.service.DeleteExploreResult(c.Request.Context(), c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// SuggestExploreDirections POST /api/v1/workbench/insights/explore/suggest
func (h *WorkbenchInsightHandler) SuggestExploreDirections(c *gin.Context) {
	var req types.InsightExploreSuggestRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewValidationError("Invalid request data").WithDetails(err.Error()))
		return
	}
	result, err := h.service.SuggestExploreDirections(c.Request.Context(), req.Scope)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}
