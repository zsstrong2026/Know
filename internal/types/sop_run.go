package types

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ---- 常量：运行状态（7 态；queued→running→waiting/succeeded/failed/cancelled/paused）----
const (
	SopRunQueued    = "queued"
	SopRunRunning   = "running"
	SopRunWaiting   = "waiting"
	SopRunSucceeded = "succeeded"
	SopRunFailed    = "failed"
	SopRunCancelled = "cancelled"
	SopRunPaused    = "paused"
)

// ---- 常量：节点运行状态（8 态）----
const (
	SopNodePending         = "pending"
	SopNodeRunning         = "running"
	SopNodeWaitingApproval = "waiting_approval"
	SopNodePendingInput    = "pending_input"
	SopNodeSucceeded       = "succeeded"
	SopNodeFailed          = "failed"
	SopNodeCancelled       = "cancelled"
	SopNodeSkipped         = "skipped"
)

// ---- 常量：门禁结果（pass 通过 / rework 打回 / fail 失败 / human 转人工）----
const (
	SopGatePass   = "pass"
	SopGateRework = "rework"
	SopGateFail   = "fail"
	SopGateHuman  = "human"
)

// ---- 常量：运行触发来源（manual 手动 / schedule 项目级批量触发 / item_schedule 事项级定时 /
// api 外部接口 / child_run 子流程）----
//
// 事项级定时独立成 item_schedule 而不是复用 schedule：schedule 已被项目级批量触发占用
// （trigger_ref_id 指向 sop_trigger_configs），两者互斥且「成功次数」只统计 item_schedule，
// 混用会让统计口径失准。
const (
	SopRunTriggerManual       = "manual"
	SopRunTriggerSchedule     = "schedule"
	SopRunTriggerItemSchedule = "item_schedule"
	// SopRunTriggerTriggerTask 新版独立触发任务手动/定时发起（trigger_ref_id=触发任务 id）；
	// 与项目级旧触发（schedule）和事项级旧定时（item_schedule）并存，互不混淆。
	SopRunTriggerTriggerTask = "trigger_task"
	// SopRunTriggerWebhook 触发任务的 Webhook 入口发起（trigger_ref_id=触发任务 id）。
	SopRunTriggerWebhook  = "webhook"
	SopRunTriggerAPI      = "api"
	SopRunTriggerChildRun = "child_run"
)

// SOPSessionMarker 标记 SOP 节点执行会话：会话描述带此前缀（后接 run=… node=…），
// 首页对话列表据此隐藏（仿 pm_analysis / meeting_artifact 的隐藏约定）。
//
// 带方括号是用户可见习惯：即使在会话详情里露出，也一眼能认出是系统会话。
const SOPSessionMarker = "[SOP] "

// SopRunActiveStatuses 活跃态：占用「进行中运行」额度（CountActiveRuns 口径）。
var SopRunActiveStatuses = []string{
	SopRunQueued, SopRunRunning, SopRunWaiting, SopRunPaused,
}

// SopRunFinishedStatuses 终态（已结束）：统计成功率时分母。
var SopRunFinishedStatuses = []string{
	SopRunSucceeded, SopRunFailed, SopRunCancelled,
}

// IsSopRunActive 判断运行是否仍占活跃额度（queued/running/waiting/paused）。
func IsSopRunActive(status string) bool {
	for _, s := range SopRunActiveStatuses {
		if s == status {
			return true
		}
	}
	return false
}

// IsSopRunFinished 判断运行是否已结束（succeeded/failed/cancelled）。
func IsSopRunFinished(status string) bool {
	for _, s := range SopRunFinishedStatuses {
		if s == status {
			return true
		}
	}
	return false
}

// SopHumanContextEntry 人工介入上下文条目：审批意见、补充信息、系统提醒都追加到这里，
// 执行时注入任务书（只增不改）。
type SopHumanContextEntry struct {
	At     time.Time `json:"at"`
	Source string    `json:"source"`
	NodeID string    `json:"node_id"`
	Text   string    `json:"text"`
}

// SopUsage 模型用量：节点执行后逐次累计到节点与运行。
type SopUsage struct {
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	CostUSD      float64 `json:"cost_usd"`
}

// SopRun 一次流程运行：workflow_snapshot 是发布 revision 的冻结快照（spec §3.3）。
//
// 租约语义：queued 的行由调度器以 CAS 抢占为 running 并写 lease_until；执行中每 10s
// 续租；进程崩溃后 lease_until 过期，ExpireLeases 把它回收为 failed（可重试）。
type SopRun struct {
	ID               string                 `gorm:"type:varchar(36);primaryKey" json:"id"`
	TenantID         uint64                 `gorm:"index" json:"tenant_id"`
	TemplateID       string                 `gorm:"type:varchar(36)" json:"template_id"`
	RevisionID       string                 `gorm:"type:varchar(36)" json:"revision_id"`
	WorkflowSnapshot SopDefinition          `gorm:"serializer:json" json:"workflow_snapshot"`
	ProjectID        string                 `gorm:"type:varchar(36)" json:"project_id"`
	ItemID           string                 `gorm:"type:varchar(36);index" json:"item_id"`
	ParentRunID      string                 `gorm:"type:varchar(36)" json:"parent_run_id"`
	TriggerKind      string                 `gorm:"type:varchar(16);default:manual" json:"trigger_kind"`
	TriggerRefID     string                 `gorm:"type:varchar(36)" json:"trigger_ref_id"`
	Status           string                 `gorm:"type:varchar(16);default:queued" json:"status"`
	Input            map[string]any         `gorm:"serializer:json" json:"input"`
	HumanContext     []SopHumanContextEntry `gorm:"serializer:json" json:"human_context"`
	// ProjectContext 本次运行注入任务书的「项目现状」文本（T64 写入）。
	ProjectContext string `gorm:"type:text" json:"project_context"`
	// ContextIsolated 创建运行时从事项冻结的「独立事项」快照：同一 run 所有节点
	// 按此判定是否裁剪项目上下文，事后改事项开关只影响下次运行。
	ContextIsolated bool       `gorm:"not null;default:false" json:"context_isolated"`
	WorkspaceDir    string     `gorm:"type:varchar(500)" json:"workspace_dir"`
	LeaseUntil      *time.Time `json:"lease_until"`
	HeartbeatAt     *time.Time `json:"heartbeat_at"`
	CancelRequested bool       `gorm:"not null;default:false" json:"cancel_requested"`
	PauseRequested  bool       `gorm:"not null;default:false" json:"pause_requested"`
	Usage           SopUsage   `gorm:"serializer:json" json:"usage"`
	// ExecutionDurationMs 执行时长（毫秒），由引擎在终态回填。
	ExecutionDurationMs int64          `gorm:"default:0" json:"execution_duration_ms"`
	Error               string         `gorm:"type:text" json:"error"`
	StartedAt           *time.Time     `json:"started_at"`
	FinishedAt          *time.Time     `json:"finished_at"`
	CreatedBy           string         `gorm:"type:varchar(36)" json:"created_by,omitempty"`
	CreatedAt           time.Time      `json:"created_at"`
	UpdatedAt           time.Time      `json:"updated_at"`
	DeletedAt           gorm.DeletedAt `gorm:"index" json:"-"`
}

func (SopRun) TableName() string { return "sop_runs" }

// BeforeCreate 补主键、时间戳与默认状态/JSON 列：serializer 列写成 NULL 会与列默认
// '{}' / '[]' 不一致，读回后也拿不到可用的空集合。
func (r *SopRun) BeforeCreate(_ *gorm.DB) error {
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	now := time.Now()
	if r.CreatedAt.IsZero() {
		r.CreatedAt = now
	}
	if r.UpdatedAt.IsZero() {
		r.UpdatedAt = now
	}
	if r.Status == "" {
		r.Status = SopRunQueued
	}
	if r.TriggerKind == "" {
		r.TriggerKind = SopRunTriggerManual
	}
	if r.Input == nil {
		r.Input = map[string]any{}
	}
	if r.HumanContext == nil {
		r.HumanContext = []SopHumanContextEntry{}
	}
	EnsureSopDefinitionSlices(&r.WorkflowSnapshot)
	return nil
}

// SopNodeEvidence 是节点执行的结构化证据（当前用于 action 动作节点；第二阶段也会记录 route）。
//
// 只存可审计的脱敏摘要：不存 Authorization / 密钥 / 完整响应体；正文摘录按 rune 截断。
// 与文件产物（sop_artifacts）互补：文件是交付凭证，evidence 是「这次外部动作到底做了什么」。
type SopNodeEvidence struct {
	Type            string    `json:"type"`                       // http_request | notify | kb_ingest
	Summary         string    `json:"summary,omitempty"`          // 脱敏后的动作摘要（如 POST https://...）
	Status          string    `json:"status,omitempty"`           // succeeded | failed
	Reason          string    `json:"reason,omitempty"`           // 失败/成功说明
	ResponseExcerpt string    `json:"response_excerpt,omitempty"` // 响应正文摘录（截断）
	ExternalID      string    `json:"external_id,omitempty"`      // 外部单号/消息 id/知识文档 id
	Route           string    `json:"route,omitempty"`            // 留作阶段二 route 标签
	At              time.Time `json:"at,omitempty"`
}

// SopNodeRun 节点运行记录：一次 run 内每个节点一行（(run_id, node_id) 唯一）。
// 无软删：运行历史不可变，重跑走 ResetNodes 更新状态。
type SopNodeRun struct {
	ID       string `gorm:"type:varchar(36);primaryKey" json:"id"`
	TenantID uint64 `gorm:"index" json:"tenant_id"`
	// (run_id, node_id) 唯一由迁移里的 ux_sop_node_runs_run_node 约束（GORM tag 不镜像
	// 唯一索引，与 sop_items 的迁移口径一致）。
	RunID           string `gorm:"type:varchar(36);index" json:"run_id"`
	NodeID          string `gorm:"type:varchar(36)" json:"node_id"`
	Status          string `gorm:"type:varchar(24);default:pending" json:"status"`
	Attempt         int    `gorm:"default:0" json:"attempt"`
	ReworkCount     int    `gorm:"default:0" json:"rework_count"`
	Output          string `gorm:"type:text" json:"output"`
	Error           string `gorm:"type:text" json:"error"`
	Feedback        string `gorm:"type:text" json:"feedback"`
	GateResult      string `gorm:"type:varchar(16)" json:"gate_result"`
	GateReason      string `gorm:"type:text" json:"gate_reason"`
	SessionID       string `gorm:"type:varchar(36)" json:"session_id"`
	ResumeSessionID string `gorm:"type:varchar(128)" json:"resume_session_id"`
	ChildRunID      string `gorm:"type:varchar(36)" json:"child_run_id"`
	// Route 条件路由标签：节点成功时上报给调用方，供出边 when=route:<标签> 选择分支。
	Route      string           `gorm:"type:varchar(100)" json:"route,omitempty"`
	Evidence   *SopNodeEvidence `gorm:"serializer:json" json:"evidence,omitempty"`
	Usage      SopUsage         `gorm:"serializer:json" json:"usage"`
	StartedAt  *time.Time       `json:"started_at"`
	FinishedAt *time.Time       `json:"finished_at"`
	CreatedAt  time.Time        `json:"created_at"`
	UpdatedAt  time.Time        `json:"updated_at"`
}

func (SopNodeRun) TableName() string { return "sop_node_runs" }

func (n *SopNodeRun) BeforeCreate(_ *gorm.DB) error {
	if n.ID == "" {
		n.ID = uuid.NewString()
	}
	now := time.Now()
	if n.CreatedAt.IsZero() {
		n.CreatedAt = now
	}
	if n.UpdatedAt.IsZero() {
		n.UpdatedAt = now
	}
	if n.Status == "" {
		n.Status = SopNodePending
	}
	return nil
}

// SopItemArtifactStat 事项产物汇总：FileCount/TotalSize 是该口径下所有产物的合计，
// LatestAt 是最近一次产出时间（定时事项产物总览的 KPI）。
type SopItemArtifactStat struct {
	FileCount int64      `json:"file_count"`
	TotalSize int64      `json:"total_size"`
	LatestAt  *time.Time `json:"latest_at"`
}

// SopArtifact 节点产物：文件在工作区内的相对路径 + 内容指纹（sha256），
// 可选回填入库后的 KB / Knowledge 关联。
type SopArtifact struct {
	ID          string         `gorm:"type:varchar(36);primaryKey" json:"id"`
	TenantID    uint64         `gorm:"index" json:"tenant_id"`
	RunID       string         `gorm:"type:varchar(36);index" json:"run_id"`
	NodeID      string         `gorm:"type:varchar(36)" json:"node_id"`
	Attempt     int            `gorm:"default:1" json:"attempt"`
	Name        string         `gorm:"type:varchar(500);not null" json:"name"`
	Path        string         `gorm:"type:varchar(500);not null" json:"path"`
	MediaType   string         `gorm:"type:varchar(100)" json:"media_type"`
	Size        int64          `json:"size"`
	SHA256      string         `gorm:"type:varchar(64)" json:"sha256"`
	KBID        string         `gorm:"type:varchar(36)" json:"kb_id"`
	KnowledgeID string         `gorm:"type:varchar(36)" json:"knowledge_id"`
	IngestedAt  *time.Time     `json:"ingested_at"`
	CreatedAt   time.Time      `json:"created_at"`
	DeletedAt   gorm.DeletedAt `gorm:"index" json:"-"`
}

func (SopArtifact) TableName() string { return "sop_artifacts" }

func (a *SopArtifact) BeforeCreate(_ *gorm.DB) error {
	if a.ID == "" {
		a.ID = uuid.NewString()
	}
	if a.CreatedAt.IsZero() {
		a.CreatedAt = time.Now()
	}
	if a.Attempt == 0 {
		a.Attempt = 1
	}
	return nil
}

// SopRunFilter 运行列表查询条件；零值表示不过滤。
//
// Page/PageSize 走 ListRuns 的分页参数，不进本结构。
type SopRunFilter struct {
	// ProjectID 空=不限项目；ItemID 空=不限事项。
	ProjectID  string `json:"project_id"`
	ItemID     string `json:"item_id"`
	Status     string `json:"status"`
	TemplateID string `json:"template_id"`
	// Q 模糊搜索：匹配运行 id 或事项标题（运行记录页的检索框）。
	Q string `json:"q"`
	// CreatedBy 非空时只返回该用户创建/发起的运行（记录页「运行」分类用）；
	// created_by=system 的定时/SOP 任务运行按其关联事项的归属人认领。
	CreatedBy string `json:"created_by"`
	// TriggerKind 非空时只返回该触发来源（manual/schedule/item_schedule/api/child_run）。
	TriggerKind string `json:"trigger_kind"`
	// ExcludeTriggerKinds 排除若干触发来源（内部口径用，不出现在 JSON）：
	// 事项侧的「执行情况 / 最近运行」只看人工主线轮次，用 item_schedule 排除定时轮次。
	ExcludeTriggerKinds []string `json:"-"`
	// StartedAfter/StartedBefore 按 started_at 闭区间过滤；nil 表示不限。
	// 排队中的运行 started_at 为空，会被时间范围排除——与「开始时间」列语义一致。
	StartedAfter  *time.Time `json:"started_after"`
	StartedBefore *time.Time `json:"started_before"`
}

// SopRunStats 运行统计摘要（运行记录页头口径）。
type SopRunStats struct {
	// SuccessRate 成功率 = succeeded / 已结束（succeeded+failed+cancelled）。
	SuccessRate float64 `json:"success_rate"`
	// FinishedCount 已结束总数；TotalCount 全部运行数。
	FinishedCount int64 `json:"finished_count"`
	TotalCount    int64 `json:"total_count"`
	// TotalTokens 累计 token（input+output）。
	TotalTokens int64 `json:"total_tokens"`
	// StatusCounts 各状态计数（前端 chips 用，缺省状态不出现）。
	StatusCounts map[string]int64 `json:"status_counts"`
}
