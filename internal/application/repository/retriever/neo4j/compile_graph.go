package neo4j

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
)

// NewCompileGraphSyncRepository 构造编译图谱 Neo4j 同步适配器。
func NewCompileGraphSyncRepository(driver neo4j.Driver) interfaces.CompileGraphSyncRepository {
	return &Neo4jRepository{driver: driver, nodePrefix: "ENTITY"}
}

// compileGraphLabel 生成仅属于某个编译资产的专用标签，用于覆盖写入与删除时
// 精确隔离，避免影响知识库抽取写入的同名实体。
func compileGraphLabel(assetID string) string {
	return "COMPILEGRAPH_" + sanitizeNeo4jLabelPart(assetID)
}

func sanitizeNeo4jLabelPart(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "UNKNOWN"
	}
	return b.String()
}

func quoteNeo4jLabel(label string) string {
	return "`" + strings.ReplaceAll(label, "`", "``") + "`"
}

// compileGraphKBLabels 复用与 GraphRAG 检索一致的 KB 标签命名（ENTITY + 去掉连字符的 KB ID）。
func (n *Neo4jRepository) compileGraphKBLabels(kbIDs []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(kbIDs))
	for _, kbID := range kbIDs {
		kbID = strings.TrimSpace(kbID)
		if kbID == "" {
			continue
		}
		for _, label := range n.Labels(types.NameSpace{KnowledgeBase: kbID}) {
			if _, ok := seen[label]; ok {
				continue
			}
			seen[label] = struct{}{}
			out = append(out, label)
		}
	}
	return out
}

func compileGraphDeleteCypher(label string) string {
	return "MATCH (n:" + quoteNeo4jLabel(label) + ") DETACH DELETE n"
}

// compileGraphNodeCypher 生成纯 Cypher（不依赖 APOC）的节点覆盖写入语句。
func compileGraphNodeCypher(labels []string) string {
	quoted := make([]string, 0, len(labels))
	for _, label := range labels {
		quoted = append(quoted, quoteNeo4jLabel(label))
	}
	return `
		UNWIND $nodes AS row
		MERGE (n:` + strings.Join(quoted, ":") + ` {name: row.name, kg: row.knowledge_id, entity_type: row.entity_type})
		SET n.chunks = row.chunks, n.attributes = row.attributes, n.asset_id = $asset_id,
		    n.source_kind = $source_kind, n.compile_asset_id = $asset_id
		RETURN count(n) AS created
	`
}

// compileGraphRelationCypher 按关系类型生成纯 Cypher 写入语句。
func compileGraphRelationCypher(nodeLabel, relType string) string {
	escaped := quoteNeo4jLabel(nodeLabel)
	return `
		UNWIND $relations AS row
		MATCH (s:` + escaped + ` {name: row.source_name, kg: row.source_knowledge_id, entity_type: row.source_entity_type})
		MATCH (t:` + escaped + ` {name: row.target_name, kg: row.target_knowledge_id, entity_type: row.target_entity_type})
		WHERE elementId(s) <> elementId(t)
		MERGE (s)-[r:` + quoteNeo4jLabel(relType) + `]->(t)
		SET r.source_kind = $source_kind, r.compile_asset_id = $asset_id
		RETURN count(r) AS created
	`
}

// SyncCompileGraph 覆盖写入编译图谱：先清理该资产旧节点，再写入节点与关系。
func (n *Neo4jRepository) SyncCompileGraph(
	ctx context.Context, assetID string, kbIDs []string,
	nodes []*types.CompileGraphSyncNode, relations []*types.CompileGraphSyncRelation,
) error {
	if n.driver == nil {
		return fmt.Errorf("neo4j is not enabled")
	}
	label := compileGraphLabel(assetID)
	labels := append([]string{label}, n.compileGraphKBLabels(kbIDs)...)

	nodeRows := make([]map[string]any, 0, len(nodes))
	for _, node := range nodes {
		if node == nil || strings.TrimSpace(node.Name) == "" {
			continue
		}
		nodeRows = append(nodeRows, map[string]any{
			"name":         node.Name,
			"knowledge_id": node.KnowledgeID,
			"entity_type":  node.EntityType,
			"chunks":       node.Chunks,
			"attributes":   node.Attributes,
		})
	}
	relationRowsByType := map[string][]map[string]any{}
	for _, rel := range relations {
		if rel == nil || rel.RelationType == "" {
			continue
		}
		relType := sanitizeNeo4jRelType(rel.RelationType)
		relationRowsByType[relType] = append(relationRowsByType[relType], map[string]any{
			"source_name":         rel.SourceName,
			"source_knowledge_id": rel.SourceKnowledgeID,
			"source_entity_type":  rel.SourceEntityType,
			"target_name":         rel.TargetName,
			"target_knowledge_id": rel.TargetKnowledgeID,
			"target_entity_type":  rel.TargetEntityType,
		})
	}
	relTypes := make([]string, 0, len(relationRowsByType))
	for relType := range relationRowsByType {
		relTypes = append(relTypes, relType)
	}
	sort.Strings(relTypes)

	session := n.driver.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeWrite})
	defer func() {
		if err := session.Close(ctx); err != nil {
			logger.Warnf(ctx, "Failed to close compile graph sync session: %v", err)
		}
	}()
	_, err := session.ExecuteWrite(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, compileGraphDeleteCypher(label), nil)
		if err != nil {
			return nil, fmt.Errorf("delete previous compile graph: %w", err)
		}
		if _, err := result.Consume(ctx); err != nil {
			return nil, fmt.Errorf("delete previous compile graph: %w", err)
		}
		if len(nodeRows) > 0 {
			result, err = tx.Run(ctx, compileGraphNodeCypher(labels),
				map[string]any{
					"nodes": nodeRows, "asset_id": assetID,
					"source_kind": types.CompileGraphSourceKind,
				})
			if err != nil {
				return nil, fmt.Errorf("write compile graph nodes: %w", err)
			}
			if _, err := result.Consume(ctx); err != nil {
				return nil, fmt.Errorf("write compile graph nodes: %w", err)
			}
		}
		for _, relType := range relTypes {
			result, err = tx.Run(ctx, compileGraphRelationCypher(label, relType),
				map[string]any{
					"relations": relationRowsByType[relType], "asset_id": assetID,
					"source_kind": types.CompileGraphSourceKind,
				})
			if err != nil {
				return nil, fmt.Errorf("write compile graph relations: %w", err)
			}
			if _, err := result.Consume(ctx); err != nil {
				return nil, fmt.Errorf("write compile graph relations: %w", err)
			}
		}
		return nil, nil
	})
	return err
}

// DeleteCompileGraph 删除该资产已同步的编译图谱（下线 / 删除资产时尽力清理）。
func (n *Neo4jRepository) DeleteCompileGraph(ctx context.Context, assetID string) error {
	if n.driver == nil {
		return nil
	}
	label := compileGraphLabel(assetID)
	session := n.driver.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeWrite})
	defer func() {
		if err := session.Close(ctx); err != nil {
			logger.Warnf(ctx, "Failed to close compile graph delete session: %v", err)
		}
	}()
	_, err := session.ExecuteWrite(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, compileGraphDeleteCypher(label), nil)
		if err != nil {
			return nil, err
		}
		if _, err := result.Consume(ctx); err != nil {
			return nil, err
		}
		return nil, nil
	})
	return err
}

// sanitizeNeo4jRelType 确保关系类型是合法 Cypher 标识符。
func sanitizeNeo4jRelType(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "RELATED_TO"
	}
	return out
}
