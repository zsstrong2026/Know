package compile

import (
	"context"
	_ "embed"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

//go:embed templates/graph/build.md
var graphBuildPrompt string

const (
	graphQueryDefaultLimit = 200
	graphQueryMaxLimit     = 1000
)

// isCompileInstanceKind 判断资产是否为实例类资产（本体实例或知识图谱），二者共用工作区与快照表。
func isCompileInstanceKind(kind string) bool {
	return kind == types.CompileAssetKindOntology || kind == types.CompileAssetKindKnowledgeGraph
}

// ensureGraphAsset 解析图谱构建的目标资产：显式目标需为空间内 knowledge_graph 资产；
// 未指定时复用空间现有图谱资产，不存在则自动创建草稿资产。
func (s *Service) ensureGraphAsset(
	ctx context.Context, space *types.CompileSpace, req *types.CreateCompileRunRequest,
) (*types.CompileAsset, error) {
	if req != nil && strings.TrimSpace(req.TargetAssetID) != "" {
		asset, err := s.requireAsset(ctx, strings.TrimSpace(req.TargetAssetID))
		if err != nil {
			return nil, err
		}
		if asset.SpaceID != space.ID || asset.Kind != types.CompileAssetKindKnowledgeGraph {
			return nil, compileBadRequest("target_asset_id must be a knowledge_graph asset in this space")
		}
		return asset, nil
	}
	assets, err := s.repo.ListAssets(ctx, compileTenantID(ctx), space.ID)
	if err != nil {
		return nil, err
	}
	var existing *types.CompileAsset
	for _, asset := range assets {
		if asset == nil || asset.Kind != types.CompileAssetKindKnowledgeGraph {
			continue
		}
		if asset.Status == types.CompileAssetStatusOffline {
			continue
		}
		if existing == nil || asset.UpdatedAt.After(existing.UpdatedAt) {
			existing = asset
		}
	}
	if existing != nil {
		return existing, nil
	}
	sourceRefs, _, err := s.assetSourceRefs(ctx, space.ID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	name := strings.TrimSpace(req.Prompt)
	if runes := []rune(name); len(runes) > 24 {
		name = string(runes[:24])
	}
	if name == "" {
		name = "知识图谱"
	} else {
		name = "知识图谱 · " + name
	}
	asset := &types.CompileAsset{
		ID:          uuid.NewString(),
		TenantID:    compileTenantID(ctx),
		SpaceID:     space.ID,
		Kind:        types.CompileAssetKindKnowledgeGraph,
		Name:        name,
		Description: "由知识图谱模板构建的实体与关系图（独立 PostgreSQL 存储，不依赖 Neo4j）",
		Status:      types.CompileAssetStatusDraft,
		Content:     types.JSON(`{}`),
		Stats:       types.JSON(`{}`),
		SourceRefs:  sourceRefs,
		SourceState: mustJSON(types.CompileSourceState{CheckedAt: &now}),
		CreatedBy:   compileCaller(ctx).UserID,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.repo.CreateAsset(ctx, asset); err != nil {
		return nil, err
	}
	return asset, nil
}

// GetAssetGraph 返回资产工作区图谱：节点为实体、边为关系，仅保留两端都在节点集合内的边。
func (s *Service) GetAssetGraph(
	ctx context.Context, assetID string, filter types.CompileGraphQuery,
) (*types.CompileGraphResponse, error) {
	asset, _, err := s.requireAssetRead(ctx, assetID)
	if err != nil {
		return nil, err
	}
	if !isCompileInstanceKind(asset.Kind) {
		return nil, compileBadRequest("graph view requires an instance asset")
	}
	status := strings.TrimSpace(filter.Status)
	limit := filter.Limit
	if limit <= 0 {
		limit = graphQueryDefaultLimit
	}
	if limit > graphQueryMaxLimit {
		limit = graphQueryMaxLimit
	}
	entities, err := s.listAllEntities(ctx, asset.TenantID, asset.ID, types.CompileInstanceFilter{Status: status})
	if err != nil {
		return nil, err
	}
	relations, err := s.listAllRelations(ctx, asset.TenantID, asset.ID, types.CompileInstanceFilter{Status: status})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(entities, func(i, j int) bool {
		if entities[i].EntityType != entities[j].EntityType {
			return entities[i].EntityType < entities[j].EntityType
		}
		return entities[i].StableKey < entities[j].StableKey
	})
	if len(entities) > limit {
		entities = entities[:limit]
	}
	degree := make(map[string]int, len(entities))
	included := make(map[string]struct{}, len(entities))
	for _, e := range entities {
		if e != nil {
			included[e.ID] = struct{}{}
		}
	}
	edges := make([]*types.CompileGraphEdge, 0, len(relations))
	for _, rel := range relations {
		if rel == nil {
			continue
		}
		if _, ok := included[rel.SourceEntityID]; !ok {
			continue
		}
		if _, ok := included[rel.TargetEntityID]; !ok {
			continue
		}
		degree[rel.SourceEntityID]++
		degree[rel.TargetEntityID]++
		edges = append(edges, &types.CompileGraphEdge{
			ID:           rel.ID,
			StableKey:    rel.StableKey,
			RelationType: rel.RelationType,
			Name:         rel.Name,
			Label:        rel.Label,
			Source:       rel.SourceEntityID,
			Target:       rel.TargetEntityID,
			Properties:   rel.Properties,
			ReviewStatus: rel.ReviewStatus,
			Confidence:   rel.Confidence,
		})
	}
	sort.SliceStable(edges, func(i, j int) bool { return edges[i].StableKey < edges[j].StableKey })
	nodes := make([]*types.CompileGraphNode, 0, len(entities))
	for _, e := range entities {
		if e == nil {
			continue
		}
		nodes = append(nodes, &types.CompileGraphNode{
			ID:           e.ID,
			StableKey:    e.StableKey,
			EntityType:   e.EntityType,
			Name:         e.Name,
			Label:        e.Label,
			Properties:   e.Properties,
			QualityFlags: e.QualityFlags,
			ReviewStatus: e.ReviewStatus,
			Confidence:   e.Confidence,
			Degree:       degree[e.ID],
		})
	}
	return &types.CompileGraphResponse{
		AssetID:    asset.ID,
		AssetName:  asset.Name,
		AssetKind:  asset.Kind,
		Nodes:      nodes,
		Edges:      edges,
		TotalNodes: len(nodes),
		TotalEdges: len(edges),
	}, nil
}
