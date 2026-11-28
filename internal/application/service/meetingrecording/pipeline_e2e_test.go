package meetingrecording

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
)

// memRepo 是「真的会记住写入」的假仓储：patch 的终态守卫与整条流水线都要求
// 读回的状态能反映刚才的写入，纯 no-op 的替身测不出任何状态流转。
type memRepo struct {
	chunkRepo
	row    *types.MeetingRecording
	chunks []*types.MeetingRecordingChunk
	// updates 记录每次写入的字段（按调用顺序）。
	updates []map[string]any
}

func (r *memRepo) GetRecording(
	_ context.Context, tenantID uint64, ownerID, id string,
) (*types.MeetingRecording, error) {
	if r.row == nil || r.row.ID != id || r.row.TenantID != tenantID || r.row.OwnerID != ownerID {
		return nil, errNotFoundRow
	}
	snapshot := *r.row
	return &snapshot, nil
}

func (r *memRepo) CreateRecording(_ context.Context, rec *types.MeetingRecording) error {
	r.row = rec
	return nil
}

// UpdateFields 复刻真实仓储：只写白名单内的列，未列出的键静默丢弃。
func (r *memRepo) UpdateFields(
	_ context.Context, _ uint64, _ string, _ string, fields map[string]any,
) error {
	r.updates = append(r.updates, fields)
	if r.row == nil {
		return errNotFoundRow
	}
	for key, value := range fields {
		switch key {
		case "status":
			r.row.Status, _ = value.(string)
		case "segments":
			r.row.Segments, _ = value.(types.JSON)
		case "slice_state":
			r.row.SliceState, _ = value.(types.JSON)
		case "summary_json":
			r.row.SummaryJSON, _ = value.(types.JSON)
		case "speaker_map":
			r.row.SpeakerMap, _ = value.(types.JSON)
		case "error_code":
			r.row.ErrorCode, _ = value.(string)
		case "error_message":
			r.row.ErrorMessage, _ = value.(string)
		case "audio_path":
			r.row.AudioPath, _ = value.(string)
		case "duration_ms":
			r.row.DurationMs, _ = value.(int64)
		}
	}
	return nil
}

func (r *memRepo) ListChunks(context.Context, string) ([]*types.MeetingRecordingChunk, error) {
	return r.chunks, nil
}

// UpdateFieldsIfStatus 复刻真实仓储的状态谓词：当前状态不在 allowed 里就拒绝写入。
func (r *memRepo) UpdateFieldsIfStatus(
	_ context.Context, tenantID uint64, ownerID, id string,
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
	if err := r.UpdateFields(context.Background(), tenantID, ownerID, id, fields); err != nil {
		return false, err
	}
	return true, nil
}

func (r *memRepo) DeleteChunks(_ context.Context, _ string) error {
	r.chunks = nil
	return nil
}

// errNotFoundRow 是「读不到这一行」的替身错误（不必 import gorm）。
var errNotFoundRow = errors.New("recording not found")

// stubItemGuard 让所有条目都归当前调用者。
type stubItemGuard struct{}

func (stubItemGuard) AssertOwned(context.Context, uint64, string, string) error { return nil }

// uploadingQueue 是一个「只记录任务、不真跑」的队列。
func newUploadFixture(t *testing.T, rec *types.MeetingRecording) (*Service, *memRepo, *recordingQueue) {
	t.Helper()
	repo := &memRepo{row: rec}
	queue := &recordingQueue{}
	files := newCountingFiles()
	svc := NewService(repo, files, queue, nil, config.MeetingRecordingConfig{AudioMaxMB: 10}).
		WithItemGuard(stubItemGuard{})
	return svc, repo, queue
}

// 断言：上传成功之后行是 queued，且入队的是转写任务（不是 finalize）。
//
// 这是 C1 的服务层回归：旧实现落库后仍是 uploading 并入队 finalize，
// 而那个 handler 对上传记录什么都不做，行永远出不来。
func TestUploadEnqueuesTranscribeAndMarksQueued(t *testing.T) {
	svc, repo, queue := newUploadFixture(t, nil)

	rec, err := svc.Upload(callerCtx(), UploadInput{
		ItemID:   "item-a",
		Title:    "周会",
		FileName: "meeting.m4a",
		Size:     4,
		Open:     func() ([]byte, error) { return []byte("RIFF"), nil },
	})
	require.NoError(t, err)

	require.Equal(t, types.MeetingStatusQueued, rec.Status, "上传后必须直接进 queued")
	require.Equal(t, types.MeetingStatusQueued, repo.row.Status, "状态必须真的落库")
	require.NotEmpty(t, repo.row.AudioPath)

	require.Len(t, queue.tasks, 1)
	require.Equal(t, types.TypeMeetingTranscribe, queue.tasks[0].Type,
		"上传路径入队的必须是转写任务，finalize 只服务麦克风分片")

	var payload types.MeetingTranscribePayload
	require.NoError(t, json.Unmarshal(queue.tasks[0].Payload, &payload))
	require.Equal(t, rec.ID, payload.Recording, "payload 必须带上本条的 recording id")
	require.Equal(t, -1, payload.SliceIndex)
	require.Empty(t, payload.Scope, "默认范围是整单")
}

// sidecarStub 起一个假 sidecar：健康检查通过，每次转写回一段固定文本。
type sidecarStub struct {
	srv   *httptest.Server
	calls int32
}

func newSidecarStub(t *testing.T) *sidecarStub {
	t.Helper()
	stub := &sidecarStub{}
	stub.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "ok", "engine": "funasr", "loaded": true,
			})
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		atomic.AddInt32(&stub.calls, 1)
		offset, _ := strconv.ParseInt(r.FormValue("offset_ms"), 10, 64)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"text": "好", "durationMs": 1000,
			"segments": []map[string]any{
				{"startMs": offset, "endMs": offset + 1000, "text": "定移动端", "speaker": "spk0"},
			},
		})
	}))
	t.Cleanup(stub.srv.Close)
	return stub
}

// stubChatModel 是一个只回一份合法纪要 JSON 的 chat 模型。
type stubChatModel struct {
	calls int32
}

func (m *stubChatModel) Chat(
	context.Context, []chat.Message, *chat.ChatOptions,
) (*types.ChatResponse, error) {
	atomic.AddInt32(&m.calls, 1)
	return &types.ChatResponse{
		Content: `{"title":"周会","durationMinutes":1,"attendees":["张三"],` +
			`"keyPoints":[{"text":"定移动端","atMs":0}],"decisions":[],` +
			`"openQuestions":[],"blockers":[],"actionItems":[]}`,
	}, nil
}

func (m *stubChatModel) ChatStream(
	context.Context, []chat.Message, *chat.ChatOptions,
) (<-chan types.StreamResponse, error) {
	return nil, errors.New("not implemented")
}

func (m *stubChatModel) GetModelName() string { return "stub" }
func (m *stubChatModel) GetModelID() string   { return "stub-model" }

// stubModels 提供唯一一个默认 KnowledgeQA 模型。
type stubModels struct {
	model *stubChatModel
}

func (p *stubModels) GetChatModel(context.Context, string) (chat.Chat, error) {
	return p.model, nil
}

func (p *stubModels) ListModels(context.Context) ([]*types.Model, error) {
	return []*types.Model{{
		ID: "stub-model", Type: types.ModelTypeKnowledgeQA, IsDefault: true,
	}}, nil
}

// stubMedia 把三个 ffmpeg 调用换成纯 Go 的桩，返回一个幂等的还原函数。
//
// 为什么必须注入：CI 与开发机上不一定有 ffmpeg，而这条用例要证明的正是
// 「状态能不能从 queued 走到 ready」，与音频编码无关。
func stubMedia(t *testing.T) {
	t.Helper()
	origProbe, origNormalize, origCut := probeDurationFn, normalizeFn, cutSliceFn
	probeDurationFn = func(context.Context, string) (int64, error) { return 60 * 1000, nil }
	normalizeFn = func(_ context.Context, _ string, dir string) (string, error) {
		out := filepath.Join(dir, "norm.wav")
		if err := os.WriteFile(out, []byte("RIFF-stub"), 0o600); err != nil {
			return "", err
		}
		return out, nil
	}
	cutSliceFn = func(_ context.Context, _ string, dir string, s Slice) (string, error) {
		out := slicePath(dir, s.Index)
		if err := os.WriteFile(out, []byte("RIFF-slice"), 0o600); err != nil {
			return "", err
		}
		return out, nil
	}
	t.Cleanup(func() {
		probeDurationFn, normalizeFn, cutSliceFn = origProbe, origNormalize, origCut
	})
}

// 断言：上传 → （假队列）→ ProcessTranscribe 走完整条流水线，行落到 ready，
// segments 是合法 JSON 数组（C1 的端到端回归）。
func TestUploadThenTranscribeReachesReady(t *testing.T) {
	stubMedia(t)
	stub := newSidecarStub(t)

	svc, repo, queue := newUploadFixture(t, nil)
	svc.client = clientFor(stub.srv)
	models := &stubChatModel{}
	svc.WithChatModels(&stubModels{model: models})

	ctx := callerCtx()
	rec, err := svc.Upload(ctx, UploadInput{
		ItemID:   "item-a",
		Title:    "周会",
		FileName: "meeting.m4a",
		Size:     4,
		Open:     func() ([]byte, error) { return []byte("RIFF"), nil },
	})
	require.NoError(t, err)
	require.Len(t, queue.tasks, 1)

	// 把假队列里那条任务原样喂回 handler，模拟 worker 消费。
	task := asynq.NewTask(queue.tasks[0].Type, queue.tasks[0].Payload)
	require.NoError(t, svc.ProcessTranscribe(context.Background(), task))

	require.Equal(t, types.MeetingStatusReady, repo.row.Status, "流水线跑完必须是 ready")

	var segments []types.MeetingSegment
	require.NoError(t, json.Unmarshal(repo.row.Segments, &segments), "segments 必须是合法 JSON")
	require.NotEmpty(t, segments, "必须真的有转写内容")
	require.Equal(t, types.MeetingStatusReady, rec.Status, "内存里的 rec 也要同步")
	require.NotEmpty(t, repo.row.SummaryJSON, "纪要必须落库")
	require.Equal(t, int32(1), atomic.LoadInt32(&models.calls), "摘要只调一次模型")

	var state types.SliceState
	require.NoError(t, json.Unmarshal(repo.row.SliceState, &state))
	require.Empty(t, state.Failed, "单片成功不应有失败片号")
}

// 断言：麦克风拼装兜底对「还在上传且没有分片」返回 nil（消费掉即可），
// 对「还在上传但已有分片」返回错误（让 asynq 稍后重试），对已进流水线
// 的行返回 nil。
func TestProcessChunkFinalizeSemantics(t *testing.T) {
	taskFor := func(t *testing.T, rec *types.MeetingRecording) *asynq.Task {
		t.Helper()
		body, err := json.Marshal(types.MeetingChunkFinalizePayload{
			TenantID: rec.TenantID, OwnerID: rec.OwnerID, Recording: rec.ID,
		})
		require.NoError(t, err)
		return asynq.NewTask(types.TypeMeetingChunkFinalize, body)
	}
	// CreatedAt / UpdatedAt 必须显式给：真实行由 newRecording 写入 now，仓储再更新
	// updated_at；留零值会被看门狗的寿命判定当成「1970 年的孤儿行」直接判死，
	// 那样这里测的就不再是「还在录音」这一支。UpdatedAt 用 now 表示心跳凉了
	// （这些用例只关心分片与状态，不关心心跳），CreatedAt 用 now 表示行很新。
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	freezeClock(t, now)
	newMic := func(status string) *types.MeetingRecording {
		return &types.MeetingRecording{
			ID: "rec-mic", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
			Source: types.MeetingSourceMic, Status: status,
			CreatedAt: now.Add(-30 * time.Minute), UpdatedAt: now.Add(-10 * time.Minute),
		}
	}

	t.Run("uploading 无分片", func(t *testing.T) {
		// 客户端可能刚开录音，也可能刚开局就崩了。两种情况都只能续期一次再看看，
		// 不能把行判死（没分片不等于没在录），也不能一眼之后彻底收手。
		rec := newMic(types.MeetingStatusUploading)
		svc, repo, queue := newUploadFixture(t, rec)
		require.NoError(t, svc.ProcessChunkFinalize(context.Background(), taskFor(t, rec)))
		require.Equal(t, types.MeetingStatusUploading, repo.row.Status)
		require.Len(t, queue.tasks, 1, "零分片也要续期，否则这条行会永远停在 uploading")
		require.Equal(t, finalizeSafetyDelay, optionValue(queue.tasks[0].Opts, asynq.ProcessInOpt))
	})

	t.Run("uploading 有分片", func(t *testing.T) {
		rec := newMic(types.MeetingStatusUploading)
		svc, repo, queue := newUploadFixture(t, rec)
		repo.chunks = []*types.MeetingRecordingChunk{{RecordingID: rec.ID, Seq: 0}}
		err := svc.ProcessChunkFinalize(context.Background(), taskFor(t, rec))
		require.Error(t, err, "有分片却还没拼装：必须返回错误让 asynq 稍后重试")
		require.True(t, errors.Is(err, errFinalizeNotReady))
		require.Empty(t, queue.tasks, "心跳凉了的行交给 asynq 自己的重试，不该再续期一份")
	})

	t.Run("已进流水线", func(t *testing.T) {
		rec := newMic(types.MeetingStatusTranscribing)
		svc, _, _ := newUploadFixture(t, rec)
		require.NoError(t, svc.ProcessChunkFinalize(context.Background(), taskFor(t, rec)))
	})
}

// retryCtx 伪造 asynq 的重试元数据。
//
// asynq 把它放在自己的私有 ctx key 里，外部包构造不出来，所以生产代码把取值
// 收在 asynqRetryCount / asynqMaxRetry 两个包级变量上，这里替换它们。
func retryCtx(t *testing.T, retried, maxRetry int) {
	t.Helper()
	origCount, origMax := asynqRetryCount, asynqMaxRetry
	asynqRetryCount = func(context.Context) (int, bool) { return retried, true }
	asynqMaxRetry = func(context.Context) (int, bool) { return maxRetry, true }
	t.Cleanup(func() { asynqRetryCount, asynqMaxRetry = origCount, origMax })
}

// 断言：兜底任务在最后一次尝试时把有分片的 uploading 记录落成
// failed/upload_interrupted —— 否则它会永远停在 uploading，重试按钮也不出现。
func TestProcessChunkFinalizeFinalAttemptMarksInterrupted(t *testing.T) {
	// 时间戳必须显式给：零值 CreatedAt 会被看门狗的 6 小时寿命判定当成孤儿行，
	// 那支分支会先于心跳判定把行判死，这里要测的「心跳凉了」就走不到了。
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	freezeClock(t, now)
	rec := &types.MeetingRecording{
		ID: "rec-mic", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceMic, Status: types.MeetingStatusUploading,
		CreatedAt: now.Add(-30 * time.Minute), UpdatedAt: now.Add(-10 * time.Minute),
	}
	svc, repo, _ := newUploadFixture(t, rec)
	repo.chunks = []*types.MeetingRecordingChunk{{RecordingID: rec.ID, Seq: 0}}
	body, err := json.Marshal(types.MeetingChunkFinalizePayload{
		TenantID: 1, OwnerID: "user-a", Recording: rec.ID,
	})
	require.NoError(t, err)

	retryCtx(t, finalizeMaxRetry, finalizeMaxRetry)
	require.NoError(t, svc.ProcessChunkFinalize(context.Background(),
		asynq.NewTask(types.TypeMeetingChunkFinalize, body)))

	require.Equal(t, types.MeetingStatusFailed, repo.row.Status, "最后一次尝试必须落终态")
	require.Equal(t, types.MeetingErrUploadInterrupted, repo.row.ErrorCode)
	require.NotEmpty(t, repo.row.ErrorMessage, "文案要说明客户端已停止上传")
}

// 断言：还没到最后一次尝试时只返回错误（让 asynq 继续重试），不落终态。
func TestProcessChunkFinalizeNonFinalAttemptDefers(t *testing.T) {
	// 时间戳必须显式给：零值 CreatedAt 会被看门狗的 6 小时寿命判定当成孤儿行，
	// 那支分支会先于心跳判定把行判死，这里要测的「心跳凉了」就走不到了。
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	freezeClock(t, now)
	rec := &types.MeetingRecording{
		ID: "rec-mic", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceMic, Status: types.MeetingStatusUploading,
		CreatedAt: now.Add(-30 * time.Minute), UpdatedAt: now.Add(-10 * time.Minute),
	}
	svc, repo, _ := newUploadFixture(t, rec)
	repo.chunks = []*types.MeetingRecordingChunk{{RecordingID: rec.ID, Seq: 0}}
	body, err := json.Marshal(types.MeetingChunkFinalizePayload{
		TenantID: 1, OwnerID: "user-a", Recording: rec.ID,
	})
	require.NoError(t, err)

	retryCtx(t, 0, finalizeMaxRetry)
	err = svc.ProcessChunkFinalize(context.Background(),
		asynq.NewTask(types.TypeMeetingChunkFinalize, body))
	require.Error(t, err, "还有重试机会时应当返回错误")
	require.True(t, errors.Is(err, errFinalizeNotReady))
	require.Equal(t, types.MeetingStatusUploading, repo.row.Status, "不能提前判死")
	require.Empty(t, repo.row.ErrorCode)
}

// 断言：Lite 模式（SyncTaskExecutor）注入的 TaskRetryMetadata 同样能判出最后一次。
//
// 那条路径不经过 asynq，asynq.GetRetryCount 永远拿不到值；只看 asynq 的话兜底
// 任务在 Lite 部署下到死都不会落终态。
func TestProcessChunkFinalizeUnderstandsLiteRetryMetadata(t *testing.T) {
	// 时间戳必须显式给：零值 CreatedAt 会被看门狗的 6 小时寿命判定当成孤儿行，
	// 那支分支会先于心跳判定把行判死，这里要测的「心跳凉了」就走不到了。
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	freezeClock(t, now)
	rec := &types.MeetingRecording{
		ID: "rec-mic", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceMic, Status: types.MeetingStatusUploading,
		CreatedAt: now.Add(-30 * time.Minute), UpdatedAt: now.Add(-10 * time.Minute),
	}
	svc, repo, _ := newUploadFixture(t, rec)
	repo.chunks = []*types.MeetingRecordingChunk{{RecordingID: rec.ID, Seq: 0}}
	body, err := json.Marshal(types.MeetingChunkFinalizePayload{
		TenantID: 1, OwnerID: "user-a", Recording: rec.ID,
	})
	require.NoError(t, err)

	ctx := types.WithTaskRetryMetadata(context.Background(), finalizeMaxRetry, finalizeMaxRetry)
	require.NoError(t, svc.ProcessChunkFinalize(ctx,
		asynq.NewTask(types.TypeMeetingChunkFinalize, body)))
	require.Equal(t, types.MeetingStatusFailed, repo.row.Status)
	require.Equal(t, types.MeetingErrUploadInterrupted, repo.row.ErrorCode)
}

// 断言：StartMic 会入队一条**延迟**的 finalize 兜底任务。
//
// 这是 C 的回归：enqueueFinalize 从前没有生产调用方，客户端消失后录音永远停在
// uploading。延迟是必须的 —— 立即入队会与客户端自己的同步 finalize 抢同一行。
func TestStartMicEnqueuesDelayedFinalize(t *testing.T) {
	svc, _, queue := newUploadFixture(t, nil)

	result, err := svc.StartMic(callerCtx(), "item-a", "现场会")
	require.NoError(t, err)
	require.NotNil(t, result.Recording)

	require.Len(t, queue.tasks, 1, "StartMic 必须为学生成一条兜底任务")
	task := queue.tasks[0]
	require.Equal(t, types.TypeMeetingChunkFinalize, task.Type)
	require.Equal(t, finalizeSafetyDelay, optionValue(task.Opts, asynq.ProcessInOpt),
		"兜底任务必须延迟：立即执行会与客户端的 finalize 抢同一行")
	require.Equal(t, finalizeMaxRetry, optionValue(task.Opts, asynq.MaxRetryOpt),
		"兜底任务需要重试，不能复用转写任务的 MaxRetry(0)")

	var payload types.MeetingChunkFinalizePayload
	require.NoError(t, json.Unmarshal(task.Payload, &payload))
	require.Equal(t, result.Recording.ID, payload.Recording)
}

// 断言：改说话人只重跑摘要——不重新转写，模型只被调一次，segments 一字不动。
func TestRenameSpeakersRecomputesSummaryOnly(t *testing.T) {
	stubMedia(t)
	stub := newSidecarStub(t)

	segJSON, err := json.Marshal([]types.MeetingSegment{
		{StartMs: 0, EndMs: 1000, Text: "定移动端", Speaker: "spk0"},
	})
	require.NoError(t, err)
	rec := &types.MeetingRecording{
		ID: "rec-1", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceUpload, Status: types.MeetingStatusReady,
		Segments: segJSON, DurationMs: 60 * 1000,
	}
	svc, repo, queue := newUploadFixture(t, rec)
	svc.client = clientFor(stub.srv)
	models := &stubChatModel{}
	svc.WithChatModels(&stubModels{model: models})

	ctx := callerCtx()
	_, err = svc.RenameSpeakers(ctx, "rec-1", map[string]string{"spk0": "张三"}, true)
	require.NoError(t, err)
	require.Equal(t, types.MeetingStatusSummarizing, repo.row.Status, "重算要先把行挪出终态")
	require.Len(t, queue.tasks, 1)

	task := asynq.NewTask(queue.tasks[0].Type, queue.tasks[0].Payload)
	require.NoError(t, svc.ProcessTranscribe(ctx, task))

	require.Equal(t, int32(0), atomic.LoadInt32(&stub.calls), "改名不应再调转写")
	require.Equal(t, int32(1), atomic.LoadInt32(&models.calls), "摘要只跑一次")
	require.Equal(t, string(segJSON), string(repo.row.Segments), "segments 必须原样保留")
	require.Equal(t, types.MeetingStatusReady, repo.row.Status)

	// 名字通过 speaker_map 生效，而不是改写 segments（原文保持可追溯）。
	var stored map[string]string
	require.NoError(t, json.Unmarshal(repo.row.SpeakerMap, &stored))
	require.Equal(t, "张三", stored["spk0"])
}
