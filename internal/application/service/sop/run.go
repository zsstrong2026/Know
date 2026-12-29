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
	"strconv"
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
	// ErrSopItemRunInFlight 同一事项已有在途轮次（排队/执行中/暂停中），不允许再起一轮：
	// 否则连点「触发」会压出多条并行运行，产物与成功次数都会被重复计。
	ErrSopItemRunInFlight = errors.New("该事项上一轮还没结束，请等它跑完再触发")
)

// CreateRunInput 创建运行的入参。
type CreateRunInput struct {
	TemplateID string
	ItemID     string
	Input      map[string]any
	// TriggerKind 空=manual；schedule/api/child_run 由 T35 等调用方显式给。
	TriggerKind  string
	TriggerRefID string
	// FromSchedule 本次触发来自「定时节奏」（定时派发或定时页的立即运行）。
	// 仅用于豁免「终态事项不可触发」的校验，不落库、不影响 trigger_kind 的记账。
	FromSchedule bool
}

// RunService 运行业务：创建（快照发布 revision）与统计。
type RunService struct {
	templates interfaces.SopTemplateRepository
	runs      interfaces.SopRunRepository
	projects  interfaces.SopProjectRepository
	items     interfaces.SopItemRepository
	// launchLog 记录「触发运行」的业务活动；未注入时跳过（活动只是留痕）。
	launchLog RunLaunchLogger
	// inventory 提供租户真实可用的技能/MCP 清单；未注入时跳过引用校验。
	inventory InventorySource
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

// WithInventory 注入真实资源清单，启用运行创建前的技能/MCP 存在性校验。
func (s *RunService) WithInventory(inv InventorySource) *RunService {
	s.inventory = inv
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
		// 内置模板是全局只读蓝图（tenant_id=0，无租户级 revision）：直接用其冻结定义作为快照。
		if !tpl.IsBuiltin {
			return nil, ErrSopTemplateUnpublished
		}
	}
	var def types.SopDefinition
	revisionID := tpl.PublishedRevisionID
	if tpl.IsBuiltin && strings.TrimSpace(tpl.PublishedRevisionID) == "" {
		def, err = cloneDefinition(tpl.Definition)
	} else {
		rev, rerr := s.templates.GetRevision(ctx, tenantID, tpl.PublishedRevisionID)
		if rerr != nil {
			if tpl.IsBuiltin {
				// 内置模板的发布快照按租户隔离，取不到时退回模板定义（全局只读蓝图）。
				def, err = cloneDefinition(tpl.Definition)
			} else {
				return nil, fmt.Errorf("读取发布版本失败：%w", rerr)
			}
		} else {
			def, err = cloneDefinition(rev.Definition)
		}
	}
	if err != nil {
		return nil, err
	}
	// 发布快照可能来自旧版本/手改库：解析期就校验结构与类型，不要等到执行器里
	// 才因为未知类型报内部错误。
	if errs := engine.ValidateDefinition(&def, false); len(errs) > 0 {
		return nil, fmt.Errorf("%w：%s", ErrSopRunDefinitionInvalid, strings.Join(errs, "；"))
	}
	// 运行前强校验：节点引用的技能/MCP 必须真实存在，否则在发起时就明确拒绝，
	// 避免节点跑到一半才因能力缺失静默失败。
	if s.inventory != nil {
		inv, err := s.inventory.Inventory(ctx, tenantID)
		if err != nil {
			return nil, err
		}
		if errs := ValidateDefinitionInventory(&def, inv); len(errs) > 0 {
			return nil, fmt.Errorf("%w：%s", ErrSopRunDefinitionInvalid, strings.Join(errs, "；"))
		}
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
		// 例外只有定时来源：done/closed 本就是加入定时的准入门槛（样板已闭环），
		// 定时只是按节奏重复产出、不推进事项状态；已取消事项仍不允许跑，
		// 且要求事项确实在定时清单内（ScheduleStatus 非空），避免伪造该标记绕过校验。
		if types.IsSopItemTerminal(it.Status) &&
			!(in.FromSchedule && types.IsSopItemScheduleReady(it.Status) && it.ScheduleStatus != "") {
			return nil, fmt.Errorf("%w（当前状态：%s）", ErrSopItemTerminalRun, it.Status)
		}
		// 同一事项同时只允许一轮在途运行：列表的「触发」按钮在 queued 阶段仍可再点，
		// 没有这道闸就会压出多条并行运行，引擎、产物与成功次数都会各算一份。
		if active, err := s.runs.CountActiveRunsByItem(ctx, tenantID, it.ID); err != nil {
			return nil, err
		} else if active > 0 {
			return nil, ErrSopItemRunInFlight
		}
		item = it
	}
	// 从事项触发时，标题/描述/附件本就由事项承载（任务书「事项背景」直接读事项字段），
	// 模板把它们声明成必填也不该再拦一次，否则事项页触发/定时派发/MCP 全都会被拒。
	var satisfied map[string]bool
	if item != nil {
		satisfied = itemInputKeys
	}
	// 运行输入解析：按模板 input_params 补默认值/校验类型与必填，同时兼容旧 input_schema。
	// 解析结果冻结进 run.Input 快照——后续模板改默认值不影响这一轮运行。
	resolvedInput, err := ResolveRunInput(&def, in.Input, satisfied)
	if err != nil {
		return nil, err
	}

	run := &types.SopRun{
		TenantID:         tenantID,
		TemplateID:       tpl.ID,
		RevisionID:       revisionID,
		WorkflowSnapshot: def,
		ProjectID:        tpl.ProjectID,
		ItemID:           itemID,
		TriggerKind:      firstNonEmptyStr(in.TriggerKind, types.SopRunTriggerManual),
		TriggerRefID:     in.TriggerRefID,
		Status:           types.SopRunQueued,
		CreatedBy:        userID,
		Input:            resolvedInput,
		// 独立事项开关在运行创建时冻结：同一 run 所有节点口径一致（Q8）。
		ContextIsolated: item != nil && item.ContextIsolated,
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

// ResolveRunInput 解析运行输入快照：合并 input_params 默认值、校验必填/类型，
// 同时兼容只声明了旧 input_schema（字符串键列表）的模板。
//
// 返回新的 map（不修改入参）；缺失必填项按旧口径返回 ErrSopRunInputMissing。
func ResolveRunInput(
	def *types.SopDefinition, input map[string]any, satisfied map[string]bool,
) (map[string]any, error) {
	if def == nil {
		def = &types.SopDefinition{}
	}
	resolved := make(map[string]any, len(input)+len(def.InputParams))
	for k, v := range input {
		resolved[k] = v
	}
	declared := map[string]bool{}
	var missing []string
	for _, p := range def.InputParams {
		key := strings.TrimSpace(p.Key)
		if key == "" {
			continue
		}
		declared[key] = true
		if satisfied[key] {
			continue
		}
		val, ok := resolved[key]
		if !ok || isBlankInputValue(val) {
			if defVal := strings.TrimSpace(p.Default); defVal != "" {
				if coerced, ok := coerceInputValue(defVal, p.Type); ok {
					resolved[key] = coerced
				}
			}
			// input_params 只用于占位符渲染：缺必填不再阻塞事项运行（Q4 口径），
			// 有默认值则补默认，没有就留空传给脚本/动作。
			continue
		}
		coerced, ok := coerceInputValue(val, p.Type)
		if !ok {
			return nil, fmt.Errorf("%w：%s 应为 %s 类型", ErrSopRunInputMissing, key, p.Type)
		}
		resolved[key] = coerced
	}
	// 旧 input_schema：未出现在 input_params 的键按必填校验（保持旧模板行为）。
	for _, rawKey := range def.InputSchema {
		key := strings.TrimSpace(rawKey)
		if key == "" || declared[key] || satisfied[key] {
			continue
		}
		val, ok := resolved[key]
		if !ok || isBlankInputValue(val) {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("%w：%s", ErrSopRunInputMissing, strings.Join(missing, "、"))
	}
	return resolved, nil
}

// isBlankInputValue 空字符串/空白字符串/空 map 视为未填（数字 0、false 不算空）。
func isBlankInputValue(v any) bool {
	switch val := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(val) == ""
	default:
		return false
	}
}

// coerceInputValue 按参数类型把输入值归一成目标类型（空类型按原值透传）。
func coerceInputValue(v any, typ string) (any, bool) {
	switch strings.ToLower(strings.TrimSpace(typ)) {
	case "number":
		switch n := v.(type) {
		case float64, float32, int, int64:
			return n, true
		case string:
			f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
			if err == nil {
				return f, true
			}
			return nil, false
		default:
			return nil, false
		}
	case "boolean":
		switch b := v.(type) {
		case bool:
			return b, true
		case string:
			switch strings.ToLower(strings.TrimSpace(b)) {
			case "true", "1", "yes", "是":
				return true, true
			case "false", "0", "no", "否":
				return false, true
			}
			return nil, false
		default:
			return nil, false
		}
	default:
		return v, true
	}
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

// ListPaged 列运行并返回命中总数（运行记录页服务端分页用）。
func (s *RunService) ListPaged(
	ctx context.Context, tenantID uint64, f types.SopRunFilter, page, pageSize int,
) ([]types.SopRun, int64, error) {
	list, err := s.List(ctx, tenantID, f, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	total, err := s.runs.CountRuns(ctx, tenantID, f)
	if err != nil {
		return nil, 0, err
	}
	return list, total, nil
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
