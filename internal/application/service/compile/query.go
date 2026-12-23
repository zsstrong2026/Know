package compile

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

const (
	compileQueryDefaultLimit = 50
	compileQueryMaxLimit     = 200
)

// ListPublishedAssets 列出当前调用者可见空间中的已发布资产，并逐个校验源知识库读权限。
// Agent / MCP / REST 只消费已发布快照，草稿与已下线资产不对外暴露。
func (s *Service) ListPublishedAssets(ctx context.Context, kind string) (assetsOut []*types.CompileAsset, err error) {
	started := time.Now()
	kind = strings.TrimSpace(kind)
	defer func() {
		resultCount := len(assetsOut)
		s.recordQueryEventByContext(ctx, "compile_list_assets", "", "", kind, started, err == nil, resultCount)
	}()
	if compileTenantID(ctx) == 0 {
		return nil, compileForbidden("missing tenant context")
	}
	// ListSpaces 已包含组织共享可读空间，这里统一按各自所属工作区取资产。
	spaces, err := s.ListSpaces(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*types.CompileAsset, 0)
	for _, space := range spaces {
		if space == nil {
			continue
		}
		assets, listErr := s.repo.ListAssets(ctx, space.TenantID, space.ID)
		if listErr != nil {
			return nil, listErr
		}
		for _, asset := range assets {
			if asset == nil || asset.Status != types.CompileAssetStatusPublished {
				continue
			}
			if kind != "" && asset.Kind != kind {
				continue
			}
			// 与单资产读取一致：对任一源知识库无读权限的资产整体不可见。
			if err := s.checkAssetSourceAccess(ctx, asset, space.TenantID, space.Shared); err != nil {
				continue
			}
			out = append(out, asset)
		}
	}
	return out, nil
}

// QueryAsset 查询已发布资产的当前版本快照，供 Agent / MCP / REST 共用。
func (s *Service) QueryAsset(
	ctx context.Context, assetID string, req *types.CompileQueryRequest,
) (resp *types.CompileQueryResponse, err error) {
	started := time.Now()
	var assetForMetrics *types.CompileAsset
	defer func() {
		spaceID, kind, id := "", "", strings.TrimSpace(assetID)
		if assetForMetrics != nil {
			spaceID, kind, id = assetForMetrics.SpaceID, assetForMetrics.Kind, assetForMetrics.ID
		}
		resultCount := 0
		if resp != nil {
			resultCount = len(resp.Entities) + len(resp.Relations)
			if resultCount == 0 && resp.Schema != nil {
				resultCount = 1
			}
		}
		s.recordQueryEventByContext(ctx, "query_asset", spaceID, id, kind, started, err == nil, resultCount)
	}()
	asset, _, err := s.requireAssetRead(ctx, assetID)
	if err != nil {
		return nil, err
	}
	assetForMetrics = asset
	revision, entities, relations, err := s.loadPublishedSnapshots(ctx, asset)
	if err != nil {
		return nil, err
	}
	if req == nil {
		req = &types.CompileQueryRequest{}
	}
	limit := req.Limit
	if limit <= 0 {
		limit = compileQueryDefaultLimit
	}
	if limit > compileQueryMaxLimit {
		limit = compileQueryMaxLimit
	}
	entityType := strings.TrimSpace(req.EntityType)
	relationType := strings.TrimSpace(req.RelationType)
	query := strings.ToLower(strings.TrimSpace(req.Query))
	keySet := make(map[string]struct{}, len(req.EntityKeys))
	for _, key := range req.EntityKeys {
		key = strings.TrimSpace(key)
		if key != "" {
			keySet[key] = struct{}{}
		}
	}

	filteredEntities := make([]*types.CompileEntityRevision, 0, len(entities))
	for _, e := range entities {
		if e == nil {
			continue
		}
		if entityType != "" && e.EntityType != entityType {
			continue
		}
		if len(keySet) > 0 {
			if _, ok := keySet[e.StableKey]; !ok {
				continue
			}
		}
		if query != "" && !revisionEntityMatches(e, query) {
			continue
		}
		filteredEntities = append(filteredEntities, e)
	}
	filteredRelations := make([]*types.CompileRelationRevision, 0, len(relations))
	for _, rel := range relations {
		if rel == nil {
			continue
		}
		if relationType != "" && rel.RelationType != relationType {
			continue
		}
		if len(keySet) > 0 && !relationTouchesKeys(rel, keySet) {
			continue
		}
		if query != "" && !revisionRelationMatches(rel, query) {
			continue
		}
		filteredRelations = append(filteredRelations, rel)
	}

	resp = &types.CompileQueryResponse{
		AssetID:        asset.ID,
		AssetName:      asset.Name,
		Version:        revision.Version,
		Entities:       truncateRevisions(filteredEntities, limit),
		Relations:      truncateRevisions(filteredRelations, limit),
		TotalEntities:  len(filteredEntities),
		TotalRelations: len(filteredRelations),
	}
	if req.IncludeSchema {
		schema, schemaErr := s.loadAssetSchemaOptional(ctx, asset)
		if schemaErr != nil {
			return nil, schemaErr
		}
		resp.Schema = schema
	}
	return resp, nil
}

func revisionEntityMatches(e *types.CompileEntityRevision, query string) bool {
	if strings.Contains(strings.ToLower(e.Name), query) ||
		strings.Contains(strings.ToLower(e.Label), query) ||
		strings.Contains(strings.ToLower(e.StableKey), query) {
		return true
	}
	raw, _ := json.Marshal(decodeStringMap(e.Properties))
	return strings.Contains(strings.ToLower(string(raw)), query)
}

func revisionRelationMatches(rel *types.CompileRelationRevision, query string) bool {
	if strings.Contains(strings.ToLower(rel.Name), query) ||
		strings.Contains(strings.ToLower(rel.Label), query) ||
		strings.Contains(strings.ToLower(rel.RelationType), query) ||
		strings.Contains(strings.ToLower(rel.SourceEntityKey), query) ||
		strings.Contains(strings.ToLower(rel.TargetEntityKey), query) {
		return true
	}
	raw, _ := json.Marshal(decodeStringMap(rel.Properties))
	return strings.Contains(strings.ToLower(string(raw)), query)
}

func relationTouchesKeys(rel *types.CompileRelationRevision, keys map[string]struct{}) bool {
	if _, ok := keys[rel.SourceEntityKey]; ok {
		return true
	}
	_, ok := keys[rel.TargetEntityKey]
	return ok
}

func truncateRevisions[T any](items []T, limit int) []T {
	if len(items) <= limit {
		return items
	}
	return items[:limit]
}
