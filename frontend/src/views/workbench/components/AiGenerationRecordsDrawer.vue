<template>
  <!-- AI 生成记录：后台任务的回访入口，关闭弹窗后仍能看到进度与结果 -->
  <t-drawer
    :visible="visible"
    :header="t('workbench.templates.ai.recordsTitle')"
    size="480px"
    :footer="false"
    @close="close"
  >
    <div v-if="loading" class="rec-state"><t-loading :loading="true" size="small" /></div>
    <div v-else-if="error" class="rec-state">
      <p>{{ t('workbench.templates.ai.loadFailed') }}</p>
      <t-button size="small" variant="outline" @click="load">{{ t('workbench.templates.retry') }}</t-button>
    </div>
    <div v-else-if="tasks.length === 0" class="rec-state">
      <p>{{ t('workbench.templates.ai.recordsEmpty') }}</p>
    </div>
    <ul v-else class="rec-list">
      <li v-for="task in tasks" :key="task.id" class="rec-item">
        <div class="rec-main">
          <span class="rec-theme" :title="task.theme">{{ task.theme }}</span>
          <t-tag size="small" :theme="statusTheme(task.status)" variant="light">
            {{ t(`workbench.templates.ai.taskStatus.${task.status}`) }}
          </t-tag>
        </div>
        <div class="rec-meta">
          <span>{{ formatTime(task.created_at) }}</span>
          <span v-if="taskProgress(task)">{{ taskProgress(task) }}</span>
        </div>
        <div class="rec-actions">
          <t-button
            size="small"
            variant="text"
            theme="primary"
            :loading="savingId === task.id"
            :disabled="!isDone(task.status)"
            @click="saveAsDoc(task)"
          >
            {{ t('workbench.templates.ai.saveAsDoc') }}
          </t-button>
          <t-button size="small" variant="text" theme="danger" @click="remove(task)">
            {{ t('workbench.templates.manage.delete') }}
          </t-button>
        </div>
      </li>
    </ul>
  </t-drawer>
</template>

<script setup lang="ts">
/**
 * AI 生成记录抽屉。
 *
 * 任务转到后台后，用户仍需要看到进度并在需要时把结果取回墨匣。
 * 这里只做「看状态 + 另存为墨匣文档 + 删除记录」，不复刻方案助手的详情页。
 */
import { ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  deleteDocTask,
  listDocDocuments,
  listDocTasks,
  type DocGenerationTask,
  type DocTaskStatus,
} from '@/api/doc-assistant'
import { saveMarkdownAsWorkbenchDoc } from '@/workbench/insight-export'

const props = defineProps<{ visible: boolean }>()
const emit = defineEmits<{ 'update:visible': [value: boolean] }>()

const { t } = useI18n()
const router = useRouter()

const tasks = ref<DocGenerationTask[]>([])
const loading = ref(false)
const error = ref(false)
const savingId = ref('')

async function load() {
  loading.value = true
  error.value = false
  try {
    const res = await listDocTasks()
    tasks.value = res.data || []
  } catch {
    error.value = true
    tasks.value = []
  } finally {
    loading.value = false
  }
}

function isDone(status: DocTaskStatus): boolean {
  return status === 'success' || status === 'partial_success'
}

function statusTheme(status: DocTaskStatus) {
  if (status === 'success') return 'success'
  if (status === 'partial_success') return 'warning'
  if (status === 'failed' || status === 'cancelled') return 'danger'
  return 'default'
}

function taskProgress(task: DocGenerationTask): string {
  const chapters = task.progress?.chapters ?? []
  if (chapters.length === 0) return ''
  const done = chapters.filter((ch) => ch.status === 'done' || ch.status === 'skipped').length
  return `${done}/${chapters.length}`
}

/** 把生成结果另存为墨匣文档并跳转过去。 */
async function saveAsDoc(task: DocGenerationTask) {
  if (savingId.value) return
  savingId.value = task.id
  try {
    const res = await listDocDocuments(task.id)
    const doc = (res.data || [])[0]
    if (!doc) throw new Error('generated document missing')
    const markdown = doc.chapters
      .map((ch) => `## ${ch.title}\n\n${ch.content ?? ''}`.trim())
      .join('\n\n')
    const { itemId } = await saveMarkdownAsWorkbenchDoc({ title: task.theme, markdown })
    emit('update:visible', false)
    await router.push({ name: 'workbenchItem', params: { itemId } })
  } catch {
    MessagePlugin.error(t('workbench.templates.ai.saveFailed'))
  } finally {
    savingId.value = ''
  }
}

async function remove(task: DocGenerationTask) {
  try {
    await deleteDocTask(task.id)
    tasks.value = tasks.value.filter((item) => item.id !== task.id)
  } catch {
    MessagePlugin.error(t('workbench.templates.manage.deleteFailed'))
  }
}

function formatTime(value: string): string {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString()
}

function close() {
  emit('update:visible', false)
}

watch(
  () => props.visible,
  (open) => {
    if (open) void load()
  },
)
</script>

<style lang="less" scoped>
.rec-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--app-space-2);
  padding: var(--app-space-6) 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

.rec-list {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  margin: 0;
  padding: 0;
  list-style: none;
}

.rec-item {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-1);
  padding: var(--app-space-2);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
}

.rec-main {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-2);
}

.rec-theme {
  font-size: var(--app-text-sm);
  font-weight: 500;
  color: var(--td-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.rec-meta {
  display: flex;
  gap: var(--app-space-3);
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.rec-actions {
  display: flex;
  justify-content: flex-end;
  gap: var(--app-space-1);
}
</style>
