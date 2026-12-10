<template>
  <!-- AI 创作：选 AI 模板 → 填生成参数 → 弹窗内进度 → 完成后交回父组件落库为墨匣文档 -->
  <div class="ai-panel">
    <!-- 第一步：选择 AI 模板 -->
    <template v-if="step === 'pick'">
      <div v-if="loading" class="ai-state"><t-loading :loading="true" size="small" /></div>
      <div v-else-if="loadError" class="ai-state">
        <p>{{ t('workbench.templates.ai.loadFailed') }}</p>
        <t-button size="small" variant="outline" @click="loadTemplates">{{ t('workbench.templates.retry') }}</t-button>
      </div>
      <div v-else-if="cards.length === 0" class="ai-state">
        <p>{{ t('workbench.templates.ai.empty') }}</p>
        <p class="ai-state-hint">{{ t('workbench.templates.ai.emptyHint') }}</p>
      </div>
      <div v-else class="tpl-grid">
        <TemplateCard
          v-for="card in cards"
          :key="card.key"
          :card="card"
          @apply="pickTemplate(card)"
        />
      </div>
    </template>

    <!-- 第二步：生成参数 -->
    <template v-else-if="step === 'form' && selected">
      <div class="ai-form-head">
        <t-button size="small" variant="text" @click="step = 'pick'">
          <template #icon><t-icon name="chevron-left" /></template>
          {{ t('workbench.templates.ai.back') }}
        </t-button>
        <span class="ai-form-title">{{ selected.name }}</span>
        <t-tag v-if="selected.ai?.chapters_count" size="small" variant="outline">
          {{ t('workbench.templates.ai.chaptersCount', { count: selected.ai.chapters_count }) }}
        </t-tag>
      </div>
      <t-form label-align="top" :data="form" class="ai-form">
        <!-- 双列布局：把四项配置压到两行，弹窗不再出现滚动条 -->
        <div class="ai-form-grid">
          <t-form-item :label="t('workbench.templates.ai.knowledgeBases')" required-mark>
            <t-select
              v-model="form.kbIds"
              multiple
              filterable
              :loading="kbLoading"
              :placeholder="t('workbench.templates.ai.knowledgeBasesPlaceholder')"
            >
              <t-option v-for="kb in knowledgeBases" :key="kb.id" :value="kb.id" :label="kb.name" />
            </t-select>
          </t-form-item>
          <t-form-item :label="t('workbench.templates.ai.model')">
            <ModelSelector
              model-type="KnowledgeQA"
              :selected-model-id="form.modelId"
              :placeholder="t('workbench.templates.ai.modelPlaceholder')"
              @update:selectedModelId="form.modelId = $event"
            />
          </t-form-item>
          <t-form-item :label="t('workbench.templates.ai.theme')" required-mark>
            <t-textarea
              v-model="form.theme"
              :autosize="{ minRows: 3, maxRows: 5 }"
              :maxlength="2000"
              :placeholder="t('workbench.templates.ai.themePlaceholder')"
            />
          </t-form-item>
          <t-form-item :label="t('workbench.templates.ai.extraRequirement')">
            <t-textarea
              v-model="form.extraRequirement"
              :autosize="{ minRows: 3, maxRows: 5 }"
              :maxlength="2000"
              :placeholder="t('workbench.templates.ai.extraRequirementPlaceholder')"
            />
          </t-form-item>
        </div>
        <div class="ai-form-actions">
          <t-checkbox v-model="form.autoArchive">{{ t('workbench.templates.ai.autoArchive') }}</t-checkbox>
          <t-button theme="primary" :loading="submitting" :disabled="!canSubmit" @click="submit">
            {{ t('workbench.templates.ai.submit') }}
          </t-button>
        </div>
      </t-form>
    </template>

    <!-- 第三步：进度 -->
    <template v-else-if="step === 'progress'">
      <div class="ai-progress-head">
        <div class="ai-progress-title">{{ t('workbench.templates.ai.generating') }}</div>
        <div class="ai-progress-meta">
          {{ t('workbench.templates.ai.progress', { done: doneCount, total: chapterProgress.length }) }}
        </div>
      </div>
      <t-progress :percentage="percentage" :label="false" />
      <ul class="ai-chapter-list">
        <li v-for="ch in chapterProgress" :key="ch.no" :class="`is-${ch.status}`">
          <span class="ai-chapter-title">{{ ch.title || t('workbench.templates.ai.chapterFallback', { no: ch.no }) }}</span>
          <span class="ai-chapter-status">{{ t(`workbench.templates.ai.status.${ch.status}`) }}</span>
        </li>
      </ul>
      <div v-if="terminalFailed" class="ai-progress-error">
        <p>{{ errorMessage }}</p>
        <t-button size="small" theme="primary" @click="retry">{{ t('workbench.templates.ai.regenerateAll') }}</t-button>
      </div>
      <div v-else-if="step === 'progress'" class="ai-progress-hint">
        {{ t('workbench.templates.ai.backgroundHint') }}
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
/**
 * AI 创作面板。
 *
 * 只负责：拉 AI 模板 → 收集生成参数 → 发起任务并轮询 → 把生成结果以 Markdown
 * 交回父组件。Markdown → Y.Doc 的落库在父组件复用 saveMarkdownAsWorkbenchDoc。
 * 关闭面板不取消任务：任务转后台，可在模板页的「AI 生成记录」回看。
 */
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import ModelSelector from '@/components/ModelSelector.vue'
import TemplateCard from './TemplateCard.vue'
import { listWorkbenchTemplateItems } from '@/api/workbench'
import { listKnowledgeBases } from '@/api/knowledge-base'
import {
  createDocGenerationTask,
  getDocTask,
  listDocDocuments,
  type DocChapterProgress,
  type DocDocument,
  type DocTaskStatus,
} from '@/api/doc-assistant'
import { aiCards, type TemplateCardItem } from '@/workbench/templates/picker'

const emit = defineEmits<{
  /** 生成成功：父组件据此把 Markdown 落成墨匣文档 */
  done: [payload: { title: string; markdown: string }]
  cancel: []
}>()

const { t } = useI18n()

const step = ref<'pick' | 'form' | 'progress'>('pick')
const cards = ref<TemplateCardItem[]>([])
const loading = ref(true)
const loadError = ref(false)
const selected = ref<TemplateCardItem | null>(null)

const knowledgeBases = ref<{ id: string; name: string }[]>([])
const kbLoading = ref(false)

const form = reactive({
  kbIds: [] as string[],
  theme: '',
  modelId: '',
  extraRequirement: '',
  autoArchive: true,
})
const submitting = ref(false)

const taskId = ref('')
const taskStatus = ref<DocTaskStatus>('pending')
const chapterProgress = ref<DocChapterProgress[]>([])
let pollTimer: ReturnType<typeof setInterval> | null = null

const doneCount = computed(
  () => chapterProgress.value.filter((ch) => ch.status === 'done' || ch.status === 'skipped').length,
)
const percentage = computed(() =>
  chapterProgress.value.length === 0
    ? 0
    : Math.round((doneCount.value / chapterProgress.value.length) * 100),
)
const terminalFailed = computed(
  () => taskStatus.value === 'failed' || taskStatus.value === 'cancelled',
)
const errorMessage = computed(() =>
  taskStatus.value === 'cancelled'
    ? t('workbench.templates.ai.cancelled')
    : t('workbench.templates.ai.failed'),
)
const canSubmit = computed(() => form.kbIds.length > 0 && form.theme.trim() !== '' && !submitting.value)

async function loadTemplates() {
  loading.value = true
  loadError.value = false
  try {
    const items = await listWorkbenchTemplateItems({ type: 'ai' })
    cards.value = aiCards(items)
  } catch {
    loadError.value = true
    cards.value = []
  } finally {
    loading.value = false
  }
}

async function loadKnowledgeBases() {
  kbLoading.value = true
  try {
    const res: any = await listKnowledgeBases()
    knowledgeBases.value = (res?.data || []).map((kb: any) => ({
      id: String(kb.id),
      name: kb.name || '',
    }))
  } catch {
    // 知识库加载失败不阻塞模板选择，提交时会再次校验。
  } finally {
    kbLoading.value = false
  }
}

function pickTemplate(card: TemplateCardItem) {
  selected.value = card
  form.theme = ''
  form.extraRequirement = ''
  step.value = 'form'
}

async function submit() {
  if (!selected.value?.ai) return
  if (form.kbIds.length === 0) {
    MessagePlugin.warning(t('workbench.templates.ai.kbRequired'))
    return
  }
  if (!form.theme.trim()) {
    MessagePlugin.warning(t('workbench.templates.ai.themeRequired'))
    return
  }
  submitting.value = true
  try {
    const res = await createDocGenerationTask({
      template_id: selected.value.ai.id,
      kb_ids: form.kbIds,
      model_id: form.modelId || undefined,
      theme: form.theme.trim(),
      extra_requirement: form.extraRequirement.trim() || undefined,
      auto_archive: form.autoArchive,
    })
    const task = res.data
    taskId.value = task.id
    taskStatus.value = task.status
    chapterProgress.value = task.progress?.chapters ?? []
    step.value = 'progress'
    startPolling()
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('workbench.templates.ai.submitFailed'))
  } finally {
    submitting.value = false
  }
}

/** 轮询任务状态；终态时停止并处理结果。 */
function startPolling() {
  stopPolling()
  pollTimer = setInterval(async () => {
    if (!taskId.value) return
    try {
      const res = await getDocTask(taskId.value)
      const task = res.data
      taskStatus.value = task.status
      chapterProgress.value = task.progress?.chapters ?? []
      if (task.status === 'success' || task.status === 'partial_success') {
        stopPolling()
        await finish()
      } else if (task.status === 'failed' || task.status === 'cancelled') {
        stopPolling()
      }
    } catch {
      // 单次轮询失败不中断，下次继续。
    }
  }, 2000)
}

function stopPolling() {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

/** 拉取任务最新文档并拼成 Markdown 交回父组件。 */
async function finish() {
  try {
    const res = await listDocDocuments(taskId.value)
    const doc = (res.data || [])[0]
    if (!doc) throw new Error('generated document missing')
    emit('done', {
      title: form.theme.trim() || doc.chapters[0]?.title || t('workbench.templates.ai.defaultTitle'),
      markdown: buildMarkdown(doc),
    })
  } catch {
    taskStatus.value = 'failed'
  }
}

/** 章节 → Markdown：一级标题用主题，章节统一用二级标题。 */
function buildMarkdown(doc: DocDocument): string {
  return doc.chapters
    .map((ch) => `## ${ch.title}\n\n${ch.content ?? ''}`.trim())
    .join('\n\n')
}

function retry() {
  step.value = 'form'
  taskStatus.value = 'pending'
  chapterProgress.value = []
}

onMounted(async () => {
  await Promise.all([loadTemplates(), loadKnowledgeBases()])
})

onBeforeUnmount(stopPolling)
</script>

<style lang="less" scoped>
.ai-panel {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
}

.ai-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--app-space-2);
  padding: var(--app-space-6) 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
  text-align: center;

  p {
    margin: 0;
  }
}

.ai-state-hint {
  font-size: var(--app-text-2xs);
}

.tpl-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
  gap: var(--app-space-3);
}

.ai-form-head {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

.ai-form-title {
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.ai-form {
  width: 100%;
  /* 双列后限宽并居中，字段不被拉得过宽 */
  max-width: 760px;
  margin: 0 auto;

  /* 表单行距收紧一档：整块内容在常规可视区内可完整展示 */
  :deep(.t-form__item) {
    margin-bottom: var(--app-space-3);
  }
}

/* 两列网格：字段按「标签在上、控件在下」两两并排，纵向高度减半 */
.ai-form-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  column-gap: var(--app-space-4);
  align-items: start;
}

/* 窄屏回退为单列，避免控件被压得过窄 */
@media (max-width: 720px) {
  .ai-form-grid {
    grid-template-columns: 1fr;
  }
}

.ai-form-actions {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.ai-progress-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
}

.ai-progress-title {
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.ai-progress-meta {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.ai-chapter-list {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-1);
  max-height: 260px;
  overflow-y: auto;
  margin: 0;
  padding: 0;
  list-style: none;
}

.ai-chapter-list li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--app-space-1) var(--app-space-2);
  border-radius: var(--app-radius-xs);
  background: var(--td-bg-color-secondarycontainer);
  font-size: var(--app-text-sm);

  &.is-failed {
    background: var(--td-error-color-1);
  }
}

.ai-chapter-title {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--td-text-color-primary);
}

.ai-chapter-status {
  flex-shrink: 0;
  margin-left: var(--app-space-2);
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.ai-progress-error {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--app-space-2);
  color: var(--td-error-color);
  font-size: var(--app-text-sm);
}

.ai-progress-hint {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}
</style>
