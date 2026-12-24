package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

// RegisterCompileRoutes 注册知识编译 P0 路由。
// 读接口 Viewer+ / retrieve，写接口 Contributor+ / ingest；空间更新与删除要求 Owner+。
func RegisterCompileRoutes(r *gin.RouterGroup, h *handler.CompileHandler, g *rbacGuards) {
	compile := g.apiKeyGroup(r.Group("/compile"), apiKeyIngest(apiKeyFullAccess()))
	compileRead := compile.With(apiKeyRetrieve(apiKeyFullAccess()))
	{
		// 空间
		compileRead.GET("/spaces", g.Viewer(), h.ListSpaces)
		compile.POST("/spaces", g.Contributor(), h.CreateSpace)
		compileRead.GET("/spaces/:id", g.Viewer(), h.GetSpace)
		compile.PATCH("/spaces/:id", g.Owner(), h.UpdateSpace)
		compile.DELETE("/spaces/:id", g.Owner(), h.DeleteSpace)

		// 组织共享（P2-B）：共享配置仅空间所属工作区 Owner 可管理
		compileRead.GET("/spaces/:id/shares", g.Viewer(), h.ListSpaceShares)
		compile.POST("/spaces/:id/shares", g.Owner(), h.ShareSpace)
		compile.DELETE("/spaces/:id/shares/:share_id", g.Owner(), h.RemoveSpaceShare)

		// 行业模板（P2-A）
		compileRead.GET("/templates", g.Viewer(), h.ListTemplates)
		compile.POST("/templates/:template_id/spaces", g.Contributor(), h.CreateSpaceFromTemplate)
		// 官方 Skill（编译模板 + 行业模板）
		compileRead.GET("/official-skills", g.Viewer(), h.ListOfficialSkills)

		// 全局已发布资产引用与辅助文件解析（P3）
		compileRead.GET("/published-assets", g.Viewer(), h.ListPublishedAssets)
		compile.POST("/files/parse", g.Contributor(), h.ParseFiles)
		// 编译消费效果指标（P4-C）
		compileRead.GET("/metrics", g.Viewer(), h.GetCompileMetrics)

		// 引用知识
		compileRead.GET("/spaces/:id/sources", g.Viewer(), h.ListSources)
		compile.POST("/spaces/:id/sources", g.Contributor(), h.AddSource)
		compile.DELETE("/sources/:source_id", g.Contributor(), h.RemoveSource)
		compile.POST("/sources/:source_id/sync", g.Contributor(), h.SyncSource)

		// 任务
		compile.POST("/spaces/:id/runs", g.Contributor(), h.CreateRun)
		compileRead.GET("/runs/:id", g.Viewer(), h.GetRun)
		compile.POST("/runs/:id/cancel", g.Contributor(), h.CancelRun)

		// 资产
		compileRead.GET("/spaces/:id/assets", g.Viewer(), h.ListAssets)
		compileRead.GET("/assets/:id", g.Viewer(), h.GetAsset)
		compile.PATCH("/assets/:id", g.Contributor(), h.UpdateAssetDraft)
		compile.DELETE("/assets/:id", g.Contributor(), h.DeleteAsset)
		compile.POST("/assets/:id/publish", g.Contributor(), h.PublishAsset)
		compile.POST("/assets/:id/offline", g.Contributor(), h.OfflineAsset)
		compileRead.GET("/assets/:id/revisions", g.Viewer(), h.ListRevisions)
		compile.POST("/assets/:id/revert", g.Contributor(), h.RevertAsset)
		compileRead.GET("/assets/:id/export", g.Viewer(), h.ExportAsset)
		compileRead.POST("/assets/:id/query", g.Viewer(), h.QueryAsset)
		compileRead.GET("/assets/:id/quality-report", g.Viewer(), h.GetQualityReport)
		compile.POST("/assets/:id/sync-neo4j", g.Contributor(), h.SyncAssetNeo4j)

		// 轻量 Skill 指令包
		compileRead.GET("/spaces/:id/skills", g.Viewer(), h.ListSkills)
		compile.POST("/spaces/:id/skills", g.Contributor(), h.GenerateSkill)
		compileRead.GET("/skills/:skill_id/download", g.Viewer(), h.DownloadSkill)
		compileRead.GET("/skills/:skill_id/status", g.Viewer(), h.GetSkillStatus)
		compile.POST("/skills/:skill_id/install", g.Admin(), h.InstallSkill)

		// 实例
		compileRead.GET("/assets/:id/entities", g.Viewer(), h.ListEntities)
		compileRead.GET("/assets/:id/relations", g.Viewer(), h.ListRelations)
		compileRead.GET("/assets/:id/graph", g.Viewer(), h.GetAssetGraph)
		compileRead.GET("/assets/:id/instances/:kind/:instance_id/evidence", g.Viewer(), h.GetInstanceEvidence)
		compile.PATCH("/entities/:id", g.Contributor(), h.UpdateEntityDraft)
		compile.PATCH("/relations/:id", g.Contributor(), h.UpdateRelationDraft)
		compile.POST("/assets/:id/review", g.Contributor(), h.ReviewInstances)
		compile.POST("/assets/:id/merge", g.Contributor(), h.MergeEntities)
		compile.POST("/assets/:id/split", g.Contributor(), h.SplitEntity)
	}
}
