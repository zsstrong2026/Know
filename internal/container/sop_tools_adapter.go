// SOP 工具组的容器适配器（子项目 C / Task 6）。
//
// 方向刻意是「container → sop + agent/tools」：tools 包只用本地的窄接口
// SOPAssistant 与摘要结构体描述自己要什么，sop 包不知道工具层存在；
// 容器是唯一同时看得见两边的位置，映射也只在这一处发生。
//
// 为什么不把 *sop.Assistant 直接传给 setter：tools.SOPAssistant 的方法是
// 值摘要结构（tools.SOPProject / SOPRunView 等），而 sop.Assistant 返回
// sop.ProjectBrief / sop.RunView —— 方法签名不同，所以需要这一层改写。
// 为什么 setter 走类型断言而不是接口新增方法：interfaces 包 import tools
// 会把 interfaces → tools → types 的依赖方向再拉一根线（tools 目前经
// types/interfaces 间接依赖，新增一条直连极容易变成环），而 agentService
// 的 SetSOPAssistant 已是无可链式返回，断言即可命名该方法。
package container

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	sop "github.com/Tencent/WeKnora/internal/application/service/sop"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// errSOPToolsAssistantUnavailable 是适配器内层缺失时的答复：装配漏了 Assistant
// 时给出可读错误，而不是一次空指针 panic 打崩整轮请求。
var errSOPToolsAssistantUnavailable = errors.New("SOP assistant is not available")

// sopToolsAdapter 用 *sop.Assistant 实现 tools.SOPAssistant。
type sopToolsAdapter struct {
	inner *sop.Assistant
}

// 编译期确认适配器满足工具侧契约。
var _ tools.SOPAssistant = sopToolsAdapter{}

// ListProjects 把项目摘要映射成工具侧结构。
func (a sopToolsAdapter) ListProjects(
	ctx context.Context, tenantID uint64,
) ([]tools.SOPProject, error) {
	var (
		briefs []sop.ProjectBrief
		err    error
	)
	if a.inner != nil {
		briefs, err = a.inner.ListProjects(ctx, tenantID)
	}
	if err != nil {
		return nil, err
	}
	out := make([]tools.SOPProject, 0, len(briefs))
	for _, p := range briefs {
		out = append(out, tools.SOPProject{ID: p.ID, Name: p.Name, Code: p.Code})
	}
	return out, nil
}

// ListTemplates 把已发布模板摘要映射成工具侧结构。
func (a sopToolsAdapter) ListTemplates(
	ctx context.Context, tenantID uint64, projectID string,
) ([]tools.SOPTemplate, error) {
	var (
		briefs []sop.TemplateBrief
		err    error
	)
	if a.inner != nil {
		briefs, err = a.inner.ListTemplates(ctx, tenantID, projectID)
	}
	if err != nil {
		return nil, err
	}
	out := make([]tools.SOPTemplate, 0, len(briefs))
	for _, t := range briefs {
		out = append(out, tools.SOPTemplate{ID: t.ID, Name: t.Name, ProjectID: t.ProjectID})
	}
	return out, nil
}

// CreateItem 建事项并回传 (item_id, no)：工具只需要这两个值，
// 完整实体留在服务侧。
func (a sopToolsAdapter) CreateItem(
	ctx context.Context, tenantID uint64, userID, projectID, title, description, priority string,
) (string, string, error) {
	if a.inner == nil {
		return "", "", errSOPToolsAssistantUnavailable
	}
	item, err := a.inner.CreateItem(ctx, tenantID, userID, projectID, sop.CreateItemInput{
		Title: title, Description: description, Priority: priority,
	})
	if err != nil {
		return "", "", err
	}
	if item == nil {
		return "", "", nil
	}
	return item.ID, item.No, nil
}

// StartRun 从已发布模板发起运行并回传 (run_id, status)。
func (a sopToolsAdapter) StartRun(
	ctx context.Context, tenantID uint64, userID, templateID, itemID string,
) (string, string, error) {
	if a.inner == nil {
		return "", "", errSOPToolsAssistantUnavailable
	}
	run, err := a.inner.StartRun(ctx, tenantID, userID, sop.CreateRunInput{
		TemplateID: templateID, ItemID: itemID,
	})
	if err != nil {
		return "", "", err
	}
	if run == nil {
		return "", "", nil
	}
	return run.ID, run.Status, nil
}

// GetRun 映射运行详情（状态 + 节点快照 + 产物条数）。
func (a sopToolsAdapter) GetRun(
	ctx context.Context, tenantID uint64, runID string,
) (tools.SOPRunView, error) {
	view := tools.SOPRunView{}
	if a.inner == nil {
		return view, errSOPToolsAssistantUnavailable
	}
	r, err := a.inner.GetRun(ctx, tenantID, runID)
	if err != nil {
		return view, err
	}
	if r == nil {
		return view, nil
	}
	view.ID = r.ID
	view.Status = r.Status
	view.Artifacts = r.Artifacts
	view.Nodes = make([]tools.SOPNode, 0, len(r.Nodes))
	for _, n := range r.Nodes {
		view.Nodes = append(view.Nodes, tools.SOPNode{NodeID: n.NodeID, Status: n.Status})
	}
	return view, nil
}

// ListRuns 映射运行列表的一行摘要。
func (a sopToolsAdapter) ListRuns(
	ctx context.Context, tenantID uint64, projectID, itemID, status string, limit int,
) ([]tools.SOPRunBrief, error) {
	var (
		briefs []sop.RunBrief
		err    error
	)
	if a.inner != nil {
		briefs, err = a.inner.ListRuns(ctx, tenantID, projectID, itemID, status, limit)
	}
	if err != nil {
		return nil, err
	}
	out := make([]tools.SOPRunBrief, 0, len(briefs))
	for _, r := range briefs {
		out = append(out, tools.SOPRunBrief{
			ID: r.ID, Status: r.Status, ItemID: r.ItemID, TemplateID: r.TemplateID,
		})
	}
	return out, nil
}

// sopAssistantSetter 是 agentService 暴露 SOP 工具组入口的窄形状。
//
// 不写进 interfaces.AgentService：那里加一个带 tools.SOPAssistant 参数的方法
// 会让 interfaces 反向依赖 tools，把本已单一的依赖方向拉成双线（tools 目前
// 经 types/interfaces 间接可达），是环的高发点。SetSOPAssistant 是无可链式
// 返回（C Task 3 刻意改成 niladic），所以这里一次断言就能命名它。
type sopAssistantSetter interface {
	SetSOPAssistant(a tools.SOPAssistant)
}

// wireSOPToolsToAgents 把 SOP 门面装进智能体服务。
//
// 单独成型是为了可测：测试传一个只记录调用的假 AgentService 即可证明
// 「setter 被调用且拿到非空适配器」，不必拉起整张 dig 图。
func wireSOPToolsToAgents(agents interfaces.AgentService, assistant *sop.Assistant) {
	if agents == nil || assistant == nil {
		return
	}
	setter, ok := agents.(sopAssistantSetter)
	if !ok {
		// 装配漂移（agentService 的 SetSOPAssistant 签名变了）会让绑定用户悄悄没有
		// SOP 工具；这里留一条日志，别让这种问题只表现为「功能不见了」。
		logger.Warnf(context.Background(),
			"[SOP] agent service does not implement SetSOPAssistant; SOP tools will be unavailable")
		return
	}
	setter.SetSOPAssistant(sopToolsAdapter{inner: assistant})
}
