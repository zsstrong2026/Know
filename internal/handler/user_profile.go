// 用户画像 HTTP 入口：读取 / 手改 / 确认 / 拒绝 / 遗忘 / 手动刷新 / 摘要。
//
// 与工作台个人资源同口径：owner 只从 ctx 取，路径与 query 里都没有 owner 参数；
// 登录身份缺失一律 401（由服务层 scopeFromCtx 抛 AppError）。
package handler

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/service/profile"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
)

// profileService 是 handler 依赖的最小能力面。
type profileService interface {
	View(ctx context.Context) (*profile.ViewResult, error)
	Summary(ctx context.Context) (*profile.ViewResult, error)
	EditValue(ctx context.Context, id, valueJSON string) error
	Confirm(ctx context.Context, id string) error
	Reject(ctx context.Context, id string) error
	Forget(ctx context.Context, id string) error
	Refresh(ctx context.Context) error
}

// UserProfileHandler 画像 HTTP 入口。
type UserProfileHandler struct {
	svc profileService
}

// NewUserProfileHandler 构造 handler；*profile.Service 满足 profileService。
func NewUserProfileHandler(svc *profile.Service) *UserProfileHandler {
	return &UserProfileHandler{svc: svc}
}

// Get GET /api/v1/profile
func (h *UserProfileHandler) Get(c *gin.Context) {
	res, err := h.svc.View(c.Request.Context())
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

// Summary GET /api/v1/profile/summary
func (h *UserProfileHandler) Summary(c *gin.Context) {
	res, err := h.svc.Summary(c.Request.Context())
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

// EditValue PUT /api/v1/profile/facets/:id
func (h *UserProfileHandler) EditValue(c *gin.Context) {
	var req struct {
		Value string `json:"value"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Value == "" {
		c.Error(apperrors.NewValidationError("value is required"))
		return
	}
	if err := h.svc.EditValue(c.Request.Context(), c.Param("id"), req.Value); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// Confirm POST /api/v1/profile/facets/:id/confirm
func (h *UserProfileHandler) Confirm(c *gin.Context) { h.simple(c, h.svc.Confirm) }

// Reject POST /api/v1/profile/facets/:id/reject
func (h *UserProfileHandler) Reject(c *gin.Context) { h.simple(c, h.svc.Reject) }

// Forget DELETE /api/v1/profile/facets/:id
func (h *UserProfileHandler) Forget(c *gin.Context) { h.simple(c, h.svc.Forget) }

// Refresh POST /api/v1/profile/refresh
func (h *UserProfileHandler) Refresh(c *gin.Context) {
	if err := h.svc.Refresh(c.Request.Context()); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"success": true, "data": gin.H{"queued": true}})
}

func (h *UserProfileHandler) simple(c *gin.Context, fn func(context.Context, string) error) {
	if err := fn(c.Request.Context(), c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func (h *UserProfileHandler) fail(c *gin.Context, err error) {
	if _, ok := apperrors.IsAppError(err); ok {
		c.Error(err)
		return
	}
	c.Error(apperrors.NewInternalServerError("profile request failed").WithDetails(err.Error()))
}
