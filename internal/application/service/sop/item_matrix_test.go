package sop

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
)

// 本文件做服务层端到端验证：真实走 ListWithDerived（含运行聚合、父项汇总），
// 逐状态核对「执行情况」与「当前环节」两列的对应关系。

// seedRunWithNodes 为事项写入一次运行及其节点记录，模拟引擎推进后的库内形态。
func seedRunWithNodes(
	t *testing.T, svc *ItemService, itemID string, runStatus string, refs []string,
) {
	t.Helper()
	ctx := context.Background()
	it, err := svc.Get(ctx, 1, itemID)
	require.NoError(t, err)

	nodes := make([]types.SopNode, 0, len(refs))
	for i, ref := range refs {
		status, name := types.ParseSopNodeRef(ref)
		_ = status
		nodes = append(nodes, types.SopNode{ID: fmt.Sprintf("n%d", i+1), Name: name})
	}
	run := &types.SopRun{
		TenantID: 1, ProjectID: it.ProjectID, ItemID: itemID, Status: runStatus,
		WorkflowSnapshot: types.SopDefinition{Nodes: nodes},
	}
	require.NoError(t, svc.runs.CreateRun(ctx, run))

	for i, ref := range refs {
		status, _ := types.ParseSopNodeRef(ref)
		require.NoError(t, svc.runs.CreateNodeRun(ctx, &types.SopNodeRun{
			TenantID: 1, RunID: run.ID, NodeID: fmt.Sprintf("n%d", i+1), Status: status,
		}))
	}
}

// TestItemListDerivedMatrix 逐状态逐运行情形核对两列，并断言「有运行可看时才可能有环节」。
func TestItemListDerivedMatrix(t *testing.T) {
	cases := []struct {
		name        string
		itemStatus  string
		runStatus   string
		refs        []string
		wantExec    string
		wantCurrent string
	}{
		{"待启动未跑过", types.SopItemStatusTodo, "", nil, types.SopExecStateNone, ""},
		// 排队中已算「正在推进」：运行已落库、等调度器认领，此时列表不该再给「触发」按钮。
		{"待启动排队中", types.SopItemStatusTodo, types.SopRunQueued,
			[]string{"pending|分析"}, types.SopExecStateRunning, ""},
		{"进行中执行中", types.SopItemStatusInProgress, types.SopRunRunning,
			[]string{"succeeded|分析", "running|实现"}, types.SopExecStateRunning, "实现"},
		{"进行中待审批", types.SopItemStatusInProgress, types.SopRunWaiting,
			[]string{"succeeded|分析", "waiting_approval|验收"}, types.SopExecStateIntervene, "验收"},
		{"进行中待补充", types.SopItemStatusInProgress, types.SopRunWaiting,
			[]string{"pending_input|澄清"}, types.SopExecStateIntervene, "澄清"},
		{"进行中失败", types.SopItemStatusInProgress, types.SopRunFailed,
			[]string{"succeeded|分析", "failed|实现"}, types.SopExecStateIntervene, "实现"},
		{"进行中成功", types.SopItemStatusInProgress, types.SopRunSucceeded,
			[]string{"succeeded|分析", "succeeded|实现"}, types.SopExecStatePR, ""},
		{"评审中成功", types.SopItemStatusInReview, types.SopRunSucceeded,
			[]string{"succeeded|分析"}, types.SopExecStatePR, ""},
		{"受阻失败", types.SopItemStatusBlocked, types.SopRunFailed,
			[]string{"failed|实现"}, types.SopExecStateIntervene, "实现"},
		{"已完成", types.SopItemStatusDone, types.SopRunSucceeded,
			[]string{"succeeded|分析"}, types.SopExecStateClosed, "已完成"},
		{"已关闭", types.SopItemStatusClosed, types.SopRunSucceeded,
			[]string{"succeeded|分析"}, types.SopExecStateClosed, "已关闭"},
		{"已取消", types.SopItemStatusCancelled, types.SopRunCancelled,
			[]string{"cancelled|分析"}, types.SopExecStateNone, ""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, db := newItemTestService(t)
			p := &types.SopProject{TenantID: 1, Name: "P", Code: "TP"}
			require.NoError(t, repository.NewSopProjectRepo(db).Create(context.Background(), p))
			it := &types.SopItem{
				TenantID: 1, ProjectID: p.ID, No: "TP-1", Title: c.name, Status: c.itemStatus,
			}
			require.NoError(t, repository.NewSopItemRepo(db).Create(context.Background(), it))

			if c.runStatus != "" {
				seedRunWithNodes(t, svc, it.ID, c.runStatus, c.refs)
			}

			list, err := svc.ListWithDerived(context.Background(), 1, p.ID, types.SopItemFilter{})
			require.NoError(t, err)
			require.Len(t, list, 1)
			require.Equal(t, c.wantExec, list[0].ExecState, "执行情况")
			require.Equal(t, c.wantCurrent, list[0].CurrentNode, "当前环节")
			// 一致性守卫：没有运行就不该有环节；有环节则执行情况不能是「尚未执行」。
			if c.runStatus == "" {
				require.Empty(t, list[0].CurrentNode, "无运行必须无当前环节")
			}
			if list[0].CurrentNode != "" {
				require.NotEqual(t, types.SopExecStateNone, list[0].ExecState,
					"有当前环节时不可能是尚未执行")
			}
		})
	}
}

// TestItemListDerivedKnownMismatch 固化「已闭环 + 最近一次运行失败」这一已知口径差异。
func TestItemListDerivedKnownMismatch(t *testing.T) {
	svc, db := newItemTestService(t)
	ctx := context.Background()
	p := &types.SopProject{TenantID: 1, Name: "P", Code: "TP"}
	require.NoError(t, repository.NewSopProjectRepo(db).Create(ctx, p))
	it := &types.SopItem{
		TenantID: 1, ProjectID: p.ID, No: "TP-1", Title: "已完成但最近一次重跑失败",
		Status: types.SopItemStatusDone,
	}
	require.NoError(t, repository.NewSopItemRepo(db).Create(ctx, it))
	seedRunWithNodes(t, svc, it.ID, types.SopRunFailed, []string{"failed|实现"})

	list, err := svc.ListWithDerived(ctx, 1, p.ID, types.SopItemFilter{})
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, types.SopExecStateClosed, list[0].ExecState, "终态优先：已闭环")
	require.Equal(t, "实现", list[0].CurrentNode, "节点优先级高于终态文案")
	t.Logf("已知差异：执行情况=%s，当前环节=%s（事项已完成，但最近一次运行失败）",
		list[0].ExecState, list[0].CurrentNode)
}
