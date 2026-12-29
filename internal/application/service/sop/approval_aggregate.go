// approval_aggregate.go 是审批中心的三源只读聚合：把「SOP 关口等待」「智能体
// 追问挂起」「自动化待审批」三处待办并成一张表，按等待时长降序交给前端。
//
// 三条口径：
//   - 只读：本文件不写任何业务表，也不改 automation/hitl 的既有代码。聚合源以窄
//     接口注入（SOP 运行仓储方法集正好满足，项目/事项复用 context.go 的两个
//     Getter）；两路旧模块的列表查询由本文件提供的 gorm 适配器完成（T21 接线
//     直接注入），查询条件与 notification.go 的待审批口径保持一致。
//   - 来源失败不拖垮整页：哪一路读失败就少哪一路，其余照常返回（审批中心空白
//     比缺一路更难排查）。
//   - 去重：SOP 挂起与自动化待审批底层也各有一条 agent_prompts 行，若再来一路
//     「智能体挂起」，同一件事会以两行出现、前端会分别调两个接口。这里用会话 id
//     与提示 id 反查剔除，保证「一件事只出现一次」。
//   - 处置分发不在本层：前端按 entry.kind + actions 调各自接口（SOP → ApprovalService，
//     agent_prompt → 现有答复 API，automation → 现有审批 API）。
package sop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/service/sop/engine"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// ApprovalEntry 是审批中心的一行待办（字段名即前端契约）。
type ApprovalEntry struct {
	Kind      string `json:"kind"` // sop | agent_prompt | automation
	RefID     string `json:"ref_id"`
	RunID     string `json:"run_id,omitempty"`
	NodeID    string `json:"node_id,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	// PromptID 仅自动化行使用：运行挂起的提示主键（前端回答时可直接定位）。
	PromptID    string `json:"prompt_id,omitempty"`
	Title       string `json:"title"`
	ProjectID   string `json:"project_id,omitempty"`
	ProjectName string `json:"project_name,omitempty"`
	ItemID      string `json:"item_id,omitempty"`
	ItemTitle   string `json:"item_title,omitempty"`
	Reason      string `json:"reason"`
	// TriggerKind 触发来源（manual / schedule / item_schedule / api / child_run）：
	// 前端据此给定时派发的待办打「定时」徽标。
	TriggerKind string `json:"trigger_kind,omitempty"`
	// CurrentNode 当前等待的节点名（SOP 行）；非 SOP 行为空。
	CurrentNode  string    `json:"current_node,omitempty"`
	WaitingSince time.Time `json:"waiting_since"`
	Actions      []string  `json:"actions"` // sop: approve|reject|rework|terminate|answer；automation: approve|reject；agent_prompt: answer

	// 以下仅 agent_prompt 行使用：智能体追问的完整提问与可答形式。
	// 前端据此原样渲染选项 / 表单 / 自由文本，而不是只给一个看不到问题全貌的输入框。
	PromptKind    string               `json:"prompt_kind,omitempty"` // ask_user | tool_approval | mcp_oauth
	Question      string               `json:"question,omitempty"`    // ask_user 的完整问题文本
	Options       []string             `json:"options,omitempty"`
	MultiSelect   bool                 `json:"multi_select,omitempty"`
	AllowFreeText bool                 `json:"allow_free_text,omitempty"`
	Fields        []types.AskUserField `json:"fields,omitempty"`
	// SessionTitle 追问所在会话的标题，帮助判断上下文；读不到为空。
	SessionTitle string `json:"session_title,omitempty"`

	// 以下为「整体了解执行/产出/进度」的汇总字段：由运行快照与产物表现算，
	// 避免前端逐条回查运行详情（N+1）。非 SOP 行保持零值。
	ProgressDone    int `json:"progress_done"`
	ProgressTotal   int `json:"progress_total"`
	ArtifactCount   int `json:"artifact_count"`
	PendingIngest   int `json:"pending_ingest"`
	MissingArtifact int `json:"missing_artifact"`
	// RunStartedAt/RunDurationMinutes 用于展示本轮运行已跑了多久。
	RunStartedAt       *time.Time `json:"run_started_at,omitempty"`
	RunDurationMinutes int        `json:"run_duration_minutes"`
}

// ApprovalSummary 是审批中心的顶部三维汇总（执行 / 产出 / 进度）。
type ApprovalSummary struct {
	// ---- 执行情况 ----
	PendingTotal int            `json:"pending_total"`
	KindCounts   map[string]int `json:"kind_counts"`
	// OldestWaitingSince 等待最久的一条（无待办时为零值）。
	OldestWaitingSince *time.Time `json:"oldest_waiting_since,omitempty"`
	// RunCount/ItemCount/ProjectCount 是待办波及面（按 SOP 行去重统计）。
	RunCount     int `json:"run_count"`
	ItemCount    int `json:"item_count"`
	ProjectCount int `json:"project_count"`

	// ---- 产出情况 ----
	ArtifactTotal   int `json:"artifact_total"`
	PendingIngest   int `json:"pending_ingest"`
	MissingArtifact int `json:"missing_artifact"`

	// ---- 进度情况 ----
	ProgressDone    int     `json:"progress_done"`
	ProgressTotal   int     `json:"progress_total"`
	ProgressPercent float64 `json:"progress_percent"`
	AvgRunMinutes   int     `json:"avg_run_minutes"`
	// WaitingNodeCount 卡在人工环节的节点数（= SOP 待办条数）。
	WaitingNodeCount int `json:"waiting_node_count"`
}

// runInsight 是一次等待运行的进度与产出快照（单条待办与顶部汇总共用同一口径）。
type runInsight struct {
	ProgressDone    int
	ProgressTotal   int
	ArtifactCount   int
	PendingIngest   int
	MissingRequired int
	DurationMinutes int
}

// 待办来源种类（与前端徽标一一对应）。
const (
	ApprovalKindSOP         = "sop"
	ApprovalKindAgentPrompt = "agent_prompt"
	ApprovalKindAutomation  = "automation"
)

// 处置动作（前端按这些键渲染按钮）。
const (
	ApprovalActionApprove   = "approve"
	ApprovalActionReject    = "reject"
	ApprovalActionRework    = "rework"
	ApprovalActionTerminate = "terminate"
	ApprovalActionAnswer    = "answer"
)

// PendingAutomation 是一路自动化待审批摘要（自动化模块的读结果摊平后交给本服务）。
type PendingAutomation struct {
	RunID          string
	AutomationName string
	SessionID      string
	// PromptID 是该运行挂起的提示主键：聚合层用它剔除重复的「智能体挂起」行。
	PromptID     string
	Reason       string
	WaitingSince time.Time
}

// ApprovalRunSource 是聚合需要的运行读能力（真实实现 = repository.SopRunRepo）。
//
// 只声明三个只读方法：聚合不认领、不推进，也不写产物。
type ApprovalRunSource interface {
	ListRuns(
		ctx context.Context, tenantID uint64, f types.SopRunFilter, page, pageSize int,
	) ([]types.SopRun, error)
	ListNodeRuns(ctx context.Context, tenantID uint64, runID string) ([]types.SopNodeRun, error)
	// ListArtifacts 只读产物清单：用于统计「本轮产出 / 待入库 / 缺失必需产物」。
	ListArtifacts(ctx context.Context, tenantID uint64, runID string) ([]types.SopArtifact, error)
}

// OpenPromptLister 列某租户仍开放的智能体提示（真实实现见 NewOpenPromptLister）。
type OpenPromptLister interface {
	ListOpenByTenant(ctx context.Context, tenantID uint64) ([]*types.AgentPrompt, error)
}

// AutomationApprovalLister 列某租户自动化的待审批运行（真实实现见
// NewAutomationApprovalLister）。
type AutomationApprovalLister interface {
	ListPendingApprovals(ctx context.Context, tenantID uint64) ([]PendingAutomation, error)
}

// AggregateDeps 聚合源；全部可 nil（nil 即该路跳过）。
type AggregateDeps struct {
	Runs        ApprovalRunSource
	Projects    ProjectGetter
	Items       ItemGetter
	Prompts     OpenPromptLister
	Automations AutomationApprovalLister
	// DB 供「审批历史」只读查询已处理记录（提示/事项活动/自动化运行）。
	DB *gorm.DB
}

// WithAggregateSources 装配聚合源（返回自身，便于构造链式）。
func (s *ApprovalService) WithAggregateSources(d AggregateDeps) *ApprovalService {
	if s != nil {
		s.aggregates = d
	}
	return s
}

// ListPending 三源聚合，按 WaitingSince 升序（等最久的最前）。
//
// tenantID==0 直接拒绝：运行仓储把 0 当「跨租户扫描」（引擎内部专用），
// 审批中心是 HTTP 入口，漏解析租户时宁可报错也不能把别家的待办列出来。
func (s *ApprovalService) ListPending(ctx context.Context, tenantID uint64) ([]ApprovalEntry, error) {
	if s == nil {
		return nil, errors.New("审批服务未就绪：服务未构造")
	}
	if tenantID == 0 {
		return nil, errors.New("缺少租户上下文：无法查询审批待办")
	}
	sopEntries := s.listSOPPending(ctx, tenantID)
	automationEntries := s.listAutomationPending(ctx, tenantID)
	promptEntries := s.listPromptPending(ctx, tenantID, dedupeKeys(sopEntries, automationEntries))

	entries := make([]ApprovalEntry, 0, len(sopEntries)+len(promptEntries)+len(automationEntries))
	entries = append(entries, sopEntries...)
	entries = append(entries, promptEntries...)
	entries = append(entries, automationEntries...)
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].WaitingSince.Before(entries[j].WaitingSince) // 时间越早=等得越久=越靠前
	})
	return entries, nil
}

// Summarize 在待办列表之上做一次三维汇总（执行 / 产出 / 进度）。
//
// 直接复用 ListPending 的结果，保证「顶部汇总」与「列表条数」永远同源，
// 不会出现汇总说 5 条、列表只显示 4 条的口径分裂。
func (s *ApprovalService) Summarize(ctx context.Context, tenantID uint64) (*ApprovalSummary, error) {
	entries, err := s.ListPending(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	sum := &ApprovalSummary{
		PendingTotal: len(entries),
		KindCounts:   map[string]int{},
	}
	// 波及面按运行/事项/项目去重：同一次运行挂了两个关口只算一个。
	runs := map[string]bool{}
	items := map[string]bool{}
	projects := map[string]bool{}
	// 进度按运行去重累加：同一次运行的多个等待节点不能把进度重复计数。
	seenRun := map[string]bool{}
	runMinutes := 0
	runMinutesCount := 0
	for i := range entries {
		e := &entries[i]
		sum.KindCounts[e.Kind]++
		if e.Kind == ApprovalKindSOP {
			// SOP 关口/补信息才是「卡在人工环节的流程节点」；智能体追问是会话侧，不占节点。
			sum.WaitingNodeCount++
		}
		if sum.OldestWaitingSince == nil || e.WaitingSince.Before(*sum.OldestWaitingSince) {
			t := e.WaitingSince
			sum.OldestWaitingSince = &t
		}
		if e.Kind != ApprovalKindSOP {
			continue
		}
		if e.RunID != "" {
			runs[e.RunID] = true
		}
		if e.ItemID != "" {
			items[e.ItemID] = true
		}
		if e.ProjectID != "" {
			projects[e.ProjectID] = true
		}
		if e.RunID != "" && seenRun[e.RunID] {
			continue
		}
		if e.RunID != "" {
			seenRun[e.RunID] = true
		}
		sum.ArtifactTotal += e.ArtifactCount
		sum.PendingIngest += e.PendingIngest
		sum.MissingArtifact += e.MissingArtifact
		sum.ProgressDone += e.ProgressDone
		sum.ProgressTotal += e.ProgressTotal
		if e.RunDurationMinutes > 0 {
			runMinutes += e.RunDurationMinutes
			runMinutesCount++
		}
	}
	sum.RunCount = len(runs)
	sum.ItemCount = len(items)
	sum.ProjectCount = len(projects)
	if sum.ProgressTotal > 0 {
		sum.ProgressPercent = float64(sum.ProgressDone) / float64(sum.ProgressTotal) * 100
	}
	if runMinutesCount > 0 {
		sum.AvgRunMinutes = runMinutes / runMinutesCount
	}
	return sum, nil
}

// dedupeKeys 收集「已经以 sop / automation 身份出现」的提示：同一个 agent_prompts
// 行若同时被这两路覆盖，就不再以 agent_prompt 身份重复列出。
//
// SOP 侧按会话 id 命中（节点会话上一条开放提示就是它挂起的那条），自动化侧按
// 运行登记的 pending_prompt_id 命中。
func dedupeKeys(sop, automation []ApprovalEntry) promptDedupe {
	keys := promptDedupe{sessions: map[string]bool{}, prompts: map[string]bool{}}
	for _, e := range sop {
		if e.SessionID != "" {
			keys.sessions[e.SessionID] = true
		}
	}
	for _, e := range automation {
		if e.PromptID != "" {
			keys.prompts[e.PromptID] = true
		}
	}
	return keys
}

// promptDedupe 是提示去重的两个键：会话（SOP 节点会话）与提示主键（自动化运行）。
type promptDedupe struct {
	sessions map[string]bool
	prompts  map[string]bool
}

// hit 判断一条开放提示是否已被前两路覆盖。
func (d promptDedupe) hit(p *types.AgentPrompt) bool {
	return d.prompts[p.ID] || (p.SessionID != "" && d.sessions[p.SessionID])
}

// listSOPPending 收集 SOP 的 waiting_approval / pending_input 节点。
func (s *ApprovalService) listSOPPending(ctx context.Context, tenantID uint64) []ApprovalEntry {
	d := s.aggregates
	if d.Runs == nil {
		return nil
	}
	runs, err := d.Runs.ListRuns(ctx, tenantID, types.SopRunFilter{Status: types.SopRunWaiting}, 0, 0)
	if err != nil {
		logger.Warnf(ctx, "[sop-approval] 审批中心读取等待运行失败：%v", err)
		return nil
	}
	var out []ApprovalEntry
	for i := range runs {
		run := &runs[i]
		// 项目名与事项标题按运行缓存：同一次运行通常有多个等待节点，逐节点回查
		// 会把同一行读两遍（N+1 的最常见形态）。
		project := s.projectName(ctx, run)
		item := s.itemTitle(ctx, run)
		nrs, err := d.Runs.ListNodeRuns(ctx, run.TenantID, run.ID)
		if err != nil {
			logger.Warnf(ctx, "[sop-approval] 运行 %s 节点读取失败：%v", run.ID, err)
			continue
		}
		// 进度/产出按运行算一次，多个等待节点共用（一次运行一张卡）。
		insight := s.runInsight(ctx, run, nrs)
		var waiting []*types.SopNodeRun
		for j := range nrs {
			nr := &nrs[j]
			if nr.Status != types.SopNodeWaitingApproval && nr.Status != types.SopNodePendingInput {
				continue
			}
			waiting = append(waiting, nr)
		}
		if len(waiting) == 0 {
			continue
		}
		// 等待最久的节点代表这条运行的「当前环节」，避免同一运行并列多张卡时口径不一。
		current := waiting[0]
		for _, nr := range waiting[1:] {
			if nr.UpdatedAt.Before(current.UpdatedAt) {
				current = nr
			}
		}
		startedAt := run.StartedAt
		for _, nr := range waiting {
			out = append(out, ApprovalEntry{
				Kind:         ApprovalKindSOP,
				RefID:        run.ID + "/" + nr.NodeID,
				RunID:        run.ID,
				NodeID:       nr.NodeID,
				SessionID:    nr.SessionID,
				Title:        sopNodeTitle(run, nr.NodeID),
				ProjectID:    run.ProjectID,
				ProjectName:  project,
				ItemID:       run.ItemID,
				ItemTitle:    item,
				Reason:       sopWaitingReason(nr),
				TriggerKind:  run.TriggerKind,
				CurrentNode:  sopNodeTitle(run, current.NodeID),
				WaitingSince: nr.UpdatedAt,
				Actions:      sopWaitingActions(nr.Status),

				ProgressDone:       insight.ProgressDone,
				ProgressTotal:      insight.ProgressTotal,
				ArtifactCount:      insight.ArtifactCount,
				PendingIngest:      insight.PendingIngest,
				MissingArtifact:    insight.MissingRequired,
				RunStartedAt:       startedAt,
				RunDurationMinutes: insight.DurationMinutes,
			})
		}
	}
	return out
}

// runInsight 计算一次运行的进度与产出快照。
//
// 进度口径：除 pending/skipped 之外的节点都算「已完成或已到达」，这样待审批节点
// 自身被计入已完成，进度条不会在等待人工时停在前一格，符合「已跑到这一步」的直觉。
func (s *ApprovalService) runInsight(
	ctx context.Context, run *types.SopRun, nrs []types.SopNodeRun,
) runInsight {
	out := runInsight{ProgressTotal: len(run.WorkflowSnapshot.Nodes)}
	if out.ProgressTotal == 0 {
		out.ProgressTotal = len(nrs)
	}
	for i := range nrs {
		if nrs[i].Status != types.SopNodePending && nrs[i].Status != types.SopNodeSkipped {
			out.ProgressDone++
		}
	}
	if run.StartedAt != nil {
		end := time.Now()
		if run.FinishedAt != nil {
			end = *run.FinishedAt
		}
		if d := end.Sub(*run.StartedAt); d > 0 {
			out.DurationMinutes = int(d.Minutes())
		}
	}
	// 产物读失败只影响产出数字，不影响审批本身。
	if s.aggregates.Runs == nil {
		return out
	}
	arts, err := s.aggregates.Runs.ListArtifacts(ctx, run.TenantID, run.ID)
	if err != nil {
		logger.Warnf(ctx, "[sop-approval] 运行 %s 产物读取失败：%v", run.ID, err)
		return out
	}
	out.ArtifactCount = len(arts)
	produced := make(map[string]bool, len(arts))
	for i := range arts {
		produced[normalizeArtifactPath(arts[i].Path)] = true
		if arts[i].KnowledgeID == "" && arts[i].IngestedAt == nil {
			out.PendingIngest++
		}
	}
	// 缺失必需产物：以快照里各节点的 artifact_outputs 为准（只统计 required），
	// 且只统计已执行完（成功/失败）的节点——排在审批之后的节点尚未到达，
	// 算进去会让每次正常待审批都误报缺失。
	executed := make(map[string]bool, len(nrs))
	for i := range nrs {
		switch nrs[i].Status {
		case types.SopNodeSucceeded, types.SopNodeFailed:
			executed[nrs[i].NodeID] = true
		}
	}
	for i := range run.WorkflowSnapshot.Nodes {
		node := &run.WorkflowSnapshot.Nodes[i]
		if !executed[node.ID] {
			continue
		}
		for _, want := range node.ArtifactOutputs {
			if !want.Required {
				continue
			}
			// 落库产物按节点隔离到 out/<node_id>/x，快照里仍是声明路径 out/x；
			// 两种都认，兼容历史未隔离运行的产物。
			scoped := normalizeArtifactPath(engine.ScopeOutPath(node.ID, want.Path))
			if scoped == "" || produced[scoped] {
				continue
			}
			if legacy := normalizeArtifactPath(want.Path); legacy != "" && produced[legacy] {
				continue
			}
			out.MissingRequired++
		}
	}
	return out
}

// normalizeArtifactPath 归一产物路径，避免 "./out/x.md" 与 "out/x.md" 被判成两份。
func normalizeArtifactPath(p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	for strings.HasPrefix(p, "./") {
		p = strings.TrimPrefix(p, "./")
	}
	return strings.TrimPrefix(p, "/")
}

// sopNodeTitle 取节点名（快照里没有该节点时退化为节点 id）。
func sopNodeTitle(run *types.SopRun, nodeID string) string {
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

// sopWaitingReason 等待理由：审批用节点的 GateReason，补充信息用固定白话。
func sopWaitingReason(nr *types.SopNodeRun) string {
	if nr.Status == types.SopNodePendingInput {
		return "需要补充信息"
	}
	if reason := strings.TrimSpace(nr.GateReason); reason != "" {
		return reason
	}
	return "等待人工审批"
}

// sopWaitingActions 按节点状态给出可执行动作。
func sopWaitingActions(status string) []string {
	if status == types.SopNodePendingInput {
		return []string{ApprovalActionAnswer}
	}
	return []string{ApprovalActionApprove, ApprovalActionReject, ApprovalActionRework, ApprovalActionTerminate}
}

// projectName 查项目名（读不到不算错：审批中心不能因此少一行）。
func (s *ApprovalService) projectName(ctx context.Context, run *types.SopRun) string {
	if s.aggregates.Projects == nil || strings.TrimSpace(run.ProjectID) == "" {
		return ""
	}
	proj, err := s.aggregates.Projects.GetByID(ctx, run.TenantID, run.ProjectID)
	if err != nil || proj == nil {
		return ""
	}
	return proj.Name
}

// itemTitle 查事项标题（同上，读不到不算错）。
func (s *ApprovalService) itemTitle(ctx context.Context, run *types.SopRun) string {
	if s.aggregates.Items == nil || strings.TrimSpace(run.ItemID) == "" {
		return ""
	}
	item, err := s.aggregates.Items.GetByID(ctx, run.TenantID, run.ItemID)
	if err != nil || item == nil {
		return ""
	}
	return item.Title
}

// listPromptPending 收集智能体追问/审批挂起（跳过已被 SOP/自动化覆盖的提示）。
func (s *ApprovalService) listPromptPending(
	ctx context.Context, tenantID uint64, dedupe promptDedupe,
) []ApprovalEntry {
	if s.aggregates.Prompts == nil {
		return nil
	}
	prompts, err := s.aggregates.Prompts.ListOpenByTenant(ctx, tenantID)
	if err != nil {
		logger.Warnf(ctx, "[sop-approval] 审批中心读取智能体挂起失败：%v", err)
		return nil
	}
	// 会话标题批量补齐：卡片上能看出追问来自哪个对话，读不到不影响列表。
	titles := promptSessionTitles(ctx, s.aggregates.Prompts, tenantID, prompts)
	out := make([]ApprovalEntry, 0, len(prompts))
	for _, p := range prompts {
		if p == nil || dedupe.hit(p) {
			continue
		}
		entry := ApprovalEntry{
			Kind:         ApprovalKindAgentPrompt,
			RefID:        p.ID,
			SessionID:    p.SessionID,
			PromptKind:   p.Kind,
			Title:        promptTitle(p),
			Reason:       promptReason(p),
			SessionTitle: titles[p.SessionID],
			WaitingSince: p.CreatedAt,
			Actions:      []string{ApprovalActionAnswer},
		}
		// ask_user 的完整问题与可答形式单独带出：标题只留短摘要，正文展示全文，
		// 选项/表单按提问原样渲染，避免长问题被截断后无从作答。
		if p.Kind == types.AgentPromptKindAskUser {
			if q := askUserQuestion(p); q != nil {
				entry.Title = promptShortTitle(q.Question)
				entry.Question = q.Question
				entry.Options = q.Options
				entry.MultiSelect = q.MultiSelect
				entry.AllowFreeText = q.AllowFreeText
				entry.Fields = q.Fields
			}
		}
		out = append(out, entry)
	}
	return out
}

// askUserQuestion 解析 ask_user 的提问内容；解析失败或问题为空返回 nil。
func askUserQuestion(p *types.AgentPrompt) *types.AskUserPromptRequest {
	if p == nil || len(p.Request) == 0 {
		return nil
	}
	var q types.AskUserPromptRequest
	if json.Unmarshal(p.Request, &q) != nil {
		return nil
	}
	q.Question = strings.TrimSpace(q.Question)
	if q.Question == "" {
		return nil
	}
	return &q
}

// promptShortTitle 取问题首行并截断成卡片标题：完整提问由 Question 承载，
// 长问题不至于把标题行撑破，也不至于只剩半句看不到后文。
func promptShortTitle(question string) string {
	q := strings.TrimSpace(question)
	if q == "" {
		return ""
	}
	if i := strings.IndexAny(q, "\r\n"); i >= 0 {
		q = strings.TrimSpace(q[:i])
	}
	const maxRunes = 40
	runes := []rune(q)
	if len(runes) <= maxRunes {
		return q
	}
	return string(runes[:maxRunes]) + "…"
}

// promptTitle 从提示请求里取问题摘要；解析不出时按种类给更具体的白话兜底。
func promptTitle(p *types.AgentPrompt) string {
	var req types.AskUserPromptRequest
	if len(p.Request) > 0 && json.Unmarshal(p.Request, &req) == nil {
		if q := promptShortTitle(req.Question); q != "" {
			return q
		}
	}
	switch p.Kind {
	case types.AgentPromptKindToolApproval:
		var req types.ToolApprovalPromptRequest
		if len(p.Request) > 0 && json.Unmarshal(p.Request, &req) == nil {
			if name := firstNotEmpty(req.ServiceName, req.RegisteredToolName); name != "" {
				return name + " 调用待确认"
			}
		}
		return "工具调用待确认"
	case types.AgentPromptKindMCPOAuth:
		var req types.MCPOAuthPromptRequest
		if len(p.Request) > 0 && json.Unmarshal(p.Request, &req) == nil {
			if name := firstNotEmpty(req.ServiceName, req.MCPToolName); name != "" {
				return name + " 授权待确认"
			}
		}
		return "MCP 授权待确认"
	default:
		return "智能体等待你的回答"
	}
}

// promptReason 是卡片上的副标题：明确这是哪一类人工介入。
func promptReason(p *types.AgentPrompt) string {
	switch p.Kind {
	case types.AgentPromptKindToolApproval:
		return "智能体请求调用工具，等待确认"
	case types.AgentPromptKindMCPOAuth:
		return "智能体请求 MCP 授权"
	default:
		return "智能体提问，等待回答"
	}
}

// PromptSessionTitleSource 是提示列表器的可选能力：批量补会话标题。
// 独立成接口，测试里的轻量 stub 不必实现也能正常工作。
type PromptSessionTitleSource interface {
	SessionTitles(ctx context.Context, tenantID uint64, sessionIDs []string) map[string]string
}

// promptSessionTitles 批量取追问所属会话的标题；列表器不支持或查询失败时返回空表。
func promptSessionTitles(
	ctx context.Context, lister OpenPromptLister, tenantID uint64, prompts []*types.AgentPrompt,
) map[string]string {
	src, ok := lister.(PromptSessionTitleSource)
	if !ok {
		return nil
	}
	seen := make(map[string]bool, len(prompts))
	ids := make([]string, 0, len(prompts))
	for _, p := range prompts {
		if p == nil || p.SessionID == "" || seen[p.SessionID] {
			continue
		}
		seen[p.SessionID] = true
		ids = append(ids, p.SessionID)
	}
	if len(ids) == 0 {
		return nil
	}
	return src.SessionTitles(ctx, tenantID, ids)
}

// listAutomationPending 收集自动化待审批运行。
func (s *ApprovalService) listAutomationPending(ctx context.Context, tenantID uint64) []ApprovalEntry {
	if s.aggregates.Automations == nil {
		return nil
	}
	items, err := s.aggregates.Automations.ListPendingApprovals(ctx, tenantID)
	if err != nil {
		logger.Warnf(ctx, "[sop-approval] 审批中心读取自动化待审批失败：%v", err)
		return nil
	}
	out := make([]ApprovalEntry, 0, len(items))
	for _, it := range items {
		title := strings.TrimSpace(it.AutomationName)
		if title == "" {
			title = "自动化运行"
		}
		out = append(out, ApprovalEntry{
			Kind:         ApprovalKindAutomation,
			RefID:        it.RunID,
			RunID:        it.RunID,
			SessionID:    it.SessionID,
			PromptID:     it.PromptID,
			Title:        title,
			Reason:       firstNotEmpty(it.Reason, "自动化运行等待确认"),
			WaitingSince: it.WaitingSince,
			Actions:      []string{ApprovalActionApprove, ApprovalActionReject},
		})
	}
	return out
}

// firstNotEmpty 返回第一个非空字符串（聚合文案兜底）。
func firstNotEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

// ---- gorm 适配器（T21 接线直接注入；只读，不改旧模块）----

// promptLister 按租户列开放中的智能体提示。
type promptLister struct{ db *gorm.DB }

// NewOpenPromptLister 构造智能体提示列表器（pending / suspended 视为开放）。
func NewOpenPromptLister(db *gorm.DB) OpenPromptLister { return &promptLister{db: db} }

func (l *promptLister) ListOpenByTenant(ctx context.Context, tenantID uint64) ([]*types.AgentPrompt, error) {
	if l == nil || l.db == nil {
		return nil, nil
	}
	var rows []*types.AgentPrompt
	// 过期提示答不了，不列；再按主键兜底排序，保证同一时刻创建的多行顺序稳定。
	err := l.db.WithContext(ctx).
		Where("tenant_id = ? AND status IN ?", tenantID,
			[]string{types.AgentPromptPending, types.AgentPromptSuspended}).
		Where("expires_at IS NULL OR expires_at > ?", time.Now()).
		Order("created_at ASC").Order("id ASC").
		Find(&rows).Error
	return rows, err
}

// SessionTitles 批量取会话标题（只读 sessions 表；失败时返回空表，不影响待办列表）。
func (l *promptLister) SessionTitles(
	ctx context.Context, tenantID uint64, sessionIDs []string,
) map[string]string {
	out := map[string]string{}
	if l == nil || l.db == nil || len(sessionIDs) == 0 {
		return out
	}
	var rows []struct {
		ID    string `gorm:"column:id"`
		Title string `gorm:"column:title"`
	}
	if err := l.db.WithContext(ctx).Table("sessions").
		Select("id, title").
		Where("tenant_id = ? AND id IN ?", tenantID, sessionIDs).
		Scan(&rows).Error; err != nil {
		return out
	}
	for _, r := range rows {
		if title := strings.TrimSpace(r.Title); title != "" {
			out[r.ID] = title
		}
	}
	return out
}

// automationLister 按租户列自动化待审批运行（连表取自动化名）。
type automationLister struct{ db *gorm.DB }

// NewAutomationApprovalLister 构造自动化待审批列表器。
func NewAutomationApprovalLister(db *gorm.DB) AutomationApprovalLister {
	return &automationLister{db: db}
}

func (l *automationLister) ListPendingApprovals(
	ctx context.Context, tenantID uint64,
) ([]PendingAutomation, error) {
	if l == nil || l.db == nil {
		return nil, nil
	}
	var rows []struct {
		RunID           string
		SessionID       string
		PendingPromptID string
		AutomationName  string
		UpdatedAt       time.Time
	}
	// 口径与 notification.go 的待审批查询保持一致：已取消的运行、已软删的自动化、
	// 已过期/已答复的提示都不再是待办（否则前端会列出点不动的行）。
	err := l.db.WithContext(ctx).
		Table("automation_runs AS r").
		Select("r.id AS run_id, r.session_id AS session_id, r.pending_prompt_id AS pending_prompt_id, "+
			"a.name AS automation_name, r.updated_at AS updated_at").
		Joins("JOIN automations AS a ON a.id = r.automation_id AND a.tenant_id = r.tenant_id").
		Where("r.tenant_id = ? AND r.status = ? AND r.cancel_requested = ?", tenantID,
			types.AutomationRunAwaitingApproval, false).
		Where("a.deleted_at IS NULL").
		Order("r.updated_at ASC").Order("r.id ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("读取自动化待审批失败：%w", err)
	}
	out := make([]PendingAutomation, 0, len(rows))
	for _, r := range rows {
		out = append(out, PendingAutomation{
			RunID:          r.RunID,
			AutomationName: r.AutomationName,
			SessionID:      r.SessionID,
			PromptID:       r.PendingPromptID,
			WaitingSince:   r.UpdatedAt,
		})
	}
	return out, nil
}
