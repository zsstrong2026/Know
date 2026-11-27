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
 * 状态 → 中文标签。partial 是终态而非错误，必须与后端建模一致。
 *
 * 注意：中文暂时硬编码，Task 16 会改成 i18n 键；这里先保证可运行，
 * 避免测试依赖 i18n 初始化。
 */
export function meetingStatusLabel(status: MeetingStatus): string {
  const map: Record<MeetingStatus, string> = {
    uploading: '上传中', queued: '排队中', preprocessing: '预处理中',
    transcribing: '转写中', summarizing: '生成纪要', ready: '已就绪',
    partial: '部分完成', failed: '失败', cancelled: '已取消',
  }
  return map[status]
}
