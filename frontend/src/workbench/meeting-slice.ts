/**
 * 会议详情的展示口径：时间戳与缺片区间。
 *
 * 常量必须与后端 `internal/application/service/meetingrecording/slice.go` 的
 * SliceLengthMs / SliceOverlapMs 保持一致：后端只把失败片号写进
 * `slice_state.failed`，区间是前端按这份切片计划推算出来的。多存一份区间
 * 就会多一处与服务端漂移的机会（改了片长，旧记录里的区间不会跟着变），
 * 所以这里只放常量与纯函数，不读接口、不依赖 i18n。
 */
import type { MeetingSliceState } from '@/types/workbench'

/** 单片长度：20 分钟（后端 SliceLengthMs）。 */
export const MEETING_SLICE_LENGTH_MS = 20 * 60 * 1000

/** 每片末尾多带的重叠：1 秒，避免切点吞字（后端 SliceOverlapMs）。 */
export const MEETING_SLICE_OVERLAP_MS = 1000

/**
 * 后端落库的错误码（`internal/types/meeting_recording.go`）。
 *
 * 这里只列前端要分支处理的那些：错误码是「用户该做什么」的唯一依据，
 * 认不出的码仍要展示 `error_message`，所以不必求全。
 */
export const MEETING_ERR_ENGINE_UNAVAILABLE = 'engine_unavailable'
export const MEETING_ERR_UNSUPPORTED_FORMAT = 'unsupported_format'
export const MEETING_ERR_AUDIO_TOO_LARGE = 'audio_too_large'
export const MEETING_ERR_SUMMARY_FAILED = 'summary_failed'
export const MEETING_ERR_LOCAL_FILE_UNREADABLE = 'local_file_unreadable'
/**
 * 麦克风录音传过分片却再没等到结束请求（客户端关闭 / 断网 / 崩溃）。
 *
 * 后端兜底任务重试用尽后落这个码，把记录从 `uploading` 里救出来；它对用户的
 * 含义是「这段录音不完整了，需要重录」，与转写引擎故障完全不同。
 */
export const MEETING_ERR_UPLOAD_INTERRUPTED = 'upload_interrupted'

/**
 * 错误码 → 提示文案的 i18n 键。
 *
 * 写全量字面量（不拼模板串）：i18n 审计只认完整字面量键，拼出来的前缀一旦
 * 不被引用，重新生成语言包时会整组被剪掉。返回 undefined 表示这个码没有专门
 * 文案，调用方应退回后端给的 `error_message`。
 */
export function meetingErrorHintKey(code: string | null | undefined): string | undefined {
  switch (code) {
    case MEETING_ERR_ENGINE_UNAVAILABLE:
      return 'workbench.meeting.detail.statebar.failedHint'
    case MEETING_ERR_UNSUPPORTED_FORMAT:
      return 'workbench.meeting.detail.statebar.error.unsupportedFormat'
    case MEETING_ERR_AUDIO_TOO_LARGE:
      return 'workbench.meeting.detail.statebar.error.audioTooLarge'
    case MEETING_ERR_SUMMARY_FAILED:
      return 'workbench.meeting.detail.statebar.error.summaryFailed'
    case MEETING_ERR_LOCAL_FILE_UNREADABLE:
      return 'workbench.meeting.detail.statebar.error.localFileUnreadable'
    case MEETING_ERR_UPLOAD_INTERRUPTED:
      return 'workbench.meeting.detail.statebar.error.uploadInterrupted'
    default:
      return undefined
  }
}

/** 毫秒 → HH:MM:SS（向下取整到整秒，负数按 0）。与后端 FormatTimestamp 同口径。 */
export function formatMeetingTimestamp(ms: number): string {
  const safe = Math.max(0, Math.floor((Number.isFinite(ms) ? ms : 0) / 1000))
  const hours = Math.floor(safe / 3600)
  const minutes = Math.floor((safe % 3600) / 60)
  const seconds = safe % 60
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(hours)}:${pad(minutes)}:${pad(seconds)}`
}

export interface MeetingSliceRange {
  /** 失败片号，从 0 起（与 slice_state.failed 一致） */
  index: number
  startMs: number
  /** 片尾（含 1 秒重叠），与后端实际送去转写的音频范围一致 */
  endMs: number
  /** 已格式化的 `HH:MM:SS–HH:MM:SS`，直接拼进文案 */
  label: string
}

/**
 * 单个片号的区间。
 *
 * `durationMs` 给了就夹住片尾：最后一片按「起点 + 片长 + 重叠」算会超出录音
 * 实际时长，橙色占位行与状态条就会报出一个不存在的区间（最多多出 20 分钟）。
 * 起点已经越过录音结尾时没有可展示的内容，夹到与起点相同即可。
 */
export function meetingSliceRange(index: number, durationMs = 0): MeetingSliceRange {
  const startMs = index * MEETING_SLICE_LENGTH_MS
  const plannedEnd = startMs + MEETING_SLICE_LENGTH_MS + MEETING_SLICE_OVERLAP_MS
  const endMs =
    Number.isFinite(durationMs) && durationMs > 0 ? Math.min(plannedEnd, Math.max(startMs, durationMs)) : plannedEnd
  return {
    index,
    startMs,
    endMs,
    label: `${formatMeetingTimestamp(startMs)}–${formatMeetingTimestamp(endMs)}`,
  }
}

/**
 * 把 slice_state 里的失败片号换成可展示的区间，非法片号直接丢弃。
 * `durationMs` 同 {@link meetingSliceRange}：只用它夹最后一片。
 */
export function meetingSliceRanges(
  state?: MeetingSliceState | null,
  durationMs = 0,
): MeetingSliceRange[] {
  return (state?.failed ?? [])
    .filter((index) => Number.isInteger(index) && index >= 0)
    .map((index) => meetingSliceRange(index, durationMs))
}
