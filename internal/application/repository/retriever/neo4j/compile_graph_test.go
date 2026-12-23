package neo4j

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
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

	relQuery := compileGraphRelationCypher("COMPILEGRAPH_asset_123", "has_package")
	require.Contains(t, relQuery, "MERGE (s)-[r:`has_package`]->(t)")
	require.Contains(t, relQuery, "`COMPILEGRAPH_asset_123`")
	require.Contains(t, relQuery, "source_knowledge_id")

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
