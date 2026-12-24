import { ref } from 'vue'
import { listCompilePublishedAssets } from '@/api/compile'
import type { CompilePublishedAssetInfo } from '@/api/compile/types'

// 模块级缓存：工作台 / 会议室 / SOP 共用同一份已发布资产目录，避免重复拉取。
const catalog = ref<CompilePublishedAssetInfo[]>([])
const loaded = ref(false)
const loading = ref(false)
let pending: Promise<void> | null = null

export function useCompileAssetCatalog() {
  async function refresh() {
    loading.value = true
    try {
      const resp = await listCompilePublishedAssets()
      catalog.value = resp.assets || []
      loaded.value = true
    } finally {
      loading.value = false
    }
  }

  async function ensureLoaded() {
    if (loaded.value) return
    if (!pending) {
      pending = refresh().finally(() => {
        pending = null
      })
    }
    await pending
  }

  function assetOf(id: string) {
    return catalog.value.find((item) => item.asset?.id === id)?.asset ?? null
  }

  function labelOf(id: string) {
    return assetOf(id)?.name || id
  }

  return { catalog, loaded, loading, refresh, ensureLoaded, assetOf, labelOf }
}
