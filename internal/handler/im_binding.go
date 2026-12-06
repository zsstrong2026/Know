package handler

import (
	"context"
	"net/http"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/im"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// imBindingService is the narrow surface IMBindingHandler needs from
// *im.BindingService. Depending on the interface (not the concrete type)
// keeps the handler unit-testable with a fake and documents exactly which
// BindingService methods the web entry point may call.
type imBindingService interface {
	GenerateCode(ctx context.Context, tenantID uint64, userID string) (string, time.Time, error)
	UnbindByUser(ctx context.Context, tenantID uint64, userID string) (int64, error)
	ListActiveByUser(ctx context.Context, tenantID uint64, userID string) ([]*types.IMUserBinding, error)
}

// IMBindingHandler exposes the web-side IM account binding entry points:
// issuing a one-time binding code and revoking every active binding the
// caller holds in the tenant. Both act only on the caller's own identity,
// so a Viewer floor is sufficient (see routes_im_binding.go).
type IMBindingHandler struct {
	svc imBindingService
}

// NewIMBindingHandler builds a handler over the shared BindingService.
// *im.BindingService satisfies imBindingService.
func NewIMBindingHandler(svc *im.BindingService) *IMBindingHandler {
	return &IMBindingHandler{svc: svc}
}

// GenerateCode issues a fresh one-time binding code for the authenticated
// user and returns it alongside its expiry. The plaintext code is returned
// exactly once; the service persists only its hash.
func (h *IMBindingHandler) GenerateCode(c *gin.Context) {
	tenantID, ok := c.Request.Context().Value(types.TenantIDContextKey).(uint64)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	userID := c.GetString(types.UserIDContextKey.String())
	if userID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	code, expiresAt, err := h.svc.GenerateCode(c.Request.Context(), tenantID, userID)
	if err != nil {
		logger.ErrorWithFields(c.Request.Context(), err, nil)
		c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": code, "expires_at": expiresAt})
}

// List returns the caller's active IM bindings so the web card can render
// "已绑定 <platform>" / "未绑定". Only the caller's own rows are visible;
// id/user_id are omitted because they add nothing for the owner.
func (h *IMBindingHandler) List(c *gin.Context) {
	tenantID, ok := c.Request.Context().Value(types.TenantIDContextKey).(uint64)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	userID := c.GetString(types.UserIDContextKey.String())
	if userID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	bindings, err := h.svc.ListActiveByUser(c.Request.Context(), tenantID, userID)
	if err != nil {
		logger.ErrorWithFields(c.Request.Context(), err, nil)
		c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	out := make([]gin.H, 0, len(bindings))
	for _, b := range bindings {
		out = append(out, gin.H{
			"platform":   b.Platform,
			"im_user_id": b.IMUserID,
			"bound_at":   b.BoundAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"bindings": out})
}

// Unbind revokes every active binding the authenticated user holds in the
// tenant and reports how many were closed.
func (h *IMBindingHandler) Unbind(c *gin.Context) {
	tenantID, ok := c.Request.Context().Value(types.TenantIDContextKey).(uint64)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	userID := c.GetString(types.UserIDContextKey.String())
	if userID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	revoked, err := h.svc.UnbindByUser(c.Request.Context(), tenantID, userID)
	if err != nil {
		logger.ErrorWithFields(c.Request.Context(), err, nil)
		c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"revoked": revoked})
}
