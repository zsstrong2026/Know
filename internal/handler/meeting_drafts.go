package handler

import (
	stderrors "errors"
	"net/http"

	"github.com/gin-gonic/gin"

	apprepo "github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

// GenerateItemDrafts POST /api/v1/meetings/:id/item-drafts
// 把讨论结果整理为结构化事项草稿（同步调用主持模型，请求可能持续数十秒）。
func (h *MeetingHandler) GenerateItemDrafts(c *gin.Context) {
	ctx := c.Request.Context()
	tenantID, _ := types.TenantIDFromContext(ctx)
	userID, _ := types.UserIDFromContext(ctx)
	drafts, err := h.meetingService.GenerateItemDrafts(ctx, tenantID, c.Param("id"), userID)
	if err != nil {
		h.writeItemDraftError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": drafts})
}

// ListItemDrafts GET /api/v1/meetings/:id/item-drafts
func (h *MeetingHandler) ListItemDrafts(c *gin.Context) {
	ctx := c.Request.Context()
	tenantID, _ := types.TenantIDFromContext(ctx)
	drafts, err := h.meetingService.ListItemDrafts(ctx, tenantID, c.Param("id"))
	if err != nil {
		h.writeItemDraftError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": drafts})
}

// UpdateItemDraft PATCH /api/v1/meetings/:id/item-drafts/:did
func (h *MeetingHandler) UpdateItemDraft(c *gin.Context) {
	ctx := c.Request.Context()
	tenantID, _ := types.TenantIDFromContext(ctx)
	var req types.MeetingItemDraftUpdate
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	d, err := h.meetingService.UpdateItemDraft(ctx, tenantID, c.Param("id"), c.Param("did"), req)
	if err != nil {
		h.writeItemDraftError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": d})
}

// SyncItemDrafts POST /api/v1/meetings/:id/item-drafts/sync
func (h *MeetingHandler) SyncItemDrafts(c *gin.Context) {
	ctx := c.Request.Context()
	tenantID, _ := types.TenantIDFromContext(ctx)
	userID, _ := types.UserIDFromContext(ctx)
	var req types.MeetingItemSyncInput
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	result, err := h.meetingService.SyncItemDrafts(ctx, tenantID, c.Param("id"), userID, req)
	if err != nil {
		h.writeItemDraftError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}

// writeItemDraftError 把草稿链路的业务错误翻译成 HTTP 状态码。
func (h *MeetingHandler) writeItemDraftError(c *gin.Context, err error) {
	switch {
	case stderrors.Is(err, apprepo.ErrMeetingRoomNotFound), stderrors.Is(err, apprepo.ErrMeetingItemDraftNotFound):
		c.Error(errors.NewNotFoundError("item draft not found"))
	case stderrors.Is(err, service.ErrNoDiscussionMessages),
		stderrors.Is(err, service.ErrItemDraftParse),
		stderrors.Is(err, service.ErrItemDraftEmpty),
		stderrors.Is(err, service.ErrItemDraftNotEditable),
		stderrors.Is(err, service.ErrItemSyncNoDrafts),
		stderrors.Is(err, service.ErrItemSyncNoProject),
		stderrors.Is(err, service.ErrItemSyncInvalidMode),
		stderrors.Is(err, service.ErrItemBackfillNoSource):
		c.Error(errors.NewBadRequestError(err.Error()))
	case stderrors.Is(err, service.ErrItemDraftUnavailable):
		c.Error(errors.NewInternalServerError(err.Error()))
	default:
		c.Error(errors.NewBadRequestError(err.Error()))
	}
}
