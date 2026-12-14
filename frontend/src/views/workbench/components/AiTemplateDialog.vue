<template>
  <!-- AI 模板新建/编辑：章节结构 + 全局生成参数，字段与方案助手一致 -->
  <t-dialog
    :visible="visible"
    :header="editingId ? t('workbench.templates.ai.editTitle') : t('workbench.templates.ai.createTitle')"
    :confirm-btn="{ content: t('workbench.templates.manage.save'), loading: saving }"
    :cancel-btn="t('workbench.templates.manage.cancel')"
    width="760px"
    placement="center"
    :on-confirm="submit"
    :on-close="close"
    @close="close"
  >
    <div class="ai-tpl-form">
      <label class="field">
        <span class="label">{{ t('workbench.templates.manage.name') }}</span>
        <t-input v-model="form.name" :maxlength="60" size="small" />
      </label>
      <label class="field">
        <span class="label">{{ t('workbench.templates.save.description') }}</span>
        <t-textarea v-model="form.description" :maxlength="200" :autosize="{ minRows: 2, maxRows: 3 }" />
      </label>

      <div class="field">
        <span class="label">{{ t('workbench.templates.ai.globalConfig') }}</span>
        <div class="global-grid">
          <t-input v-model="form.defaultTone" size="small" :placeholder="t('workbench.templates.ai.defaultTone')" />
          <t-input v-model="form.targetAudience" size="small" :placeholder="t('workbench.templates.ai.targetAudience')" />
          <t-input-number v-model="form.topK" theme="normal" size="small" :min="1" :max="20" :placeholder="t('workbench.templates.ai.topK')" />
        </div>
        <t-textarea
          v-model="form.defaultExtra"
          :placeholder="t('workbench.templates.ai.defaultExtra')"
          :autosize="{ minRows: 1, maxRows: 3 }"
        />
      </div>

      <div class="field">
        <div class="chapters-head">
          <span class="label">{{ t('workbench.templates.ai.chapters') }}</span>
          <t-button size="small" variant="text" theme="primary" @click="addChapter">
            <template #icon><t-icon name="add" /></template>
            {{ t('workbench.templates.ai.addChapter') }}
          </t-button>
        </div>
        <!-- 章节区固定高度、内部滚动：加章节不改变弹窗高度，弹窗始终居中不跳动 -->
        <div ref="chapterList" class="chapter-list">
          <div v-for="(chapter, index) in form.chapters" :key="index" class="chapter-card">
            <div class="chapter-row">
              <span class="chapter-no">{{ index + 1 }}</span>
              <t-input v-model="chapter.title" size="small" :placeholder="t('workbench.templates.ai.chapterTitle')" />
              <t-input-number v-model="chapter.max_words" theme="normal" size="small" :min="0" :max="20000" :placeholder="t('workbench.templates.ai.maxWords')" />
              <t-button size="small" variant="text" theme="danger" :disabled="form.chapters.length <= 1" @click="removeChapter(index)">
                {{ t('workbench.templates.ai.removeChapter') }}
              </t-button>
            </div>
            <t-textarea
              v-model="chapter.instruction"
              :placeholder="t('workbench.templates.ai.chapterInstruction')"
              :autosize="{ minRows: 1, maxRows: 3 }"
            />
            <div class="chapter-flags">
              <t-checkbox v-model="chapter.must_reference">{{ t('workbench.templates.ai.mustReference') }}</t-checkbox>
              <t-checkbox v-model="chapter.skippable">{{ t('workbench.templates.ai.skippable') }}</t-checkbox>
            </div>
          </div>
        </div>
      </div>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
/**
 * AI 模板编辑器。
 *
 * 新建/编辑都直接读写 doc-assistant 的模板接口：AI 模板的创建方式与方案助手
 * 完全一致（章节结构 + global_config），不落到墨匣的 Y.Doc 模板表。
 */
import { nextTick, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  createDocTemplate,
  getDocTemplate,
  updateDocTemplate,
  type DocTemplateChapter,
} from '@/api/doc-assistant'

const props = defineProps<{ visible: boolean; templateId: string }>()
const emit = defineEmits<{ 'update:visible': [value: boolean]; saved: [] }>()

const { t } = useI18n()
const saving = ref(false)
const editingId = ref('')
const chapterList = ref<HTMLElement | null>(null)

interface FormState {
  name: string
  description: string
  defaultTone: string
  targetAudience: string
  defaultExtra: string
  topK: number | undefined
  chapters: DocTemplateChapter[]
}

const form = reactive<FormState>({
  name: '',
  description: '',
  defaultTone: '',
  targetAudience: '',
  defaultExtra: '',
  topK: undefined,
  chapters: [emptyChapter()],
})

function emptyChapter(): DocTemplateChapter {
  return { title: '', instruction: '', max_words: undefined, must_reference: false, skippable: false }
}

function reset() {
  form.name = ''
  form.description = ''
  form.defaultTone = ''
  form.targetAudience = ''
  form.defaultExtra = ''
  form.topK = undefined
  form.chapters = [emptyChapter()]
}

/** 打开时按 templateId 决定新建还是回填编辑。 */
watch(
  () => props.visible,
  async (open) => {
    if (!open) return
    editingId.value = props.templateId
    reset()
    if (!props.templateId) return
    try {
      const res = await getDocTemplate(props.templateId)
      const tpl = res.data
      form.name = tpl.name || ''
      form.description = tpl.description || ''
      form.defaultTone = tpl.global_config?.default_tone || ''
      form.targetAudience = tpl.global_config?.target_audience || ''
      form.defaultExtra = tpl.global_config?.default_extra_requirement || ''
      form.topK = tpl.global_config?.top_k ?? undefined
      form.chapters = (tpl.chapters?.length ? tpl.chapters : [emptyChapter()]).map((ch) => ({
        title: ch.title || '',
        instruction: ch.instruction || '',
        max_words: ch.max_words ?? undefined,
        must_reference: !!ch.must_reference,
        skippable: !!ch.skippable,
      }))
    } catch {
      MessagePlugin.error(t('workbench.templates.ai.loadFailed'))
    }
  },
  { immediate: true },
)

function addChapter() {
  if (form.chapters.length >= 30) {
    MessagePlugin.warning(t('workbench.templates.ai.maxChapters'))
    return
  }
  form.chapters.push(emptyChapter())
  // 章节区高度固定并内部滚动，新增的章节默认在可视区外，滚到底让它可见
  nextTick(() => {
    chapterList.value?.scrollTo({ top: chapterList.value.scrollHeight, behavior: 'smooth' })
  })
}

function removeChapter(index: number) {
  if (form.chapters.length <= 1) return
  form.chapters.splice(index, 1)
}

function close() {
  if (saving.value) return
  emit('update:visible', false)
}

async function submit() {
  const name = form.name.trim()
  if (!name) {
    MessagePlugin.warning(t('workbench.templates.ai.nameRequired'))
    return
  }
  const chapters = form.chapters
    .map((ch) => ({ ...ch, title: ch.title.trim() }))
    .filter((ch) => ch.title)
  if (chapters.length === 0) {
    MessagePlugin.warning(t('workbench.templates.ai.chapterRequired'))
    return
  }
  const payload = {
    name,
    description: form.description.trim(),
    global_config: {
      default_tone: form.defaultTone.trim() || undefined,
      target_audience: form.targetAudience.trim() || undefined,
      default_extra_requirement: form.defaultExtra.trim() || undefined,
      top_k: form.topK || undefined,
    },
    chapters,
  }
  saving.value = true
  try {
    if (editingId.value) {
      await updateDocTemplate(editingId.value, payload)
    } else {
      await createDocTemplate(payload)
    }
    MessagePlugin.success(t('workbench.templates.manage.saved'))
    emit('saved')
    emit('update:visible', false)
  } catch {
    MessagePlugin.error(t('workbench.templates.manage.saveFailed'))
  } finally {
    saving.value = false
  }
}
</script>

<style lang="less" scoped>
.ai-tpl-form {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
}

/* 章节区固定高度（约 2 张卡 + 露半张提示可滚动），加章节只在区内滚动，弹窗高度不变 */
.chapter-list {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  height: clamp(132px, 18vh, 196px);
  padding-right: 4px;
  overflow-y: auto;
}

.field {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-1);
}

.label {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-primary);
}

.global-grid {
  display: grid;
  grid-template-columns: 1fr 1fr 120px;
  gap: var(--app-space-2);
}

.chapters-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.chapter-card {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  padding: var(--app-space-2);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
}

.chapter-row {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

.chapter-no {
  flex-shrink: 0;
  width: 20px;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
  text-align: center;
}

.chapter-flags {
  display: flex;
  gap: var(--app-space-4);
}
</style>
