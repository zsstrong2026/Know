// 回声草稿的段落管理：收段、删段、单段试听与多段合并。
//
// 为什么需要「段」这一层：一次回声记录常常不是一口气说完的，用户会中途停下、
// 过一会儿再录。每段来自一次独立的 MediaRecorder，各有独立的容器头，所以
// 只能在「结束并转写」时先统一解码成 wav 再拼接；段内仍按 30 秒切片边录边传。
package meetingrecording

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// ClosePart 收尾当前尚未归档的分片，把它落成一段。
//
// 幂等：没有待归档分片时直接返回现有段列表。抽屉打开时会先调一次，用来把
// 浏览器崩溃留下的半截录音自动收成一段，不丢已录内容。
func (s *Service) ClosePart(ctx context.Context, id string) (*types.MeetingRecording, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	rec, err := s.repo.GetRecording(ctx, tenantID, ownerID, strings.TrimSpace(id))
	if err != nil {
		return nil, translateErr(err, "meeting recording not found")
	}
	return s.closePart(ctx, rec)
}

// closePart 是 ClosePart 的内部实现，调用方已取到记录并校验过归属。
func (s *Service) closePart(
	ctx context.Context, rec *types.MeetingRecording,
) (*types.MeetingRecording, error) {
	if rec.Source != types.MeetingSourceMic {
		return nil, apperrors.NewValidationError("only mic recordings have parts").
			WithDetails(map[string]any{"source": rec.Source})
	}
	if rec.Status != types.MeetingStatusDraft && rec.Status != types.MeetingStatusUploading {
		return nil, apperrors.NewConflictError("recording is not accepting parts").
			WithDetails(map[string]any{"status": rec.Status})
	}
	chunks, err := s.repo.ListChunks(ctx, rec.ID)
	if err != nil {
		return nil, apperrors.NewInternalServerError("failed to list chunks").WithDetails(err.Error())
	}
	parts, err := s.repo.ListParts(ctx, rec.ID)
	if err != nil {
		return nil, apperrors.NewInternalServerError("failed to list parts").WithDetails(err.Error())
	}
	if len(chunks) == 0 {
		fillPartStarts(parts)
		rec.Parts = parts
		return rec, nil
	}
	if s.files == nil {
		return nil, apperrors.NewServiceUnavailableError("file storage is not configured")
	}
	// 同一路 MediaRecorder 切出的分片是同一容器的碎片，可以直接字节相连。
	data, err := s.concatChunks(ctx, chunks)
	if err != nil {
		return nil, apperrors.NewInternalServerError("failed to assemble part").
			WithDetails(err.Error())
	}
	// 时长优先用 ffprobe 实测；探测失败时退回「最后一片起点 + 一片长度」的估算。
	fallback := chunks[len(chunks)-1].StartMs + MicChunkMs
	duration := s.probePartDuration(ctx, data, fallback)
	partNo := nextPartNo(parts)
	startMs := totalPartDuration(parts)
	path, saveErr := s.files.SaveBytes(ctx, data, rec.TenantID, partObjectName(rec.ID, partNo), false)
	if saveErr != nil {
		return nil, apperrors.NewInternalServerError("failed to store part").
			WithDetails(saveErr.Error())
	}
	part := &types.MeetingRecordingPart{
		ID:          uuid.NewString(),
		RecordingID: rec.ID,
		PartNo:      partNo,
		StartMs:     startMs,
		DurationMs:  duration,
		Bytes:       int64(len(data)),
		StoragePath: path,
		CreatedAt:   time.Now().UTC(),
	}
	if err := s.repo.CreatePart(ctx, part); err != nil {
		s.deleteAudio(ctx, path)
		return nil, apperrors.NewInternalServerError("failed to record part").
			WithDetails(err.Error())
	}
	// 分片已经并入段对象，立刻清掉：否则下次录音的 seq 会与残留行撞唯一索引。
	for _, chunk := range chunks {
		s.deleteAudio(ctx, chunk.StoragePath)
	}
	if err := s.repo.DeleteChunks(ctx, rec.ID); err != nil {
		logger.Warnf(ctx, "meeting: delete chunks of %s after close part failed: %v", rec.ID, err)
	}
	rec.DurationMs = startMs + duration
	// 累计时长写库：列表里的草稿卡片直接读它，不必再算一遍段列表。
	if err := s.repo.UpdateFields(ctx, rec.TenantID, rec.OwnerID, rec.ID,
		map[string]any{"duration_ms": rec.DurationMs}); err != nil {
		logger.Warnf(ctx, "meeting: update duration of %s after close part failed: %v", rec.ID, err)
	}
	rec.Parts = append(parts, part)
	return rec, nil
}

// DeletePart 删除一段录音（连带音频对象）。
//
// 段号不重排：重排会撞上 (recording_id, part_no) 之外的历史引用，也会让
// 删除变成一次全表更新。剩余段的起点在合并时统一重算，展示层只看顺序。
func (s *Service) DeletePart(
	ctx context.Context, id string, partNo int,
) (*types.MeetingRecording, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	rec, err := s.repo.GetRecording(ctx, tenantID, ownerID, strings.TrimSpace(id))
	if err != nil {
		return nil, translateErr(err, "meeting recording not found")
	}
	if rec.Status != types.MeetingStatusDraft && rec.Status != types.MeetingStatusUploading {
		return nil, apperrors.NewConflictError("recording is not a draft").
			WithDetails(map[string]any{"status": rec.Status})
	}
	parts, err := s.repo.ListParts(ctx, rec.ID)
	if err != nil {
		return nil, apperrors.NewInternalServerError("failed to list parts").WithDetails(err.Error())
	}
	var target *types.MeetingRecordingPart
	for _, part := range parts {
		if part.PartNo == partNo {
			target = part
			break
		}
	}
	if target == nil {
		return nil, notFound("recording part not found")
	}
	if err := s.repo.DeletePart(ctx, rec.ID, partNo); err != nil {
		return nil, apperrors.NewInternalServerError("failed to delete part").
			WithDetails(err.Error())
	}
	s.deleteAudio(ctx, target.StoragePath)
	rest := make([]*types.MeetingRecordingPart, 0, len(parts)-1)
	for _, part := range parts {
		if part.PartNo != partNo {
			rest = append(rest, part)
		}
	}
	fillPartStarts(rest)
	rec.Parts = rest
	rec.DurationMs = totalPartDuration(rest)
	if err := s.repo.UpdateFields(ctx, rec.TenantID, rec.OwnerID, rec.ID,
		map[string]any{"duration_ms": rec.DurationMs}); err != nil {
		logger.Warnf(ctx, "meeting: update duration of %s after delete part failed: %v", rec.ID, err)
	}
	return rec, nil
}

// PartAudio 返回单段音频字节流，供抽屉里试听后决定删不删。
func (s *Service) PartAudio(
	ctx context.Context, id string, partNo int,
) (io.ReadCloser, string, int64, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, "", 0, err
	}
	rec, err := s.repo.GetRecording(ctx, tenantID, ownerID, strings.TrimSpace(id))
	if err != nil {
		return nil, "", 0, translateErr(err, "meeting recording not found")
	}
	parts, err := s.repo.ListParts(ctx, rec.ID)
	if err != nil {
		return nil, "", 0, apperrors.NewInternalServerError("failed to list parts").
			WithDetails(err.Error())
	}
	for _, part := range parts {
		if part.PartNo != partNo {
			continue
		}
		if s.files == nil {
			return nil, "", 0, apperrors.NewServiceUnavailableError("file storage is not configured")
		}
		reader, getErr := s.files.GetFile(ctx, part.StoragePath)
		if getErr != nil {
			return nil, "", 0, apperrors.NewInternalServerError("failed to read part audio").
				WithDetails(getErr.Error())
		}
		return reader, "audio/webm", part.Bytes, nil
	}
	return nil, "", 0, notFound("recording part not found")
}

// finalizeDraft 把草稿的各段拼成一条完整音频，置 queued 并入队转写。
func (s *Service) finalizeDraft(
	ctx context.Context, rec *types.MeetingRecording,
) (*types.MeetingRecording, error) {
	// 先把可能残留的分片收尾：用户直接点「结束并转写」时，最后一段还没走收段接口。
	rec, err := s.closePart(ctx, rec)
	if err != nil {
		return nil, err
	}
	parts := rec.Parts
	if len(parts) == 0 {
		return nil, apperrors.NewValidationError("recording has no parts").
			WithDetails(map[string]any{"recording_id": rec.ID})
	}
	fillPartStarts(parts)
	duration := totalPartDuration(parts)
	audioPath, audioMime, audioBytes := "", "", int64(0)
	if len(parts) == 1 {
		// 只有一段时不需要重编码，直接复用段对象。
		audioPath = parts[0].StoragePath
		audioMime = "audio/webm"
		audioBytes = parts[0].Bytes
	} else {
		mergedPath, mergedBytes, mergeErr := s.mergeParts(ctx, rec, parts)
		if mergeErr != nil {
			return nil, apperrors.NewInternalServerError("failed to merge parts").
				WithDetails(mergeErr.Error())
		}
		audioPath = mergedPath
		audioMime = "audio/wav"
		audioBytes = mergedBytes
	}
	fields := map[string]any{
		"status":           types.MeetingStatusQueued,
		"audio_path":       audioPath,
		"audio_mime":       audioMime,
		"audio_bytes":      audioBytes,
		"duration_ms":      duration,
		"audio_expires_at": s.expiresAt(),
		"error_code":       "",
		"error_message":    "",
	}
	written, updateErr := s.repo.UpdateFieldsIfStatus(ctx, rec.TenantID, rec.OwnerID, rec.ID,
		[]string{types.MeetingStatusDraft, types.MeetingStatusUploading}, fields)
	if updateErr != nil {
		// 合并出的对象没有任何记录引用，落库失败就顺手删掉。
		if len(parts) > 1 {
			s.deleteAudio(ctx, audioPath)
		}
		return nil, apperrors.NewInternalServerError("failed to finalize recording").
			WithDetails(updateErr.Error())
	}
	if !written {
		// 并发下已被别的请求推进：丢弃这次合并产物，返回最新状态。
		if len(parts) > 1 {
			s.deleteAudio(ctx, audioPath)
		}
		latest, getErr := s.repo.GetRecording(ctx, rec.TenantID, rec.OwnerID, rec.ID)
		if getErr != nil {
			return nil, translateErr(getErr, "meeting recording not found")
		}
		return latest, nil
	}
	// 段已合并进 audio_path：单段时那个对象就是最终音频，不能删。
	for _, part := range parts {
		if part.StoragePath != audioPath {
			s.deleteAudio(ctx, part.StoragePath)
		}
	}
	if err := s.repo.DeleteAllParts(ctx, rec.ID); err != nil {
		logger.Warnf(ctx, "meeting: delete parts of %s after finalize failed: %v", rec.ID, err)
	}
	rec.Status = types.MeetingStatusQueued
	rec.AudioPath = audioPath
	rec.AudioMime = audioMime
	rec.AudioBytes = audioBytes
	rec.DurationMs = duration
	rec.Parts = nil
	if err := s.enqueueTranscribe(ctx, rec, RetryScope{SliceIndex: -1}); err != nil {
		logger.Warnf(ctx, "meeting: enqueue transcribe for %s failed: %v", rec.ID, err)
	}
	return rec, nil
}

// mergeParts 把多段音频规范化为 wav 后按顺序拼接，返回存储路径与字节数。
func (s *Service) mergeParts(
	ctx context.Context, rec *types.MeetingRecording, parts []*types.MeetingRecordingPart,
) (string, int64, error) {
	dir, err := NewWorkDir("")
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	wavs := make([]string, 0, len(parts))
	for i, part := range parts {
		// 每段一个独立子目录：Normalize 内部固定输出 norm.wav，共用一个目录会互相覆盖。
		sub, subErr := NewWorkDir(dir)
		if subErr != nil {
			return "", 0, subErr
		}
		local, stageErr := s.stageStoredFile(ctx, part.StoragePath, sub, fmt.Sprintf("part_%d", i))
		if stageErr != nil {
			return "", 0, fmt.Errorf("stage part %d: %w", part.PartNo, stageErr)
		}
		wav, normErr := normalizeFn(ctx, local, sub)
		if normErr != nil {
			return "", 0, fmt.Errorf("normalize part %d: %w", part.PartNo, normErr)
		}
		wavs = append(wavs, wav)
	}
	merged, err := concatWavFn(ctx, wavs, dir)
	if err != nil {
		return "", 0, err
	}
	data, err := os.ReadFile(merged)
	if err != nil {
		return "", 0, fmt.Errorf("read merged audio: %w", err)
	}
	path, err := s.files.SaveBytes(ctx, data, rec.TenantID, "meeting/"+rec.ID+".wav", false)
	if err != nil {
		return "", 0, err
	}
	return path, int64(len(data)), nil
}

// stageStoredFile 把一个存储对象落到本地目录，返回本地路径。
func (s *Service) stageStoredFile(
	ctx context.Context, storagePath, dir, name string,
) (string, error) {
	if s.files == nil {
		return "", fmt.Errorf("file storage is not configured")
	}
	if local := filepathFromLocal(storagePath); local != "" {
		return local, nil
	}
	reader, err := s.files.GetFile(ctx, storagePath)
	if err != nil {
		return "", err
	}
	defer func() { _ = reader.Close() }()
	out := filepath.Join(dir, name+audioExtension(storagePath))
	if err := writeStream(out, reader); err != nil {
		return "", err
	}
	return out, nil
}

// probePartDuration 用 ffprobe 探测一段音频的真实时长，失败时返回估算值。
func (s *Service) probePartDuration(ctx context.Context, data []byte, fallback int64) int64 {
	dir, err := NewWorkDir("")
	if err != nil {
		return fallback
	}
	defer func() { _ = os.RemoveAll(dir) }()
	src := filepath.Join(dir, "part.webm")
	if err := os.WriteFile(src, data, 0o600); err != nil {
		return fallback
	}
	ms, probeErr := probeDurationFn(ctx, src)
	if probeErr != nil || ms <= 0 {
		return fallback
	}
	return ms
}

// fillPartStarts 按顺序重算各段在合并音频中的起点（不落库，仅用于返回体）。
func fillPartStarts(parts []*types.MeetingRecordingPart) {
	var cursor int64
	for _, part := range parts {
		part.StartMs = cursor
		cursor += part.DurationMs
	}
}

// totalPartDuration 返回全部段的累计时长。
func totalPartDuration(parts []*types.MeetingRecordingPart) int64 {
	var total int64
	for _, part := range parts {
		total += part.DurationMs
	}
	return total
}

// nextPartNo 返回下一个段号（已有段号的最大值 + 1）。
func nextPartNo(parts []*types.MeetingRecordingPart) int {
	maxNo := 0
	for _, part := range parts {
		if part.PartNo > maxNo {
			maxNo = part.PartNo
		}
	}
	return maxNo + 1
}

// partObjectName 返回段音频提交给存储层的对象名（只有扩展名有效）。
func partObjectName(recordingID string, partNo int) string {
	return fmt.Sprintf("meeting/%s/part-%d.webm", recordingID, partNo)
}
