package repository

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
)

// 本文件用真实 SQLite + ListWithDerived 复核「事项状态 / 执行情况 / 当前环节」的对应关系，
// 确保仓储里的节点分桶逻辑与 types 包纯函数口径一致（避免两处各写一遍而漂移）。

// matrixStatuses 是事项状态机的全部 8 个状态。
var matrixStatuses = []string{
	types.SopItemStatusBacklog, types.SopItemStatusTodo, types.SopItemStatusInProgress,
	types.SopItemStatusInReview, types.SopItemStatusBlocked, types.SopItemStatusDone,
	types.SopItemStatusClosed, types.SopItemStatusCancelled,
}

// matrixRunInjected 是「运行状态 + 节点引用」的注入组合（只取业务上说得通的几组）。
var matrixRunInjected = []struct {
	name   string
	status string
	refs   []string
}{
	{"running+执行中", types.SopRunRunning, []string{"succeeded|分析", "running|实现"}},
	{"waiting+待审批", types.SopRunWaiting, []string{"succeeded|分析", "waiting_approval|验收"}},
	{"waiting+待补充", types.SopRunWaiting, []string{"pending_input|澄清"}},
	{"failed+失败节点", types.SopRunFailed, []string{"succeeded|分析", "failed|实现"}},
	{"succeeded+全部成功", types.SopRunSucceeded, []string{"succeeded|分析", "succeeded|实现"}},
	{"cancelled+取消", types.SopRunCancelled, []string{"cancelled|分析"}},
	{"failed+无节点", types.SopRunFailed, nil},
}

// TestListWithDerivedStatusMatrix 逐状态逐一注入运行情形，断言仓储输出与纯函数一致。
func TestListWithDerivedStatusMatrix(t *testing.T) {
	db := newSopItemTestDB(t)
	repo := NewSopItemRepo(db)
	ctx := context.Background()

	// 每个状态一个事项；编号用状态名，便于失败时定位。
	byStatus := map[string]*types.SopItem{}
	for i, status := range matrixStatuses {
		it := &types.SopItem{
			TenantID: 1, ProjectID: "p-matrix",
			No: itoa(i), Title: status, Status: status,
		}
		require.NoError(t, repo.Create(ctx, it), "seed %s", status)
		byStatus[status] = it
	}

	for _, status := range matrixStatuses {
		for _, run := range matrixRunInjected {
			it := byStatus[status]
			list, err := repo.ListWithDerived(ctx, 1, "p-matrix",
				types.SopItemFilter{Status: status},
				map[string]string{it.ID: run.status},
				map[string][]string{it.ID: run.refs})
			require.NoError(t, err, "%s/%s", status, run.name)
			require.Len(t, list, 1, "%s/%s 只应命中该状态的事项", status, run.name)

			wantExec := types.DeriveExecState(status, run.status, true)
			require.Equal(t, wantExec, list[0].ExecState, "%s/%s 执行情况", status, run.name)

			// 用同一份节点引用独立算一遍当前环节，与仓储输出比对。
			wantCurrent := expectedCurrentNode(status, run.refs)
			require.Equal(t, wantCurrent, list[0].CurrentNode, "%s/%s 当前环节", status, run.name)

			// 进度口径：succeeded/skipped 计入完成。
			done, total := types.DeriveProgress(nodeStatuses(run.refs))
			require.Equal(t, done, list[0].ProgressDone, "%s/%s 完成数", status, run.name)
			require.Equal(t, total, list[0].ProgressTotal, "%s/%s 节点总数", status, run.name)
		}
	}
}

// TestListWithDerivedNoRun 无运行注入时：尚未执行 + 空环节 + 0/0 进度。
func TestListWithDerivedNoRun(t *testing.T) {
	db := newSopItemTestDB(t)
	repo := NewSopItemRepo(db)
	ctx := context.Background()
	it := &types.SopItem{TenantID: 1, ProjectID: "p-none", No: "1", Title: "没跑过"}
	require.NoError(t, repo.Create(ctx, it))

	list, err := repo.ListWithDerived(ctx, 1, "p-none", types.SopItemFilter{}, nil, nil)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, types.SopExecStateNone, list[0].ExecState)
	require.Empty(t, list[0].CurrentNode)
	require.Zero(t, list[0].ProgressTotal)
}

// expectedCurrentNode 是仓储节点分桶的独立复刻（用于交叉校验，而不是直接调用被测函数）。
func expectedCurrentNode(itemStatus string, refs []string) string {
	var running, waiting, failed []string
	for _, ref := range refs {
		status, name, _ := cutRef(ref)
		switch status {
		case types.SopNodeRunning:
			running = append(running, name)
		case types.SopNodeWaitingApproval, types.SopNodePendingInput:
			waiting = append(waiting, name)
		case types.SopNodeFailed:
			failed = append(failed, name)
		}
	}
	switch {
	case len(failed) > 0:
		return failed[0]
	case len(waiting) > 0:
		return waiting[0]
	case len(running) > 0:
		return running[0]
	case itemStatus == types.SopItemStatusDone:
		return "已完成"
	case itemStatus == types.SopItemStatusClosed:
		return "已关闭"
	}
	return ""
}

// cutRef 拆 "状态|节点名"。
func cutRef(ref string) (string, string, bool) {
	for i := 0; i < len(ref); i++ {
		if ref[i] == '|' {
			return ref[:i], ref[i+1:], true
		}
	}
	return ref, "", false
}

// nodeStatuses 只取节点状态部分，供 DeriveProgress 计数。
func nodeStatuses(refs []string) []string {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		status, _, _ := cutRef(ref)
		out = append(out, status)
	}
	return out
}

// itoa 生成 1 起始的编号字符串（避免引入 strconv 只为一个用例）。
func itoa(i int) string {
	d := i + 1
	if d < 10 {
		return string(rune('0' + d))
	}
	return string(rune('0'+d/10)) + string(rune('0'+d%10))
}
