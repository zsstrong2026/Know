/**
 * 显式双链运行时接线：把纯逻辑运行时（link-runtime）接到真实 API / router / i18n 上。
 */
import i18n from '@/i18n'
import router from '@/router'
import { resolveWorkbenchLinks } from '@/api/workbench'
import { createLinkRuntime, type LinkRuntime } from './link-runtime'

export type { LinkRuntime, LinkRuntimeConfig, LinkResolver } from './link-runtime'

export function createWorkbenchLinkRuntime(options: {
  enabled?: boolean
  onOpen?: (targetId: string, anchorId?: string) => void
} = {}): LinkRuntime {
  return createLinkRuntime({
    enabled: options.enabled,
    resolver: resolveWorkbenchLinks,
    navigate: (targetId, anchorId) => {
      if (options.onOpen) {
        options.onOpen(targetId, anchorId)
        return
      }
      router
        .push({
          name: 'workbenchItem',
          params: { itemId: targetId },
          query: anchorId ? { anchor: anchorId } : undefined,
        })
        .catch(() => undefined)
    },
    anchorMissingSuffix: () => i18n.global.t('workbench.backlinks.anchorMissing'),
  })
}
