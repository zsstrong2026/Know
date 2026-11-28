package meetingrecording

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
)

// enqueuedTask 是一次 Enqueue 的完整快照：类型 + payload + 选项。
//
// 只看类型不够：I3 的两个坑（默认 25 次重试、默认 30 分钟超时）都藏在选项里，
// 断言必须落在 options 上。
type enqueuedTask struct {
	Type    string
	Payload []byte
	Opts    []asynq.Option
}

// recordingQueue 是记录每个任务（含选项）的假队列。
type recordingQueue struct {
	tasks  []enqueuedTask
	failOn error
}

func (q *recordingQueue) Enqueue(task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	if q.failOn != nil {
		return nil, q.failOn
	}
	q.tasks = append(q.tasks, enqueuedTask{
		Type:    task.Type(),
		Payload: append([]byte(nil), task.Payload()...),
		Opts:    append([]asynq.Option(nil), opts...),
	})
	return &asynq.TaskInfo{}, nil
}

// optionValue 按 OptionType 取选项值；没有该项时返回 nil。
func optionValue(opts []asynq.Option, kind asynq.OptionType) any {
	for _, opt := range opts {
		if opt.Type() == kind {
			return opt.Value()
		}
	}
	return nil
}

// newUploadService 装一个「一条上传录音已落库」的服务：仓储与队列都是假的。
func newUploadService(t *testing.T) (*Service, *chunkRepo, *recordingQueue) {
	t.Helper()
	rec := &types.MeetingRecording{
		ID: "rec-up", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceUpload, Status: types.MeetingStatusQueued,
		DurationMs: 2 * 60 * 60 * 1000,
	}
	repo := &chunkRepo{rec: rec}
	queue := &recordingQueue{}
	svc := NewService(repo, newCountingFiles(), queue, nil, config.MeetingRecordingConfig{})
	return svc, repo, queue
}

// 断言：转写任务带着 MaxRetry(0) 与显式超时入队，而不是吃 asynq 的默认值。
func TestEnqueueTranscribePinsRetryAndTimeout(t *testing.T) {
	svc, repo, queue := newUploadService(t)

	require.NoError(t, svc.enqueueTranscribe(context.Background(), repo.rec, RetryScope{SliceIndex: -1}))
	require.Len(t, queue.tasks, 1)

	task := queue.tasks[0]
	require.Equal(t, types.TypeMeetingTranscribe, task.Type)
	require.Equal(t, types.QueueMeeting, optionValue(task.Opts, asynq.QueueOpt))
	require.Equal(t, 0, optionValue(task.Opts, asynq.MaxRetryOpt),
		"队列层不能自动重试：那会把一条坏记录串行占住整个 meeting 队列")
	// 2 小时音频：30 分钟下限 + 6 份切片预算 = 30+240 = 270 分钟，被 4 小时上限夹住。
	require.Equal(t, 4*time.Hour, optionValue(task.Opts, asynq.TimeoutOpt))

	var payload types.MeetingTranscribePayload
	require.NoError(t, json.Unmarshal(task.Payload, &payload))
	require.Equal(t, "rec-up", payload.Recording)
	require.Equal(t, -1, payload.SliceIndex)
}

// 断言：finalize 兜底任务用固定的短超时（它只查一次记录，不该跟着音频变长），
// 并且允许重试 —— 它要靠重试等到「客户端不再发片」这个事实成立。
func TestEnqueueFinalizeUsesShortFixedTimeout(t *testing.T) {
	svc, repo, queue := newUploadService(t)

	require.NoError(t, svc.enqueueFinalize(context.Background(), repo.rec, finalizeSafetyDelay))
	require.Len(t, queue.tasks, 1)
	task := queue.tasks[0]
	require.Equal(t, types.TypeMeetingChunkFinalize, task.Type)
	require.Equal(t, finalizeMaxRetry, optionValue(task.Opts, asynq.MaxRetryOpt),
		"兜底任务必须能重试：第一次看到 uploading 是正常现象")
	require.Equal(t, finalizeTaskTimeout, optionValue(task.Opts, asynq.TimeoutOpt))
	require.Equal(t, 5*time.Minute, finalizeTaskTimeout)
	require.Equal(t, finalizeSafetyDelay, optionValue(task.Opts, asynq.ProcessInOpt),
		"兜底任务必须延迟执行，否则会与客户端自己的 finalize 抢同一行")
	require.Equal(t, 10*time.Minute, finalizeSafetyDelay)
}

// 断言：超时随音频长度增长，有下限也有上限（I3 的边界）。
//
// 时长未知（0 / 负数）不再是下限而是上限预算：探测失败的音频可能很长，
// 被提前杀掉就会留下一条没有出路（failRecording 写不进去、retryGuard 也不放行）
// 的记录。宁可多占槽位。
func TestMeetingTaskTimeoutBoundaries(t *testing.T) {
	cases := []struct {
		name string
		ms   int64
		want time.Duration
	}{
		{name: "时长未知给上限预算", ms: 0, want: unknownDurationTimeout},
		{name: "负数按未知", ms: -1, want: unknownDurationTimeout},
		{name: "未知预算等于 4 小时上限", ms: 0, want: 4 * time.Hour},
		{name: "1 分钟仍是下限", ms: 60 * 1000, want: 30 * time.Minute},
		{name: "19 分钟仍是下限", ms: 19 * 60 * 1000, want: 30 * time.Minute},
		// 20 分钟 → 1 份预算；30+40 = 70 分钟。
		{name: "20 分钟一份预算", ms: 20 * 60 * 1000, want: 70 * time.Minute},
		{name: "1 小时三份预算", ms: 60 * 60 * 1000, want: 150 * time.Minute},
		{name: "2 小时被上限夹住", ms: 2 * 60 * 60 * 1000, want: 4 * time.Hour},
		{name: "超长音频被上限夹住", ms: 24 * 60 * 60 * 1000, want: 4 * time.Hour},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, meetingTaskTimeout(tc.ms), tc.name)
	}
}

// 断言：上传会用探测出的时长入队，而不是让 2 小时的音频吃 30 分钟下限。
//
// 这是 A 的回归：旧实现 duration_ms 恒为 0，任务带着「时长未知」的预算跑，
// 长录音被提前杀掉后 failRecording 写不进去（ctx 已死），retryGuard 也不放行，
// 用户看到的是一个永远在转的加载圈。
func TestUploadProbesDurationBeforeEnqueue(t *testing.T) {
	origProbe := probeDurationFn
	probeDurationFn = func(context.Context, string) (int64, error) {
		return 2 * 60 * 60 * 1000, nil
	}
	t.Cleanup(func() { probeDurationFn = origProbe })

	svc, repo, queue := newUploadFixture(t, nil)
	rec, err := svc.Upload(callerCtx(), UploadInput{
		ItemID:   "item-a",
		Title:    "两小时周会",
		FileName: "long.m4a",
		Size:     4,
		Open:     func() ([]byte, error) { return []byte("RIFF"), nil },
	})
	require.NoError(t, err)

	require.EqualValues(t, 2*60*60*1000, repo.row.DurationMs, "探测结果必须落库")
	require.EqualValues(t, 2*60*60*1000, rec.DurationMs, "内存里的记录也要同步")
	require.Len(t, queue.tasks, 1)
	timeout, ok := optionValue(queue.tasks[0].Opts, asynq.TimeoutOpt).(time.Duration)
	require.True(t, ok)
	require.GreaterOrEqual(t, timeout, 2*time.Hour,
		"两小时的音频不能带着 30 分钟预算入队")
}

// 断言：探测失败不阻断上传 —— 行仍落库、仍入队，只是预算退回宽上限。
func TestUploadProbeFailureStillEnqueuesWithCeiling(t *testing.T) {
	origProbe := probeDurationFn
	probeDurationFn = func(context.Context, string) (int64, error) {
		return 0, errors.New("ffprobe missing")
	}
	t.Cleanup(func() { probeDurationFn = origProbe })

	svc, repo, queue := newUploadFixture(t, nil)
	rec, err := svc.Upload(callerCtx(), UploadInput{
		ItemID:   "item-a",
		Title:    "探不出来",
		FileName: "weird.m4a",
		Size:     4,
		Open:     func() ([]byte, error) { return []byte("RIFF"), nil },
	})
	require.NoError(t, err, "探测失败不是拒绝上传的理由")
	require.EqualValues(t, 0, repo.row.DurationMs, "探测失败时保持 0，而不是写一个假时长")
	require.Equal(t, types.MeetingStatusQueued, rec.Status)
	require.Len(t, queue.tasks, 1)
	require.Equal(t, unknownDurationTimeout, optionValue(queue.tasks[0].Opts, asynq.TimeoutOpt),
		"未知时长要走 4 小时上限预算，而不是 30 分钟下限")
}
