package sop

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
)

// newAssistantTestDB 建 sqlite :memory: 测试库（单连接，与 run/item 测试同口径）。
func newAssistantTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(
		&types.SopProject{}, &types.SopItem{}, &types.SopItemAttachment{},
		&types.SopItemClarification{}, &types.SopItemActivity{},
		&types.SopTemplate{}, &types.SopTemplateRevision{},
		&types.SopRun{}, &types.SopNodeRun{}, &types.SopArtifact{},
	))
	require.NoError(t, db.Exec(
		"CREATE UNIQUE INDEX IF NOT EXISTS ux_sop_node_runs_run_node ON sop_node_runs(run_id, node_id)",
	).Error)
	return db
}

// newAssistantTestService 用真实仓储 + 真实 ItemService/RunService 组装门面。
func newAssistantTestService(t *testing.T) (*Assistant, *gorm.DB) {
	t.Helper()
	db := newAssistantTestDB(t)
	projects := repository.NewSopProjectRepo(db)
	items := repository.NewSopItemRepo(db)
	extras := repository.NewSopItemExtraRepo(db)
	runs := repository.NewSopRunRepo(db)
	templates := repository.NewSopTemplateRepo(db)
	itemSvc := NewItemService(projects, items, extras, runs)
	runSvc := NewRunService(templates, runs, projects, items)
	return NewAssistant(projects, templates, runs, runSvc, itemSvc), db
}

// seedAssistantTemplate 建模板；publish=true 时发布成已发布态（单 agent 节点）。
func seedAssistantTemplate(t *testing.T, db *gorm.DB, tenantID uint64, projectID, name string, publish bool) *types.SopTemplate {
	t.Helper()
	ctx := context.Background()
	repo := repository.NewSopTemplateRepo(db)
	tpl := &types.SopTemplate{
		TenantID: tenantID, ProjectID: projectID, Name: name,
		Definition: types.SopDefinition{Nodes: []types.SopNode{{
			ID: "n1", Name: "实现", Type: "agent",
			Executor: types.SopNodeExecutor{Kind: "platform_agent", AgentID: "a"},
		}}},
	}
	require.NoError(t, repo.Create(ctx, tpl))
	if publish {
		_, err := repo.Publish(ctx, tenantID, tpl.ID, "u1")
		require.NoError(t, err)
		got, err := repo.GetByID(ctx, tenantID, tpl.ID)
		require.NoError(t, err)
		return got
	}
	return tpl
}

// ListProjects 只返回本租户项目：跨租户行由仓储 tenant_id 条件挡住。
func TestAssistantListProjectsScopesTenant(t *testing.T) {
	a, db := newAssistantTestService(t)
	ctx := context.Background()
	repo := repository.NewSopProjectRepo(db)

	require.NoError(t, repo.Create(ctx, &types.SopProject{TenantID: 1, Name: "甲项目", Code: "A1"}))
	require.NoError(t, repo.Create(ctx, &types.SopProject{TenantID: 1, Name: "乙项目", Code: "B1"}))
	require.NoError(t, repo.Create(ctx, &types.SopProject{TenantID: 2, Name: "别家项目", Code: "X1"}))

	got, err := a.ListProjects(ctx, 1)
	require.NoError(t, err)
	require.Len(t, got, 2, "只应返回租户 1 的两个项目")
	names := []string{got[0].Name, got[1].Name}
	require.ElementsMatch(t, []string{"甲项目", "乙项目"}, names)
	require.Equal(t, "A1", got[0].Code)

	other, err := a.ListProjects(ctx, 2)
	require.NoError(t, err)
	require.Len(t, other, 1)
	require.Equal(t, "别家项目", other[0].Name)
}

// ListTemplates 只返回已发布模板：草稿/归档不进工具可选项。
func TestAssistantListTemplatesOnlyPublished(t *testing.T) {
	a, db := newAssistantTestService(t)
	ctx := context.Background()
	proj := &types.SopProject{TenantID: 1, Name: "P", Code: "TP"}
	require.NoError(t, repository.NewSopProjectRepo(db).Create(ctx, proj))

	published := seedAssistantTemplate(t, db, 1, proj.ID, "已发布流程", true)
	seedAssistantTemplate(t, db, 1, proj.ID, "草稿流程", false)

	got, err := a.ListTemplates(ctx, 1, proj.ID)
	require.NoError(t, err)
	require.Len(t, got, 1, "草稿模板不应对工具可见")
	require.Equal(t, published.ID, got[0].ID)
	require.Equal(t, "已发布流程", got[0].Name)
	require.Equal(t, proj.ID, got[0].ProjectID)
}

// 空标题建事项 → ErrSopItemTitleRequired（哨兵原样透传，工具侧按 errors.Is 分支）。
func TestAssistantCreateItemRequiresTitle(t *testing.T) {
	a, _ := newAssistantTestService(t)
	ctx := context.Background()

	_, err := a.CreateItem(ctx, 1, "u1", "any-project", CreateItemInput{Title: "   "})
	require.ErrorIs(t, err, ErrSopItemTitleRequired)
}

// 正常建事项：门面只做转发，编号/默认状态仍由 ItemService 决定。
func TestAssistantCreateItemForwards(t *testing.T) {
	a, db := newAssistantTestService(t)
	ctx := context.Background()
	proj := &types.SopProject{TenantID: 1, Name: "P", Code: "TP"}
	require.NoError(t, repository.NewSopProjectRepo(db).Create(ctx, proj))

	it, err := a.CreateItem(ctx, 1, "u1", proj.ID, CreateItemInput{Title: "需求 A"})
	require.NoError(t, err)
	require.Equal(t, "TP-1", it.No)
	require.Equal(t, types.SopItemStatusBacklog, it.Status)
}

// 未发布模板发起运行 → ErrSopTemplateUnpublished。
func TestAssistantStartRunRejectsUnpublishedTemplate(t *testing.T) {
	a, db := newAssistantTestService(t)
	ctx := context.Background()
	draft := seedAssistantTemplate(t, db, 1, "", "草稿流程", false)

	_, err := a.StartRun(ctx, 1, "u1", CreateRunInput{TemplateID: draft.ID})
	require.ErrorIs(t, err, ErrSopTemplateUnpublished)
}

// 终态事项发起运行 → ErrSopItemTerminalRun（引擎不会把 done/closed 联成 in_progress）。
func TestAssistantStartRunRejectsTerminalItem(t *testing.T) {
	a, db := newAssistantTestService(t)
	ctx := context.Background()
	proj := &types.SopProject{TenantID: 1, Name: "P", Code: "TP"}
	require.NoError(t, repository.NewSopProjectRepo(db).Create(ctx, proj))
	tpl := seedAssistantTemplate(t, db, 1, proj.ID, "已发布流程", true)

	item := &types.SopItem{
		TenantID: 1, ProjectID: proj.ID, No: "TP-1", Title: "已完成事项",
		Status: types.SopItemStatusDone,
	}
	require.NoError(t, repository.NewSopItemRepo(db).Create(ctx, item))

	_, err := a.StartRun(ctx, 1, "u1", CreateRunInput{TemplateID: tpl.ID, ItemID: item.ID})
	require.ErrorIs(t, err, ErrSopItemTerminalRun)
}

// 正常发起运行 + GetRun 视图：状态、节点快照与产物条数都从仓储读出。
func TestAssistantStartRunAndGetRunView(t *testing.T) {
	a, db := newAssistantTestService(t)
	ctx := context.Background()
	proj := &types.SopProject{TenantID: 1, Name: "P", Code: "TP"}
	require.NoError(t, repository.NewSopProjectRepo(db).Create(ctx, proj))
	tpl := seedAssistantTemplate(t, db, 1, proj.ID, "已发布流程", true)

	run, err := a.StartRun(ctx, 1, "u1", CreateRunInput{TemplateID: tpl.ID})
	require.NoError(t, err)
	require.Equal(t, types.SopRunQueued, run.Status)

	runRepo := repository.NewSopRunRepo(db)
	require.NoError(t, runRepo.CreateNodeRun(ctx, &types.SopNodeRun{
		TenantID: 1, RunID: run.ID, NodeID: "n1", Status: types.SopNodeRunning,
	}))
	require.NoError(t, runRepo.CreateArtifact(ctx, &types.SopArtifact{
		TenantID: 1, RunID: run.ID, NodeID: "n1", Name: "out.md", Path: "out.md",
	}))

	view, err := a.GetRun(ctx, 1, run.ID)
	require.NoError(t, err)
	require.Equal(t, run.ID, view.ID)
	require.Equal(t, types.SopRunQueued, view.Status)
	require.Len(t, view.Nodes, 1)
	require.Equal(t, "n1", view.Nodes[0].NodeID)
	require.Equal(t, types.SopNodeRunning, view.Nodes[0].Status)
	require.Equal(t, 1, view.Artifacts)
}

// 运行不存在时 GetRun 报错（不降级成空视图，免得工具把「不存在」答成「没进展」）。
func TestAssistantGetRunPropagatesNotFound(t *testing.T) {
	a, _ := newAssistantTestService(t)
	_, err := a.GetRun(context.Background(), 1, "missing-run")
	require.Error(t, err)
}

// ListRuns 按状态过滤并默认限条。
func TestAssistantListRunsFiltersByStatus(t *testing.T) {
	a, db := newAssistantTestService(t)
	ctx := context.Background()
	proj := &types.SopProject{TenantID: 1, Name: "P", Code: "TP"}
	require.NoError(t, repository.NewSopProjectRepo(db).Create(ctx, proj))
	tpl := seedAssistantTemplate(t, db, 1, proj.ID, "已发布流程", true)

	runRepo := repository.NewSopRunRepo(db)
	queued, err := a.StartRun(ctx, 1, "u1", CreateRunInput{TemplateID: tpl.ID})
	require.NoError(t, err)
	failed := &types.SopRun{
		TenantID: 1, ProjectID: proj.ID, TemplateID: tpl.ID,
		Status: types.SopRunFailed, WorkflowSnapshot: types.SopDefinition{},
	}
	require.NoError(t, runRepo.CreateRun(ctx, failed))

	got, err := a.ListRuns(ctx, 1, proj.ID, "", types.SopRunQueued, 0)
	require.NoError(t, err)
	require.Len(t, got, 1, "status 过滤只应留下 queued 那条")
	require.Equal(t, queued.ID, got[0].ID)
	require.Equal(t, tpl.ID, got[0].TemplateID)

	all, err := a.ListRuns(ctx, 1, proj.ID, "", "", 0)
	require.NoError(t, err)
	require.Len(t, all, 2)
}
