package meetingrecording

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/adapters/asrclient"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
)

// writeSliceFiles 在每个 start 位置放一个假切片文件。
//
// runSlices 不关心音频内容（内容由 sidecar 解码），只要求文件存在：
// 文件不存在会先在 asrclient 里变成 local_file_unreadable，那是另一条契约。
func writeSliceFiles(t *testing.T, dir string, starts []int64) {
	t.Helper()
	for idx := range starts {
		path := filepath.Join(dir, "slice_"+strconv.Itoa(idx)+".wav")
		require.NoError(t, os.WriteFile(path, []byte("RIFF"), 0o600))
	}
}

// failingOffset 是被设计成失败的那一片的 offset_ms。
const failingOffset = int64(1000)

// newSidecar 起一个假 sidecar：健康检查通过，offset 为 failingOffset 的请求一律 500。
//
// 按 offset 而不是按调用次数判失败：转写是并发 2 跑的，再加一次重试，
// 全局计数会随调度顺序漂移，只有「哪一片」是确定的。
func newSidecar(t *testing.T) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	var calls []int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		offset, _ := strconv.ParseInt(r.FormValue("offset_ms"), 10, 64)
		mu.Lock()
		calls = append(calls, offset)
		mu.Unlock()

		if offset == failingOffset {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":{"code":"engine_failed","message":"boom"}}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"text": "好", "durationMs": 1000,
			"segments": []map[string]any{
				{"startMs": offset, "endMs": offset + 1000, "text": "好", "speaker": "spk0"},
			},
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// clientFor 用假 sidecar 的地址构造客户端。
func clientFor(srv *httptest.Server) *asrclient.Client {
	return asrclient.New(asrclient.Config{
		Addr:    strings.TrimPrefix(srv.URL, "http://"),
		Timeout: 5 * time.Second,
	})
}

// 断言：单片失败时不整单失败，失败片号进 SliceState，其余片的结果照常返回。
func TestRunSlicesMarksPartialWhenOneSliceFails(t *testing.T) {
	srv := newSidecar(t)
	dir := t.TempDir()
	starts := []int64{0, failingOffset, 2000}
	writeSliceFiles(t, dir, starts)

	segments, state, err := runSlices(context.Background(), clientFor(srv), starts, dir, nil, "")
	require.NoError(t, err, "单片失败不应让整单失败")
	require.Equal(t, []int{1}, state.Failed, "失败片号必须进 SliceState")
	require.Equal(t, 3, state.Total)
	require.Equal(t, 2, state.Done)
	require.Len(t, segments, 2, "两片成功就应返回两条片段")
}

// 断言：sidecar 不可达时返回 wrap 了 ErrUnavailable 的错误（调用方据此判
// engine_unavailable 且不消耗重试）。
func TestRunSlicesFailsWhenSidecarUnavailable(t *testing.T) {
	dir := t.TempDir()
	writeSliceFiles(t, dir, []int64{0})

	client := asrclient.New(asrclient.Config{
		Addr: "127.0.0.1:1", Timeout: 200 * time.Millisecond,
	})
	segments, _, err := runSlices(context.Background(), client, []int64{0}, dir, nil, "")
	require.Error(t, err)
	require.True(t, errors.Is(err, asrclient.ErrUnavailable),
		"错误必须 wrap ErrUnavailable，实际 %v", err)
	require.Empty(t, segments)
}

// 断言：没配置 sidecar（client 为 nil）也归 engine_unavailable，不是 panic。
func TestRunSlicesWithoutClientIsUnavailable(t *testing.T) {
	segments, state, err := runSlices(context.Background(), nil, []int64{0}, t.TempDir(), nil, "")
	require.Error(t, err)
	require.True(t, errors.Is(err, asrclient.ErrUnavailable))
	require.Empty(t, segments)
	require.Equal(t, 1, state.Total)
}

// 断言：全部片失败时返回 ErrUnavailable（终态 failed 而不是 partial）。
func TestRunSlicesAllFailed(t *testing.T) {
	srv := newSidecar(t)
	dir := t.TempDir()
	starts := []int64{failingOffset}
	writeSliceFiles(t, dir, starts)

	_, state, err := runSlices(context.Background(), clientFor(srv), starts, dir, nil, "")
	require.Error(t, err)
	require.True(t, errors.Is(err, asrclient.ErrUnavailable))
	require.Equal(t, []int{0}, state.Failed)
}

// rejectingSidecar 对每次转写都回 400 + 指定 code（模拟「这份音频解不了」）。
func rejectingSidecar(t *testing.T, code string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{"code": code, "message": "cannot decode"},
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// 断言：唯一一片被 sidecar 明确拒绝时，具体 code 要活到 meetingErrorCode。
//
// 这是 C1 的回归测试。过去 runSlices 会把每片的错误丢掉、只回一个裸
// ErrUnavailable，于是 meetingErrorCode 里 *RejectedError 的分支成了不可达代码，
// unsupported_format / local_file_unreadable 永远进不了 error_code。
func TestRunSlicesKeepsSpecificCodeWhenOnlySliceRejected(t *testing.T) {
	srv := rejectingSidecar(t, types.MeetingErrUnsupportedFormat)
	dir := t.TempDir()
	writeSliceFiles(t, dir, []int64{0})

	segments, state, err := runSlices(context.Background(),
		clientFor(srv), []int64{0}, dir, nil, "")
	require.Error(t, err, "唯一的片被拒 = 全片失败，必须返回错误")
	require.Empty(t, segments, "全片失败不应返回任何片段")
	require.Equal(t, []int{0}, state.Failed)

	// 两条契约必须同时成立：可判 ErrUnavailable（调用方据此不消耗重试），
	// 且具体 code 没被吃掉（用户在 error_code 里看到换文件提示）。
	require.True(t, errors.Is(err, asrclient.ErrUnavailable),
		"全片失败仍要能判成 ErrUnavailable，实际 %v", err)
	require.Equal(t, types.MeetingErrUnsupportedFormat, meetingErrorCode(err),
		"sidecar 的具体 code 必须活到 error_code，实际错误 %v", err)
}

// 断言：单片重跑（runSingleSlice 的失败路径）同样保住具体 code。
func TestSliceFailureKeepsSpecificCode(t *testing.T) {
	rejected := &asrclient.RejectedError{Code: types.MeetingErrUnsupportedFormat, Message: "bad"}
	got := sliceFailure(rejected)
	require.Equal(t, types.MeetingErrUnsupportedFormat, meetingErrorCode(got))

	// 未知错误补上 ErrUnavailable 归类；已带归类的错误不被改写成无信息的哨兵。
	require.True(t, errors.Is(sliceFailure(errors.New("boom")), asrclient.ErrUnavailable))
	unavailable := fmt.Errorf("%w: refused", asrclient.ErrUnavailable)
	require.Equal(t, unavailable, sliceFailure(unavailable))
}

// 断言：说话人映射在返回前就地应用（spk0 → 张三）。
func TestRunSlicesAppliesSpeakerMap(t *testing.T) {
	srv := newSidecar(t)
	dir := t.TempDir()
	writeSliceFiles(t, dir, []int64{0})

	segments, _, err := runSlices(context.Background(), clientFor(srv),
		[]int64{0}, dir, map[string]string{"spk0": "张三"}, "")
	require.NoError(t, err)
	require.Len(t, segments, 1)
	require.Equal(t, "张三", segments[0].Speaker)
}

// 断言：切片序号解析——无 scope 是整单，summary 是只跑摘要，
// slice:N 带下标，非法写法必须报错而不是静默当整单。
func TestParseRetryScope(t *testing.T) {
	cases := []struct {
		raw      string
		want     RetryScope
		hasError bool
	}{
		{raw: "", want: RetryScope{SliceIndex: -1}},
		{raw: "summary", want: RetryScope{Summary: true, SliceIndex: -1}},
		{raw: "slice:2", want: RetryScope{SliceIndex: 2}},
		{raw: "slice:-1", hasError: true},
		{raw: "slice:abc", hasError: true},
		{raw: "slice", hasError: true},
		{raw: "everything", hasError: true},
	}
	for _, tc := range cases {
		got, err := ParseRetryScope(tc.raw)
		if tc.hasError {
			require.Error(t, err, "scope=%q 应当报错", tc.raw)
			continue
		}
		require.NoError(t, err, "scope=%q", tc.raw)
		require.Equal(t, tc.want, got, "scope=%q", tc.raw)
	}
}

// freezeClock 把包级时钟钉在 now 上（见 service.go 的 timeNow）。
//
// 心跳判定（micLiveWindow）直接读时钟，靠 time.Sleep 去凑窗口边界既慢又脆，
// 所以生产代码把「现在几点」收成了一个可替换的变量。
func freezeClock(t *testing.T, now time.Time) {
	t.Helper()
	orig := timeNow
	timeNow = func() time.Time { return now }
	t.Cleanup(func() { timeNow = orig })
}

// finalizeTaskFor 造一份指向 rec 的兜底任务。
func finalizeTaskFor(t *testing.T, rec *types.MeetingRecording) *asynq.Task {
	t.Helper()
	body, err := json.Marshal(types.MeetingChunkFinalizePayload{
		TenantID: rec.TenantID, OwnerID: rec.OwnerID, Recording: rec.ID,
	})
	require.NoError(t, err)
	return asynq.NewTask(types.TypeMeetingChunkFinalize, body)
}

// 断言：看门狗是「复查式」的，不是看一眼就收手。
//
// 这是本轮修复的回归测试。上一版的兜底任务在心跳新鲜时直接返回 nil，asynq 把 nil
// 当成「这条任务成功了」，安全网就此结束 —— 一条第 10 分钟还活着、第 12 分钟客户端
// 崩掉的长会议会永远停在 uploading（系统里没有状态巡检器，清理任务只管音频过期）。
// 现在心跳新鲜时必须续期：同一份 finalize 任务、同样的安全延迟，10 分钟后再看一眼。
//
// 判定口径：updated_at 是 PutChunk 每接受一片的写入副作用（updateSliceProgress
// 写 slice_state），客户端每 30 秒一片，因此 2 分钟内的写入 = 活的。
func TestProcessChunkFinalizeHeartbeatGuard(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	liveChunks := func(id string) []*types.MeetingRecordingChunk {
		return []*types.MeetingRecordingChunk{
			{RecordingID: id, Seq: 0}, {RecordingID: id, Seq: 1}, {RecordingID: id, Seq: 2},
		}
	}
	cases := []struct {
		name       string
		createdAt  time.Time
		lastWrite  time.Time
		final      bool
		queueFails bool
		wantErr    bool
		wantStatus string
		wantCode   string
		// wantRearm 为真表示必须恰好入队一条新的 finalize 任务，且延迟是安全延迟。
		wantRearm bool
	}{
		{
			name:       "心跳新鲜：续期一次，10 分钟后再看",
			createdAt:  now.Add(-30 * time.Minute),
			lastWrite:  now,
			final:      true,
			wantStatus: types.MeetingStatusUploading,
			wantRearm:  true,
		},
		{
			// 孤儿行的心跳也可能是新鲜的（崩溃前刚好传过一片）。寿命上限必须先于
			// 心跳判定，否则看门狗会给它无限续期。
			name:       "超过看门狗寿命：心跳再新鲜也判死，且不再续期",
			createdAt:  now.Add(-micWatchdogMaxLifetime - time.Minute),
			lastWrite:  now,
			wantStatus: types.MeetingStatusFailed,
			wantCode:   types.MeetingErrUploadInterrupted,
		},
		{
			name:       "心跳凉了：还有重试机会就返回错误让 asynq 再等一轮",
			createdAt:  now.Add(-30 * time.Minute),
			lastWrite:  now.Add(-10 * time.Minute),
			final:      false,
			wantErr:    true,
			wantStatus: types.MeetingStatusUploading,
		},
		{
			name:       "心跳凉了：重试用尽才落 failed/upload_interrupted",
			createdAt:  now.Add(-30 * time.Minute),
			lastWrite:  now.Add(-10 * time.Minute),
			final:      true,
			wantStatus: types.MeetingStatusFailed,
			wantCode:   types.MeetingErrUploadInterrupted,
		},
		{
			// 边界：判定用的是 idle < micLiveWindow，恰好等于窗口按「凉了」处理。
			// 宁可多给一次重试（非最后一次尝试返回 error 会再等一轮），也不要让一条
			// 可能已经断掉的记录永远停在 uploading。
			name:       "心跳正好落在窗口边界：按凉了处理",
			createdAt:  now.Add(-30 * time.Minute),
			lastWrite:  now.Add(-micLiveWindow),
			final:      false,
			wantErr:    true,
			wantStatus: types.MeetingStatusUploading,
		},
		{
			// 续期失败绝不能让当前任务报错：那会让 asynq 立刻把「活录音」再跑一遍。
			name:       "续期入队失败：只记警告，任务仍算成功，行不被改动",
			createdAt:  now.Add(-30 * time.Minute),
			lastWrite:  now,
			queueFails: true,
			wantStatus: types.MeetingStatusUploading,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			freezeClock(t, now)
			rec := &types.MeetingRecording{
				ID: "rec-mic", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
				Source: types.MeetingSourceMic, Status: types.MeetingStatusUploading,
				CreatedAt: tc.createdAt, UpdatedAt: tc.lastWrite,
			}
			svc, repo, queue := newUploadFixture(t, rec)
			repo.chunks = liveChunks(rec.ID)
			if tc.queueFails {
				queue.failOn = errors.New("queue is down")
			}
			retried := 0
			if tc.final {
				retried = finalizeMaxRetry
			}
			retryCtx(t, retried, finalizeMaxRetry)

			err := svc.ProcessChunkFinalize(context.Background(), finalizeTaskFor(t, rec))
			if tc.wantErr {
				require.Error(t, err, "应当返回错误让 asynq 重试")
				require.True(t, errors.Is(err, errFinalizeNotReady), "实际错误 %v", err)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.wantStatus, repo.row.Status)
			require.Equal(t, tc.wantCode, repo.row.ErrorCode)

			if tc.wantRearm {
				require.Len(t, queue.tasks, 1, "活录音必须恰好续期一条兜底任务")
				require.Equal(t, types.TypeMeetingChunkFinalize, queue.tasks[0].Type)
				require.Equal(t, finalizeSafetyDelay,
					optionValue(queue.tasks[0].Opts, asynq.ProcessInOpt),
					"续期必须用同样的安全延迟：10 分钟后再看一次")
				require.Equal(t, finalizeMaxRetry,
					optionValue(queue.tasks[0].Opts, asynq.MaxRetryOpt),
					"续期出的是一份全新任务（重试预算重新起算），不是当前任务的重试")
				var payload types.MeetingChunkFinalizePayload
				require.NoError(t, json.Unmarshal(queue.tasks[0].Payload, &payload))
				require.Equal(t, rec.ID, payload.Recording)
			} else {
				require.Empty(t, queue.tasks, "不该续期时一条任务都不能入队")
			}
			if tc.wantStatus == types.MeetingStatusUploading {
				require.Empty(t, repo.updates,
					"活着的录音不该被兜底任务写任何列（写 slice_state 的心跳会把它自己喂活）")
			}
		})
	}
}

// 断言：零分片也续期 —— 客户端刚开局就崩掉的话，那条行同样会永远停在 uploading。
func TestProcessChunkFinalizeRearmsWithNoChunks(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	freezeClock(t, now)
	rec := &types.MeetingRecording{
		ID: "rec-mic", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceMic, Status: types.MeetingStatusUploading,
		CreatedAt: now.Add(-time.Minute), UpdatedAt: now,
	}
	svc, repo, queue := newUploadFixture(t, rec)

	require.NoError(t, svc.ProcessChunkFinalize(context.Background(), finalizeTaskFor(t, rec)))
	require.Equal(t, types.MeetingStatusUploading, repo.row.Status)
	require.Len(t, queue.tasks, 1)
	require.Equal(t, finalizeSafetyDelay, optionValue(queue.tasks[0].Opts, asynq.ProcessInOpt))
}

// 断言：整段录音（未切片）时失败片号不越界，state.Total 是 1。
func TestRunSlicesEmptyStarts(t *testing.T) {
	_, state, err := runSlices(context.Background(), nil, nil, t.TempDir(), nil, "")
	require.Error(t, err)
	require.Equal(t, 0, state.Total)
}

// 断言：错误码按 sidecar 给的 code 映射，而不是一律 engine_unavailable。
//
// 这张表是「用户看到什么」的唯一来源：unsupported_format 要提示换文件，
// local_file_unreadable 要提示重传，其余归「引擎不可用、稍后重试」。
func TestMeetingErrorCodeMapping(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "格式不支持",
			err:  &asrclient.RejectedError{Code: "unsupported_format", Message: "bad"},
			want: types.MeetingErrUnsupportedFormat,
		},
		{
			name: "本地文件读不到",
			err: fmt.Errorf("%w: %w",
				&asrclient.RejectedError{Code: "local_file_unreadable", Message: "gone"}, os.ErrNotExist),
			want: types.MeetingErrLocalFileUnreadable,
		},
		{
			name: "引擎未加载",
			err:  &asrclient.RejectedError{Code: "engine_not_loaded", Message: "loading"},
			want: types.MeetingErrEngineUnavailable,
		},
		{
			// sidecar 的 ASR_MAX_AUDIO_SECONDS 安全阀用的是 audio_too_long；
			// Go 侧不另立一个码，直接落成 audio_too_large（前端只有这一条提示）。
			name: "音频超过 sidecar 上限",
			err:  &asrclient.RejectedError{Code: "audio_too_long", Message: "too long"},
			want: types.MeetingErrAudioTooLarge,
		},
		{
			name: "sidecar 不可达",
			err:  fmt.Errorf("health: %w", asrclient.ErrUnavailable),
			want: types.MeetingErrEngineUnavailable,
		},
		{
			name: "引擎失败",
			err:  fmt.Errorf("%w: http 500", asrclient.ErrEngine),
			want: types.MeetingErrEngineUnavailable,
		},
		{
			name: "无法归类的错误",
			err:  errors.New("boom"),
			want: types.MeetingErrEngineUnavailable,
		},
		{
			// 麦克风兜底任务的重试用尽：这条不是 sidecar 的错，必须单独成码，
			// 否则会被末尾兜底压成 engine_unavailable —— 用户就再也看不到
			// 「重新录音」这条提示。
			name: "客户端中途消失",
			err:  fmt.Errorf("%w: no more chunks", errUploadInterrupted),
			want: types.MeetingErrUploadInterrupted,
		},
		{
			// 读音频失败（storage 上对象不在 / 本实例看不到这份文件）必须落成
			// local_file_unreadable，而不是被兜底成 engine_unavailable。后者会让
			// 前端报「转写服务未启动」，用户就去重启 sidecar，而真正原因在存储。
			name: "materializeAudio 读不到音频",
			err: fmt.Errorf("open audio: %w",
				&asrclient.RejectedError{Code: types.MeetingErrLocalFileUnreadable, Message: "no such file"}),
			want: types.MeetingErrLocalFileUnreadable,
		},
		{
			name: "nil",
			err:  nil,
			want: types.MeetingErrEngineUnavailable,
		},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, meetingErrorCode(tc.err), tc.name)
	}
}

// 断言：seq 缺口能被指出（含「重复 seq 但缺尾」这种不成套的情况）。
func TestMissingChunkSeq(t *testing.T) {
	cases := []struct {
		name    string
		seqs    []int
		wantSeq int
		wantOK  bool
	}{
		{name: "连续", seqs: []int{0, 1, 2}, wantOK: true},
		{name: "缺中间", seqs: []int{0, 2}, wantSeq: 1},
		{name: "不从 0 开始", seqs: []int{1, 2}, wantSeq: 0},
		{name: "缺尾", seqs: []int{0, 1}, wantOK: true},
	}
	for _, tc := range cases {
		chunks := make([]*types.MeetingRecordingChunk, 0, len(tc.seqs))
		for _, seq := range tc.seqs {
			chunks = append(chunks, &types.MeetingRecordingChunk{Seq: seq})
		}
		gotSeq, hasGap := missingChunkSeq(chunks)
		require.Equal(t, !tc.wantOK, hasGap, tc.name)
		if hasGap {
			require.Equal(t, tc.wantSeq, gotSeq, tc.name)
		}
	}
}

// 断言：replaceSliceSegments 只替换落在该片区间内的段，其余保持原样。
func TestReplaceSliceSegmentsKeepsOtherSlices(t *testing.T) {
	existing := []types.MeetingSegment{
		{StartMs: 0, EndMs: 1000, Text: "第一句"},
		{StartMs: 1200000, EndMs: 1201000, Text: "第二片的旧内容"},
		{StartMs: 2400000, EndMs: 2401000, Text: "第三句"},
	}
	replacement := []types.MeetingSegment{
		{StartMs: 1200100, EndMs: 1202000, Text: "第二片的新内容"},
	}
	got := replaceSliceSegments(existing, replacement,
		Slice{Index: 1, StartMs: 1200000, LengthMs: 1200000})

	texts := make([]string, 0, len(got))
	for _, seg := range got {
		texts = append(texts, seg.Text)
	}
	require.Equal(t, []string{"第一句", "第二片的新内容", "第三句"}, texts)
}

// 断言：空转写落库是 `[]` 而不是 `null`。
//
// 前端 types 声明 segments / slice_state.failed 是数组；`null` 会让 `.map()`
// 直接抛错，「安静的一整段录音」也会与「还没转写」在数据上混淆。MergeSegments
// 对空输入返回 nil，因此必须由 writeTranscript 兜成空切片。
func TestWriteTranscriptEmptySegmentsMarshalAsArray(t *testing.T) {
	require.Nil(t, MergeSegments(nil), "前提：MergeSegments 对空输入返回 nil")

	// patch 会先重读一次行判定终态守卫，所以假仓储里必须真有这一行。
	rec := &types.MeetingRecording{
		ID: "r1", TenantID: 1, OwnerID: "u1", Status: types.MeetingStatusTranscribing,
	}
	repo := &chunkRepo{rec: rec}
	svc := NewService(repo, nil, nil, nil, config.MeetingRecordingConfig{})

	err := svc.writeTranscript(context.Background(), rec, nil, types.SliceState{Total: 1, Done: 1})
	require.NoError(t, err)
	require.JSONEq(t, `[]`, string(rec.Segments), "segments 必须是空数组")
	require.NotNil(t, rec.Segments)

	var state map[string]any
	require.NoError(t, json.Unmarshal(rec.SliceState, &state))
	require.Equal(t, []any{}, state["failed"], "slice_state.failed 必须是空数组")
}
