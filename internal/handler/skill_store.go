package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
)

// SearchStore godoc
// @Summary      Search the SkillHub store
// @Description  Proxies SkillHub.cn skill listings so the console can browse the store without cross-origin requests.
// @Tags         Skills
// @Produce      json
// @Param        keyword    query  string  false  "Search text"
// @Param        category   query  string  false  "Category key"
// @Param        sort_by    query  string  false  "stars|downloads|updated_at|trending"
// @Param        order      query  string  false  "asc|desc"
// @Param        page       query  int     false  "Page number"
// @Param        page_size  query  int     false  "Page size (max 50)"
// @Success      200  {object}  handler.DataResponse{data=service.SkillStorePage}
// @Failure      503  {object}  apperrors.AppError  "Skill store is unavailable"
// @Security     Bearer
// @Security     ApiKeyAuth
// @Router       /skills/store/skills [get]
func (h *SkillHandler) SearchStore(c *gin.Context) {
	if h.catalog == nil {
		_ = c.Error(apperrors.NewServiceUnavailableError("skill store is not configured"))
		return
	}
	page, err := h.catalog.SearchSkillHubStore(c.Request.Context(), service.SkillStoreQuery{
		Keyword:  c.Query("keyword"),
		Category: c.Query("category"),
		SortBy:   c.Query("sort_by"),
		Order:    c.Query("order"),
		Page:     skillStoreQueryInt(c.Query("page"), 1),
		PageSize: skillStoreQueryInt(c.Query("page_size"), 20),
	})
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": page})
}

// ListStoreCategories godoc
// @Summary      List SkillHub store categories
// @Description  Proxies the SkillHub.cn category list for the store filter.
// @Tags         Skills
// @Produce      json
// @Success      200  {object}  handler.DataResponse{data=[]service.SkillStoreCategory}
// @Failure      503  {object}  apperrors.AppError  "Skill store is unavailable"
// @Security     Bearer
// @Security     ApiKeyAuth
// @Router       /skills/store/categories [get]
func (h *SkillHandler) ListStoreCategories(c *gin.Context) {
	if h.catalog == nil {
		_ = c.Error(apperrors.NewServiceUnavailableError("skill store is not configured"))
		return
	}
	categories, err := h.catalog.ListSkillHubStoreCategories(c.Request.Context())
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": categories})
}

type skillStoreRegisterRequest struct {
	Slug string `json:"slug" validate:"required"`
	// Namespace is the publisher handle from the listing; it disambiguates
	// skills that share a slug across publishers.
	Namespace string `json:"namespace"`
	// Overwrite allows replacing a catalog skill with the same parsed name.
	Overwrite bool `json:"overwrite"`
}

// RegisterStoreSkill godoc
// @Summary      Download a store skill into the workspace catalog
// @Description  Fetches the store item's zip through the SSRF-safe skill source pipeline and records it in the catalog without installing it yet.
// @Tags         Skills
// @Accept       json
// @Produce      json
// @Success      201  {object}  map[string]interface{}
// @Router       /skills/store/register [post]
func (h *SkillHandler) RegisterStoreSkill(c *gin.Context) {
	if h.catalog == nil {
		_ = c.Error(apperrors.NewInternalServerError("skill catalog is not configured"))
		return
	}
	limitJSONBody(c, skillSourceJSONMaxBytes)
	var req skillStoreRegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		if isRequestBodyTooLarge(err) {
			_ = c.Error(skillJSONRequestTooLargeError())
			return
		}
		_ = c.Error(apperrors.NewBadRequestError("invalid skill store request"))
		return
	}
	if strings.TrimSpace(req.Slug) == "" {
		_ = c.Error(apperrors.NewBadRequestError("slug is required"))
		return
	}
	cat, err := h.catalog.RegisterCatalogFromSkillHub(
		c.Request.Context(), sandboxConfigTenantID(c), req.Slug, req.Namespace, req.Overwrite,
	)
	if err != nil {
		respondSkillServiceError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": catalogIDResponse(cat)})
}

func skillStoreQueryInt(raw string, fallback int) int {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || v < 1 {
		return fallback
	}
	return v
}
