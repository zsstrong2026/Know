package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/types"
)

// ListConnectionCredentials 列当前租户的连接凭据（脱敏）。
func (h *SOPHandler) ListConnectionCredentials(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.connCreds == nil {
		sopAbort(c, sopClientf("连接凭据服务未就绪"))
		return
	}
	list, err := h.connCreds.ListMasked(c.Request.Context(), tenantID)
	if err != nil {
		sopFail(c, err, "")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": list})
}

type sopConnectionCredentialPayload struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	HeaderName string `json:"header_name"`
	Username   string `json:"username"`
	BaseURL    string `json:"base_url"`
	Secret     string `json:"secret"`
}

// CreateConnectionCredential 新建连接凭据（密钥必填）。
func (h *SOPHandler) CreateConnectionCredential(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.connCreds == nil {
		sopAbort(c, sopClientf("连接凭据服务未就绪"))
		return
	}
	var req sopConnectionCredentialPayload
	if !sopBindJSON(c, &req) {
		return
	}
	view, err := h.connCreds.Create(c.Request.Context(), tenantID, &types.SopConnectionCredential{
		Name: req.Name, Kind: req.Kind, HeaderName: req.HeaderName,
		Username: req.Username, BaseURL: req.BaseURL, Secret: req.Secret,
	})
	if err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": view})
}

// UpdateConnectionCredential 更新连接凭据（secret 留空沿用旧密钥）。
func (h *SOPHandler) UpdateConnectionCredential(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.connCreds == nil {
		sopAbort(c, sopClientf("连接凭据服务未就绪"))
		return
	}
	var req sopConnectionCredentialPayload
	if !sopBindJSON(c, &req) {
		return
	}
	view, err := h.connCreds.Update(c.Request.Context(), tenantID, strings.TrimSpace(c.Param("id")),
		&types.SopConnectionCredential{
			Name: req.Name, Kind: req.Kind, HeaderName: req.HeaderName,
			Username: req.Username, BaseURL: req.BaseURL, Secret: req.Secret,
		})
	if err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": view})
}

// DeleteConnectionCredential 删除连接凭据。
func (h *SOPHandler) DeleteConnectionCredential(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.connCreds == nil {
		sopAbort(c, sopClientf("连接凭据服务未就绪"))
		return
	}
	if err := h.connCreds.Delete(c.Request.Context(), tenantID, strings.TrimSpace(c.Param("id"))); err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"deleted": true}})
}
