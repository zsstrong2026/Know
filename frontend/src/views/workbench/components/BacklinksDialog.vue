<template>
  <!-- 反向链接：显式链接（[[）与自动提及分组展示 -->
  <t-dialog
    :visible="visible"
    :header="t('workbench.backlinks.title')"
    width="560px"
    :confirm-btn="t('workbench.backlinks.done')"
    :cancel-btn="null"
    @confirm="close"
    @close="close"
  >
    <div class="wbl">
      <p class="wbl-hint">{{ t('workbench.backlinks.hint') }}</p>

      <div v-if="loading" class="wbl-empty">{{ t('workbench.tags.loading') }}</div>
      <div v-else-if="!groups.links.length && !groups.mentions.length" class="wbl-empty">
        {{ t('workbench.backlinks.empty') }}
      </div>
      <template v-else>
        <section class="wbl-group">
          <div class="wbl-group-title">
            {{ t('workbench.backlinks.linksGroup') }} ({{ groups.links.length }})
          </div>
          <div v-if="!groups.links.length" class="wbl-empty">
            {{ t('workbench.backlinks.linksEmpty') }}
          </div>
          <div v-else class="wbl-list">
            <button
              v-for="link in groups.links"
              :key="`l-${link.id}-${link.source_block_id ?? ''}-${link.anchor_id ?? ''}`"
              type="button"
              class="wbl-row wbl-row-link"
              @click="open(link.id)"
            >
              <t-icon name="file" size="14px" />
              <div class="wbl-main">
                <span class="wbl-title">{{ link.title || t('workbench.item.untitled') }}</span>
                <span v-if="link.context_snippet" class="wbl-context" :title="link.context_snippet">
                  {{ link.context_snippet }}
                </span>
              </div>
              <span class="wbl-time">{{ formatTime(link.updated_at) }}</span>
              <t-icon name="chevron-right" size="13px" class="wbl-go" />
            </button>
          </div>
        </section>

        <section class="wbl-group">
          <div class="wbl-group-title">
            {{ t('workbench.backlinks.mentionsGroup') }} ({{ groups.mentions.length }})
          </div>
          <div v-if="!groups.mentions.length" class="wbl-empty">
            {{ t('workbench.backlinks.mentionsEmpty') }}
          </div>
          <div v-else class="wbl-list">
            <button
              v-for="link in groups.mentions"
              :key="`m-${link.id}`"
              type="button"
              class="wbl-row"
              @click="open(link.id)"
            >
              <t-icon :name="link.kind === 'database' ? 'view-list' : 'file'" size="14px" />
              <span class="wbl-title">{{ link.title || t('workbench.item.untitled') }}</span>
              <span class="wbl-time">{{ formatTime(link.updated_at) }}</span>
              <t-icon name="chevron-right" size="13px" class="wbl-go" />
            </button>
          </div>
        </section>
      </template>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
/**
 * 反向链接对话框。
 *
 * 两组口径：
 *   - 链接：用户在 page 正文用 [[ 显式创建的引用，带来源块上下文摘要；
 *   - 提及：正文里出现本条目标题（自动匹配，单字标题不参与）。
 * 两组由服务端去重：已被显式链接覆盖的目标不会在提及组重复出现。
 */
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'

import { getWorkbenchBacklinks } from '@/api/workbench'
import type { WorkbenchBacklink } from '@/types/workbench'
import { splitBacklinks } from './backlinks'

const props = defineProps<{
  visible: boolean
  itemId: string
}>()

const emit = defineEmits<{
  'update:visible': [value: boolean]
}>()

const { t } = useI18n()
const router = useRouter()
const links = ref<WorkbenchBacklink[]>([])
const loading = ref(false)
const groups = computed(() => splitBacklinks(links.value))

watch(
  () => props.visible,
  (visible) => {
    if (!visible) return
    void load()
  },
  { immediate: true },
)

async function load() {
  loading.value = true
  try {
    links.value = await getWorkbenchBacklinks(props.itemId)
  } catch {
    MessagePlugin.error(t('workbench.backlinks.failed'))
    links.value = []
  } finally {
    loading.value = false
  }
}

function open(itemId: string) {
  close()
  void router.push({ name: 'workbenchItem', params: { itemId } })
}

function formatTime(value: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleString(undefined, { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })
}

function close() {
  emit('update:visible', false)
}
</script>

<style scoped lang="less">
.wbl {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
}

.wbl-hint {
  margin: 0;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.wbl-empty {
  padding: var(--app-space-2) 0;
  text-align: center;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.wbl-group {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.wbl-group-title {
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-text-color-secondary);
}

.wbl-list {
  display: flex;
  flex-direction: column;
  gap: 2px;
  max-height: 240px;
  overflow-y: auto;
}

.wbl-row {
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 34px;
  padding: 4px var(--app-space-2);
  border: none;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--td-text-color-primary);
  cursor: pointer;
  text-align: left;

  &:hover {
    background: var(--td-bg-color-container-hover);
  }
}

.wbl-row-link {
  align-items: flex-start;
}

.wbl-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.wbl-title {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: var(--app-text-xs);
}

.wbl-context {
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  font-size: 11px;
  line-height: 1.4;
  color: var(--td-text-color-placeholder);
  word-break: break-all;
}

.wbl-time {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
  white-space: nowrap;
}

.wbl-go {
  color: var(--td-text-color-placeholder);
}
</style>
