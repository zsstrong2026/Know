package sop

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/approvalnotice"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type reminderPush struct {
	tenantID uint64
	userID   string
	text     string
	ref      types.PushRef
}

type fakeReminderPusher struct {
	calls []reminderPush
	err   error
}

func (f *fakeReminderPusher) PushApprovalToUser(
	_ context.Context, tenantID uint64, userID, text string, ref types.PushRef,
) error {
	f.calls = append(f.calls, reminderPush{tenantID: tenantID, userID: userID, text: text, ref: ref})
	return f.err
}

// fakeSentChecker 把已推送记录存在内存，模拟 im_push_log 的 sent 审计。
type fakeSentChecker struct {
	sent map[string]bool
}

func (f *fakeSentChecker) HasSentApproval(
	_ context.Context, tenantID uint64, ownerID, sourceType, sourceID, text string,
) (bool, error) {
	key := reminderKey(tenantID, ownerID, sourceType, sourceID, text)
	return f.sent[key], nil
}

func reminderKey(tenantID uint64, ownerID, sourceType, sourceID, text string) string {
	return sourceType + "|" + sourceID + "|" + ownerID + "|" + text
}

func TestApprovalReminderScansThreeSourcesAndSkipsSent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.SopRun{}, &types.SopNodeRun{}, &types.AgentPrompt{}, &types.Session{},
		&types.Automation{}, &types.AutomationRun{},
	))

	now := time.Now()
	def := types.SopDefinition{Nodes: []types.SopNode{{
		ID: "n1", Name: "方案确认", Type: types.SopNodeTypeApproval,
		ApproverUserIDs: []string{"u-approver"},
	}}}
	run := &types.SopRun{
		ID: "run1", TenantID: 7, Status: types.SopRunWaiting, CreatedBy: "u-creator",
		WorkflowSnapshot: def,
	}
	require.NoError(t, db.Create(run).Error)
	require.NoError(t, db.Create(&types.SopNodeRun{
		RunID: "run1", NodeID: "n1", Status: types.SopNodeWaitingApproval,
	}).Error)

	// 普通智能体挂起（web 会话）：应推送。
	require.NoError(t, db.Create(&types.AgentPrompt{
		ID: "p1", TenantID: 7, UserID: "web_user:u-chat", SessionID: "s-chat",
		Kind: types.AgentPromptKindAskUser, Request: types.JSON(`{"question":"用哪个方案？"}`),
		Status: types.AgentPromptSuspended, CreatedAt: now,
	}).Error)
	// Session 的 BeforeCreate 会重写 ID，测试用 SkipHooks 固定会话 id 与提示对齐。
	require.NoError(t, db.Session(&gorm.Session{SkipHooks: true}).Create(&types.Session{
		ID: "s-chat", TenantID: 7, Kind: "", Description: "",
	}).Error)
	// 自动化会话里的提示与 SOP 节点提示由各自事件推送覆盖，巡检应跳过。
	require.NoError(t, db.Create(&types.AgentPrompt{
		ID: "p-auto", TenantID: 7, UserID: "web_user:u-auto", SessionID: "s-auto",
		Kind: types.AgentPromptKindToolApproval, Status: types.AgentPromptSuspended, CreatedAt: now,
	}).Error)
	require.NoError(t, db.Session(&gorm.Session{SkipHooks: true}).Create(&types.Session{
		ID: "s-auto", TenantID: 7, Kind: types.SessionKindAutomation,
	}).Error)
	require.NoError(t, db.Create(&types.AgentPrompt{
		ID: "p-sop", TenantID: 7, UserID: "web_user:u-creator", SessionID: "s-sop",
		Kind: types.AgentPromptKindAskUser, Status: types.AgentPromptSuspended, CreatedAt: now,
	}).Error)
	require.NoError(t, db.Session(&gorm.Session{SkipHooks: true}).Create(&types.Session{
		ID: "s-sop", TenantID: 7, Description: types.SOPSessionMarker + "run=run1 node=n1",
	}).Error)

	// 自动化待审批运行：应推送。
	require.NoError(t, db.Create(&types.Automation{
		ID: "auto1", TenantID: 7, OwnerUserID: "u-auto", Name: "周报生成",
		Instruction: "生成周报", Trigger: types.AutomationTrigger{Type: "cron", Expr: "0 9 * * *"},
	}).Error)
	require.NoError(t, db.Create(&types.AutomationRun{
		ID: "ar1", TenantID: 7, AutomationID: "auto1", Status: types.AutomationRunAwaitingApproval,
	}).Error)

	pusher := &fakeReminderPusher{}
	sent := &fakeSentChecker{sent: map[string]bool{}}
	svc := NewApprovalReminderService(ApprovalReminderDeps{DB: db, Pusher: pusher, Sent: sent})
	require.NoError(t, svc.RunOnce(context.Background(), now))

	byUser := map[string]reminderPush{}
	for _, c := range pusher.calls {
		byUser[c.userID] = c
	}
	require.Len(t, pusher.calls, 3, "SOP/普通挂起/自动化各一条，自动化与SOP内部提示不重复")

	sopPush, ok := byUser["u-approver"]
	require.True(t, ok, "SOP 指定审批人必须收到")
	require.Equal(t, approvalnotice.SOPApprovalText("方案确认", "run1"), sopPush.text)
	require.Equal(t, types.PushRef{SourceType: "sop_run", SourceID: "run1"}, sopPush.ref)

	chatPush, ok := byUser["u-chat"]
	require.True(t, ok, "普通智能体挂起必须收到")
	require.Contains(t, chatPush.text, "用哪个方案？")
	require.Equal(t, types.PushRef{SourceType: "agent_prompt", SourceID: "p1"}, chatPush.ref)

	autoPush, ok := byUser["u-auto"]
	require.True(t, ok, "自动化负责人必须收到")
	require.Contains(t, autoPush.text, "周报生成")
	require.Equal(t, types.PushRef{SourceType: "automation_run", SourceID: "ar1"}, autoPush.ref)
	_, duplicated := byUser["u-creator"]
	require.False(t, duplicated, "SOP 内部提示不得被巡检重复推送")

	// 模拟推送审计落库后，第二轮巡检不再重复提醒。
	for _, c := range pusher.calls {
		sent.sent[reminderKey(c.tenantID, c.userID, c.ref.SourceType, c.ref.SourceID, c.text)] = true
	}
	pusher.calls = nil
	require.NoError(t, svc.RunOnce(context.Background(), now))
	require.Empty(t, pusher.calls)
}

func TestApprovalReminderFallsBackToCreatorAndSkipsSystem(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.SopRun{}, &types.SopNodeRun{}, &types.AgentPrompt{}, &types.Session{},
		&types.Automation{}, &types.AutomationRun{},
	))

	def := types.SopDefinition{Nodes: []types.SopNode{{ID: "n1", Name: "方案确认", Type: types.SopNodeTypeApproval}}}
	require.NoError(t, db.Create(&types.SopRun{
		ID: "run2", TenantID: 7, Status: types.SopRunWaiting, CreatedBy: "u-creator", WorkflowSnapshot: def,
	}).Error)
	require.NoError(t, db.Create(&types.SopNodeRun{
		RunID: "run2", NodeID: "n1", Status: types.SopNodeWaitingApproval,
	}).Error)
	require.NoError(t, db.Create(&types.SopRun{
		ID: "run3", TenantID: 7, Status: types.SopRunWaiting, CreatedBy: "system", WorkflowSnapshot: def,
	}).Error)
	require.NoError(t, db.Create(&types.SopNodeRun{
		RunID: "run3", NodeID: "n1", Status: types.SopNodeWaitingApproval,
	}).Error)

	pusher := &fakeReminderPusher{}
	svc := NewApprovalReminderService(ApprovalReminderDeps{DB: db, Pusher: pusher, Sent: &fakeSentChecker{}})
	require.NoError(t, svc.RunOnce(context.Background(), time.Now()))

	require.Len(t, pusher.calls, 1)
	require.Equal(t, "u-creator", pusher.calls[0].userID)
	require.True(t, strings.HasPrefix(pusher.calls[0].text, "⏳ SOP 待审批："))
}
