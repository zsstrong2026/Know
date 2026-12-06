package router

import (
	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/handler"
)

// RegisterIMBindingRoutes wires the per-user IM account binding entry points.
//
// Authorization: both handlers derive (user_id, tenant_id) from the auth
// context and only ever act on the caller's own bindings — there is no
// admin-style "issue for another user" path — so a Viewer floor is correct
// (mirrors RegisterUserFavoriteRoutes).
func RegisterIMBindingRoutes(r *gin.RouterGroup, h *handler.IMBindingHandler, g *rbacGuards) {
	grp := r.Group("/user/im-binding")
	{
		grp.GET("", g.Viewer(), h.List)
		grp.POST("/code", g.Viewer(), h.GenerateCode)
		grp.DELETE("", g.Viewer(), h.Unbind)
	}
}
