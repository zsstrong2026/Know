package meetingrecording

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"sort"
	"testing"
	"time"

	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
)

// partRepoStub 给测试 fake 提供段落相关方法的默认实现。
//
// 接口新增了 CreatePart/ListParts/DeletePart/DeleteAllParts 四个方法，而大多数
// 用例并不关心段落。把它嵌进各 fake，比在每个用例里重复写四个空方法划算；
// 实现是内存版真行为，段落相关的用例也可以直接复用。
type partRepoStub struct {
	parts map[string][]*types.MeetingRecordingPart
}

func (s *partRepoStub) partStore() map[string][]*types.MeetingRecordingPart {
	if s.parts == nil {
		s.parts = map[string][]*types.MeetingRecordingPart{}
	}
	return s.parts
}

func (s *partRepoStub) CreatePart(_ context.Context, p *types.MeetingRecordingPart) error {
	s.partStore()[p.RecordingID] = append(s.partStore()[p.RecordingID], p)
	return nil
}

func (s *partRepoStub) ListParts(
	_ context.Context, recordingID string,
) ([]*types.MeetingRecordingPart, error) {
	rows := s.partStore()[recordingID]
	out := make([]*types.MeetingRecordingPart, len(rows))
	copy(out, rows)
	return out, nil
}

func (s *partRepoStub) DeletePart(_ context.Context, recordingID string, partNo int) error {
	rows := s.partStore()[recordingID]
	out := rows[:0]
	for _, row := range rows {
		if row.PartNo != partNo {
			out = append(out, row)
		}
	}
	s.partStore()[recordingID] = out
	return nil
}

func (s *partRepoStub) DeleteAllParts(_ context.Context, recordingID string) error {
	delete(s.partStore(), recordingID)
	return nil
}

// chunkRepo 是只服务 PutChunk 的最小仓储：一条录音 + 若干片。
type chunkRepo struct {
	partRepoStub
	rec    *types.MeetingRecording
	chunks []*types.MeetingRecordingChunk
	// active 供「停止服务前检查在途任务」的用例指定返回值。
	active int64
}

func (r *chunkRepo) CreateRecording(context.Context, *types.MeetingRecording) error { return nil }

// CountActiveTranscriptions 默认 0（没有在途任务），用例可按需设置 active。
func (r *chunkRepo) CountActiveTranscriptions(context.Context) (int64, error) {
	return r.active, nil
}

func (r *chunkRepo) GetRecording(
	_ context.Context, tenantID uint64, ownerID, id string,
) (*types.MeetingRecording, error) {
	if r.rec == nil || r.rec.ID != id || r.rec.TenantID != tenantID || r.rec.OwnerID != ownerID {
		return nil, gorm.ErrRecordNotFound
	}
	return r.rec, nil
}

func (r *chunkRepo) ListRecordings(
	context.Context, uint64, string, int,
) ([]*types.MeetingRecording, error) {
	return nil, nil
}

func (r *chunkRepo) ListByItem(
	context.Context, uint64, string, string,
) ([]*types.MeetingRecording, error) {
	return nil, nil
}

// UpdateFields 复刻真实仓储对这两列的写入：取消要清 audio_path，状态流转测试
// 也要读回刚写入的状态。其余列不关心，直接丢弃。
func (r *chunkRepo) UpdateFields(
	_ context.Context, _ uint64, _ string, _ string, fields map[string]any,
) error {
	if r.rec == nil {
		return errNotFoundRow
	}
	if next, ok := fields["status"].(string); ok {
		r.rec.Status = next
	}
	if path, ok := fields["audio_path"].(string); ok {
		r.rec.AudioPath = path
	}
	return nil
}

// UpdateFieldsIfStatus 复刻真实仓储的状态谓词语义：当前状态不在 allowed 里
// 就一个字都不写，返回 false。（真实实现是一条 UPDATE 的 WHERE，这里是同一件事
// 的单线程版本 —— 竞态本身由仓储保证，替身只需把契约表达清楚。）
func (r *chunkRepo) UpdateFieldsIfStatus(
	_ context.Context, tenantID uint64, ownerID, id string,
	allowed []string, fields map[string]any,
) (bool, error) {
	if r.rec == nil {
		return false, nil
	}
	matched := false
	for _, status := range allowed {
		if r.rec.Status == status {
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

func (r *chunkRepo) SoftDelete(context.Context, uint64, string, string) error { return nil }

// IsSoftDeleted 默认回答「不是软删」：多数用例只需要 GetRecording 的返回值，
// 不需要这条额外查询；需要区分「被删」与「不存在」的用例会覆写它。
func (r *chunkRepo) IsSoftDeleted(context.Context, string) (bool, error) { return false, nil }

func (r *chunkRepo) ListExpiredAudio(
	context.Context, time.Time, int,
) ([]*types.MeetingRecording, error) {
	return nil, nil
}

func (r *chunkRepo) ClearAudio(context.Context, string, string) (bool, error) { return true, nil }

func (r *chunkRepo) TouchAudioExpiry(context.Context, []string, time.Time) error { return nil }

// UpsertChunk 复刻真实仓储的语义：同 seq 覆盖写入，但不新增行。
func (r *chunkRepo) UpsertChunk(_ context.Context, c *types.MeetingRecordingChunk) error {
	for i, old := range r.chunks {
		if old.Seq == c.Seq {
			r.chunks[i] = c
			return nil
		}
	}
	r.chunks = append(r.chunks, c)
	return nil
}

func (r *chunkRepo) ListChunks(context.Context, string) ([]*types.MeetingRecordingChunk, error) {
	out := make([]*types.MeetingRecordingChunk, len(r.chunks))
	copy(out, r.chunks)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out, nil
}

// DeleteChunks 真的清空分片：取消/删除之后「库里还有没有片」是要断言的。
func (r *chunkRepo) DeleteChunks(context.Context, string) error {
	r.chunks = nil
	return nil
}

// countingFiles 记录 SaveBytes 的调用次数：判「重传是否真的多写了一个对象」。
type countingFiles struct {
	saves   int
	objects map[string][]byte
}

func newCountingFiles() *countingFiles {
	return &countingFiles{objects: map[string][]byte{}}
}

func (f *countingFiles) CheckConnectivity(context.Context) error { return nil }

func (f *countingFiles) SaveFile(
	context.Context, *multipart.FileHeader, uint64, string,
) (string, error) {
	return "", nil
}

func (f *countingFiles) SaveBytes(
	_ context.Context, data []byte, _ uint64, name string, _ bool,
) (string, error) {
	f.saves++
	path := "local://" + name
	f.objects[path] = data
	return path, nil
}

func (f *countingFiles) GetFile(_ context.Context, path string) (io.ReadCloser, error) {
	data, ok := f.objects[path]
	if !ok {
		return nil, io.EOF
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (f *countingFiles) GetFileURL(_ context.Context, path string) (string, error) {
	return path, nil
}

func (f *countingFiles) DeleteFile(_ context.Context, path string) error {
	delete(f.objects, path)
	return nil
}

func (f *countingFiles) CopyFile(
	_ context.Context, src string, _ uint64, _ string,
) (string, error) {
	return src, nil
}

// micService 装一个只有一条 uploading 麦克风录音的服务。
func micService(t *testing.T) (*Service, *chunkRepo, *countingFiles) {
	t.Helper()
	repo := &chunkRepo{rec: &types.MeetingRecording{
		ID: "rec-1", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceMic, Status: types.MeetingStatusUploading,
		CreatedAt: time.Now().UTC(),
	}}
	files := newCountingFiles()
	svc := NewService(repo, files, nil, nil, config.MeetingRecordingConfig{})
	return svc, repo, files
}

// callerCtx 是带租户/属主的上下文（PutChunk 的归属只从 ctx 取）。
func callerCtx() context.Context {
	return types.WithCaller(context.Background(), types.Caller{
		TenantID: 1, UserID: "user-a", Role: types.TenantRoleOwner,
	})
}

// 断言：同一 seq 传两次只落一次、只写一个对象，两次都回同一行（200 幂等）。
//
// 这是 I2 的回归测试。底层存储不按 key 覆盖（local 追加时间戳、对象存储 mint uuid、
// SafeFileName 只留 basename），所以「确定性对象名 = 覆盖写」是假的；旧实现每次重传
// 都会多留一个无人引用的对象。现在重传必须在写对象之前就短路。
func TestPutChunkDuplicateSeqIsNoop(t *testing.T) {
	svc, repo, files := micService(t)
	ctx := callerCtx()

	first, err := svc.PutChunk(ctx, "rec-1", 0, 0, []byte("RIFF-first"))
	require.NoError(t, err)
	require.NotEmpty(t, first.ID, "分片 id 必须由服务层生成（表上没有默认值）")

	second, err := svc.PutChunk(ctx, "rec-1", 0, 0, []byte("RIFF-second"))
	require.NoError(t, err, "重传同一 seq 必须按幂等成功返回")

	require.Equal(t, 1, files.saves, "重传不应再写一个对象")
	require.Len(t, files.objects, 1, "存储里只应有一个分片对象")
	require.Len(t, repo.chunks, 1, "库里只应有一行")
	require.Equal(t, first.ID, second.ID, "两次调用必须返回同一个分片 id")
	require.Equal(t, first.StoragePath, second.StoragePath, "重传不得改指向")
	require.EqualValues(t, len("RIFF-first"), second.Bytes, "旧行不应被新内容覆盖")
}

// 断言：不同 seq 各写一次（幂等只针对同一片）。
func TestPutChunkDifferentSeqWritesEach(t *testing.T) {
	svc, repo, files := micService(t)
	ctx := callerCtx()

	_, err := svc.PutChunk(ctx, "rec-1", 0, 0, []byte("a"))
	require.NoError(t, err)
	_, err = svc.PutChunk(ctx, "rec-1", 1, MicChunkMs, []byte("b"))
	require.NoError(t, err)

	require.Equal(t, 2, files.saves)
	require.Len(t, repo.chunks, 2)
}

// 断言：取消麦克风录音会把行置 cancelled、清空音频指针并删掉分片对象。
//
// 指针必须清掉的 Why：分片与拼装出的整段音频只有这一行指向它们，取消之后
// 留着指针只会让保留期任务去删一个没人引用的对象，也会让详情页以为还能播。
func TestCancelClearsMicAudioPointer(t *testing.T) {
	svc, repo, files := micService(t)
	repo.rec.Status = types.MeetingStatusQueued
	repo.rec.AudioPath = "local://meeting/rec-1.webm"
	files.objects[repo.rec.AudioPath] = []byte("RIFF")
	repo.chunks = []*types.MeetingRecordingChunk{
		{RecordingID: "rec-1", Seq: 0, StoragePath: "local://meeting/rec-1/chunk-0.webm"},
	}
	files.objects[repo.chunks[0].StoragePath] = []byte("RIFF")

	rec, err := svc.Cancel(callerCtx(), "rec-1")
	require.NoError(t, err)
	require.Equal(t, types.MeetingStatusCancelled, rec.Status)
	require.Empty(t, rec.AudioPath, "取消后不得再指向音频")
	require.Empty(t, repo.rec.AudioPath, "指针必须真的落库")
	require.Empty(t, files.objects, "分片与整段音频对象都要删掉")
	require.Empty(t, repo.chunks)
}

// 断言：终态录音不可取消（重复点取消不该把一条 ready 的记录改成 cancelled）。
func TestCancelRejectsTerminalRecording(t *testing.T) {
	svc, repo, _ := micService(t)
	repo.rec.Status = types.MeetingStatusReady

	_, err := svc.Cancel(callerCtx(), "rec-1")
	require.Error(t, err)
	require.Equal(t, types.MeetingStatusReady, repo.rec.Status)
}

// 断言：麦克风拼装完成之后，转写任务的超时预算按刚算出的时长给，
// 而不是「时长未知」的宽预算 —— 预算必须与这一行的真实长度对上。
func TestFinalizeEnqueuesWithDurationDerivedTimeout(t *testing.T) {
	repo := &chunkRepo{rec: &types.MeetingRecording{
		ID: "rec-1", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceMic, Status: types.MeetingStatusUploading,
		CreatedAt: time.Now().UTC(),
	}}
	queue := &recordingQueue{}
	files := newCountingFiles()
	svc := NewService(repo, files, queue, nil, config.MeetingRecordingConfig{})

	// 三片 30 秒 → 拼装后的时长是 90 秒（最后一片起点 + 片长）。
	for seq := 0; seq < 3; seq++ {
		path := fmt.Sprintf("local://c%d", seq)
		files.objects[path] = []byte("RIFF")
		require.NoError(t, repo.UpsertChunk(context.Background(), &types.MeetingRecordingChunk{
			ID: fmt.Sprintf("c%d", seq), RecordingID: "rec-1", Seq: seq,
			StartMs: int64(seq) * MicChunkMs, Bytes: 4, StoragePath: path,
		}))
	}

	rec, err := svc.Finalize(callerCtx(), "rec-1")
	require.NoError(t, err)
	require.EqualValues(t, 3*MicChunkMs, rec.DurationMs)

	require.Len(t, queue.tasks, 1)
	require.Equal(t, types.TypeMeetingTranscribe, queue.tasks[0].Type)
	require.Equal(t, meetingTaskTimeout(3*MicChunkMs),
		optionValue(queue.tasks[0].Opts, asynq.TimeoutOpt),
		"超时预算必须按刚算出的时长给，而不是宽预算")
}
