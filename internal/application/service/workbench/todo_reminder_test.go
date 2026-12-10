package workbench

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

// reminderTodoRepo 只实现提醒调度用到的一个读法 + 两个计数写：DueMirrors 返回
// 预置的到期镜像，ClaimReminder 按 CAS 抢名额、ReleaseReminder 归还。其余方法走空实现。
type reminderTodoRepo struct {
	due    []*types.WorkbenchTodoMirror
	dueErr error
	// claimed 记录 ClaimReminder 尝试过的 id（无论成败），用于断言认领先于推送。
	claimed []string
	// bumped 记录真正抢到名额的 id，等价于「计过数的行」。
	bumped []string
	// released 记录 ReleaseReminder 归还过名额的 id。
	released []string
	// claimErr / releaseErr 非空时让对应写操作失败。
	claimErr   error
	releaseErr error
	// counters 是假库里的 reminders_sent，ClaimReminder 据此做 CAS；
	// 未出现的 id 视为 0。
	counters map[string]int
	// losesClaim 为真时 ClaimReminder 一律抢不到名额，模拟「另一副本先认领」。
	losesClaim bool
}

func (r *reminderTodoRepo) CreateCandidate(context.Context, *types.WorkbenchTodoCandidate) error {
	return nil
}

func (r *reminderTodoRepo) ListCandidates(
	context.Context, uint64, string, string, int,
) ([]*types.WorkbenchTodoCandidate, error) {
	return nil, nil
}

func (r *reminderTodoRepo) MarkCandidate(context.Context, string, string, time.Time) error {
	return nil
}

func (r *reminderTodoRepo) UpsertMirror(context.Context, *types.WorkbenchTodoMirror) error {
	return nil
}

// FindOpenMirrors 本任务不用；返回空表示「没有可反馈的镜像」。
func (r *reminderTodoRepo) FindOpenMirrors(
	context.Context, uint64, string, int,
) ([]*types.WorkbenchTodoMirror, error) {
	return nil, nil
}

func (r *reminderTodoRepo) DueMirrors(
	context.Context, time.Time, int,
) ([]*types.WorkbenchTodoMirror, error) {
	if r.dueErr != nil {
		return nil, r.dueErr
	}
	return r.due, nil
}

func (r *reminderTodoRepo) BumpRemindersSent(_ context.Context, id string) error {
	r.bumped = append(r.bumped, id)
	return nil
}

// ClaimReminder 模拟真实仓储的 CAS：只有计数仍等于 expected 才 +1 并返回 true。
func (r *reminderTodoRepo) ClaimReminder(_ context.Context, id string, expected int) (bool, error) {
	r.claimed = append(r.claimed, id)
	if r.claimErr != nil {
		return false, r.claimErr
	}
	if r.losesClaim {
		return false, nil
	}
	if r.counters == nil {
		r.counters = map[string]int{}
	}
	current, ok := r.counters[id]
	if !ok {
		// 未显式设置时以 DueMirrors 扫出来的值为准（0）。
		current = 0
		for _, m := range r.due {
			if m != nil && m.ID == id {
				current = m.RemindersSent
				break
			}
		}
	}
	if current != expected {
		return false, nil
	}
	r.counters[id] = current + 1
	r.bumped = append(r.bumped, id)
	return true, nil
}

// ReleaseReminder 归还名额：计数 > 0 时 -1。
func (r *reminderTodoRepo) ReleaseReminder(_ context.Context, id string) error {
	if r.releaseErr != nil {
		return r.releaseErr
	}
	if r.counters == nil {
		r.counters = map[string]int{}
	}
	if r.counters[id] > 0 {
		r.counters[id]--
	}
	r.released = append(r.released, id)
	return nil
}

func (r *reminderTodoRepo) UpdateMirrorStatus(
	context.Context, uint64, string, string, string, string,
) error {
	return nil
}

func (r *reminderTodoRepo) CreateUpdate(context.Context, *types.WorkbenchTodoUpdate) error {
	return nil
}

func (r *reminderTodoRepo) ListUpdates(
	context.Context, uint64, string, string, string,
) ([]*types.WorkbenchTodoUpdate, error) {
	return nil, nil
}

func (r *reminderTodoRepo) MarkUpdate(context.Context, string, string, time.Time) error {
	return nil
}

// reminderBindingRepo 嵌入接口只为满足剩余方法；测试只关心 FindActiveBindingByUser。
type reminderBindingRepo struct {
	interfaces.IMBindingRepository
	active *types.IMUserBinding
	err    error
}

func (r *reminderBindingRepo) FindActiveBindingByUser(
	context.Context, uint64, string,
) (*types.IMUserBinding, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.active, nil
}

// recordingPusher 记录每次推送的参数，并按需回固定错误。
// onPush 在真正推送前回调，用来断言「先认领、后推送」。
type recordingPusher struct {
	calls  []pushCall
	err    error
	onPush func()
}

type pushCall struct {
	tenantID uint64
	platform string
	imUserID string
	text     string
}

func (p *recordingPusher) PushReminder(
	_ context.Context, tenantID uint64, platform, imUserID, text string,
) error {
	if p.onPush != nil {
		p.onPush()
	}
	p.calls = append(p.calls, pushCall{tenantID: tenantID, platform: platform, imUserID: imUserID, text: text})
	return p.err
}

func (p *recordingPusher) PushReminderWithRef(
	_ context.Context, tenantID uint64, platform, imUserID, text string, _ types.PushRef,
) error {
	if p.onPush != nil {
		p.onPush()
	}
	p.calls = append(p.calls, pushCall{tenantID: tenantID, platform: platform, imUserID: imUserID, text: text})
	return p.err
}

// newReminderService 装配一个只带提醒依赖的 AIService（其余车道的依赖留空，
// 本任务不会走到它们）。
func newReminderService(
	todo *reminderTodoRepo, bindings *reminderBindingRepo, pusher *recordingPusher,
) *AIService {
	return NewAIService(nil, nil, nil, nil).WithTodoReminder(TodoReminderDeps{
		Todo:     todo,
		Bindings: bindings,
		Pusher:   pusher,
	})
}

func dueMirror(id, status string) *types.WorkbenchTodoMirror {
	return &types.WorkbenchTodoMirror{
		ID:       id,
		TenantID: 7,
		OwnerID:  "u1",
		RowID:    "row-" + id,
		Title:    "交周报",
		Status:   status,
		DueDate:  "2026-12-06",
		RemindAt: time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC),
	}
}

func activeBinding() *types.IMUserBinding {
	return &types.IMUserBinding{
		ID: "b1", TenantID: 7, Platform: "wechat", IMUserID: "wx-1", UserID: "u1",
		Status: types.IMBindingStatusActive,
	}
}

func TestRunTodoRemindersPushesDue(t *testing.T) {
	todo := &reminderTodoRepo{due: []*types.WorkbenchTodoMirror{dueMirror("m1", "open")}}
	pusher := &recordingPusher{}
	// 推送发生时名额必须已经认领并计数：先认领后推送。
	pusher.onPush = func() {
		require.Equal(t, []string{"m1"}, todo.claimed, "claimed before pushing")
		require.Equal(t, []string{"m1"}, todo.bumped, "claim counted before pushing")
	}
	svc := newReminderService(todo, &reminderBindingRepo{active: activeBinding()}, pusher)

	require.NoError(t, svc.RunTodoReminders(context.Background(), time.Now()))

	require.Len(t, pusher.calls, 1)
	call := pusher.calls[0]
	require.EqualValues(t, 7, call.tenantID)
	require.Equal(t, "wechat", call.platform)
	require.Equal(t, "wx-1", call.imUserID)
	require.Contains(t, call.text, "交周报")
	require.Contains(t, call.text, "2026-12-06")
	// 认领即计数：成功路径不再单独 Bump，名额刚好一份。
	require.Equal(t, []string{"m1"}, todo.bumped)
	require.Empty(t, todo.released, "a successful push keeps the claimed slot")
}

// TestRunTodoRemindersClaimLostSkips 是防多副本重复推送的核心用例：认领失败的那一轮
// 绝不能发消息、也不能归还名额（名额属于别的副本）。
func TestRunTodoRemindersClaimLostSkips(t *testing.T) {
	todo := &reminderTodoRepo{
		due:        []*types.WorkbenchTodoMirror{dueMirror("m1", "open")},
		losesClaim: true,
	}
	pusher := &recordingPusher{}
	svc := newReminderService(todo, &reminderBindingRepo{active: activeBinding()}, pusher)

	require.NoError(t, svc.RunTodoReminders(context.Background(), time.Now()))

	require.Empty(t, pusher.calls, "another replica owns this row")
	require.Equal(t, []string{"m1"}, todo.claimed)
	require.Empty(t, todo.bumped)
	require.Empty(t, todo.released, "losing the claim must not release someone else's slot")
}

func TestRunTodoRemindersClaimErrorSkips(t *testing.T) {
	todo := &reminderTodoRepo{
		due:      []*types.WorkbenchTodoMirror{dueMirror("m1", "open")},
		claimErr: errors.New("db is down"),
	}
	pusher := &recordingPusher{}
	svc := newReminderService(todo, &reminderBindingRepo{active: activeBinding()}, pusher)

	require.NoError(t, svc.RunTodoReminders(context.Background(), time.Now()))

	require.Empty(t, pusher.calls)
	require.Empty(t, todo.released)
}

// TestRunTodoRemindersStaleCountSkips 覆盖 CAS 失配：扫描到的计数已被别处改掉，
// 认领失败，于是不推。
func TestRunTodoRemindersStaleCountSkips(t *testing.T) {
	m := dueMirror("m1", "open")
	m.RemindersSent = 1
	todo := &reminderTodoRepo{
		due:      []*types.WorkbenchTodoMirror{m},
		counters: map[string]int{"m1": 2}, // 已被推到 2，扫描值 1 已过期
	}
	pusher := &recordingPusher{}
	svc := newReminderService(todo, &reminderBindingRepo{active: activeBinding()}, pusher)

	require.NoError(t, svc.RunTodoReminders(context.Background(), time.Now()))

	require.Empty(t, pusher.calls)
	require.Empty(t, todo.bumped)
}

func TestRunTodoRemindersSkipsDone(t *testing.T) {
	todo := &reminderTodoRepo{due: []*types.WorkbenchTodoMirror{
		dueMirror("m1", "done"),
		dueMirror("m2", "CANCELLED"),
	}}
	pusher := &recordingPusher{}
	svc := newReminderService(todo, &reminderBindingRepo{active: activeBinding()}, pusher)

	require.NoError(t, svc.RunTodoReminders(context.Background(), time.Now()))

	require.Empty(t, pusher.calls)
	require.Empty(t, todo.bumped)
	require.Empty(t, todo.claimed, "terminal rows are skipped before claiming")
}

func TestRunTodoRemindersNoBindingSkips(t *testing.T) {
	todo := &reminderTodoRepo{due: []*types.WorkbenchTodoMirror{dueMirror("m1", "open")}}
	pusher := &recordingPusher{}
	svc := newReminderService(todo, &reminderBindingRepo{active: nil}, pusher)

	require.NoError(t, svc.RunTodoReminders(context.Background(), time.Now()))

	require.Empty(t, pusher.calls)
	require.Empty(t, todo.bumped)
	require.Empty(t, todo.claimed)
}

func TestRunTodoRemindersTokenExpiredNoBump(t *testing.T) {
	todo := &reminderTodoRepo{due: []*types.WorkbenchTodoMirror{dueMirror("m1", "open")}}
	pusher := &recordingPusher{err: errors.New("wechat api: session timeout")}
	svc := newReminderService(todo, &reminderBindingRepo{active: activeBinding()}, pusher)

	require.NoError(t, svc.RunTodoReminders(context.Background(), time.Now()))

	require.Len(t, pusher.calls, 1)
	// 凭据过期不计数：修好凭据后下一轮还要重推这一条，认领的名额必须归还。
	require.Equal(t, []string{"m1"}, todo.released, "failed push gives the slot back")
	require.Zero(t, todo.counters["m1"], "released slot is not counted")
}

func TestRunTodoRemindersPushFailedReleases(t *testing.T) {
	todo := &reminderTodoRepo{due: []*types.WorkbenchTodoMirror{dueMirror("m1", "open")}}
	pusher := &recordingPusher{err: errors.New("network unreachable")}
	svc := newReminderService(todo, &reminderBindingRepo{active: activeBinding()}, pusher)

	require.NoError(t, svc.RunTodoReminders(context.Background(), time.Now()))

	require.Len(t, pusher.calls, 1)
	require.Equal(t, []string{"m1"}, todo.released)
	require.Zero(t, todo.counters["m1"])
}

func TestRunTodoRemindersNotWiredIsNoop(t *testing.T) {
	svc := NewAIService(nil, nil, nil, nil)
	require.NoError(t, svc.RunTodoReminders(context.Background(), time.Now()))
}

func TestRunTodoRemindersSkipsZeroRemindAt(t *testing.T) {
	m := dueMirror("m1", "open")
	m.RemindAt = time.Time{}
	todo := &reminderTodoRepo{due: []*types.WorkbenchTodoMirror{m}}
	pusher := &recordingPusher{}
	svc := newReminderService(todo, &reminderBindingRepo{active: activeBinding()}, pusher)

	require.NoError(t, svc.RunTodoReminders(context.Background(), time.Now()))

	require.Empty(t, pusher.calls)
	require.Empty(t, todo.bumped)
	require.Empty(t, todo.claimed)
}

func (r *reminderTodoRepo) ListMirrors(_ context.Context, _ uint64, _ string, _ int) ([]*types.WorkbenchTodoMirror, error) {
	return nil, nil
}

func (r *reminderTodoRepo) ListUpdatesByOwner(_ context.Context, _ uint64, _ string, _ string, _ int) ([]*types.WorkbenchTodoUpdate, error) {
	return nil, nil
}
