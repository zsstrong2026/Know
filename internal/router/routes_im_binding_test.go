package router

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/im"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// RegisterIMBindingRoutes is only reached from NewRouter when
// params.IMBindingHandler is non-nil, so the container must supply a real
// handler or the three /user/im-binding endpoints silently never exist. This
// pins the route set the non-nil branch is expected to produce; the container
// side (that the handler actually resolves) is covered by
// container.TestIMBindingWiringResolvesHandler.
func TestIMBindingRoutesRegisterWhenHandlerPresent(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var engine *gin.Engine
	require.NotPanics(t, func() {
		g := &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{}}}
		engine = gin.New()
		RegisterIMBindingRoutes(engine.Group("/api/v1"), handler.NewIMBindingHandler(&im.BindingService{}), g)
	})

	found := map[string]bool{}
	for _, route := range engine.Routes() {
		found[route.Method+" "+route.Path] = true
	}
	require.True(t, found["GET /api/v1/user/im-binding"], engine.Routes())
	require.True(t, found["POST /api/v1/user/im-binding/code"], engine.Routes())
	require.True(t, found["DELETE /api/v1/user/im-binding"], engine.Routes())
}
