package meetingrecording

import (
	"context"
	"encoding/json"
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

// 断言：finalize 兜底任务用固定的短超时（它只查一次记录，不该跟着音频变长）。
func TestEnqueueFinalizeUsesShortFixedTimeout(t *testing.T) {
	svc, repo, queue := newUploadService(t)

	require.NoError(t, svc.enqueueFinalize(context.Background(), repo.rec))
	require.Len(t, queue.tasks, 1)
	task := queue.tasks[0]
	require.Equal(t, types.TypeMeetingChunkFinalize, task.Type)
	require.Equal(t, 0, optionValue(task.Opts, asynq.MaxRetryOpt))
	require.Equal(t, finalizeTaskTimeout, optionValue(task.Opts, asynq.TimeoutOpt))
	require.Equal(t, 5*time.Minute, finalizeTaskTimeout)
}

// 断言：超时随音频长度增长，有下限也有上限（I3 的边界）。
func TestMeetingTaskTimeoutBoundaries(t *testing.T) {
	cases := []struct {
		name string
		ms   int64
		want time.Duration
	}{
		{name: "时长未知", ms: 0, want: 30 * time.Minute},
		{name: "负数按未知", ms: -1, want: 30 * time.Minute},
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
