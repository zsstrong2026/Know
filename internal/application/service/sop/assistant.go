// assistant.go 是给智能体（AI 工具调用）直调用的窄门面：把「列项目 / 列已发布模板 /
// 建事项 / 发起运行 / 看运行（节点与产物）/ 列运行」收在一处。
//
// 三条口径：
//   - 薄封装：不新增任何业务规则，权限、发布态、终态、输入校验全部沿用 ItemService /
//     RunService 的既有判断（错误常量也原样透传，工具侧按哨兵分支即可）；
//   - 窄契约：返回值是给模型读的摘要结构（ProjectBrief/TemplateBrief/RunBrief/RunView），
//     不把 *types.SopProject / SopTemplate 整个丢出去，避免工具层与测试被迫拉入
//     项目/模板的完整字段图；
//   - 运行详情尽力而为：运行本体读失败照常返回错误；节点与产物只是「进展快照」，
//     读失败时降级成空列表，不让一份运行因为附件查询抖动而整体不可见。
package sop

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// 列运行的条数口径：默认 20 条，上限 100 条（工具调用不该一次拉全表）。
const (
	assistantRunLimitDefault = 20
	assistantRunLimitMax     = 100
)

// ProjectBrief 是项目的工具侧摘要。
type ProjectBrief struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Code string `json:"code"`
}

// TemplateBrief 是模板的工具侧摘要（只暴露已发布模板）。
type TemplateBrief struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ProjectID string `json:"project_id"`
}

// NodeView 是运行里单个节点的状态快照。
type NodeView struct {
	NodeID string `json:"node_id"`
	Status string `json:"status"`
}

// RunView 是运行详情的工具侧视图：状态 + 节点状态 + 产物条数。
type RunView struct {
	ID        string     `json:"id"`
	Status    string     `json:"status"`
	Nodes     []NodeView `json:"nodes"`
	Artifacts int        `json:"artifacts"`
}

// RunBrief 是运行列表的一行摘要。
type RunBrief struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	ItemID     string `json:"item_id"`
	TemplateID string `json:"template_id"`
}

// Assistant 是智能体直调 SOP 的薄门面（依赖全部为已有服务与仓储，不持有引擎）。
type Assistant struct {
	projects  interfaces.SopProjectRepository
	templates interfaces.SopTemplateRepository
	runs      *RunService
	items     *ItemService
	runRepo   interfaces.SopRunRepository
}

// NewAssistant 构造门面：runs/items 是业务层服务，runRepo 供运行详情读节点与产物。
func NewAssistant(
	projects interfaces.SopProjectRepository, templates interfaces.SopTemplateRepository,
	runRepo interfaces.SopRunRepository, runs *RunService, items *ItemService,
) *Assistant {
	return &Assistant{
		projects: projects, templates: templates,
		runs: runs, items: items, runRepo: runRepo,
	}
}

// ListProjects 列本租户全部项目（跨租户由仓储的 tenant_id 条件挡住）。
func (a *Assistant) ListProjects(ctx context.Context, tenantID uint64) ([]ProjectBrief, error) {
	ps, err := a.projects.ListByTenant(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := make([]ProjectBrief, 0, len(ps))
	for _, p := range ps {
		out = append(out, ProjectBrief{ID: p.ID, Name: p.Name, Code: p.Code})
	}
	return out, nil
}

// ListTemplates 列指定项目可用的「已发布」模板；草稿/归档不出现在工具可选项里
// （未发布模板发起运行必被 RunService 拒绝，提前过滤省一次失败往返）。
func (a *Assistant) ListTemplates(
	ctx context.Context, tenantID uint64, projectID string,
) ([]TemplateBrief, error) {
	tpls, err := a.templates.ListByTenant(ctx, tenantID, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]TemplateBrief, 0, len(tpls))
	for _, t := range tpls {
		if t.Status != types.SopTemplateStatusPublished {
			continue
		}
		out = append(out, TemplateBrief{ID: t.ID, Name: t.Name, ProjectID: t.ProjectID})
	}
	return out, nil
}

// CreateItem 新建事项（标题必填 → ErrSopItemTitleRequired；项目不存在原样报错）。
//
// projectID 单独入参：CreateItemInput 只描述事项字段，项目归属从不在其中
// （ItemService.Create 的签名同样把 projectID 前置），照抄可免掉一次隐性约定。
func (a *Assistant) CreateItem(
	ctx context.Context, tenantID uint64, userID, projectID string, in CreateItemInput,
) (*types.SopItem, error) {
	return a.items.Create(ctx, tenantID, userID, projectID, in)
}

// StartRun 从已发布模板发起运行（未发布 → ErrSopTemplateUnpublished；
// 终态事项 → ErrSopItemTerminalRun）。
func (a *Assistant) StartRun(
	ctx context.Context, tenantID uint64, userID string, in CreateRunInput,
) (*types.SopRun, error) {
	return a.runs.Create(ctx, tenantID, userID, in)
}

// GetRun 取运行详情：运行本体读失败返回错误；节点与产物读失败降级为空
// （详情页/工具回答仍能看到运行状态，不会因为一次附属查询失败而整体 500）。
func (a *Assistant) GetRun(
	ctx context.Context, tenantID uint64, runID string,
) (*RunView, error) {
	run, err := a.runs.Get(ctx, tenantID, runID)
	if err != nil {
		return nil, err
	}
	view := &RunView{ID: run.ID, Status: run.Status, Nodes: []NodeView{}}
	if a.runRepo == nil {
		return view, nil
	}
	if nodes, err := a.runRepo.ListNodeRuns(ctx, tenantID, run.ID); err == nil {
		for _, n := range nodes {
			view.Nodes = append(view.Nodes, NodeView{NodeID: n.NodeID, Status: n.Status})
		}
	}
	if arts, err := a.runRepo.ListArtifacts(ctx, tenantID, run.ID); err == nil {
		view.Artifacts = len(arts)
	}
	return view, nil
}

// ListRuns 列运行（项目/事项/状态可空 = 不限；limit<=0 取 20，上限 100）。
func (a *Assistant) ListRuns(
	ctx context.Context, tenantID uint64, projectID, itemID, status string, limit int,
) ([]RunBrief, error) {
	if limit <= 0 {
		limit = assistantRunLimitDefault
	}
	if limit > assistantRunLimitMax {
		limit = assistantRunLimitMax
	}
	list, err := a.runs.List(ctx, tenantID, types.SopRunFilter{
		ProjectID: projectID, ItemID: itemID, Status: status,
	}, 1, limit)
	if err != nil {
		return nil, err
	}
	out := make([]RunBrief, 0, len(list))
	for _, r := range list {
		out = append(out, RunBrief{
			ID: r.ID, Status: r.Status, ItemID: r.ItemID, TemplateID: r.TemplateID,
		})
	}
	return out, nil
}
