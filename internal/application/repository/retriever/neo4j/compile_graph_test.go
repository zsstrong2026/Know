package neo4j

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
	"github.com/stretchr/testify/require"
)

func TestCompileGraphLabelAndCyphers(t *testing.T) {
	require.Equal(t, "COMPILEGRAPH_asset_123", compileGraphLabel("asset-123"))
	require.Equal(t, "COMPILEGRAPH_UNKNOWN", compileGraphLabel("")) // 空串经清洗为空后回退 UNKNOWN

	repo := &Neo4jRepository{nodePrefix: "ENTITY"}
	labels := repo.compileGraphKBLabels([]string{"kb-1", "kb-1", "", "kb-2"})
	require.Equal(t, []string{"ENTITYkb_1", "ENTITYkb_2"}, labels)
	require.Equal(t, []string{"ENTITYkb_1"}, repo.Labels(types.NameSpace{KnowledgeBase: "kb-1"}))

	deleteQuery := compileGraphDeleteCypher("COMPILEGRAPH_asset_123")
	require.Contains(t, deleteQuery, "MATCH (n:`COMPILEGRAPH_asset_123`) DETACH DELETE n")

	nodeQuery := compileGraphNodeCypher([]string{"COMPILEGRAPH_asset_123", "ENTITYkb_1"})
	require.Contains(t, nodeQuery, "MERGE (n:`COMPILEGRAPH_asset_123`:`ENTITYkb_1`")
	require.Contains(t, nodeQuery, "entity_type")
	require.Contains(t, nodeQuery, "kg: row.knowledge_id")
	// P4-B：编译来源标记与资产反查属性。
	require.Contains(t, nodeQuery, "n.source_kind = $source_kind")
	require.Contains(t, nodeQuery, "n.compile_asset_id = $asset_id")

	relQuery := compileGraphRelationCypher("COMPILEGRAPH_asset_123", "has_package")
	require.Contains(t, relQuery, "MERGE (s)-[r:`has_package`]->(t)")
	require.Contains(t, relQuery, "`COMPILEGRAPH_asset_123`")
	require.Contains(t, relQuery, "source_knowledge_id")
	require.Contains(t, relQuery, "r.source_kind = $source_kind")
	require.Contains(t, relQuery, "r.compile_asset_id = $asset_id")

	require.Equal(t, "has_price", sanitizeNeo4jRelType("has price/套餐"))
	require.Equal(t, "RELATED_TO", sanitizeNeo4jRelType("  "))
}

func TestCompileGraphSyncRequiresDriver(t *testing.T) {
	repo := NewCompileGraphSyncRepository(nil)
	err := repo.SyncCompileGraph(context.Background(), "asset-1", []string{"kb-1"}, nil, nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "neo4j is not enabled")
	require.NoError(t, repo.DeleteCompileGraph(context.Background(), "asset-1"))
}

// TestDecodeCompileGraphSourceMarkers 验证读取 Neo4j 投影时能识别编译来源节点与关系。
func TestDecodeCompileGraphSourceMarkers(t *testing.T) {
	node, err := decodeGraphNode(neo4j.Node{
		ElementId: "e1",
		Props: map[string]any{
			"name": "产品A", "kg": "doc-1", "chunks": []any{"c1"},
			"source_kind": types.CompileGraphSourceKind, "compile_asset_id": "asset-1",
		},
	})
	require.NoError(t, err)
	require.Equal(t, types.CompileGraphSourceKind, node.SourceKind)
	require.Equal(t, "asset-1", node.CompileAssetID)
}
