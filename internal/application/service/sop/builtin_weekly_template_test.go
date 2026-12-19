package sop

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service/sop/engine"
	"github.com/Tencent/WeKnora/internal/types"
)

// 内置周期模板《周度项目巡检》改造后必须适配事项流程：
// 必填参数已去掉（scope/period/focus 均可选带默认），归档动作使用 auto 自动解析事项/项目知识库。
func TestWeeklyInspectionBuiltinTemplateFitsItemFlow(t *testing.T) {
	raw, err := os.ReadFile("../../../../migrations/versioned/000204_sop_retire_trigger_task.up.sql")
	require.NoError(t, err)
	m := regexp.MustCompile(`(?s)SET definition = '(\{.*\})',\n    updated_at`).FindSubmatch(raw)
	require.NotEmpty(t, m, "迁移里应包含模板定义 JSON")
	var def types.SopDefinition
	require.NoError(t, json.Unmarshal(m[1], &def))
	types.NormalizeSopDefinition(&def)
	require.Len(t, def.Nodes, 3)
	require.Len(t, def.Edges, 2)
	require.Len(t, def.InputParams, 3)
	for _, p := range def.InputParams {
		require.False(t, p.Required, "参数 %s 不应阻塞事项运行", p.Key)
		require.NotEmpty(t, p.Default, "参数 %s 应有默认值", p.Key)
	}
	archive := def.Nodes[1]
	require.Equal(t, types.SopNodeTypeAction, archive.Type)
	require.Equal(t, types.SopActionTypeKBIngest, archive.Action.Type)
	require.Equal(t, "auto", archive.Action.KBIngest.KBID)
	require.Empty(t, engine.ValidateDefinition(&def, false), "内置模板应可直接从事项运行")
}

// input_params 缺必填不再阻塞运行：有默认值补默认，没默认值留空传递。
func TestResolveRunInputInputParamsNonBlocking(t *testing.T) {
	def := &types.SopDefinition{
		InputParams: []types.SopInputParam{
			{Key: "period", Default: "本周"},
			{Key: "need_manual", Required: true},
			{Key: "count", Type: "number"},
		},
		// 旧 input_schema 的必填校验保持不变
		InputSchema: []string{"legacy_key"},
	}
	// input_params 缺项不报错、默认值补齐
	resolved, err := ResolveRunInput(def, map[string]any{"legacy_key": "v"}, nil)
	require.NoError(t, err)
	require.Equal(t, "本周", resolved["period"])
	require.NotContains(t, resolved, "need_manual", "缺必填不阻塞，留空由占位符渲染为空")

	// number 类型做归一
	resolved, err = ResolveRunInput(def, map[string]any{"legacy_key": "v", "count": "12"}, nil)
	require.NoError(t, err)
	require.Equal(t, float64(12), resolved["count"])

	// 旧 input_schema 仍必填
	_, err = ResolveRunInput(def, map[string]any{}, nil)
	require.ErrorIs(t, err, ErrSopRunInputMissing)
	require.Contains(t, err.Error(), "legacy_key")
}

// 事项定时轮次（CreatedBy=system、无显式参数）：kb_ingest auto 解析项目 KB，notify 回落事项负责人。
func TestActionAutoKBAndItemOwnerFallback(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&types.SopProject{}, &types.SopItem{}, &types.SopConnectionCredential{}))

	ctx := context.Background()
	proj := &types.SopProject{TenantID: 1, Name: "P", Code: "TP", KBID: "kb-project"}
	require.NoError(t, repository.NewSopProjectRepo(db).Create(ctx, proj))
	item := &types.SopItem{
		TenantID: 1, ProjectID: proj.ID, No: "TP-1", Title: "周度巡检",
		Status: types.SopItemStatusClosed, KBID: "", ScheduleOwner: "owner-u",
		ScheduleStatus: types.SopItemScheduleEnabled, ScheduleMode: types.SopTriggerModeCron,
		ScheduleCron: "0 9 * * 1", ScheduleTimezone: "Asia/Shanghai",
	}
	require.NoError(t, repository.NewSopItemRepo(db).Create(ctx, item))

	ws := t.TempDir()
	inputsDir := filepath.Join(ws, "inputs")
	require.NoError(t, os.MkdirAll(filepath.Join(inputsDir, "inspect"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(inputsDir, "inspect", "report.md"), []byte("# 巡检"), 0o644))

	kn := &stubKnowledge{}
	notifier := &capturingNotifier{}
	svc := NewActionService(ActionDeps{
		Items: repository.NewSopItemRepo(db), Projects: repository.NewSopProjectRepo(db),
		Knowledge: kn, Notify: notifier,
	})
	run := &types.SopRun{
		ID: "run-sched", TenantID: 1, ProjectID: proj.ID, ItemID: item.ID,
		TriggerKind: types.SopRunTriggerItemSchedule, CreatedBy: systemTriggerUser,
		Input: map[string]any{"scope": "销售部", "period": "本周"},
	}
	out, err := svc.ExecuteAction(ctx, actionReq(run, &types.SopNodeAction{
		Type: types.SopActionTypeKBIngest,
		KBIngest: &types.SopActionKBIngest{
			KBID: "auto", Title: "巡检报告", File: "report.md",
		},
	}, ws, inputsDir))
	require.NoError(t, err)
	require.Equal(t, types.SopGatePass, out.GateResult)
	require.Equal(t, []string{"kb-project"}, kn.kbIDs, "事项未绑 KB 时回落项目 KB")

	out, err = svc.ExecuteAction(ctx, actionReq(run, &types.SopNodeAction{
		Type: types.SopActionTypeNotify,
		Notify: &types.SopActionNotify{
			Title: "巡检完成 {{input.period}}", Body: "范围：{{input.scope}}", Channel: "inapp",
		},
	}, t.TempDir(), ""))
	require.NoError(t, err)
	require.Equal(t, types.SopGatePass, out.GateResult)
	require.Len(t, notifier.got, 1)
	require.Equal(t, "owner-u", notifier.got[0].UserID, "系统定时轮次的通知应收敛到事项定时负责人")
}
