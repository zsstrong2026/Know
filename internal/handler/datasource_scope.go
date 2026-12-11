package handler

import (
	"net/http"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler/dto"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// DataSourceScopeHandler 提供「AI 范围解析」接口：把主题与站点白名单解析成
// 具体检索范围（查询变体 + 排除域名）。该接口不落库、不抓网页，只调用工作区默认模型。
type DataSourceScopeHandler struct {
	scope *service.TopicScopeService
}

// NewDataSourceScopeHandler creates the topic scope handler.
func NewDataSourceScopeHandler(scope *service.TopicScopeService) *DataSourceScopeHandler {
	return &DataSourceScopeHandler{scope: scope}
}

// ParseTopicScope 解析检索范围。解析失败返回 400 与可直接展示的原因，
// 前端据此降级为「主题 + 站点」直接保存。
func (h *DataSourceScopeHandler) ParseTopicScope(c *gin.Context) {
	ctx := c.Request.Context()
	if c.GetUint64(types.TenantIDContextKey.String()) == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized: workspace context missing"})
		return
	}
	var req dto.ParseTopicScopeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	if h.scope == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "范围解析服务不可用"})
		return
	}
	scope, err := h.scope.Parse(ctx, service.TopicScopeInput{
		Topics:             req.Topics,
		SiteDomains:        req.SiteDomains,
		ProviderID:         req.ProviderID,
		MaxResultsPerTopic: req.MaxResultsPerTopic,
		Language:           req.Language,
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, dto.ParseTopicScopeResponse{AIScope: scope})
}
