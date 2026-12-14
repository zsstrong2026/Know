/**
 * 编辑器运行时预热（悬停 / 路由切换前调用）。
 *
 * 从点击事项到画布出现，耗时几乎都在两段：vendored BlockSuite 的模块图（数 MB）
 * 与内容快照请求。两者都与「用户的打开意图」绑定，可以在悬停或进入路由前先发起，
 * 真正 mount 时直接复用，不再串行等待。
 *
 * 本模块刻意不静态引用任何 @blocksuite/*：导航与列表页会 import 它，
 * 若经由 use-editor-session 间接带入编辑器依赖，列表页就要先背数 MB 的包。
 */
import { getWorkbenchContent } from '@/api/workbench'
import type { WorkbenchItemContent } from '@/types/workbench'

let editorModulePromise: Promise<typeof import('./blocksuite')> | null = null

/** 只加载一次编辑器模块；失败清空缓存，下次仍能重试。 */
export function preloadEditorRuntime(): Promise<typeof import('./blocksuite')> {
  if (!editorModulePromise) {
    editorModulePromise = import('./blocksuite').catch((error: unknown) => {
      editorModulePromise = null
      throw error
    })
  }
  return editorModulePromise
}

/** 预取内容的有效期：过旧可能拿到其他标签页更新前的快照，过期后重新请求。 */
const CONTENT_PREFETCH_TTL = 20_000
const contentPrefetches = new Map<
  string,
  { at: number; result: Promise<WorkbenchItemContent | null> }
>()

/**
 * 预热条目：编辑器模块 + 内容快照并行发起。
 *
 * 内容预取失败时不抛错、结果落为 null，挂载时按正常路径重新请求，不影响可用性。
 */
export function preloadWorkbenchItem(itemId: string): void {
  if (!itemId) return
  void preloadEditorRuntime().catch(() => {})
  if (contentPrefetches.has(itemId)) return
  // 悬停浏览可能经过很多条目：只保留最近 5 份，避免缓存无限增长
  if (contentPrefetches.size >= 5) {
    const oldest = contentPrefetches.keys().next().value
    if (oldest) contentPrefetches.delete(oldest)
  }
  contentPrefetches.set(itemId, {
    at: Date.now(),
    result: getWorkbenchContent(itemId).then(
      (content) => content,
      () => null,
    ),
  })
}

/**
 * 取内容快照：允许时消费一次预取，没有 / 过期 / 预取失败都回落到正常请求。
 *
 * 预取只用于「首次挂载」；冲突重载等场景必须拿服务端最新版本，调用方传 false。
 */
export async function resolveWorkbenchContent(
  itemId: string,
  consumePrefetch = false,
): Promise<WorkbenchItemContent> {
  if (consumePrefetch) {
    const entry = contentPrefetches.get(itemId)
    if (entry) {
      contentPrefetches.delete(itemId)
      if (Date.now() - entry.at <= CONTENT_PREFETCH_TTL) {
        const prefetched = await entry.result
        if (prefetched) return prefetched
      }
    }
  }
  return getWorkbenchContent(itemId)
}
