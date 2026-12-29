// item.go 是事项（工作项）的业务层：编号分配、派生执行态、状态机、批量迁移，
// 以及附件/澄清/活动的读写。
//
// 三条不可越界的口径：
//  1. 事项状态的唯一写入口是仓储的 UpdateStatus（内部过 CanTransitSopItem）；
//     本层不直接写 status 列，只负责把状态机错误翻译成白话。引擎通过
//     ItemStatusUpdater 接口调用同一入口（于是 8 态状态机只在一处裁决）。
//  2. 编号 <code>-<n> 在事务内由项目游标分配（AllocItemNo），并发创建不会撞号。
//  3. 派生字段（执行情况/进度/当前环节）不落库：每次列表按「每个事项最近一次运行」
//     现算，避免出现「运行推进了但事项列表没变」的两份事实。
package sop

import (
	"context"
	"errors"
	"fmt"
	"log"
	"mime"
	"path"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// 事项层业务错误（handler 据此映射 400/404，前端直接展示文案）。
var (
	ErrSopItemTitleRequired  = errors.New("事项标题不能为空")
	ErrSopItemTooMany        = errors.New("一次最多处理 200 个事项")
	ErrSopAttachmentEmpty    = errors.New("附件内容为空")
	ErrSopAttachmentTooLarge = errors.New("附件超过 10MB 上限")
	ErrSopAttachmentType     = errors.New("不支持该附件类型")
	ErrSopClarificationOpen  = errors.New("该澄清已经答复，不能重复答复")
	// ErrSopIllegalTransition 状态机不允许的迁移（handler 映射 400）。
	ErrSopIllegalTransition = errors.New("事项状态迁移不合法")
	// ErrSopStatusChangedByOther 状态在操作期间被他人改走：提示刷新而不是假装成功。
	ErrSopStatusChangedByOther = errors.New("状态已被他人变更，请刷新后重试")
	// ErrSopItemCannotClose 当前状态在状态机里走不到「已关闭」。
	ErrSopItemCannotClose = errors.New("当前状态无法关闭，请先推进事项")
	// ErrSopItemTemplateRequired 模板方式为 custom 但没有指定可用模板。
	ErrSopItemTemplateRequired = errors.New("指定模板时必须选择一个已发布模板")
	// ErrSopItemTemplateModeInvalid 模板方式取值非法。
	ErrSopItemTemplateModeInvalid = errors.New("模板方式只能是 custom、default 或 none")
	// ErrSopItemManualNotLaunchable 手动事项（不挂模板）不可触发 SOP。
	ErrSopItemManualNotLaunchable = errors.New("该事项为手动事项（未挂模板），请先绑定模板后再触发")
	// ErrSopItemNoTemplate 既未指定模板、项目也未配置默认模板，无法解析触发模板。
	ErrSopItemNoTemplate = errors.New("该事项没有可用的流程模板，请先绑定模板或配置项目默认模板")
)

// 事项附件口径（与 PM 需求附件一致：白名单 + 大小上限 + 文本抽取）。
const (
	sopAttachmentMaxSize    = 10 << 20
	sopAttachmentTextMaxLen = 20000
	sopBulkLimit            = 200
)

// sopSourceInternal 是「平台新建」来源键（与落库默认值一致）。
const sopSourceInternal = "internal"

// sopAttachmentExts 允许上传的附件扩展名（图片 + 常见文档）。
var sopAttachmentExts = map[string]struct{}{
	".png": {}, ".jpg": {}, ".jpeg": {}, ".gif": {}, ".webp": {},
	".pdf": {},
	".doc": {}, ".docx": {},
	".xls": {}, ".xlsx": {},
	".ppt": {}, ".pptx": {},
	".txt": {}, ".md": {}, ".csv": {}, ".json": {},
}

// sopAttachmentTextExts 可抽取纯文本作为任务书上下文的扩展名。
var sopAttachmentTextExts = map[string]struct{}{
	".txt": {}, ".md": {}, ".csv": {}, ".json": {},
}

// CreateItemInput 新建事项的请求（来源缺省 internal；状态固定 backlog）。
type CreateItemInput struct {
	Title        string
	Description  string
	Kind         string
	Priority     string
	Source       string
	Proposer     string
	Owner        string
	Tags         []string
	TemplateID   string
	TemplateMode string
	KBID         string
	IsBig        bool
	ParentID     string
	// ContextIsolated 独立事项：运行时不注入其他事项的进度与结论（默认 false = 共享）。
	ContextIsolated bool
}

// UpdateItemInput 修改事项可编辑字段（状态不在此：唯一入口是 UpdateStatus）。
type UpdateItemInput struct {
	Title        *string
	Description  *string
	Kind         *string
	Priority     *string
	Source       *string
	Proposer     *string
	Owner        *string
	Tags         *[]string
	TemplateID   *string
	TemplateMode *string
	KBID         *string
	Outcome      *map[string]any
	DomainData   *map[string]any
	// ContextIsolated 独立事项开关（nil 不修改）。
	ContextIsolated *bool
}

// BulkResult 批量迁移结果：成功与被跳过（状态机不允许 / 正在执行 / 不存在）分开返回。
type BulkResult struct {
	Updated []string `json:"updated"`
	Skipped []string `json:"skipped"`
}

// ItemService 事项业务（实现 engine.ItemStatusUpdater）。
type ItemService struct {
	projects interfaces.SopProjectRepository
	items    interfaces.SopItemRepository
	extras   interfaces.SopItemExtraRepository
	runs     interfaces.SopRunRepository
	// sessions 供事项详情列分析会话/节点会话；未注入时该 tab 为空。
	sessions SessionLister
	// schedule 供「重开闭环事项」联动暂停定时；未注入时只做状态迁移。
	schedule schedulePauser
	// templates 供校验「指定模板」是否为已发布模板；未注入时跳过存在性校验。
	templates interfaces.SopTemplateRepository
}

// WithTemplates 注入模板仓储：custom 模式下校验模板存在且已发布。
func (s *ItemService) WithTemplates(templates interfaces.SopTemplateRepository) *ItemService {
	s.templates = templates
	return s
}

// resolveTemplateBinding 归一化模板方式与模板 id，并在可校验时要求 custom 模板已发布。
func (s *ItemService) resolveTemplateBinding(
	ctx context.Context, tenantID uint64, rawMode, rawTemplateID string,
) (string, string, error) {
	mode := strings.TrimSpace(rawMode)
	tid := strings.TrimSpace(rawTemplateID)
	if mode == "" {
		mode = types.NormalizeSopTemplateMode("", tid)
	}
	switch mode {
	case types.SopTemplateModeCustom:
		if tid == "" {
			return "", "", ErrSopItemTemplateRequired
		}
		if s.templates != nil {
			tpl, err := s.templates.GetByID(ctx, tenantID, tid)
			if err != nil || tpl == nil {
				return "", "", ErrSopItemTemplateRequired
			}
			if tpl.Status != types.SopTemplateStatusPublished {
				return "", "", ErrSopItemTemplateRequired
			}
		}
		return types.SopTemplateModeCustom, tid, nil
	case types.SopTemplateModeDefault, types.SopTemplateModeNone:
		return mode, "", nil
	default:
		return "", "", ErrSopItemTemplateModeInvalid
	}
}

// schedulePauser 是重开联动所需的窄接口（真实实现 = ItemScheduleService）。
// 用窄接口而不是具体类型，避免事项层与调度实现互相引用。
type schedulePauser interface {
	PauseForReopen(ctx context.Context, tenantID uint64, itemID string)
}

// WithSchedule 注入定时调度服务：事项从闭环态重开时自动暂停定时。
func (s *ItemService) WithSchedule(p schedulePauser) *ItemService {
	s.schedule = p
	return s
}

// pauseScheduleOnReopen 让调度服务把该事项的定时置为暂停（原因 reopen）。
func (s *ItemService) pauseScheduleOnReopen(ctx context.Context, tenantID uint64, itemID string) {
	if s.schedule == nil {
		return
	}
	s.schedule.PauseForReopen(ctx, tenantID, itemID)
}

// isSopItemReopen 判断一次状态迁移是否为「重开」：从闭环态退回到非闭环态。
// 重开意味着成果要返工，定时节奏随之失去意义，需要自动暂停（人工恢复即可续跑）。
func isSopItemReopen(from, to string) bool {
	if from != types.SopItemStatusDone && from != types.SopItemStatusClosed {
		return false
	}
	return to != types.SopItemStatusDone && to != types.SopItemStatusClosed
}

// SessionLister 是事项会话清单所需的会话读能力（真实实现 = SessionService）。
type SessionLister interface {
	ListByDescriptionPrefix(ctx context.Context, tenantID uint64, userID, prefix string) ([]*types.Session, error)
}

// WithSessions 注入会话读能力（事项详情「会话」tab）。
func (s *ItemService) WithSessions(l SessionLister) *ItemService {
	s.sessions = l
	return s
}

// 编译期断言：引擎只依赖 UpdateStatus 这一个入口。
var _ interface {
	UpdateStatus(ctx context.Context, tenantID uint64, id, to string) error
} = (*ItemService)(nil)

// NewItemService 构造事项服务；runs 可 nil（列表派生退化为「无运行」）。
func NewItemService(
	projects interfaces.SopProjectRepository, items interfaces.SopItemRepository,
	extras interfaces.SopItemExtraRepository, runs interfaces.SopRunRepository,
) *ItemService {
	return &ItemService{projects: projects, items: items, extras: extras, runs: runs}
}

// Create 新建事项：事务内分配编号 → 组装 → 落库 → 业务活动。
//
// 编号格式 `<code>-<n>` 由项目游标决定；父项（IsBig 或带 ParentID）规则在 T62/T63
// 展开，这里只做「父项不存在就报错」的最小校验，避免孤儿。
func (s *ItemService) Create(
	ctx context.Context, tenantID uint64, userID, projectID string, in CreateItemInput,
) (*types.SopItem, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, ErrSopItemTitleRequired
	}
	proj, err := s.projects.GetByID(ctx, tenantID, projectID)
	if err != nil {
		return nil, err
	}
	tplMode, tplID, err := s.resolveTemplateBinding(ctx, tenantID, in.TemplateMode, in.TemplateID)
	if err != nil {
		return nil, err
	}
	no, err := s.projects.AllocItemNo(ctx, tenantID, projectID)
	if err != nil {
		return nil, fmt.Errorf("分配事项编号失败：%w", err)
	}
	it := &types.SopItem{
		TenantID:        tenantID,
		ProjectID:       projectID,
		No:              fmt.Sprintf("%s-%d", proj.Code, no),
		Title:           title,
		Status:          types.SopItemStatusBacklog,
		Kind:            firstNonEmptyStr(in.Kind, "requirement"),
		Priority:        firstNonEmptyStr(in.Priority, "P2"),
		Source:          firstNonEmptyStr(in.Source, sopSourceInternal),
		Proposer:        in.Proposer,
		Owner:           in.Owner,
		Tags:            in.Tags,
		TemplateID:      tplID,
		TemplateMode:    tplMode,
		KBID:            in.KBID,
		IsBig:           in.IsBig,
		ParentID:        strings.TrimSpace(in.ParentID),
		ContextIsolated: in.ContextIsolated,
		CreatedBy:       userID,
	}
	it.Description = in.Description
	if it.ParentID != "" {
		if _, err := s.items.GetByID(ctx, tenantID, it.ParentID); err != nil {
			return nil, fmt.Errorf("父事项不存在：%w", err)
		}
	}
	if err := s.items.Create(ctx, it); err != nil {
		return nil, err
	}
	s.logActivity(ctx, tenantID, it.ID, userID, "create", "新建事项 "+it.No)
	return it, nil
}

// firstNonEmptyStr 返回第一个非空字符串。
func firstNonEmptyStr(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

// Get 取事项详情（带派生字段）。
func (s *ItemService) Get(ctx context.Context, tenantID uint64, id string) (*types.SopItem, error) {
	return s.items.GetByID(ctx, tenantID, id)
}

// Update 修改可编辑字段；状态列由仓储强制保持原值（唯一入口是 UpdateStatus）。
func (s *ItemService) Update(
	ctx context.Context, tenantID uint64, userID, id string, in UpdateItemInput,
) (*types.SopItem, error) {
	it, err := s.items.GetByID(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if in.Title != nil {
		title := strings.TrimSpace(*in.Title)
		if title == "" {
			return nil, ErrSopItemTitleRequired
		}
		it.Title = title
	}
	applyStr := func(dst *string, src *string) {
		if src != nil {
			*dst = *src
		}
	}
	applyStr(&it.Description, in.Description)
	applyStr(&it.Kind, in.Kind)
	applyStr(&it.Priority, in.Priority)
	applyStr(&it.Source, in.Source)
	applyStr(&it.Proposer, in.Proposer)
	applyStr(&it.Owner, in.Owner)
	// 模板方式与模板 id 必须成组校验：显式传 mode 时按 mode 归一化；只传 template_id 时保持旧接口语义。
	if in.TemplateMode != nil {
		rawMode := strings.TrimSpace(*in.TemplateMode)
		candidateTID := strings.TrimSpace(it.TemplateID)
		if in.TemplateID != nil {
			candidateTID = strings.TrimSpace(*in.TemplateID)
		}
		if rawMode == "" {
			rawMode = strings.TrimSpace(it.TemplateMode)
			if rawMode == "" {
				rawMode = types.NormalizeSopTemplateMode("", candidateTID)
			}
		}
		if rawMode != types.SopTemplateModeCustom && rawMode != types.SopTemplateModeDefault &&
			rawMode != types.SopTemplateModeNone {
			return nil, ErrSopItemTemplateModeInvalid
		}
		mode, tid, err := s.resolveTemplateBinding(ctx, tenantID, rawMode, candidateTID)
		if err != nil {
			return nil, err
		}
		it.TemplateMode = mode
		it.TemplateID = tid
	} else if in.TemplateID != nil {
		tid := strings.TrimSpace(*in.TemplateID)
		if tid == "" {
			it.TemplateMode = types.SopTemplateModeDefault
			it.TemplateID = ""
		} else {
			mode, resolved, err := s.resolveTemplateBinding(ctx, tenantID, types.SopTemplateModeCustom, tid)
			if err != nil {
				return nil, err
			}
			it.TemplateMode = mode
			it.TemplateID = resolved
		}
	}
	applyStr(&it.KBID, in.KBID)
	if in.Tags != nil {
		it.Tags = *in.Tags
	}
	if in.Outcome != nil {
		it.Outcome = *in.Outcome
	}
	if in.DomainData != nil {
		it.DomainData = *in.DomainData
	}
	if in.ContextIsolated != nil {
		it.ContextIsolated = *in.ContextIsolated
	}
	if err := s.items.Update(ctx, it); err != nil {
		return nil, err
	}
	s.logActivity(ctx, tenantID, id, userID, "update", "修改事项")
	s.logAudit(ctx, tenantID, id, userID, "update", "修改事项")
	return it, nil
}

// SaveAIAnalysis 把一次 AI 分析结论写进事项 domain_data（保留其它领域字段）。
//
// 后台助手不改业务字段，所以只动 domain_data.ai_analysis / ai_analysis_at，
// 并落一条 audit 留痕：分析结论进了事项，操作日志要能看出来。
func (s *ItemService) SaveAIAnalysis(
	ctx context.Context, tenantID uint64, itemID, content string,
) error {
	text := strings.TrimSpace(content)
	if text == "" {
		return nil
	}
	it, err := s.items.GetByID(ctx, tenantID, itemID)
	if err != nil {
		return err
	}
	data := make(map[string]any, len(it.DomainData)+2)
	for k, v := range it.DomainData {
		data[k] = v
	}
	data["ai_analysis"] = text
	data["ai_analysis_at"] = time.Now().Format(time.RFC3339)
	// 直接走仓储：这是系统写入，不该触发「修改事项」的业务活动与更新时间语义之外的副作用。
	it.DomainData = data
	if err := s.items.Update(ctx, it); err != nil {
		return err
	}
	s.logAudit(ctx, tenantID, itemID, "system", "ai_analyze", "写入 AI 分析结论")
	return nil
}

// Delete 软删事项：大项是容器，连同子项一起软删，不留孤立子项。
//
// 子项按「是否存在 parent_id」判定而不是看 is_big：is_big 可被误清、历史数据也可能
// parent_id 有值但 is_big=false，按标记判定会留下孤儿。
func (s *ItemService) Delete(ctx context.Context, tenantID uint64, userID, id string) error {
	it, err := s.items.GetByID(ctx, tenantID, id)
	if err != nil {
		return err
	}
	children, err := s.items.ListWithDerived(ctx, tenantID, it.ProjectID,
		types.SopItemFilter{ParentID: &id}, nil, nil)
	if err != nil {
		return err
	}
	for _, kid := range children {
		// 活动要在软删之前写：AddActivity 校验事项在租户内存在（软删视为不存在）。
		s.logActivity(ctx, tenantID, kid.ID, userID, "delete", "随大项 "+it.No+" 一并删除")
		s.logAudit(ctx, tenantID, kid.ID, userID, "delete", "随大项 "+it.No+" 一并删除")
		if err := s.items.Delete(ctx, tenantID, kid.ID); err != nil {
			return err
		}
	}
	s.logActivity(ctx, tenantID, id, userID, "delete", "删除事项")
	s.logAudit(ctx, tenantID, id, userID, "delete", "删除事项")
	if err := s.items.Delete(ctx, tenantID, id); err != nil {
		return err
	}
	// 运行记录跟随事项一起清理：事项已删，运行失去归属（列表上「关联事项」为空），
	// 留着只会产生孤儿数据。子项与父项都要清，父项历史上也可能有运行。
	s.deleteItemRuns(ctx, tenantID, append(childrenIDs(children), id)...)
	return nil
}

// childrenIDs 取子项 id 列表（Delete 级联清理运行记录用）。
func childrenIDs(children []types.SopItemWithDerived) []string {
	ids := make([]string, 0, len(children))
	for _, kid := range children {
		ids = append(ids, kid.ID)
	}
	return ids
}

// deleteItemRuns 逐个事项清理运行记录（含节点运行与产物）。
//
// 失败只记日志：事项已经删除，运行清理属于伴随动作，不应该让删除操作在
// 用户侧变成「失败但事项已消失」的异常态。
func (s *ItemService) deleteItemRuns(ctx context.Context, tenantID uint64, itemIDs ...string) {
	if s.runs == nil {
		return
	}
	for _, itemID := range itemIDs {
		if _, err := s.runs.DeleteRunsByItem(ctx, tenantID, itemID); err != nil {
			log.Printf("[sop-item] 清理事项 %s 的运行记录失败：%v", itemID, err)
		}
	}
}

// UpdateStatus 状态迁移（引擎与 HTTP 共用同一入口）。
func (s *ItemService) UpdateStatus(ctx context.Context, tenantID uint64, id, to string) error {
	from := s.currentStatus(ctx, tenantID, id)
	if err := s.transit(ctx, tenantID, id, to); err != nil {
		return err
	}
	s.logActivity(ctx, tenantID, id, "system", "status", "状态变更为 "+to)
	s.advanceParentIfAllDone(ctx, tenantID, id, to)
	if isSopItemReopen(from, to) {
		s.pauseScheduleOnReopen(ctx, tenantID, id)
	}
	return nil
}

// transit 只做状态机裁决与落库，不写活动（多步推进只在终点记一条，避免活动流刷屏）。
func (s *ItemService) transit(ctx context.Context, tenantID uint64, id, to string) error {
	from := s.currentStatus(ctx, tenantID, id)
	if !types.CanTransitSopItem(from, to) {
		return fmt.Errorf("%w：%s → %s", ErrSopIllegalTransition, from, to)
	}
	if err := s.items.UpdateStatus(ctx, tenantID, id, to); err != nil {
		if errors.Is(err, repository.ErrSopItemStatusConflict) {
			return ErrSopStatusChangedByOther
		}
		return err
	}
	return nil
}

// Close 把事项推进到「已关闭」：按状态机最短合法路径逐步迁移（backlog 需经
// todo→in_progress→in_review→done），最终仍由 UpdateStatus 的唯一裁决点落库。
// 当前状态到不了 closed 时返回 ErrSopItemCannotClose（handler 映射 400）。
func (s *ItemService) Close(ctx context.Context, tenantID uint64, userID, id string) error {
	it, err := s.items.GetByID(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if it.Status == types.SopItemStatusClosed {
		return nil
	}
	path := types.SopItemStatusPath(it.Status, types.SopItemStatusClosed)
	if len(path) == 0 {
		return ErrSopItemCannotClose
	}
	for _, step := range path {
		if err := s.transit(ctx, tenantID, id, step); err != nil {
			return err
		}
	}
	s.logActivity(ctx, tenantID, id, userID, "close", "关闭事项")
	s.logAudit(ctx, tenantID, id, userID, "close", "关闭事项")
	s.advanceParentIfAllDone(ctx, tenantID, id, types.SopItemStatusClosed)
	return nil
}

// advanceParentIfAllDone 子项进入终态后检查兄弟项：全部 done/closed 就把父项推进为 done。
//
// 父项走同一个 UpdateStatus 入口（8 态状态机只在一处裁决），拒绝迁移时只记日志，
// 绝不因为父项推不动而回滚子项的写入。
func (s *ItemService) advanceParentIfAllDone(ctx context.Context, tenantID uint64, childID, to string) {
	if to != types.SopItemStatusDone && to != types.SopItemStatusClosed {
		return
	}
	kid, err := s.items.GetByID(ctx, tenantID, childID)
	if err != nil || kid.ParentID == "" {
		return
	}
	siblings, err := s.items.ListWithDerived(ctx, tenantID, kid.ProjectID,
		types.SopItemFilter{ParentID: &kid.ParentID}, nil, nil)
	if err != nil {
		log.Printf("[sop-item] 事项 %s 读取兄弟项失败：%v", childID, err)
		return
	}
	for _, sib := range siblings {
		if sib.Status != types.SopItemStatusDone && sib.Status != types.SopItemStatusClosed {
			return
		}
	}
	// 父项可能停在 backlog（大项常是新建后直接拆分）：8 态状态机不允许 backlog→done，
	// 按最短路逐步迁移，每一步都走同一个 UpdateStatus 入口（状态机只在一处裁决）。
	parent, err := s.items.GetByID(ctx, tenantID, kid.ParentID)
	if err != nil {
		return
	}
	for _, step := range types.SopItemStatusPath(parent.Status, types.SopItemStatusDone) {
		if err := s.UpdateStatus(ctx, tenantID, kid.ParentID, step); err != nil {
			log.Printf("[sop-item] 父项 %s 自动推进到 %s 失败：%v", kid.ParentID, step, err)
			return
		}
	}
	s.logActivity(ctx, tenantID, kid.ParentID, "system", "auto_done", "子项全部完成，大项自动完成")
}

// currentStatus 读当前状态；读失败返回空串（状态机对空串一律拒绝，等价于「不存在」）。
func (s *ItemService) currentStatus(ctx context.Context, tenantID uint64, id string) string {
	it, err := s.items.GetByID(ctx, tenantID, id)
	if err != nil || it == nil {
		return ""
	}
	return it.Status
}

// BulkUpdateStatus 批量迁移：正在执行（running/intervene）的事项跳过并回传，
// 其余逐个过状态机；非法迁移同样进 skipped，不中断整批。
func (s *ItemService) BulkUpdateStatus(
	ctx context.Context, tenantID uint64, userID string, ids []string, to string,
) (*BulkResult, error) {
	if len(ids) == 0 {
		return &BulkResult{Updated: []string{}, Skipped: []string{}}, nil
	}
	if len(ids) > sopBulkLimit {
		return nil, ErrSopItemTooMany
	}
	skip := make(map[string]bool, len(ids))
	reopen := make(map[string]bool, len(ids))
	for _, id := range ids {
		it, err := s.items.GetByID(ctx, tenantID, id)
		if err != nil || it == nil {
			skip[id] = true // 不存在也跳过（不报错），批量语义是「能做的做掉」
			continue
		}
		if s.isRunning(ctx, it) {
			skip[id] = true
			continue
		}
		if isSopItemReopen(it.Status, to) {
			reopen[id] = true
		}
	}
	updated, skipped := s.items.BulkUpdateStatus(ctx, tenantID, ids, to, skip)
	for _, id := range updated {
		s.logActivity(ctx, tenantID, id, userID, "status", "批量变更为 "+to)
		if reopen[id] {
			s.pauseScheduleOnReopen(ctx, tenantID, id)
		}
	}
	if updated == nil {
		updated = []string{}
	}
	if skipped == nil {
		skipped = []string{}
	}
	return &BulkResult{Updated: updated, Skipped: skipped}, nil
}

// isRunning 判断事项的派生执行情况是否为「正在推进」或「需要介入」。
func (s *ItemService) isRunning(ctx context.Context, it *types.SopItem) bool {
	if it == nil {
		return true // 不存在也跳过（不报错），批量语义是「能做的做掉」
	}
	status, hasRun := s.latestRunStatus(ctx, it.TenantID, it.ID)
	switch types.DeriveExecState(it.Status, status, hasRun) {
	case types.SopExecStateRunning, types.SopExecStateIntervene:
		return true
	}
	return false
}

// ListWithDerived 列表 + 派生字段：先按「每个事项最近一次运行」聚合，再交给仓储
// 一次算完（T2 的纯函数），避免逐行回查。
func (s *ItemService) ListWithDerived(
	ctx context.Context, tenantID uint64, projectID string, f types.SopItemFilter,
) ([]types.SopItemWithDerived, error) {
	runStatusByItem, schedStatusByItem, nodeRunsByItem, err := s.aggregateRuns(ctx, tenantID, projectID)
	if err != nil {
		return nil, err
	}
	list, err := s.items.ListWithDerived(ctx, tenantID, projectID, f, runStatusByItem, nodeRunsByItem)
	if err != nil {
		return nil, err
	}
	list, err = s.rollupParents(ctx, tenantID, projectID, list, runStatusByItem, nodeRunsByItem)
	if err != nil {
		return nil, err
	}
	// 「最近结果」列与「最近一轮」列各用各的口径：事项侧看主线轮次，定时页看定时轮次。
	for i := range list {
		list[i].LastRunStatus = runStatusByItem[list[i].ID]
		list[i].ScheduledLastRunStatus = schedStatusByItem[list[i].ID]
	}
	// 产物按来源拆两套：事项侧只看人工主线轮次，定时侧只看定时轮次。
	// 一次分组查询覆盖整个项目，不随行数放大。
	if s.runs != nil && strings.TrimSpace(projectID) != "" {
		if mainCounts, schedCounts, err := s.runs.CountArtifactsByItem(ctx, tenantID, projectID); err == nil {
			for i := range list {
				list[i].ArtifactCount = mainCounts[list[i].ID]
				list[i].ScheduledArtifactCount = schedCounts[list[i].ID]
			}
		}
	}
	return list, nil
}

// rollupParents 给大项补子项计数与汇总执行情况。
//
// 大项自己的运行历史没有意义（大项不能直接触发），列表上的「执行情况」必须是子项
// 汇总（spec §3.10：intervene>running>pr>全 closed，空容器=none）。子项状态按项目
// 全量算一次——过滤条件可能把子项筛掉，用筛选后的行汇总会得出错误的 none。
func (s *ItemService) rollupParents(
	ctx context.Context, tenantID uint64, projectID string,
	list []types.SopItemWithDerived,
	runStatusByItem map[string]string, nodeRunsByItem map[string][]string,
) ([]types.SopItemWithDerived, error) {
	hasBig := false
	for _, it := range list {
		if it.IsBig {
			hasBig = true
			break
		}
	}
	if !hasBig || strings.TrimSpace(projectID) == "" {
		return list, nil
	}
	all, err := s.items.ListWithDerived(ctx, tenantID, projectID, types.SopItemFilter{},
		runStatusByItem, nodeRunsByItem)
	if err != nil {
		return nil, err
	}
	kidsOf := map[string][]types.SopItemWithDerived{}
	for _, it := range all {
		if it.ParentID != "" {
			kidsOf[it.ParentID] = append(kidsOf[it.ParentID], it)
		}
	}
	for i := range list {
		if !list[i].IsBig {
			continue
		}
		kids := kidsOf[list[i].ID]
		states := make([]string, 0, len(kids))
		done := 0
		for _, kid := range kids {
			states = append(states, kid.ExecState)
			if kid.Status == types.SopItemStatusDone || kid.Status == types.SopItemStatusClosed {
				done++
			}
		}
		exec := types.DeriveParentExecState(states)
		list[i].ChildTotal = len(kids)
		list[i].ChildDone = done
		list[i].ChildExec = exec
		list[i].ExecState = exec
	}
	return list, nil
}

// aggregateRuns 汇总项目内每个事项的「最近一次运行状态」「最近一次定时轮次状态」
// 与「该次主运行的节点引用」。
//
// 只算最近一次：更早的运行属于历史，混进来会让进度与当前环节失真。
// 两套状态分开算：事项的「执行情况」只看人工主线轮次，定时页的「最近一轮」只看定时轮次。
func (s *ItemService) aggregateRuns(
	ctx context.Context, tenantID uint64, projectID string,
) (mainStatus, schedStatus map[string]string, nodeRefs map[string][]string, err error) {
	mainStatus = map[string]string{}
	schedStatus = map[string]string{}
	nodeRefs = map[string][]string{}
	if s.runs == nil || strings.TrimSpace(projectID) == "" {
		return mainStatus, schedStatus, nodeRefs, nil
	}
	runs, err := s.runs.ListRuns(ctx, tenantID, types.SopRunFilter{ProjectID: projectID}, 0, 0)
	if err != nil {
		return nil, nil, nil, err
	}
	// ListRuns 按 created_at 倒序：每个事项第一次见到的那条就是最近一次。
	latest := map[string]types.SopRun{}
	for _, run := range runs {
		if run.ItemID == "" {
			continue
		}
		if run.TriggerKind == types.SopRunTriggerItemSchedule {
			if _, ok := schedStatus[run.ItemID]; !ok {
				schedStatus[run.ItemID] = run.Status
			}
			continue
		}
		if _, ok := latest[run.ItemID]; !ok {
			latest[run.ItemID] = run
		}
	}
	for itemID, run := range latest {
		mainStatus[itemID] = run.Status
		nrs, err := s.runs.ListNodeRuns(ctx, tenantID, run.ID)
		if err != nil {
			continue // 节点读失败只影响进度展示，不让整页失败
		}
		refs := make([]string, 0, len(nrs))
		for _, nr := range nrs {
			refs = append(refs, nr.Status+types.SopNodeRefSep+sopNodeName(&run, nr.NodeID))
		}
		nodeRefs[itemID] = refs
	}
	return mainStatus, schedStatus, nodeRefs, nil
}

// latestRunStatus 取某事项最近一次运行的状态（没有运行返回 ""、false）。
func (s *ItemService) latestRunStatus(
	ctx context.Context, tenantID uint64, itemID string,
) (string, bool) {
	if s.runs == nil {
		return "", false
	}
	runs, err := s.runs.ListRuns(ctx, tenantID, types.SopRunFilter{
		ItemID:              itemID,
		ExcludeTriggerKinds: []string{types.SopRunTriggerItemSchedule},
	}, 1, 1)
	if err != nil || len(runs) == 0 {
		return "", false
	}
	return runs[0].Status, true
}

// sopNodeName 从运行快照取节点名（快照里没有时退化为节点 id）。
func sopNodeName(run *types.SopRun, nodeID string) string {
	for i := range run.WorkflowSnapshot.Nodes {
		n := &run.WorkflowSnapshot.Nodes[i]
		if n.ID == nodeID {
			if name := strings.TrimSpace(n.Name); name != "" {
				return name
			}
			break
		}
	}
	return nodeID
}

// ---- 附件 ----

// AddAttachment 上传附件：校验大小与扩展名，文本类额外抽取正文。
func (s *ItemService) AddAttachment(
	ctx context.Context, tenantID uint64, userID, itemID, fileName, contentType string, data []byte,
) (*types.SopItemAttachment, error) {
	if _, err := s.items.GetByID(ctx, tenantID, itemID); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(path.Base(strings.ReplaceAll(fileName, "\\", "/")))
	if name == "" || len(data) == 0 {
		return nil, ErrSopAttachmentEmpty
	}
	if len(data) > sopAttachmentMaxSize {
		return nil, ErrSopAttachmentTooLarge
	}
	ext := strings.ToLower(path.Ext(name))
	if _, ok := sopAttachmentExts[ext]; !ok {
		return nil, fmt.Errorf("%w：%s", ErrSopAttachmentType, ext)
	}
	if strings.TrimSpace(contentType) == "" {
		contentType = mime.TypeByExtension(ext)
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	text := ""
	if _, ok := sopAttachmentTextExts[ext]; ok {
		text = truncateSopText(string(data), sopAttachmentTextMaxLen)
	}
	a := &types.SopItemAttachment{
		TenantID: tenantID, ItemID: itemID, Name: name, MediaType: contentType,
		Size: int64(len(data)), TextContent: text, Data: data,
	}
	if err := s.items.AddAttachment(ctx, a); err != nil {
		return nil, err
	}
	s.logActivity(ctx, tenantID, itemID, userID, "attachment", "上传附件 "+name)
	a.Data = nil // 响应不回传正文
	return a, nil
}

// ListAttachments 列附件（不含正文）。
func (s *ItemService) ListAttachments(
	ctx context.Context, tenantID uint64, itemID string,
) ([]types.SopItemAttachment, error) {
	if _, err := s.items.GetByID(ctx, tenantID, itemID); err != nil {
		return nil, err
	}
	return s.items.ListAttachments(ctx, tenantID, itemID)
}

// truncateSopText 截断抽取正文（按 rune，避免切坏多字节字符）。
func truncateSopText(s string, max int) string {
	if max <= 0 {
		return ""
	}
	rs := []rune(s)
	if len(rs) <= max {
		return s
	}
	return string(rs[:max]) + "\n…（内容已截断）"
}

// ---- 澄清 ----

// AddClarification 写入一条待澄清问题（AI 或人工发起）。
func (s *ItemService) AddClarification(
	ctx context.Context, tenantID uint64, itemID, question, source string,
) (*types.SopItemClarification, error) {
	if _, err := s.items.GetByID(ctx, tenantID, itemID); err != nil {
		return nil, err
	}
	q := strings.TrimSpace(question)
	if q == "" {
		return nil, fmt.Errorf("澄清问题不能为空")
	}
	// 新建一律 open 且不带答案：仓储层已强制，这里保证入参不会「顺着调用方」。
	c := &types.SopItemClarification{
		TenantID: tenantID, ItemID: itemID, Question: q, Answer: "", AnsweredAt: nil,
		Status: types.SopClarificationStatusOpen, Source: firstNonEmptyStr(source, "ai"),
	}
	if err := s.extras.AddClarification(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

// ListClarifications 列事项澄清。
func (s *ItemService) ListClarifications(
	ctx context.Context, tenantID uint64, itemID string,
) ([]types.SopItemClarification, error) {
	return s.extras.ListClarifications(ctx, tenantID, itemID)
}

// AnswerClarification 答复澄清：open → answered 单向；已回答再答报白话错误。
func (s *ItemService) AnswerClarification(
	ctx context.Context, tenantID uint64, itemID, clarificationID, answer string,
) error {
	text := strings.TrimSpace(answer)
	if text == "" {
		return fmt.Errorf("答复内容不能为空")
	}
	if err := s.extras.AnswerClarification(ctx, tenantID, clarificationID, text); err != nil {
		// 仓储用 ErrSopClarificationNotOpen 表达「已答复」；翻译成用户能懂的话。
		if strings.Contains(err.Error(), "not open") || strings.Contains(err.Error(), "澄清") {
			return ErrSopClarificationOpen
		}
		return err
	}
	s.logActivity(ctx, tenantID, itemID, "user", "clarify", "答复澄清")
	return nil
}

// ---- 会话 ----

// sopSessionRunLimit 是会话清单最多回看的运行条数（每运行每节点一条会话）。
const sopSessionRunLimit = 20

// ListSessions 列事项相关的会话：AI 分析会话 + 所有运行的节点会话。
//
// 两类会话都存在 sessions 表里，靠 description 的 SOP 标记区分归属：
// 分析会话是 `[SOP] ai item=<事项 id>`，节点会话是 `[SOP] run=<运行 id> node=<节点 id>`。
// 会话清单只做投影，点开仍走现有对话页（会话服务缺失时返回空清单，不报错）。
func (s *ItemService) ListSessions(
	ctx context.Context, tenantID uint64, userID, itemID string,
) ([]types.SopItemSession, error) {
	out := []types.SopItemSession{}
	if s.sessions == nil {
		return out, nil
	}
	if _, err := s.items.GetByID(ctx, tenantID, itemID); err != nil {
		return nil, err
	}
	// 1) 分析会话：归属标记精确到事项。
	analysis, err := s.sessions.ListByDescriptionPrefix(
		ctx, tenantID, userID, types.SOPSessionMarker+"ai item="+itemID)
	if err == nil {
		for _, sess := range analysis {
			out = append(out, types.SopItemSession{
				ID: sess.ID, Title: sess.Title, Kind: types.SopSessionKindAnalysis,
				CreatedAt: sess.CreatedAt, UpdatedAt: sess.UpdatedAt,
			})
		}
	}
	// 2) 节点会话：按事项最近的运行逐个取（限 20 条，会话清单只用于回看，
	//    没必要把几年的历史运行都扫一遍），节点名从运行快照还原。
	if s.runs == nil {
		return out, nil
	}
	runs, err := s.runs.ListRuns(ctx, tenantID, types.SopRunFilter{ItemID: itemID}, 1, sopSessionRunLimit)
	if err != nil {
		return out, nil
	}
	for i := range runs {
		run := &runs[i]
		list, err := s.sessions.ListByDescriptionPrefix(
			ctx, tenantID, userID, types.SOPSessionMarker+"run="+run.ID+" node=")
		if err != nil {
			continue
		}
		for _, sess := range list {
			nodeID := strings.TrimSpace(strings.TrimPrefix(sess.Description,
				types.SOPSessionMarker+"run="+run.ID+" node="))
			out = append(out, types.SopItemSession{
				ID: sess.ID, Title: sess.Title, Kind: types.SopSessionKindNode,
				RunID: run.ID, NodeID: nodeID, NodeName: sopNodeName(run, nodeID),
				CreatedAt: sess.CreatedAt, UpdatedAt: sess.UpdatedAt,
			})
		}
	}
	return out, nil
}

// RecordRunLaunch 记录一次「触发运行」的业务活动（运行业务创建运行后回调）。
func (s *ItemService) RecordRunLaunch(ctx context.Context, tenantID uint64, itemID, runID string) {
	s.logActivity(ctx, tenantID, itemID, "system", "launch", "触发运行 "+runID)
}

// ---- 活动 ----

// ListActivities 列事项活动（kind 空=不过滤）。
func (s *ItemService) ListActivities(
	ctx context.Context, tenantID uint64, itemID, kind string,
) ([]types.SopItemActivity, error) {
	return s.extras.ListActivities(ctx, tenantID, itemID, kind)
}

// logActivity 写一条业务活动（失败只记日志：活动流不该反向影响主操作）。
func (s *ItemService) logActivity(
	ctx context.Context, tenantID uint64, itemID, actor, action, detail string,
) {
	s.addActivity(ctx, types.SopActivityKindBusiness, tenantID, itemID, actor, action, detail)
}

// logAudit 写一条操作日志（编辑/关闭/删除/分析等管理动作，只增不改不删）。
func (s *ItemService) logAudit(
	ctx context.Context, tenantID uint64, itemID, actor, action, detail string,
) {
	s.addActivity(ctx, types.SopActivityKindAudit, tenantID, itemID, actor, action, detail)
}

func (s *ItemService) addActivity(
	ctx context.Context, kind string, tenantID uint64, itemID, actor, action, detail string,
) {
	if s.extras == nil || itemID == "" {
		return
	}
	_ = s.extras.AddActivity(ctx, &types.SopItemActivity{
		TenantID: tenantID, ItemID: itemID, Kind: kind,
		Actor: actor, Action: action, Detail: detail,
	})
}

// ---- 时间 ----

// nowFn 便于测试注入时间（当前所有写入都取系统时间）。
var nowFn = time.Now

// ---- 大需求拆分 ----

// 拆分相关业务错误（handler 映射 400）。
var (
	ErrSopItemSplitTooDeep  = errors.New("只能拆两层：子事项不能再拆分")
	ErrSopItemSplitEmpty    = errors.New("请至少填写一个子事项")
	ErrSopItemSplitTooMany  = errors.New("一次最多创建 20 个子事项")
	ErrSopItemParentIsBig   = errors.New("该事项是大项，不能直接触发，请对子项触发")
	ErrSopItemChildNotFound = errors.New("子事项不存在或不属于该大项")
)

// sopSplitChildLimit 是一次拆分/模板产出的子事项上限（spec §16.24）。
const sopSplitChildLimit = 20

// Split 把事项拆成子事项（两级上限）。
//
//   - 父项必须是顶层事项（parent_id 为空）——三级嵌套一律拒绝；
//   - 子项编号走项目游标（与独立事项同一序列），parent_id 指向父项；
//   - source 由入口决定（ai/manual），父项自动置 is_big=true（独立事项被拆即升级）；
//   - 只建子项不触发运行（spec 全局约束 21）。
func (s *ItemService) Split(
	ctx context.Context, tenantID uint64, userID, parentID string, specs []types.SopChildItemSpec, source string,
) ([]types.SopItem, error) {
	parent, err := s.items.GetByID(ctx, tenantID, parentID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(parent.ParentID) != "" {
		return nil, ErrSopItemSplitTooDeep
	}
	if len(specs) == 0 {
		return nil, ErrSopItemSplitEmpty
	}
	if len(specs) > sopSplitChildLimit {
		return nil, ErrSopItemSplitTooMany
	}
	created, err := s.createChildren(ctx, tenantID, userID, parent, specs, source)
	if err != nil {
		return nil, err
	}
	if !parent.IsBig {
		if err := s.items.SetBig(ctx, tenantID, parent.ID, true); err != nil {
			return created, err
		}
		parent.IsBig = true
		s.logActivity(ctx, tenantID, parent.ID, userID, "split", "事项升级为大项")
	}
	return created, nil
}

// CreateChildItems 供引擎在模板节点产出 out/child-items.json 后建子项（split_source=template）。
func (s *ItemService) CreateChildItems(
	ctx context.Context, tenantID uint64, parentID string, specs []types.SopChildItemSpec, source string,
) (int, error) {
	parent, err := s.items.GetByID(ctx, tenantID, parentID)
	if err != nil {
		return 0, err
	}
	if len(specs) > sopSplitChildLimit {
		return 0, ErrSopItemSplitTooMany
	}
	if len(specs) == 0 {
		return 0, nil
	}
	created, err := s.createChildren(ctx, tenantID, "system", parent, specs, source)
	if err != nil {
		return len(created), err
	}
	// 模板产出子项同样把父项标记为大项：大项不能直接触发，否则父子会双轨执行。
	if !parent.IsBig {
		if err := s.items.SetBig(ctx, tenantID, parent.ID, true); err != nil {
			return len(created), err
		}
		s.logActivity(ctx, tenantID, parent.ID, "system", "split", "模板产出子事项，事项升级为大项")
	}
	return len(created), nil
}

// createChildren 逐条落库子项（编号由项目游标分配）；空标题跳过。
func (s *ItemService) createChildren(
	ctx context.Context, tenantID uint64, userID string, parent *types.SopItem,
	specs []types.SopChildItemSpec, source string,
) ([]types.SopItem, error) {
	if source == "" {
		source = types.SopSplitSourceManual
	}
	proj, err := s.projects.GetByID(ctx, tenantID, parent.ProjectID)
	if err != nil {
		return nil, err
	}
	out := make([]types.SopItem, 0, len(specs))
	for _, spec := range specs {
		title := strings.TrimSpace(spec.Title)
		if title == "" {
			continue
		}
		no, err := s.projects.AllocItemNo(ctx, tenantID, parent.ProjectID)
		if err != nil {
			return out, fmt.Errorf("分配事项编号失败：%w", err)
		}
		// 子项模板方式：显式给模板 → custom；否则继承父项方式；
		// custom 继承时沿用父项模板，default/none 不带模板 id。
		kidTemplateID := strings.TrimSpace(spec.TemplateID)
		kidMode := types.SopTemplateModeCustom
		parentMode := types.NormalizeSopTemplateMode(parent.TemplateMode, parent.TemplateID)
		if kidTemplateID == "" {
			kidMode = parentMode
			if kidMode == types.SopTemplateModeCustom {
				kidTemplateID = strings.TrimSpace(parent.TemplateID)
			}
		}
		if kidMode != types.SopTemplateModeCustom {
			kidTemplateID = ""
		}
		kid := &types.SopItem{
			TenantID: tenantID, ProjectID: parent.ProjectID,
			No:    fmt.Sprintf("%s-%d", proj.Code, no),
			Title: title, Description: spec.Description,
			Status: types.SopItemStatusBacklog,
			// 子项是对父需求的拆分：类型/来源/提出人/优先级与关联 SOP、知识库都跟随
			// 父项，避免拆出来的子项退化成一条属性全默认的独立工作项。
			Kind:         firstNonEmptyStr(spec.Kind, parent.Kind, "requirement"),
			Priority:     firstNonEmptyStr(parent.Priority, "P2"),
			Source:       firstNonEmptyStr(parent.Source, sopSourceInternal),
			Proposer:     parent.Proposer,
			TemplateID:   kidTemplateID,
			TemplateMode: kidMode,
			KBID:         parent.KBID,
			ParentID:     parent.ID, SplitSource: source,
			CreatedBy: userID,
		}
		if err := s.items.Create(ctx, kid); err != nil {
			return out, err
		}
		s.logActivity(ctx, tenantID, kid.ID, userID, "split", "由大项 "+parent.No+" 拆出")
		out = append(out, *kid)
	}
	return out, nil
}

// ListChildren 列某大项的子项（带派生字段）。
func (s *ItemService) ListChildren(
	ctx context.Context, tenantID uint64, parentID string,
) ([]types.SopItemWithDerived, error) {
	parent, err := s.items.GetByID(ctx, tenantID, parentID)
	if err != nil {
		return nil, err
	}
	pid := parent.ID
	return s.ListWithDerived(ctx, tenantID, parent.ProjectID, types.SopItemFilter{ParentID: &pid})
}

// DetachChild 把子项移出大项（置空 parent_id；父项 is_big 保持不变，可能是空容器）。
func (s *ItemService) DetachChild(
	ctx context.Context, tenantID uint64, userID, parentID, childID string,
) error {
	kid, err := s.items.GetByID(ctx, tenantID, childID)
	if err != nil {
		return err
	}
	if kid.ParentID != parentID {
		return ErrSopItemChildNotFound
	}
	if err := s.items.SetParent(ctx, tenantID, kid.ID, "", ""); err != nil {
		return err
	}
	s.logActivity(ctx, tenantID, childID, userID, "detach", "移出大项 "+parentID)
	return nil
}

// EnsureNotBigParent 拦截对父项的直接触发：大项、或已有子项的父项都必须对子项触发。
func (s *ItemService) EnsureNotBigParent(ctx context.Context, tenantID uint64, itemID string) error {
	if strings.TrimSpace(itemID) == "" {
		return nil
	}
	it, err := s.items.GetByID(ctx, tenantID, itemID)
	if err != nil {
		return nil // 交给后续「事项不存在」判定，不在这里吞掉错误类型
	}
	if it.IsBig {
		return ErrSopItemParentIsBig
	}
	kids, err := s.items.ListWithDerived(ctx, tenantID, it.ProjectID,
		types.SopItemFilter{ParentID: &itemID}, nil, nil)
	if err != nil {
		return nil
	}
	if len(kids) > 0 {
		return ErrSopItemParentIsBig
	}
	return nil
}
