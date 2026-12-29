package sop

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// newHistoryTestDB 建一张最小库：会话、事项活动与自动化运行用裸表，
// 避免把整套业务模型的关联表都迁进来。
func newHistoryTestDB(t *testing.T) *ApprovalService {
	t.Helper()
	db := newAggregateAdapterDB(t)
	stmts := []string{
		`CREATE TABLE sessions (id varchar(36), tenant_id integer, title text, kind varchar(32), description text)`,
		`CREATE TABLE sop_projects (id varchar(36), tenant_id integer, name text)`,
		`CREATE TABLE sop_items (id varchar(36), tenant_id integer, project_id varchar(36), title text)`,
		`CREATE TABLE sop_item_activities (id varchar(36), tenant_id integer, item_id varchar(36), kind varchar(16),
			actor varchar(200), action varchar(100), detail text, created_at timestamp)`,
	}
	for _, stmt := range stmts {
		require.NoError(t, db.Exec(stmt).Error)
	}
	return NewApprovalService(&stubApprover{}, nil).WithAggregateSources(AggregateDeps{DB: db})
}

func TestListHistoryAggregatesResolvedRecords(t *testing.T) {
	svc := newHistoryTestDB(t)
	db := svc.aggregates.DB
	ctx := context.Background()
	now := time.Now()
	resolved := now.Add(-10 * time.Minute)

	require.NoError(t, db.Exec(`INSERT INTO sessions (id, tenant_id, title, kind, description) VALUES
		('s-chat', 1, '询问是否知道我的名字', 'assistant_voice', ''),
		('s-sop', 1, 'SOP 会话', '', '[SOP] run=r1 node=n1'),
		('s-auto', 1, '自动化会话', 'automation', '')`).Error)
	require.NoError(t, db.Exec(`INSERT INTO sop_projects (id, tenant_id, name) VALUES ('p1', 1, '核心项目')`).Error)
	require.NoError(t, db.Exec(`INSERT INTO sop_items (id, tenant_id, project_id, title) VALUES ('i1', 1, 'p1', '方案评审')`).Error)
	require.NoError(t, db.Exec(`INSERT INTO sop_item_activities (id, tenant_id, item_id, kind, actor, action, detail, created_at)
		VALUES ('a1', 1, 'i1', 'business', 'web_user:u1', 'approve', '同意发布', ?),
		       ('a2', 1, 'i1', 'business', 'web_user:u1', 'launch', '启动运行', ?)`, resolved, resolved).Error)
	require.NoError(t, db.Create(&types.Automation{
		ID: "auto1", TenantID: 1, OwnerUserID: "u1", Name: "周报生成", Instruction: "写周报",
		AccessLevel: types.AssistantAccessAutoWrite,
	}).Error)
	require.NoError(t, db.Create(&types.AutomationRun{
		ID: "run1", AutomationID: "auto1", TenantID: 1, Status: types.AutomationRunSucceeded,
		SessionID: "s-auto", PendingPromptID: "p-auto",
		ScheduledAt: resolved, TriggerKind: types.AutomationRunManual,
	}).Error)

	prompts := []*types.AgentPrompt{
		// 普通会话：已答复且成功 → 进入历史
		{ID: "p-ask", TenantID: 1, SessionID: "s-chat", Kind: types.AgentPromptKindAskUser,
			Request:  types.JSON(`{"question":"要不要记到个人知识库？","options":["记到个人知识库","先不用了"]}`),
			Response: types.JSON(`{"selected":["记到个人知识库"]}`), Status: types.AgentPromptDone,
			ResolvedAt: &resolved, CreatedAt: now.Add(-time.Hour)},
		// 普通会话：答复后恢复失败 → 进入历史并带失败原因
		{ID: "p-fail", TenantID: 1, SessionID: "s-chat", Kind: types.AgentPromptKindAskUser,
			Request:  types.JSON(`{"question":"画像写不进去，要不要改记到个人知识库？","options":["记到个人知识库"]}`),
			Response: types.JSON(`{"selected":["记到个人知识库"]}`), Status: types.AgentPromptFailed,
			CloseReason: "the run resuming after this prompt was interrupted before the tool ran",
			ResolvedAt:  &resolved, CreatedAt: now.Add(-2 * time.Hour)},
		// 页面自动化与 SOP/自动化会话里的提示不进入历史
		{ID: "p-page", TenantID: 1, SessionID: "s-chat", Kind: types.AgentPromptKindPageAction,
			Status: types.AgentPromptDone, ResolvedAt: &resolved},
		{ID: "p-sop", TenantID: 1, SessionID: "s-sop", Kind: types.AgentPromptKindAskUser,
			Status: types.AgentPromptDone, ResolvedAt: &resolved},
		{ID: "p-auto", TenantID: 1, SessionID: "s-auto", Kind: types.AgentPromptKindToolApproval,
			Response: types.JSON(`{"approved":true}`), Status: types.AgentPromptDone, ResolvedAt: &resolved},
	}
	for _, p := range prompts {
		require.NoError(t, db.Create(p).Error)
	}

	entries, err := svc.ListHistory(ctx, 1, "", 50)
	require.NoError(t, err)
	require.Len(t, entries, 4, "两条普通会话提示 + SOP 决定 + 自动化审批")

	byKind := map[string][]ApprovalHistoryEntry{}
	for _, e := range entries {
		byKind[e.Kind] = append(byKind[e.Kind], e)
	}
	require.Len(t, byKind[ApprovalKindAgentPrompt], 2)
	require.Len(t, byKind[ApprovalKindSOP], 1)
	require.Len(t, byKind[ApprovalKindAutomation], 1)

	for _, e := range byKind[ApprovalKindAgentPrompt] {
		require.Equal(t, "询问是否知道我的名字", e.SessionTitle)
		require.Contains(t, e.Answer, "记到个人知识库")
		if e.RefID == "p-fail" {
			require.Equal(t, "failed", e.Outcome)
			require.Contains(t, e.CloseReason, "interrupted before the tool ran")
		} else {
			require.Equal(t, "answered", e.Outcome)
		}
	}
	sopEntry := byKind[ApprovalKindSOP][0]
	require.Equal(t, "approved", sopEntry.Outcome)
	require.Equal(t, "同意发布", sopEntry.Answer)
	require.Equal(t, "方案评审", sopEntry.Title)
	require.Equal(t, "核心项目", sopEntry.ProjectName)

	autoEntry := byKind[ApprovalKindAutomation][0]
	require.Equal(t, "approved", autoEntry.Outcome)
	require.Equal(t, "周报生成", autoEntry.Title)
	require.Equal(t, "已批准", autoEntry.Answer)
}

func TestListHistoryFiltersByKindAndTenant(t *testing.T) {
	svc := newHistoryTestDB(t)
	db := svc.aggregates.DB
	now := time.Now()
	require.NoError(t, db.Create(&types.AgentPrompt{
		ID: "p-1", TenantID: 1, SessionID: "s1", Kind: types.AgentPromptKindAskUser,
		Status: types.AgentPromptDone, ResolvedAt: &now, CreatedAt: now,
	}).Error)
	require.NoError(t, db.Create(&types.AgentPrompt{
		ID: "p-2", TenantID: 2, SessionID: "s2", Kind: types.AgentPromptKindAskUser,
		Status: types.AgentPromptDone, ResolvedAt: &now, CreatedAt: now,
	}).Error)

	entries, err := svc.ListHistory(context.Background(), 1, ApprovalKindAgentPrompt, 50)
	require.NoError(t, err)
	require.Len(t, entries, 1, "只返回本租户、指定类型")
	require.Equal(t, "p-1", entries[0].RefID)

	_, err = svc.ListHistory(context.Background(), 0, "", 50)
	require.Error(t, err, "缺租户必须报错")
}
