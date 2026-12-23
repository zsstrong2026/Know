package chatpipeline

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

func runCompileGraphBoost(t *testing.T, cm *types.ChatManage) {
	t.Helper()
	plugin := &PluginCompileGraphBoost{}
	nextCalled := false
	if err := plugin.OnEvent(context.Background(), types.CHUNK_RERANK, cm, func() *PluginError {
		nextCalled = true
		return nil
	}); err != nil {
		t.Fatalf("OnEvent: %v", err)
	}
	if !nextCalled {
		t.Fatal("next() was not called")
	}
}

func TestCompileGraphBoostFactor(t *testing.T) {
	t.Setenv(CompileGraphBoostEnv, "")
	if got := CompileGraphBoostFactor(); got != 1.0 {
		t.Fatalf("default factor = %v, want 1.0", got)
	}
	t.Setenv(CompileGraphBoostEnv, "1.8")
	if got := CompileGraphBoostFactor(); got != 1.8 {
		t.Fatalf("factor = %v, want 1.8", got)
	}
	for _, raw := range []string{"not-a-number", "0", "-1", "1"} {
		t.Setenv(CompileGraphBoostEnv, raw)
		if got := CompileGraphBoostFactor(); got != 1.0 {
			t.Fatalf("invalid/neutral factor %q = %v, want 1.0", raw, got)
		}
	}
	t.Setenv(CompileGraphBoostEnv, "99")
	if got := CompileGraphBoostFactor(); got != compileGraphBoostMaxFactor {
		t.Fatalf("clamped factor = %v, want %v", got, compileGraphBoostMaxFactor)
	}
}

func TestCompileGraphBoostNoRerank(t *testing.T) {
	t.Setenv(CompileGraphBoostEnv, "1.5")
	cm := &types.ChatManage{PipelineState: types.PipelineState{
		SearchResult: []*types.SearchResult{
			{ID: "compile-hit", Score: 0, GraphSourceKind: types.CompileGraphSourceKind, CompileAssetID: "asset-1"},
			{ID: "normal-hit", Score: 0.4},
		},
	}}
	runCompileGraphBoost(t, cm)
	if cm.SearchResult[0].ID != "compile-hit" {
		t.Fatalf("top result = %s, want compile-hit", cm.SearchResult[0].ID)
	}
	if cm.SearchResult[0].Score != 0.75 {
		t.Fatalf("boosted score = %v, want 0.75", cm.SearchResult[0].Score)
	}
	if cm.SearchResult[0].Metadata["compile_graph_boosted"] != "true" {
		t.Fatalf("missing boost metadata: %+v", cm.SearchResult[0].Metadata)
	}
	if cm.SearchResult[0].Metadata["compile_graph_original_score"] != "0.0000" {
		t.Fatalf("original score metadata = %q", cm.SearchResult[0].Metadata["compile_graph_original_score"])
	}
	if cm.SearchResult[1].Score != 0.4 {
		t.Fatalf("normal hit score changed to %v", cm.SearchResult[1].Score)
	}
}

func TestCompileGraphBoostWithRerankAppliesOnce(t *testing.T) {
	t.Setenv(CompileGraphBoostEnv, "1.5")
	compileRow := &types.SearchResult{ID: "compile-hit", Score: 0.6, GraphSourceKind: types.CompileGraphSourceKind}
	normalRow := &types.SearchResult{ID: "normal-hit", Score: 0.7}
	cm := &types.ChatManage{PipelineState: types.PipelineState{
		SearchResult: []*types.SearchResult{{ID: "compile-hit", Score: 0, GraphSourceKind: types.CompileGraphSourceKind}},
		RerankResult: []*types.SearchResult{normalRow, compileRow},
	}}
	runCompileGraphBoost(t, cm)
	if cm.RerankResult[0].ID != "compile-hit" {
		t.Fatalf("top rerank result = %s, want compile-hit", cm.RerankResult[0].ID)
	}
	if diff := cm.RerankResult[0].Score - 0.9; diff > 1e-9 || diff < -1e-9 {
		t.Fatalf("rerank boosted score = %v, want 0.9", cm.RerankResult[0].Score)
	}
	if cm.SearchResult[0].Score != 0 {
		t.Fatalf("SearchResult should not be boosted when RerankResult exists: %v", cm.SearchResult[0].Score)
	}
	if cm.RerankResult[1].Score != 0.7 {
		t.Fatalf("normal rerank score changed to %v", cm.RerankResult[1].Score)
	}
}

func TestCompileGraphBoostDisabledAndNoCompileNodesUnchanged(t *testing.T) {
	rows := func() []*types.SearchResult {
		return []*types.SearchResult{
			{ID: "normal", Score: 0.4},
			{ID: "compile-hit", Score: 0, GraphSourceKind: types.CompileGraphSourceKind},
		}
	}
	t.Setenv(CompileGraphBoostEnv, "")
	cm := &types.ChatManage{PipelineState: types.PipelineState{SearchResult: rows()}}
	runCompileGraphBoost(t, cm)
	if cm.SearchResult[1].Score != 0 || cm.SearchResult[0].ID != "normal" {
		t.Fatalf("disabled boost changed results: %+v", cm.SearchResult[1])
	}

	t.Setenv(CompileGraphBoostEnv, "1.5")
	cm = &types.ChatManage{PipelineState: types.PipelineState{
		SearchResult: []*types.SearchResult{{ID: "a", Score: 0.4}, {ID: "b", Score: 0.2}},
	}}
	runCompileGraphBoost(t, cm)
	if cm.SearchResult[0].ID != "a" || cm.SearchResult[0].Score != 0.4 || cm.SearchResult[1].Score != 0.2 {
		t.Fatalf("no compile nodes should remain unchanged: %+v", cm.SearchResult)
	}
}

func TestRemoveDuplicateResultsPropagatesCompileMarker(t *testing.T) {
	normal := &types.SearchResult{ID: "chunk-1", Content: "产品的价格说明"}
	compile := &types.SearchResult{
		ID: "chunk-1", Content: "产品的价格说明",
		GraphSourceKind: types.CompileGraphSourceKind, CompileAssetID: "asset-1",
	}
	result := removeDuplicateResults([]*types.SearchResult{normal, compile})
	if len(result) != 1 {
		t.Fatalf("len = %d, want 1", len(result))
	}
	if result[0].GraphSourceKind != types.CompileGraphSourceKind || result[0].CompileAssetID != "asset-1" {
		t.Fatalf("marker not propagated: %+v", result[0])
	}
}
