package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/types"
)

// decisionFiles 列某运行留痕目录下的决定文件（并发/原子性断言用）。
func decisionFiles(t *testing.T, dir string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, ".sop", "decisions", "*.md"))
	require.NoError(t, err)
	return matches
}

// waitingRun 造一条等待审批的运行：n1 处于 waiting_approval（已尝试 2 次）。
func waitingRun(t *testing.T, e *Engine, def types.SopDefinition) *types.SopRun {
	t.Helper()
	ctx := context.Background()
	run := &types.SopRun{
		TenantID: 1, Status: types.SopRunWaiting, WorkflowSnapshot: def, WorkspaceDir: t.TempDir(),
	}
	require.NoError(t, e.deps.Runs.CreateRun(ctx, run))
	require.NoError(t, e.deps.Runs.CreateNodeRun(ctx, &types.SopNodeRun{
		TenantID: 1, RunID: run.ID, NodeID: "n1", Status: types.SopNodeWaitingApproval, Attempt: 2,
	}))
	return run
}

func TestApproveWritesDecisionAndContinues(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	def := types.SopDefinition{Nodes: []types.SopNode{{ID: "n1", Type: "approval"}}}
	run := waitingRun(t, e, def)
	require.NoError(t, e.Approve(ctx, 1, run.ID, "n1", "同意上线", "张三"))
	nr, _ := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "n1")
	require.Equal(t, types.SopNodeSucceeded, nr.Status)
	require.Equal(t, types.SopGatePass, nr.GateResult)
	got, _ := e.deps.Runs.GetRun(ctx, 1, run.ID)
	require.Equal(t, types.SopRunRunning, got.Status)
	// decision.md 落盘且含审批人与产物哈希段
	matches, _ := filepath.Glob(filepath.Join(run.WorkspaceDir, ".sop", "decisions", "n1-*.md"))
	require.Len(t, matches, 1)
	body, _ := os.ReadFile(matches[0])
	require.Contains(t, string(body), "张三")
	require.Contains(t, string(body), "同意上线")
	require.Contains(t, string(body), "sha256")
}

func TestApproveRequiresWaitingApproval(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	run := waitingRun(t, e, types.SopDefinition{Nodes: []types.SopNode{{ID: "n1", Type: "approval"}}})
	require.NoError(t, e.Approve(ctx, 1, run.ID, "n1", "同意", "张三"))
	err := e.Approve(ctx, 1, run.ID, "n1", "再同意一次", "张三")
	require.Error(t, err)
	require.Contains(t, err.Error(), "不在等待审批")
	// 租户不匹配：既读不到运行也不得改状态。
	require.Error(t, e.Approve(ctx, 2, run.ID, "n1", "同意", "张三"))
}

func TestRejectApprovalResetsUpstream(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	def := types.SopDefinition{Nodes: []types.SopNode{
		{ID: "n0", Type: "agent", MaxReworks: 3},
		{ID: "n1", Type: "approval", RejectTo: "n0"},
	}, Edges: []types.SopEdge{{ID: "e1", Source: "n0", Target: "n1"}}}
	run := waitingRun(t, e, def)
	require.NoError(t, e.deps.Runs.CreateNodeRun(ctx, &types.SopNodeRun{
		TenantID: 1, RunID: run.ID, NodeID: "n0", Status: types.SopNodeSucceeded, Output: "old",
	}))
	require.NoError(t, e.Reject(ctx, 1, run.ID, "n1", "方案重做", "李四", ""))
	n0, _ := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "n0")
	require.Equal(t, types.SopNodePending, n0.Status)
	require.Empty(t, n0.Output)
	require.Equal(t, "方案重做", n0.Feedback)
	require.Equal(t, 1, n0.ReworkCount)
	n1, _ := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "n1")
	require.Equal(t, types.SopNodePending, n1.Status)
	got, _ := e.deps.Runs.GetRun(ctx, 1, run.ID)
	require.Equal(t, types.SopRunRunning, got.Status)
}

func TestRejectExplicitTargetWinsOverTemplate(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	def := types.SopDefinition{Nodes: []types.SopNode{
		{ID: "n0", Type: "agent"},
		{ID: "n2", Type: "agent"},
		{ID: "n1", Type: "approval", RejectTo: "n0"},
	}, Edges: []types.SopEdge{
		{ID: "e1", Source: "n0", Target: "n2"},
		{ID: "e2", Source: "n2", Target: "n1"},
	}}
	run := waitingRun(t, e, def)
	require.NoError(t, e.deps.Runs.CreateNodeRun(ctx, &types.SopNodeRun{
		TenantID: 1, RunID: run.ID, NodeID: "n0", Status: types.SopNodeSucceeded,
	}))
	require.NoError(t, e.deps.Runs.CreateNodeRun(ctx, &types.SopNodeRun{
		TenantID: 1, RunID: run.ID, NodeID: "n2", Status: types.SopNodeSucceeded,
	}))
	// 参数指定打回 n2（模板写的是 n0）：n2 与其下游 n1 重置，n0 不动。
	require.NoError(t, e.Reject(ctx, 1, run.ID, "n1", "就近打回", "李四", "n2"))
	n2, _ := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "n2")
	require.Equal(t, types.SopNodePending, n2.Status)
	require.Equal(t, "就近打回", n2.Feedback)
	n0, _ := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "n0")
	require.Equal(t, types.SopNodeSucceeded, n0.Status, "未指定的上游不得被重置")
}

func TestRejectExhaustedAgentNodeRestartsBudget(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	def := types.SopDefinition{Nodes: []types.SopNode{{ID: "n1", Type: "agent", OnFailure: "loop", MaxAttempts: 2}}}
	run := waitingRun(t, e, def) // n1 因重试耗尽 waiting_approval
	require.NoError(t, e.Reject(ctx, 1, run.ID, "n1", "按新口径重来", "王五", ""))
	nr, _ := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "n1")
	require.Equal(t, types.SopNodePending, nr.Status)
	require.Equal(t, 0, nr.Attempt) // 人工打回重置自动重试预算
	require.Equal(t, "按新口径重来", nr.Feedback)
	got, _ := e.deps.Runs.GetRun(ctx, 1, run.ID)
	require.Equal(t, types.SopRunRunning, got.Status)
}

func TestRejectApprovalWithoutTargetIsRejected(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	def := types.SopDefinition{Nodes: []types.SopNode{{ID: "n1", Type: "approval"}}}
	run := waitingRun(t, e, def)
	err := e.Reject(ctx, 1, run.ID, "n1", "不行", "李四", "")
	require.Error(t, err)
	require.Contains(t, err.Error(), "请选择打回哪一步")
	// 拒绝失败不改状态：节点仍在等待审批。
	nr, _ := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "n1")
	require.Equal(t, types.SopNodeWaitingApproval, nr.Status)
}

func TestRejectExhaustedTargetGoesWaiting(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	def := types.SopDefinition{Nodes: []types.SopNode{
		{ID: "n0", Type: "agent", MaxReworks: 1},
		{ID: "n1", Type: "approval", RejectTo: "n0"},
	}, Edges: []types.SopEdge{{ID: "e1", Source: "n0", Target: "n1"}}}
	run := waitingRun(t, e, def)
	require.NoError(t, e.deps.Runs.CreateNodeRun(ctx, &types.SopNodeRun{
		TenantID: 1, RunID: run.ID, NodeID: "n0", Status: types.SopNodeSucceeded, ReworkCount: 1,
	}))
	require.NoError(t, e.Reject(ctx, 1, run.ID, "n1", "再改一次也不行", "李四", ""))
	n0, _ := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "n0")
	require.Equal(t, types.SopNodeWaitingApproval, n0.Status, "返工次数用尽转人工")
	require.Equal(t, 2, n0.ReworkCount)
	got, _ := e.deps.Runs.GetRun(ctx, 1, run.ID)
	require.Equal(t, types.SopRunWaiting, got.Status)
}

func TestReworkCurrentKeepsNodeAndResetsBudget(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	def := types.SopDefinition{Nodes: []types.SopNode{{ID: "n1", Type: "approval"}}}
	run := waitingRun(t, e, def)
	require.NoError(t, e.ReworkCurrent(ctx, 1, run.ID, "n1", "补充：优先移动端", "赵六"))
	nr, _ := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "n1")
	require.Equal(t, types.SopNodePending, nr.Status)
	require.Equal(t, 0, nr.Attempt)
	require.Equal(t, "补充：优先移动端", nr.Feedback)
	got, _ := e.deps.Runs.GetRun(ctx, 1, run.ID)
	require.Equal(t, types.SopRunRunning, got.Status)
	require.Len(t, got.HumanContext, 1) // 补充信息同时进人工上下文
}

func TestTerminateFailsRun(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	def := types.SopDefinition{Nodes: []types.SopNode{
		{ID: "n1", Type: "approval"},
		{ID: "n2", Type: "agent"},
	}}
	run := waitingRun(t, e, def)
	require.NoError(t, e.deps.Runs.CreateNodeRun(ctx, &types.SopNodeRun{
		TenantID: 1, RunID: run.ID, NodeID: "n2", Status: types.SopNodePending,
	}))
	require.NoError(t, e.Terminate(ctx, 1, run.ID, "n1", "需求取消", "王五"))
	nr, _ := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "n1")
	require.Equal(t, types.SopNodeFailed, nr.Status)
	require.Contains(t, nr.Error, "人工终止")
	got, _ := e.deps.Runs.GetRun(ctx, 1, run.ID)
	require.Equal(t, types.SopRunFailed, got.Status)
	require.Contains(t, got.Error, "需求取消")
	require.NotNil(t, got.FinishedAt)
	// 未开始的节点被收口为 skipped。
	n2, _ := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "n2")
	require.Equal(t, types.SopNodeSkipped, n2.Status)
}

func TestRetryFailedRun(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	def := types.SopDefinition{Nodes: []types.SopNode{{ID: "n1", Type: "agent"}}}
	run := &types.SopRun{TenantID: 1, Status: types.SopRunFailed, WorkflowSnapshot: def, Error: "boom"}
	require.NoError(t, e.deps.Runs.CreateRun(ctx, run))
	require.NoError(t, e.deps.Runs.CreateNodeRun(ctx, &types.SopNodeRun{
		TenantID: 1, RunID: run.ID, NodeID: "n1", Status: types.SopNodeFailed, Attempt: 3, Error: "boom",
	}))
	require.NoError(t, e.Retry(ctx, 1, run.ID))
	got, _ := e.deps.Runs.GetRun(ctx, 1, run.ID)
	require.Equal(t, types.SopRunQueued, got.Status)
	require.Empty(t, got.Error)
	require.Nil(t, got.FinishedAt)
	nr, _ := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "n1")
	require.Equal(t, types.SopNodePending, nr.Status)
	require.Equal(t, 0, nr.Attempt)
}

// 重试必须把失败收口时标成 skipped 的下游节点拉回 pending，并清理待重跑节点的旧产物。
func TestRetryResetsSkippedNodesAndClearsArtifacts(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	def := types.SopDefinition{
		Nodes: []types.SopNode{
			{ID: "a", Type: "agent"},
			{ID: "b", Type: "agent"},
			{ID: "c", Type: "agent"},
		},
		Edges: []types.SopEdge{
			{ID: "e1", Source: "a", Target: "b"},
			{ID: "e2", Source: "b", Target: "c"},
		},
	}
	run := &types.SopRun{TenantID: 1, Status: types.SopRunFailed, WorkflowSnapshot: def, Error: "boom"}
	require.NoError(t, e.deps.Runs.CreateRun(ctx, run))
	for _, nr := range []*types.SopNodeRun{
		{TenantID: 1, RunID: run.ID, NodeID: "a", Status: types.SopNodeSucceeded, Attempt: 1},
		{TenantID: 1, RunID: run.ID, NodeID: "b", Status: types.SopNodeFailed, Attempt: 2, Error: "boom"},
		{TenantID: 1, RunID: run.ID, NodeID: "c", Status: types.SopNodeSkipped},
	} {
		require.NoError(t, e.deps.Runs.CreateNodeRun(ctx, nr))
	}
	require.NoError(t, e.deps.Runs.CreateArtifact(ctx, &types.SopArtifact{
		TenantID: 1, RunID: run.ID, NodeID: "a", Name: "上游产物", Path: "out/a/a.md",
	}))
	require.NoError(t, e.deps.Runs.CreateArtifact(ctx, &types.SopArtifact{
		TenantID: 1, RunID: run.ID, NodeID: "b", Name: "失败重试节点旧产物", Path: "out/b/b.md",
	}))

	require.NoError(t, e.Retry(ctx, 1, run.ID))

	na, _ := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "a")
	require.Equal(t, types.SopNodeSucceeded, na.Status, "已成功节点保留结果")
	nb, _ := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "b")
	require.Equal(t, types.SopNodePending, nb.Status)
	require.Equal(t, 0, nb.Attempt)
	nc, _ := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "c")
	require.Equal(t, types.SopNodePending, nc.Status, "skipped 下游节点必须回到 pending")

	arts, err := e.deps.Runs.ListArtifacts(ctx, 1, run.ID)
	require.NoError(t, err)
	require.Len(t, arts, 1, "只保留已成功节点的产物")
	require.Equal(t, "a", arts[0].NodeID)
}

func TestRetryRejectsNonTerminalRun(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	run := &types.SopRun{TenantID: 1, Status: types.SopRunRunning}
	require.NoError(t, e.deps.Runs.CreateRun(ctx, run))
	err := e.Retry(ctx, 1, run.ID)
	require.Error(t, err)
	require.Contains(t, err.Error(), "失败或已取消")
}

func TestCancelInactiveRun(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	run := &types.SopRun{
		TenantID: 1, Status: types.SopRunPaused,
		WorkflowSnapshot: types.SopDefinition{Nodes: []types.SopNode{{ID: "n1", Type: "agent"}}},
	}
	require.NoError(t, e.deps.Runs.CreateRun(ctx, run))
	require.NoError(t, e.deps.Runs.CreateNodeRun(ctx, &types.SopNodeRun{
		TenantID: 1, RunID: run.ID, NodeID: "n1", Status: types.SopNodePending,
	}))
	require.NoError(t, e.Cancel(ctx, 1, run.ID))
	got, _ := e.deps.Runs.GetRun(ctx, 1, run.ID)
	require.Equal(t, types.SopRunCancelled, got.Status)
	require.NotNil(t, got.FinishedAt)
	nr, _ := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "n1")
	require.Equal(t, types.SopNodeCancelled, nr.Status)
}

func TestPauseResumeFlags(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	run := &types.SopRun{TenantID: 1, Status: types.SopRunRunning}
	require.NoError(t, e.deps.Runs.CreateRun(ctx, run))
	require.NoError(t, e.Pause(ctx, 1, run.ID))
	got, _ := e.deps.Runs.GetRun(ctx, 1, run.ID)
	require.True(t, got.PauseRequested)
	got.Status = types.SopRunPaused
	require.NoError(t, e.deps.Runs.UpdateRun(ctx, got))
	require.NoError(t, e.Resume(ctx, 1, run.ID))
	got, _ = e.deps.Runs.GetRun(ctx, 1, run.ID)
	require.Equal(t, types.SopRunQueued, got.Status)
	require.False(t, got.PauseRequested)
	// 非运行中不可暂停；非暂停态不可恢复。
	require.Error(t, e.Pause(ctx, 1, run.ID))
	require.Error(t, e.Resume(ctx, 1, run.ID))
}

func TestAddHumanContextAppends(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	run := &types.SopRun{TenantID: 1, Status: types.SopRunRunning}
	require.NoError(t, e.deps.Runs.CreateRun(ctx, run))
	require.NoError(t, e.AddHumanContext(ctx, 1, run.ID, "优先移动端", "manual", "n1"))
	got, _ := e.deps.Runs.GetRun(ctx, 1, run.ID)
	require.Len(t, got.HumanContext, 1)
	require.Equal(t, "优先移动端", got.HumanContext[0].Text)
	require.Equal(t, "n1", got.HumanContext[0].NodeID)
	require.Equal(t, "manual", got.HumanContext[0].Source)
}

// fakeNodeUpdatedAt 直接改库里的 updated_at（UpdateNodeRun 会刷新它为 now，
// 伪造「久等」只能绕开列白名单直接写库）。
func fakeNodeUpdatedAt(t *testing.T, e *Engine, db *gorm.DB, runID, nodeID string, at time.Time) {
	t.Helper()
	nr, err := e.deps.Runs.GetNodeRun(context.Background(), 1, runID, nodeID)
	require.NoError(t, err)
	require.NoError(t, db.Model(&types.SopNodeRun{}).
		Where("id = ?", nr.ID).Update("updated_at", at).Error)
}

func TestApprovalTimeoutSweepFailsRun(t *testing.T) {
	e, _, db := newTestEngine(t)
	ctx := context.Background()
	def := types.SopDefinition{Nodes: []types.SopNode{{
		ID: "n1", Type: "approval", ApprovalTimeoutHours: 1, ApprovalTimeoutAction: "fail",
	}}}
	run := waitingRun(t, e, def)
	fakeNodeUpdatedAt(t, e, db, run.ID, "n1", time.Now().Add(-2*time.Hour))
	require.NoError(t, e.TickOnce(ctx))
	got, _ := e.deps.Runs.GetRun(ctx, 1, run.ID)
	require.Equal(t, types.SopRunFailed, got.Status)
	require.Contains(t, got.Error, "审批超时")
	matches, _ := filepath.Glob(filepath.Join(run.WorkspaceDir, ".sop", "decisions", "n1-*.md"))
	require.Len(t, matches, 1, "超时终止同样要留痕")
}

func TestApprovalDefaultWaitsForever(t *testing.T) {
	e, _, db := newTestEngine(t)
	ctx := context.Background()
	def := types.SopDefinition{Nodes: []types.SopNode{{ID: "n1", Type: "approval"}}} // 无超时配置=无限等待
	run := waitingRun(t, e, def)
	fakeNodeUpdatedAt(t, e, db, run.ID, "n1", time.Now().Add(-30*24*time.Hour))
	require.NoError(t, e.TickOnce(ctx))
	got, _ := e.deps.Runs.GetRun(ctx, 1, run.ID)
	require.Equal(t, types.SopRunWaiting, got.Status) // 人不在就停着（spec §6）
}

func TestApprovalTimeoutNotifyReminderOnce(t *testing.T) {
	e, _, db := newTestEngine(t)
	var kinds []string
	e.deps.Notify = func(_ context.Context, _ uint64, kind, _, _, _ string) { kinds = append(kinds, kind) }
	ctx := context.Background()
	def := types.SopDefinition{Nodes: []types.SopNode{{
		ID: "n1", Type: "approval", ApprovalTimeoutHours: 1, ApprovalTimeoutAction: "notify",
	}}}
	run := waitingRun(t, e, def)
	fakeNodeUpdatedAt(t, e, db, run.ID, "n1", time.Now().Add(-2*time.Hour))
	require.NoError(t, e.TickOnce(ctx))
	require.NoError(t, e.TickOnce(ctx)) // 第二轮不重复提醒
	got, _ := e.deps.Runs.GetRun(ctx, 1, run.ID)
	require.Equal(t, types.SopRunWaiting, got.Status)
	require.Equal(t, []string{"sop_approval"}, kinds)
}

// 审批超时：先提醒指定审批人，再等一个同样周期仍未处理才一级升级通知；只通知不代批。
func TestApprovalTimeoutEscalatesToConfiguredRecipients(t *testing.T) {
	e, _, db := newTestEngine(t)
	var kinds []string
	var recipients [][]string
	e.deps.Notify = func(_ context.Context, _ uint64, kind, _, _, _ string) { kinds = append(kinds, kind) }
	e.deps.NotifyUsers = func(_ context.Context, _ uint64, userIDs []string, kind, _, _, _ string) {
		kinds = append(kinds, kind)
		recipients = append(recipients, userIDs)
	}
	ctx := context.Background()
	def := types.SopDefinition{Nodes: []types.SopNode{{
		ID: "n1", Type: "approval", ApprovalTimeoutHours: 1,
		ApproverUserIDs: []string{"u-approver"}, EscalateTo: []string{"u-boss"},
	}}}
	run := waitingRun(t, e, def)

	// 超过一个周期但未超过两个周期：只提醒审批人，不升级
	fakeNodeUpdatedAt(t, e, db, run.ID, "n1", time.Now().Add(-90*time.Minute))
	require.NoError(t, e.TickOnce(ctx))
	require.Equal(t, []string{"sop_approval"}, kinds)

	// 超过两个周期：补发一级升级通知
	fakeNodeUpdatedAt(t, e, db, run.ID, "n1", time.Now().Add(-3*time.Hour))
	require.NoError(t, e.TickOnce(ctx))
	require.NoError(t, e.TickOnce(ctx)) // 第三轮不重复提醒/升级
	require.Equal(t, []string{"sop_approval", "sop_approval_escalation"}, kinds)
	require.Equal(t, [][]string{{"u-approver"}, {"u-boss"}}, recipients)

	got, _ := e.deps.Runs.GetRun(ctx, 1, run.ID)
	require.Equal(t, types.SopRunWaiting, got.Status, "升级只通知，不能自动通过或终止")
	nr, _ := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "n1")
	require.Equal(t, types.SopNodeWaitingApproval, nr.Status)
}

// 未配置审批人时，超时提醒退回运行创建者（仍走 NotifyUsers 精确投递）。
func TestApprovalTimeoutReminderFallsBackToCreator(t *testing.T) {
	e, _, db := newTestEngine(t)
	var recipients [][]string
	e.deps.NotifyUsers = func(_ context.Context, _ uint64, userIDs []string, kind, _, _, _ string) {
		require.Equal(t, "sop_approval", kind)
		recipients = append(recipients, userIDs)
	}
	ctx := context.Background()
	run := waitingRun(t, e, types.SopDefinition{Nodes: []types.SopNode{{
		ID: "n1", Type: "approval", ApprovalTimeoutHours: 1,
	}}})
	require.NoError(t, db.Model(&types.SopRun{}).
		Where("id = ?", run.ID).Update("created_by", "u-creator").Error)
	fakeNodeUpdatedAt(t, e, db, run.ID, "n1", time.Now().Add(-2*time.Hour))
	require.NoError(t, e.TickOnce(ctx))
	require.Equal(t, [][]string{{"u-creator"}}, recipients)
}

// 重启后 waiting 运行必须被接回推进（没人审批的 waiting 不会经 ClaimDue 认领）。
func TestResumeWaitingAfterRestart(t *testing.T) {
	e, _, _ := newTestEngine(t)
	e.deps.DisableRunLoop = false
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.mu.Lock()
	e.ctx, e.cancel = ctx, cancel
	e.mu.Unlock()
	defer func() {
		cancel()
		require.Eventually(t, func() bool { return e.activeCount() == 0 },
			5*time.Second, 20*time.Millisecond, "推进协程未退出")
	}()

	def := types.SopDefinition{Nodes: []types.SopNode{{ID: "n1", Type: "approval"}}}
	run := waitingRun(t, e, def)
	require.Equal(t, 0, e.activeCount())
	require.NoError(t, e.TickOnce(ctx))
	require.Eventually(t, func() bool { return e.activeCount() == 1 },
		5*time.Second, 20*time.Millisecond, "waiting 运行未被接回推进")
	require.True(t, e.isActive(run.ID))
}

// ---- review 修复：终态运行拒绝操作 / 状态重算 / CAS / 目标校验 / 原子留痕 ----

// 终态运行上的审批操作必须报错且不改变运行状态（不允许把 failed 复活成 running）。
func TestApproveOnFailedRunRejected(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	run := waitingRun(t, e, types.SopDefinition{Nodes: []types.SopNode{{ID: "n1", Type: "approval"}}})
	run.Status = types.SopRunFailed
	run.Error = "boom"
	require.NoError(t, e.deps.Runs.UpdateRun(ctx, run))

	for name, fn := range map[string]func() error{
		"approve":   func() error { return e.Approve(ctx, 1, run.ID, "n1", "同意", "张三") },
		"reject":    func() error { return e.Reject(ctx, 1, run.ID, "n1", "打回", "张三", "") },
		"rework":    func() error { return e.ReworkCurrent(ctx, 1, run.ID, "n1", "补充", "张三") },
		"terminate": func() error { return e.Terminate(ctx, 1, run.ID, "n1", "终止", "张三") },
	} {
		err := fn()
		require.Error(t, err, name+" 必须拒绝终态运行")
		require.Contains(t, err.Error(), "运行已结束", name)
	}
	got, err := e.deps.Runs.GetRun(ctx, 1, run.ID)
	require.NoError(t, err)
	require.Equal(t, types.SopRunFailed, got.Status)
	require.Equal(t, "boom", got.Error)
	require.Nil(t, got.FinishedAt, "终态守卫不得触发收口副作用")
	nr, err := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "n1")
	require.NoError(t, err)
	require.Equal(t, types.SopNodeWaitingApproval, nr.Status)
	require.Empty(t, decisionFiles(t, run.WorkspaceDir), "被拒绝的操作不得留痕")
}

// 并行等待审批：通过其中一个分支后，另一个仍在等待 → 运行必须停在 waiting。
func TestApproveOneBranchKeepsRunWaiting(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	def := types.SopDefinition{Nodes: []types.SopNode{
		{ID: "n1", Type: "approval"}, {ID: "n2", Type: "approval"},
	}}
	run := waitingRun(t, e, def)
	require.NoError(t, e.deps.Runs.CreateNodeRun(ctx, &types.SopNodeRun{
		TenantID: 1, RunID: run.ID, NodeID: "n2", Status: types.SopNodeWaitingApproval,
	}))
	require.NoError(t, e.Approve(ctx, 1, run.ID, "n1", "同意", "张三"))
	got, err := e.deps.Runs.GetRun(ctx, 1, run.ID)
	require.NoError(t, err)
	require.Equal(t, types.SopRunWaiting, got.Status, "另一个分支仍在等待，运行不得回 running")

	// 两个都处理完后才回 running。
	require.NoError(t, e.Approve(ctx, 1, run.ID, "n2", "同意", "张三"))
	got, err = e.deps.Runs.GetRun(ctx, 1, run.ID)
	require.NoError(t, err)
	require.Equal(t, types.SopRunRunning, got.Status)
}

// 写错的打回目标：报错且不落任何决定文件、不改节点状态。
func TestRejectBogusTargetNoDecisionFile(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	def := types.SopDefinition{Nodes: []types.SopNode{
		{ID: "n0", Type: "agent"}, {ID: "n1", Type: "approval", RejectTo: "n0"},
		{ID: "n2", Type: "agent"},
	}, Edges: []types.SopEdge{{ID: "e1", Source: "n0", Target: "n1"}}}
	run := waitingRun(t, e, def)
	require.NoError(t, e.deps.Runs.CreateNodeRun(ctx, &types.SopNodeRun{
		TenantID: 1, RunID: run.ID, NodeID: "n0", Status: types.SopNodeSucceeded,
	}))
	require.NoError(t, e.deps.Runs.CreateNodeRun(ctx, &types.SopNodeRun{
		TenantID: 1, RunID: run.ID, NodeID: "n2", Status: types.SopNodePending,
	}))

	err := e.Reject(ctx, 1, run.ID, "n1", "打回", "李四", "no-such-node")
	require.Error(t, err)
	require.Contains(t, err.Error(), "打回目标不存在")
	// 目标存在但不是上游（n2 在 n1 下游）：同样拒绝。
	err = e.Reject(ctx, 1, run.ID, "n1", "打回", "李四", "n2")
	require.Error(t, err)
	require.Contains(t, err.Error(), "上游")

	require.Empty(t, decisionFiles(t, run.WorkspaceDir), "被拒绝的打回不得留痕")
	nr, err := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "n1")
	require.NoError(t, err)
	require.Equal(t, types.SopNodeWaitingApproval, nr.Status)
}

// 两个审批并发抢同一节点：CAS 保证恰好一个成功、恰好一份决定文件。
func TestConcurrentApproveSingleDecision(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	run := waitingRun(t, e, types.SopDefinition{Nodes: []types.SopNode{{ID: "n1", Type: "approval"}}})

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = e.Approve(ctx, 1, run.ID, "n1", "同意", "审批人")
		}(i)
	}
	wg.Wait()

	okCount := 0
	for _, err := range errs {
		if err == nil {
			okCount++
			continue
		}
		// 落败方有两条合法路径：若慢一步走到 CAS 才输，得到「已被处理」；
		// 若在 loadApprovalTarget 阶段就撞上对方写好的终态，得到「不在等待审批」。
		// 两者都说明 CAS 生效，断言不能只认其中一种文案。
		msg := err.Error()
		require.True(t,
			strings.Contains(msg, "已被处理") || strings.Contains(msg, "不在等待审批"),
			"落败方应提示已被处理或已不在等待审批，实际：%s", msg)
	}
	require.Equal(t, 1, okCount, "并发审批只能有一个成功")
	require.Len(t, decisionFiles(t, run.WorkspaceDir), 1, "并发审批只落一份决定文件")
}

// 崩溃在「已置取消标记、未收口」之间：推进循环读到标记必须收口为 cancelled。
func TestDriveRunObservesCancelRequested(t *testing.T) {
	e, _, _ := newTestEngine(t)
	ctx := context.Background()
	run := &types.SopRun{
		TenantID: 1, Status: types.SopRunRunning, CancelRequested: true,
		WorkflowSnapshot: types.SopDefinition{Nodes: []types.SopNode{{ID: "n1", Type: "agent"}}},
	}
	require.NoError(t, e.deps.Runs.CreateRun(ctx, run))
	require.NoError(t, e.deps.Runs.CreateNodeRun(ctx, &types.SopNodeRun{
		TenantID: 1, RunID: run.ID, NodeID: "n1", Status: types.SopNodeRunning,
	}))
	e.advanceHook = func(ctx context.Context, runID string) (bool, error) {
		t.Errorf("取消标记的运行不得进入推进")
		return false, nil
	}
	// 同步驱动一次推进循环：读到 cancel_requested 后必须立刻收口并退出。
	loopCtx, loopCancel := context.WithCancel(context.Background())
	e.driveRun(loopCtx, loopCancel, run.ID)
	loopCancel()

	got, err := e.deps.Runs.GetRun(ctx, 1, run.ID)
	require.NoError(t, err)
	require.Equal(t, types.SopRunCancelled, got.Status)
	require.False(t, got.CancelRequested)
	require.NotNil(t, got.FinishedAt)
	nr, err := e.deps.Runs.GetNodeRun(ctx, 1, run.ID, "n1")
	require.NoError(t, err)
	require.Equal(t, types.SopNodeCancelled, nr.Status)
}
