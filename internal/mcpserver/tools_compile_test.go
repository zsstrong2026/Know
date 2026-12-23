package mcpserver

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// fakeCompileQueryService 只实现编译 MCP 工具用到的查询方法。
type fakeCompileQueryService struct {
	interfaces.CompileService
	assets    []*types.CompileAsset
	queryResp *types.CompileQueryResponse
	lastReq   *types.CompileQueryRequest
}

func (f *fakeCompileQueryService) ListPublishedAssets(_ context.Context, _ string) ([]*types.CompileAsset, error) {
	return f.assets, nil
}

func (f *fakeCompileQueryService) QueryAsset(
	_ context.Context, _ string, req *types.CompileQueryRequest,
) (*types.CompileQueryResponse, error) {
	f.lastReq = req
	return f.queryResp, nil
}

func TestCompileToolCatalogAndCapabilities(t *testing.T) {
	def, ok := types.LookupMCPEndpointTool(types.MCPEndpointToolCompileQueryAsset)
	require.True(t, ok)
	require.False(t, def.Destructive, "编译查询只读")
	require.Contains(t, types.MCPEndpointToolGroups(), types.MCPEndpointToolGroupCompile)
	require.Contains(t, types.DefaultMCPEndpointTools(), types.MCPEndpointToolCompileListAssets)

	caps := types.MCPEndpointCapabilitiesForTools([]string{types.MCPEndpointToolCompileQueryAsset})
	require.Contains(t, caps, string(types.APIKeyCapabilityRetrieve))
}

func TestCompileMCPHandlers(t *testing.T) {
	ep := &types.MCPEndpoint{ID: "ep-compile", TenantID: 7, Enabled: true}
	ctx := ctxWithEndpoint(ep)
	svc := &fakeCompileQueryService{
		assets: []*types.CompileAsset{{
			ID: "asset-1", SpaceID: "space-1", Name: "产品定价本体",
			Kind: types.CompileAssetKindOntology, Status: types.CompileAssetStatusPublished, CurrentVersion: 4,
		}},
		queryResp: &types.CompileQueryResponse{
			AssetID: "asset-1", AssetName: "产品定价本体", Version: 4,
			TotalEntities: 1, Entities: []*types.CompileEntityRevision{{StableKey: "product:信息平台", Name: "信息平台"}},
			Schema: &types.CompileSchema{Objects: []types.CompileObjectSchema{{Name: "Product"}}},
		},
	}
	srv := &Server{compileDeps: CompileToolDeps{Service: svc}}

	res, err := srv.handleCompileListAssets(ctx, toolReq(map[string]any{"kind": "ontology"}))
	require.NoError(t, err)
	require.False(t, res.IsError)
	require.Contains(t, textOf(res), "产品定价本体")

	res, err = srv.handleCompileQueryAsset(ctx, toolReq(map[string]any{
		"asset_id": "asset-1", "entity_type": "Product", "query": "信息",
		"entity_keys": []any{"product:信息平台"}, "limit": float64(10), "include_schema": true,
	}))
	require.NoError(t, err)
	require.False(t, res.IsError)
	require.NotNil(t, svc.lastReq)
	require.Equal(t, "Product", svc.lastReq.EntityType)
	require.Equal(t, []string{"product:信息平台"}, svc.lastReq.EntityKeys)
	require.Equal(t, 10, svc.lastReq.Limit)
	require.True(t, svc.lastReq.IncludeSchema)
	require.Contains(t, textOf(res), "信息平台")
	require.Contains(t, textOf(res), "Product")
}

func TestCompileMCPHandlersRequireDependencyAndAssetID(t *testing.T) {
	ep := &types.MCPEndpoint{ID: "ep-compile", TenantID: 7, Enabled: true}
	ctx := ctxWithEndpoint(ep)
	srv := &Server{}
	res, err := srv.handleCompileListAssets(ctx, toolReq(nil))
	require.NoError(t, err)
	require.True(t, res.IsError)

	srv = &Server{compileDeps: CompileToolDeps{Service: &fakeCompileQueryService{}}}
	res, err = srv.handleCompileQueryAsset(ctx, toolReq(map[string]any{}))
	require.NoError(t, err)
	require.True(t, res.IsError)
	require.Contains(t, textOf(res), "asset_id")
}
