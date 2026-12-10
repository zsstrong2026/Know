package workbench

import (
	"context"
	"fmt"
	"testing"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// apiTodoRepo 是 todo_api 归属校验用例的假仓储。
//
// 与 todo_identify_test.go 的 fakeTodoRepo 不同：那边只关心「候选落库了」，
// 这边必须记下 ListCandidates / ListUpdates 的完整入参（tenant / owner /
// limit），因为归属校验的安全属性就体现在「用什么范围去列」上；同时记下
// MarkCandidate / MarkUpdate 的调用，用来断言「不在本人 pending 里的 id 不动
// 仓储」。
type apiTodoRepo struct {
	// candidates 按 key（tenantID + ownerID + status）分桶返回，模拟仓储的
	// 真实过滤行为：查别人时列不出本人的行。
	candidates map[string][]*types.WorkbenchTodoCandidate
	// updates 同上，按 tenantID + ownerID + itemID 分桶。
	updates map[string][]*types.WorkbenchTodoUpdate

	// 下面三个记录调用轨迹，供断言使用。
	candidateListCalls []candidateListCall
	updateListCalls    []updateListCall
	markedCandidates   []markedRef
	markedUpdates      []markedRef
}

type candidateListCall struct {
	tenantID uint64
	ownerID  string
	status   string
	limit    int
}

type updateListCall struct {
	tenantID uint64
	ownerID  string
	itemID   string
	status   string
}

type markedRef struct {
	id     string
	status string
}

func candidateKey(tenantID uint64, ownerID, status string) string {
	return fmt.Sprintf("%d|%s|%s", tenantID, ownerID, status)
}

func updateKey(tenantID uint64, ownerID, itemID string) string {
	return fmt.Sprintf("%d|%s|%s", tenantID, ownerID, itemID)
}

func (r *apiTodoRepo) CreateCandidate(context.Context, *types.WorkbenchTodoCandidate) error {
	return nil
}

func (r *apiTodoRepo) ListCandidates(
	_ context.Context, tenantID uint64, ownerID, status string, limit int,
) ([]*types.WorkbenchTodoCandidate, error) {
	r.candidateListCalls = append(r.candidateListCalls, candidateListCall{
		tenantID: tenantID, ownerID: ownerID, status: status, limit: limit,
	})
	return r.candidates[candidateKey(tenantID, ownerID, status)], nil
}

func (r *apiTodoRepo) MarkCandidate(_ context.Context, id, status string, _ time.Time) error {
	r.markedCandidates = append(r.markedCandidates, markedRef{id: id, status: status})
	return nil
}

func (r *apiTodoRepo) UpsertMirror(context.Context, *types.WorkbenchTodoMirror) error {
	return nil
}

func (r *apiTodoRepo) FindOpenMirrors(
	context.Context, uint64, string, int,
) ([]*types.WorkbenchTodoMirror, error) {
	return nil, nil
}

func (r *apiTodoRepo) DueMirrors(
	context.Context, time.Time, int,
) ([]*types.WorkbenchTodoMirror, error) {
	return nil, nil
}

func (r *apiTodoRepo) BumpRemindersSent(context.Context, string) error { return nil }

func (r *apiTodoRepo) ClaimReminder(context.Context, string, int) (bool, error) { return true, nil }

func (r *apiTodoRepo) ReleaseReminder(context.Context, string) error { return nil }

func (r *apiTodoRepo) UpdateMirrorStatus(
	context.Context, uint64, string, string, string, string,
) error {
	return nil
}

func (r *apiTodoRepo) CreateUpdate(context.Context, *types.WorkbenchTodoUpdate) error {
	return nil
}

func (r *apiTodoRepo) ListUpdates(
	_ context.Context, tenantID uint64, ownerID, itemID, status string,
) ([]*types.WorkbenchTodoUpdate, error) {
	r.updateListCalls = append(r.updateListCalls, updateListCall{
		tenantID: tenantID, ownerID: ownerID, itemID: itemID, status: status,
	})
	if status != types.WorkbenchTodoPending {
		return nil, nil
	}
	return r.updates[updateKey(tenantID, ownerID, itemID)], nil
}

func (r *apiTodoRepo) MarkUpdate(_ context.Context, id, status string, _ time.Time) error {
	r.markedUpdates = append(r.markedUpdates, markedRef{id: id, status: status})
	return nil
}

// callerCtx 装配一个带真实调用者身份（租户 1 / user-a）的 ctx。
func callerCtx() context.Context {
	return types.WithCaller(context.Background(), types.Caller{TenantID: 1, UserID: "user-a"})
}

// newTodoAPIService 只装配待办仓储，其余车道的依赖留空（本文件不会走到）。
func newTodoAPIService(repo *apiTodoRepo) *AIService {
	return NewAIService(nil, nil, nil, nil).WithTodoRepo(repo)
}

// assertAppErrorCode 断言错误是带指定业务码的 AppError。
func assertAppErrorCode(t *testing.T, err error, code apperrors.ErrorCode) {
	t.Helper()
	require.Error(t, err)
	var appErr *apperrors.AppError
	require.ErrorAs(t, err, &appErr)
	require.Equal(t, code, appErr.Code)
}

// 归别人（user-b）的候选 id：列本人 pending 时看不到它，必须按 404 拒绝，
// 且绝不能落到 MarkCandidate —— 否则一个泄漏的 id 就能改掉别人的行。
func TestMarkTodoCandidateRejectsForeignID(t *testing.T) {
	repo := &apiTodoRepo{
		candidates: map[string][]*types.WorkbenchTodoCandidate{
			// user-b 持有 someones-else-id；user-a 的 pending 列表为空。
			candidateKey(1, "user-b", types.WorkbenchTodoPending): {
				{ID: "someones-else-id", TenantID: 1, OwnerID: "user-b", Status: types.WorkbenchTodoPending},
			},
		},
	}
	svc := newTodoAPIService(repo)

	err := svc.MarkTodoCandidate(callerCtx(), "someones-else-id", types.WorkbenchTodoConsumed)

	assertAppErrorCode(t, err, apperrors.ErrWorkbenchNotFound)
	assert.Empty(t, repo.markedCandidates, "foreign id must not reach MarkCandidate")
	require.Len(t, repo.candidateListCalls, 1)
	assert.EqualValues(t, 1, repo.candidateListCalls[0].tenantID)
	assert.Equal(t, "user-a", repo.candidateListCalls[0].ownerID)
}

// 本人的候选：归属校验通过，按 (id, status) 转调 MarkCandidate。
func TestMarkTodoCandidateOwnID(t *testing.T) {
	repo := &apiTodoRepo{
		candidates: map[string][]*types.WorkbenchTodoCandidate{
			candidateKey(1, "user-a", types.WorkbenchTodoPending): {
				{ID: "c1", TenantID: 1, OwnerID: "user-a", Status: types.WorkbenchTodoPending},
			},
		},
	}
	svc := newTodoAPIService(repo)

	require.NoError(t, svc.MarkTodoCandidate(callerCtx(), "c1", types.WorkbenchTodoConsumed))

	require.Len(t, repo.markedCandidates, 1)
	assert.Equal(t, markedRef{id: "c1", status: types.WorkbenchTodoConsumed}, repo.markedCandidates[0])
}

// 列表只回调用者本人那一桶：租户与 owner 必须按 ctx 里的身份传给仓储。
func TestListTodoCandidatesScoped(t *testing.T) {
	repo := &apiTodoRepo{
		candidates: map[string][]*types.WorkbenchTodoCandidate{
			candidateKey(1, "user-a", types.WorkbenchTodoPending): {
				{ID: "c1", TenantID: 1, OwnerID: "user-a", Status: types.WorkbenchTodoPending},
			},
			candidateKey(1, "user-b", types.WorkbenchTodoPending): {
				{ID: "c-other", TenantID: 1, OwnerID: "user-b", Status: types.WorkbenchTodoPending},
			},
		},
	}
	svc := newTodoAPIService(repo)

	rows, err := svc.ListTodoCandidates(callerCtx())

	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "c1", rows[0].ID)
	require.Len(t, repo.candidateListCalls, 1)
	call := repo.candidateListCalls[0]
	assert.EqualValues(t, 1, call.tenantID)
	assert.Equal(t, "user-a", call.ownerID)
	// UI 列表保持展示上限 100，与归属扫描的 1000 刻意分开。
	assert.Equal(t, todoCandidateListLimit, call.limit)
}

// 归属扫描必须用独立的更大上限，否则积压超过 100 条的用户会对自己更旧的行
// 收到假 404。这里直接断言 MarkTodoCandidate 传给仓储的 limit。
func TestMarkTodoCandidateUsesOwnershipScanLimit(t *testing.T) {
	repo := &apiTodoRepo{}
	svc := newTodoAPIService(repo)

	// id 不存在，结果必然是 404；本条只关心列举时用的上限。
	assertAppErrorCode(t, svc.MarkTodoCandidate(callerCtx(), "gone", types.WorkbenchTodoConsumed),
		apperrors.ErrWorkbenchNotFound)

	require.Len(t, repo.candidateListCalls, 1)
	assert.Equal(t, todoOwnershipScanLimit, repo.candidateListCalls[0].limit)
	assert.Greater(t, repo.candidateListCalls[0].limit, todoCandidateListLimit)
}

// 变更补丁同理：itemID 是归属校验的必需输入，别人的 update id 必须 404 且
// 不落到 MarkUpdate。
func TestMarkTodoUpdateAppliedRejectsForeignID(t *testing.T) {
	repo := &apiTodoRepo{
		updates: map[string][]*types.WorkbenchTodoUpdate{
			// 同一张表（item-1）下，user-b 持有别处泄漏的 id。
			updateKey(1, "user-b", "item-1"): {
				{ID: "someone-elses-update", TenantID: 1, OwnerID: "user-b", ItemID: "item-1"},
			},
		},
	}
	svc := newTodoAPIService(repo)

	err := svc.MarkTodoUpdateApplied(
		callerCtx(), "item-1", "someone-elses-update",
	)

	assertAppErrorCode(t, err, apperrors.ErrWorkbenchNotFound)
	assert.Empty(t, repo.markedUpdates, "foreign update id must not reach MarkUpdate")
	require.Len(t, repo.updateListCalls, 1)
	assert.EqualValues(t, 1, repo.updateListCalls[0].tenantID)
	assert.Equal(t, "user-a", repo.updateListCalls[0].ownerID)
	assert.Equal(t, "item-1", repo.updateListCalls[0].itemID)
}

// 本人的变更：通过归属校验后按 applied 标记。
func TestMarkTodoUpdateAppliedOwnID(t *testing.T) {
	repo := &apiTodoRepo{
		updates: map[string][]*types.WorkbenchTodoUpdate{
			updateKey(1, "user-a", "item-1"): {
				{ID: "u1", TenantID: 1, OwnerID: "user-a", ItemID: "item-1"},
			},
		},
	}
	svc := newTodoAPIService(repo)

	require.NoError(t, svc.MarkTodoUpdateApplied(callerCtx(), "item-1", "u1"))

	require.Len(t, repo.markedUpdates, 1)
	assert.Equal(t, markedRef{id: "u1", status: types.WorkbenchTodoApplied}, repo.markedUpdates[0])
}

// callerScope 的两道闸：没有身份、以及 API Key 的合成用户，都按 401 拒绝，
// 且不能先摸仓储（否则「未认证请求」也会打到数据库）。
func TestTodoAPIServiceRequiresRealCaller(t *testing.T) {
	repo := &apiTodoRepo{}
	svc := newTodoAPIService(repo)

	_, err := svc.ListTodoCandidates(context.Background())
	assertAppErrorCode(t, err, apperrors.ErrUnauthorized)

	_, err = svc.ListTodoCandidates(
		types.WithCaller(context.Background(), types.Caller{TenantID: 1, UserID: "system-42"}),
	)
	assertAppErrorCode(t, err, apperrors.ErrUnauthorized)

	assert.Empty(t, repo.candidateListCalls, "unauthorized caller must not reach the repo")
}

func (r *apiTodoRepo) ListMirrors(_ context.Context, _ uint64, _ string, _ int) ([]*types.WorkbenchTodoMirror, error) {
	return nil, nil
}

func (r *apiTodoRepo) ListUpdatesByOwner(_ context.Context, _ uint64, _ string, _ string, _ int) ([]*types.WorkbenchTodoUpdate, error) {
	return nil, nil
}
