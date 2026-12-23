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

		// 引用知识
		compileRead.GET("/spaces/:id/sources", g.Viewer(), h.ListSources)
		compile.POST("/spaces/:id/sources", g.Contributor(), h.AddSource)
		compile.DELETE("/sources/:source_id", g.Contributor(), h.RemoveSource)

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

		// 实例
		compileRead.GET("/assets/:id/entities", g.Viewer(), h.ListEntities)
		compileRead.GET("/assets/:id/relations", g.Viewer(), h.ListRelations)
		compile.PATCH("/entities/:id", g.Contributor(), h.UpdateEntityDraft)
		compile.PATCH("/relations/:id", g.Contributor(), h.UpdateRelationDraft)
		compile.POST("/assets/:id/review", g.Contributor(), h.ReviewInstances)
	}
}
