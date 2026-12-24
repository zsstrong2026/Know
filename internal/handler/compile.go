package handler

import (
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

// CompileHandler 是知识编译 P0 的 HTTP 入口。
type CompileHandler struct {
	svc interfaces.CompileService
}

// NewCompileHandler 创建知识编译 Handler。
func NewCompileHandler(svc interfaces.CompileService) *CompileHandler {
	return &CompileHandler{svc: svc}
}

func writeCompileError(c *gin.Context, err error) {
	if err == nil {
		return
	}
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		c.JSON(appErr.HTTPCode, gin.H{"code": appErr.Code, "error": appErr.Message})
		return
	}
	if errors.Is(err, repository.ErrCompileNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "compile resource not found"})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
}

func parseCompileFilter(c *gin.Context) types.CompileInstanceFilter {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	return types.CompileInstanceFilter{
		EntityType:   strings.TrimSpace(c.Query("entity_type")),
		RelationType: strings.TrimSpace(c.Query("relation_type")),
		Status:       strings.TrimSpace(c.Query("status")),
		Query:        strings.TrimSpace(c.Query("query")),
		SourceDocID:  strings.TrimSpace(c.Query("source_doc_id")),
		Page:         page,
		PageSize:     pageSize,
	}
}

// ---- 空间 ----

func (h *CompileHandler) ListSpaces(c *gin.Context) {
	spaces, err := h.svc.ListSpaces(c.Request.Context())
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, types.CompileSpaceListResponse{Spaces: spaces})
}

func (h *CompileHandler) CreateSpace(c *gin.Context) {
	var req types.CreateCompileSpaceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
		return
	}
	space, err := h.svc.CreateSpace(c.Request.Context(), &req)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusCreated, space)
}

func (h *CompileHandler) GetSpace(c *gin.Context) {
	space, err := h.svc.GetSpace(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, space)
}

func (h *CompileHandler) UpdateSpace(c *gin.Context) {
	var req types.UpdateCompileSpaceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
		return
	}
	space, err := h.svc.UpdateSpace(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, space)
}

func (h *CompileHandler) DeleteSpace(c *gin.Context) {
	if err := h.svc.DeleteSpace(c.Request.Context(), c.Param("id")); err != nil {
		writeCompileError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ---- 引用知识 ----

func (h *CompileHandler) ListSources(c *gin.Context) {
	sources, err := h.svc.ListSources(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, types.CompileSourceListResponse{Sources: sources})
}

func (h *CompileHandler) AddSource(c *gin.Context) {
	var req types.AddCompileSourceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
		return
	}
	source, err := h.svc.AddSource(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusCreated, source)
}

func (h *CompileHandler) RemoveSource(c *gin.Context) {
	if err := h.svc.RemoveSource(c.Request.Context(), c.Param("source_id")); err != nil {
		writeCompileError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// SyncSource 按水位扫描来源变更并触发增量构建（P1-B）。
func (h *CompileHandler) SyncSource(c *gin.Context) {
	var req types.SyncCompileSourceRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
		return
	}
	resp, err := h.svc.SyncSource(c.Request.Context(), c.Param("source_id"), &req)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	if resp != nil && resp.Run == nil {
		c.JSON(http.StatusOK, resp)
		return
	}
	c.JSON(http.StatusAccepted, resp)
}

// ---- 任务 ----

func (h *CompileHandler) CreateRun(c *gin.Context) {
	var req types.CreateCompileRunRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
		return
	}
	run, err := h.svc.CreateRun(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusAccepted, run)
}

func (h *CompileHandler) GetRun(c *gin.Context) {
	run, err := h.svc.GetRun(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, run)
}

func (h *CompileHandler) CancelRun(c *gin.Context) {
	if err := h.svc.CancelRun(c.Request.Context(), c.Param("id")); err != nil {
		writeCompileError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ---- 资产 ----

func (h *CompileHandler) ListAssets(c *gin.Context) {
	assets, err := h.svc.ListAssets(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"assets": assets})
}

func (h *CompileHandler) GetAsset(c *gin.Context) {
	detail, err := h.svc.GetAsset(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, detail)
}

func (h *CompileHandler) UpdateAssetDraft(c *gin.Context) {
	var req types.UpdateCompileDraftRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
		return
	}
	asset, err := h.svc.UpdateAssetDraft(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, asset)
}

func (h *CompileHandler) DeleteAsset(c *gin.Context) {
	if err := h.svc.DeleteAsset(c.Request.Context(), c.Param("id")); err != nil {
		writeCompileError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *CompileHandler) PublishAsset(c *gin.Context) {
	var req types.PublishCompileAssetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
		return
	}
	asset, err := h.svc.PublishAsset(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, asset)
}

func (h *CompileHandler) OfflineAsset(c *gin.Context) {
	asset, err := h.svc.OfflineAsset(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, asset)
}

func (h *CompileHandler) ListRevisions(c *gin.Context) {
	revisions, err := h.svc.ListRevisions(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"revisions": revisions})
}

func (h *CompileHandler) RevertAsset(c *gin.Context) {
	var req types.RevertCompileAssetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
		return
	}
	asset, err := h.svc.RevertAsset(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, asset)
}

func (h *CompileHandler) ExportAsset(c *gin.Context) {
	format := strings.TrimSpace(c.DefaultQuery("format", "zip"))
	result, err := h.svc.ExportAsset(c.Request.Context(), c.Param("id"), format)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, result.Filename))
	c.Data(http.StatusOK, result.ContentType, result.Data)
}

// ---- 资产查询与轻量 Skill（P1-A） ----

func (h *CompileHandler) QueryAsset(c *gin.Context) {
	var req types.CompileQueryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
		return
	}
	ctx := types.WithCompileUsageMeta(c.Request.Context(), types.CompileUsageMeta{
		Source: types.CompileUsageSourceREST, ToolName: "query_asset",
	})
	resp, err := h.svc.QueryAsset(ctx, c.Param("id"), &req)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

// GetCompileMetrics 返回空间级 / 租户级编译消费效果指标（P4-C）。
func (h *CompileHandler) GetCompileMetrics(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	resp, err := h.svc.GetCompileMetrics(c.Request.Context(), types.CompileMetricsQuery{
		SpaceID:   strings.TrimSpace(c.Query("space_id")),
		AssetKind: strings.TrimSpace(c.Query("asset_kind")),
		Source:    strings.TrimSpace(c.Query("source")),
		Days:      days,
	})
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

func (h *CompileHandler) ListSkills(c *gin.Context) {
	skills, err := h.svc.ListSkills(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, types.CompileSkillListResponse{Skills: skills})
}

func (h *CompileHandler) GenerateSkill(c *gin.Context) {
	var req types.GenerateCompileSkillRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
		return
	}
	skill, err := h.svc.GenerateSkill(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusCreated, skill)
}

func (h *CompileHandler) DownloadSkill(c *gin.Context) {
	result, err := h.svc.DownloadSkill(c.Request.Context(), c.Param("skill_id"))
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, result.Filename))
	c.Data(http.StatusOK, result.ContentType, result.Data)
}

// ---- 实例 ----

func (h *CompileHandler) ListEntities(c *gin.Context) {
	resp, err := h.svc.ListEntities(c.Request.Context(), c.Param("id"), parseCompileFilter(c))
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

func (h *CompileHandler) ListRelations(c *gin.Context) {
	resp, err := h.svc.ListRelations(c.Request.Context(), c.Param("id"), parseCompileFilter(c))
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

func (h *CompileHandler) UpdateEntityDraft(c *gin.Context) {
	var req types.UpdateCompileDraftRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
		return
	}
	entity, err := h.svc.UpdateEntityDraft(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, entity)
}

func (h *CompileHandler) UpdateRelationDraft(c *gin.Context) {
	var req types.UpdateCompileDraftRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
		return
	}
	relation, err := h.svc.UpdateRelationDraft(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, relation)
}

func (h *CompileHandler) ReviewInstances(c *gin.Context) {
	var req types.ReviewCompileInstancesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
		return
	}
	count, err := h.svc.ReviewInstances(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"reviewed": count})
}

// GetAssetGraph 返回资产工作区图谱（节点、边与属性），供图谱探索视图使用（P1-C）。
func (h *CompileHandler) GetAssetGraph(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "200"))
	resp, err := h.svc.GetAssetGraph(c.Request.Context(), c.Param("id"), types.CompileGraphQuery{
		Status: strings.TrimSpace(c.Query("status")),
		Limit:  limit,
	})
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

// MergeEntities 把两条同类型实体合并为一条（P1-B）。
func (h *CompileHandler) MergeEntities(c *gin.Context) {
	var req types.MergeCompileEntitiesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
		return
	}
	resp, err := h.svc.MergeEntities(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

// SplitEntity 从原实体拆分出新实体并迁移指定关系（P1-B）。
func (h *CompileHandler) SplitEntity(c *gin.Context) {
	var req types.SplitCompileEntityRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
		return
	}
	resp, err := h.svc.SplitEntity(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusCreated, resp)
}

// ---- 质量报告与行业模板（P2-A） ----

// GetQualityReport 返回单个资产的质量指标与低质量实例清单。
func (h *CompileHandler) GetQualityReport(c *gin.Context) {
	threshold, _ := strconv.ParseFloat(c.DefaultQuery("low_confidence_threshold", "0.85"), 64)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	report, err := h.svc.GetQualityReport(c.Request.Context(), c.Param("id"), types.CompileQualityReportQuery{
		LowConfidenceThreshold: threshold,
		Limit:                  limit,
	})
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, report)
}

// ListTemplates 返回内置行业模板（含预置 Schema 与推荐编译目标）。
func (h *CompileHandler) ListTemplates(c *gin.Context) {
	templates, err := h.svc.ListTemplates(c.Request.Context())
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, types.CompileTemplateListResponse{Templates: templates})
}

// ListOfficialSkills 返回知识编译内置官方 Skill（编译模板 + 行业模板）。
func (h *CompileHandler) ListOfficialSkills(c *gin.Context) {
	skills, err := h.svc.ListOfficialSkills(c.Request.Context())
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, types.CompileOfficialSkillListResponse{Skills: skills})
}

// CreateSpaceFromTemplate 按行业模板一键创建空间并生成初始 Schema 草稿。
func (h *CompileHandler) CreateSpaceFromTemplate(c *gin.Context) {
	var req types.CreateCompileSpaceFromTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
		return
	}
	req.TemplateID = c.Param("template_id")
	resp, err := h.svc.CreateSpaceFromTemplate(c.Request.Context(), &req)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusCreated, resp)
}

// ---- 组织共享与 Skill 自动安装（P2-B） ----

// ListSpaceShares 列出编译空间的组织共享配置。
func (h *CompileHandler) ListSpaceShares(c *gin.Context) {
	shares, err := h.svc.ListSpaceShares(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, types.CompileSpaceShareListResponse{Shares: shares})
}

// ShareSpace 把编译空间共享到组织（只读查看已发布资产）。
func (h *CompileHandler) ShareSpace(c *gin.Context) {
	var req types.ShareCompileSpaceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
		return
	}
	share, err := h.svc.ShareSpace(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusCreated, types.CompileSpaceShareResponse{Share: share})
}

// RemoveSpaceShare 取消编译空间到组织的共享。
func (h *CompileHandler) RemoveSpaceShare(c *gin.Context) {
	if err := h.svc.RemoveSpaceShare(c.Request.Context(), c.Param("id"), c.Param("share_id")); err != nil {
		writeCompileError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// InstallSkill 把编译轻量 Skill 安装到沙箱配置，复用现有技能镜像安装链路。
func (h *CompileHandler) InstallSkill(c *gin.Context) {
	var req types.InstallCompileSkillRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
		return
	}
	resp, err := h.svc.InstallSkill(c.Request.Context(), c.Param("skill_id"), &req)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusAccepted, resp)
}

// SyncAssetNeo4j 把已发布的编译图谱实例同步到 Neo4j，供 GraphRAG 检索（P2-C）。
func (h *CompileHandler) SyncAssetNeo4j(c *gin.Context) {
	resp, err := h.svc.SyncAssetToNeo4j(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

// ---- P3 收尾：引用入口、文件解析、证据查看与 Skill 状态 ----

// ListPublishedAssets 返回全局可见的已发布编译资产（带空间名），供引用抽屉使用。
func (h *CompileHandler) ListPublishedAssets(c *gin.Context) {
	assets, err := h.svc.ListPublishedAssetInfos(c.Request.Context(), strings.TrimSpace(c.Query("kind")))
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, types.CompilePublishedAssetListResponse{Assets: assets})
}

// ParseFiles 解析上传的提示词 / Schema 辅助文件（最多 5 个，单个 ≤ 20MB）。
func (h *CompileHandler) ParseFiles(c *gin.Context) {
	const maxBody = 5*20<<20 + 1<<20
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBody)
	if err := c.Request.ParseMultipartForm(32 << 20); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid multipart form: " + err.Error()})
		return
	}
	form := c.Request.MultipartForm
	if form == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "files is required"})
		return
	}
	headers := append([]*multipart.FileHeader{}, form.File["files"]...)
	headers = append(headers, form.File["file"]...)
	if len(headers) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "files is required"})
		return
	}
	files := make([]*types.CompileUploadFile, 0, len(headers))
	for _, header := range headers {
		if header == nil {
			continue
		}
		file, err := header.Open()
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "failed to read uploaded file"})
			return
		}
		data, readErr := io.ReadAll(io.LimitReader(file, 20<<20+1))
		_ = file.Close()
		if readErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "failed to read uploaded file"})
			return
		}
		files = append(files, &types.CompileUploadFile{Name: header.Filename, Content: data})
	}
	resp, err := h.svc.ParseCompileFiles(c.Request.Context(), files)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

// GetInstanceEvidence 返回实例的来源证据与冲突候选。
func (h *CompileHandler) GetInstanceEvidence(c *gin.Context) {
	resp, err := h.svc.GetInstanceEvidence(
		c.Request.Context(), c.Param("id"), c.Param("kind"), c.Param("instance_id"),
	)
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

// GetSkillStatus 返回编译 Skill 在各沙箱配置的安装状态。
func (h *CompileHandler) GetSkillStatus(c *gin.Context) {
	resp, err := h.svc.GetSkillStatus(c.Request.Context(), c.Param("skill_id"))
	if err != nil {
		writeCompileError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}
