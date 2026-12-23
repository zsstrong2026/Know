<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import { listCompilePublishedAssets, queryCompileAsset } from '@/api/compile'
import type { CompileAsset, CompilePublishedAssetInfo } from '@/api/compile/types'

const props = defineProps<{ visible: boolean }>()
const emit = defineEmits<{ (e: 'close'): void }>()

const router = useRouter()
const loading = ref(false)
const items = ref<CompilePublishedAssetInfo[]>([])
const keyword = ref('')
const kindFilter = ref('')
const expandedId = ref('')
const queryingId = ref('')
const previews = ref<Record<string, Record<string, unknown>>>({})

const kindLabel = (kind: string) => {
  if (kind === 'knowledge_graph') return '知识图谱'
  if (kind === 'ontology') return '本体实例'
  if (kind === 'ontology_schema') return '本体 Schema'
  return kind
}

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
    previews.value = { ...previews.value, [asset.id]: resp }
  } catch (e: any) {
    MessagePlugin.error(e?.message || '查询资产快照失败')
    previews.value = { ...previews.value, [asset.id]: { error: e?.message || '查询失败' } }
  } finally {
    queryingId.value = ''
  }
}

const copySnippet = async (asset: CompileAsset) => {
  const snippet = `POST /api/v1/compile/assets/${asset.id}/query\n{"include_schema": true, "limit": 20}`
  try {
    await navigator.clipboard.writeText(snippet)
    MessagePlugin.success('已复制查询调用说明')
  } catch {
    MessagePlugin.info(snippet)
  }
}

const openSpace = (asset: CompileAsset) => {
  emit('close')
  router.push(`/platform/compile/${asset.space_id}`)
}

const close = () => emit('close')
</script>

<template>
  <div v-if="props.visible" class="ref-mask" @click.self="close">
    <div class="ref-panel">
      <div class="ref-head">
        <div>
          <div class="ref-title">引用编译知识</div>
          <div class="ref-sub">选择已发布的编译资产，查看摘要与查询调用说明，或跳转到对应编译空间。</div>
        </div>
        <div class="ref-actions">
          <button class="btn small" :disabled="loading" @click="load">刷新</button>
          <button class="btn small" @click="close">关闭</button>
        </div>
      </div>

      <div class="ref-filters">
        <input v-model="keyword" class="input" placeholder="搜索资产名称 / 空间" />
        <select v-model="kindFilter" class="input select">
          <option value="">全部类型</option>
          <option value="ontology">本体实例</option>
          <option value="knowledge_graph">知识图谱</option>
        </select>
      </div>

      <div v-if="loading" class="placeholder">加载中…</div>
      <div v-else-if="filtered.length === 0" class="placeholder">暂无已发布的编译资产</div>
      <div v-else class="ref-list">
        <div v-for="item in filtered" :key="item.asset.id" class="ref-card">
          <div class="ref-card-head">
            <div class="ref-name">{{ item.asset.name }}</div>
            <span class="badge">{{ kindLabel(item.asset.kind) }}</span>
            <span class="badge version">v{{ item.asset.current_version }}</span>
            <span class="ref-space">{{ item.space_name || item.asset.space_id }}</span>
          </div>
          <div v-if="item.asset.description" class="ref-desc">{{ item.asset.description }}</div>
          <div class="ref-card-actions">
            <button class="btn small primary" @click="togglePreview(item.asset)">
              {{ expandedId === item.asset.id ? '收起摘要' : '查看摘要' }}
            </button>
            <button class="btn small" @click="copySnippet(item.asset)">复制调用说明</button>
            <button class="btn small" @click="openSpace(item.asset)">打开编译空间</button>
          </div>
          <div v-if="expandedId === item.asset.id" class="ref-preview">
            <div v-if="queryingId === item.asset.id" class="placeholder">查询中…</div>
            <template v-else-if="previews[item.asset.id]">
              <pre class="preview-json">{{ JSON.stringify(previews[item.asset.id], null, 2) }}</pre>
            </template>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.ref-mask {
  position: fixed;
  inset: 0;
  background: rgba(17, 24, 39, 0.35);
  display: flex;
  justify-content: center;
  align-items: flex-start;
  padding: 56px 24px;
  z-index: 1300;
  overflow-y: auto;
}
.ref-panel {
  width: 680px;
  max-width: 100%;
  background: #fff;
  border-radius: 12px;
  padding: 18px 20px;
  box-shadow: 0 18px 48px rgba(15, 23, 42, 0.18);
  color: #1f2937;
}
.ref-head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 12px;
  margin-bottom: 12px;
}
.ref-title {
  font-size: 16px;
  font-weight: 600;
}
.ref-sub {
  margin-top: 3px;
  font-size: 12px;
  color: #6b7280;
}
.ref-actions {
  display: flex;
  gap: 6px;
  flex-shrink: 0;
}
.ref-filters {
  display: flex;
  gap: 8px;
  margin-bottom: 10px;
}
.input {
  height: 30px;
  padding: 0 8px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  font-size: 12px;
  outline: none;
  flex: 1;
  min-width: 0;
  background: #fff;
}
.input.select {
  flex: 0 0 auto;
  min-width: 120px;
}
.placeholder {
  padding: 20px;
  text-align: center;
  color: #9ca3af;
  font-size: 13px;
}
.ref-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-height: 60vh;
  overflow-y: auto;
}
.ref-card {
  border: 1px solid #e5e7eb;
  border-radius: 8px;
  padding: 10px 12px;
}
.ref-card-head {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.ref-name {
  font-size: 13px;
  font-weight: 600;
}
.ref-space {
  margin-left: auto;
  font-size: 11px;
  color: #9ca3af;
}
.badge {
  padding: 2px 7px;
  border-radius: 999px;
  font-size: 10px;
  background: #eff6ff;
  color: #2563eb;
}
.badge.version {
  background: #ecfdf5;
  color: #047857;
}
.ref-desc {
  margin-top: 4px;
  font-size: 12px;
  color: #6b7280;
}
.ref-card-actions {
  display: flex;
  gap: 6px;
  margin-top: 8px;
  flex-wrap: wrap;
}
.ref-preview {
  margin-top: 8px;
  border-top: 1px dashed #e5e7eb;
  padding-top: 8px;
}
.preview-json {
  margin: 0;
  max-height: 220px;
  overflow: auto;
  font-size: 11px;
  line-height: 1.5;
  background: #f9fafb;
  border-radius: 6px;
  padding: 8px;
  white-space: pre-wrap;
  word-break: break-all;
}
.btn {
  height: 26px;
  padding: 0 8px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  background: #fff;
  cursor: pointer;
  font-size: 11px;
  white-space: nowrap;
}
.btn.primary {
  background: #2563eb;
  border-color: #2563eb;
  color: #fff;
}
.btn:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}
</style>
