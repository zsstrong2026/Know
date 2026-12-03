package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
)

// newJudgeWorkspace 造一个只含 out/<node> 目录的最小工作区。
func newJudgeWorkspace(t *testing.T, nodeID, file, content string) *Workspace {
	t.Helper()
	root := t.TempDir()
	outDir := filepath.Join(root, "out", nodeID)
	require.NoError(t, os.MkdirAll(outDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(outDir, file), []byte(content), 0o644))
	return &Workspace{Root: root, OutDir: filepath.Join(root, "out")}
}

func judgeNode() *types.SopNode {
	return &types.SopNode{
		ID: "n1", Name: "分析步骤", Type: types.SopNodeTypeAgent,
		TaskPrompt:         "写完实施方案",
		AcceptanceCriteria: []string{"给出至少 3 个建议"},
		ArtifactOutputs: []types.SopArtifactOutput{{
			Name: "报告", Path: "out/n1/report.md", MediaType: types.SopMediaMarkdown, Required: true,
		}},
	}
}

func TestJudgeContentFillsEvidence(t *testing.T) {
	ws := newJudgeWorkspace(t, "n1", "report.md", "# 报告\n1. 建议一")
	e := NewEngine(Deps{ContentJudge: func(_ context.Context, req ContentJudgeRequest) (ContentJudgeResult, error) {
		require.Len(t, req.Criteria, 1, "判据应原样传给判定器")
		require.Len(t, req.Samples, 1, "文本类且 judge 默认开启的产物应被采集")
		require.Contains(t, req.Samples[0].Text, "建议一")
		return ContentJudgeResult{Failures: []string{"给出至少 3 个建议：只有 1 个"}}, nil
	}})
	ev := GateEvidence{Reported: types.SopGatePass}
	e.judgeContent(context.Background(), &types.SopRun{TenantID: 1}, judgeNode(), ws, &ev)
	require.True(t, ev.ContentChecked)
	require.Len(t, ev.ContentFailures, 1)
	verdict, reason := DecideGate(ev)
	require.Equal(t, types.SopGateRework, verdict)
	require.Contains(t, reason, "给出至少 3 个建议")
}

// 判定器报错时放行并留说明（Q8：校验能力缺失不能卡死流程）。
func TestJudgeContentErrorFallsThrough(t *testing.T) {
	ws := newJudgeWorkspace(t, "n1", "report.md", "# 报告")
	e := NewEngine(Deps{ContentJudge: func(context.Context, ContentJudgeRequest) (ContentJudgeResult, error) {
		return ContentJudgeResult{}, errors.New("模型超时")
	}})
	ev := GateEvidence{Reported: types.SopGatePass}
	e.judgeContent(context.Background(), &types.SopRun{TenantID: 1}, judgeNode(), ws, &ev)
	verdict, _ := DecideGate(ev)
	require.Equal(t, types.SopGatePass, verdict)
	require.Contains(t, GateReasonWithNote(verdict, "", ev.ContentNote), "模型超时")
}

// 没有判据时不调用判定器，也不算做过内容校验。
func TestJudgeContentSkippedWithoutCriteria(t *testing.T) {
	ws := newJudgeWorkspace(t, "n1", "report.md", "# 报告")
	called := false
	e := NewEngine(Deps{ContentJudge: func(context.Context, ContentJudgeRequest) (ContentJudgeResult, error) {
		called = true
		return ContentJudgeResult{Pass: true}, nil
	}})
	node := judgeNode()
	node.AcceptanceCriteria = nil
	ev := GateEvidence{Reported: types.SopGatePass}
	e.judgeContent(context.Background(), &types.SopRun{TenantID: 1}, node, ws, &ev)
	require.False(t, called)
	require.False(t, ev.ContentChecked)
	require.Empty(t, ev.ContentNote)
}

// 交付物被显式关闭 judge 时不会被采集。
func TestCollectContentSamplesRespectsJudgeFlag(t *testing.T) {
	ws := newJudgeWorkspace(t, "n1", "report.md", "# 报告")
	node := judgeNode()
	off := false
	node.ArtifactOutputs[0].Judge = &off
	samples, note := CollectContentSamples(ws, node)
	require.Empty(t, samples)
	require.NotEmpty(t, note, "无样本时应给出跳过说明")
}
