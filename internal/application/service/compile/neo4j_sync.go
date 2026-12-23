package compile

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

const (
	neo4jSyncMaxChunksPerNode = 10
	neo4jSyncMaxAttributes    = 16
)

// neo4jSyncEnabled 判断是否开启可选 Neo4j 同步。
func neo4jSyncEnabled() bool {
	return strings.ToLower(strings.TrimSpace(os.Getenv("NEO4J_ENABLE"))) == "true"
}

// SyncAssetToNeo4j 把已发布的本体 / 图谱实例资产快照同步到 Neo4j，
// 使 GraphRAG 在按源知识库检索时能够命中编译图谱。
func (s *Service) SyncAssetToNeo4j(ctx context.Context, assetID string) (*types.SyncCompileGraphResponse, error) {
	asset, err := s.requireAsset(ctx, assetID)
	if err != nil {
		return nil, err
	}
	if !neo4jSyncEnabled() || s.graphSyncer == nil {
		return nil, compileBadRequest("Neo4j sync is not enabled")
	}
	if !isCompileInstanceKind(asset.Kind) {
		return nil, compileBadRequest("Neo4j sync requires a published instance asset")
	}
	_, entities, relations, err := s.loadPublishedSnapshots(ctx, asset)
	if err != nil {
		return nil, err
	}

	kbIDs := compileAssetKBIDs(asset.SourceRefs)
	if len(kbIDs) == 0 {
		kbIDs = s.collectSyncKBIDsFromDocs(ctx, entities, relations)
	}
	if len(kbIDs) == 0 {
		return nil, compileBadRequest("no source knowledge base for Neo4j sync")
	}

	// 读取切片归属文档，用于为实体选择主来源文档并过滤同文档证据切片。
	chunkDoc := map[string]string{}
	chunkIDs := make([]string, 0)
	seenChunk := map[string]struct{}{}
	for _, entity := range entities {
		for _, id := range entity.ChunkRefs {
			if id == "" {
				continue
			}
			if _, ok := seenChunk[id]; ok {
				continue
			}
			seenChunk[id] = struct{}{}
			chunkIDs = append(chunkIDs, id)
		}
	}
	if s.chunkRepo != nil && len(chunkIDs) > 0 {
		if chunks, chunkErr := s.chunkRepo.ListChunksByIDOnly(ctx, chunkIDs); chunkErr == nil {
			for _, chunk := range chunks {
				if chunk != nil && chunk.ID != "" {
					chunkDoc[chunk.ID] = chunk.KnowledgeID
				}
			}
		}
	}

	nodes := make([]*types.CompileGraphSyncNode, 0, len(entities))
	nodeByKey := map[string]*types.CompileGraphSyncNode{}
	for _, entity := range entities {
		if entity == nil || strings.TrimSpace(entity.Name) == "" || strings.TrimSpace(entity.EntityType) == "" {
			continue
		}
		primaryDoc := compilePrimaryKnowledgeID(entity.SourceRefs, entity.ChunkRefs, chunkDoc)
		node := &types.CompileGraphSyncNode{
			Name:        entity.Name,
			EntityType:  entity.EntityType,
			KnowledgeID: primaryDoc,
			Chunks:      compileSyncNodeChunks(entity.ChunkRefs, primaryDoc, chunkDoc),
			Attributes:  compileSyncNodeAttributes(entity),
		}
		nodes = append(nodes, node)
		nodeByKey[entity.StableKey] = node
	}
	syncRelations := make([]*types.CompileGraphSyncRelation, 0, len(relations))
	for _, rel := range relations {
		if rel == nil || strings.TrimSpace(rel.RelationType) == "" {
			continue
		}
		source := nodeByKey[rel.SourceEntityKey]
		target := nodeByKey[rel.TargetEntityKey]
		if source == nil || target == nil {
			continue
		}
		syncRelations = append(syncRelations, &types.CompileGraphSyncRelation{
			SourceName:        source.Name,
			SourceEntityType:  source.EntityType,
			SourceKnowledgeID: source.KnowledgeID,
			TargetName:        target.Name,
			TargetEntityType:  target.EntityType,
			TargetKnowledgeID: target.KnowledgeID,
			RelationType:      rel.RelationType,
		})
	}
	if err := s.graphSyncer.SyncCompileGraph(ctx, asset.ID, kbIDs, nodes, syncRelations); err != nil {
		return nil, fmt.Errorf("sync compile graph to neo4j: %w", err)
	}
	now := time.Now()
	s.logAudit(ctx, types.AuditActionCompileNeo4jSynced, asset.SpaceID, asset.ID, map[string]interface{}{
		"nodes": len(nodes), "relations": len(syncRelations), "knowledge_bases": kbIDs,
	})
	return &types.SyncCompileGraphResponse{
		AssetID:        asset.ID,
		Synced:         true,
		Nodes:          len(nodes),
		Relations:      len(syncRelations),
		KnowledgeBases: kbIDs,
		SyncedAt:       now,
	}, nil
}

// compilePrimaryKnowledgeID 选择实体的主来源文档：优先 source_refs 的首个文档，
// 其次取证据切片所属文档。
func compilePrimaryKnowledgeID(
	sourceRefs, chunkRefs types.StringArray, chunkDoc map[string]string,
) string {
	for _, ref := range sourceRefs {
		if strings.HasPrefix(ref, "doc:") {
			if id := compileDocIDFromRef(ref); id != "" {
				return id
			}
		}
	}
	for _, id := range chunkRefs {
		if docID := chunkDoc[id]; docID != "" {
			return docID
		}
	}
	return ""
}

// compileSyncNodeChunks 优先保留主来源文档的切片证据，不足时回退到全部切片。
func compileSyncNodeChunks(
	chunkRefs types.StringArray, primaryDoc string, chunkDoc map[string]string,
) []string {
	out := make([]string, 0, len(chunkRefs))
	seen := map[string]struct{}{}
	appendChunk := func(id string) {
		if id == "" || len(out) >= neo4jSyncMaxChunksPerNode {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if primaryDoc != "" {
		for _, id := range chunkRefs {
			if docID, ok := chunkDoc[id]; ok && docID != primaryDoc {
				continue
			}
			appendChunk(id)
		}
	}
	if len(out) == 0 {
		for _, id := range chunkRefs {
			appendChunk(id)
		}
	}
	return out
}

// compileSyncNodeAttributes 生成 Neo4j 节点属性摘要，供 GraphRAG 作为实体属性展示。
func compileSyncNodeAttributes(entity *types.CompileEntityRevision) []string {
	attrs := []string{"类型: " + entity.EntityType}
	if label := strings.TrimSpace(entity.Label); label != "" && label != entity.Name {
		attrs = append(attrs, "展示名: "+label)
	}
	props := decodeStringMap(entity.Properties)
	keys := make([]string, 0, len(props))
	for key := range props {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if len(attrs) >= neo4jSyncMaxAttributes {
			break
		}
		value := strings.TrimSpace(fmt.Sprint(props[key]))
		if value == "" || value == "<nil>" {
			continue
		}
		attrs = append(attrs, key+": "+truncateRunes(value, 160))
	}
	if len(attrs) < neo4jSyncMaxAttributes {
		attrs = append(attrs, fmt.Sprintf("置信度: %.3f", entity.Confidence))
	}
	return attrs
}

// collectSyncKBIDsFromDocs 在资产缺少 kb: 引用时通过来源文档反查知识库 ID。
func (s *Service) collectSyncKBIDsFromDocs(
	ctx context.Context, entities []*types.CompileEntityRevision, relations []*types.CompileRelationRevision,
) []string {
	if s.knowledgeService == nil {
		return nil
	}
	seen := map[string]struct{}{}
	out := make([]string, 0)
	collect := func(refs types.StringArray) {
		for _, ref := range refs {
			if !strings.HasPrefix(ref, "doc:") {
				continue
			}
			docID := compileDocIDFromRef(ref)
			if docID == "" {
				continue
			}
			knowledge, err := s.knowledgeService.GetKnowledgeByID(ctx, docID)
			if err != nil || knowledge == nil || knowledge.KnowledgeBaseID == "" {
				continue
			}
			if _, ok := seen[knowledge.KnowledgeBaseID]; ok {
				continue
			}
			seen[knowledge.KnowledgeBaseID] = struct{}{}
			out = append(out, knowledge.KnowledgeBaseID)
		}
	}
	for _, entity := range entities {
		collect(entity.SourceRefs)
	}
	for _, rel := range relations {
		collect(rel.SourceRefs)
	}
	return out
}

// cleanupAssetNeo4jGraph 在资产下线或删除时尽力清理已同步的 Neo4j 编译图谱。
func (s *Service) cleanupAssetNeo4jGraph(ctx context.Context, assetID string) {
	if s.graphSyncer == nil || !neo4jSyncEnabled() || assetID == "" {
		return
	}
	if err := s.graphSyncer.DeleteCompileGraph(ctx, assetID); err != nil {
		logger.Warnf(ctx, "compile: delete neo4j graph for asset %s failed: %v", assetID, err)
	}
}
