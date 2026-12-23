package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// 知识编译资产查询工具（P1-A）：工具名常量定义在 definitions.go，只读取已发布版本快照。
const (
	compileToolDefaultLimit = 50
	compileToolMaxLimit     = 200
)

// CompileToolBase 为 4 个编译工具提供公共的依赖与结果封装。
type CompileToolBase struct {
	BaseTool
	svc interfaces.CompileService
}

func newCompileToolBase(name, description, schema string, svc interfaces.CompileService) CompileToolBase {
	return CompileToolBase{
		BaseTool: NewBaseTool(name, description, json.RawMessage(schema)),
		svc:      svc,
	}
}

func compileToolResult(payload map[string]any) *types.ToolResult {
	raw, err := json.Marshal(payload)
	if err != nil {
		return &types.ToolResult{Success: false, Error: err.Error()}
	}
	return &types.ToolResult{Success: true, Output: string(raw), Data: payload}
}

func compileToolFailure(msg string) *types.ToolResult {
	return &types.ToolResult{Success: false, Error: msg}
}

func compileToolServiceReady(svc interfaces.CompileService) bool { return svc != nil }

func withAgentCompileUsage(ctx context.Context, toolName string) context.Context {
	sessionID, _ := types.SessionIDFromContext(ctx)
	return types.WithCompileUsageMeta(ctx, types.CompileUsageMeta{
		Source: types.CompileUsageSourceAgent, ToolName: toolName, SessionID: sessionID,
	})
}

// ---- compile_list_assets ----

type CompileListAssetsInput struct {
	Kind string `json:"kind,omitempty"`
}

// CompileListAssetsTool 列出当前工作区已发布的编译资产。
type CompileListAssetsTool struct {
	CompileToolBase
}

// NewCompileListAssetsTool 创建 compile_list_assets 工具。
func NewCompileListAssetsTool(svc interfaces.CompileService) *CompileListAssetsTool {
	return &CompileListAssetsTool{
		CompileToolBase: newCompileToolBase(
			ToolCompileListAssets,
			"List published knowledge compilation assets (ontology instances and schemas) in this workspace. "+
				"Only published assets are visible; use the returned asset_id with compile_get_schema, "+
				"compile_query_entities or compile_query_relations. Call this first when the user asks about "+
				"compiled ontology knowledge such as products, pricing, competitors or regions.",
			`{
  "type": "object",
  "properties": {
    "kind": {
      "type": "string",
      "enum": ["ontology", "ontology_schema"],
      "description": "Optional asset kind filter: ontology (published instances) or ontology_schema"
    }
  },
  "additionalProperties": false
}`,
			svc,
		),
	}
}

// Execute 列出已发布资产。
func (t *CompileListAssetsTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	if !compileToolServiceReady(t.svc) {
		return compileToolFailure("compile service is unavailable"), nil
	}
	var input CompileListAssetsInput
	if len(args) > 0 {
		if err := json.Unmarshal(args, &input); err != nil {
			return compileToolFailure(fmt.Sprintf("Invalid arguments: %v", err)), nil
		}
	}
	assets, err := t.svc.ListPublishedAssets(
		withAgentCompileUsage(ctx, ToolCompileListAssets), strings.TrimSpace(input.Kind))
	if err != nil {
		return compileToolFailure(fmt.Sprintf("Failed to list compile assets: %v", err)), nil
	}
	rows := make([]map[string]any, 0, len(assets))
	for _, asset := range assets {
		if asset == nil {
			continue
		}
		rows = append(rows, map[string]any{
			"asset_id":         asset.ID,
			"space_id":         asset.SpaceID,
			"name":             asset.Name,
			"description":      asset.Description,
			"kind":             asset.Kind,
			"version":          asset.CurrentVersion,
			"status":           asset.Status,
			"updated_at":       asset.UpdatedAt,
			"source_doc_count": len(compileDocRefs(asset.SourceRefs)),
		})
	}
	return compileToolResult(map[string]any{"assets": rows, "total": len(rows)}), nil
}

// ---- compile_get_schema ----

type CompileGetSchemaInput struct {
	AssetID string `json:"asset_id"`
}

// CompileGetSchemaTool 读取已发布资产的本体 Schema。
type CompileGetSchemaTool struct {
	CompileToolBase
}

// NewCompileGetSchemaTool 创建 compile_get_schema 工具。
func NewCompileGetSchemaTool(svc interfaces.CompileService) *CompileGetSchemaTool {
	return &CompileGetSchemaTool{
		CompileToolBase: newCompileToolBase(
			ToolCompileGetSchema,
			"Read the ontology schema (object types, attributes and relation types) of a published compile asset. "+
				"Call it before querying instances so you know valid entity_type and relation_type values.",
			`{
  "type": "object",
  "properties": {
    "asset_id": {
      "type": "string",
      "description": "Published asset id from compile_list_assets"
    }
  },
  "required": ["asset_id"],
  "additionalProperties": false
}`,
			svc,
		),
	}
}

// Execute 返回资产 Schema。
func (t *CompileGetSchemaTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	if !compileToolServiceReady(t.svc) {
		return compileToolFailure("compile service is unavailable"), nil
	}
	var input CompileGetSchemaInput
	if err := json.Unmarshal(args, &input); err != nil {
		return compileToolFailure(fmt.Sprintf("Invalid arguments: %v", err)), nil
	}
	input.AssetID = strings.TrimSpace(input.AssetID)
	if input.AssetID == "" {
		return compileToolFailure("asset_id is required"), nil
	}
	resp, err := t.svc.QueryAsset(withAgentCompileUsage(ctx, ToolCompileGetSchema), input.AssetID, &types.CompileQueryRequest{
		IncludeSchema: true,
		Limit:         1,
	})
	if err != nil {
		return compileToolFailure(fmt.Sprintf("Failed to load compile schema: %v", err)), nil
	}
	return compileToolResult(map[string]any{
		"asset_id":   resp.AssetID,
		"asset_name": resp.AssetName,
		"version":    resp.Version,
		"schema":     resp.Schema,
	}), nil
}

// ---- compile_query_entities ----

type CompileQueryEntitiesInput struct {
	AssetID    string   `json:"asset_id"`
	EntityType string   `json:"entity_type,omitempty"`
	Query      string   `json:"query,omitempty"`
	EntityKeys []string `json:"entity_keys,omitempty"`
	Limit      int      `json:"limit,omitempty"`
}

// CompileQueryEntitiesTool 查询已发布资产的对象实例。
type CompileQueryEntitiesTool struct {
	CompileToolBase
}

// NewCompileQueryEntitiesTool 创建 compile_query_entities 工具。
func NewCompileQueryEntitiesTool(svc interfaces.CompileService) *CompileQueryEntitiesTool {
	return &CompileQueryEntitiesTool{
		CompileToolBase: newCompileToolBase(
			ToolCompileQueryEntities,
			"Query published object instances of a compile asset. Filter by entity_type (from compile_get_schema), "+
				"free-text query (matches name, label, stable key and property values) or exact entity_keys. "+
				"Results come from the current published snapshot and carry source_refs / chunk_refs evidence; "+
				"cite them when answering and never invent instances that are not returned.",
			`{
  "type": "object",
  "properties": {
    "asset_id": {
      "type": "string",
      "description": "Published asset id from compile_list_assets"
    },
    "entity_type": {
      "type": "string",
      "description": "Object type name from the asset schema"
    },
    "query": {
      "type": "string",
      "description": "Optional case-insensitive substring matched against name, label, stable key and properties"
    },
    "entity_keys": {
      "type": "array",
      "description": "Optional exact stable keys to fetch",
      "items": {"type": "string"}
    },
    "limit": {
      "type": "integer",
      "minimum": 1,
      "maximum": 200,
      "description": "Maximum instances to return (default 50, max 200)"
    }
  },
  "required": ["asset_id"],
  "additionalProperties": false
}`,
			svc,
		),
	}
}

// Execute 查询对象实例。
func (t *CompileQueryEntitiesTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	if !compileToolServiceReady(t.svc) {
		return compileToolFailure("compile service is unavailable"), nil
	}
	var input CompileQueryEntitiesInput
	if err := json.Unmarshal(args, &input); err != nil {
		return compileToolFailure(fmt.Sprintf("Invalid arguments: %v", err)), nil
	}
	input.AssetID = strings.TrimSpace(input.AssetID)
	if input.AssetID == "" {
		return compileToolFailure("asset_id is required"), nil
	}
	resp, err := t.svc.QueryAsset(withAgentCompileUsage(ctx, ToolCompileQueryEntities), input.AssetID, &types.CompileQueryRequest{
		EntityType: input.EntityType,
		Query:      input.Query,
		EntityKeys: input.EntityKeys,
		Limit:      normalizeCompileToolLimit(input.Limit),
	})
	if err != nil {
		return compileToolFailure(fmt.Sprintf("Failed to query compile entities: %v", err)), nil
	}
	return compileToolResult(map[string]any{
		"asset_id":   resp.AssetID,
		"asset_name": resp.AssetName,
		"version":    resp.Version,
		"entities":   resp.Entities,
		"total":      resp.TotalEntities,
	}), nil
}

// ---- compile_query_relations ----

type CompileQueryRelationsInput struct {
	AssetID      string   `json:"asset_id"`
	RelationType string   `json:"relation_type,omitempty"`
	Query        string   `json:"query,omitempty"`
	EntityKeys   []string `json:"entity_keys,omitempty"`
	Limit        int      `json:"limit,omitempty"`
}

// CompileQueryRelationsTool 查询已发布资产的关系实例。
type CompileQueryRelationsTool struct {
	CompileToolBase
}

// NewCompileQueryRelationsTool 创建 compile_query_relations 工具。
func NewCompileQueryRelationsTool(svc interfaces.CompileService) *CompileQueryRelationsTool {
	return &CompileQueryRelationsTool{
		CompileToolBase: newCompileToolBase(
			ToolCompileQueryRelations,
			"Query published relation instances of a compile asset. Filter by relation_type (from compile_get_schema), "+
				"free-text query, or entity_keys to find relations touching those entities. Relations link entities by "+
				"source_entity_key / target_entity_key; use compile_query_entities with those keys for full details.",
			`{
  "type": "object",
  "properties": {
    "asset_id": {
      "type": "string",
      "description": "Published asset id from compile_list_assets"
    },
    "relation_type": {
      "type": "string",
      "description": "Relation type name from the asset schema"
    },
    "query": {
      "type": "string",
      "description": "Optional case-insensitive substring matched against type, label, endpoints and properties"
    },
    "entity_keys": {
      "type": "array",
      "description": "Only return relations whose source or target is one of these stable keys",
      "items": {"type": "string"}
    },
    "limit": {
      "type": "integer",
      "minimum": 1,
      "maximum": 200,
      "description": "Maximum relations to return (default 50, max 200)"
    }
  },
  "required": ["asset_id"],
  "additionalProperties": false
}`,
			svc,
		),
	}
}

// Execute 查询关系实例。
func (t *CompileQueryRelationsTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	if !compileToolServiceReady(t.svc) {
		return compileToolFailure("compile service is unavailable"), nil
	}
	var input CompileQueryRelationsInput
	if err := json.Unmarshal(args, &input); err != nil {
		return compileToolFailure(fmt.Sprintf("Invalid arguments: %v", err)), nil
	}
	input.AssetID = strings.TrimSpace(input.AssetID)
	if input.AssetID == "" {
		return compileToolFailure("asset_id is required"), nil
	}
	resp, err := t.svc.QueryAsset(withAgentCompileUsage(ctx, ToolCompileQueryRelations), input.AssetID, &types.CompileQueryRequest{
		RelationType: input.RelationType,
		Query:        input.Query,
		EntityKeys:   input.EntityKeys,
		Limit:        normalizeCompileToolLimit(input.Limit),
	})
	if err != nil {
		return compileToolFailure(fmt.Sprintf("Failed to query compile relations: %v", err)), nil
	}
	return compileToolResult(map[string]any{
		"asset_id":   resp.AssetID,
		"asset_name": resp.AssetName,
		"version":    resp.Version,
		"relations":  resp.Relations,
		"total":      resp.TotalRelations,
	}), nil
}

func normalizeCompileToolLimit(limit int) int {
	if limit <= 0 {
		return compileToolDefaultLimit
	}
	if limit > compileToolMaxLimit {
		return compileToolMaxLimit
	}
	return limit
}

func compileDocRefs(refs types.StringArray) []string {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		if strings.HasPrefix(ref, "doc:") {
			out = append(out, ref)
		}
	}
	return out
}
