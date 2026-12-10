package router

import (
	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
)

// RegisterWorkbenchTodoRoutes 注册 IM 待办的候选 / 镜像 / 变更端点。
//
// 与工作台其它个人资源同一口径（owner 只从 ctx 取，路径里没有 owner 参数），
// 因此 Viewer 即可。这组端点挂在 /api/v1 上（而不是 RegisterWorkbenchRoutes
// 内部的 /workbench 组），所以 API Key 拦截要在这里自己挂一次，行为与其它
// 工作台端点一致：任何有效 key 一律 403，而不是落到「未声明路由」的含糊提示。
//
// h 为 nil 时不注册任何端点：该 handler 依赖待办仓储，未装配的部署（工作台
// 总开关关闭、或 IM 待办未接线）不该暴露一半可用的接口。
func RegisterWorkbenchTodoRoutes(r *gin.RouterGroup, h *handler.WorkbenchTodoHandler, g *rbacGuards) {
	if h == nil || g == nil {
		return
	}
	grp := r.Group("/workbench/todo", middleware.DenyAPIKeyPrincipal())
	{
		grp.GET("/candidates", g.Viewer(), h.ListCandidates)
		grp.POST("/candidates/:id/consume", g.Viewer(), h.ConsumeCandidate)
		grp.POST("/candidates/:id/dismiss", g.Viewer(), h.DismissCandidate)
		grp.GET("/mirror", g.Viewer(), h.ListMirrors)
		grp.POST("/mirror", g.Viewer(), h.SyncMirror)
		grp.GET("/updates/all", g.Viewer(), h.ListAllUpdates)
		grp.GET("/updates", g.Viewer(), h.ListUpdates)
		grp.POST("/updates/:id/applied", g.Viewer(), h.MarkUpdateApplied)
		grp.GET("/pushes", g.Viewer(), h.ListPushes)
		grp.GET("/runs", g.Viewer(), h.ListMyRuns)
	}
}
