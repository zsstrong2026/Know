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

/** 单个片号的区间。 */
export function meetingSliceRange(index: number): MeetingSliceRange {
  const startMs = index * MEETING_SLICE_LENGTH_MS
  const endMs = startMs + MEETING_SLICE_LENGTH_MS + MEETING_SLICE_OVERLAP_MS
  return {
    index,
    startMs,
    endMs,
    label: `${formatMeetingTimestamp(startMs)}–${formatMeetingTimestamp(endMs)}`,
  }
}

/** 把 slice_state 里的失败片号换成可展示的区间，非法片号直接丢弃。 */
export function meetingSliceRanges(state?: MeetingSliceState | null): MeetingSliceRange[] {
  return (state?.failed ?? [])
    .filter((index) => Number.isInteger(index) && index >= 0)
    .map(meetingSliceRange)
}
