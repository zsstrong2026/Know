// asynq 任务：拼装后的预处理 + 逐片转写 + 纪要生成。
//
// 两个任务而不是三个：转写与摘要在同一个 handler 里顺序执行，减少状态流转
// 与「转写完成但摘要任务丢了」的中间态。重试摘要由 Retry(?scope=summary)
// 单独入队同一个 handler，靠 payload 的 Scope 分流。
package meetingrecording

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/hibiken/asynq"

	"github.com/Tencent/WeKnora/internal/adapters/asrclient"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// 三个 ffmpeg 调用的间接层：pipeline 的端到端测试需要在不装 ffmpeg 的机器上
// 跑完「上传 → 转写 → ready」整条链路，因此把探测/规范化/切片做成包级变量，
// 测试可以临时替换成假实现。生产路径永远指向真实函数（默认值就是它们）。
var (
	probeDurationFn = ProbeDuration
	normalizeFn     = Normalize
	cutSliceFn      = CutSlice
)

// errSidecarDisabled 表示服务端没配置 sidecar：转写注定失败，且不是用户能修的。
var errSidecarDisabled = errors.New("asr sidecar is not configured")

// errFinalizeNotReady 表示拼装兜底任务来早了（客户端可能还在传最后几片）。
//
// 单独成一个哨兵而不是裸 errors.New：调用方（测试与将来的重试策略）需要
// 「这是可重试的暂态」与「这是不可恢复的坏记录」之间的区分。
var errFinalizeNotReady = errors.New("recording is not ready to finalize")

// sidecarCodeAudioTooLong 是 sidecar 自己的时长安全阀错误码。
//
// 它在 asr-sidecar 的处理器里拼定（不是 Go 侧常量），所以在这里复制一份字面量；
// 落库前会被 meetingErrorCode 折成 types.MeetingErrAudioTooLarge。
const sidecarCodeAudioTooLong = "audio_too_long"

// runSlices 逐片调用 sidecar，返回合并后的分段、切片状态与错误（R3）。
//
// 纯函数：不碰 DB、不碰 asynq、不碰文件删除，因此可以在一张 httptest server
// 上把「单片失败」「sidecar 不可达」这些契约路径跑成单测。
//
// 契约（与 spec §4.5 一致）：
//   - 健康检查失败 → 返回 error 且 wrap asrclient.ErrUnavailable（调用方据此
//     判 engine_unavailable、不消耗重试）
//   - 单片失败重试 1 次；仍失败则该片号进 state.Failed，其余片照常返回，
//     err == nil（终态由调用方判 partial）
//   - 全部片失败 → 返回 errors.Join(第一片的真实错误, ErrUnavailable)：前半段让
//     调用方还能取出 sidecar 给的 code（unsupported_format / local_file_unreadable），
//     后半段保证「全片失败」仍被归类成 ErrUnavailable（不消耗重试）。
//
// 文件读取失败（local_file_unreadable）单独处理：那是本地前提不满足，
// 重试无用，直接整体失败并透出 *RejectedError，由调用方映射成错误码。
func runSlices(
	ctx context.Context,
	client *asrclient.Client,
	starts []int64,
	workDir string,
	speakerMap map[string]string,
	hotwords string,
) ([]types.MeetingSegment, types.SliceState, error) {
	state := types.SliceState{Total: len(starts), Failed: []int{}}
	if len(starts) == 0 {
		return nil, state, errors.New("no slices to transcribe")
	}
	if client == nil {
		return nil, state, fmt.Errorf("%w: %v", asrclient.ErrUnavailable, errSidecarDisabled)
	}
	if _, err := client.Health(ctx); err != nil {
		// 不消耗重试：部署问题不是任务问题，调用方会把它落成 failed。
		return nil, state, fmt.Errorf("asr health check failed: %w", err)
	}

	type result struct {
		index    int
		segments []types.MeetingSegment
		err      error
	}

	// 数量小、但每片可能几十秒：用固定数量的 worker 池（SliceConcurrency），
	// 而不是「一片一个 goroutine」——两小时的会议会有几十片，全并发会把 sidecar 打满。
	work := make(chan int)
	results := make(chan result)
	workers := SliceConcurrency
	if workers > len(starts) {
		workers = len(starts)
	}

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range work {
				segments, err := transcribeOne(ctx, client, workDir, idx, starts[idx], hotwords)
				results <- result{index: idx, segments: segments, err: err}
			}
		}()
	}
	go func() {
		defer close(work)
		for idx := range starts {
			select {
			case work <- idx:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		wg.Wait()
		close(results)
	}()

	perSlice := make([][]types.MeetingSegment, len(starts))
	// firstErr 记住「第一片真实失败」的错误。全部失败时把它一起返回，否则
	// 上游只能看到一个笼统的 ErrUnavailable，*RejectedError 里的 code 就永久
	// 丢掉了（meetingErrorCode 的 unsupported_format / local_file_unreadable
	// 分支会变成不可达代码）。谁先到不确定，但那不重要：同一轮的失败通常同源。
	var firstErr error
	for res := range results {
		if res.err != nil {
			state.Failed = append(state.Failed, res.index)
			if firstErr == nil {
				firstErr = res.err
			}
			logger.Warnf(ctx, "meeting: slice %d failed: %v", res.index, res.err)
			continue
		}
		perSlice[res.index] = res.segments
		state.Done++
	}
	// results 的到达顺序取决于调度，失败片号必须排序后再落库：
	// 前端按片号画缺失区间，顺序不稳会让同一份数据两次展示不同。
	sortInts(state.Failed)

	if len(state.Failed) == len(starts) {
		// Join 而不是只 wrap ErrUnavailable：前半段保留具体 code，
		// 后半段保证「全片失败」这条契约仍成立（errors.Is 对两者都成立）。
		return nil, state, errors.Join(firstErr,
			fmt.Errorf("%w: all %d slices failed", asrclient.ErrUnavailable, len(starts)))
	}
	merged := MergeSegments(perSlice)
	applySpeakerMap(merged, speakerMap)
	return merged, state, nil
}

// transcribeOne 转写一片，失败重试 1 次。
//
// 返回 error 而不是「空切片」：空切片本身是合法结果（片里没人说话），
// 用它表示失败会让 runSlices 分不清「这片安静」与「这片挂了」。
func transcribeOne(
	ctx context.Context, client *asrclient.Client, workDir string, idx int, startMs int64, hotwords string,
) ([]types.MeetingSegment, error) {
	segments, err := transcribeOnce(ctx, client, workDir, idx, startMs, hotwords)
	if err == nil {
		return segments, nil
	}
	// 本地文件读不到、请求被拒、上下文取消：重试同样会失败（或不该重试），直接放弃。
	if !retryableASRError(err) {
		return nil, err
	}
	segments, retryErr := transcribeOnce(ctx, client, workDir, idx, startMs, hotwords)
	if retryErr != nil {
		return nil, retryErr
	}
	return segments, nil
}

// retryableASRError 判断是否值得再试一次。
func retryableASRError(err error) bool {
	if err == nil {
		return false
	}
	// 请求被 sidecar 明确拒绝（4xx / 本地文件读不到）→ 重试无用。
	var rejected *asrclient.RejectedError
	if errors.As(err, &rejected) {
		return false
	}
	if errors.Is(err, asrclient.ErrRejected) {
		return false
	}
	// 调用方主动取消（任务被撤销）→ 不该重试。
	if errors.Is(err, context.Canceled) {
		return false
	}
	return true
}

// transcribeOnce 调一次 sidecar；把 asr 段转成本包的时间轴段。
func transcribeOnce(
	ctx context.Context, client *asrclient.Client, workDir string, idx int, startMs int64, hotwords string,
) ([]types.MeetingSegment, error) {
	path := slicePath(workDir, idx)
	res, err := client.Transcribe(ctx, asrclient.TranscribeRequest{
		FilePath: path,
		FileName: fmt.Sprintf("slice_%d.wav", idx),
		MimeType: "audio/wav",
		Hotwords: hotwords,
		// OffsetMs 交给 sidecar 加回（spec §4.3）：sidecar 知道实际处理边界，
		// Go 侧只做拼接与单调修正。
		OffsetMs: startMs,
	})
	if err != nil {
		return nil, err
	}
	out := make([]types.MeetingSegment, 0, len(res.Segments))
	for _, seg := range res.Segments {
		out = append(out, types.MeetingSegment{
			StartMs: seg.StartMs,
			EndMs:   seg.EndMs,
			Text:    seg.Text,
			Speaker: seg.Speaker,
		})
	}
	return out, nil
}

// applySpeakerMap 用映射把 spk 标签换成姓名。
//
// 就地改而不是另建切片：segments 归调用方独有，改完立刻序列化落库。
// 未命中的标签保持原样，由 BuildTranscript 决定怎么显示。
func applySpeakerMap(segments []types.MeetingSegment, speakerMap map[string]string) {
	if len(speakerMap) == 0 {
		return
	}
	for i := range segments {
		if name := strings.TrimSpace(speakerMap[segments[i].Speaker]); name != "" {
			segments[i].Speaker = name
		}
	}
}

// sortInts 原地升序排序。
func sortInts(values []int) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}

// slicePath 是规范化 wav 切出的一片在工作目录里的固定文件名。
//
// 与 media.go 的 CutSlice 约定一致：workDir 必须由 NewWorkDir 独占，
// 因此这里可以安全地用固定名。
func slicePath(workDir string, idx int) string {
	return fmt.Sprintf("%s/slice_%d.wav", workDir, idx)
}

// sliceFailure 给「单片的真实错误」补上 ErrUnavailable 归类，同时不覆盖具体 code。
//
// 单片重跑只有一条路径会走到这里，runSlices 不会替它做 Join，因此这里补一次：
//   - *RejectedError（4xx / 本地文件读不到）：具体 code 必须原样保留，直接返回；
//   - 已经是 ErrUnavailable / ErrEngine 归类的错误：join 一个同类哨兵没有信息增益，
//     也直接返回；
//   - 其余（未知错误 / 引擎侧 5xx）：补上 ErrUnavailable，让上层至少能按
//     「引擎不可用」处理，而不是掉进未知分支。
func sliceFailure(err error) error {
	if err == nil {
		return nil
	}
	var rejected *asrclient.RejectedError
	if errors.As(err, &rejected) {
		return err
	}
	if errors.Is(err, asrclient.ErrUnavailable) || errors.Is(err, asrclient.ErrEngine) {
		return err
	}
	// Join 而不是 Wrap：两个分支各自可判别，日志里也能同时看到原错误与归类。
	return errors.Join(err, asrclient.ErrUnavailable)
}

// meetingErrorCode 把转写链路上的错误翻译成落库的错误码（spec §9）。
//
// 分三档而不是一刀切 engine_unavailable：
//   - unsupported_format：sidecar 明确说这份音频解不了 → 重试无用，用户要换文件；
//   - local_file_unreadable：音频对象已经不在了（过期清理/被删）→ 重试无用，用户要重传；
//   - 其余（engine_not_loaded / engine_failed / bad_request / 不可达 / 未知）统一
//     engine_unavailable：对用户而言都是「现在转不了，稍后再试」，前端也只对这一档
//     显示「重试」按钮。
//
// 判断顺序刻意先看 *RejectedError 的具体 code，再看哨兵错误。asrclient 的
// RejectedError 只 Unwrap 到 ErrRejected（不指向 ErrUnavailable / ErrEngine），
// 所以两个分支本不重叠；但 runSlices 现在会把首片错误与 ErrUnavailable 用
// errors.Join 拼在一起，同一个错误两种判定都成立 —— 这时必须让带 code 的那支赢，
// 否则 unsupported_format / local_file_unreadable 又会被压回 engine_unavailable。
func meetingErrorCode(err error) string {
	if err == nil {
		return types.MeetingErrEngineUnavailable
	}
	var rejected *asrclient.RejectedError
	if errors.As(err, &rejected) {
		switch rejected.Code {
		case types.MeetingErrUnsupportedFormat:
			return types.MeetingErrUnsupportedFormat
		case types.MeetingErrLocalFileUnreadable:
			return types.MeetingErrLocalFileUnreadable
		case types.MeetingErrAudioTooLarge, sidecarCodeAudioTooLong:
			// sidecar 的 audio_too_long 是它的安全阀（ASR_MAX_AUDIO_SECONDS）：
			// 说明这一片仍然超过 sidecar 能吃的长度。Go 侧没有第二个码表达
			// 「音频太长」，前端也只有 audio_too_large 这一条提示（换小文件 /
			// 换短录音），所以两个名字合成一个落库值，避免出现前端认不出的码。
			return types.MeetingErrAudioTooLarge
		default:
			// engine_not_loaded / engine_failed / bad_request / empty_file ...
			// 都不值得用户单独处理，归成一档。
			return types.MeetingErrEngineUnavailable
		}
	}
	if errors.Is(err, asrclient.ErrUnavailable) || errors.Is(err, asrclient.ErrEngine) {
		return types.MeetingErrEngineUnavailable
	}
	return types.MeetingErrEngineUnavailable
}

// ProcessChunkFinalize 是麦克风拼装任务的兜底入口。
//
// 正常情况下麦克风的拼装根本不到这里：HTTP 的 finalize 已经同步拼完、置 queued
// 并入队转写（用户点了结束就该立刻看到结果）。这个 handler 只是安全网 ——
// 万一 finalize 请求丢失、服务在拼装中途重启，队列里残留的这条任务要能被消费掉，
// 而不是因为「没注册 handler」被 asynq 归档堆积。
//
// 分两种情况：
//   - 还在 uploading 且一片都没有：客户端可能刚开录音，什么都不用做，消费掉即可；
//   - 还在 uploading 但已有分片：说明客户端确实传过片，只是没走到 finalize。
//     这里不能静默丢（那会让记录永远停在 uploading），返回 error 让 asynq
//     稍后重试 —— 客户端可能正在上传最后几片。
func (s *Service) ProcessChunkFinalize(ctx context.Context, t *asynq.Task) error {
	payload, ok := decodeFinalize(t)
	if !ok {
		return nil
	}
	ctx = withRecordingOwner(ctx, payload.TenantID, payload.OwnerID)
	rec, err := s.repo.GetRecording(ctx, payload.TenantID, payload.OwnerID, payload.Recording)
	if err != nil {
		logger.Warnf(ctx, "meeting: finalize task cannot load recording %s: %v", payload.Recording, err)
		return nil
	}
	if rec.Status != types.MeetingStatusUploading {
		// 已经进入流水线（或已终态）：兜底无事可做。
		return nil
	}
	chunks, err := s.repo.ListChunks(ctx, rec.ID)
	if err != nil {
		logger.Warnf(ctx, "meeting: finalize task cannot list chunks of %s: %v", rec.ID, err)
		return err
	}
	if len(chunks) == 0 {
		logger.Warnf(ctx, "meeting: recording %s is still uploading with no chunks, skip finalize", rec.ID)
		return nil
	}
	logger.Warnf(ctx, "meeting: recording %s still uploading with %d chunks, defer finalize",
		rec.ID, len(chunks))
	return fmt.Errorf("%w: recording %s still uploading with %d chunks",
		errFinalizeNotReady, rec.ID, len(chunks))
}

// ProcessTranscribe 是转写 + 纪要任务。
func (s *Service) ProcessTranscribe(ctx context.Context, t *asynq.Task) error {
	payload, ok := decodeTranscribe(t)
	if !ok {
		return nil
	}
	ctx = withRecordingOwner(ctx, payload.TenantID, payload.OwnerID)
	rec, err := s.repo.GetRecording(ctx, payload.TenantID, payload.OwnerID, payload.Recording)
	if err != nil {
		logger.Warnf(ctx, "meeting: transcribe task cannot load recording %s: %v", payload.Recording, err)
		return nil
	}
	switch payload.Scope {
	case "summary":
		return s.runSummaryOnly(ctx, rec)
	case "slice":
		return s.runSingleSlice(ctx, rec, payload.SliceIndex)
	default:
		return s.runFullPipeline(ctx, rec)
	}
}

// withRecordingOwner 给 worker 上下文补身份。
//
// asynq 从裸 ctx 启动，请求里的租户/属主已经不存在；仓储按 tenant+owner 过滤，
// 不补的话每次读取都是「不存在」。
func withRecordingOwner(ctx context.Context, tenantID uint64, ownerID string) context.Context {
	ctx = types.WithExecutionTenant(ctx, tenantID)
	return types.WithCaller(ctx, types.Caller{
		TenantID: tenantID,
		UserID:   ownerID,
		Role:     types.TenantRoleViewer,
	})
}

// decodeFinalize 解 payload；不可反序列化或字段缺失时返回 ok=false（不重试）。
func decodeFinalize(t *asynq.Task) (types.MeetingChunkFinalizePayload, bool) {
	var payload types.MeetingChunkFinalizePayload
	if t == nil {
		return payload, false
	}
	if err := json.Unmarshal(t.Payload(), &payload); err != nil {
		return payload, false
	}
	if payload.TenantID == 0 || payload.OwnerID == "" || payload.Recording == "" {
		return payload, false
	}
	return payload, true
}

// decodeTranscribe 同上。
func decodeTranscribe(t *asynq.Task) (types.MeetingTranscribePayload, bool) {
	var payload types.MeetingTranscribePayload
	if t == nil {
		return payload, false
	}
	if err := json.Unmarshal(t.Payload(), &payload); err != nil {
		return payload, false
	}
	if payload.TenantID == 0 || payload.OwnerID == "" || payload.Recording == "" {
		return payload, false
	}
	return payload, true
}

// runFullPipeline 是完整转写 + 纪要。
func (s *Service) runFullPipeline(ctx context.Context, rec *types.MeetingRecording) error {
	if rec.AudioPath == "" {
		return s.failRecording(ctx, rec, types.MeetingErrEngineUnavailable, "音频尚未保存完成，请重新上传")
	}
	if err := s.patch(ctx, rec, map[string]any{
		"status": types.MeetingStatusPreprocessing, "error_code": "", "error_message": "",
	}); err != nil {
		return nil
	}

	// 任务独占的临时目录（R4）：两小时的 wav 有上百 MB，用完不删就是磁盘泄漏。
	dir, err := NewWorkDir("")
	if err != nil {
		return s.failRecording(ctx, rec, types.MeetingErrEngineUnavailable, err.Error())
	}
	defer func() { _ = os.RemoveAll(dir) }()

	src, err := s.materializeAudio(ctx, rec, dir)
	if err != nil {
		return s.failRecording(ctx, rec, types.MeetingErrEngineUnavailable, err.Error())
	}

	durationMs, err := probeDurationFn(ctx, src)
	if err != nil {
		// ffprobe 失败 = 解码不了，属于格式问题，重试无用。
		return s.failRecording(ctx, rec, types.MeetingErrUnsupportedFormat, err.Error())
	}

	norm, err := normalizeFn(ctx, src, dir)
	if err != nil {
		return s.failRecording(ctx, rec, types.MeetingErrUnsupportedFormat, err.Error())
	}

	plan := PlanSlices(durationMs)
	starts, err := s.cutSlices(ctx, norm, dir, plan)
	if err != nil {
		return s.failRecording(ctx, rec, types.MeetingErrUnsupportedFormat, err.Error())
	}

	if err := s.patch(ctx, rec, map[string]any{
		"status": types.MeetingStatusTranscribing, "duration_ms": durationMs,
	}); err != nil {
		return nil
	}

	segments, state, sliceErr := runSlices(ctx, s.client, starts, dir,
		unmarshalSpeakerMap(rec.SpeakerMap), rec.Hotwords)
	if sliceErr != nil {
		// 全片失败或 sidecar 不可达：按 sidecar 给的 code 映射（格式不支持 / 本地文件
		// 读不到 / 引擎不可用），不要笼统写成 engine_unavailable。
		return s.failRecording(ctx, rec, meetingErrorCode(sliceErr), sliceErr.Error())
	}

	if err := s.writeTranscript(ctx, rec, segments, state); err != nil {
		return nil
	}
	return s.finishWithSummary(ctx, rec, segments, durationMs, state)
}

// cutSlices 按计划切片；plan 为空时整段转写，返回 [0]。
func (s *Service) cutSlices(
	ctx context.Context, norm, dir string, plan []Slice,
) ([]int64, error) {
	if len(plan) == 0 {
		// 整段：把它当成「从 0 开始的一片」，文件名与 CutSlice 的约定保持一致。
		if err := copyFile(norm, slicePath(dir, 0)); err != nil {
			return nil, err
		}
		return []int64{0}, nil
	}
	starts := make([]int64, 0, len(plan))
	for _, item := range plan {
		if _, err := cutSliceFn(ctx, norm, dir, item); err != nil {
			return nil, err
		}
		starts = append(starts, item.StartMs)
	}
	return starts, nil
}

// materializeAudio 把库里/对象存储里的音频落到本地临时目录。
//
// 已经是本地路径（local://）时直接返回绝对路径，省一次拷贝；
// 其它后端（对象存储 URL）走 GetFile 流式下载。
func (s *Service) materializeAudio(
	ctx context.Context, rec *types.MeetingRecording, dir string,
) (string, error) {
	if s.files == nil {
		return "", errors.New("file storage is not configured")
	}
	local := filepathFromLocal(rec.AudioPath)
	if local != "" {
		return local, nil
	}
	reader, err := s.files.GetFile(ctx, rec.AudioPath)
	if err != nil {
		return "", fmt.Errorf("open audio: %w", err)
	}
	defer func() { _ = reader.Close() }()
	out := dir + "/source" + audioExtension(rec.AudioPath)
	if err := writeStream(out, reader); err != nil {
		return "", fmt.Errorf("download audio: %w", err)
	}
	return out, nil
}

// writeTranscript 把 segments 与 slice_state 写库。
//
// 空切片必须编成 `[]` 而不是 `null`：API 契约与前端 TS 类型都声明这两列是
// 数组，`null` 会让前端在 `.map()` / `.length` 上直接崩，也让「安静的一整段
// 录音」与「还没转写」在数据上无法区分。MergeSegments 对空输入返回 nil，
// marshalJSON 又会把 nil 编成 null，因此在这里统一兜成空切片再编码。
func (s *Service) writeTranscript(
	ctx context.Context, rec *types.MeetingRecording,
	segments []types.MeetingSegment, state types.SliceState,
) error {
	if segments == nil {
		segments = []types.MeetingSegment{}
	}
	if state.Failed == nil {
		// slice_state.failed 同理：前端按长度判断「有没有缺片」，
		// null 会多出一个 null 检查分支。全成功时它应当是空数组。
		state.Failed = []int{}
	}
	segJSON, err := marshalJSON(segments)
	if err != nil {
		return s.failRecording(ctx, rec, types.MeetingErrEngineUnavailable, err.Error())
	}
	stateJSON, err := marshalJSON(state)
	if err != nil {
		return s.failRecording(ctx, rec, types.MeetingErrEngineUnavailable, err.Error())
	}
	if err := s.patch(ctx, rec, map[string]any{
		"segments": segJSON, "slice_state": stateJSON,
	}); err != nil {
		return nil
	}
	rec.Segments = segJSON
	rec.SliceState = stateJSON
	return nil
}

// finishWithSummary 在转写成功后生成纪要并落终态。
//
// 摘要失败不回滚转写：状态停在 ready/partial，error_code=summary_failed，
// 用户可以只重试摘要（spec §9「可恢复」）。
func (s *Service) finishWithSummary(
	ctx context.Context, rec *types.MeetingRecording,
	segments []types.MeetingSegment, durationMs int64, state types.SliceState,
) error {
	status := types.MeetingStatusReady
	if len(state.Failed) > 0 {
		status = types.MeetingStatusPartial
	}
	if err := s.patch(ctx, rec, map[string]any{
		"status": types.MeetingStatusSummarizing,
	}); err != nil {
		return nil
	}

	summary, sumErr := s.summarize(ctx, rec, segments, durationMs)
	if sumErr != nil {
		logger.Warnf(ctx, "meeting: summarize %s failed: %v", rec.ID, sumErr)
		return s.patch(ctx, rec, map[string]any{
			"status":        status,
			"error_code":    types.MeetingErrSummaryFailed,
			"error_message": sumErr.Error(),
		})
	}
	raw, err := marshalJSON(summary)
	if err != nil {
		return s.patch(ctx, rec, map[string]any{
			"status": status, "error_code": types.MeetingErrSummaryFailed,
		})
	}
	rec.SummaryJSON = raw
	return s.patch(ctx, rec, map[string]any{
		"status":        status,
		"summary_json":  raw,
		"error_code":    "",
		"error_message": "",
	})
}

// summarize 组装转写全文并调模型。
func (s *Service) summarize(
	ctx context.Context, rec *types.MeetingRecording,
	segments []types.MeetingSegment, durationMs int64,
) (*types.MeetingSummary, error) {
	if s.models == nil {
		return nil, errors.New("chat model provider is not configured")
	}
	modelID, err := s.resolveChatModelID(ctx, rec)
	if err != nil {
		return nil, err
	}
	model, err := s.models.GetChatModel(ctx, modelID)
	if err != nil {
		return nil, fmt.Errorf("load chat model %q: %w", modelID, err)
	}
	speakerMap := unmarshalSpeakerMap(rec.SpeakerMap)
	transcript := BuildTranscript(segments, speakerMap)
	return NewSummarizer(model).Summarize(ctx, transcript, speakerMap, durationMs)
}

// resolveChatModelID 取记录上钉住的模型；没钉时退回租户默认的 KnowledgeQA 模型。
//
// 先看记录再查默认是刻意的：同一条录音的纪要应该用同一个模型出，
// 否则改一次租户默认就会让历史录音的重算结果与当初不一致。
func (s *Service) resolveChatModelID(
	ctx context.Context, rec *types.MeetingRecording,
) (string, error) {
	if id := strings.TrimSpace(rec.ChatModelID); id != "" {
		return id, nil
	}
	models, err := s.models.ListModels(ctx)
	if err != nil {
		return "", fmt.Errorf("list models: %w", err)
	}
	for _, model := range models {
		if model.Type == types.ModelTypeKnowledgeQA && model.IsDefault {
			return model.ID, nil
		}
	}
	return "", errors.New("no default chat model for meeting summary")
}

// errRecordingTerminal 表示目标行已经是终态，本次写入被守卫拒绝。
//
// 单独成哨兵便于调用方区分「写不进去」的原因：这不是 DB 故障，而是一次
// 本该被丢弃的写入（典型场景是取消之后才跑完的孤儿 worker）。
var errRecordingTerminal = errors.New("meeting recording is already finished")

// patchMode 决定「持久化行已是终态」时还能不能写。
type patchMode int

const (
	// patchIfInFlight 是默认模式：终态行（ready / partial / failed / cancelled）
	// 不再接受进度回写。这是取消语义真正生效的地方 —— asynq 里已经派发的任务
	// 无法被中断，只能靠「它回写时不认」来保住用户的决定。
	patchIfInFlight patchMode = iota
	// patchForce 显式覆盖终态：只给「把失败如实落库」这类必须生效的写入用。
	// 即便如此也仍然拒绝覆盖 cancelled —— 取消是用户的显式决定，任何自动
	// 流程都不该把它改写成别的状态。
	patchForce
)

// patch 写库并同步内存里的 rec；写失败（通常是被删/被转走）时返回错误，
// 调用方应立即收手 —— 继续写只会不停报 NotFound。
func (s *Service) patch(ctx context.Context, rec *types.MeetingRecording, fields map[string]any) error {
	return s.patchMode(ctx, rec, fields, patchIfInFlight)
}

// patchForce 是 patch 的「允许覆盖终态」变体（见 patchMode）。
func (s *Service) patchForce(ctx context.Context, rec *types.MeetingRecording, fields map[string]any) error {
	return s.patchMode(ctx, rec, fields, patchForce)
}

// patchMode 是 patch 的唯一实现：先读一次当前状态判定守卫，再写。
//
// 为什么多读一次而不是把状态放进 UPDATE 的 WHERE：仓储的 UpdateFields 是
// 「按列白名单局部更新」，没有 CAS 参数；在服务层读一次并判定，能把错误信息
// 带上真实状态（日志与测试都要看到「为什么没写进去」）。真正的写竞争由
// 单 worker 串行（同一录音只有一个在跑的任务）保证。
func (s *Service) patchMode(
	ctx context.Context, rec *types.MeetingRecording, fields map[string]any, mode patchMode,
) error {
	current, err := s.repo.GetRecording(ctx, rec.TenantID, rec.OwnerID, rec.ID)
	if err != nil {
		logger.Warnf(ctx, "meeting: cannot reload recording %s before patch: %v", rec.ID, err)
		return err
	}
	// 守卫看着的是「库里的」状态，不是内存里的 rec：内存里的那份可能已经
	// 落后于用户刚才点下的取消。
	if current.Status == types.MeetingStatusCancelled ||
		(mode == patchIfInFlight && current.IsTerminal()) {
		logger.Warnf(ctx, "meeting: refuse to patch %s in status %s (fields=%v)",
			rec.ID, current.Status, keysOf(fields))
		return fmt.Errorf("%w: status=%s", errRecordingTerminal, current.Status)
	}
	if err := s.repo.UpdateFields(ctx, rec.TenantID, rec.OwnerID, rec.ID, fields); err != nil {
		logger.Warnf(ctx, "meeting: update recording %s failed: %v", rec.ID, err)
		return err
	}
	rec.UpdatedAt = timeNow()
	if next, ok := fields["status"].(string); ok {
		rec.Status = next
	}
	return nil
}

// keysOf 把字段名排成稳定顺序的切片，仅供日志使用。
//
// 排序是为了让同一次写入在两次日志里顺序一致：map 遍历顺序随机，
// 不排序的话「同一行被改了哪些列」在日志里不可比。
func keysOf(fields map[string]any) []string {
	out := make([]string, 0, len(fields))
	for key := range fields {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

// failRecording 写 failed + error_code（终态）。
//
// 用 patchForce：这条写入必须生效 —— 一个已经在 summarizing 的失败（例如
// 摘要重跑失败）也要如实落库，而不是因为「进度回写不能碰终态」被丢掉。
// 它仍然跨不过 cancelled：用户取消之后跑完的孤儿 worker 不该把行改成 failed。
//
// 写库失败时把错误返回出去：那意味着「失败」这个事实本身没落库，记录会永远停在
// 中间态；返回错误让 asynq 重试一次，比吞掉更有可能把状态补上。写成功则返回 nil ——
// 业务失败已经如实记录，重试只会把同一个错误再跑一遍。
func (s *Service) failRecording(
	ctx context.Context, rec *types.MeetingRecording, code, message string,
) error {
	logger.Warnf(ctx, "meeting: recording %s failed (%s): %s", rec.ID, code, clip(message))
	if err := s.patchForce(ctx, rec, map[string]any{
		"status":        types.MeetingStatusFailed,
		"error_code":    code,
		"error_message": clip(message),
	}); err != nil {
		return err
	}
	return nil
}

// runSummaryOnly 只重跑纪要（要求已有转写）。
func (s *Service) runSummaryOnly(ctx context.Context, rec *types.MeetingRecording) error {
	segments := unmarshalSegments(rec.Segments)
	if len(segments) == 0 {
		return s.failRecording(ctx, rec, types.MeetingErrSummaryFailed, "没有可用的转写内容")
	}
	if err := s.patch(ctx, rec, map[string]any{
		"status": types.MeetingStatusSummarizing, "error_code": "", "error_message": "",
	}); err != nil {
		return nil
	}
	var state types.SliceState
	if len(rec.SliceState) > 0 {
		_ = json.Unmarshal(rec.SliceState, &state)
	}
	return s.finishWithSummary(ctx, rec, segments, rec.DurationMs, state)
}

// runSingleSlice 重跑一片并与已有转写合并。
func (s *Service) runSingleSlice(ctx context.Context, rec *types.MeetingRecording, index int) error {
	if index < 0 {
		return s.failRecording(ctx, rec, types.MeetingErrEngineUnavailable, "切片序号非法")
	}
	if rec.AudioPath == "" {
		return s.failRecording(ctx, rec, types.MeetingErrEngineUnavailable, "音频已过期，无法重跑片段")
	}
	if err := s.patch(ctx, rec, map[string]any{
		"status": types.MeetingStatusTranscribing, "error_code": "", "error_message": "",
	}); err != nil {
		return nil
	}

	dir, err := NewWorkDir("")
	if err != nil {
		return s.failRecording(ctx, rec, types.MeetingErrEngineUnavailable, err.Error())
	}
	defer func() { _ = os.RemoveAll(dir) }()

	src, err := s.materializeAudio(ctx, rec, dir)
	if err != nil {
		return s.failRecording(ctx, rec, types.MeetingErrEngineUnavailable, err.Error())
	}
	norm, err := normalizeFn(ctx, src, dir)
	if err != nil {
		return s.failRecording(ctx, rec, types.MeetingErrUnsupportedFormat, err.Error())
	}
	plan := PlanSlices(rec.DurationMs)
	var target Slice
	if len(plan) == 0 {
		if index != 0 {
			return s.failRecording(ctx, rec, types.MeetingErrEngineUnavailable, "该录音未切片")
		}
		if err := copyFile(norm, slicePath(dir, 0)); err != nil {
			return s.failRecording(ctx, rec, types.MeetingErrEngineUnavailable, err.Error())
		}
	} else {
		if index >= len(plan) {
			return s.failRecording(ctx, rec, types.MeetingErrEngineUnavailable, "切片序号越界")
		}
		target = plan[index]
		if _, err := cutSliceFn(ctx, norm, dir, target); err != nil {
			return s.failRecording(ctx, rec, types.MeetingErrUnsupportedFormat, err.Error())
		}
	}

	segments, state, sliceErr := runSlices(ctx, s.client, []int64{target.StartMs}, dir,
		unmarshalSpeakerMap(rec.SpeakerMap), rec.Hotwords)
	if sliceErr != nil {
		// 单片重跑同样要保住 sidecar 给的 code：unsupported_format 让用户换文件，
		// local_file_unreadable 让用户重传，都不能被笼统的 engine_unavailable 吃掉。
		failure := sliceFailure(sliceErr)
		return s.failRecording(ctx, rec, meetingErrorCode(failure), failure.Error())
	}

	// 合并：把原转写里落在该片区间内的段剔掉，再并上新结果。
	rebuilt := replaceSliceSegments(unmarshalSegments(rec.Segments), segments, target)
	state.Total = sliceTotal(rec, plan)
	state.Done = state.Total - len(state.Failed)
	if err := s.writeTranscript(ctx, rec, rebuilt, state); err != nil {
		return nil
	}
	return s.finishWithSummary(ctx, rec, rebuilt, rec.DurationMs, state)
}

// replaceSliceSegments 用新片结果替换旧转写中落在该片区间内的段。
//
// 区间取 [start, start+length)；没有切片（整段）时直接整体替换。
func replaceSliceSegments(
	existing, replacement []types.MeetingSegment, target Slice,
) []types.MeetingSegment {
	if target.LengthMs == 0 {
		return replacement
	}
	end := target.StartMs + target.LengthMs
	kept := make([]types.MeetingSegment, 0, len(existing)+len(replacement))
	for _, seg := range existing {
		if seg.StartMs >= target.StartMs && seg.StartMs < end {
			continue
		}
		kept = append(kept, seg)
	}
	return MergeSegments([][]types.MeetingSegment{kept, replacement})
}

// sliceTotal 取原有的切片总数；没有记录时按计划推算。
func sliceTotal(rec *types.MeetingRecording, plan []Slice) int {
	var state types.SliceState
	if len(rec.SliceState) > 0 {
		if err := json.Unmarshal(rec.SliceState, &state); err == nil && state.Total > 0 {
			return state.Total
		}
	}
	if len(plan) == 0 {
		return 1
	}
	return len(plan)
}
