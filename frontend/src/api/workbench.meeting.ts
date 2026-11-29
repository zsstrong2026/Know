/**
 * 会议录音的纯函数：路径拼接与状态标签。
 *
 * 单独成文件的原因与 `workbench/error-code.ts` 相同：`api/workbench.ts` 静态依赖
 * axios 与 i18n（i18n 顶层读 localStorage/window），在 `tsx --test` 里加载不起来。
 * `api/workbench.ts` 再把这里导出一次，业务侧仍然只从 `@/api/workbench` 导入。
 */

import type { MeetingStatus } from '@/types/workbench'

const BASE = '/api/v1/workbench'

/** 集合路径或单条路径；id 里有需要转义的字符时照样能拼出合法 URL。 */
export function meetingRecordingPath(id?: string): string {
  return id ? `${BASE}/meeting-recordings/${encodeURIComponent(id)}` : `${BASE}/meeting-recordings`
}

/**
 * 音频字节的地址。
 *
 * 只拼路径、不拼 token：这个端点是按属主鉴权的（Bearer），而 `<audio src>`
 * 发不出 Authorization 头，所以调用方必须用 axios 以 blob 拉取（见
 * api/workbench.ts 的 fetchMeetingAudio）再 createObjectURL —— 与 SOP
 * 产物预览（artifactFileURL）是同一条约定。组件里不要手写这段 URL。
 */
export function meetingAudioUrl(id: string): string {
  return `${meetingRecordingPath(id)}/audio`
}

/**
 * 状态 → i18n 键。
 *
 * 写全量字面量而不是拼模板串：i18n 审计只认完整的字面量键，拼接出来的
 * `workbench.meeting.status.` 前缀一旦不被引用，重新生成语言包时会被整组剪掉。
 * partial 是终态而非错误，与后端建模一致。
 */
const STATUS_KEYS: Record<MeetingStatus, string> = {
  draft: 'workbench.meeting.status.draft',
  uploading: 'workbench.meeting.status.uploading',
  queued: 'workbench.meeting.status.queued',
  preprocessing: 'workbench.meeting.status.preprocessing',
  transcribing: 'workbench.meeting.status.transcribing',
  summarizing: 'workbench.meeting.status.summarizing',
  ready: 'workbench.meeting.status.ready',
  partial: 'workbench.meeting.status.partial',
  failed: 'workbench.meeting.status.failed',
  cancelled: 'workbench.meeting.status.cancelled',
}

/** 状态对应的稳定 i18n 键；测试与排查时用它，而不是拿标签文案反查。 */
export function meetingStatusKey(status: MeetingStatus): string {
  return STATUS_KEYS[status]
}

/**
 * 状态 → 本地化标签。
 *
 * translate 由调用方传入（组件里的 vue-i18n `t`）：本文件必须能在没有 i18n
 * 初始化的 `tsx --test` 下加载，所以不引 i18n。未知状态退回原始值而不是空串，
 * 后端加了新状态时界面至少不会「什么都不显示」。
 */
export function meetingStatusLabel(
  status: MeetingStatus,
  translate: (key: string) => string,
): string {
  const key = STATUS_KEYS[status]
  return key ? translate(key) : status
}
