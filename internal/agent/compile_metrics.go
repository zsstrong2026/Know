package agent

import (
	"regexp"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

var agentCitationTagRE = regexp.MustCompile(`(?i)<(?:ref|kb|web)\b`)

func isCompileToolName(name string) bool {
	switch name {
	case "compile_list_assets", "compile_get_schema", "compile_query_entities", "compile_query_relations":
		return true
	default:
		return false
	}
}

// agentCompileToolUsage 判断本轮是否使用了编译工具，以及是否有成功命中结果。
func agentCompileToolUsage(state *types.AgentState) (used, hit bool) {
	if state == nil {
		return false, false
	}
	for _, step := range state.RoundSteps {
		for _, call := range step.ToolCalls {
			if !isCompileToolName(call.Name) || call.Result == nil {
				continue
			}
			used = true
			if !call.Result.Success {
				continue
			}
			if resultCount(call.Result) > 0 || call.Name == "compile_get_schema" {
				hit = true
			}
		}
	}
	return used, hit
}

func resultCount(result *types.ToolResult) int {
	if result == nil || result.Data == nil {
		if result != nil && strings.TrimSpace(result.Output) != "" {
			return 1
		}
		return 0
	}
	for _, key := range []string{"total", "entities", "relations", "assets"} {
		v, ok := result.Data[key]
		if !ok || v == nil {
			continue
		}
		switch typed := v.(type) {
		case int:
			if typed > 0 {
				return typed
			}
		case float64:
			if typed > 0 {
				return int(typed)
			}
		case []any:
			if len(typed) > 0 {
				return len(typed)
			}
		}
	}
	if result.Data["schema"] != nil || strings.TrimSpace(result.Output) != "" {
		return 1
	}
	return 0
}

func agentAnswerHasCitation(answer string) bool {
	return agentCitationTagRE.MatchString(answer)
}
