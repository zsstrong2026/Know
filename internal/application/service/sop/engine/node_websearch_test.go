package engine

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
)

// CLI 节点开启联网搜索时，系统提示需补充 web_search 工具说明；平台智能体不走该提示。
func TestAgentSystemPromptWebSearchHintOnlyForCLI(t *testing.T) {
	resolved := ResolvedNode{}
	cliNode := &types.SopNode{
		Type:             types.SopNodeTypeAgent,
		Executor:         types.SopNodeExecutor{Kind: types.SopExecutorCLI},
		WebSearchEnabled: true,
	}
	require.Contains(t, agentSystemPromptForNode(cliNode, resolved), "web_search")

	cliOff := &types.SopNode{Type: types.SopNodeTypeAgent, Executor: types.SopNodeExecutor{Kind: types.SopExecutorCLI}}
	require.False(t, strings.Contains(agentSystemPromptForNode(cliOff, resolved), "web_search"))

	platformOn := &types.SopNode{
		Type:             types.SopNodeTypeAgent,
		Executor:         types.SopNodeExecutor{Kind: types.SopExecutorPlatformAgent},
		WebSearchEnabled: true,
	}
	require.False(t, strings.Contains(agentSystemPromptForNode(platformOn, resolved), "web_search"))
}
