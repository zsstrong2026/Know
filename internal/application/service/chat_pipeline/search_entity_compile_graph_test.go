package chatpipeline

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

// TestCompileGraphEntitySearchBaseline 验证编译同步到 Neo4j 形态的节点与关系
// 经 GraphRAG 实体检索后能进入 SearchResult，并保留图谱结果供后续引用。
func TestCompileGraphEntitySearchBaseline(t *testing.T) {
	graph := &types.GraphData{
		Node: []*types.GraphNode{{
			Name: "产品A", Chunks: []string{"compile-chunk"},
			Attributes: []string{"price: 100元/月"},
			SourceKind: types.CompileGraphSourceKind, CompileAssetID: "asset-1",
		}},
		Relation: []*types.GraphRelation{{Node1: "产品A", Node2: "基础版", Type: "has_package"}},
	}
	plugin := &PluginSearchEntity{
		graphRepo: &entityGraphRepo{graph: graph},
		chunkRepo: &expandChunkRepo{chunks: map[string]*types.Chunk{
			"compile-chunk": {
				ID: "compile-chunk", KnowledgeBaseID: "kb-compile", KnowledgeID: "doc-compile",
				IsEnabled: true, Content: "产品A提供基础版套餐，价格100元/月。",
			},
		}},
		knowledgeRepo: &entityKnowledgeRepo{knowledge: map[string]*types.Knowledge{
			"doc-compile": {ID: "doc-compile", KnowledgeBaseID: "kb-compile", Title: "产品定价说明"},
		}},
	}
	cm := &types.ChatManage{
		PipelineRequest: types.PipelineRequest{SearchTargets: types.SearchTargets{{
			Type: types.SearchTargetTypeKnowledgeBase, KnowledgeBaseID: "kb-compile", TenantID: 1,
		}}},
		PipelineState: types.PipelineState{Entity: []string{"产品A"}, EntityKBIDs: []string{"kb-compile"}},
	}
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	nextCalled := false
	if err := plugin.OnEvent(ctx, types.ENTITY_SEARCH, cm, func() *PluginError {
		nextCalled = true
		return nil
	}); err != nil {
		t.Fatalf("OnEvent: %v", err)
	}
	if !nextCalled {
		t.Fatal("next() was not called")
	}
	if len(cm.SearchResult) != 1 || cm.SearchResult[0].ID != "compile-chunk" {
		t.Fatalf("search results = %+v", cm.SearchResult)
	}
	if cm.SearchResult[0].KnowledgeTitle != "产品定价说明" {
		t.Fatalf("knowledge title = %q", cm.SearchResult[0].KnowledgeTitle)
	}
	if cm.SearchResult[0].GraphSourceKind != types.CompileGraphSourceKind ||
		cm.SearchResult[0].CompileAssetID != "asset-1" {
		t.Fatalf("compile graph marker = %q / %q",
			cm.SearchResult[0].GraphSourceKind, cm.SearchResult[0].CompileAssetID)
	}
	if cm.GraphResult == nil || len(cm.GraphResult.Node) != 1 || len(cm.GraphResult.Relation) != 1 {
		t.Fatalf("graph result = %+v", cm.GraphResult)
	}
}
