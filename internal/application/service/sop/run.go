// run.go 是运行（run）的业务层：从已发布模板创建运行、统计摘要。
//
// 两条口径：
//   - 运行只认冻结快照：创建时把模板的 published revision 深拷贝进
//     run.workflow_snapshot，之后改草稿不影响已在跑/已跑完的运行；
//   - 输入按模板声明的 InputSchema 校验：缺必填键在创建时就拒绝，别让运行跑到
//     一半才因为没拿到输入而失败；但 title/description/attachments 由事项承载，
//     从事项发起运行时视为已满足，否则事项页触发与定时派发都会被误拒。
package sop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/service/sop/engine"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// 运行创建相关的业务错误。
var (
	ErrSopTemplateUnpublished = errors.New("该模板尚未发布，不能发起运行")
	ErrSopRunInputMissing     = errors.New("运行输入缺少必填项")
	// ErrSopRunDefinitionInvalid 发布快照里的流程定义不合法（未知节点/校验类型等），
	// 运行前就拒绝，避免执行到一半才在引擎里炸。
	ErrSopRunDefinitionInvalid = errors.New("流程定义不合法")
	// ErrSopItemTerminalRun 终态事项（已完成/已关闭）不能再发起运行，
	// 必须先经状态机重新打开（closed → todo）。
	ErrSopItemTerminalRun = errors.New("事项已完成或已关闭，请先重新打开再触发")
)

// CreateRunInput 创建运行的入参。
type CreateRunInput struct {
	TemplateID string
	ItemID     string
	Input      map[string]any
	// TriggerKind 空=manual；schedule/api/child_run 由 T35 等调用方显式给。
	TriggerKind  string
	TriggerRefID string
}

// RunService 运行业务：创建（快照发布 revision）与统计。
type RunService struct {
	templates interfaces.SopTemplateRepository
	runs      interfaces.SopRunRepository
	projects  interfaces.SopProjectRepository
	items     interfaces.SopItemRepository
	// launchLog 记录「触发运行」的业务活动；未注入时跳过（活动只是留痕）。
	launchLog RunLaunchLogger
}

// RunLaunchLogger 是运行创建后写事项活动的窄接口（真实实现 = *ItemService）。
type RunLaunchLogger interface {
	RecordRunLaunch(ctx context.Context, tenantID uint64, itemID, runID string)
}

// NewRunService 构造运行服务。
func NewRunService(
	templates interfaces.SopTemplateRepository, runs interfaces.SopRunRepository,
	projects interfaces.SopProjectRepository, items interfaces.SopItemRepository,
) *RunService {
	return &RunService{templates: templates, runs: runs, projects: projects, items: items}
}

// WithLaunchLogger 注入触发活动的记录方。
func (s *RunService) WithLaunchLogger(l RunLaunchLogger) *RunService {
	s.launchLog = l
	return s
}

// Create 从已发布模板创建运行（状态 queued，等调度器认领）。
func (s *RunService) Create(
	ctx context.Context, tenantID uint64, userID string, in CreateRunInput,
) (*types.SopRun, error) {
	tplID := strings.TrimSpace(in.TemplateID)
	if tplID == "" {
		return nil, fmt.Errorf("请选择流程模板")
	}
	tpl, err := s.templates.GetByID(ctx, tenantID, tplID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(tpl.PublishedRevisionID) == "" ||
		tpl.Status != types.SopTemplateStatusPublished {
		return nil, ErrSopTemplateUnpublished
	}
	rev, err := s.templates.GetRevision(ctx, tenantID, tpl.PublishedRevisionID)
	if err != nil {
		return nil, fmt.Errorf("读取发布版本失败：%w", err)
	}
	def, err := cloneDefinition(rev.Definition)
	if err != nil {
		return nil, err
	}
	// 发布快照可能来自旧版本/手改库：解析期就校验结构与类型，不要等到执行器里
	// 才因为未知类型报内部错误。
	if errs := engine.ValidateDefinition(&def, false); len(errs) > 0 {
		return nil, fmt.Errorf("%w：%s", ErrSopRunDefinitionInvalid, strings.Join(errs, "；"))
	}
	// 事项可选：指定时校验归属，并抄下项目的 KB 关联便于执行（Resolver 也查，
	// 这里只是提前在创建期拦住「拿别人事项 id 发起运行」这类错误）。
	itemID := strings.TrimSpace(in.ItemID)
	var item *types.SopItem
	if itemID != "" {
		it, err := s.items.GetByID(ctx, tenantID, itemID)
		if err != nil {
			return nil, fmt.Errorf("事项不存在或无权访问")
		}
		// 终态事项一律拒绝：引擎不会把 done/closed 联动成 in_progress，
		// 放行只会得到「事项已闭环、运行却还在跑」的矛盾状态。
		if types.IsSopItemTerminal(it.Status) {
			return nil, fmt.Errorf("%w（当前状态：%s）", ErrSopItemTerminalRun, it.Status)
		}
		item = it
	}
	// 从事项触发时，标题/描述/附件本就由事项承载（任务书「事项背景」直接读事项字段），
	// 模板把它们声明成必填也不该再拦一次，否则事项页触发/定时派发/MCP 全都会被拒。
	var satisfied map[string]bool
	if item != nil {
		satisfied = itemInputKeys
	}
	if err := validateRunInput(def.InputSchema, in.Input, satisfied); err != nil {
		return nil, err
	}

	run := &types.SopRun{
		TenantID:         tenantID,
		TemplateID:       tpl.ID,
		RevisionID:       rev.ID,
		WorkflowSnapshot: def,
		ProjectID:        tpl.ProjectID,
		ItemID:           itemID,
		TriggerKind:      firstNonEmptyStr(in.TriggerKind, types.SopRunTriggerManual),
		TriggerRefID:     in.TriggerRefID,
		Status:           types.SopRunQueued,
		CreatedBy:        userID,
	}
	if in.Input != nil {
		run.Input = in.Input
	}
	if item != nil {
		if run.ProjectID == "" {
			run.ProjectID = item.ProjectID
		} else if item.ProjectID != run.ProjectID {
			return nil, fmt.Errorf("该事项不属于模板所在项目")
		}
	}
	if err := s.runs.CreateRun(ctx, run); err != nil {
		return nil, err
	}
	// 回写事项的最近运行 id：事项详情靠它取运行详情/产物，缺了就只能显示「尚未执行」。
	// 失败只影响详情回看，不影响运行本身，因此不中断创建。
	if run.ItemID != "" {
		_ = s.items.SetLastRun(ctx, tenantID, run.ItemID, run.ID)
		if s.launchLog != nil {
			s.launchLog.RecordRunLaunch(ctx, tenantID, run.ItemID, run.ID)
		}
	}
	return run, nil
}

// itemInputKeys 是由事项本身承载的输入键：从事项发起运行、批量触发、定时派发时，
// 这些内容已经在任务书的「事项背景」里，模板即便把它们声明成必填也不该再拦一次。
var itemInputKeys = map[string]bool{
	"title": true, "description": true, "attachments": true,
}

// validateRunInput 校验运行输入：InputSchema 里的每个键都必须拿到非空值；
// satisfied 标为 true 的键由事项承载，不再要求运行输入里重复出现。
func validateRunInput(schema []string, input map[string]any, satisfied map[string]bool) error {
	var missing []string
	for _, key := range schema {
		k := strings.TrimSpace(key)
		if k == "" || satisfied[k] {
			continue
		}
		v, ok := input[k]
		if !ok || v == nil {
			missing = append(missing, k)
			continue
		}
		if text, isStr := v.(string); isStr && strings.TrimSpace(text) == "" {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w：%s", ErrSopRunInputMissing, strings.Join(missing, "、"))
	}
	return nil
}

// Get 取运行详情。
func (s *RunService) Get(ctx context.Context, tenantID uint64, id string) (*types.SopRun, error) {
	return s.runs.GetRun(ctx, tenantID, id)
}

// List 列运行（过滤 + 分页）。
func (s *RunService) List(
	ctx context.Context, tenantID uint64, f types.SopRunFilter, page, pageSize int,
) ([]types.SopRun, error) {
	list, err := s.runs.ListRuns(ctx, tenantID, f, page, pageSize)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []types.SopRun{}
	}
	return list, nil
}

// Stats 统计摘要（projectID 空=全租户）。
func (s *RunService) Stats(
	ctx context.Context, tenantID uint64, projectID string,
) (*types.SopRunStats, error) {
	return s.runs.StatsSummary(ctx, tenantID, projectID)
}

// cloneDefinition 用 JSON 往返做定义深拷贝（与仓储同口径，避免共享底层切片）。
func cloneDefinition(src types.SopDefinition) (types.SopDefinition, error) {
	raw, err := json.Marshal(src)
	if err != nil {
		return types.SopDefinition{}, fmt.Errorf("复制流程定义失败：%w", err)
	}
	var out types.SopDefinition
	if err := json.Unmarshal(raw, &out); err != nil {
		return types.SopDefinition{}, fmt.Errorf("复制流程定义失败：%w", err)
	}
	types.EnsureSopDefinitionSlices(&out)
	return out, nil
}
