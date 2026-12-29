package types

import (
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ---- 常量：事项状态（8 态，唯一写入口是 SopItemRepo.UpdateStatus → CanTransitSopItem）----
const (
	SopItemStatusBacklog    = "backlog"
	SopItemStatusTodo       = "todo"
	SopItemStatusInProgress = "in_progress"
	SopItemStatusInReview   = "in_review"
	SopItemStatusDone       = "done"
	SopItemStatusClosed     = "closed"
	SopItemStatusBlocked    = "blocked"
	SopItemStatusCancelled  = "cancelled"
)

// ---- 常量：执行情况五态（由事项状态 + 最近一次运行状态派生，不落库）----
const (
	SopExecStateNone      = "none"
	SopExecStateRunning   = "running"
	SopExecStateIntervene = "intervene"
	SopExecStatePR        = "pr"
	SopExecStateClosed    = "closed"
)

// ---- 常量：大需求拆分的子项来源（独立事项为空串）----
const (
	SopSplitSourceAI       = "ai"
	SopSplitSourceManual   = "manual"
	SopSplitSourceTemplate = "template"
)

// ---- 常量：事项模板方式三态 ----
// custom=指定模板（template_id 必填）；default=跟随项目默认模板；none=不挂模板（手动事项，不可触发）。
const (
	SopTemplateModeCustom  = "custom"
	SopTemplateModeDefault = "default"
	SopTemplateModeNone    = "none"
)

// NormalizeSopTemplateMode 归一化模板方式：非法值按 template_id 是否为空回落。
func NormalizeSopTemplateMode(mode, templateID string) string {
	switch strings.TrimSpace(mode) {
	case SopTemplateModeCustom:
		return SopTemplateModeCustom
	case SopTemplateModeDefault:
		return SopTemplateModeDefault
	case SopTemplateModeNone:
		return SopTemplateModeNone
	}
	if strings.TrimSpace(templateID) != "" {
		return SopTemplateModeCustom
	}
	return SopTemplateModeDefault
}

// SopItem 工作项：8 态状态机 + 项目内编号 + 大需求两级拆分（is_big/parent_id/split_source）。
type SopItem struct {
	ID          string   `gorm:"type:varchar(36);primaryKey" json:"id"`
	TenantID    uint64   `gorm:"index" json:"-"`
	ProjectID   string   `gorm:"type:varchar(36);index" json:"project_id"`
	No          string   `gorm:"type:varchar(24)" json:"no"`
	Title       string   `gorm:"type:varchar(500)" json:"title"`
	Description string   `gorm:"type:text" json:"description"`
	Kind        string   `gorm:"type:varchar(16);default:requirement" json:"kind"`
	Priority    string   `gorm:"type:varchar(4);default:P2" json:"priority"`
	Status      string   `gorm:"type:varchar(16);default:backlog" json:"status"`
	Source      string   `gorm:"type:varchar(16);default:internal" json:"source"`
	Proposer    string   `gorm:"type:varchar(200)" json:"proposer"`
	Owner       string   `gorm:"type:varchar(200)" json:"owner"`
	Tags        []string `gorm:"serializer:json" json:"tags"`
	TemplateID  string   `gorm:"type:varchar(36)" json:"template_id"`
	// TemplateMode 模板方式：custom / default / none（见 SopTemplateMode* 常量）。
	TemplateMode string `gorm:"type:varchar(16);default:default" json:"template_mode"`
	KBID         string `gorm:"type:varchar(36)" json:"kb_id"`
	KnowledgeID  string `gorm:"type:varchar(36)" json:"knowledge_id"`
	// Outcome 产物结论（value/notes 等自由结构），DomainData 领域自定义字段。
	Outcome    map[string]any `gorm:"serializer:json" json:"outcome"`
	DomainData map[string]any `gorm:"serializer:json" json:"domain_data"`
	LastRunID  string         `gorm:"type:varchar(36);index" json:"last_run_id"`
	// IsBig 大项容器：本身不可发起运行，执行情况由子项汇总。
	IsBig bool `gorm:"not null;default:false" json:"is_big"`
	// ParentID 非空表示是大项的子项（只允许两级，父项 ParentID 必须为空）。
	ParentID string `gorm:"type:varchar(36)" json:"parent_id"`
	// SplitSource 拆分来源：manual / ai / template（独立事项为空）。
	SplitSource string `gorm:"type:varchar(16)" json:"split_source"`
	// ContextIsolated 独立事项开关：true 表示运行时只注入项目概况、置顶决策/风险
	// 与本事项自身内容，不带其他事项的进度、标题与运行结论；默认 false（共享现状）。
	ContextIsolated bool `gorm:"not null;default:false" json:"context_isolated"`

	// ---- 定时调度（两阶段挂载）----
	// ScheduleStatus 为空串表示「未加入定时清单」：这类事项走原有单次执行路径，行为完全不变；
	// unconfigured=已加入待配置 / enabled=已启用 / paused=手动暂停、连败止损、样板重开或派发失败。
	// 注意：事项闭环（done/closed）不再是暂停条件——闭环恰恰是加入定时的前提。
	ScheduleStatus string `gorm:"type:varchar(16);default:''" json:"schedule_status"`
	// ScheduleMode 与项目级触发配置同构：interval 固定档位 / cron 表达式 / once 指定时刻。
	ScheduleMode        string `gorm:"type:varchar(16);default:''" json:"schedule_mode"`
	ScheduleIntervalKey string `gorm:"type:varchar(16);default:''" json:"schedule_interval_key"`
	ScheduleCron        string `gorm:"type:varchar(100);default:''" json:"schedule_cron"`
	ScheduleTimezone    string `gorm:"type:varchar(64);default:Asia/Shanghai" json:"schedule_timezone"`
	// ScheduleOnceAt 仅 mode=once 有效；到点触发一次后自动转 paused。
	ScheduleOnceAt    *time.Time `json:"schedule_once_at"`
	ScheduleLastRunAt *time.Time `json:"schedule_last_run_at"`
	ScheduleNextRunAt *time.Time `json:"schedule_next_run_at"`
	// ScheduleConsecutiveFails 连续失败轮次，成功即清零；达到阈值自动暂停。
	ScheduleConsecutiveFails int `gorm:"not null;default:0" json:"schedule_consecutive_fails"`
	// ScheduleSuccessCount 统计「加入定时清单之后」成功跑完的轮次（含手动立即运行）：
	// 起点是 schedule_added_at，加入前的历史轮次属于事项主线，不计入定时节奏的账。
	ScheduleSuccessCount int64 `gorm:"not null;default:0" json:"schedule_success_count"`
	// ScheduleOwner 定时事项负责人（可与事项 owner 不同，默认取事项 owner）。
	ScheduleOwner   string     `gorm:"type:varchar(200);default:''" json:"schedule_owner"`
	ScheduleAddedAt *time.Time `json:"schedule_added_at"`
	// ScheduleSkipAt/ScheduleSkipReason 记「最近一次被跳过」的时间与原因：
	// 重叠（上一轮还在跑，不补跑）与事项闭环自动暂停。被跳过的轮次不落 run 记录，
	// 运行记录页的跳过提示条只读这两个字段，不做历史明细。
	ScheduleSkipAt     *time.Time `json:"schedule_skip_at"`
	ScheduleSkipReason string     `gorm:"type:varchar(32);default:''" json:"schedule_skip_reason"`
	// SchedulePauseReason 暂停原因（manual/fails/reopen/dispatch）：空串表示不在暂停态。
	// 与 skip_reason 分工：skip 是「本轮没跑」，pause 是「以后不跑了、等人干预」。
	SchedulePauseReason string `gorm:"type:varchar(32);default:''" json:"schedule_pause_reason"`

	CreatedBy string         `gorm:"type:varchar(36)" json:"created_by"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

func (SopItem) TableName() string { return "sop_items" }

// BeforeCreate 补主键与时间戳；JSON 列补默认值，避免空值被驱动写成 NULL。
func (it *SopItem) BeforeCreate(_ *gorm.DB) error {
	if it.ID == "" {
		it.ID = uuid.NewString()
	}
	now := time.Now()
	if it.CreatedAt.IsZero() {
		it.CreatedAt = now
	}
	if it.UpdatedAt.IsZero() {
		it.UpdatedAt = now
	}
	if it.Tags == nil {
		it.Tags = []string{}
	}
	if it.Outcome == nil {
		it.Outcome = map[string]any{}
	}
	if it.DomainData == nil {
		it.DomainData = map[string]any{}
	}
	if it.TemplateMode == "" {
		it.TemplateMode = NormalizeSopTemplateMode("", it.TemplateID)
	}
	return nil
}

// SopItemAttachment 事项附件：文件字节直存数据库，列表响应不回传 Data。
type SopItemAttachment struct {
	ID        string `gorm:"type:varchar(36);primaryKey" json:"id"`
	TenantID  uint64 `gorm:"index" json:"-"`
	ItemID    string `gorm:"type:varchar(36);index" json:"item_id"`
	Name      string `gorm:"type:varchar(500)" json:"name"`
	MediaType string `gorm:"type:varchar(100)" json:"media_type"`
	Size      int64  `json:"size"`
	Data      []byte `gorm:"type:bytea" json:"-"`
	// TextContent 纯文本类附件抽取的正文，供任务书与 AI 上下文复用。
	TextContent string         `gorm:"type:text" json:"text_content"`
	CreatedAt   time.Time      `json:"created_at"`
	DeletedAt   gorm.DeletedAt `gorm:"index" json:"-"`
}

func (SopItemAttachment) TableName() string { return "sop_item_attachments" }

func (a *SopItemAttachment) BeforeCreate(_ *gorm.DB) error {
	if a.ID == "" {
		a.ID = uuid.NewString()
	}
	if a.CreatedAt.IsZero() {
		a.CreatedAt = time.Now()
	}
	return nil
}

// SopItemWithDerived 列表行：事项本体 + 前端列表/看板需要的派生字段。
type SopItemWithDerived struct {
	SopItem
	// CurrentNode 当前环节（节点名；终态为「已完成」/「已关闭」；无运行且未终态为空）。
	CurrentNode string `json:"current_node"`
	// ProgressDone/ProgressTotal 最近一次运行的节点完成数 / 节点总数。
	ProgressDone  int `json:"progress_done"`
	ProgressTotal int `json:"progress_total"`
	// ExecState 执行情况五态（none/running/intervene/pr/closed）。
	ExecState string `json:"exec_state"`
	// LastRunStatus 最近一轮「人工主线」运行的状态（事项执行情况用它；无运行留空）。
	LastRunStatus string `json:"last_run_status"`
	// ScheduledLastRunStatus 最近一轮「定时轮次」的状态（定时清单的「最近一轮」列用它；
	// 无定时运行留空）。与 LastRunStatus 分开：两套节奏各自记账，不互相污染。
	ScheduledLastRunStatus string `json:"scheduled_last_run_status"`
	// ArtifactCount 该事项「人工主线轮次」累计产出的文件数（定时轮次不计，见下一字段）。
	ArtifactCount int64 `json:"artifact_count"`
	// ScheduledArtifactCount 该事项「定时轮次」累计产出的文件数（定时清单「产物 N」用它）。
	ScheduledArtifactCount int64 `json:"scheduled_artifact_count"`
	// ChildTotal/ChildDone/ChildExec 只对 is_big=true 的大项填充：子项总数、
	// 其中 done/closed 的个数、以及按子项汇总出的执行情况（空容器→none）。
	ChildTotal int    `json:"child_total,omitempty"`
	ChildDone  int    `json:"child_done,omitempty"`
	ChildExec  string `json:"child_exec,omitempty"`
}

// SopChildItemSpec 是拆分/模板产出子事项的一条规格（T62 拆分与 T63 模板产出共用）。
type SopChildItemSpec struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Kind        string `json:"kind,omitempty"`
	TemplateID  string `json:"template_id,omitempty"`
}

// SopItemFilter 列表查询条件；零值表示不过滤。
//
// ParentID 为指针：nil=不过滤，指向 "" 时只返回顶层事项（父项），
// 指向某个 id 时只返回该父项的子项。Page/PageSize 在 exec 过滤之后生效。
type SopItemFilter struct {
	Q      string `json:"q"`
	Status string `json:"status"`
	Owner  string `json:"owner"`
	Source string `json:"source"`
	Kind   string `json:"kind"`
	Exec   string `json:"exec"`
	// TemplateMode 按模板方式过滤：custom / default / none；空=不限。
	TemplateMode string `json:"template_mode"`
	// Scheduled 只筛「定时清单」相关行：true=已加入定时（schedule_status 非空），
	// false=未加入，nil=不筛。「定时事项」tab 与「事项」tab 用同一个列表接口，靠它互斥。
	Scheduled *bool   `json:"scheduled"`
	ParentID  *string `json:"parent_id"`
	Page      int     `json:"page"`
	PageSize  int     `json:"page_size"`
}

// sopItemTransitions 事项状态机：from → 允许的 to 集合。
var sopItemTransitions = map[string][]string{
	SopItemStatusBacklog:    {SopItemStatusTodo, SopItemStatusCancelled},
	SopItemStatusTodo:       {SopItemStatusInProgress, SopItemStatusBacklog, SopItemStatusCancelled},
	SopItemStatusInProgress: {SopItemStatusInReview, SopItemStatusBlocked, SopItemStatusDone, SopItemStatusCancelled},
	SopItemStatusInReview:   {SopItemStatusInProgress, SopItemStatusDone, SopItemStatusCancelled},
	SopItemStatusBlocked:    {SopItemStatusInProgress, SopItemStatusTodo, SopItemStatusCancelled},
	SopItemStatusDone:       {SopItemStatusClosed},
	SopItemStatusClosed:     {SopItemStatusTodo},
	SopItemStatusCancelled:  {SopItemStatusTodo},
}

// CanTransitSopItem 判断事项状态迁移是否合法；同状态视为幂等 no-op 而放行。
func CanTransitSopItem(from, to string) bool {
	if from == to {
		return true
	}
	for _, s := range sopItemTransitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// SopItemStatusPath 求 from→to 的最短合法迁移路径（不含 from、含 to）。
//
// 用于「批量/派生推进」这类一次要到位的场景：状态机只允许逐步迁移（backlog 不能直接
// 到 done），调用方按返回的步骤逐条走 UpdateStatus，仍然只有一个裁决点。
// 不可达时返回 nil（调用方视为「不允许推进」，不做任何写入）。
func SopItemStatusPath(from, to string) []string {
	if from == to {
		return nil
	}
	if _, ok := sopItemTransitions[from]; !ok {
		return nil
	}
	prev := map[string]string{from: ""}
	queue := []string{from}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, next := range sopItemTransitions[cur] {
			if _, seen := prev[next]; seen {
				continue
			}
			prev[next] = cur
			if next == to {
				path := make([]string, 0, 4)
				for node := to; node != from; node = prev[node] {
					path = append([]string{node}, path...)
				}
				return path
			}
			queue = append(queue, next)
		}
	}
	return nil
}

// IsSopItemStatus 判断 s 是否为 8 态状态机中的合法状态（触发配置的候选状态校验用）。
func IsSopItemStatus(s string) bool {
	_, ok := sopItemTransitions[s]
	return ok
}

// IsSopItemTerminal 判断事项是否已进入终态（已完成/已关闭）。
//
// 终态事项不允许再发起运行：引擎只在事项恰好是 todo 时才联动到 in_progress，
// 对终态事项发起运行会让「事项仍显示已闭环、底下却有一条在跑的运行」，且产物被覆盖。
// 要重跑必须先经状态机重新打开（closed → todo）。
func IsSopItemTerminal(status string) bool {
	return status == SopItemStatusDone || status == SopItemStatusClosed
}

// DeriveExecState 执行情况五态口径（spec §3.2）：已闭环优先于运行态。
func DeriveExecState(itemStatus, runStatus string, hasRun bool) string {
	if itemStatus == SopItemStatusDone || itemStatus == SopItemStatusClosed {
		return SopExecStateClosed
	}
	if !hasRun || runStatus == "cancelled" {
		return SopExecStateNone
	}
	switch runStatus {
	// queued 也算「正在推进」：运行已创建、等调度器认领，此时再点触发会压出第二条并行运行。
	case "queued", "running", "paused":
		return SopExecStateRunning
	case "waiting", "failed":
		return SopExecStateIntervene
	case "succeeded":
		return SopExecStatePR
	}
	return SopExecStateNone
}

var sopSourceLabels = map[string]string{
	"customer": "客户反馈", "internal": "平台新建", "data": "数据洞察",
	"competitor": "竞品分析", "strategy": "战略规划", "meeting": "会议结论",
	"other": "其他",
}

// SopSourceLabel 来源中文映射；未知来源一律回退「其他」（键值落库不变）。
func SopSourceLabel(source string) string {
	if l, ok := sopSourceLabels[source]; ok {
		return l
	}
	return "其他"
}

// SopExecStateLabels 执行情况五态中文文案（与 DeriveExecState 的取值一一对应）。
var SopExecStateLabels = map[string]string{
	SopExecStateNone:      "尚未执行",
	SopExecStateRunning:   "正在推进",
	SopExecStateIntervene: "需要介入",
	SopExecStatePR:        "待处理 PR",
	SopExecStateClosed:    "已闭环",
}

// DeriveProgress 由节点运行状态列表派生完成数/总数（succeeded、skipped 计入完成）。
func DeriveProgress(statuses []string) (done, total int) {
	for _, s := range statuses {
		total++
		if s == "succeeded" || s == "skipped" {
			done++
		}
	}
	return
}

// DeriveCurrentNode 当前环节：失败 > 待确认 > 运行中 > 终态文案，取各自第一个节点名。
func DeriveCurrentNode(itemStatus string, running, waiting, failed []string) string {
	switch {
	case len(failed) > 0:
		return failed[0]
	case len(waiting) > 0:
		return waiting[0]
	case len(running) > 0:
		return running[0]
	case itemStatus == SopItemStatusDone:
		return "已完成"
	case itemStatus == SopItemStatusClosed:
		return "已关闭"
	}
	return ""
}

// SopNodeRefSep 是列表派生用的节点引用分隔符。
// 服务层把「最近一次运行的节点」压成 []string 注入仓储，每个元素形如 "<节点状态>|<节点名>"：
// 状态给 DeriveProgress 计数，节点名给 DeriveCurrentNode 展示。解析统一走
// ParseSopNodeRef，避免格式约定在调用方各写一遍而漂移。
const SopNodeRefSep = "|"

// ParseSopNodeRef 拆一条节点引用；缺分隔符时整串视为状态、节点名为空。
func ParseSopNodeRef(ref string) (status, name string) {
	status, name, _ = strings.Cut(ref, SopNodeRefSep)
	return status, name
}
