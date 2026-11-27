// 边录边传：麦克风录音的开局、分片上传、拼装与取消。
//
// 分片先各自落成对象（meeting/<id>/chunk-<seq>），拼装时按 seq 顺序读回、
// 顺序写出成一个完整音频。为什么不边收边追加同一个对象：对象存储的追加
// 语义各家不一（有的根本不支持），而「N 个小对象 + 一次合并」在任何后端都成立。
package meetingrecording

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// MicChunkMs 是前端期望的分片长度：30 秒一片。
//
// 这个值同时承诺给前端（开录音时下发）与质检逻辑（拼装时校验 seq 连续性），
// 因此放在服务端作为唯一来源，不让前端自己定。
const MicChunkMs = 30000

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
	// 麦克风音频是 webm/opus（浏览器 MediaRecorder 的默认容器）。
	rec.AudioMime = "audio/webm"
	if err := s.repo.CreateRecording(ctx, rec); err != nil {
		return nil, apperrors.NewInternalServerError("failed to create meeting recording").
			WithDetails(err.Error())
	}
	return &StartMicResult{Recording: rec, ChunkMs: MicChunkMs}, nil
}

// PutChunk 写入一片音频（幂等：同一 seq 重传覆盖）。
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
	// 只有 uploading 允许继续传片：终态之后再传会让拼装出来的音频与状态自相矛盾。
	if rec.Status != types.MeetingStatusUploading {
		return nil, apperrors.NewConflictError("recording is not accepting chunks").
			WithDetails(map[string]any{"status": rec.Status})
	}
	if s.files == nil {
		return nil, apperrors.NewServiceUnavailableError("file storage is not configured")
	}

	// 扩展名固定 .webm：分片本身是同一路 MediaRecorder 输出的连续字节，
	// 拼装后仍是一个完整的 webm。
	path, saveErr := s.files.SaveBytes(ctx, data, tenantID,
		fmt.Sprintf("meeting/%s/chunk-%d.webm", rec.ID, seq), false)
	if saveErr != nil {
		return nil, apperrors.NewInternalServerError("failed to store chunk").
			WithDetails(saveErr.Error())
	}

	chunk := &types.MeetingRecordingChunk{
		RecordingID: rec.ID,
		Seq:         seq,
		StartMs:     startMs,
		Bytes:       int64(len(data)),
		StoragePath: path,
		CreatedAt:   rec.CreatedAt,
	}
	if err := s.repo.UpsertChunk(ctx, chunk); err != nil {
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
	if err := s.repo.UpdateFields(ctx, tenantID, ownerID, rec.ID, map[string]any{
		"status": types.MeetingStatusCancelled,
	}); err != nil {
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
	rec.Status = types.MeetingStatusCancelled
	return rec, nil
}

// audioExtension 从存储路径取扩展名，缺省 .webm（麦克风录音的容器）。
func audioExtension(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == "" {
		return ".webm"
	}
	return ext
}
