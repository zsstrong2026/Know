package types

import (
	"fmt"
	"sort"
	"testing"
)

// 本文件是「事项状态 / 执行情况 / 当前环节」三者的对应矩阵测试。
//
// 列表上的三列不是同一口径：
//   - 事项状态：落库的 8 态状态机；
//   - 执行情况：由「事项状态 + 最近一次运行状态」派生（DeriveExecState）；
//   - 当前环节：由「最近一次运行的节点状态」派生（DeriveCurrentNode）。
//
// 因此要回答「能否对应」，必须把 8 个事项状态 × 8 种运行情形 × 11 组节点组合交叉展开，
// 再按业务可达性过滤，逐条校验两列之间应当成立的对应契约。

// matrixItemStatuses 是事项状态机的全部 8 个状态。
var matrixItemStatuses = []string{
	SopItemStatusBacklog, SopItemStatusTodo, SopItemStatusInProgress,
	SopItemStatusInReview, SopItemStatusBlocked, SopItemStatusDone,
	SopItemStatusClosed, SopItemStatusCancelled,
}

// matrixRunCases 覆盖「没有运行」+ 7 种运行状态。
var matrixRunCases = []struct {
	name   string
	status string
	hasRun bool
}{
	{"无运行", "", false},
	{"queued", SopRunQueued, true},
	{"running", SopRunRunning, true},
	{"paused", SopRunPaused, true},
	{"waiting", SopRunWaiting, true},
	{"succeeded", SopRunSucceeded, true},
	{"failed", SopRunFailed, true},
	{"cancelled", SopRunCancelled, true},
}

// matrixNodeSets 是节点组合夹具（元素形如 "<节点状态>|<节点名>"，与仓储注入格式一致）。
var matrixNodeSets = []struct {
	name string
	refs []string
}{
	{"无节点", nil},
	{"全部未开始", []string{"pending|节点A"}},
	{"有执行中", []string{"succeeded|节点A", SopNodeRunning + "|节点B"}},
	{"有待审批", []string{"succeeded|节点A", SopNodeWaitingApproval + "|节点B"}},
	{"有待补充", []string{"succeeded|节点A", SopNodePendingInput + "|节点B"}},
	{"有失败", []string{"succeeded|节点A", SopNodeFailed + "|节点B"}},
	{"失败且执行中", []string{SopNodeFailed + "|节点A", SopNodeRunning + "|节点B"}},
	{"待审批且执行中", []string{SopNodeWaitingApproval + "|节点A", SopNodeRunning + "|节点B"}},
	{"全部成功", []string{"succeeded|节点A", "succeeded|节点B"}},
	{"全部跳过", []string{"skipped|节点A"}},
	{"全部取消", []string{"cancelled|节点A"}},
}

// matrixCurrentNode 复刻仓储 ListWithDerived 的节点分桶逻辑，再调 DeriveCurrentNode。
func matrixCurrentNode(itemStatus string, refs []string) string {
	var running, waiting, failed []string
	for _, ref := range refs {
		status, name := ParseSopNodeRef(ref)
		switch status {
		case SopNodeRunning:
			running = append(running, name)
		case SopNodeWaitingApproval, SopNodePendingInput:
			waiting = append(waiting, name)
		case SopNodeFailed:
			failed = append(failed, name)
		}
	}
	return DeriveCurrentNode(itemStatus, running, waiting, failed)
}

// matrixReachable 判断一组组合在真实业务中是否可能出现。
//
// 依据是「引擎与仓储怎么写入」：
//   - 节点记录挂在运行下，没有运行就不可能有节点（无运行 → refs 必须为空）；
//   - 待梳理是初始态，引擎只对 todo 的事项联动推进，不会对它发起运行；
//   - 运行状态与节点状态成对推进：queued=全 pending、running/paused=有在途节点、
//     waiting=有等待确认节点、succeeded=全部成功或跳过、failed=有失败、cancelled=有取消。
func matrixReachable(itemStatus, runStatus string, hasRun bool, refs []string) bool {
	if !hasRun {
		return len(refs) == 0
	}
	if itemStatus == SopItemStatusBacklog {
		return false
	}
	count := func(want ...string) int {
		n := 0
		for _, ref := range refs {
			status, _ := ParseSopNodeRef(ref)
			for _, w := range want {
				if status == w {
					n++
				}
			}
		}
		return n
	}
	allDone := func() bool {
		for _, ref := range refs {
			status, _ := ParseSopNodeRef(ref)
			if status != SopNodeSucceeded && status != SopNodeSkipped {
				return false
			}
		}
		return true
	}
	switch runStatus {
	case SopRunQueued:
		return len(refs) > 0 && count(SopNodePending) == len(refs)
	case SopRunRunning, SopRunPaused:
		return count(SopNodeRunning, SopNodePending) > 0
	case SopRunWaiting:
		return count(SopNodeWaitingApproval, SopNodePendingInput) > 0
	case SopRunSucceeded:
		return allDone()
	case SopRunFailed:
		return count(SopNodeFailed) > 0
	case SopRunCancelled:
		return count(SopNodeCancelled) > 0
	}
	return false
}

// matrixContract 校验两列之间应当恒成立的对应契约，返回不符合原因（空=符合）。
func matrixContract(exec, current string) string {
	switch exec {
	case SopExecStateNone:
		if current != "" {
			return "尚未执行却有当前环节"
		}
	case SopExecStatePR:
		if current != "" {
			return "待处理 PR 却仍显示在途节点"
		}
	case SopExecStateClosed:
		if current != "已完成" && current != "已关闭" {
			return "已闭环却没有显示终态环节"
		}
	case SopExecStateRunning:
		if current == "" {
			return "正在推进却没有当前环节"
		}
	case SopExecStateIntervene:
		if current == "" {
			return "需要介入却没有当前环节"
		}
	}
	if (current == "已完成" || current == "已关闭") && exec != SopExecStateClosed {
		return "显示了终态环节但执行情况不是已闭环"
	}
	return ""
}

// matrixGapKey 是「已知口径差异」的归类键：只看执行情况与当前环节的形态。
func matrixGapKey(exec, current string) string {
	currentKind := "空"
	if current == "已完成" || current == "已关闭" {
		currentKind = "终态"
	} else if current != "" {
		currentKind = "节点"
	}
	return exec + "|" + currentKind
}

// matrixKnownGaps 是当前实现下「两列不对应」的可达组合归类，属既有口径而非脏数据：
//
//	closed|节点      —— 事项已完成/已关闭，但最近一次运行仍有失败或待确认节点（重跑/延迟收口）；
//	running|空       —— 运行已启动但节点尚未进入 running（queued→running 的窗口期）；
//	running|终态     —— 事项状态推导出的环节与节点推导冲突（仅在事项被手工回退时出现）。
var matrixKnownGaps = map[string]string{
	"closed|节点":  "事项已闭环，但最近一次运行仍有失败/待确认节点未被覆盖",
	"running|空":   "运行已启动但节点尚未进入执行态",
	"running|终态": "事项被手工回退后与运行态冲突",
}

// matrixReachableCount 统计组合规模（测试报告用）。
func matrixReachableCount() (total, reachable int) {
	for _, item := range matrixItemStatuses {
		for _, run := range matrixRunCases {
			for _, nodes := range matrixNodeSets {
				total++
				if matrixReachable(item, run.status, run.hasRun, nodes.refs) {
					reachable++
				}
			}
		}
	}
	return
}

// TestStatusExecCurrentMatrix 全量交叉展开，命中「契约」与「已知差异白名单」之一即视为符合预期。
func TestStatusExecCurrentMatrix(t *testing.T) {
	total, reachable := matrixReachableCount()
	gapCounts := map[string]int{}
	unknown := []string{}

	for _, item := range matrixItemStatuses {
		for _, run := range matrixRunCases {
			for _, nodes := range matrixNodeSets {
				if !matrixReachable(item, run.status, run.hasRun, nodes.refs) {
					continue
				}
				exec := DeriveExecState(item, run.status, run.hasRun)
				current := matrixCurrentNode(item, nodes.refs)
				reason := matrixContract(exec, current)
				if reason == "" {
					continue
				}
				key := matrixGapKey(exec, current)
				if _, ok := matrixKnownGaps[key]; ok {
					gapCounts[key]++
					continue
				}
				unknown = append(unknown, fmt.Sprintf(
					"事项=%s 运行=%s 节点=%s → 执行情况=%s 当前环节=%q：%s",
					item, run.name, nodes.name, exec, current, reason))
			}
		}
	}

	t.Logf("组合总数 %d，业务可达 %d 组", total, reachable)
	keys := make([]string, 0, len(gapCounts))
	for k := range gapCounts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		t.Logf("已知差异 %-14s %3d 组：%s", k, gapCounts[k], matrixKnownGaps[k])
	}
	for _, u := range unknown {
		t.Log("  新增差异：" + u)
	}
	if len(unknown) > 0 {
		t.Fatalf("出现 %d 组未登记的对应差异，需确认是口径缺陷还是白名单需扩充", len(unknown))
	}
}

// TestStatusExecCurrentCanonical 是「正常业务路径」下的对应表，逐条固化预期值。
func TestStatusExecCurrentCanonical(t *testing.T) {
	cases := []struct {
		name        string
		item, run   string
		hasRun      bool
		nodes       []string
		wantExec    string
		wantCurrent string
	}{
		{"待梳理且未跑过", SopItemStatusBacklog, "", false, nil, SopExecStateNone, ""},
		// 排队中已算「正在推进」：运行已落库、等调度器认领，列表不该再给「触发」按钮。
		{"待启动排队中", SopItemStatusTodo, SopRunQueued, true, []string{"pending|分析"}, SopExecStateRunning, ""},
		{"进行中执行节点在跑", SopItemStatusInProgress, SopRunRunning, true,
			[]string{"succeeded|分析", "running|实现"}, SopExecStateRunning, "实现"},
		{"进行中等待人工审批", SopItemStatusInProgress, SopRunWaiting, true,
			[]string{"succeeded|分析", "waiting_approval|验收"}, SopExecStateIntervene, "验收"},
		{"进行中等待补充信息", SopItemStatusInProgress, SopRunWaiting, true,
			[]string{"pending_input|澄清"}, SopExecStateIntervene, "澄清"},
		{"进行中运行失败", SopItemStatusInProgress, SopRunFailed, true,
			[]string{"succeeded|分析", "failed|实现"}, SopExecStateIntervene, "实现"},
		{"进行中运行成功待PR", SopItemStatusInProgress, SopRunSucceeded, true,
			[]string{"succeeded|分析", "succeeded|实现"}, SopExecStatePR, ""},
		{"评审中运行成功待PR", SopItemStatusInReview, SopRunSucceeded, true,
			[]string{"succeeded|分析"}, SopExecStatePR, ""},
		{"已完成", SopItemStatusDone, SopRunSucceeded, true,
			[]string{"succeeded|分析"}, SopExecStateClosed, "已完成"},
		{"已关闭", SopItemStatusClosed, SopRunSucceeded, true,
			[]string{"succeeded|分析"}, SopExecStateClosed, "已关闭"},
		{"受阻且运行失败", SopItemStatusBlocked, SopRunFailed, true,
			[]string{"failed|实现"}, SopExecStateIntervene, "实现"},
		{"已取消事项与取消运行", SopItemStatusCancelled, SopRunCancelled, true,
			[]string{"cancelled|分析"}, SopExecStateNone, ""},
	}
	for _, c := range cases {
		if exec := DeriveExecState(c.item, c.run, c.hasRun); exec != c.wantExec {
			t.Errorf("%s：执行情况 got=%s want=%s", c.name, exec, c.wantExec)
		}
		if current := matrixCurrentNode(c.item, c.nodes); current != c.wantCurrent {
			t.Errorf("%s：当前环节 got=%q want=%q", c.name, current, c.wantCurrent)
		}
	}
}

// TestStatusExecCurrentKnownGaps 固化两组已确认的「无法对应」场景，防止口径变化后无人察觉。
func TestStatusExecCurrentKnownGaps(t *testing.T) {
	// 1) 事项已完成，但最近一次重跑失败 → 已闭环 vs 失败节点。
	exec := DeriveExecState(SopItemStatusDone, SopRunFailed, true)
	current := matrixCurrentNode(SopItemStatusDone, []string{"failed|实现"})
	t.Logf("已完成为主 + 最近一次运行失败：执行情况=%s 当前环节=%q", exec, current)
	if exec != SopExecStateClosed || current != "实现" {
		t.Fatalf("口径已变化，请重新评估：exec=%s current=%q", exec, current)
	}
	if matrixContract(exec, current) == "" {
		t.Fatal("该组合本应被判为不一致，契约检查却通过了")
	}

	// 2) 运行已启动但节点还停在 pending → 正在推进 vs 空环节。
	exec = DeriveExecState(SopItemStatusInProgress, SopRunRunning, true)
	current = matrixCurrentNode(SopItemStatusInProgress, []string{"pending|分析"})
	t.Logf("进行中 + 节点全 pending：执行情况=%s 当前环节=%q", exec, current)
	if exec != SopExecStateRunning || current != "" {
		t.Fatalf("口径已变化，请重新评估：exec=%s current=%q", exec, current)
	}
	if matrixContract(exec, current) == "" {
		t.Fatal("该组合本应被判为不一致，契约检查却通过了")
	}
}

// TestMatrixReachableSanity 确保可达性过滤器本身没有误杀合法组合、也没有放过非法组合。
func TestMatrixReachableSanity(t *testing.T) {
	ok := []struct {
		item, run string
		hasRun    bool
		refs      []string
	}{
		{SopItemStatusInProgress, SopRunRunning, true, []string{"running|A"}},
		{SopItemStatusInProgress, SopRunWaiting, true, []string{"waiting_approval|A"}},
		{SopItemStatusInProgress, SopRunFailed, true, []string{"failed|A"}},
		{SopItemStatusInProgress, SopRunSucceeded, true, []string{"succeeded|A"}},
		{SopItemStatusTodo, SopRunQueued, true, []string{"pending|A"}},
		{SopItemStatusTodo, "", false, nil},
	}
	for _, c := range ok {
		if !matrixReachable(c.item, c.run, c.hasRun, c.refs) {
			t.Errorf("可达组合被误判为不可达：%s/%s/%v", c.item, c.run, c.refs)
		}
	}
	no := []struct {
		item, run string
		hasRun    bool
		refs      []string
	}{
		{SopItemStatusBacklog, SopRunRunning, true, []string{"running|A"}},
		{SopItemStatusInProgress, SopRunSucceeded, true, []string{"failed|A"}},
		{SopItemStatusTodo, SopRunQueued, true, []string{"running|A"}},
		{SopItemStatusTodo, "", false, []string{"running|A"}},
	}
	for _, c := range no {
		if matrixReachable(c.item, c.run, c.hasRun, c.refs) {
			t.Errorf("不可达组合被误判为可达：%s/%s/%v", c.item, c.run, c.refs)
		}
	}
}
