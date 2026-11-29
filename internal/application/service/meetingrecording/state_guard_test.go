package meetingrecording

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/config"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

// snapshotRepo 每次读取都返回副本，忠实复刻真实仓储的「读出一份快照」语义。
//
// 直接用 chunkRepo 会让内存里的 rec 与「库里的行」是同一个指针，patch 的
// 终态守卫就会看到自己刚写进去的值，测不出竞态。
type snapshotRepo struct {
	partRepoStub
	chunkRepo
	row *types.MeetingRecording
	// updates 记录每一次成功写入（按调用顺序），用来断言「写没写」。
	updates []map[string]any
}

func (r *snapshotRepo) GetRecording(
	_ context.Context, tenantID uint64, ownerID, id string,
) (*types.MeetingRecording, error) {
	if r.row == nil || r.row.ID != id || r.row.TenantID != tenantID || r.row.OwnerID != ownerID {
		return nil, gorm.ErrRecordNotFound
	}
	snapshot := *r.row
	return &snapshot, nil
}

func (r *snapshotRepo) UpdateFields(
	_ context.Context, _ uint64, _ string, _ string, fields map[string]any,
) error {
	// 复刻真实仓储：只写白名单内的列，这里只关心 status（其余列测试不读）。
	r.updates = append(r.updates, fields)
	if next, ok := fields["status"].(string); ok {
		r.row.Status = next
	}
	return nil
}

// UpdateFieldsIfStatus 复刻仓储的状态谓词：不在 allowed 里就一个字都不写。
// 真实实现是一条带 WHERE status IN (?) 的 UPDATE，这里把它压成同一语义。
func (r *snapshotRepo) UpdateFieldsIfStatus(
	_ context.Context, _ uint64, _ string, _ string,
	allowed []string, fields map[string]any,
) (bool, error) {
	if r.row == nil {
		return false, nil
	}
	matched := false
	for _, status := range allowed {
		if r.row.Status == status {
			matched = true
			break
		}
	}
	if !matched {
		return false, nil
	}
	if err := r.UpdateFields(context.Background(), 0, "", "", fields); err != nil {
		return false, err
	}
	return true, nil
}

// consecutiveStatusUpdates 返回每一次写入里带的 status（没有就记空串）。
func consecutiveStatusUpdates(updates []map[string]any) []string {
	out := make([]string, 0, len(updates))
	for _, fields := range updates {
		next, _ := fields["status"].(string)
		out = append(out, next)
	}
	return out
}

// allStatuses 是状态机的全部取值，表驱动测试按它逐行跑。
var allStatuses = []string{
	types.MeetingStatusUploading,
	types.MeetingStatusQueued,
	types.MeetingStatusPreprocessing,
	types.MeetingStatusTranscribing,
	types.MeetingStatusSummarizing,
	types.MeetingStatusReady,
	types.MeetingStatusPartial,
	types.MeetingStatusFailed,
	types.MeetingStatusCancelled,
}

// 断言：Retry 只在终态（ready / partial / failed）放行，cancelled 与所有
// 中间态都被 409 挡下（I2a 的状态机表）。
func TestRetryGuardStatusMatrix(t *testing.T) {
	// 期望值单独写一遍而不是由 IsTerminal() 推出来：这张表就是契约本身，
	// 用被测逻辑生成期望值等于什么都没断言。
	expectConflict := map[string]bool{
		types.MeetingStatusUploading:     true,
		types.MeetingStatusQueued:        true,
		types.MeetingStatusPreprocessing: true,
		types.MeetingStatusTranscribing:  true,
		types.MeetingStatusSummarizing:   true,
		types.MeetingStatusReady:         false,
		types.MeetingStatusPartial:       false,
		types.MeetingStatusFailed:        false,
		types.MeetingStatusCancelled:     true,
	}
	for _, status := range allStatuses {
		err := retryGuard(status)
		if expectConflict[status] {
			require.Error(t, err, "status=%s 必须拒绝重试", status)
			var appErr *apperrors.AppError
			require.True(t, errors.As(err, &appErr), "status=%s 必须是 AppError", status)
			require.Equal(t, apperrors.ErrConflict, appErr.Code, "status=%s 要用 409", status)
			continue
		}
		require.NoError(t, err, "status=%s 应当允许重试", status)
	}
}

// 断言：Retry 对中间态的拒绝真的发生在服务层（不只是守卫函数单测）。
func TestRetryRejectsInFlightRecording(t *testing.T) {
	svc, repo, queue := newUploadService(t)
	repo.rec.Status = types.MeetingStatusTranscribing

	_, err := svc.Retry(callerCtx(), "rec-up", "")
	require.Error(t, err, "中间态不能重试")
	require.Empty(t, queue.tasks, "被拒绝的重试不应入队")
}

// 断言：Retry 在终态放行并入队，状态推到 queued。
func TestRetryAllowsTerminalRecording(t *testing.T) {
	svc, repo, queue := newUploadService(t)
	repo.rec.Status = types.MeetingStatusFailed

	rec, err := svc.Retry(callerCtx(), "rec-up", "")
	require.NoError(t, err)
	require.Equal(t, types.MeetingStatusQueued, rec.Status)
	require.Len(t, queue.tasks, 1)
	require.Equal(t, types.TypeMeetingTranscribe, queue.tasks[0].Type)
}

// 断言：patch 在终态行上拒绝写入；patchForce 放行 ready/partial/failed，
// 但两者都跨不过 cancelled（I2b 的状态机表）。
func TestPatchTerminalStatusMatrix(t *testing.T) {
	for _, status := range allStatuses {
		terminal := status == types.MeetingStatusReady || status == types.MeetingStatusPartial ||
			status == types.MeetingStatusFailed

		t.Run("patch/"+status, func(t *testing.T) {
			repo := &snapshotRepo{row: &types.MeetingRecording{
				ID: "rec-1", TenantID: 1, OwnerID: "u1", Status: status,
			}}
			svc := NewService(repo, nil, nil, nil, config.MeetingRecordingConfig{})
			rec := *repo.row

			err := svc.patch(context.Background(), &rec, map[string]any{"status": types.MeetingStatusReady})
			if terminal || status == types.MeetingStatusCancelled {
				require.Error(t, err, "status=%s 的普通 patch 必须被拒绝", status)
				require.True(t, errors.Is(err, errRecordingTerminal), "status=%s", status)
				require.Empty(t, repo.updates, "被拒绝的写入不能落到仓储")
				return
			}
			require.NoError(t, err, "status=%s 应当允许进度回写", status)
			require.Len(t, repo.updates, 1)
		})

		t.Run("patchForce/"+status, func(t *testing.T) {
			repo := &snapshotRepo{row: &types.MeetingRecording{
				ID: "rec-1", TenantID: 1, OwnerID: "u1", Status: status,
			}}
			svc := NewService(repo, nil, nil, nil, config.MeetingRecordingConfig{})
			rec := *repo.row

			err := svc.patchForce(context.Background(), &rec, map[string]any{"status": types.MeetingStatusFailed})
			if status == types.MeetingStatusCancelled {
				require.Error(t, err, "cancelled 连 patchForce 也不能覆盖")
				require.Empty(t, repo.updates)
				return
			}
			require.NoError(t, err, "status=%s 允许强制写入", status)
			require.Len(t, repo.updates, 1)
		})
	}
}

// 断言：取消之后跑完的孤儿 worker 无法把行翻回 ready。
//
// 这是取消语义的保护点：asynq 里已派发的任务不能被中断，只能靠写入时的
// 状态谓词把它的结果丢掉。
func TestCancelledWorkerCannotFlipRecordingBackToReady(t *testing.T) {
	repo := &snapshotRepo{row: &types.MeetingRecording{
		ID: "rec-1", TenantID: 1, OwnerID: "u1", Status: types.MeetingStatusCancelled,
	}}
	svc := NewService(repo, nil, nil, nil, config.MeetingRecordingConfig{})

	// worker 手里的 rec 是取消之前读出来的副本，状态还停在 transcribing。
	stale := &types.MeetingRecording{
		ID: "rec-1", TenantID: 1, OwnerID: "u1", Status: types.MeetingStatusTranscribing,
	}
	err := svc.patch(context.Background(), stale, map[string]any{"status": types.MeetingStatusReady})
	require.Error(t, err, "取消之后不允许翻回 ready")
	require.Equal(t, types.MeetingStatusCancelled, repo.row.Status)
	require.Empty(t, repo.updates)

	// 失败落库同样跨不过取消：它用的是 patchForce，但 cancelled 是硬边界。
	err = svc.failRecording(context.Background(), stale, types.MeetingErrEngineUnavailable, "boom")
	require.Error(t, err)
	require.Equal(t, types.MeetingStatusCancelled, repo.row.Status)
}

// raceRepo 在「写入真正落库前」插入一次并发取消，用来复现 TOCTOU 窗口。
//
// 旧实现是「先 GetRecording 判定、再 UpdateFields 写入」；把取消放在这两步之间，
// 写入就会覆盖掉 cancelled。新实现把状态放进 UPDATE 的谓词里，窗口不存在 ——
// 这里把取消插在 UPDATE 之前，正是最接近真实竞态的那个瞬间。
type raceRepo struct {
	partRepoStub
	snapshotRepo
	// cancelBeforeWrite 为真时，写入执行前先把行改成 cancelled（模拟用户并发取消）。
	cancelBeforeWrite bool
}

func (r *raceRepo) UpdateFieldsIfStatus(
	ctx context.Context, tenantID uint64, ownerID, id string,
	allowed []string, fields map[string]any,
) (bool, error) {
	if r.cancelBeforeWrite {
		r.row.Status = types.MeetingStatusCancelled
	}
	return r.snapshotRepo.UpdateFieldsIfStatus(ctx, tenantID, ownerID, id, allowed, fields)
}

// 断言：worker 回写时若行已被并发取消，写入必须被拒绝，状态保持 cancelled。
//
// 这是 B 的回归：advisory「先读后写」在两次调用之间留了一个窗口，取消会被
// 覆盖成 ready —— cancelled → ready 因此是可达的。现在谓词与更新在同一条
// UPDATE 里，那个窗口消失。
func TestPatchRefusedWhenCancelLandsMidFlight(t *testing.T) {
	repo := &raceRepo{
		snapshotRepo: snapshotRepo{row: &types.MeetingRecording{
			ID: "rec-1", TenantID: 1, OwnerID: "u1", Status: types.MeetingStatusTranscribing,
		}},
		cancelBeforeWrite: true,
	}
	svc := NewService(repo, nil, nil, nil, config.MeetingRecordingConfig{})
	rec := *repo.row

	err := svc.patch(context.Background(), &rec, map[string]any{"status": types.MeetingStatusReady})
	require.Error(t, err, "并发取消之后的写入必须被拒绝")
	require.True(t, errors.Is(err, errRecordingTerminal))
	require.Equal(t, types.MeetingStatusCancelled, repo.row.Status, "cancelled 不能被覆盖")
	require.Empty(t, repo.updates, "被拒绝的写入不能落到仓储")
	require.NotEqual(t, types.MeetingStatusReady, rec.Status, "内存里的副本也不该被改成 ready")
}

// uploadRaceRepo 在「建行之后、置 queued 之前」插入一次并发取消。
//
// 复现的是上传路径上最后一条 cancelled → ready 的活路：CreateRecording 落成
// uploading，用户在这之后立刻点取消（行变 cancelled），而 Upload 紧接着写
// status=queued。无条件写会把 cancelled 覆盖成 queued，于是队列里那个 worker
// 的守卫（只拒绝终态）全部放行，取消彻底失效。
type uploadRaceRepo struct {
	partRepoStub
	memRepo
	cancelBeforeStatusWrite bool
}

func (r *uploadRaceRepo) UpdateFieldsIfStatus(
	ctx context.Context, tenantID uint64, ownerID, id string,
	allowed []string, fields map[string]any,
) (bool, error) {
	if r.cancelBeforeStatusWrite {
		r.row.Status = types.MeetingStatusCancelled
	}
	return r.memRepo.UpdateFieldsIfStatus(ctx, tenantID, ownerID, id, allowed, fields)
}

// 断言：上传路径的「置 queued」必须带状态谓词 —— 行在写之前被取消时不覆盖、不入队。
func TestUploadRefusesToQueueAfterCancel(t *testing.T) {
	repo := &uploadRaceRepo{cancelBeforeStatusWrite: true}
	queue := &recordingQueue{}
	svc := NewService(repo, newCountingFiles(), queue, nil, config.MeetingRecordingConfig{AudioMaxMB: 10}).
		WithItemGuard(stubItemGuard{})

	rec, err := svc.Upload(callerCtx(), UploadInput{
		ItemID:   "item-a",
		Title:    "刚建就取消",
		FileName: "meeting.m4a",
		Size:     4,
		Open:     func() ([]byte, error) { return []byte("RIFF"), nil },
	})
	require.NoError(t, err, "取消是用户的选择，不是上传失败")
	require.Equal(t, types.MeetingStatusCancelled, repo.row.Status,
		"cancelled 不能被一次无条件的 queued 写入覆盖")
	require.Empty(t, queue.tasks, "行已经不在 uploading，不能再派一个注定被守卫拒绝的 worker")
	require.NotEqual(t, types.MeetingStatusQueued, rec.Status,
		"返回的副本也不能声称自己已经排队")
}

// 断言：两种模式允许写入的状态集合就是状态机契约。
func TestPatchableStatusesContract(t *testing.T) {
	inFlight := []string{
		types.MeetingStatusUploading, types.MeetingStatusQueued,
		types.MeetingStatusPreprocessing, types.MeetingStatusTranscribing,
		types.MeetingStatusSummarizing,
	}
	require.Equal(t, inFlight, patchableStatuses(patchIfInFlight),
		"普通 patch 只写中间态：终态是取消/完成生效的地方")
	require.Equal(t,
		append(append([]string{}, inFlight...),
			types.MeetingStatusReady, types.MeetingStatusPartial, types.MeetingStatusFailed),
		patchableStatuses(patchForce),
		"force 放行终态，但 cancelled 永远是硬边界")
	require.NotContains(t, patchableStatuses(patchForce), types.MeetingStatusCancelled)
}

// 断言：scope=summary 的重试同样只在终态放行，且必须先有转写。
//
// I2a 的例外条款是「summary 在 ready/partial/failed 时允许」：这三态本就是
// 终态，所以它与整单重试用同一张准入表，额外只多一条 HasTranscript 前置。
func TestRetrySummaryScopeMatrix(t *testing.T) {
	segments, err := json.Marshal([]types.MeetingSegment{
		{StartMs: 0, EndMs: 1000, Text: "定移动端", Speaker: "spk0"},
	})
	require.NoError(t, err)

	for _, status := range allStatuses {
		t.Run(status, func(t *testing.T) {
			svc, repo, queue := newUploadService(t)
			repo.rec.Status = status
			repo.rec.Segments = segments

			_, err := svc.Retry(callerCtx(), "rec-up", "summary")
			terminal := status == types.MeetingStatusReady || status == types.MeetingStatusPartial ||
				status == types.MeetingStatusFailed
			if terminal {
				require.NoError(t, err, "status=%s 的 summary 重试应当放行", status)
				require.Len(t, queue.tasks, 1)
				return
			}
			require.Error(t, err, "status=%s 的 summary 重试必须被拒绝", status)
			require.Empty(t, queue.tasks)
		})
	}
}
