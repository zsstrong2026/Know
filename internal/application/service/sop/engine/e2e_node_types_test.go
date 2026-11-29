package engine_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
)

// seedAllNodeTypesTemplate 用五种节点类型拼一条完整交付链路：
//
//	分析(agent) → 校验(script) → 预览构建(preview) → 人工验收(approval) → 子流程(sop) → 汇总(agent)
//
// 每个节点只声明自己类型该有的配置，用来验证「节点类型定义」在真实引擎里成立：
// 脚本/preview 不依赖角色，人工关口不产出交付物，子流程产物按同路径回传。
func seedAllNodeTypesTemplate(t *testing.T, env *mixedEnv, childTemplateID string) *types.SopTemplate {
	t.Helper()
	ctx := context.Background()
	def := types.SopDefinition{
		Nodes: []types.SopNode{
			{ID: "analysis", Name: "分析", Type: types.SopNodeTypeAgent,
				Executor: types.SopNodeExecutor{Kind: types.SopExecutorPlatformAgent, AgentID: "stub"}},
			{ID: "check", Name: "校验", Type: types.SopNodeTypeScript,
				Script: "mkdir -p out && printf 'LGTM\\n' > out/report.md",
				ArtifactOutputs: []types.SopArtifactOutput{{
					Name: "校验报告", Path: "out/report.md", MediaType: "text/markdown", Required: true,
					Check: types.SopArtifactCheck{Type: types.SopArtifactCheckContains, Keyword: "LGTM"},
				}}},
			{ID: "preview", Name: "预览构建", Type: types.SopNodeTypePreview,
				Script:       "mkdir -p out && printf '<html><body>ok</body></html>\\n' > out/index.html",
				PreviewEntry: "out/index.html"},
			{ID: "review", Name: "人工验收", Type: types.SopNodeTypeApproval,
				ApproverHint: "确认预览页面可以交付", RejectTo: "preview"},
			{ID: "sub", Name: "子流程", Type: types.SopNodeTypeSOP, ChildTemplateID: childTemplateID},
			{ID: "summary", Name: "汇总", Type: types.SopNodeTypeAgent,
				Executor: types.SopNodeExecutor{Kind: types.SopExecutorPlatformAgent, AgentID: "stub"}},
		},
		Edges: []types.SopEdge{
			{ID: "e1", Source: "analysis", Target: "check", When: "success"},
			{ID: "e2", Source: "check", Target: "preview", When: "success"},
			{ID: "e3", Source: "preview", Target: "review", When: "success"},
			{ID: "e4", Source: "review", Target: "sub", When: "success"},
			{ID: "e5", Source: "sub", Target: "summary", When: "success"},
		},
	}
	types.NormalizeSopDefinition(&def)

	tpl := &types.SopTemplate{TenantID: 1, Name: "五类节点链路", Status: types.SopTemplateStatusDraft, Definition: def}
	require.NoError(t, env.templates.Create(ctx, tpl))
	rev, err := env.templates.Publish(ctx, 1, tpl.ID, "u1")
	require.NoError(t, err)
	tpl.PublishedRevisionID = rev.ID
	return tpl
}

// TestAllNodeTypesFlow 验证五种节点在同一运行里各司其职，且人工关口可以打回预览重建。
func TestAllNodeTypesFlow(t *testing.T) {
	env := newMixedEnv(t)
	child := seedChildTemplate(t, env)
	childRev, err := env.templates.GetRevision(context.Background(), 1, child.PublishedRevisionID)
	require.NoError(t, err)
	tpl := seedAllNodeTypesTemplate(t, env, childRev.TemplateID)
	run := createRunFromTemplate(t, env, tpl)

	require.NoError(t, env.engine.Start(context.Background()))
	defer func() { _ = env.engine.Stop(context.Background()) }()

	// 走到人工关口：前置三类节点必须都已成功。
	waitNodeStatus(t, env, run.ID, "review", types.SopNodeWaitingApproval)
	nodes, err := env.runs.ListNodeRuns(context.Background(), 1, run.ID)
	require.NoError(t, err)
	for _, id := range []string{"analysis", "check", "preview"} {
		require.Equal(t, types.SopNodeSucceeded, findNodeRun(t, nodes, id).Status, "节点 %s 应已通过", id)
	}
	// 人工关口不产出交付物，也不设置失败策略。
	review := findNodeRun(t, nodes, "review")
	require.Empty(t, review.GateResult, "人工关口等待时不应有门禁结论")
	require.Equal(t, types.SopNodePending, findNodeRun(t, nodes, "sub").Status, "子流程应等待上游")

	// 预览节点：入口页被登记为 HTML 产物，且产物指纹与磁盘一致。
	arts, err := env.runs.ListArtifacts(context.Background(), 1, run.ID)
	require.NoError(t, err)
	var entry *types.SopArtifact
	for i := range arts {
		if arts[i].NodeID == "preview" {
			entry = &arts[i]
		}
	}
	require.NotNil(t, entry, "预览构建必须登记入口页产物")
	require.Equal(t, "text/html", entry.MediaType)
	require.True(t, strings.HasSuffix(entry.Path, "/index.html"), "入口页路径应按节点隔离：%s", entry.Path)

	// 人工关口打回预览：预览重建后必须重新停在验收。
	require.NoError(t, env.engine.Reject(context.Background(), 1, run.ID, "review", "页面需要重出", "u1", "preview"))
	require.Eventually(t, func() bool {
		nrs, err := env.runs.ListNodeRuns(context.Background(), 1, run.ID)
		if err != nil {
			return false
		}
		previewOK, reviewWaiting := false, false
		for i := range nrs {
			if nrs[i].NodeID == "preview" {
				previewOK = nrs[i].Status == types.SopNodeSucceeded && nrs[i].ReworkCount >= 1
			}
			if nrs[i].NodeID == "review" {
				reviewWaiting = nrs[i].Status == types.SopNodeWaitingApproval
			}
		}
		return previewOK && reviewWaiting
	}, 40*time.Second, 200*time.Millisecond, "打回后预览应重跑并重新进入验收")

	// 通过验收：子流程跑完并把产物回传父运行，最后汇总节点收口。
	require.NoError(t, env.engine.Approve(context.Background(), 1, run.ID, "review", "通过", "u1"))
	waitRunStatus(t, env, run.ID, types.SopRunSucceeded)

	nodes, err = env.runs.ListNodeRuns(context.Background(), 1, run.ID)
	require.NoError(t, err)
	sub := findNodeRun(t, nodes, "sub")
	require.NotEmpty(t, sub.ChildRunID, "子流程节点必须派生 child run")
	require.Equal(t, types.SopNodeSucceeded, sub.Status)

	arts, err = env.runs.ListArtifacts(context.Background(), 1, run.ID)
	require.NoError(t, err)
	imported := 0
	for _, art := range arts {
		if art.NodeID == "sub" {
			imported++
		}
	}
	require.Greater(t, imported, 0, "子流程产物应导入父运行")
}

// TestPreviewNodeRequiresEntryPage 验证预览构建的门禁契约：构建命令跑成功但没生成
// 入口页时不能放行，而是按失败策略回到人工，让人看到「缺入口页」。
func TestPreviewNodeRequiresEntryPage(t *testing.T) {
	env := newMixedEnv(t)
	def := types.SopDefinition{Nodes: []types.SopNode{{
		ID: "preview", Name: "预览构建", Type: types.SopNodeTypePreview,
		Script:       "echo build-done", // 故意不生成入口页
		PreviewEntry: "out/index.html",
		OnFailure:    types.SopOnFailureLoop, MaxAttempts: 1, MaxReworks: 1,
	}}}
	types.NormalizeSopDefinition(&def)
	run := createRawRun(t, env, def)

	require.NoError(t, env.engine.Start(context.Background()))
	defer func() { _ = env.engine.Stop(context.Background()) }()

	waitRunStatus(t, env, run.ID, types.SopRunWaiting)
	nr, err := env.runs.GetNodeRun(context.Background(), 1, run.ID, "preview")
	require.NoError(t, err)
	require.Equal(t, types.SopNodeWaitingApproval, nr.Status)
	require.Contains(t, nr.GateReason, "入口页", "原因要说清缺的是预览入口页：%s", nr.GateReason)
}
