package sop

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service/sop/engine"
	"github.com/Tencent/WeKnora/internal/types"
)

func newActionTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&types.SopConnectionCredential{}))
	return db
}

func actionReq(run *types.SopRun, action *types.SopNodeAction, ws, inputs string) engine.ActionRequest {
	return engine.ActionRequest{
		Run:           run,
		Node:          &types.SopNode{ID: "act", Name: "动作", Type: types.SopNodeTypeAction, Action: action},
		WorkspaceRoot: ws, InputsDir: inputs,
	}
}

// HTTP 动作：请求成功写 evidence（脱敏摘要 + 外部单号），凭据以 Bearer 注入且不进证据。
func TestActionHTTPRequestWithCredential(t *testing.T) {
	db := newActionTestDB(t)
	credRepo := repository.NewSopConnectionCredentialRepo(db)
	ctx := context.Background()
	cred := &types.SopConnectionCredential{
		TenantID: 1, Name: "巡检系统", Kind: types.SopConnCredBearer, Secret: "s3cret-token",
	}
	require.NoError(t, credRepo.Create(ctx, cred))
	credSvc := NewConnectionCredentialService(credRepo)
	views, err := credSvc.ListMasked(ctx, 1)
	require.NoError(t, err)
	require.Len(t, views, 1)
	require.NotContains(t, views[0].SecretTail, "s3cret", "列表只回尾号")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer s3cret-token", r.Header.Get("Authorization"))
		require.Equal(t, "ops", r.URL.Query().Get("team"))
		w.Header().Set("X-Request-Id", "ext-123")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"summary":"all good"}`))
	}))
	defer srv.Close()
	svc := NewActionService(ActionDeps{Connections: credRepo})
	run := &types.SopRun{ID: "run-1", TenantID: 1, Input: map[string]any{"team": "ops"}}
	out, err := svc.ExecuteAction(ctx, actionReq(run, &types.SopNodeAction{
		Type: types.SopActionTypeHTTPRequest, CredentialID: cred.ID,
		HTTP: &types.SopActionHTTP{Method: "POST", URL: srv.URL + "/notify?team={{input.team}}&token=secret-query",
			Body: `{"team":"{{input.team}}"}`},
	}, t.TempDir(), ""))
	require.NoError(t, err)
	require.Equal(t, types.SopGatePass, out.GateResult)
	require.NotNil(t, out.Evidence)
	require.Equal(t, types.SopActionTypeHTTPRequest, out.Evidence.Type)
	require.Equal(t, "succeeded", out.Evidence.Status)
	require.Equal(t, "ext-123", out.Evidence.ExternalID)
	require.Contains(t, out.Evidence.ResponseExcerpt, "all good")
	require.Contains(t, out.Evidence.Summary, "/notify")
	require.NotContains(t, out.Evidence.Summary, "secret-query", "摘要必须去掉查询串")
	require.NotContains(t, out.Evidence.Summary, "s3cret-token")
}

// HTTP 动作：非 2xx 判为 rework（交给节点失败策略重试），并记录失败证据。
func TestActionHTTPNonSuccessIsRework(t *testing.T) {
	svc := NewActionService(ActionDeps{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	run := &types.SopRun{ID: "run-2", TenantID: 1}
	out, err := svc.ExecuteAction(context.Background(), actionReq(run, &types.SopNodeAction{
		Type: types.SopActionTypeHTTPRequest, HTTP: &types.SopActionHTTP{URL: srv.URL},
	}, t.TempDir(), ""))
	require.NoError(t, err)
	require.Equal(t, types.SopGateRework, out.GateResult)
	require.NotNil(t, out.Evidence)
	require.Equal(t, "failed", out.Evidence.Status)
	require.Contains(t, out.Evidence.Reason, "500")
}

type capturingNotifier struct{ got []*types.Notification }

func (c *capturingNotifier) Notify(_ context.Context, n *types.Notification) {
	c.got = append(c.got, n)
}

// 通知动作：站内通知给显式成员；未选成员时回落运行创建者；占位符从运行输入渲染。
func TestActionNotifyRendersInput(t *testing.T) {
	n := &capturingNotifier{}
	svc := NewActionService(ActionDeps{Notify: n})
	run := &types.SopRun{ID: "run-3", TenantID: 1, CreatedBy: "fallback-user",
		Input: map[string]any{"period": "2026-W51", "scope": "销售部"}}
	// 显式收件人优先
	out, err := svc.ExecuteAction(context.Background(), actionReq(run, &types.SopNodeAction{
		Type: types.SopActionTypeNotify,
		Notify: &types.SopActionNotify{UserIDs: []string{"u1", "u2"}, Channel: "inapp",
			Title: "巡检完成：{{input.period}}", Body: "范围：{{input.scope}}"},
	}, t.TempDir(), ""))
	require.NoError(t, err)
	require.Equal(t, types.SopGatePass, out.GateResult)
	require.Len(t, n.got, 2)
	require.Equal(t, "巡检完成：2026-W51", n.got[0].Title)
	require.Contains(t, n.got[0].Body, "销售部")
	require.Equal(t, "succeeded", out.Evidence.Status)

	// 未配置收件人时通知创建者
	n.got = nil
	out, err = svc.ExecuteAction(context.Background(), actionReq(run, &types.SopNodeAction{
		Type:   types.SopActionTypeNotify,
		Notify: &types.SopActionNotify{Title: "默认通知", Channel: "inapp"},
	}, t.TempDir(), ""))
	require.NoError(t, err)
	require.Equal(t, types.SopGatePass, out.GateResult)
	require.Len(t, n.got, 1)
	require.Equal(t, "fallback-user", n.got[0].UserID)
}

// 知识库写入动作：从上游物化目录读文件写入指定知识库，记录文档 id 证据。
func TestActionKBIngestReadsUpstreamFile(t *testing.T) {
	ws := t.TempDir()
	inputsDir := filepath.Join(ws, "inputs")
	require.NoError(t, os.MkdirAll(filepath.Join(inputsDir, "inspect"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(inputsDir, "inspect", "weekly-inspection.md"), []byte("# 巡检报告\n内容"), 0o644))

	kn := &stubKnowledge{}
	svc := NewActionService(ActionDeps{Knowledge: kn})
	run := &types.SopRun{ID: "run-4", TenantID: 1, Input: map[string]any{"kb_id": "kb-1", "period": "本周"}}
	out, err := svc.ExecuteAction(context.Background(), actionReq(run, &types.SopNodeAction{
		Type: types.SopActionTypeKBIngest,
		KBIngest: &types.SopActionKBIngest{
			KBID: "{{input.kb_id}}", Title: "周度项目巡检报告 · {{input.period}}", File: "weekly-inspection.md",
		},
	}, ws, inputsDir))
	require.NoError(t, err)
	require.Equal(t, types.SopGatePass, out.GateResult)
	require.Len(t, kn.payloads, 1)
	require.Equal(t, "kb-1", kn.kbIDs[0])
	require.Equal(t, "周度项目巡检报告 · 本周", kn.payloads[0].Title)
	require.Contains(t, kn.payloads[0].Content, "# 巡检报告")
	require.Equal(t, "kn-1", out.Evidence.ExternalID)
	require.Equal(t, "succeeded", out.Evidence.Status)

	// 文件不存在按动作失败（rework）返回，带原因
	out, err = svc.ExecuteAction(context.Background(), actionReq(run, &types.SopNodeAction{
		Type:     types.SopActionTypeKBIngest,
		KBIngest: &types.SopActionKBIngest{KBID: "kb-1", File: "missing.md"},
	}, ws, inputsDir))
	require.NoError(t, err)
	require.Equal(t, types.SopGateRework, out.GateResult)
	require.Contains(t, out.GateReason, "找不到")
}

// 事项运行的知识库写入动作：产物落在「事项编号 标题 运行日期」子文件夹。
func TestActionKBIngestUsesItemRunFolder(t *testing.T) {
	ws := t.TempDir()
	inputsDir := filepath.Join(ws, "inputs")
	require.NoError(t, os.MkdirAll(filepath.Join(inputsDir, "review"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(inputsDir, "review", "report.md"), []byte("# 报告"), 0o644))

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&types.SopItem{}))
	items := repository.NewSopItemRepo(db)
	ctx := context.Background()
	item := &types.SopItem{TenantID: 1, ProjectID: "p1", No: "TP-2", Title: "竞品分析"}
	require.NoError(t, items.Create(ctx, item))

	kn := &stubKnowledge{}
	svc := NewActionService(ActionDeps{Knowledge: kn, Items: items})
	run := &types.SopRun{
		ID: "run-5", TenantID: 1, ItemID: item.ID,
		CreatedAt: time.Date(2026, 12, 27, 10, 0, 0, 0, time.Local),
	}
	out, err := svc.ExecuteAction(ctx, actionReq(run, &types.SopNodeAction{
		Type:     types.SopActionTypeKBIngest,
		KBIngest: &types.SopActionKBIngest{KBID: "kb-1", Title: "评审报告归档", File: "report.md"},
	}, ws, inputsDir))
	require.NoError(t, err)
	require.Equal(t, types.SopGatePass, out.GateResult)
	require.Len(t, kn.payloads, 1)
	require.Equal(t, "TP-2 竞品分析 2026-12-27", kn.payloads[0].FolderPath)
}

// 连接凭据 CRUD：更新时 secret 留空沿用旧密钥，删除后不可读。
func TestConnectionCredentialServiceLifecycle(t *testing.T) {
	db := newActionTestDB(t)
	repo := repository.NewSopConnectionCredentialRepo(db)
	svc := NewConnectionCredentialService(repo)
	ctx := context.Background()

	view, err := svc.Create(ctx, 1, &types.SopConnectionCredential{
		Name: "CRM", Kind: types.SopConnCredAPIKey, HeaderName: "X-Token", Secret: "abc12345",
	})
	require.NoError(t, err)
	require.Equal(t, "2345", view.SecretTail)
	_, err = svc.Create(ctx, 1, &types.SopConnectionCredential{Name: "bad", Kind: types.SopConnCredBearer, Secret: ""})
	require.Error(t, err)

	updated, err := svc.Update(ctx, 1, view.ID, &types.SopConnectionCredential{
		Name: "CRM-2", Kind: types.SopConnCredAPIKey, HeaderName: "X-Token", Secret: "",
	})
	require.NoError(t, err)
	require.Equal(t, "CRM-2", updated.Name)
	require.Equal(t, "2345", updated.SecretTail, "留空密钥应沿用旧值")
	stored, err := repo.GetByID(ctx, 1, view.ID)
	require.NoError(t, err)
	require.Equal(t, "abc12345", stored.Secret, "落库后可解密回明文")

	require.NoError(t, svc.Delete(ctx, 1, view.ID))
	_, err = repo.GetByID(ctx, 1, view.ID)
	require.Error(t, err)
	require.True(t, errors.Is(err, gorm.ErrRecordNotFound))
	_ = strings.TrimSpace
}
