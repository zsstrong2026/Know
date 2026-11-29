<template>
  <!-- 导出为文档（对齐原型 modal：标题 / 归属文件夹 / 三个包含项） -->
  <t-dialog
    :visible="visible"
    :header="t('workbench.meeting.detail.export.title')"
    width="520px"
    :confirm-btn="t('workbench.meeting.detail.export.confirm')"
    :cancel-btn="t('workbench.meeting.detail.export.cancel')"
    :confirm-loading="saving"
    :close-on-overlay-click="!saving"
    :close-on-esc-keydown="!saving"
    @confirm="onConfirm"
    @cancel="close"
    @close="close"
  >
    <div class="mex">
      <p class="mex-lead">{{ t('workbench.meeting.detail.export.lead') }}</p>

      <label class="mex-field">
        <span class="mex-label">{{ t('workbench.meeting.detail.export.docTitle') }}</span>
        <t-input v-model="docTitle" :maxlength="80" :disabled="saving" />
      </label>

      <label class="mex-field">
        <span class="mex-label">{{ t('workbench.meeting.detail.export.folder') }}</span>
        <t-select v-model="folderId" :options="folderOptions" :disabled="saving" clearable />
      </label>

      <div class="mex-includes">
        <label class="mex-row">
          <t-checkbox v-model="includeSummary" :disabled="saving" />
          <span>{{ t('workbench.meeting.detail.export.includeSummary') }}</span>
        </label>
        <label class="mex-row">
          <t-checkbox v-model="includeTranscript" :disabled="saving" />
          <span>{{ t('workbench.meeting.detail.export.includeTranscript') }}</span>
        </label>
        <label class="mex-row">
          <t-checkbox v-model="includeActions" :disabled="saving" />
          <span>{{ t('workbench.meeting.detail.export.includeActions') }}</span>
        </label>
      </div>

      <p v-if="includeActions" class="mex-note">{{ t('workbench.meeting.detail.export.actionsNote') }}</p>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
/**
 * 导出为文档。
 *
 * Markdown → Y.Doc 只能在浏览器内完成，所以复用 `saveMarkdownAsWorkbenchDoc`：
 * 它已经处理了「建条目 → 离屏 mountEditor seed → 保存快照 → 失败删条目」这套
 * 流程。自己再写一遍必然会漏掉失败回滚，用户会拿到一个标题正确、正文为空的文档。
 *
 * 文件夹不是它的参数，所以保存成功后再用 `updateWorkbenchItem` 归位；失败只
 * 提示、不回滚文档——文档已经建好了，多一步移动失败不该让用户丢掉内容。
 */
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { updateWorkbenchItem } from '@/api/workbench'
import { buildMeetingMarkdown } from '@/workbench/meeting-export'
import { useWorkbenchStore } from '@/stores/workbench'
import type { MeetingRecording } from '@/types/workbench'

const props = defineProps<{
  visible: boolean
  record: MeetingRecording
}>()

const emit = defineEmits<{
  'update:visible': [value: boolean]
  /** 文档已生成：wantActions 为真时父层要接着打开「同步事项」 */
  exported: [itemId: string, wantActions: boolean]
}>()

const { t } = useI18n()
const router = useRouter()
const store = useWorkbenchStore()

const docTitle = ref('')
const folderId = ref('')
const includeSummary = ref(true)
const includeTranscript = ref(true)
const includeActions = ref(false)
const saving = ref(false)

/** 文件夹下拉：直接用 store 里那一份，不再多打一次接口。 */
const folderOptions = computed(() =>
  store.folders.map((folder) => ({ label: folder.name, value: folder.id })),
)

/** 打开时按当前录音重置标题与勾选：上次的选择不该带到另一条记录上。 */
watch(
  () => props.visible,
  (open) => {
    if (!open) return
    docTitle.value = `${props.record.title || t('workbench.meeting.untitled')} · ${t('workbench.meeting.detail.export.titleSuffix')}`
    folderId.value = ''
    includeSummary.value = true
    includeTranscript.value = true
    includeActions.value = false
    // 文件夹列表可能还没拉过（直链进详情）：拉一次，失败不影响导出
    if (store.folders.length === 0) void store.fetchFolders().catch(() => undefined)
  },
  { immediate: true },
)

function close() {
  if (saving.value) return
  emit('update:visible', false)
}

async function onConfirm() {
  if (saving.value) return
  const markdown = buildMeetingMarkdown({
    record: props.record,
    summary: props.record.summary ?? null,
    options: {
      includeSummary: includeSummary.value,
      includeTranscript: includeTranscript.value,
      includeActions: includeActions.value,
    },
    // 文档正文跟界面语言走：导出后粘给同事时，标签不该突然回到中文
    t,
  })
  if (!markdown.trim()) {
    MessagePlugin.warning(t('workbench.meeting.detail.export.empty'))
    return
  }

  saving.value = true
  try {
    const { saveMarkdownAsWorkbenchDoc } = await import('@/workbench/insight-export')
    const saved = await saveMarkdownAsWorkbenchDoc({ title: docTitle.value, markdown })
    if (folderId.value) {
      // 归位失败只提示：文档已经生成，不该因为多一步移动就把成功说成失败
      await updateWorkbenchItem(saved.itemId, { folder_id: folderId.value }).catch(() => {
        MessagePlugin.warning(t('workbench.meeting.detail.export.moveFailed'))
      })
      // 文件夹树上的计数要跟上；失败静默，计数过期不影响已生成的文档
      void store.fetchFolders().catch(() => undefined)
    }
    MessagePlugin.success(t('workbench.meeting.detail.export.done', { title: saved.title }))
    const wantActions = includeActions.value
    emit('exported', saved.itemId, wantActions)
    emit('update:visible', false)
    // 直接进入新文档：用户点导出就是想看结果，多一次跳转比多一个 toast 更有用。
    // 勾了「包含事项」时不跳：跳走会立刻离开详情页，「接着同步事项」的弹窗就无处安放。
    if (!wantActions) {
      void router.push({ name: 'workbenchItem', params: { itemId: saved.itemId } })
    }
  } catch (error: unknown) {
    const detail = error instanceof Error ? error.message : ''
    MessagePlugin.error(detail || t('workbench.meeting.detail.export.failed'))
  } finally {
    saving.value = false
  }
}
</script>

<style lang="less" scoped>
.mex {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
}

.mex-lead {
  margin: 0;
  font-size: var(--app-text-sm);
  line-height: 1.8;
  color: var(--td-text-color-secondary);
}

.mex-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.mex-label {
  font-size: var(--app-text-xs);
  font-weight: 500;
  color: var(--td-text-color-secondary);
}

.mex-includes {
  display: flex;
  flex-direction: column;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
}

.mex-row {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: 9px 11px;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-primary);
  cursor: pointer;

  & + & {
    border-top: 1px solid var(--td-component-stroke);
  }
}

.mex-note {
  margin: 0;
  font-size: var(--app-text-2xs);
  line-height: 1.7;
  color: var(--td-text-color-placeholder);
}
</style>
