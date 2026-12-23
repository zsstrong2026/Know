package agent

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

func TestAgentCompileToolUsageAndCitation(t *testing.T) {
	state := &types.AgentState{RoundSteps: []types.AgentStep{{
		ToolCalls: []types.ToolCall{{
			Name: "compile_query_entities",
			Result: &types.ToolResult{
				Success: true,
				Data:    map[string]interface{}{"total": float64(2)},
			},
		}},
	}}}
	used, hit := agentCompileToolUsage(state)
	if !used || !hit {
		t.Fatalf("used=%v hit=%v, want true/true", used, hit)
	}
	if !agentAnswerHasCitation("产品A价格100元 <kb chunk_id=\"c1\" />") {
		t.Fatal("expected <kb> citation to be detected")
	}
	if !agentAnswerHasCitation("依据 <ref id=\"c1\"/>") {
		t.Fatal("expected <ref> citation to be detected")
	}
	if agentAnswerHasCitation("没有任何来源引用") {
		t.Fatal("plain answer must not be treated as cited")
	}

	failedState := &types.AgentState{RoundSteps: []types.AgentStep{{
		ToolCalls: []types.ToolCall{{
			Name:   "compile_list_assets",
			Result: &types.ToolResult{Success: false, Error: "forbidden"},
		}},
	}}}
	used, hit = agentCompileToolUsage(failedState)
	if !used || hit {
		t.Fatalf("failed call used=%v hit=%v, want true/false", used, hit)
	}
}
