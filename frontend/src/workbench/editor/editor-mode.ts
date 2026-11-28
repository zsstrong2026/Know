/**
 * 条目 → 初始编辑器形态的唯一判定。
 *
 * 抽成不依赖 Vue / BlockSuite 的纯函数，是因为这条规则之前被写死在
 * use-editor-session 内部：它要 import Vue、i18n 与后端 API，测试根本进不来，
 * 于是「会议条目的 current_mode 为 null 时落到 edgeless」这个回归只能靠手点。
 *
 * 兜底口径必须看**原始 kind**，不能看 kindOf() 的产物：kindOf 把 meeting 归一到
 * canvas（两者共用画布会话挂载），若再拿它推形态，meeting 就会被判成 edgeless，
 * 与后端 DefaultModeForKind(meeting) = page 不一致 —— 用户在会议条目里会看到一块
 * 空白画布而不是文档。
 */
export type EditorMode = 'page' | 'edgeless'

export function defaultEditorMode(
  kind: string | null | undefined,
  currentMode: EditorMode | null | undefined,
): EditorMode {
  // 用户显式切过形态就以它为准：这是偏好，兜底不该覆盖。
  if (currentMode === 'page' || currentMode === 'edgeless') return currentMode
  // 与后端 DefaultModeForKind 一致：只有 canvas 默认无限画布，其余（含 meeting、
  // database、null）都是文档。
  return kind === 'canvas' ? 'edgeless' : 'page'
}
