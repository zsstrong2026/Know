// tools_compile.go 是 MCP 端点上的知识编译工具组：让外部 MCP 客户端查询工作区
// 已发布的知识编译资产（本体 Schema、对象实例、关系实例）。
//
// 权限口径：
//   - 工具白名单由端点 Tools 过滤（filterTools / guardTool），本文件不重复实现；
//   - 查询只读取已发布版本快照，草稿与已下线资产不可见；
//   - 资产按调用者（端点）对全部源知识库的读权限校验，跨租户一律视为不存在。
package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// CompileToolDeps 知识编译工具组的依赖。
type CompileToolDeps struct {
	Service interfaces.CompileService
}

// compileTools 构造编译工具组的注册项（工具面固定，依赖由 container 注入）。
func (s *Server) compileTools() []server.ServerTool {
	return []server.ServerTool{
		{Tool: compileListAssetsTool(), Handler: s.handleCompileListAssets},
		{Tool: compileQueryAssetTool(), Handler: s.handleCompileQueryAsset},
	}
}

// RegisterCompileTools 注入编译工具组的依赖。
func (s *Server) RegisterCompileTools(d CompileToolDeps) {
	if s == nil {
		return
	}
	s.compileDeps = d
}

func compileListAssetsTool() mcp.Tool {
	return mcp.NewTool(types.MCPEndpointToolCompileListAssets,
		mcp.WithDescription("List published knowledge compilation assets (ontology instances and schemas) in this "+
			"workspace. Only published assets are visible; use the returned asset_id with compile_query_asset."),
		mcp.WithString("kind", mcp.Description("Optional asset kind filter: ontology or ontology_schema")),
		readOnlyEndpointAnnotations(),
	)
}

func compileQueryAssetTool() mcp.Tool {
	return mcp.NewTool(types.MCPEndpointToolCompileQueryAsset,
		mcp.WithDescription("Query the current published snapshot of a knowledge compilation asset: schema, object "+
			"instances and relation instances. Filter by entity_type / relation_type / query / entity_keys. "+
			"Results carry source_refs and chunk_refs evidence; cite them and never invent instances."),
		mcp.WithString("asset_id", mcp.Required(), mcp.Description("Published asset id from compile_list_assets")),
		mcp.WithString("entity_type", mcp.Description("Object type name from the asset schema")),
		mcp.WithString("relation_type", mcp.Description("Relation type name from the asset schema")),
		mcp.WithString("query", mcp.Description("Case-insensitive substring matched against names, labels and properties")),
		mcp.WithArray("entity_keys", mcp.Description("Exact stable keys to fetch (entities) or touch (relations)"),
			mcp.WithStringItems()),
		mcp.WithNumber("limit", mcp.Description("Maximum entities and relations to return (default 50, max 200)")),
		mcp.WithBoolean("include_schema", mcp.Description("Include the ontology schema in the response")),
		readOnlyEndpointAnnotations(),
	)
}

// ---- 处理器 ----

func (s *Server) handleCompileListAssets(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	ep, err := endpointFromContext(ctx)
	if err != nil {
		return mcp.NewToolResultError("unauthorized"), nil
	}
	if s.compileDeps.Service == nil {
		return mcp.NewToolResultError("knowledge compilation is not available on this server"), nil
	}
	ctx = context.WithValue(ctx, types.TenantIDContextKey, ep.TenantID)
	ctx = types.WithCompileUsageMeta(ctx, types.CompileUsageMeta{
		Source: types.CompileUsageSourceMCP, ToolName: "compile_list_assets",
	})
	assets, err := s.compileDeps.Service.ListPublishedAssets(ctx, strings.TrimSpace(req.GetString("kind", "")))
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("list compile assets: %v", err)), nil
	}
	rows := make([]map[string]any, 0, len(assets))
	for _, asset := range assets {
		if asset == nil {
			continue
		}
		rows = append(rows, map[string]any{
			"asset_id":    asset.ID,
			"space_id":    asset.SpaceID,
			"name":        asset.Name,
			"description": asset.Description,
			"kind":        asset.Kind,
			"version":     asset.CurrentVersion,
		})
	}
	return jsonToolResult(map[string]any{"assets": rows, "total": len(rows)})
}

func (s *Server) handleCompileQueryAsset(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	ep, err := endpointFromContext(ctx)
	if err != nil {
		return mcp.NewToolResultError("unauthorized"), nil
	}
	if s.compileDeps.Service == nil {
		return mcp.NewToolResultError("knowledge compilation is not available on this server"), nil
	}
	assetID := strings.TrimSpace(req.GetString("asset_id", ""))
	if assetID == "" {
		return mcp.NewToolResultError("asset_id is required"), nil
	}
	ctx = context.WithValue(ctx, types.TenantIDContextKey, ep.TenantID)
	ctx = types.WithCompileUsageMeta(ctx, types.CompileUsageMeta{
		Source: types.CompileUsageSourceMCP, ToolName: "compile_query_asset",
	})
	resp, err := s.compileDeps.Service.QueryAsset(ctx, assetID, &types.CompileQueryRequest{
		EntityType:    strings.TrimSpace(req.GetString("entity_type", "")),
		RelationType:  strings.TrimSpace(req.GetString("relation_type", "")),
		Query:         strings.TrimSpace(req.GetString("query", "")),
		EntityKeys:    req.GetStringSlice("entity_keys", nil),
		Limit:         req.GetInt("limit", 0),
		IncludeSchema: req.GetBool("include_schema", false),
	})
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("query compile asset: %v", err)), nil
	}
	payload := map[string]any{
		"asset_id":        resp.AssetID,
		"asset_name":      resp.AssetName,
		"version":         resp.Version,
		"entities":        resp.Entities,
		"relations":       resp.Relations,
		"total_entities":  resp.TotalEntities,
		"total_relations": resp.TotalRelations,
	}
	if resp.Schema != nil {
		payload["schema"] = resp.Schema
	}
	return jsonToolResult(payload)
}
