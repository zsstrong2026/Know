package handler

import (
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

// ResolveLinks POST /api/v1/workbench/links/resolve
//
// 显式双链目标批量解析：返回目标条目标题/存在性与标题锚点当前文本。
// 挂在 WorkbenchItemHandler 上而不是新建 handler：与标签端点同一取舍，
// 复用同一个服务与鉴权口径（tenant_id + owner_id，越权即 exists=false）。
func (h *WorkbenchItemHandler) ResolveLinks(c *gin.Context) {
	var req types.ResolveWorkbenchLinksRequest
	if err := c.ShouldBindJSON(&req); err != nil && err != io.EOF {
		c.Error(apperrors.NewValidationError("Invalid request data").WithDetails(err.Error()))
		return
	}
	result, err := h.service.ResolveLinks(c.Request.Context(), req)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}
