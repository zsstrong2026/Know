<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import { listCompilePublishedAssets, queryCompileAsset } from '@/api/compile'
import type { CompileAsset, CompilePublishedAssetInfo } from '@/api/compile/types'
import { assetKindLabel, formatShortTime } from '../utils'

const props = defineProps<{ visible: boolean }>()
const emit = defineEmits<{ (e: 'close'): void }>()

const router = useRouter()
const loading = ref(false)
const items = ref<CompilePublishedAssetInfo[]>([])
const keyword = ref('')
const kindFilter = ref('')
const expandedId = ref('')
const queryingId = ref('')
const previews = ref<Record<string, string>>({})

const filtered = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  return items.value.filter((item) => {
    const asset = item.asset
    if (!asset || asset.status !== 'published') return false
    if (kindFilter.value && asset.kind !== kindFilter.value) return false
    if (!kw) return true
    return (
      asset.name.toLowerCase().includes(kw) ||
      (item.space_name || '').toLowerCase().includes(kw) ||
      asset.kind.toLowerCase().includes(kw)
    )
  })
})

const load = async () => {
  loading.value = true
  try {
    const resp = await listCompilePublishedAssets()
    items.value = resp.assets || []
  } catch (e: any) {
    MessagePlugin.error(e?.message || '加载已发布编译资产失败')
  } finally {
    loading.value = false
  }
}

watch(
  () => props.visible,
  (visible) => {
    if (visible) {
      expandedId.value = ''
      previews.value = {}
      load()
    }
  },
)

const togglePreview = async (asset: CompileAsset) => {
  if (expandedId.value === asset.id) {
    expandedId.value = ''
    return
  }
  expandedId.value = asset.id
  if (previews.value[asset.id]) return
  queryingId.value = asset.id
  try {
    const resp = await queryCompileAsset(asset.id, { limit: 3, include_schema: true })
    previews.value = { ...previews.value, [asset.id]: JSON.stringify(resp, null, 2) }
  } catch (e: any) {
    previews.value = { ...previews.value, [asset.id]: `查询失败：${e?.message || '请稍后重试'}` }
  } finally {
    queryingId.value = ''
  }
}

const copySnippet = async (asset: CompileAsset) => {
  const snippet = `POST /api/v1/compile/assets/${asset.id}/query\n{"include_schema": true, "limit": 20}`
  try {
    await navigator.clipboard.writeText(snippet)
    MessagePlugin.success(`已复制查询调用说明（${asset.name}）`)
  } catch {
    MessagePlugin.info(snippet)
  }
}

const openSpace = (asset: CompileAsset) => {
  emit('close')
  router.push(`/platform/compile/${asset.space_id}`)
}
</script>

<template>
  <div class="drawer-mask" :class="{ 'is-on': props.visible }" @click.self="emit('close')">
    <aside class="drawer drawer--wide" role="dialog" aria-modal="true" aria-label="引用编译知识">
      <div class="drawer__head">
        <div class="drawer__head-row">
          <div style="min-width: 0">
            <div class="eyebrow"><i class="pulse"></i>Reference · 引用编译知识</div>
            <h3>引用编译知识</h3>
            <p class="drawer__sub">选择已发布的编译资产，查看摘要与查询调用说明，或跳转到对应编译空间。</p>
          </div>
          <div class="drawer__acts">
            <button class="drawer__close" type="button" aria-label="关闭" @click="emit('close')">✕</button>
          </div>
        </div>
      </div>
      <div class="drawer__body">
        <div class="ref-filters">
          <input v-model="keyword" class="field" placeholder="搜索资产名称 / 空间" />
          <select v-model="kindFilter" class="field" aria-label="按类型筛选">
            <option value="">全部类型</option>
            <option value="ontology">本体实例</option>
            <option value="knowledge_graph">知识图谱</option>
            <option value="ontology_schema">本体 Schema</option>
          </select>
          <span class="dsec__meta" style="margin-left: auto">{{ filtered.length }} 项已发布资产</span>
        </div>
        <div v-if="loading" class="rp-muted" style="padding: 20px; text-align: center">加载中…</div>
        <div v-else class="ref-list">
          <div v-for="item in filtered" :key="item.asset.id" class="ref-card">
            <div class="ref-card__top">
              <span class="ref-card__name">{{ item.asset.name }}</span>
              <span class="pill pill--run"><i></i>v{{ item.asset.current_version }} · 已发布</span>
              <span class="pill pill--blue"><i></i>{{ assetKindLabel(item.asset.kind) }}</span>
            </div>
            <div class="ref-card__meta">
              {{ item.space_name || '编译空间' }} · 更新于 {{ formatShortTime(item.asset.updated_at) }}
            </div>
            <div class="ref-card__acts">
              <button class="btn btn--sm" type="button" @click="togglePreview(item.asset)">
                {{ expandedId === item.asset.id ? '收起摘要' : '预览摘要' }}
              </button>
              <button class="btn btn--sm" type="button" @click="copySnippet(item.asset)">复制查询说明</button>
              <button class="btn btn--sm btn--moss" type="button" @click="openSpace(item.asset)">打开编译空间</button>
            </div>
            <template v-if="expandedId === item.asset.id">
              <div v-if="queryingId === item.asset.id" class="rp-muted">查询中…</div>
              <pre v-else class="ref-preview">{{ previews[item.asset.id] }}</pre>
            </template>
          </div>
          <div v-if="filtered.length === 0" class="empty-inline">没有符合筛选条件的已发布资产</div>
        </div>
      </div>
    </aside>
  </div>
</template>
