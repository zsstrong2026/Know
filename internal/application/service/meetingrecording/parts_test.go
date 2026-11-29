package meetingrecording

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
)

// stubProbe 把 ffprobe 换成固定结果，避免用例依赖本机是否装了 ffprobe。
func stubProbe(t *testing.T, ms int64, err error) {
	t.Helper()
	orig := probeDurationFn
	probeDurationFn = func(context.Context, string) (int64, error) { return ms, err }
	t.Cleanup(func() { probeDurationFn = orig })
}

// stubMerge 把「规范化 + 合并」换成写固定文件，让用例不依赖 ffmpeg。
func stubMerge(t *testing.T) {
	t.Helper()
	origNormalize, origConcat := normalizeFn, concatWavFn
	normalizeFn = func(_ context.Context, _ string, dir string) (string, error) {
		out := filepath.Join(dir, "norm.wav")
		if err := os.WriteFile(out, []byte("RIFF"), 0o600); err != nil {
			return "", err
		}
		return out, nil
	}
	concatWavFn = func(_ context.Context, _ []string, dir string) (string, error) {
		out := filepath.Join(dir, "merged.wav")
		if err := os.WriteFile(out, []byte("RIFF-merged"), 0o600); err != nil {
			return "", err
		}
		return out, nil
	}
	t.Cleanup(func() { normalizeFn, concatWavFn = origNormalize, origConcat })
}

// draftRecording 造一条草稿记录（与 StartMic 落库的形状一致）。
func draftRecording() *types.MeetingRecording {
	return &types.MeetingRecording{
		ID: "rec-1", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceMic, Status: types.MeetingStatusDraft,
		Title: "回声", Language: "zh",
	}
}

// 断言：收段会把当前分片并成一段，并清空分片。
//
// 清空是硬要求：下一次录音的 seq 从 0 重新开始，残留分片会直接撞唯一索引。
func TestClosePartCreatesPartAndClearsChunks(t *testing.T) {
	rec := draftRecording()
	svc, repo, _ := newUploadFixture(t, rec)
	// ffprobe 失败时走「最后一片起点 + 一片长度」的估算。
	stubProbe(t, 0, errors.New("no ffprobe"))
	repo.chunks = []*types.MeetingRecordingChunk{
		{RecordingID: rec.ID, Seq: 0, StartMs: 0, StoragePath: "chunk-0"},
		{RecordingID: rec.ID, Seq: 1, StartMs: 30000, StoragePath: "chunk-1"},
	}
	// 分片内容要真的在存储里：收段会按 seq 把它们读出来拼接。
	files := svc.files.(*countingFiles)
	files.objects["chunk-0"] = []byte("part-a")
	files.objects["chunk-1"] = []byte("part-b")

	got, err := svc.ClosePart(callerCtx(), rec.ID)
	require.NoError(t, err)
	require.Len(t, got.Parts, 1)
	require.Equal(t, 1, got.Parts[0].PartNo)
	require.Equal(t, int64(MicChunkMs*2), got.Parts[0].DurationMs)
	require.Empty(t, repo.chunks, "收段后分片必须清空")
	require.Equal(t, int64(MicChunkMs*2), repo.row.DurationMs, "累计时长要写回记录")
}

// 断言：没有分片时收段是幂等的，不会凭空多出一段。
func TestClosePartWithoutChunksIsIdempotent(t *testing.T) {
	rec := draftRecording()
	svc, repo, _ := newUploadFixture(t, rec)
	repo.parts = map[string][]*types.MeetingRecordingPart{
		rec.ID: {{ID: "p1", RecordingID: rec.ID, PartNo: 1, DurationMs: 5000}},
	}

	got, err := svc.ClosePart(callerCtx(), rec.ID)
	require.NoError(t, err)
	require.Len(t, got.Parts, 1)
	require.Equal(t, 1, got.Parts[0].PartNo)
}

// 断言：删除中间一段后，剩余段按顺序重算起点，累计时长同步更新。
func TestDeletePartRecomputesDuration(t *testing.T) {
	rec := draftRecording()
	svc, repo, _ := newUploadFixture(t, rec)
	repo.parts = map[string][]*types.MeetingRecordingPart{
		rec.ID: {
			{ID: "p1", RecordingID: rec.ID, PartNo: 1, DurationMs: 10000},
			{ID: "p2", RecordingID: rec.ID, PartNo: 2, DurationMs: 20000},
			{ID: "p3", RecordingID: rec.ID, PartNo: 3, DurationMs: 30000},
		},
	}

	got, err := svc.DeletePart(callerCtx(), rec.ID, 2)
	require.NoError(t, err)
	require.Len(t, got.Parts, 2)
	require.Equal(t, 0, int(got.Parts[0].StartMs))
	require.Equal(t, 10000, int(got.Parts[1].StartMs), "第三段的起点要接在第二段之后")
	require.Equal(t, int64(40000), repo.row.DurationMs)
}

// 断言：多段结束时先合并成一条 wav，再入队转写，段行被清理。
func TestFinalizeDraftMergesParts(t *testing.T) {
	rec := draftRecording()
	svc, repo, queue := newUploadFixture(t, rec)
	stubMerge(t)
	// 段落对象用绝对路径：stageStoredFile 会据此直接读本地文件，跳过存储下载。
	dir := t.TempDir()
	p1 := filepath.Join(dir, "p1.webm")
	p2 := filepath.Join(dir, "p2.webm")
	require.NoError(t, os.WriteFile(p1, []byte("part-1"), 0o600))
	require.NoError(t, os.WriteFile(p2, []byte("part-2"), 0o600))
	repo.parts = map[string][]*types.MeetingRecordingPart{
		rec.ID: {
			{ID: "p1", RecordingID: rec.ID, PartNo: 1, DurationMs: 10000, StoragePath: "local://" + p1},
			{ID: "p2", RecordingID: rec.ID, PartNo: 2, DurationMs: 20000, StoragePath: "local://" + p2},
		},
	}

	got, err := svc.Finalize(callerCtx(), rec.ID)
	require.NoError(t, err)
	require.Equal(t, types.MeetingStatusQueued, got.Status)
	require.Equal(t, "audio/wav", got.AudioMime)
	require.Equal(t, "local://meeting/"+rec.ID+".wav", got.AudioPath)
	require.Equal(t, int64(30000), got.DurationMs)
	require.Empty(t, repo.parts[rec.ID], "合并完成后段行必须清空")
	require.Len(t, queue.tasks, 1)
	require.Equal(t, types.TypeMeetingTranscribe, queue.tasks[0].Type)
}

// 断言：只有一段时直接复用段对象，不重编码、不拷贝。
func TestFinalizeDraftSinglePartReusesObject(t *testing.T) {
	rec := draftRecording()
	svc, repo, _ := newUploadFixture(t, rec)
	repo.parts = map[string][]*types.MeetingRecordingPart{
		rec.ID: {{ID: "p1", RecordingID: rec.ID, PartNo: 1, DurationMs: 8000, StoragePath: "local://part-1"}},
	}

	got, err := svc.Finalize(callerCtx(), rec.ID)
	require.NoError(t, err)
	require.Equal(t, "audio/webm", got.AudioMime)
	require.Equal(t, "local://part-1", got.AudioPath)
	require.Equal(t, int64(8000), got.DurationMs)
}

// 断言：没有任何段时结束必须报 400，不能产出一条空音频记录。
func TestFinalizeDraftWithoutPartsRejected(t *testing.T) {
	rec := draftRecording()
	svc, _, _ := newUploadFixture(t, rec)

	_, err := svc.Finalize(callerCtx(), rec.ID)
	require.Error(t, err)
}
