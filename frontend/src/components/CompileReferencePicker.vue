<script setup lang="ts">
/**
 * 编译知识引用选择器：在消费现场（工作台 AI 侧栏 / 会议室内 / SOP 项目配置）多选已发布编译资产。
 * 只负责选择，不负责保存；确认后由宿主模块把资产 ID 落到各自请求或配置上。
 */
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import type { CompileAsset } from '@/api/compile/types'
import { useCompileAssetCatalog } from '@/composables/useCompileAssetCatalog'

const MAX_SELECT = 5

const props = defineProps<{
  visible: boolean
  modelValue: string[]
}>()
const emit = defineEmits<{
  (e: 'update:modelValue', ids: string[]): void
  (e: 'close'): void
}>()

const router = useRouter()
const { catalog, loading, refresh, ensureLoaded } = useCompileAssetCatalog()

const keyword = ref('')
const kindFilter = ref('')
const selected = ref<string[]>([])
const loadError = ref('')

const kindLabel = (kind: string) => {
  if (kind === 'knowledge_graph') return '知识图谱'
  if (kind === 'ontology') return '本体实例'
  if (kind === 'ontology_schema') return '本体 Schema'
  return kind
}

const filtered = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  return catalog.value.filter((item) => {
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

watch(
  () => props.visible,
  async (visible) => {
    if (!visible) return
    keyword.value = ''
    kindFilter.value = ''
    loadError.value = ''
    selected.value = [...props.modelValue]
    try {
      await ensureLoaded()
    } catch (e: any) {
      loadError.value = e?.message || '加载已发布编译资产失败'
    }
  },
)

function toggle(id: string) {
  const i = selected.value.indexOf(id)
  if (i >= 0) {
    selected.value.splice(i, 1)
    return
  }
  if (selected.value.length >= MAX_SELECT) {
    MessagePlugin.warning(`最多引用 ${MAX_SELECT} 个编译资产`)
    return
  }
  selected.value.push(id)
}

function openSpace(asset: CompileAsset) {
  emit('close')
  router.push(`/platform/compile/${asset.space_id}`)
}

function confirm() {
  emit('update:modelValue', [...selected.value])
  emit('close')
}

async function reload() {
  loadError.value = ''
  try {
    await refresh()
  } catch (e: any) {
    loadError.value = e?.message || '加载已发布编译资产失败'
  }
}
</script>

<template>
  <div v-if="props.visible" class="crp-mask" @click.self="emit('close')">
    <div class="crp-panel" role="dialog" aria-label="引用编译知识">
      <div class="crp-head">
        <div>
          <div class="crp-title">引用编译知识</div>
          <div class="crp-sub">选择已发布的编译资产（本体实例 / 知识图谱），确认后在当前场景生效。</div>
        </div>
        <div class="crp-head-actions">
          <button class="crp-btn small" type="button" :disabled="loading" @click="reload">刷新</button>
          <button class="crp-btn small" type="button" @click="emit('close')">关闭</button>
        </div>
      </div>

      <div class="crp-filters">
        <input v-model="keyword" class="crp-input" placeholder="搜索资产名称 / 空间" />
        <select v-model="kindFilter" class="crp-input crp-select">
          <option value="">全部类型</option>
          <option value="ontology">本体实例</option>
          <option value="knowledge_graph">知识图谱</option>
        </select>
      </div>

      <div v-if="loading && !catalog.length" class="crp-placeholder">加载中…</div>
      <div v-else-if="loadError" class="crp-placeholder is-error">{{ loadError }}</div>
      <div v-else-if="filtered.length === 0" class="crp-placeholder">暂无已发布的编译资产</div>
      <div v-else class="crp-list">
        <div
          v-for="item in filtered"
          :key="item.asset.id"
          class="crp-card"
          :class="{ 'is-selected': selected.includes(item.asset.id) }"
          role="checkbox"
          :aria-checked="selected.includes(item.asset.id)"
          tabindex="0"
          @click="toggle(item.asset.id)"
          @keydown.enter.prevent="toggle(item.asset.id)"
        >
          <div class="crp-card-head">
            <span class="crp-check" :class="{ on: selected.includes(item.asset.id) }">
              <t-icon v-if="selected.includes(item.asset.id)" name="check" size="12px" />
            </span>
            <div class="crp-name">{{ item.asset.name }}</div>
            <span class="crp-badge">{{ kindLabel(item.asset.kind) }}</span>
            <span class="crp-badge version">v{{ item.asset.current_version }}</span>
            <span class="crp-space">{{ item.space_name || item.asset.space_id }}</span>
          </div>
          <div v-if="item.asset.description" class="crp-desc">{{ item.asset.description }}</div>
          <div class="crp-card-foot">
            <button class="crp-link" type="button" @click.stop="openSpace(item.asset)">打开编译空间</button>
          </div>
        </div>
      </div>

      <div class="crp-foot">
        <span class="crp-count">已选 {{ selected.length }} / {{ MAX_SELECT }}</span>
        <span class="crp-spacer" />
        <button class="crp-btn" type="button" @click="emit('close')">取消</button>
        <button class="crp-btn primary" type="button" @click="confirm">确认引用</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.crp-mask {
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
.crp-panel {
  width: 680px;
  max-width: 100%;
  background: #fff;
  border-radius: 12px;
  padding: 18px 20px;
  box-shadow: 0 18px 48px rgba(15, 23, 42, 0.18);
  color: #1f2937;
}
.crp-head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 12px;
  margin-bottom: 12px;
}
.crp-title {
  font-size: 16px;
  font-weight: 600;
}
.crp-sub {
  margin-top: 3px;
  font-size: 12px;
  color: #6b7280;
}
.crp-head-actions {
  display: flex;
  gap: 6px;
  flex-shrink: 0;
}
.crp-filters {
  display: flex;
  gap: 8px;
  margin-bottom: 10px;
}
.crp-input {
  height: 30px;
  padding: 0 8px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  font-size: 12px;
  outline: none;
  flex: 1;
  min-width: 0;
  background: #fff;
  box-sizing: border-box;
}
.crp-select {
  flex: 0 0 auto;
  min-width: 120px;
}
.crp-placeholder {
  padding: 20px;
  text-align: center;
  color: #9ca3af;
  font-size: 13px;
}
.crp-placeholder.is-error {
  color: #dc2626;
}
.crp-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-height: 52vh;
  overflow-y: auto;
}
.crp-card {
  border: 1px solid #e5e7eb;
  border-radius: 8px;
  padding: 10px 12px;
  cursor: pointer;
  transition: border-color 0.15s, background 0.15s;
}
.crp-card:hover {
  border-color: #93c5fd;
}
.crp-card.is-selected {
  border-color: #2563eb;
  background: #eff6ff;
}
.crp-card-head {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.crp-check {
  width: 16px;
  height: 16px;
  border-radius: 4px;
  border: 1px solid #cbd5e1;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: #fff;
  flex-shrink: 0;
  background: #fff;
}
.crp-check.on {
  background: #2563eb;
  border-color: #2563eb;
}
.crp-name {
  font-size: 13px;
  font-weight: 600;
}
.crp-space {
  margin-left: auto;
  font-size: 11px;
  color: #9ca3af;
}
.crp-badge {
  padding: 2px 7px;
  border-radius: 999px;
  font-size: 10px;
  background: #eff6ff;
  color: #2563eb;
}
.crp-badge.version {
  background: #ecfdf5;
  color: #047857;
}
.crp-desc {
  margin: 4px 0 0 22px;
  font-size: 12px;
  color: #6b7280;
}
.crp-card-foot {
  margin: 4px 0 0 22px;
}
.crp-link {
  border: none;
  background: transparent;
  padding: 0;
  color: #2563eb;
  font-size: 11px;
  cursor: pointer;
}
.crp-foot {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 12px;
  padding-top: 10px;
  border-top: 1px solid #f3f4f6;
}
.crp-count {
  font-size: 12px;
  color: #6b7280;
}
.crp-spacer {
  flex: 1;
}
.crp-btn {
  height: 28px;
  padding: 0 12px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  background: #fff;
  cursor: pointer;
  font-size: 12px;
  white-space: nowrap;
}
.crp-btn.small {
  height: 26px;
  padding: 0 8px;
  font-size: 11px;
}
.crp-btn.primary {
  background: #2563eb;
  border-color: #2563eb;
  color: #fff;
}
.crp-btn:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}
</style>
