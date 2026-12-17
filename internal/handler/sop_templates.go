// sop_templates.go 是流程模板的 HTTP 端点：草稿增删改、发布（白话校验）、
// 副本、发布历史与单条快照。
//
// 关键口径：
//   - 内置模板只读：修改路径是「复制副本」（POST /copy），handler 把只读哨兵映射 400；
//   - 发布校验失败逐条白话返回，前端直接展示，不需要翻译；
//   - 保存草稿时门禁命令由服务端按定义重算，不信任前端/AI 传来的值。
package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/service/sop"
	"github.com/Tencent/WeKnora/internal/types"
)

// sopTemplatePayload 新建/保存草稿的请求体。
//
// ProjectID 用指针区分「未传」与「传空串」：未传保持原归属，空串表示全局模板。
type sopTemplatePayload struct {
	ProjectID      *string              `json:"project_id"`
	Name           *string              `json:"name"`
	Description    *string              `json:"description"`
	MetricCategory *string              `json:"metric_category"`
	Definition     *types.SopDefinition `json:"definition"`
}

// CreateTemplate 新建草稿模板。
func (h *SOPHandler) CreateTemplate(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.templates == nil {
		return
	}
	var req sopTemplatePayload
	if !sopBindJSON(c, &req) {
		return
	}
	in := sop.TemplateInput{}
	if req.ProjectID != nil {
		in.ProjectID = *req.ProjectID
	}
	if req.Name != nil {
		in.Name = *req.Name
	}
	if req.Description != nil {
		in.Description = *req.Description
	}
	if req.MetricCategory != nil {
		in.MetricCategory = *req.MetricCategory
	}
	if req.Definition != nil {
		in.Definition = *req.Definition
	}
	tpl, err := h.templates.Create(c.Request.Context(), tenantID, sopUserID(c), in)
	if err != nil {
		sopFail(c, err, "项目不存在")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": tpl})
}

// ListTemplates 列可用模板（本租户全局 + 指定项目 + 内置）。
func (h *SOPHandler) ListTemplates(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.templates == nil {
		return
	}
	list, err := h.templates.List(c.Request.Context(), tenantID, c.Query("project_id"))
	if err != nil {
		sopFail(c, err, "")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": list})
}

// GetTemplate 模板详情。
func (h *SOPHandler) GetTemplate(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.templates == nil {
		return
	}
	tpl, err := h.templates.Get(c.Request.Context(), tenantID, c.Param("id"))
	if err != nil {
		sopFail(c, err, "模板不存在")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": tpl})
}

// UpdateTemplate 保存草稿（内置 400）。只改定义与元信息，发布态与归属列由服务端独占。
func (h *SOPHandler) UpdateTemplate(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.templates == nil {
		return
	}
	tpl, err := h.templates.Get(c.Request.Context(), tenantID, c.Param("id"))
	if err != nil {
		sopFail(c, err, "模板不存在")
		return
	}
	var req sopTemplatePayload
	if !sopBindJSON(c, &req) {
		return
	}
	if req.Name != nil {
		tpl.Name = *req.Name
	}
	if req.Description != nil {
		tpl.Description = *req.Description
	}
	if req.MetricCategory != nil {
		tpl.MetricCategory = *req.MetricCategory
	}
	if req.Definition != nil {
		tpl.Definition = *req.Definition
	}
	if err := h.templates.Save(c.Request.Context(), tenantID, tpl); err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": tpl})
}

// DeleteTemplate 软删模板（内置 400）。
func (h *SOPHandler) DeleteTemplate(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.templates == nil {
		return
	}
	if err := h.templates.Delete(c.Request.Context(), tenantID, c.Param("id")); err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"deleted": true}})
}

// GetTemplateUsage 模板占用情况：前端在删除前与删除失败后都用它解释原因。
func (h *SOPHandler) GetTemplateUsage(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 {
		return
	}
	if h.templates == nil {
		sopAbort(c, sopClientf("模板服务未就绪"))
		return
	}
	usage, err := h.templates.Usage(c.Request.Context(), tenantID, c.Param("id"))
	if err != nil {
		sopFail(c, err, "模板不存在")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": usage})
}

// ValidateTemplate 发布前校验：可选携带未保存定义（设计器草稿），
// 返回逐条白话错误清单；通过后前端才弹出发布范围选择。
func (h *SOPHandler) ValidateTemplate(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.templates == nil {
		return
	}
	var req struct {
		Definition *types.SopDefinition `json:"definition"`
	}
	if !sopBindJSON(c, &req) {
		return
	}
	errs, err := h.templates.Validate(c.Request.Context(), tenantID, c.Param("id"), req.Definition)
	if err != nil {
		sopFail(c, err, "模板不存在")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    gin.H{"valid": len(errs) == 0, "errors": errs},
	})
}

// PublishTemplate 发布：校验失败返回逐条白话清单（400）。
//
// 请求体可选携带 project_id 切换发布范围：空串=全局模板，非空=指定项目模板，
// 不传则保持模板当前归属。
func (h *SOPHandler) PublishTemplate(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.templates == nil {
		return
	}
	var req struct {
		ProjectID *string `json:"project_id"`
	}
	if !sopBindJSON(c, &req) {
		return
	}
	rev, err := h.templates.PublishInScope(
		c.Request.Context(), tenantID, c.Param("id"), sopUserID(c), req.ProjectID,
	)
	if err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rev})
}

// CopyTemplate 复制出独立草稿（内置模板的唯一修改路径）。
// project_id 非空时副本归该项目，与「新建模板」同一归属口径，避免副本落成全局级。
func (h *SOPHandler) CopyTemplate(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.templates == nil {
		return
	}
	var req struct {
		Name      string `json:"name"`
		ProjectID string `json:"project_id"`
	}
	if !sopBindJSON(c, &req) {
		return
	}
	cp, err := h.templates.Copy(
		c.Request.Context(), tenantID, c.Param("id"), strings.TrimSpace(req.Name), req.ProjectID,
	)
	if err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": cp})
}

// ListTemplateRevisions 发布历史（revision 降序）。
func (h *SOPHandler) ListTemplateRevisions(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.templates == nil {
		return
	}
	list, err := h.templates.ListRevisions(c.Request.Context(), tenantID, c.Param("id"))
	if err != nil {
		sopAbort(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": list})
}

// GetTemplateRevision 单条冻结快照。
func (h *SOPHandler) GetTemplateRevision(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.templates == nil {
		return
	}
	rev, err := h.templates.GetRevision(c.Request.Context(), tenantID, c.Param("id"))
	if err != nil {
		sopFail(c, err, "发布记录不存在")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rev})
}
