package router

import (
	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
)

// RegisterUserProfileRoutes 注册用户画像端点。
//
// 与工作台个人资源同口径：owner 只从 ctx 取，Viewer 即可；API Key 一律 403。
// h 为 nil 时不注册（画像未装配的部署不暴露半可用接口）。
func RegisterUserProfileRoutes(r *gin.RouterGroup, h *handler.UserProfileHandler, g *rbacGuards) {
	if h == nil || g == nil {
		return
	}
	grp := r.Group("/profile", middleware.DenyAPIKeyPrincipal())
	{
		grp.GET("", g.Viewer(), h.Get)
		grp.GET("/summary", g.Viewer(), h.Summary)
		grp.POST("/facets", g.Viewer(), h.Create)
		grp.PUT("/facets/:id", g.Viewer(), h.EditValue)
		grp.POST("/facets/:id/confirm", g.Viewer(), h.Confirm)
		grp.POST("/facets/:id/reject", g.Viewer(), h.Reject)
		grp.DELETE("/facets/:id", g.Viewer(), h.Forget)
		grp.POST("/refresh", g.Viewer(), h.Refresh)
		grp.GET("/evidence/source", g.Viewer(), h.EvidenceSource)
	}
}
