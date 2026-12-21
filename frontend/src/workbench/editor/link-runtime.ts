/**
 * 显式双链运行时（纯逻辑，不依赖 Vue / router / i18n / 请求层）：
 * 维护解析缓存、驱动节点展示，依赖以回调注入，便于 node 单测。
 */
import type { ResolveWorkbenchLinksResult, WorkbenchHeadingRef } from '@/types/workbench'
import {
  collectResolveRefs,
  createEmptyResolveState,
  fallbackReferenceLabel,
  mergeResolveResult,
  resolveReferenceLabel,
  type LinkResolveState,
  type ReferenceDisplayLabel,
  type WorkbenchReferenceInfo,
} from './links-format'

export type LinkResolver = (payload: {
  item_ids: string[]
  anchors: Array<{ item_id: string; anchor_id: string }>
  include_headings_for?: string[]
}) => Promise<ResolveWorkbenchLinksResult>

export interface LinkRuntimeConfig {
  hidePopup: boolean
  interactable: boolean
  resolveLabel: (reference: WorkbenchReferenceInfo | undefined) => ReferenceDisplayLabel | null
  onOpen: (reference: WorkbenchReferenceInfo | undefined, event?: MouseEvent) => boolean
  subscribeRefresh: (listener: () => void) => () => void
}

export interface LinkRuntime {
  config: LinkRuntimeConfig
  state(): LinkResolveState
  refresh(store: any): Promise<void>
  headingsFor(itemId: string): Promise<WorkbenchHeadingRef[]>
  dispose(): void
}

export interface LinkRuntimeOptions {
  enabled?: boolean
  resolver: LinkResolver
  /** 打开正常链接（已校验目标存在） */
  navigate?: (targetId: string, anchorId?: string) => void
  /** anchorMissing 时的展示后缀文案，例如「原定位已不存在」 */
  anchorMissingSuffix?: () => string
}

export function createLinkRuntime(options: LinkRuntimeOptions): LinkRuntime {
  const enabled = options.enabled !== false
  const { resolver } = options
  let state: LinkResolveState = createEmptyResolveState()
  const listeners = new Set<() => void>()
  let disposed = false

  const notify = () => {
    if (disposed) return
    for (const listener of [...listeners]) {
      try {
        listener()
      } catch {
        /* 单个订阅方异常不影响其他节点刷新 */
      }
    }
  }

  const labelFor = (reference: WorkbenchReferenceInfo | undefined): ReferenceDisplayLabel | null => {
    if (!reference?.pageId) return null
    if (!enabled || !state.items.has(reference.pageId)) {
      return { text: fallbackReferenceLabel(reference), deleted: false, anchorMissing: false }
    }
    const resolved = resolveReferenceLabel(reference, state)
    if (resolved.anchorMissing && options.anchorMissingSuffix) {
      return { ...resolved, text: `${resolved.text} · ${options.anchorMissingSuffix()}` }
    }
    return resolved
  }

  const config: LinkRuntimeConfig = {
    hidePopup: true,
    interactable: enabled,
    resolveLabel: labelFor,
    onOpen: (reference) => {
      if (!enabled || !reference?.pageId) return true
      const item = state.items.get(reference.pageId)
      if (item && !item.exists) return true // 目标已删除：不跳转
      const anchorId =
        reference.wbAnchorType === 'heading' ? (reference.wbAnchorId ?? '') : ''
      options.navigate?.(reference.pageId, anchorId || undefined)
      return true
    },
    subscribeRefresh: (listener) => {
      listeners.add(listener)
      return () => {
        listeners.delete(listener)
      }
    },
  }

  return {
    config,
    state: () => state,
    async refresh(store) {
      if (!enabled || disposed) return
      const { itemIds, anchors } = collectResolveRefs(store)
      if (itemIds.length === 0 && anchors.length === 0) {
        state = createEmptyResolveState()
        notify()
        return
      }
      try {
        const result = await resolver({ item_ids: itemIds, anchors })
        if (disposed) return
        state = mergeResolveResult(createEmptyResolveState(), result)
        notify()
      } catch {
        /* 解析失败保持兜底文案，不打断编辑 */
      }
    },
    async headingsFor(itemId) {
      if (!enabled || !itemId) return []
      try {
        const result = await resolver({
          item_ids: [itemId],
          anchors: [],
          include_headings_for: [itemId],
        })
        const item = result.items?.find((it) => it.id === itemId)
        return item?.headings ?? []
      } catch {
        return []
      }
    },
    dispose() {
      disposed = true
      listeners.clear()
    },
  }
}
