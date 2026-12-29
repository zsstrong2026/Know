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

// 类型筛选：与卡片徽标保持一致，仅列出可被引用的实例类资产
const KIND_OPTIONS = [
  { value: '', label: '全部' },
  { value: 'ontology', label: '本体实例' },
  { value: 'knowledge_graph', label: '知识图谱' },
]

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
    <div class="crp-panel" role="dialog" aria-modal="true" aria-label="引用编译知识">
      <header class="crp-head">
        <div class="crp-head-main">
          <div class="crp-eyebrow"><i class="crp-pulse"></i>Reference · 编译知识</div>
          <div class="crp-title">引用编译知识</div>
          <div class="crp-sub">选择已发布的编译资产（本体实例 / 知识图谱），确认后在当前场景生效。</div>
        </div>
        <button class="crp-close" type="button" aria-label="关闭" @click="emit('close')">
          <t-icon name="close" size="16px" />
        </button>
      </header>

      <div class="crp-toolbar">
        <label class="crp-search">
          <t-icon name="search" size="14px" />
          <input v-model="keyword" type="text" placeholder="搜索资产名称 / 空间" />
        </label>
        <div class="crp-seg" role="tablist" aria-label="资产类型">
          <button
            v-for="opt in KIND_OPTIONS"
            :key="opt.value"
            type="button"
            role="tab"
            :aria-selected="kindFilter === opt.value"
            :class="{ on: kindFilter === opt.value }"
            @click="kindFilter = opt.value"
          >
            {{ opt.label }}
          </button>
        </div>
        <button class="crp-refresh" type="button" title="刷新" aria-label="刷新" :disabled="loading" @click="reload">
          <t-icon name="refresh" size="14px" />
        </button>
      </div>

      <div class="crp-body">
        <div v-if="loading && !catalog.length" class="crp-placeholder">加载中…</div>
        <div v-else-if="loadError" class="crp-placeholder is-error">
          <span>{{ loadError }}</span>
          <button class="crp-btn small" type="button" @click="reload">重试</button>
        </div>
        <div v-else-if="filtered.length === 0" class="crp-placeholder">暂无符合条件的已发布编译资产</div>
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
            @keydown.space.prevent="toggle(item.asset.id)"
          >
            <div class="crp-card-head">
              <span class="crp-check" :class="{ on: selected.includes(item.asset.id) }">
                <t-icon v-if="selected.includes(item.asset.id)" name="check" size="12px" />
              </span>
              <div class="crp-name">{{ item.asset.name }}</div>
              <span class="crp-badge">{{ kindLabel(item.asset.kind) }}</span>
              <span class="crp-badge version">v{{ item.asset.current_version }}</span>
              <span class="crp-space" :title="item.space_name || item.asset.space_id">
                {{ item.space_name || item.asset.space_id }}
              </span>
            </div>
            <div v-if="item.asset.description" class="crp-desc">{{ item.asset.description }}</div>
            <div class="crp-card-foot">
              <button class="crp-link" type="button" @click.stop="openSpace(item.asset)">
                打开编译空间
                <t-icon name="chevron-right" size="12px" />
              </button>
            </div>
          </div>
        </div>
      </div>

      <footer class="crp-foot">
        <span class="crp-count">已选 <b>{{ selected.length }}</b> / {{ MAX_SELECT }}</span>
        <span class="crp-spacer" />
        <button class="crp-btn" type="button" @click="emit('close')">取消</button>
        <button class="crp-btn primary" type="button" @click="confirm">确认引用</button>
      </footer>
    </div>
  </div>
</template>

<style scoped>
/* 弹层居中显示，高度随内容自适应并在小屏内滚动 */
.crp-mask {
  position: fixed;
  inset: 0;
  z-index: var(--z-popover, 3000);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: var(--app-space-6, 24px);
  background: rgba(15, 23, 42, 0.45);
  backdrop-filter: blur(2px);
  animation: crp-fade var(--app-motion-fast) ease-out;
}
.crp-panel {
  display: flex;
  flex-direction: column;
  width: 720px;
  max-width: 100%;
  max-height: calc(100vh - 48px);
  overflow: hidden;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-xl, 12px);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-primary);
  box-shadow: var(--td-shadow-3);
  animation: crp-pop var(--app-motion-base) cubic-bezier(0.2, 0.8, 0.3, 1);
}
.crp-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--app-space-3, 12px);
  padding: var(--app-space-5, 20px) var(--app-space-6, 24px) var(--app-space-4, 16px);
  border-bottom: 1px solid var(--td-component-stroke);
}
.crp-head-main {
  min-width: 0;
}
.crp-eyebrow {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: var(--app-text-2xs, 10px);
  font-weight: 600;
  letter-spacing: 0.08em;
  color: var(--td-brand-color);
}
.crp-pulse {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
  box-shadow: 0 0 0 3px color-mix(in srgb, currentColor 18%, transparent);
}
.crp-title {
  margin-top: var(--app-space-1, 4px);
  font-size: var(--app-text-xl, 16px);
  font-weight: 600;
  color: var(--td-text-color-primary);
}
.crp-sub {
  margin-top: var(--app-space-1, 4px);
  font-size: var(--app-text-sm, 12px);
  line-height: 1.5;
  color: var(--td-text-color-secondary);
}
.crp-close {
  display: grid;
  place-items: center;
  flex-shrink: 0;
  width: 28px;
  height: 28px;
  border: none;
  border-radius: var(--app-radius-sm, 6px);
  background: transparent;
  color: var(--td-text-color-placeholder);
  cursor: pointer;
  transition: background var(--app-motion-fast), color var(--app-motion-fast);
}
.crp-close:hover {
  background: var(--td-bg-color-container-hover);
  color: var(--td-text-color-primary);
}
.crp-toolbar {
  display: flex;
  align-items: center;
  gap: var(--app-space-2, 8px);
  padding: var(--app-space-3, 12px) var(--app-space-6, 24px);
}
.crp-search {
  display: flex;
  align-items: center;
  gap: 6px;
  flex: 1;
  min-width: 0;
  height: 34px;
  padding: 0 10px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md, 8px);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-placeholder);
  transition: border-color var(--app-motion-fast), box-shadow var(--app-motion-fast);
}
.crp-search:focus-within {
  border-color: var(--td-brand-color);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--td-brand-color) 12%, transparent);
}
.crp-search input {
  flex: 1;
  min-width: 0;
  height: 100%;
  border: none;
  outline: none;
  background: transparent;
  font-size: var(--app-text-md, 13px);
  color: var(--td-text-color-primary);
}
.crp-search input::placeholder {
  color: var(--td-text-color-placeholder);
}
.crp-seg {
  display: inline-flex;
  flex-shrink: 0;
  gap: 2px;
  padding: 2px;
  border-radius: var(--app-radius-md, 8px);
  background: var(--td-bg-color-secondarycontainer);
}
.crp-seg button {
  height: 30px;
  padding: 0 10px;
  border: none;
  border-radius: var(--app-radius-sm, 6px);
  background: transparent;
  font-size: var(--app-text-sm, 12px);
  color: var(--td-text-color-secondary);
  white-space: nowrap;
  cursor: pointer;
  transition: background var(--app-motion-fast), color var(--app-motion-fast);
}
.crp-seg button:hover {
  color: var(--td-text-color-primary);
}
.crp-seg button.on {
  background: var(--td-bg-color-container);
  color: var(--td-text-color-primary);
  font-weight: 600;
  box-shadow: 0 1px 2px rgba(15, 23, 42, 0.08);
}
.crp-refresh {
  display: grid;
  place-items: center;
  flex-shrink: 0;
  width: 34px;
  height: 34px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md, 8px);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-secondary);
  cursor: pointer;
  transition: border-color var(--app-motion-fast), color var(--app-motion-fast);
}
.crp-refresh:hover:not(:disabled) {
  border-color: var(--td-brand-color);
  color: var(--td-brand-color);
}
.crp-refresh:disabled {
  opacity: 0.55;
  cursor: default;
}
.crp-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 0 var(--app-space-6, 24px) var(--app-space-2, 8px);
}
.crp-placeholder {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-2, 8px);
  min-height: 180px;
  padding: var(--app-space-5, 20px);
  text-align: center;
  font-size: var(--app-text-md, 13px);
  color: var(--td-text-color-placeholder);
}
.crp-placeholder.is-error {
  color: var(--td-error-color);
}
.crp-list {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2, 8px);
}
.crp-card {
  padding: var(--app-space-3, 12px);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg, 10px);
  background: var(--td-bg-color-container);
  cursor: pointer;
  transition: border-color var(--app-motion-fast), background var(--app-motion-fast),
    box-shadow var(--app-motion-fast);
}
.crp-card:hover {
  border-color: var(--td-brand-color-3);
  background: var(--td-bg-color-container-hover);
}
.crp-card.is-selected {
  border-color: var(--td-brand-color);
  background: color-mix(in srgb, var(--td-brand-color) 6%, var(--td-bg-color-container));
  box-shadow: 0 0 0 2px color-mix(in srgb, var(--td-brand-color) 12%, transparent);
}
.crp-card:focus-visible {
  outline: 2px solid var(--td-brand-color);
  outline-offset: 2px;
}
.crp-card-head {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-2, 8px);
}
.crp-check {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  width: 18px;
  height: 18px;
  border: 1.5px solid var(--td-component-border);
  border-radius: var(--app-radius-sm, 6px);
  background: var(--td-bg-color-container);
  color: var(--td-bg-color-container);
  transition: background var(--app-motion-fast), border-color var(--app-motion-fast);
}
.crp-check.on {
  border-color: var(--td-brand-color);
  background: var(--td-brand-color);
}
.crp-name {
  font-size: var(--app-text-base, 14px);
  font-weight: 600;
  color: var(--td-text-color-primary);
}
.crp-badge {
  padding: 2px 8px;
  border-radius: var(--app-radius-pill, 999px);
  font-size: var(--app-text-2xs, 10px);
  font-weight: 500;
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
  white-space: nowrap;
}
.crp-badge.version {
  background: color-mix(in srgb, var(--td-brand-color) 10%, var(--td-bg-color-container));
  color: var(--td-brand-color);
}
.crp-space {
  max-width: 40%;
  margin-left: auto;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: var(--app-text-xs, 11px);
  color: var(--td-text-color-placeholder);
}
.crp-desc {
  margin: 6px 0 0 26px;
  font-size: var(--app-text-sm, 12px);
  line-height: 1.5;
  color: var(--td-text-color-secondary);
}
.crp-card-foot {
  margin: 6px 0 0 26px;
}
.crp-link {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 0;
  border: none;
  background: transparent;
  font-size: var(--app-text-xs, 11px);
  color: var(--td-brand-color);
  cursor: pointer;
}
.crp-link:hover {
  text-decoration: underline;
}
.crp-foot {
  display: flex;
  align-items: center;
  gap: var(--app-space-2, 8px);
  padding: var(--app-space-3, 12px) var(--app-space-6, 24px);
  border-top: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
}
.crp-count {
  font-size: var(--app-text-sm, 12px);
  color: var(--td-text-color-secondary);
}
.crp-count b {
  color: var(--td-brand-color);
}
.crp-spacer {
  flex: 1;
}
.crp-btn {
  height: 32px;
  padding: 0 14px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md, 8px);
  background: var(--td-bg-color-container);
  font-size: var(--app-text-md, 13px);
  color: var(--td-text-color-primary);
  white-space: nowrap;
  cursor: pointer;
  transition: border-color var(--app-motion-fast), color var(--app-motion-fast),
    background var(--app-motion-fast);
}
.crp-btn:hover {
  border-color: var(--td-brand-color);
  color: var(--td-brand-color);
}
.crp-btn.small {
  height: 26px;
  padding: 0 10px;
  font-size: var(--app-text-xs, 11px);
}
.crp-btn.primary {
  border-color: var(--td-brand-color);
  background: var(--td-brand-color);
  color: #fff;
  font-weight: 500;
}
.crp-btn.primary:hover {
  border-color: var(--td-brand-color-hover);
  background: var(--td-brand-color-hover);
  color: #fff;
}
.crp-btn:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}
@keyframes crp-fade {
  from {
    opacity: 0;
  }
  to {
    opacity: 1;
  }
}
@keyframes crp-pop {
  from {
    opacity: 0;
    transform: translateY(8px) scale(0.98);
  }
  to {
    opacity: 1;
    transform: none;
  }
}
@media (prefers-reduced-motion: reduce) {
  .crp-mask,
  .crp-panel {
    animation: none;
  }
}
/* 窄屏：弹层贴底并铺满宽度，工具栏换行 */
@media (max-width: 640px) {
  .crp-mask {
    align-items: flex-end;
    padding: var(--app-space-3, 12px);
  }
  .crp-panel {
    max-height: calc(100vh - 24px);
  }
  .crp-head {
    padding: var(--app-space-4, 16px);
  }
  .crp-toolbar {
    flex-wrap: wrap;
    padding: var(--app-space-3, 12px) var(--app-space-4, 16px);
  }
  .crp-search {
    flex-basis: 100%;
  }
  .crp-seg {
    flex: 1;
    overflow-x: auto;
  }
  .crp-body {
    padding: 0 var(--app-space-4, 16px) var(--app-space-2, 8px);
  }
  .crp-foot {
    padding: var(--app-space-3, 12px) var(--app-space-4, 16px);
  }
}
</style>
