package sop

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// ---- 三源 stub ----

// aggRunRepo 只实现聚合用到的三个只读方法。
type aggRunRepo struct {
	runs      []types.SopRun
	nodes     map[string][]types.SopNodeRun
	artifacts map[string][]types.SopArtifact
	err       error
}

func (r aggRunRepo) ListRuns(
	_ context.Context, tenantID uint64, f types.SopRunFilter, _, _ int,
) ([]types.SopRun, error) {
	if r.err != nil {
		return nil, r.err
	}
	var out []types.SopRun
	for _, run := range r.runs {
		if tenantID != 0 && run.TenantID != tenantID {
			continue
		}
		if f.Status != "" && run.Status != f.Status {
			continue
		}
		out = append(out, run)
	}
	return out, nil
}

func (r aggRunRepo) ListNodeRuns(_ context.Context, _ uint64, runID string) ([]types.SopNodeRun, error) {
	return r.nodes[runID], nil
}

func (r aggRunRepo) ListArtifacts(_ context.Context, _ uint64, runID string) ([]types.SopArtifact, error) {
	return r.artifacts[runID], nil
}

// aggProjectRepo 按 id 返回项目名。
type aggProjectRepo struct{ names map[string]string }

func (p aggProjectRepo) GetByID(_ context.Context, _ uint64, id string) (*types.SopProject, error) {
	name, ok := p.names[id]
	if !ok {
		return nil, errRecordNotFound
	}
	return &types.SopProject{ID: id, Name: name}, nil
}

// aggItemRepo 按 id 返回事项标题。
type aggItemRepo struct{ titles map[string]string }

func (i aggItemRepo) GetByID(_ context.Context, _ uint64, id string) (*types.SopItem, error) {
	title, ok := i.titles[id]
	if !ok {
		return nil, errRecordNotFound
	}
	return &types.SopItem{ID: id, Title: title}, nil
}

// 聚合测试用的两种「失败」：查不到与读失败（不引 gorm，保持 stub 轻量）。
var (
	errRecordNotFound = errors.New("记录不存在")
	errSourceDown     = errors.New("来源不可用")
)

// aggPromptLister 返回预置挂起提示。
type aggPromptLister struct {
	prompts []*types.AgentPrompt
	err     error
}

func (l aggPromptLister) ListOpenByTenant(_ context.Context, _ uint64) ([]*types.AgentPrompt, error) {
	return l.prompts, l.err
}

// aggAutomationLister 返回预置自动化待审批。
type aggAutomationLister struct {
	items []PendingAutomation
	err   error
}

func (l aggAutomationLister) ListPendingApprovals(_ context.Context, _ uint64) ([]PendingAutomation, error) {
	return l.items, l.err
}

// newAggregateTestService 组装三源各一条的聚合服务。
func newAggregateTestService(t *testing.T) *ApprovalService {
	t.Helper()
	now := time.Now()
	def := types.SopDefinition{Nodes: []types.SopNode{{ID: "n1", Name: "方案确认", Type: types.SopNodeTypeApproval}}}
	svc := NewApprovalService(&stubApprover{}, nil).WithAggregateSources(AggregateDeps{
		Runs: aggRunRepo{
			runs: []types.SopRun{{
				ID: "run1", TenantID: 1, Status: types.SopRunWaiting,
				WorkflowSnapshot: def, ProjectID: "p1", ItemID: "i1",
			}},
			nodes: map[string][]types.SopNodeRun{"run1": {{
				TenantID: 1, RunID: "run1", NodeID: "n1", SessionID: "s-sop",
				Status: types.SopNodeWaitingApproval, GateReason: "等待确认方案",
				UpdatedAt: now.Add(-3 * time.Hour),
			}}},
		},
		Projects: aggProjectRepo{names: map[string]string{"p1": "核心项目"}},
		Items:    aggItemRepo{titles: map[string]string{"i1": "登录改造"}},
		Prompts: aggPromptLister{prompts: []*types.AgentPrompt{{
			ID: "p-1", TenantID: 1, SessionID: "s-free", Kind: types.AgentPromptKindAskUser,
			Request:   types.JSON(`{"question":"用哪个方案？"}`),
			Status:    types.AgentPromptSuspended,
			CreatedAt: now.Add(-1 * time.Hour),
		}}},
		Automations: aggAutomationLister{items: []PendingAutomation{{
			RunID: "ar1", AutomationName: "周报生成", SessionID: "s-auto", PromptID: "p-auto",
			Reason: "等待确认是否发布", WaitingSince: now.Add(-2 * time.Hour),
		}}},
	})
	return svc
}

func TestListPendingAggregatesThreeSources(t *testing.T) {
	svc := newAggregateTestService(t)
	entries, err := svc.ListPending(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, entries, 3)

	kinds := map[string]bool{}
	for _, e := range entries {
		kinds[e.Kind] = true
		switch e.Kind {
		case "sop":
			require.Equal(t, "run1", e.RunID)
			require.Equal(t, "n1", e.NodeID)
			require.Equal(t, "方案确认", e.Title, "标题取节点名")
			require.Equal(t, "核心项目", e.ProjectName)
			require.Equal(t, "登录改造", e.ItemTitle)
			require.Equal(t, "等待确认方案", e.Reason)
			require.Equal(t, []string{"approve", "reject", "rework", "terminate"}, e.Actions)
		case "agent_prompt":
			require.Equal(t, "p-1", e.RefID, "SOP 与自动化已覆盖的提示不再重复列出")
			require.Equal(t, "s-free", e.SessionID)
			require.Equal(t, "用哪个方案？", e.Title)
			require.Equal(t, []string{"answer"}, e.Actions)
		case "automation":
			require.Equal(t, "ar1", e.RefID)
			require.Equal(t, "周报生成", e.Title)
			require.Equal(t, []string{"approve", "reject"}, e.Actions)
		}
	}
	require.True(t, kinds["sop"] && kinds["agent_prompt"] && kinds["automation"],
		"三路来源必须都在")
}

func TestListPendingSortedByWaitingSince(t *testing.T) {
	svc := newAggregateTestService(t)
	entries, err := svc.ListPending(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, entries, 3)
	for i := 1; i < len(entries); i++ {
		require.False(t, entries[i].WaitingSince.Before(entries[i-1].WaitingSince),
			"按等待时长降序：等最久的在最前")
	}
	require.Equal(t, "sop", entries[0].Kind, "等 3 小时的 SOP 排第一")
	require.Equal(t, "agent_prompt", entries[2].Kind, "等 1 小时的排最后")
}

// pending_input 节点给出「回答」动作，理由走默认文案。
func TestListPendingIncludesPendingInput(t *testing.T) {
	now := time.Now()
	def := types.SopDefinition{Nodes: []types.SopNode{{ID: "n1", Name: "补充信息"}}}
	svc := NewApprovalService(&stubApprover{}, nil).WithAggregateSources(AggregateDeps{
		Runs: aggRunRepo{
			runs: []types.SopRun{{ID: "run2", TenantID: 1, Status: types.SopRunWaiting, WorkflowSnapshot: def}},
			nodes: map[string][]types.SopNodeRun{"run2": {{
				TenantID: 1, RunID: "run2", NodeID: "n1",
				Status: types.SopNodePendingInput, UpdatedAt: now,
			}}},
		},
	})
	entries, err := svc.ListPending(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, []string{"answer"}, entries[0].Actions)
	require.Equal(t, "需要补充信息", entries[0].Reason)
}

// 单源失败不应吞掉其它源：审批中心少了自动化，也不能整页空白。
func TestListPendingToleratesSourceFailure(t *testing.T) {
	svc := newAggregateTestService(t)
	svc.aggregates.Automations = aggAutomationLister{err: errSourceDown}
	entries, err := svc.ListPending(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, entries, 2, "自动化那路读失败，SOP 与智能体挂起照常返回")
}

func TestListPendingWithoutSourcesIsEmpty(t *testing.T) {
	svc := NewApprovalService(&stubApprover{}, nil)
	entries, err := svc.ListPending(context.Background(), 1)
	require.NoError(t, err)
	require.Empty(t, entries, "未装配聚合源时返回空表，不报错")
}

// 提示的 Request 不是 JSON 或者问题为空时，标题退化为白话兜底，不让整页崩掉。
func TestListPendingPromptTitleFallback(t *testing.T) {
	svc := NewApprovalService(&stubApprover{}, nil).WithAggregateSources(AggregateDeps{
		Prompts: aggPromptLister{prompts: []*types.AgentPrompt{
			{ID: "p-1", TenantID: 1, Kind: types.AgentPromptKindToolApproval, Request: types.JSON(`not-json`)},
			{ID: "p-2", TenantID: 1, Kind: types.AgentPromptKindAskUser, Request: types.JSON(`{"question":"  "}`)},
		}},
	})
	entries, err := svc.ListPending(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	for _, e := range entries {
		require.NotEmpty(t, e.Title, "标题必须有兜底文案")
		require.Equal(t, []string{"answer"}, e.Actions)
	}
}

// gorm 适配器：只读两路旧模块的表，不改它们的代码。
func TestAggregateAdaptersReadOldTables(t *testing.T) {
	db := newAggregateAdapterDB(t)
	ctx := context.Background()

	require.NoError(t, db.Create(&types.AgentPrompt{
		TenantID: 1, SessionID: "s1", Kind: types.AgentPromptKindAskUser,
		Request: types.JSON(`{"question":"选哪个？"}`), Status: types.AgentPromptSuspended,
	}).Error)
	require.NoError(t, db.Create(&types.AgentPrompt{
		TenantID: 1, SessionID: "s2", Kind: types.AgentPromptKindAskUser,
		Status: types.AgentPromptAnswered,
	}).Error)
	require.NoError(t, db.Create(&types.AgentPrompt{
		TenantID: 2, SessionID: "s3", Kind: types.AgentPromptKindAskUser,
		Status: types.AgentPromptSuspended,
	}).Error)

	prompts, err := NewOpenPromptLister(db).ListOpenByTenant(ctx, 1)
	require.NoError(t, err)
	require.Len(t, prompts, 1, "只取本租户、只取开放中的提示")
	require.Equal(t, "s1", prompts[0].SessionID)

	require.NoError(t, db.Create(&types.Automation{
		ID: "a1", TenantID: 1, OwnerUserID: "u1", Name: "周报生成", Instruction: "写周报",
		AccessLevel: types.AssistantAccessAutoWrite,
	}).Error)
	// (automation_id, scheduled_at, trigger_kind) 有唯一索引：两条运行要给不同的槽位。
	require.NoError(t, db.Create(&types.AutomationRun{
		ID: "ar1", AutomationID: "a1", TenantID: 1, Status: types.AutomationRunAwaitingApproval,
		ScheduledAt: time.Now().Add(-time.Hour), TriggerKind: "schedule",
	}).Error)
	require.NoError(t, db.Create(&types.AutomationRun{
		ID: "ar2", AutomationID: "a1", TenantID: 1, Status: types.AutomationRunRunning,
		ScheduledAt: time.Now(), TriggerKind: "manual",
	}).Error)

	items, err := NewAutomationApprovalLister(db).ListPendingApprovals(ctx, 1)
	require.NoError(t, err)
	require.Len(t, items, 1, "只取 awaiting_approval")
	require.Equal(t, "ar1", items[0].RunID)
	require.Equal(t, "周报生成", items[0].AutomationName, "连表取自动化名")
}

func newAggregateAdapterDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&types.AgentPrompt{}, &types.Automation{}, &types.AutomationRun{}))
	return db
}

// 同一件事只出现一次：SOP 节点会话上的开放提示、自动化运行挂着的提示，
// 都不再以 agent_prompt 身份重复列出。
func TestListPendingDedupesPromptsCoveredByRuns(t *testing.T) {
	now := time.Now()
	def := types.SopDefinition{Nodes: []types.SopNode{{ID: "n1", Name: "确认"}}}
	svc := NewApprovalService(&stubApprover{}, nil).WithAggregateSources(AggregateDeps{
		Runs: aggRunRepo{
			runs: []types.SopRun{{ID: "run1", TenantID: 1, Status: types.SopRunWaiting, WorkflowSnapshot: def}},
			nodes: map[string][]types.SopNodeRun{"run1": {{
				TenantID: 1, RunID: "run1", NodeID: "n1", SessionID: "s-sop",
				Status: types.SopNodePendingInput, UpdatedAt: now,
			}}},
		},
		Prompts: aggPromptLister{prompts: []*types.AgentPrompt{
			{ID: "p-sop", TenantID: 1, SessionID: "s-sop", Kind: types.AgentPromptKindAskUser, CreatedAt: now},
			{ID: "p-auto", TenantID: 1, SessionID: "s-auto", Kind: types.AgentPromptKindToolApproval, CreatedAt: now},
			{ID: "p-free", TenantID: 1, SessionID: "s-free", Kind: types.AgentPromptKindAskUser, CreatedAt: now},
		}},
		Automations: aggAutomationLister{items: []PendingAutomation{{
			RunID: "ar1", AutomationName: "自动化", SessionID: "s-auto", PromptID: "p-auto", WaitingSince: now,
		}}},
	})
	entries, err := svc.ListPending(context.Background(), 1)
	require.NoError(t, err)

	var promptIDs []string
	for _, e := range entries {
		if e.Kind == ApprovalKindAgentPrompt {
			promptIDs = append(promptIDs, e.RefID)
		}
	}
	require.Equal(t, []string{"p-free"}, promptIDs,
		"被 SOP 会话与自动化运行覆盖的提示不再以第三行出现")
}

func TestListPendingRejectsZeroTenant(t *testing.T) {
	svc := newAggregateTestService(t)
	_, err := svc.ListPending(context.Background(), 0)
	require.Error(t, err)
	require.Contains(t, err.Error(), "租户")
}

// 智能体追问要带出完整问题与可答形式：标题只留短摘要，选项/自由文本原样给前端渲染。
func TestListPendingCarriesAskUserQuestion(t *testing.T) {
	question := "画像我只有读取权限，写不进去。要不要我改成记到墨星的「个人知识库」里，还是先只输出方案？"
	svc := NewApprovalService(&stubApprover{}, nil).WithAggregateSources(AggregateDeps{
		Prompts: aggPromptLister{prompts: []*types.AgentPrompt{{
			ID: "p-1", TenantID: 1, SessionID: "s1", Kind: types.AgentPromptKindAskUser,
			Request: types.JSON(`{"question":"` + question + `",` +
				`"options":["记到个人知识库","只输出方案"],"allow_free_text":true}`),
			Status: types.AgentPromptSuspended, CreatedAt: time.Now(),
		}}},
	})
	entries, err := svc.ListPending(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, entries, 1)

	e := entries[0]
	require.Equal(t, types.AgentPromptKindAskUser, e.PromptKind)
	require.Equal(t, question, e.Question, "完整问题不能被截断")
	require.True(t, strings.HasSuffix(e.Title, "…"), "标题只保留短摘要")
	require.Less(t, len([]rune(e.Title)), len([]rune(question)))
	require.Equal(t, []string{"记到个人知识库", "只输出方案"}, e.Options)
	require.True(t, e.AllowFreeText)
}

// 追问卡片带出来源会话标题，便于判断上下文；会话缺失时不影响待办列表。
func TestListPendingPromptCarriesSessionTitle(t *testing.T) {
	db := newAggregateAdapterDB(t)
	ctx := context.Background()
	require.NoError(t, db.Exec("CREATE TABLE sessions (id varchar(36), tenant_id integer, title text)").Error)
	require.NoError(t, db.Exec("INSERT INTO sessions (id, tenant_id, title) VALUES ('s1', 1, '个人知识库整理')").Error)
	require.NoError(t, db.Create(&types.AgentPrompt{
		TenantID: 1, SessionID: "s1", Kind: types.AgentPromptKindAskUser,
		Request: types.JSON(`{"question":"选哪个？"}`), Status: types.AgentPromptSuspended,
	}).Error)
	require.NoError(t, db.Create(&types.AgentPrompt{
		TenantID: 1, SessionID: "s-missing", Kind: types.AgentPromptKindAskUser,
		Request: types.JSON(`{"question":"选哪个？"}`), Status: types.AgentPromptSuspended,
	}).Error)

	svc := NewApprovalService(&stubApprover{}, nil).WithAggregateSources(AggregateDeps{
		Prompts: NewOpenPromptLister(db),
	})
	entries, err := svc.ListPending(ctx, 1)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	// 列表按随机 UUID 排序，按 SessionID 匹配断言避免顺序偶发失败。
	titlesBySession := map[string]string{}
	for _, e := range entries {
		titlesBySession[e.SessionID] = e.SessionTitle
	}
	require.Equal(t, "个人知识库整理", titlesBySession["s1"])
	require.Empty(t, titlesBySession["s-missing"], "会话查不到时留空，不阻断待办")
}

// 旧模块口径：工单审批与 MCP 授权没配问题文本时，标题要能说出「谁在请求」。
func TestListPendingToolApprovalTitle(t *testing.T) {
	svc := NewApprovalService(&stubApprover{}, nil).WithAggregateSources(AggregateDeps{
		Prompts: aggPromptLister{prompts: []*types.AgentPrompt{
			{ID: "p-1", TenantID: 1, Kind: types.AgentPromptKindToolApproval,
				Request: types.JSON(`{"service_name":"GitHub","mcp_tool_name":"create_issue"}`)},
			{ID: "p-2", TenantID: 1, Kind: types.AgentPromptKindMCPOAuth,
				Request: types.JSON(`{"service_name":"飞书"}`)},
		}},
	})
	entries, err := svc.ListPending(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	titles := []string{entries[0].Title, entries[1].Title}
	require.Contains(t, titles, "GitHub 调用待确认")
	require.Contains(t, titles, "飞书 授权待确认")
}

// ---- 执行 / 产出 / 进度汇总 ----

// newInsightTestService 组装一次带进度与产物的等待运行。
func newInsightTestService() *ApprovalService {
	now := time.Now()
	started := now.Add(-42 * time.Minute)
	def := types.SopDefinition{Nodes: []types.SopNode{
		{ID: "n1", Name: "信息采集", Type: types.SopNodeTypeAgent},
		{ID: "n2", Name: "方案生成", Type: types.SopNodeTypeAgent,
			ArtifactOutputs: []types.SopArtifactOutput{
				{Name: "方案报告", Path: "out/report.md", Required: true},
				{Name: "索引清单", Path: "out/index.csv", Required: true},
			}},
		{ID: "n3", Name: "校验", Type: types.SopNodeTypeAgent},
		{ID: "n4", Name: "验收关口", Type: types.SopNodeTypeApproval},
		{ID: "n5", Name: "归档", Type: types.SopNodeTypeAgent,
			ArtifactOutputs: []types.SopArtifactOutput{
				{Name: "归档报告", Path: "out/archive.md", Required: true},
			}},
	}}
	return NewApprovalService(&stubApprover{}, nil).WithAggregateSources(AggregateDeps{
		Runs: aggRunRepo{
			runs: []types.SopRun{{
				ID: "run1", TenantID: 1, Status: types.SopRunWaiting, ProjectID: "p1", ItemID: "i1",
				WorkflowSnapshot: def, StartedAt: &started,
			}},
			nodes: map[string][]types.SopNodeRun{"run1": {
				{TenantID: 1, RunID: "run1", NodeID: "n1", Status: types.SopNodeSucceeded},
				{TenantID: 1, RunID: "run1", NodeID: "n2", Status: types.SopNodeSucceeded},
				{TenantID: 1, RunID: "run1", NodeID: "n3", Status: types.SopNodeSucceeded},
				{TenantID: 1, RunID: "run1", NodeID: "n4", Status: types.SopNodeWaitingApproval,
					UpdatedAt: now.Add(-32 * time.Minute)},
				{TenantID: 1, RunID: "run1", NodeID: "n5", Status: types.SopNodePending},
			}},
			artifacts: map[string][]types.SopArtifact{"run1": {
				{ID: "a1", TenantID: 1, RunID: "run1", NodeID: "n2", Name: "调研摘要", Path: "./out/n2/summary.md"},
				{ID: "a2", TenantID: 1, RunID: "run1", NodeID: "n2", Name: "索引", Path: "out/n2/index.csv",
					KnowledgeID: "k1"},
			}},
		},
		Projects: aggProjectRepo{names: map[string]string{"p1": "核心项目"}},
		Items:    aggItemRepo{titles: map[string]string{"i1": "登录改造"}},
	})
}

// 单条待办要能自证：进度、产出件数、待入库数、缺失必需产物、运行时长。
func TestListPendingCarriesRunInsight(t *testing.T) {
	svc := newInsightTestService()
	entries, err := svc.ListPending(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, entries, 1)

	e := entries[0]
	require.Equal(t, "n4", e.NodeID)
	require.Equal(t, "验收关口", e.CurrentNode, "当前环节取等待节点名")
	require.Equal(t, 5, e.ProgressTotal, "总节点数取快照")
	require.Equal(t, 4, e.ProgressDone, "等待审批节点自身算已到达")
	require.Equal(t, 2, e.ArtifactCount)
	require.Equal(t, 1, e.PendingIngest, "只有未入库的那件计入待入库")
	require.Equal(t, 1, e.MissingArtifact, "已执行节点里只缺 out/report.md，审批后的归档节点不参与缺失统计")
	require.NotNil(t, e.RunStartedAt)
	require.GreaterOrEqual(t, e.RunDurationMinutes, 41, "已跑约 42 分钟")
	require.Equal(t, "p1", e.ProjectID)
	require.Equal(t, "i1", e.ItemID)
}

// 产物落库路径按节点隔离（out/<node_id>/x），比对快照声明路径（out/x）时要按同一布局；
// 带 "./" 前缀时也不能判成两份。
func TestRunInsightMatchesScopedArtifactPath(t *testing.T) {
	svc := newInsightTestService()
	entries, err := svc.ListPending(context.Background(), 1)
	require.NoError(t, err)
	// 快照声明 out/index.csv，落库为 out/n2/index.csv，若未按节点隔离会被误判缺失
	require.Equal(t, 1, entries[0].MissingArtifact,
		"只有真的没产的 out/report.md 算缺失")
}

// 历史运行产物未按节点隔离（直接落 out/x）时也要能对上，不误报缺失。
func TestRunInsightMatchesLegacyUnscopedArtifactPath(t *testing.T) {
	svc := newInsightTestService()
	repo := svc.aggregates.Runs.(aggRunRepo)
	repo.artifacts = map[string][]types.SopArtifact{"run1": {
		{ID: "a1", TenantID: 1, RunID: "run1", NodeID: "n2", Name: "调研摘要", Path: "out/summary.md"},
		{ID: "a2", TenantID: 1, RunID: "run1", NodeID: "n2", Name: "索引", Path: "out/index.csv"},
	}}
	svc.aggregates.Runs = repo
	entries, err := svc.ListPending(context.Background(), 1)
	require.NoError(t, err)
	require.Equal(t, 1, entries[0].MissingArtifact,
		"out/index.csv 以未隔离路径存在，仍算已产出")
}

// 顶部汇总：口径必须与列表同源（条数一致、运行/事项/项目去重）。
func TestSummarizeMatchesListPending(t *testing.T) {
	svc := newInsightTestService()
	entries, err := svc.ListPending(context.Background(), 1)
	require.NoError(t, err)

	sum, err := svc.Summarize(context.Background(), 1)
	require.NoError(t, err)
	require.Equal(t, len(entries), sum.PendingTotal)
	require.Equal(t, 1, sum.KindCounts[ApprovalKindSOP])
	require.Equal(t, 1, sum.RunCount)
	require.Equal(t, 1, sum.ItemCount)
	require.Equal(t, 1, sum.ProjectCount)
	require.Equal(t, 1, sum.WaitingNodeCount)
	require.Equal(t, 2, sum.ArtifactTotal)
	require.Equal(t, 1, sum.PendingIngest)
	require.Equal(t, 1, sum.MissingArtifact)
	require.Equal(t, 4, sum.ProgressDone)
	require.Equal(t, 5, sum.ProgressTotal)
	require.InDelta(t, 80.0, sum.ProgressPercent, 0.01)
	require.GreaterOrEqual(t, sum.AvgRunMinutes, 41)
	require.NotNil(t, sum.OldestWaitingSince)
}

// 同一次运行挂两个等待节点：汇总里的产出/进度不能重复计数。
func TestSummarizeDedupesPerRun(t *testing.T) {
	now := time.Now()
	def := types.SopDefinition{Nodes: []types.SopNode{
		{ID: "n1", Name: "确认 A", Type: types.SopNodeTypeApproval},
		{ID: "n2", Name: "确认 B", Type: types.SopNodeTypeApproval},
	}}
	svc := NewApprovalService(&stubApprover{}, nil).WithAggregateSources(AggregateDeps{
		Runs: aggRunRepo{
			runs: []types.SopRun{{
				ID: "run1", TenantID: 1, Status: types.SopRunWaiting, WorkflowSnapshot: def,
			}},
			nodes: map[string][]types.SopNodeRun{"run1": {
				{TenantID: 1, RunID: "run1", NodeID: "n1", Status: types.SopNodeWaitingApproval, UpdatedAt: now},
				{TenantID: 1, RunID: "run1", NodeID: "n2", Status: types.SopNodeWaitingApproval, UpdatedAt: now},
			}},
			artifacts: map[string][]types.SopArtifact{"run1": {
				{ID: "a1", TenantID: 1, RunID: "run1", Name: "x", Path: "out/x.md"},
			}},
		},
	})
	entries, err := svc.ListPending(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, entries, 2, "两个关口各占一行")

	sum, err := svc.Summarize(context.Background(), 1)
	require.NoError(t, err)
	require.Equal(t, 2, sum.PendingTotal)
	require.Equal(t, 1, sum.RunCount, "同一运行只算一次波及")
	require.Equal(t, 1, sum.ArtifactTotal, "产物按运行只统计一次，不随节点数翻倍")
	require.Equal(t, 2, sum.ProgressTotal, "进度按运行算一次")
	require.Equal(t, 2, sum.WaitingNodeCount)
}

// 空待办：汇总返回零值而不是报错或 nil。
func TestSummarizeEmpty(t *testing.T) {
	svc := NewApprovalService(&stubApprover{}, nil)
	sum, err := svc.Summarize(context.Background(), 1)
	require.NoError(t, err)
	require.Equal(t, 0, sum.PendingTotal)
	require.Nil(t, sum.OldestWaitingSince)
	require.InDelta(t, 0.0, sum.ProgressPercent, 0.01)
}
