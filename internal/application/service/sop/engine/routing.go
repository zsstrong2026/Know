// routing.go 是条件路由与汇合的图语义：边条件求值、未选中分支跳过、汇合就绪判定。
//
// 边条件约定（SopEdge.When）：
//   - "" / "success"：无条件顺序边，上游成功即选中；
//   - "route:<标签>"：上游节点的 route 等于标签时才选中；
//   - "default"：上游没有任何 route 条件匹配时选中（每个上游最多一条）。
//
// 汇合策略（节点 JoinPolicy）：
//   - all_success（默认）：任一上游被跳过（分支未选中）则汇合节点也跳过；
//   - none_failed_min_one_success：至少一个上游成功且没有失败即可继续。
package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// edgeRouteLabel 取条件边标签（非 route 边返回空）。
func edgeRouteLabel(e types.SopEdge) string {
	when := strings.TrimSpace(e.When)
	if !strings.HasPrefix(when, types.SopEdgeRoutePrefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(when, types.SopEdgeRoutePrefix))
}

// edgeIsDefault 判断是否为默认边。
func edgeIsDefault(e types.SopEdge) bool {
	return strings.EqualFold(strings.TrimSpace(e.When), types.SopEdgeWhenDefault)
}

// edgeIsUnconditional 判断是否为无条件边（空或 success）。
func edgeIsUnconditional(e types.SopEdge) bool {
	when := strings.TrimSpace(e.When)
	return when == "" || strings.EqualFold(when, types.SopEdgeWhenSuccess)
}

// routeHasConditionalMatch 判断某上游的 route 是否命中其任意一条 route 条件边。
func routeHasConditionalMatch(def *types.SopDefinition, sourceID, route string) bool {
	if def == nil || strings.TrimSpace(route) == "" {
		return false
	}
	for _, e := range def.Edges {
		if e.Source != sourceID {
			continue
		}
		if label := edgeRouteLabel(e); label != "" && label == strings.TrimSpace(route) {
			return true
		}
	}
	return false
}

// edgeActiveForSucceeded 上游成功时判断这条边是否被选中。
func edgeActiveForSucceeded(def *types.SopDefinition, e types.SopEdge, sourceRoute string) bool {
	if label := edgeRouteLabel(e); label != "" {
		return strings.TrimSpace(sourceRoute) != "" && label == strings.TrimSpace(sourceRoute)
	}
	if edgeIsDefault(e) {
		return !routeHasConditionalMatch(def, e.Source, sourceRoute)
	}
	return edgeIsUnconditional(e)
}

// routeValidationError 校验上游成功后的 route 是否满足出边约束：
// 当出边全是条件边（既无默认边也无无条件边）时，route 必须命中其中一条，否则节点失败。
func routeValidationError(def *types.SopDefinition, nodeName, nodeID, route string) string {
	if def == nil {
		return ""
	}
	var outgoing []types.SopEdge
	hasUnconditional, hasDefault := false, false
	var labels []string
	route = strings.TrimSpace(route)
	matched := false
	for _, e := range def.Edges {
		if e.Source != nodeID {
			continue
		}
		outgoing = append(outgoing, e)
		if edgeIsUnconditional(e) {
			hasUnconditional = true
			continue
		}
		if edgeIsDefault(e) {
			hasDefault = true
			continue
		}
		if label := edgeRouteLabel(e); label != "" {
			labels = append(labels, label)
			if route != "" && route == label {
				matched = true
			}
		}
	}
	if len(outgoing) == 0 || hasUnconditional || hasDefault || matched {
		return ""
	}
	if nodeName == "" {
		nodeName = nodeID
	}
	avail := strings.Join(labels, "、")
	if avail == "" {
		avail = "（无）"
	}
	if route == "" {
		return fmt.Sprintf("步骤「%s」需要返回分支标签才能继续，但本次没有返回；可选标签：%s", nodeName, avail)
	}
	return fmt.Sprintf("步骤「%s」返回的分支标签「%s」没有匹配的出口；可选标签：%s", nodeName, route, avail)
}

// routingDecision 汇总一个待执行节点在条件路由下的上游状态。
type routingDecision struct {
	hasUnknown       bool // 仍有未终态上游（需等待）
	activeSucceeded  int  // 已选中的成功上游数
	anySkippedBranch bool // 是否存在被跳过（未选中分支）的上游
	activeAny        bool // 是否至少有一条边被选中（含尚未成功的未知上游）
}

// evaluateIncoming 计算某节点所有入边在当前运行状态下的路由决策。
func evaluateIncoming(def *types.SopDefinition, nodeID string, byID map[string]*types.SopNodeRun) routingDecision {
	var d routingDecision
	if def == nil {
		return d
	}
	for _, e := range def.Edges {
		if e.Target != nodeID {
			continue
		}
		src := byID[e.Source]
		if src == nil {
			d.hasUnknown = true
			d.activeAny = true
			continue
		}
		switch src.Status {
		case types.SopNodeSkipped:
			d.anySkippedBranch = true
		case types.SopNodeSucceeded:
			if edgeActiveForSucceeded(def, e, src.Route) {
				d.activeSucceeded++
				d.activeAny = true
			}
		default:
			d.hasUnknown = true
		}
	}
	return d
}

// propagateRoutingSkips 把「分支未选中 / all_success 上游被跳过」的 pending 节点标记为 skipped，
// 反复传播直到稳定；返回被标记的节点 id 列表。
func propagateRoutingSkips(def *types.SopDefinition, nrs []types.SopNodeRun, byID map[string]*types.SopNodeRun) []string {
	if def == nil {
		return nil
	}
	var skipped []string
	for round := 0; round < len(def.Nodes)+1; round++ {
		changed := false
		for i := range def.Nodes {
			n := &def.Nodes[i]
			nr := byID[n.ID]
			if nr == nil || nr.Status != types.SopNodePending {
				continue
			}
			incoming := 0
			for _, e := range def.Edges {
				if e.Target != n.ID {
					continue
				}
				incoming++
			}
			if incoming == 0 {
				continue // 根节点
			}
			d := evaluateIncoming(def, n.ID, byID)
			if d.hasUnknown {
				continue
			}
			shouldSkip := false
			if strings.TrimSpace(n.JoinPolicy) == types.SopJoinNoneFailedMinOneSuccess {
				// 至少一个成功分支才继续；没有活跃成功且无未知上游时跳过
				shouldSkip = d.activeSucceeded == 0
			} else {
				// 默认 all_success：任一上游分支被跳过，或没有活跃成功上游 → 跳过
				shouldSkip = d.anySkippedBranch || d.activeSucceeded == 0
			}
			if !shouldSkip {
				continue
			}
			now := time.Now()
			nr.Status = types.SopNodeSkipped
			nr.GateReason = "分支未选中，已跳过"
			nr.FinishedAt = &now
			skipped = append(skipped, nr.NodeID)
			changed = true
		}
		if !changed {
			break
		}
	}
	return skipped
}

// nodeReadyByRouting 判断节点是否满足执行/等待条件（替代旧「所有上游成功/跳过」口径）。
func nodeReadyByRouting(def *types.SopDefinition, n *types.SopNode, byID map[string]*types.SopNodeRun) bool {
	incoming := 0
	for _, e := range def.Edges {
		if e.Target == n.ID {
			incoming++
		}
	}
	if incoming == 0 {
		return true
	}
	d := evaluateIncoming(def, n.ID, byID)
	if d.hasUnknown || d.activeSucceeded == 0 {
		return false
	}
	if strings.TrimSpace(n.JoinPolicy) == types.SopJoinNoneFailedMinOneSuccess {
		return true
	}
	// all_success：任一上游被跳过则整个汇合节点已在 propagate 阶段被跳过
	return !d.anySkippedBranch
}

// routeFilePath 是 script/preview 节点写条件路由的文件路径（工作区内）。
func routeFilePath(ws *Workspace, nodeID string) string {
	if ws == nil {
		return ""
	}
	return filepath.ToSlash(filepath.Join(ws.Root, ".sop", "routes", sanitizeSegment(nodeID)+".txt"))
}

// prepareRouteFile 清理旧路由文件并返回路径；写成功由执行器/脚本负责。
func prepareRouteFile(ws *Workspace, nodeID string) string {
	path := routeFilePath(ws, nodeID)
	if path == "" {
		return ""
	}
	_ = os.Remove(path)
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	return path
}

// readRouteFile 读取脚本写入的 route 文件：支持 {"route":"x"}、JSON 字符串 "x" 或纯文本一行。
func readRouteFile(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return ""
	}
	var obj struct {
		Route string `json:"route"`
	}
	if json.Unmarshal([]byte(text), &obj) == nil && strings.TrimSpace(obj.Route) != "" {
		return clipRoute(obj.Route)
	}
	var s string
	if json.Unmarshal([]byte(text), &s) == nil && strings.TrimSpace(s) != "" {
		return clipRoute(s)
	}
	// 纯文本：取第一行
	if line := strings.TrimSpace(strings.SplitN(text, "\n", 2)[0]); line != "" {
		return clipRoute(line)
	}
	return ""
}

func clipRoute(route string) string {
	rs := []rune(strings.TrimSpace(route))
	if len(rs) > 100 {
		return string(rs[:100])
	}
	return string(rs)
}
