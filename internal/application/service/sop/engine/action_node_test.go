package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
)

type stubActionExecutor struct {
	calls       []ActionRequest
	fileContent string
	readErr     error
}

func (s *stubActionExecutor) ExecuteAction(
	_ context.Context, req ActionRequest,
) (ActionOutcome, error) {
	s.calls = append(s.calls, req)
	// 验证上游产物物化到 inputs/<上游节点>/ 里可读
	matches, _ := filepath.Glob(filepath.Join(req.InputsDir, "*", "report.md"))
	if len(matches) == 0 {
		s.readErr = os.ErrNotExist
	} else if data, err := os.ReadFile(matches[0]); err == nil {
		s.fileContent = string(data)
	} else {
		s.readErr = err
	}
	return ActionOutcome{
		Output: "已执行动作", GateResult: types.SopGatePass,
		Evidence: &types.SopNodeEvidence{
			Type: types.SopActionTypeNotify, Summary: "通知 1 位成员", Status: "succeeded",
			ExternalID: "ext-1", At: time.Now(),
		},
	}, nil
}

// action 节点端到端：脚本节点读取运行输入环境变量生成报告 → action 节点拿到物化产物 →
// 运行成功且节点运行记录带结构化 evidence。
func TestActionNodeEndToEnd(t *testing.T) {
	e, _, db := newTestEngine(t)
	ctx := context.Background()
	actionExec := &stubActionExecutor{}
	e.deps.Action = actionExec

	def := types.SopDefinition{
		Nodes: []types.SopNode{
			{ID: "inspect", Name: "生成报告", Type: types.SopNodeTypeScript,
				Script: "mkdir -p out && printf '# 巡检 %s\\n' \"${SOP_INPUT_PERIOD:-未知}\" > out/report.md",
				ArtifactOutputs: []types.SopArtifactOutput{{
					Name: "报告", Path: "out/report.md", MediaType: "text/markdown", Required: true,
					Check: types.SopArtifactCheck{Type: types.SopArtifactCheckExists},
				}}},
			{ID: "act", Name: "发送通知", Type: types.SopNodeTypeAction,
				Action: &types.SopNodeAction{Type: types.SopActionTypeNotify,
					Notify: &types.SopActionNotify{Title: "巡检完成"}}},
		},
		Edges: []types.SopEdge{{ID: "e1", Source: "inspect", Target: "act", When: "success"}},
	}
	types.NormalizeSopDefinition(&def)
	run := &types.SopRun{
		TenantID: 1, TemplateID: "tpl", WorkflowSnapshot: def, Status: types.SopRunQueued,
		Input: map[string]any{"period": "2026-W51"},
	}
	runs := repository.NewSopRunRepo(db)
	require.NoError(t, runs.CreateRun(ctx, run))
	require.NoError(t, e.TickOnce(ctx))
	for i := 0; i < 6; i++ {
		progressed, err := e.Advance(ctx, run.ID)
		require.NoError(t, err)
		if !progressed {
			break
		}
	}
	got, err := runs.GetRun(ctx, 1, run.ID)
	require.NoError(t, err)
	require.Equal(t, types.SopRunSucceeded, got.Status, got.Error)

	nrs, err := runs.ListNodeRuns(ctx, 1, run.ID)
	require.NoError(t, err)
	var act *types.SopNodeRun
	for i := range nrs {
		if nrs[i].NodeID == "act" {
			act = &nrs[i]
		}
	}
	require.NotNil(t, act)
	require.Equal(t, types.SopNodeSucceeded, act.Status)
	require.NotNil(t, act.Evidence, "action 节点必须写结构化 evidence")
	require.Equal(t, "ext-1", act.Evidence.ExternalID)
	require.Len(t, actionExec.calls, 1)
	require.NoError(t, actionExec.readErr, "inputs 目录：%s", actionExec.calls[0].InputsDir)
	require.Contains(t, actionExec.fileContent, "2026-W51", "脚本应能读到运行输入环境变量，上游产物应物化给 action")
}
