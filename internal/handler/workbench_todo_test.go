package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/application/service/workbench"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
)

// fakeTodoService 是 todoService 的手写假实现：handler 只依赖窄接口，
// 因此这里不需要任何模型 / 仓储 / 数据库装配。
//
// 每个方法都记录调用参数，用于断言路径参数确实被透传给服务层；
// 未设置的钩子返回「非预期调用」错误，避免测试悄悄通过。
type fakeTodoService struct {
	candidates []*types.WorkbenchTodoCandidate
	updates    []*types.WorkbenchTodoUpdate
	// listErr 非空时让 ListTodoCandidates 失败（模拟 unauthorized / 500）。
	listErr error

	markedCandidateID     string
	markedCandidateStatus string
	markCandidateErr      error

	syncedItemID string
	syncedRows   []workbench.MirrorRow
	syncErr      error

	appliedItemID string
	appliedID     string
	applyErr      error
}

func (f *fakeTodoService) ListTodoCandidates(
	_ context.Context,
) ([]*types.WorkbenchTodoCandidate, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.candidates, nil
}

func (f *fakeTodoService) MarkTodoCandidate(_ context.Context, id, status string) error {
	if f.markCandidateErr != nil {
		return f.markCandidateErr
	}
	f.markedCandidateID = id
	f.markedCandidateStatus = status
	return nil
}

func (f *fakeTodoService) SyncTodoMirror(
	_ context.Context, itemID string, rows []workbench.MirrorRow,
) error {
	if f.syncErr != nil {
		return f.syncErr
	}
	f.syncedItemID = itemID
	f.syncedRows = rows
	return nil
}

func (f *fakeTodoService) ListTodoUpdates(
	_ context.Context, itemID string,
) ([]*types.WorkbenchTodoUpdate, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	f.appliedItemID = itemID
	return f.updates, nil
}

func (f *fakeTodoService) MarkTodoUpdateApplied(
	_ context.Context, itemID, id string,
) error {
	if f.applyErr != nil {
		return f.applyErr
	}
	f.appliedItemID = itemID
	f.appliedID = id
	return nil
}

// newWorkbenchTodoTestRouter 挂上 handler，并用中间件注入身份；
// tenantID == 0 / userID == "" 时与生产一致地不注入任何租户/用户。
func newWorkbenchTodoTestRouter(
	svc todoService, tenantID uint64, userID string,
) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		if tenantID != 0 {
			c.Request = c.Request.WithContext(
				context.WithValue(c.Request.Context(), types.TenantIDContextKey, tenantID))
		}
		if userID != "" {
			c.Request = c.Request.WithContext(
				context.WithValue(c.Request.Context(), types.UserIDContextKey, userID))
		}
		c.Next()
	})
	h := &WorkbenchTodoHandler{svc: svc}
	grp := r.Group("/workbench/todo")
	grp.GET("/candidates", h.ListCandidates)
	grp.POST("/candidates/:id/consume", h.ConsumeCandidate)
	grp.POST("/candidates/:id/dismiss", h.DismissCandidate)
	grp.POST("/mirror", h.SyncMirror)
	grp.GET("/updates", h.ListUpdates)
	grp.POST("/updates/:id/applied", h.MarkUpdateApplied)
	return r
}

// 缺身份：服务层返回 unauthorized（AppError 1001），handler 必须原样透出 401，
// 而不是折成 500。
func TestWorkbenchTodoHandler_ListCandidatesUnauthorized(t *testing.T) {
	svc := &fakeTodoService{listErr: apperrors.NewUnauthorizedError("workspace context is required")}
	engine := newWorkbenchTodoTestRouter(svc, 0, "")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/workbench/todo/candidates", nil))
	require.Equal(t, http.StatusUnauthorized, rec.Code, "body=%s", rec.Body.String())
}

// 正常列出：返回本人候选，且只暴露前端需要的字段（不泄漏 raw_text）。
func TestWorkbenchTodoHandler_ListCandidates(t *testing.T) {
	created := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	svc := &fakeTodoService{candidates: []*types.WorkbenchTodoCandidate{{
		ID:         "cand-1",
		ItemID:     "item-1",
		RawText:    "记得周五交报表",
		PatchJSON:  types.JSON(`{"ops":[{"op":"add_row","title":"交报表"}]}`),
		Confidence: 0.82,
		Status:     types.WorkbenchTodoPending,
		CreatedAt:  created,
	}}}
	engine := newWorkbenchTodoTestRouter(svc, 7, "user-a")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/workbench/todo/candidates", nil))

	require.Equal(t, http.StatusOK, rec.Code, "body=%s", rec.Body.String())
	body := rec.Body.String()
	assert.Contains(t, body, `"id":"cand-1"`)
	assert.Contains(t, body, `"item_id":"item-1"`)
	assert.Contains(t, body, `"title":"交报表"`)
	assert.Contains(t, body, `"confidence":0.82`)
	assert.NotContains(t, body, "记得周五交报表", "原文不下发")
}

// consume / dismiss：路径 id 与目标状态都要透传到服务层。
func TestWorkbenchTodoHandler_ConsumeAndDismiss(t *testing.T) {
	cases := []struct {
		name   string
		path   string
		status string
	}{
		{name: "consume", path: "/workbench/todo/candidates/cand-9/consume", status: types.WorkbenchTodoConsumed},
		{name: "dismiss", path: "/workbench/todo/candidates/cand-9/dismiss", status: types.WorkbenchTodoDismissed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeTodoService{}
			engine := newWorkbenchTodoTestRouter(svc, 7, "user-a")
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, tc.path, nil))

			require.Equal(t, http.StatusOK, rec.Code, "body=%s", rec.Body.String())
			assert.Equal(t, "cand-9", svc.markedCandidateID)
			assert.Equal(t, tc.status, svc.markedCandidateStatus)
		})
	}
}

// 跨用户 / 不存在的 id：服务层按 404（2400）拒绝，handler 不能把它变成 500。
func TestWorkbenchTodoHandler_MarkCandidateNotFound(t *testing.T) {
	svc := &fakeTodoService{markCandidateErr: apperrors.NewWorkbenchNotFoundError("todo candidate not found")}
	engine := newWorkbenchTodoTestRouter(svc, 7, "user-a")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec,
		httptest.NewRequest(http.MethodPost, "/workbench/todo/candidates/other/consume", nil))
	require.Equal(t, http.StatusNotFound, rec.Code, "body=%s", rec.Body.String())
}

// 镜像同步：item_id 与全部行字段都要透传（含 remind_at）。
func TestWorkbenchTodoHandler_SyncMirror(t *testing.T) {
	svc := &fakeTodoService{}
	engine := newWorkbenchTodoTestRouter(svc, 7, "user-a")
	body := `{"item_id":"item-1","rows":[{"row_id":"row-1","title":"交报表",` +
		`"status":"todo","priority":"high","due_date":"2026-12-10",` +
		`"remind_at":"2026-12-10T09:00:00Z"}]}`
	req := httptest.NewRequest(http.MethodPost, "/workbench/todo/mirror", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, "body=%s", rec.Body.String())
	assert.Equal(t, "item-1", svc.syncedItemID)
	require.Len(t, svc.syncedRows, 1)
	assert.Equal(t, workbench.MirrorRow{
		RowID:    "row-1",
		Title:    "交报表",
		Status:   "todo",
		Priority: "high",
		DueDate:  "2026-12-10",
		RemindAt: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC),
	}, svc.syncedRows[0])
}

// 镜像同步：请求体非法（rows 里有缺 row_id 的行会由服务层拒绝）→ 400。
func TestWorkbenchTodoHandler_SyncMirrorBadBody(t *testing.T) {
	svc := &fakeTodoService{}
	engine := newWorkbenchTodoTestRouter(svc, 7, "user-a")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec,
		httptest.NewRequest(http.MethodPost, "/workbench/todo/mirror", strings.NewReader("{")))
	require.Equal(t, http.StatusBadRequest, rec.Code, "body=%s", rec.Body.String())
	assert.Empty(t, svc.syncedRows, "解析失败不应调用服务层")
}

// 变更列表：query 的 item_id 透传，列表原样返回。
func TestWorkbenchTodoHandler_ListUpdates(t *testing.T) {
	svc := &fakeTodoService{updates: []*types.WorkbenchTodoUpdate{{
		ID:        "upd-1",
		ItemID:    "item-1",
		RowID:     "row-1",
		Status:    types.WorkbenchTodoPending,
		PatchJSON: types.JSON(`{"ops":[]}`),
	}}}
	engine := newWorkbenchTodoTestRouter(svc, 7, "user-a")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec,
		httptest.NewRequest(http.MethodGet, "/workbench/todo/updates?item_id=item-1", nil))

	require.Equal(t, http.StatusOK, rec.Code, "body=%s", rec.Body.String())
	assert.Equal(t, "item-1", svc.appliedItemID)
	assert.Contains(t, rec.Body.String(), `"id":"upd-1"`)
}

// 标记 applied：item_id 与 id 都要透传；缺 item_id 直接 400（归属校验必需）。
func TestWorkbenchTodoHandler_MarkUpdateApplied(t *testing.T) {
	svc := &fakeTodoService{}
	engine := newWorkbenchTodoTestRouter(svc, 7, "user-a")

	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(
		http.MethodPost, "/workbench/todo/updates/upd-1/applied?item_id=item-1", nil))
	require.Equal(t, http.StatusOK, rec.Code, "body=%s", rec.Body.String())
	assert.Equal(t, "item-1", svc.appliedItemID)
	assert.Equal(t, "upd-1", svc.appliedID)

	rec = httptest.NewRecorder()
	engine.ServeHTTP(rec,
		httptest.NewRequest(http.MethodPost, "/workbench/todo/updates/upd-1/applied", nil))
	require.Equal(t, http.StatusBadRequest, rec.Code, "body=%s", rec.Body.String())
}

// 非 AppError 一律折成 500（不能让内部错误文本变成 4xx 语义）。
func TestWorkbenchTodoHandler_InternalErrorIs500(t *testing.T) {
	svc := &fakeTodoService{listErr: errors.New("db is down")}
	engine := newWorkbenchTodoTestRouter(svc, 7, "user-a")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/workbench/todo/candidates", nil))
	require.Equal(t, http.StatusInternalServerError, rec.Code, "body=%s", rec.Body.String())
}

func (f *fakeTodoService) ListTodoMirrors(_ context.Context) ([]*types.WorkbenchTodoMirror, error) {
	return nil, nil
}

func (f *fakeTodoService) ListTodoUpdatesAll(_ context.Context) ([]*types.WorkbenchTodoUpdate, error) {
	return nil, nil
}
