package workbench

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeTodoRepo 只把候选收进切片；其余方法返回零值，够本任务与反馈车道的断言用。
// open / updates / statusCalls 供 Task 7 的反馈改状态用例记录写入。
type fakeTodoRepo struct {
	created []*types.WorkbenchTodoCandidate
	// err 非空时让 CreateCandidate 失败，用于断言错误透传。
	err error
	// open 是 FindOpenMirrors 的固定返回（未完成镜像）。
	open []*types.WorkbenchTodoMirror
	// updates 记录 CreateUpdate 落库的变更补丁。
	updates []*types.WorkbenchTodoUpdate
	// statusCalls 记录 UpdateMirrorStatus 的调用参数，用于断言改状态。
	statusCalls []string
}

func (r *fakeTodoRepo) CreateCandidate(_ context.Context, c *types.WorkbenchTodoCandidate) error {
	if r.err != nil {
		return r.err
	}
	r.created = append(r.created, c)
	return nil
}

func (r *fakeTodoRepo) ListCandidates(
	_ context.Context, _ uint64, _ string, _ string, _ int,
) ([]*types.WorkbenchTodoCandidate, error) {
	return r.created, nil
}

func (r *fakeTodoRepo) MarkCandidate(_ context.Context, _ string, _ string, _ time.Time) error {
	return nil
}

func (r *fakeTodoRepo) UpsertMirror(_ context.Context, _ *types.WorkbenchTodoMirror) error {
	return nil
}

func (r *fakeTodoRepo) FindOpenMirrors(
	_ context.Context, _ uint64, _ string, _ int,
) ([]*types.WorkbenchTodoMirror, error) {
	return r.open, nil
}

func (r *fakeTodoRepo) DueMirrors(
	_ context.Context, _ time.Time, _ int,
) ([]*types.WorkbenchTodoMirror, error) {
	return nil, nil
}

func (r *fakeTodoRepo) BumpRemindersSent(_ context.Context, _ string) error { return nil }

// ClaimReminder / ReleaseReminder 供提醒车道使用；本 fake 不模拟多副本，永远抢到名额。
func (r *fakeTodoRepo) ClaimReminder(_ context.Context, _ string, _ int) (bool, error) {
	return true, nil
}

func (r *fakeTodoRepo) ReleaseReminder(_ context.Context, _ string) error { return nil }

func (r *fakeTodoRepo) UpdateMirrorStatus(
	_ context.Context, _ uint64, _ string, _ string, _ string, status string,
) error {
	r.statusCalls = append(r.statusCalls, status)
	return nil
}

func (r *fakeTodoRepo) CreateUpdate(_ context.Context, u *types.WorkbenchTodoUpdate) error {
	r.updates = append(r.updates, u)
	return nil
}

func (r *fakeTodoRepo) ListUpdates(
	_ context.Context, _ uint64, _ string, _ string, _ string,
) ([]*types.WorkbenchTodoUpdate, error) {
	return nil, nil
}

func (r *fakeTodoRepo) MarkUpdate(_ context.Context, _ string, _ string, _ time.Time) error {
	return nil
}

// todoServiceWithModel 让模型固定回一段文本；无智能体时走租户默认模型。
func todoServiceWithModel(content string) *AIService {
	return newInlineService(
		&fakeModels{
			model:  &fakeChat{modelID: "m", chunks: []string{content}},
			models: []*types.Model{{ID: "m", Type: types.ModelTypeKnowledgeQA}},
		},
		&fakeAgents{}, nil,
	)
}

func imTodoRequest() IdentifyIMTodoRequest {
	return IdentifyIMTodoRequest{
		TenantID: 7,
		OwnerID:  "user-1",
		AgentID:  "",
		TurnText: "明天下午三点前把季度报表交给张总",
	}
}

// 模型判定是待办时：产出候选 + 合规 add_row 补丁 + 落库一次。
func TestIdentifyIMTodoBuildsCandidate(t *testing.T) {
	repo := &fakeTodoRepo{}
	svc := todoServiceWithModel(`{"is_todo":true,"title":"交季度报表","confidence":0.9}`).
		WithTodoRepo(repo)

	candidate, err := svc.IdentifyIMTodo(inlineCtx(), imTodoRequest())
	require.NoError(t, err)
	require.NotNil(t, candidate)

	assert.Equal(t, types.WorkbenchTodoPending, candidate.Status)
	assert.InDelta(t, 0.9, candidate.Confidence, 0.0001)
	assert.Equal(t, uint64(7), candidate.TenantID)
	assert.Equal(t, "user-1", candidate.OwnerID)
	assert.Equal(t, "wechat", candidate.SourcePlatform)
	assert.NotEmpty(t, candidate.ID)
	assert.Contains(t, candidate.RawText, "季度报表")

	// 补丁必须是合规的 add_row，并把来源列写成 AI 识别选项 id。
	assert.Contains(t, string(candidate.PatchJSON), "add_row")
	assert.Contains(t, string(candidate.PatchJSON), "wb-col-origin")
	assert.Contains(t, string(candidate.PatchJSON), "wb-src-ai")

	var patch types.WorkbenchAIDatabasePatch
	require.NoError(t, json.Unmarshal(candidate.PatchJSON, &patch))
	require.Len(t, patch.Ops, 1)
	assert.Equal(t, types.WorkbenchAIDatabaseOpAddRow, patch.Ops[0].Op)
	assert.Equal(t, "交季度报表", patch.Ops[0].Title)
	assert.NoError(t, patch.Validate(), "服务端产出的补丁自身必须通过 §11.6 校验")

	require.Len(t, repo.created, 1, "候选必须落库一次")
	assert.Same(t, candidate, repo.created[0])
}

// 识别到截止日时：补丁写入 wb-col-date，提醒镜像才能算出 remind_at。
func TestIdentifyIMTodoWritesDueDate(t *testing.T) {
	repo := &fakeTodoRepo{}
	svc := todoServiceWithModel(`{"is_todo":true,"title":"交周报","due_date":"2026-12-11","confidence":0.9}`).
		WithTodoRepo(repo)

	candidate, err := svc.IdentifyIMTodo(inlineCtx(), imTodoRequest())
	require.NoError(t, err)
	require.NotNil(t, candidate)

	var patch types.WorkbenchAIDatabasePatch
	require.NoError(t, json.Unmarshal(candidate.PatchJSON, &patch))
	require.Len(t, patch.Ops, 1)
	assert.Equal(t, "2026-12-11", patch.Ops[0].Cells["wb-col-date"])
}

// 模型给出非规范日期（如「周五」）时丢弃该值，不写脏单元格。
func TestIdentifyIMTodoDropsInvalidDueDate(t *testing.T) {
	repo := &fakeTodoRepo{}
	svc := todoServiceWithModel(`{"is_todo":true,"title":"交周报","due_date":"周五","confidence":0.9}`).
		WithTodoRepo(repo)

	candidate, err := svc.IdentifyIMTodo(inlineCtx(), imTodoRequest())
	require.NoError(t, err)
	require.NotNil(t, candidate)

	var patch types.WorkbenchAIDatabasePatch
	require.NoError(t, json.Unmarshal(candidate.PatchJSON, &patch))
	require.Len(t, patch.Ops, 1)
	_, hasDate := patch.Ops[0].Cells["wb-col-date"]
	assert.False(t, hasDate, "非法日期不应写入补丁")
}

// 置信度不足：不产出候选，也不写库。
func TestIdentifyIMTodoRejectsLowConfidence(t *testing.T) {
	repo := &fakeTodoRepo{}
	svc := todoServiceWithModel(`{"is_todo":true,"title":"可能要做点什么","confidence":0.2}`).
		WithTodoRepo(repo)

	candidate, err := svc.IdentifyIMTodo(inlineCtx(), imTodoRequest())
	require.NoError(t, err)
	assert.Nil(t, candidate)
	assert.Empty(t, repo.created, "低置信度不应写库")
}

// 模型明确判定不是待办：同样 (nil, nil)，不打断对话轮。
func TestIdentifyIMTodoNotATodo(t *testing.T) {
	repo := &fakeTodoRepo{}
	svc := todoServiceWithModel(`{"is_todo":false,"title":"","confidence":0.95}`).
		WithTodoRepo(repo)

	candidate, err := svc.IdentifyIMTodo(inlineCtx(), imTodoRequest())
	require.NoError(t, err)
	assert.Nil(t, candidate)
	assert.Empty(t, repo.created)
}

// 未装配仓储或本轮没有正文时直接放行，既不调模型也不报错。
func TestIdentifyIMTodoDisabledOrEmpty(t *testing.T) {
	// 没注入 todoRepo：功能未启用，返回 (nil, nil)。
	svc := todoServiceWithModel(`{"is_todo":true,"title":"交报表","confidence":0.9}`)
	candidate, err := svc.IdentifyIMTodo(inlineCtx(), imTodoRequest())
	require.NoError(t, err)
	assert.Nil(t, candidate)

	// 正文全是空白：没什么可识别的。
	repo := &fakeTodoRepo{}
	svc = todoServiceWithModel(`{"is_todo":true,"title":"交报表","confidence":0.9}`).WithTodoRepo(repo)
	req := imTodoRequest()
	req.TurnText = "   \n\t "
	candidate, err = svc.IdentifyIMTodo(inlineCtx(), req)
	require.NoError(t, err)
	assert.Nil(t, candidate)
	assert.Empty(t, repo.created)
}

// 模型输出不是 JSON（围栏外还有话/纯文本）：静默放弃，不把错误抛给对话轮。
func TestIdentifyIMTodoIgnoresUnparsableOutput(t *testing.T) {
	repo := &fakeTodoRepo{}
	svc := todoServiceWithModel("我觉得这算个待办吧。").
		WithTodoRepo(repo)

	candidate, err := svc.IdentifyIMTodo(inlineCtx(), imTodoRequest())
	require.NoError(t, err)
	assert.Nil(t, candidate)
	assert.Empty(t, repo.created)
}

// 写库失败必须上抛：调用方需要知道候选没落库。
func TestIdentifyIMTodoReturnsRepoError(t *testing.T) {
	repo := &fakeTodoRepo{err: assert.AnError}
	svc := todoServiceWithModel(`{"is_todo":true,"title":"交报表","confidence":0.9}`).
		WithTodoRepo(repo)

	candidate, err := svc.IdentifyIMTodo(inlineCtx(), imTodoRequest())
	require.Error(t, err)
	assert.Nil(t, candidate)
}

// 编译期断言：假实现满足仓储接口。
var _ interfaces.WorkbenchTodoRepository = (*fakeTodoRepo)(nil)

func (r *fakeTodoRepo) ListMirrors(_ context.Context, _ uint64, _ string, _ int) ([]*types.WorkbenchTodoMirror, error) {
	return nil, nil
}

func (r *fakeTodoRepo) ListUpdatesByOwner(_ context.Context, _ uint64, _ string, _ string, _ int) ([]*types.WorkbenchTodoUpdate, error) {
	return nil, nil
}
