// 边录边传：麦克风录音的开局、分片上传、拼装与取消。
//
// 分片先各自落成对象（meeting/<id>/chunk-<seq>），拼装时按 seq 顺序读回、
// 顺序写出成一个完整音频。为什么不边收边追加同一个对象：对象存储的追加
// 语义各家不一（有的根本不支持），而「N 个小对象 + 一次合并」在任何后端都成立。
package meetingrecording

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// MicChunkMs 是前端期望的分片长度：30 秒一片。
//
// 这个值同时承诺给前端（开录音时下发）与质检逻辑（拼装时校验 seq 连续性），
// 因此放在服务端作为唯一来源，不让前端自己定。
const MicChunkMs = 30000

// maxChunkBytes 是一片音频的硬上限（8MB）。
//
// 30 秒 opus 一般不到 1MB，8MB 留了近一个数量级的余量；设上限的目的不是限流，
// 而是让「坏客户端 / 恶意请求」无法让服务端把任意大的 body 一次读进内存 ——
// 没有上限时 io.ReadAll 会跟着请求体的大小一起吃掉 RAM。
const maxChunkBytes = 8 << 20

// MaxChunkBytes 把分片上限暴露给 handler：HTTP 层要在读 body 之前就设限
// （http.MaxBytesReader），服务层再按同一数字兜一次，两边共用一个来源。
func MaxChunkBytes() int { return maxChunkBytes }

// StartMicResult 是开一条麦克风录音的返回。
type StartMicResult struct {
	Recording *types.MeetingRecording `json:"recording"`
	// ChunkMs 是前端应按多长切一片；UploadURL 让前端不必自己拼路径。
	ChunkMs int `json:"chunkMs"`
}

// StartMic 开一条麦克风录音。
//
// 记录先以 uploading 落库：分片上传期间详情页就能显示「录音中」，
// 不必等拼装完成才可见。音频本体要等 finalize 拼装完成才有。
func (s *Service) StartMic(ctx context.Context, itemID, title string) (*StartMicResult, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(itemID) == "" {
		return nil, apperrors.NewValidationError("item_id is required")
	}
	if err := s.assertItem(ctx, tenantID, ownerID, itemID); err != nil {
		return nil, err
	}
	rec := s.newRecording(tenantID, ownerID, itemID, title, types.MeetingSourceMic)
	// 新建的麦克风记录是草稿：允许分多次录音、隔天继续，不进入转写流水线。
	// 这与 uploading 分开是必要的——uploading 会被 6 小时看门狗判成「录音中断」。
	rec.Status = types.MeetingStatusDraft
	// 麦克风音频是 webm/opus（浏览器 MediaRecorder 的默认容器）。
	rec.AudioMime = "audio/webm"
	if err := s.repo.CreateRecording(ctx, rec); err != nil {
		return nil, apperrors.NewInternalServerError("failed to create meeting recording").
			WithDetails(err.Error())
	}
	return &StartMicResult{Recording: rec, ChunkMs: MicChunkMs}, nil
}

// PutChunk 写入一片音频：同一 seq 只落一次，重传按幂等返回既有那片。
//
// 为什么不「覆盖」：底层存储（local / minio / cos / ks3 / s3 / obs）都不保证
// 按 key 覆盖 —— local 会在文件名后拼 _UnixNano，对象存储各家的 SaveBytes 还会
// 自己再 mint 一个 uuid，而 SafeFileName 只保留 basename。也就是说「确定性对象名」
// 在落盘后并不确定，每次重传都会多留一个无人引用的对象。因此这里改成写前先查：
// 已有 (recordingID, seq) 就直接回那一行，既不写新对象也不改旧行。
func (s *Service) PutChunk(
	ctx context.Context, id string, seq int, startMs int64, data []byte,
) (*types.MeetingRecordingChunk, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	if seq < 0 {
		return nil, apperrors.NewValidationError("seq must be >= 0")
	}
	if len(data) == 0 {
		return nil, apperrors.NewValidationError("chunk is empty")
	}
	rec, err := s.repo.GetRecording(ctx, tenantID, ownerID, strings.TrimSpace(id))
	if err != nil {
		return nil, translateErr(err, "meeting recording not found")
	}
	if rec.Source != types.MeetingSourceMic {
		return nil, apperrors.NewValidationError("only mic recordings accept chunks").
			WithDetails(map[string]any{"source": rec.Source})
	}
	// 只有草稿或正在收片的记录允许继续传片：终态之后再传会让拼装出来的音频
	// 与状态自相矛盾。draft 承担「可以分多次录音」的语义，uploading 保留给
	// 旧路径与异常收尾。
	if rec.Status != types.MeetingStatusUploading && rec.Status != types.MeetingStatusDraft {
		return nil, apperrors.NewConflictError("recording is not accepting chunks").
			WithDetails(map[string]any{"status": rec.Status})
	}
	if len(data) > maxChunkBytes {
		// 与 handler 同一口径（400）：HTTP 层已经挡过一次，这里是「非 HTTP 调用方
		// 直接调服务层」时的兜底，状态码保持与 handler 一致，免得同一条件两种响应。
		return nil, apperrors.NewValidationError("chunk is too large").
			WithDetails(map[string]any{"limit_bytes": int64(maxChunkBytes), "actual_bytes": int64(len(data))})
	}
	if s.files == nil {
		return nil, apperrors.NewServiceUnavailableError("file storage is not configured")
	}
	// 先查重再写对象：底层存储不接受「按 key 覆盖」（见 PutChunk 的注释），
	// 写下去就会多留一个孤儿对象。已有这一片时直接回既有行，等于 200 幂等。
	existing, err := s.findChunk(ctx, rec.ID, seq)
	if err != nil {
		return nil, apperrors.NewInternalServerError("failed to check existing chunk").
			WithDetails(err.Error())
	}
	if existing != nil {
		logger.Infof(ctx, "meeting: duplicate chunk ignored (recording=%s seq=%d), return existing row",
			rec.ID, seq)
		return existing, nil
	}

	// 扩展名固定 .webm：分片本身是同一路 MediaRecorder 输出的连续字节，
	// 拼装后仍是一个完整的 webm。
	//
	// 对象名只用来「带上扩展名」，不承担覆盖语义 —— 各家存储都会在落盘时
	// 追加时间戳/uuid 并把路径压成 basename，同一个 key 并不会落到同一个对象上。
	// 同一 seq 只落一次；重复上传按幂等返回，不覆盖也不新增对象。
	path, saveErr := s.files.SaveBytes(ctx, data, tenantID,
		chunkObjectName(rec.ID, seq), false)
	if saveErr != nil {
		return nil, apperrors.NewInternalServerError("failed to store chunk").
			WithDetails(saveErr.Error())
	}

	chunk := &types.MeetingRecordingChunk{
		// id 必须自己生成：表的 id 是 varchar 主键且没有数据库默认值，
		// 交给 Create 写入空串会让第二片直接撞主键。
		ID:          uuid.NewString(),
		RecordingID: rec.ID,
		Seq:         seq,
		StartMs:     startMs,
		Bytes:       int64(len(data)),
		StoragePath: path,
		CreatedAt:   rec.CreatedAt,
	}
	if err := s.repo.UpsertChunk(ctx, chunk); err != nil {
		// 唯一索引替我们裁决了「谁先到」：这一片已经存在，回对方那一行。
		// 当前实现的 UpsertChunk 走 ON CONFLICT DO UPDATE，不会报冲突；这段是
		// 「仓储改回纯 insert / 换驱动」时的兜底，免得并发首写退化成 500。
		if isDuplicateChunkErr(err) {
			if duplicate, findErr := s.findChunk(ctx, rec.ID, seq); findErr == nil && duplicate != nil {
				s.deleteAudio(ctx, path)
				logger.Infof(ctx, "meeting: concurrent duplicate chunk lost the race (recording=%s seq=%d)",
					rec.ID, seq)
				return duplicate, nil
			}
		}
		s.deleteAudio(ctx, path)
		return nil, apperrors.NewInternalServerError("failed to record chunk").
			WithDetails(err.Error())
	}
	// 进度带外更新：不阻断上传，失败只影响进度条的瞬时显示。
	if err := s.updateSliceProgress(ctx, tenantID, ownerID, rec.ID); err != nil {
		logger.Warnf(ctx, "meeting: update slice progress of %s failed: %v", rec.ID, err)
	}
	return chunk, nil
}

// findChunk 按 (recordingID, seq) 找已落库的那一片；没有时返回 (nil, nil)。
//
// 仓储没有「按 seq 取一片」的方法（切片只按整条录音读取），而一条录音的分片数
// 是分钟级的个位数到十位数，直接遍历列表比新增一个仓储方法划算：接口是跨层
// 契约，为一个调用点扩面不值得。
func (s *Service) findChunk(
	ctx context.Context, recordingID string, seq int,
) (*types.MeetingRecordingChunk, error) {
	chunks, err := s.repo.ListChunks(ctx, recordingID)
	if err != nil {
		return nil, err
	}
	for _, chunk := range chunks {
		if chunk.Seq == seq {
			return chunk, nil
		}
	}
	return nil, nil
}

// isDuplicateChunkErr 识别 (recording_id, seq) 唯一索引冲突。
//
// gorm.ErrDuplicatedKey 覆盖开了 TranslateError 的驱动；字符串兜底给没开翻译的
// 原始驱动（Postgres "duplicate key value"、SQLite "UNIQUE constraint"、
// MySQL "Duplicate entry"）。
func isDuplicateChunkErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate") || strings.Contains(msg, "unique constraint")
}

// updateSliceProgress 把已上传片数写进 slice_state（详情页轮询用）。
func (s *Service) updateSliceProgress(
	ctx context.Context, tenantID uint64, ownerID, id string,
) error {
	chunks, err := s.repo.ListChunks(ctx, id)
	if err != nil {
		return err
	}
	state := types.SliceState{Total: len(chunks), Done: len(chunks), Failed: []int{}}
	raw, err := marshalJSON(state)
	if err != nil {
		return err
	}
	return s.repo.UpdateFields(ctx, tenantID, ownerID, id, map[string]any{"slice_state": raw})
}

// Finalize 把分片拼成一个完整音频，删分片，置 queued 并入队转写。
//
// 幂等：没有分片且已有 audio_path 时直接返回（重复点「结束」不会重复拼装）。
func (s *Service) Finalize(ctx context.Context, id string) (*types.MeetingRecording, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	rec, err := s.repo.GetRecording(ctx, tenantID, ownerID, strings.TrimSpace(id))
	if err != nil {
		return nil, translateErr(err, "meeting recording not found")
	}
	if rec.Source != types.MeetingSourceMic {
		return nil, apperrors.NewValidationError("only mic recordings need finalize").
			WithDetails(map[string]any{"source": rec.Source})
	}
	switch rec.Status {
	case types.MeetingStatusDraft:
		// 草稿：先收尾残留分片，再把多段合并成一条音频。旧的分片字节拼接
		// 只适用于「同一路 MediaRecorder」的碎片，不能跨段直接拼接。
		return s.finalizeDraft(ctx, rec)
	case types.MeetingStatusUploading:
		// 继续
	case types.MeetingStatusCancelled:
		return nil, apperrors.NewConflictError("recording is cancelled")
	default:
		// 已经 queued 之后的重复 finalize 直接回当前行。
		return rec, nil
	}

	chunks, err := s.repo.ListChunks(ctx, rec.ID)
	if err != nil {
		return nil, apperrors.NewInternalServerError("failed to list chunks").WithDetails(err.Error())
	}
	if len(chunks) == 0 {
		return nil, apperrors.NewValidationError("recording has no chunks").
			WithDetails(map[string]any{"recording_id": rec.ID})
	}
	// seq 必须恰好是 0..n-1：拼接是按 seq 顺序把字节首尾相接，一片丢失就会在
	// 音频中间挖掉 30 秒（听感上是跳读），而记录看起来一切正常。缺片说明客户端
	// 漏传或某次上传丢了（不是瞬时要重试的事），属于可以指名的 400：
	// 让用户看到缺的是第几片，比拼出一份破损音频好。
	if missing, hasGap := missingChunkSeq(chunks); hasGap {
		return nil, apperrors.NewValidationError("recording has a missing chunk").
			WithDetails(map[string]any{"recording_id": rec.ID, "missing_seq": missing})
	}

	data, err := s.concatChunks(ctx, chunks)
	if err != nil {
		return nil, apperrors.NewInternalServerError("failed to assemble recording").
			WithDetails(err.Error())
	}
	path, saveErr := s.files.SaveBytes(ctx, data, tenantID, "meeting/"+rec.ID+".webm", false)
	if saveErr != nil {
		return nil, apperrors.NewInternalServerError("failed to store recording").
			WithDetails(saveErr.Error())
	}

	last := chunks[len(chunks)-1]
	fields := map[string]any{
		"status":           types.MeetingStatusQueued,
		"audio_path":       path,
		"audio_bytes":      int64(len(data)),
		"error_code":       "",
		"error_message":    "",
		"duration_ms":      last.StartMs + MicChunkMs,
		"audio_expires_at": s.expiresAt(),
	}
	if err := s.repo.UpdateFields(ctx, tenantID, ownerID, rec.ID, fields); err != nil {
		s.deleteAudio(ctx, path)
		return nil, translateErr(err, "meeting recording not found")
	}

	// 分片对象与记录都已无用；删失败只留垃圾，不影响主流程。
	for _, chunk := range chunks {
		s.deleteAudio(ctx, chunk.StoragePath)
	}
	if err := s.repo.DeleteChunks(ctx, rec.ID); err != nil {
		logger.Warnf(ctx, "meeting: delete chunks of %s failed: %v", rec.ID, err)
	}

	rec.Status = types.MeetingStatusQueued
	rec.AudioPath = path
	rec.AudioBytes = int64(len(data))
	// duration_ms 必须同步到内存里的这份：enqueueTranscribe 按 rec.DurationMs 算任务
	// 超时预算，不同步的话刚拼完的长录音会带着「时长未知」的宽预算入队。
	rec.DurationMs = last.StartMs + MicChunkMs
	if err := s.enqueueTranscribe(ctx, rec, RetryScope{SliceIndex: -1}); err != nil {
		logger.Warnf(ctx, "meeting: enqueue transcribe for %s failed: %v", rec.ID, err)
	}
	return rec, nil
}

// concatChunks 按 seq 升序读回分片并拼接。
//
// 顺序按 seq 而不是按 start_ms：seq 是唯一索引保证的，start_ms 允许重复/乱序
// （重传时前端可能补正时间），按 seq 排才与「录制的先后」严格一致。
func (s *Service) concatChunks(
	ctx context.Context, chunks []*types.MeetingRecordingChunk,
) ([]byte, error) {
	ordered := make([]*types.MeetingRecordingChunk, len(chunks))
	copy(ordered, chunks)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Seq < ordered[j].Seq })

	var buf bytes.Buffer
	for _, chunk := range ordered {
		if chunk.StoragePath == "" {
			continue
		}
		reader, err := s.files.GetFile(ctx, chunk.StoragePath)
		if err != nil {
			return nil, fmt.Errorf("read chunk %d: %w", chunk.Seq, err)
		}
		_, copyErr := io.Copy(&buf, reader)
		closeErr := reader.Close()
		if copyErr != nil {
			return nil, fmt.Errorf("copy chunk %d: %w", chunk.Seq, copyErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("close chunk %d: %w", chunk.Seq, closeErr)
		}
	}
	if buf.Len() == 0 {
		return nil, fmt.Errorf("all chunks are empty")
	}
	return buf.Bytes(), nil
}

// Cancel 取消一条录音：置 cancelled 并清理分片。
//
// 为什么靠「终态守卫」而不是「打断任务」：asynq 里已经派发出去的转写任务
// 无法从 HTTP 侧叫停（它可能正在 ffmpeg 或 sidecar 里跑几十分钟），所以这里
// 只把行落成 cancelled。等到那个孤儿 worker 跑完想回写 ready/partial 时，
// patch 的终态守卫（见 pipeline.go 的 patch/patchForce）会拒绝这次写入——
// 那条守卫才是这条取消真正生效的地方，改它之前请先想清楚这个依赖。
//
// 麦克风录音的音频指针也要清掉：取消之后它没有任何意义，留着只会让保留期
// 任务去删一个已经没人引用的对象。上传录音同理（取消前音频已存在）。
func (s *Service) Cancel(ctx context.Context, id string) (*types.MeetingRecording, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	rec, err := s.repo.GetRecording(ctx, tenantID, ownerID, strings.TrimSpace(id))
	if err != nil {
		return nil, translateErr(err, "meeting recording not found")
	}
	if rec.IsTerminal() {
		return nil, apperrors.NewConflictError("recording is already finished").
			WithDetails(map[string]any{"status": rec.Status})
	}
	fields := map[string]any{"status": types.MeetingStatusCancelled}
	// 先把路径抄下来：UpdateFields 之后 rec.AudioPath 可能已经被清掉（同一个
	// 指针），那时再读就只能拿到空串，对象会漏在存储里永远删不掉。
	micAudioPath := ""
	if rec.AudioPath != "" && rec.Source == types.MeetingSourceMic {
		// 只有麦克风录音在这里确定「没有别的引用者」：分片马上就要删掉，
		// 拼装出的整段音频也只有这一行指向它。上传录音的指针保留给保留期任务
		// 统一回收，避免与「取消后还想听一遍刚才那段」的使用习惯打架。
		micAudioPath = rec.AudioPath
		fields["audio_path"] = ""
	}
	if err := s.repo.UpdateFields(ctx, tenantID, ownerID, rec.ID, fields); err != nil {
		return nil, translateErr(err, "meeting recording not found")
	}
	chunks, err := s.repo.ListChunks(ctx, rec.ID)
	if err != nil {
		logger.Warnf(ctx, "meeting: list chunks of %s failed: %v", rec.ID, err)
	}
	for _, chunk := range chunks {
		s.deleteAudio(ctx, chunk.StoragePath)
	}
	if err := s.repo.DeleteChunks(ctx, rec.ID); err != nil {
		logger.Warnf(ctx, "meeting: delete chunks of %s failed: %v", rec.ID, err)
	}
	// 草稿可能已经收过若干段：取消后同样要清掉段对象与段行，否则它们没有任何
	// 记录再引用，保留期任务也扫不到。
	parts, partsErr := s.repo.ListParts(ctx, rec.ID)
	if partsErr != nil {
		logger.Warnf(ctx, "meeting: list parts of %s failed: %v", rec.ID, partsErr)
	}
	for _, part := range parts {
		s.deleteAudio(ctx, part.StoragePath)
	}
	if err := s.repo.DeleteAllParts(ctx, rec.ID); err != nil {
		logger.Warnf(ctx, "meeting: delete parts of %s failed: %v", rec.ID, err)
	}
	// 指针清空之后那个对象就没人引用了，顺手删掉（删不掉只留垃圾）。
	if micAudioPath != "" {
		s.deleteAudio(ctx, micAudioPath)
		rec.AudioPath = ""
	}
	rec.Status = types.MeetingStatusCancelled
	return rec, nil
}

// chunkObjectName 返回一片音频提交给存储层的对象名。
//
// 这里只有扩展名是有效的：各后端都会在落盘时把文件名改成「basename + 时间戳/uuid」，
// 所以它不是覆盖语义的载体，也不该被当成「重传会顶掉旧对象」的依据。
// 同一 seq 只落一次由 PutChunk 的查重 + (recording_id, seq) 唯一索引保证。
func chunkObjectName(recordingID string, seq int) string {
	return fmt.Sprintf("meeting/%s/chunk-%d.webm", recordingID, seq)
}

// missingChunkSeq 返回第一个缺失的分片序号；seq 完整时 ok=false。
//
// 只看「有没有、是不是从 0 开始连续」，不看 start_ms：start_ms 允许重复或被
// 前端补正过（重传时），而 seq 由唯一索引保证唯一，是唯一可信的「第几片」。
func missingChunkSeq(chunks []*types.MeetingRecordingChunk) (seq int, missing bool) {
	seen := make(map[int]bool, len(chunks))
	for _, chunk := range chunks {
		seen[chunk.Seq] = true
	}
	for i := 0; i < len(chunks); i++ {
		if !seen[i] {
			return i, true
		}
	}
	return 0, false
}

// audioExtension 从存储路径取扩展名，缺省 .webm（麦克风录音的容器）。
func audioExtension(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == "" {
		return ".webm"
	}
	return ext
}
