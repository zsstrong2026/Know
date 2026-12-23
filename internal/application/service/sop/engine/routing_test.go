package engine

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
)

func runEngineToDone(t *testing.T, e *Engine, run *types.SopRun) {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < 12; i++ {
		progressed, err := e.Advance(ctx, run.ID)
		require.NoError(t, err)
		got, err := e.deps.Runs.GetRun(ctx, 1, run.ID)
		require.NoError(t, err)
		if isTerminalRun(got.Status) {
			return
		}
		if !progressed {
			break
		}
	}
}

func routingScriptDef(route string, branchBWhen string, joinPolicy string) types.SopDefinition {
	// 起点脚本通过 SOP_ROUTE_FILE 上报 route；两条分支各产出一个文件，汇合后写 joined 产物。
	startScript := `printf '{"route":"` + route + `"}' > "$SOP_ROUTE_FILE"`
	def := types.SopDefinition{
		Nodes: []types.SopNode{
			{ID: "start", Name: "判定", Type: types.SopNodeTypeScript, Script: startScript},
			{ID: "fast", Name: "快速通道", Type: types.SopNodeTypeScript,
				Script: "mkdir -p out && echo fast > out/fast.md"},
			{ID: "slow", Name: "慢速通道", Type: types.SopNodeTypeScript,
				Script: "mkdir -p out && echo slow > out/slow.md"},
			{ID: "join", Name: "汇总", Type: types.SopNodeTypeScript, JoinPolicy: joinPolicy,
				Script: "mkdir -p out && echo joined > out/join.md",
				ArtifactOutputs: []types.SopArtifactOutput{{
					Name: "汇总结果", Path: "out/join.md", MediaType: "text/markdown", Required: true,
					Check: types.SopArtifactCheck{Type: types.SopArtifactCheckExists},
				}}},
		},
		Edges: []types.SopEdge{
			{ID: "e1", Source: "start", Target: "fast", When: "route:fast"},
			{ID: "e2", Source: "start", Target: "slow", When: branchBWhen},
			{ID: "e3", Source: "fast", Target: "join", When: "success"},
			{ID: "e4", Source: "slow", Target: "join", When: "success"},
		},
	}
	types.NormalizeSopDefinition(&def)
	return def
}

func nodeRunStatus(t *testing.T, e *Engine, runID, nodeID string) *types.SopNodeRun {
	t.Helper()
	nr, err := e.deps.Runs.GetNodeRun(context.Background(), 1, runID, nodeID)
	require.NoError(t, err)
	return nr
}

// none_failed_min_one_success 汇合：route=fast 时 slow 分支跳过，汇合仍可执行并完成。
func TestRoutingSelectsBranchAndJoinNoneFailed(t *testing.T) {
	e, _, _ := newTestEngine(t)
	def := routingScriptDef("fast", "route:slow", types.SopJoinNoneFailedMinOneSuccess)
	require.Empty(t, ValidateDefinition(&def, false))
	run := startRun(t, e, def)
	runEngineToDone(t, e, run)

	got, _ := e.deps.Runs.GetRun(context.Background(), 1, run.ID)
	require.Equal(t, types.SopRunSucceeded, got.Status, got.Error)
	require.Equal(t, types.SopNodeSucceeded, nodeRunStatus(t, e, run.ID, "fast").Status)
	require.Equal(t, "fast", nodeRunStatus(t, e, run.ID, "start").Route)
	require.Equal(t, types.SopNodeSkipped, nodeRunStatus(t, e, run.ID, "slow").Status, "未选中分支应跳过")
	require.Equal(t, types.SopNodeSucceeded, nodeRunStatus(t, e, run.ID, "join").Status)
}

// default 边：route 不命中任何 route: 条件时走默认分支。
func TestRoutingDefaultEdgeSelectedWhenNoMatch(t *testing.T) {
	e, _, _ := newTestEngine(t)
	def := routingScriptDef("other", "default", types.SopJoinNoneFailedMinOneSuccess)
	run := startRun(t, e, def)
	runEngineToDone(t, e, run)

	got, _ := e.deps.Runs.GetRun(context.Background(), 1, run.ID)
	require.Equal(t, types.SopRunSucceeded, got.Status, got.Error)
	require.Equal(t, types.SopNodeSkipped, nodeRunStatus(t, e, run.ID, "fast").Status)
	require.Equal(t, types.SopNodeSucceeded, nodeRunStatus(t, e, run.ID, "slow").Status)
	require.Equal(t, types.SopNodeSucceeded, nodeRunStatus(t, e, run.ID, "join").Status)
}

// all_success 汇合（默认）：分支被跳过时汇合节点也跳过。
func TestRoutingAllSuccessJoinSkipsWhenBranchSkipped(t *testing.T) {
	e, _, _ := newTestEngine(t)
	def := routingScriptDef("fast", "route:slow", "")
	run := startRun(t, e, def)
	runEngineToDone(t, e, run)

	got, _ := e.deps.Runs.GetRun(context.Background(), 1, run.ID)
	require.Equal(t, types.SopRunSucceeded, got.Status, got.Error)
	require.Equal(t, types.SopNodeSucceeded, nodeRunStatus(t, e, run.ID, "fast").Status)
	require.Equal(t, types.SopNodeSkipped, nodeRunStatus(t, e, run.ID, "slow").Status)
	require.Equal(t, types.SopNodeSkipped, nodeRunStatus(t, e, run.ID, "join").Status)
}

// 出边全是条件边且 route 不命中、又没有默认边时，节点失败并列出可选标签。
func TestRoutingUnmatchedRouteFailsNode(t *testing.T) {
	e, _, _ := newTestEngine(t)
	def := types.SopDefinition{
		Nodes: []types.SopNode{
			{ID: "start", Name: "判定", Type: types.SopNodeTypeScript,
				Script: `printf '{"route":"other"}' > "$SOP_ROUTE_FILE"`},
			{ID: "fast", Name: "快速通道", Type: types.SopNodeTypeScript, Script: "echo ok"},
		},
		Edges: []types.SopEdge{{ID: "e1", Source: "start", Target: "fast", When: "route:fast"}},
	}
	types.NormalizeSopDefinition(&def)
	run := startRun(t, e, def)
	runEngineToDone(t, e, run)

	got, err := e.deps.Runs.GetRun(context.Background(), 1, run.ID)
	require.NoError(t, err)
	require.Equal(t, types.SopRunFailed, got.Status)
	require.Contains(t, got.Error, "可选标签")
	require.Contains(t, got.Error, "fast")
}

// route 条件边的显式配置允许校验：重复标签/多默认边/未知条件会被拒绝。
func TestValidateRoutingConfig(t *testing.T) {
	def := types.SopDefinition{
		Nodes: []types.SopNode{
			{ID: "a", Type: types.SopNodeTypeScript, Script: "echo a"},
			{ID: "b", Type: types.SopNodeTypeScript, Script: "echo b"},
		},
		Edges: []types.SopEdge{
			{ID: "e1", Source: "a", Target: "b", When: "route:x"},
			{ID: "e2", Source: "a", Target: "b", When: "route:x"},
			{ID: "e3", Source: "a", Target: "b", When: "default"},
			{ID: "e4", Source: "a", Target: "b", When: "default"},
			{ID: "e5", Source: "a", Target: "b", When: "weird"},
		},
	}
	errs := ValidateDefinition(&def, true)
	joined := ""
	for _, e := range errs {
		joined += e + "\n"
	}
	require.Contains(t, joined, "重复出现在多条出边")
	require.Contains(t, joined, "多条默认分支连线")
	require.Contains(t, joined, "不认识")
}

// 同一对节点间的多条条件边必须各有唯一 id，撞 id 会让前端画布合并边、编辑串线。
func TestValidateDuplicateEdgeIDs(t *testing.T) {
	def := types.SopDefinition{
		Nodes: []types.SopNode{
			{ID: "a", Type: types.SopNodeTypeScript, Script: "echo a"},
			{ID: "b", Type: types.SopNodeTypeScript, Script: "echo b"},
		},
		Edges: []types.SopEdge{
			{ID: "a->b", Source: "a", Target: "b", When: "route:x"},
			{ID: "a->b", Source: "a", Target: "b", When: "default"},
		},
	}
	errs := ValidateDefinition(&def, true)
	joined := ""
	for _, e := range errs {
		joined += e + "\n"
	}
	require.Contains(t, joined, "连线编号「a->b」重复")
}
