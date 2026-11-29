<template>
  <!--
    新建回声抽屉（对齐原型 .drawer / .src-tabs）。

    麦克风路径是「草稿工作台」：一条记录可挂多段录音，每段停止即落库；
    上传路径仍是单文件直达转写，不再进入草稿。续录模式下（传入 draft）只显示
    麦克风视图，避免在同一份草稿上再开一条上传记录。
  -->
  <t-drawer
    :visible="visible"
    :header="t('workbench.meeting.drawer.title')"
    size="412px"
    placement="right"
    attach="body"
    :footer="false"
    :close-on-overlay-click="!busy"
    :close-on-esc-keydown="!busy"
    @close="onClose"
  >
    <div class="mnd-body">
      <div v-if="!micOnly" class="mnd-src-tabs">
        <button
          type="button"
          class="mnd-src-tab"
          :class="{ 'is-on': tab === 'upload' }"
          :disabled="busy"
          @click="switchTab('upload')"
        >
          <span class="mnd-src-head"><t-icon name="upload" size="14px" />{{ t('workbench.meeting.tab.upload') }}</span>
          <span class="mnd-src-desc">{{ t('workbench.meeting.tab.uploadHint') }}</span>
        </button>
        <button
          type="button"
          class="mnd-src-tab"
          :class="{ 'is-on': tab === 'mic' }"
          :disabled="busy"
          @click="switchTab('mic')"
        >
          <span class="mnd-src-head"><t-icon name="microphone" size="14px" />{{ t('workbench.meeting.tab.mic') }}</span>
          <span class="mnd-src-desc">{{ t('workbench.meeting.tab.micHint') }}</span>
        </button>
      </div>

      <label class="mnd-field">
        <span class="mnd-label">{{ t('workbench.meeting.field.title') }}</span>
        <!-- 草稿也能改名：此时标题已经落库，失焦/回车时直接 PATCH 到后端 -->
        <t-input
          v-model="title"
          :placeholder="t('workbench.meeting.field.titlePlaceholder')"
          :disabled="busy"
          @enter="tab === 'upload' ? submitUpload() : saveDraftTitle()"
          @blur="saveDraftTitle()"
        />
      </label>

      <template v-if="tab === 'upload'">
        <div class="mnd-field">
          <span class="mnd-label">{{ t('workbench.meeting.field.file') }}</span>
          <input
            ref="fileInputRef"
            type="file"
            class="mnd-file-input"
            :accept="ACCEPT"
            @change="onFileChange"
          />
          <div
            class="mnd-drop"
            :class="{ 'is-busy': busy }"
            role="button"
            tabindex="0"
            @click="pickFile"
            @keydown.enter.prevent="pickFile"
          >
            <div class="mnd-drop-glyph"><t-icon name="upload" size="20px" /></div>
            <b>{{ t('workbench.meeting.upload.pick') }}</b>
            <p>{{ t('workbench.meeting.upload.pickHint') }}</p>
            <span class="mnd-formats">{{ t('workbench.meeting.upload.formats') }}</span>
          </div>
          <div v-if="file" class="mnd-file-chip">
            <span class="mnd-chip-glyph"><t-icon name="file" size="15px" /></span>
            <span class="mnd-chip-copy">
              <span class="mnd-chip-name" :title="file.name">{{ file.name }}</span>
              <span class="mnd-chip-size">{{ formatFileSize(file.size) }}</span>
            </span>
            <button
              type="button"
              class="mnd-chip-remove"
              :aria-label="t('workbench.meeting.upload.remove')"
              :disabled="busy"
              @click="clearFile"
            >
              <t-icon name="close" size="12px" />
            </button>
          </div>
        </div>

        <div class="mnd-field">
          <span class="mnd-label">{{ t('workbench.meeting.field.language') }}</span>
          <t-select v-model="language" :options="languageOptions" :disabled="busy" />
        </div>

        <div class="mnd-field">
          <span class="mnd-label">{{ t('workbench.meeting.field.hotwords') }}</span>
          <t-input
            v-model="hotwords"
            :placeholder="t('workbench.meeting.field.hotwordsPlaceholder')"
            :disabled="busy"
          />
          <p class="mnd-hint">{{ t('workbench.meeting.field.hotwordsHint') }}</p>
        </div>
      </template>

      <template v-else>
        <!-- 录音段列表：每段可试听、可删除，删除不可恢复 -->
        <section class="mnd-parts">
          <div class="mnd-parts-head">
            <span>{{ t('workbench.meeting.draft.sections') }}</span>
            <span class="mnd-parts-count">{{ parts.length }}</span>
          </div>
          <p v-if="parts.length === 0" class="mnd-parts-empty">
            {{ t('workbench.meeting.draft.partEmpty') }}
          </p>
          <ul v-else class="mnd-part-list">
            <li v-for="part in parts" :key="part.id" class="mnd-part">
              <button
                type="button"
                class="mnd-part-play"
                :disabled="recorderLive || busy"
                :aria-label="t('workbench.meeting.draft.playPart')"
                @click="togglePart(part)"
              >
                <t-icon
                  :name="playingPartNo === part.part_no ? 'pause-circle' : 'play-circle'"
                  size="20px"
                />
              </button>
              <span class="mnd-part-copy">
                <b>{{ t('workbench.meeting.draft.part', { index: part.part_no }) }}</b>
                <span class="mnd-part-meta">{{ formatElapsed(part.duration_ms) }}</span>
              </span>
              <button
                type="button"
                class="mnd-part-del"
                :disabled="recorderLive || busy"
                :aria-label="t('workbench.meeting.draft.deletePart')"
                @click="confirmDeletePart(part)"
              >
                <t-icon name="delete" size="14px" />
              </button>
            </li>
          </ul>
        </section>

        <div class="mnd-mic-stage" :class="{ 'is-live': recorderLive }">
          <template v-if="recorderLive">
            <span class="mnd-rec-label">
              <span class="mnd-rec-dot" />{{ t(`workbench.meeting.rec.state.${recorderState}`) }}
            </span>
            <div class="mnd-rec-timer">{{ formatElapsed(elapsedMs) }}</div>
            <div class="mnd-rec-meta">
              {{ t('workbench.meeting.rec.counts', { uploaded: uploadedChunks, pending: pendingChunks }) }}
            </div>
          </template>
          <template v-else>
            <div class="mnd-drop-glyph"><t-icon name="microphone" size="22px" /></div>
            <b>{{ parts.length ? t('workbench.meeting.draft.continueHint') : t('workbench.meeting.rec.ready') }}</b>
            <p>{{ t('workbench.meeting.rec.readyHint') }}</p>
          </template>
        </div>

        <p class="mnd-note">
          <t-icon name="info-circle" size="13px" />
          <span>{{ t('workbench.meeting.rec.note') }}</span>
        </p>
      </template>

      <!-- 失败原因（含网络跟不上导致的分片积压）必须可见，不能只进 console -->
      <p v-if="failureText" class="mnd-error">
        <t-icon name="error-circle" size="13px" />
        <span>{{ failureText }}</span>
      </p>
    </div>

    <div class="mnd-foot">
      <t-button variant="outline" :disabled="busy" @click="onClose">
        {{ t('workbench.meeting.drawer.cancel') }}
      </t-button>
      <template v-if="tab === 'upload'">
        <t-button theme="primary" :loading="submitting" :disabled="!file || busy" @click="submitUpload">
          <template #icon><t-icon name="upload" /></template>
          {{ t('workbench.meeting.drawer.submitUpload') }}
        </t-button>
      </template>
      <template v-else>
        <t-button
          v-if="!recorderLive"
          theme="primary"
          :loading="starting"
          :disabled="busy"
          @click="startMic"
        >
          <template #icon><t-icon name="microphone" /></template>
          {{ parts.length ? t('workbench.meeting.draft.continue') : t('workbench.meeting.drawer.startMic') }}
        </t-button>
        <t-button
          v-else
          theme="danger"
          :loading="stopping"
          @click="stopMic"
        >
          <template #icon><t-icon name="pause-circle" /></template>
          {{ t('workbench.meeting.drawer.stopMic') }}
        </t-button>
        <t-button
          v-if="!recorderLive && draftId && parts.length > 0"
          theme="primary"
          variant="outline"
          :loading="finishing"
          :disabled="busy"
          @click="finishAndTranscribe"
        >
          <template #icon><t-icon name="check" /></template>
          {{ t('workbench.meeting.draft.finishAndTranscribe') }}
        </t-button>
        <t-button
          v-if="!recorderLive && draftId"
          variant="text"
          :disabled="busy"
          @click="saveAndClose"
        >
          {{ t('workbench.meeting.draft.saveAndClose') }}
        </t-button>
      </template>
    </div>
  </t-drawer>
</template>

<script setup lang="ts">
/**
 * 新建回声抽屉：上传音视频 / 麦克风多段录音。
 *
 * 麦克风路径是草稿工作台：第一次点「开始录音」才建 workbench_item 与 draft 记录，
 * 每段停止后调 close-part 落成一段；「结束并转写」时才把多段合并成一条音频。
 * 上传路径保持原样：单文件直接建记录并转写，不进草稿。
 */
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
import {
  closeMeetingPart,
  deleteMeetingPart,
  deleteMeetingRecording,
  deleteWorkbenchItem,
  fetchMeetingPartAudio,
  finalizeMeetingRecording,
  getMeetingRecording,
  listMeetingRecordings,
  putMeetingChunk,
  renameMeetingRecording,
  startMicRecording,
  uploadMeetingRecording,
} from '@/api/workbench'
import { useMeetingRecorder } from '@/composables/useMeetingRecorder'
import { useWorkbenchStore } from '@/stores/workbench'
import { formatFileSize } from '@/utils/files'
import type { MeetingRecording, MeetingRecordingPart } from '@/types/workbench'

/** 与后端 AudioMimeFor 支持的扩展名保持一致。 */
const ACCEPT = '.m4a,.mp3,.wav,.mp4,.mov,.aac,.flac,.ogg'

const props = defineProps<{
  /** 续录模式：传入列表里的草稿行，抽屉直接进入麦克风视图 */
  draft?: MeetingRecording | null
}>()

const visible = defineModel<boolean>('visible', { default: false })

const emit = defineEmits<{
  /** 记录有变化（新建 / 收段 / 删段）后通知列表回源 */
  created: [id: string]
}>()

const router = useRouter()
const { t } = useI18n()
const store = useWorkbenchStore()

const tab = ref<'upload' | 'mic'>('upload')
const title = ref('')
/** 最近一次落库成功的标题：失焦改名时用来判断「是否真的变了」。 */
const savedTitle = ref('')
/** 草稿改名请求在飞：避免失焦与回车连打出两次写请求。 */
const titleSaving = ref(false)
const language = ref('zh')
/**
 * 热词只对「上传」生效：`startMicRecording` 只收 item_id / title，后端开麦接口
 * 没有热词参数，所以麦克风 Tab 不再展示这个输入框（否则用户以为填了会生效）。
 */
const hotwords = ref('')
const file = ref<File | null>(null)
const fileInputRef = ref<HTMLInputElement | null>(null)

const submitting = ref(false)
const starting = ref(false)
const stopping = ref(false)
const finishing = ref(false)

/** 当前草稿记录 id；为空表示还没开始录音（尚未建记录）。 */
const draftId = ref<string | null>(null)
/** 本次新建的 workbench_item：空草稿关闭时按它回滚，避免留下空文档。 */
const createdItemId = ref<string | null>(null)
/** 当前段列表（后端最新返回）。 */
const parts = ref<MeetingRecordingPart[]>([])

/** 续录模式或已建草稿：只提供麦克风视图，避免在同一份草稿上再开上传记录。 */
const micOnly = computed(() => !!props.draft || draftId.value !== null)

// ---- 录音器（停止即收段） ----
const recorder = useMeetingRecorder({
  recordingId: () => draftId.value,
  upload: async (id, seq, blob, startMs) => {
    const form = new FormData()
    form.append('file', blob, `chunk-${seq}.webm`)
    form.append('start_ms', String(startMs))
    await putMeetingChunk(id, seq, form)
  },
  // 每段停止后收段，而不是 finalize：多段要在「结束并转写」时才合并。
  finalize: (id) => closeMeetingPart(id).then(() => undefined),
})

const { state: recorderState, elapsedMs, uploadedChunks, pendingChunks, failureReason } = recorder

/** 录音器在 preparing/recording/uploading 时算「活跃」：锁定抽屉与 Tab 切换。 */
const recorderLive = computed(
  () =>
    recorderState.value === 'preparing' ||
    recorderState.value === 'recording' ||
    recorderState.value === 'uploading',
)

const busy = computed(
  () => submitting.value || starting.value || stopping.value || finishing.value || recorderLive.value,
)

/** 失败原因文案：preparing 阶段没有失败态，因此这里只映射 recorder 的 reason。 */
const failureText = computed(() => {
  const reason = failureReason.value
  return reason ? t(`workbench.meeting.failReason.${reason}`) : ''
})

const languageOptions = computed(() => [
  { label: t('workbench.meeting.language.zh'), value: 'zh' },
  { label: t('workbench.meeting.language.en'), value: 'en' },
  { label: t('workbench.meeting.language.auto'), value: '' },
])

// ---- 段试听 ----
const playingPartNo = ref<number | null>(null)
let partAudio: HTMLAudioElement | null = null
let partObjectUrl = ''

function stopPartAudio() {
  if (partAudio) {
    partAudio.pause()
    partAudio = null
  }
  if (partObjectUrl) {
    URL.revokeObjectURL(partObjectUrl)
    partObjectUrl = ''
  }
  playingPartNo.value = null
}

async function togglePart(part: MeetingRecordingPart) {
  if (playingPartNo.value === part.part_no) {
    stopPartAudio()
    return
  }
  stopPartAudio()
  try {
    const blob = await fetchMeetingPartAudio(part.recording_id, part.part_no, part.bytes)
    partObjectUrl = URL.createObjectURL(blob)
    const audio = new Audio(partObjectUrl)
    partAudio = audio
    audio.onended = stopPartAudio
    playingPartNo.value = part.part_no
    await audio.play()
  } catch {
    stopPartAudio()
    MessagePlugin.error(t('workbench.meeting.draft.playFailed'))
  }
}

/** 删除一段：不可恢复，必须二次确认。 */
function confirmDeletePart(part: MeetingRecordingPart) {
  const dialog = DialogPlugin.confirm({
    header: t('workbench.meeting.draft.deletePart'),
    body: t('workbench.meeting.draft.deletePartBody', { index: part.part_no }),
    confirmBtn: t('workbench.meeting.draft.deleteConfirm'),
    cancelBtn: t('workbench.meeting.draft.deleteCancel'),
    theme: 'danger',
    onConfirm: async () => {
      dialog.hide()
      stopPartAudio()
      try {
        const rec = await deleteMeetingPart(part.recording_id, part.part_no)
        applyRecord(rec)
        emit('created', rec.id)
        MessagePlugin.success(t('workbench.meeting.draft.deleteDone'))
      } catch {
        MessagePlugin.error(t('workbench.meeting.draft.deleteFailed'))
      }
    },
  })
}

onBeforeUnmount(() => {
  // 组件销毁时录音器自己会停麦并取消收尾；这里清理试听资源与本地 id。
  stopPartAudio()
  draftId.value = null
})

/** 打开抽屉：续录模式先收尾残留分片并读取最新段列表。 */
watch(visible, async (open) => {
  failureReason.value = null
  if (!open) return
  if (props.draft) {
    tab.value = 'mic'
    draftId.value = props.draft.id
    createdItemId.value = null
    title.value = props.draft.title ?? ''
    savedTitle.value = props.draft.title ?? ''
    await loadDraft(props.draft.id)
    return
  }
  reset()
})

function applyRecord(rec: MeetingRecording) {
  // 标题以服务端为准，但只在服务端值真的变了时回填输入框：收段/回读草稿会
  // 频繁调用本函数，无条件覆盖会冲掉用户正在输入、还没失焦提交的标题。
  const next = rec.title ?? ''
  if (next !== savedTitle.value) title.value = next
  savedTitle.value = next
  parts.value = rec.parts ?? []
}

/**
 * 草稿改名：标题在「开始录音」时已随记录落库，之后再改要在失焦/回车时写回。
 *
 * 上传路径不经过这里（标题随表单一起提交）；未落库的文档不改任何东西。
 * 与详情页一样允许空标题，界面占位显示「未命名回声」。
 */
async function saveDraftTitle() {
  const id = draftId.value
  if (!id || titleSaving.value) return
  const next = title.value.trim()
  if (next === savedTitle.value) return
  titleSaving.value = true
  try {
    const rec = await renameMeetingRecording(id, next)
    // 只同步标题：改名接口返回的记录不带录音段（Parts 是详情按需装载的），
    // 直接 applyRecord 会把当前段列表清空。
    title.value = rec.title ?? ''
    savedTitle.value = rec.title ?? ''
  } catch {
    // 失败回滚到上次成功保存的值，避免输入框里留着一个后端并不知道的名字
    title.value = savedTitle.value
    MessagePlugin.error(t('workbench.meeting.renameFailed'))
  } finally {
    titleSaving.value = false
  }
}

/**
 * 读取草稿最新状态。
 *
 * 先调 close-part 而不是先 GET：浏览器崩溃或直接关页面时，最后一段的分片还在
 * 库里没有落成段，收一次段能把它救回来；接口幂等，没残留时就是一次普通查询。
 */
async function loadDraft(id: string) {
  try {
    const rec = await closeMeetingPart(id)
    applyRecord(rec)
  } catch {
    try {
      applyRecord(await getMeetingRecording(id))
    } catch {
      MessagePlugin.error(t('workbench.meeting.loadFailed'))
    }
  }
}

function switchTab(next: 'upload' | 'mic') {
  if (busy.value) return
  if (next === 'upload' && micOnly.value) return
  tab.value = next
  failureReason.value = null
}

function pickFile() {
  if (busy.value) return
  fileInputRef.value?.click()
}

function onFileChange(event: Event) {
  const input = event.target as HTMLInputElement
  file.value = input.files?.[0] ?? null
  if (file.value && !title.value.trim()) title.value = stripExtension(file.value.name)
}

function clearFile() {
  file.value = null
  if (fileInputRef.value) fileInputRef.value.value = ''
}

function stripExtension(name: string): string {
  return name.replace(/\.[^.]+$/, '')
}

/** 建 workbench_item：meeting 条目不带 journal_date，标题为空时由 store 兜底。 */
async function createMeetingItem(): Promise<string> {
  const item = await store.createItem('meeting', title.value.trim())
  return item.id
}

/** 回滚刚建的空条目（与 saveMarkdownAsWorkbenchDoc 的失败路径一致）。 */
async function discardMeetingItem(itemId: string): Promise<void> {
  try {
    await deleteWorkbenchItem(itemId)
    store.removeItem(itemId)
  } catch {
    // 有意忽略：清理失败不能盖住调用方要报的原始错误
  }
}

/**
 * 上传失败后的条件回滚：只有「确实没有录音记录」时才删条目。
 * 详见原实现注释：超时/断连时记录可能已经落库，误删宿主不可逆。
 */
async function discardMeetingItemUnlessRecorded(itemId: string): Promise<void> {
  let recorded = true
  try {
    const rows = await listMeetingRecordings(50)
    recorded = rows.some((row) => row.item_id === itemId)
  } catch {
    return
  }
  if (recorded) return
  await discardMeetingItem(itemId)
}

async function submitUpload() {
  const picked = file.value
  if (!picked || submitting.value) return
  submitting.value = true
  const itemId = await createMeetingItem().catch(() => null)
  if (!itemId) {
    submitting.value = false
    MessagePlugin.error(t('workbench.meeting.upload.failed'))
    return
  }
  try {
    const form = new FormData()
    form.append('file', picked)
    form.append('item_id', itemId)
    form.append('title', title.value.trim() || stripExtension(picked.name))
    form.append('language', language.value)
    form.append('hotwords', hotwords.value.trim())
    const rec = await uploadMeetingRecording(form)
    MessagePlugin.success(t('workbench.meeting.upload.submitted'))
    emit('created', rec.id)
    // 上传路径留在列表：卡片立刻出现，状态自己往前走（对齐原型）
    visible.value = false
    reset()
  } catch {
    await discardMeetingItemUnlessRecorded(itemId)
    MessagePlugin.error(t('workbench.meeting.upload.failed'))
  } finally {
    submitting.value = false
  }
}

/**
 * 开始一段录音。
 *
 * 第一次录音才真正建草稿：只打开抽屉不录不该留下一条空记录。续录前先收一次
 * 残留分片，保证这次录音的 seq 从 0 干净开始（PutChunk 按 seq 幂等，残留会串音）。
 */
async function startMic() {
  if (starting.value) return
  starting.value = true
  failureReason.value = null
  try {
    if (!draftId.value) {
      const itemId = await createMeetingItem()
      createdItemId.value = itemId
      const result = await startMicRecording({
        item_id: itemId,
        title: title.value.trim() || undefined,
      })
      draftId.value = result.recording.id
      applyRecord(result.recording)
      emit('created', result.recording.id)
    } else {
      const rec = await closeMeetingPart(draftId.value)
      applyRecord(rec)
    }
    await recorder.start()
  } catch {
    MessagePlugin.error(t('workbench.meeting.micFailed'))
  } finally {
    starting.value = false
  }
}

/** 停止本段：录音器会排空队列并调 close-part，随后回读段列表。 */
async function stopMic() {
  if (stopping.value) return
  stopping.value = true
  const id = draftId.value
  try {
    await recorder.stop()
  } finally {
    stopping.value = false
  }
  if (!id) return
  await refreshDraft()
  if (recorderState.value === 'failed') {
    MessagePlugin.warning(t('workbench.meeting.draft.partSaveFailed'))
  }
}

/** 回读草稿并通知列表刷新。 */
async function refreshDraft() {
  const id = draftId.value
  if (!id) return
  try {
    const rec = await getMeetingRecording(id)
    applyRecord(rec)
    emit('created', rec.id)
  } catch {
    // 回读失败不打断：段通常已经落库，下次打开抽屉会重新拉取
  }
}

/** 结束并转写：后端把全部段合并成一条音频，随后跳详情页。 */
async function finishAndTranscribe() {
  if (finishing.value || !draftId.value) return
  if (recorderLive.value) {
    MessagePlugin.warning(t('workbench.meeting.draft.stopFirst'))
    return
  }
  if (parts.value.length === 0) {
    MessagePlugin.info(t('workbench.meeting.draft.needPart'))
    return
  }
  finishing.value = true
  const id = draftId.value
  try {
    const rec = await finalizeMeetingRecording(id)
    MessagePlugin.success(t('workbench.meeting.draft.finishSubmitted'))
    goDetail(rec.id)
  } catch {
    MessagePlugin.error(t('workbench.meeting.draft.finishFailed'))
  } finally {
    finishing.value = false
  }
}

/** 暂存并关闭：停止中的段已经由录音器收尾，草稿留在列表里可继续。 */
async function saveAndClose() {
  if (recorderLive.value) {
    MessagePlugin.warning(t('workbench.meeting.draft.stopFirst'))
    return
  }
  const id = draftId.value
  await rollbackIfEmpty()
  // 空草稿被回滚时也要通知列表回源，否则刚出现的草稿卡片会留在界面上。
  emit('created', id ?? '')
  if (id && parts.value.length > 0) MessagePlugin.success(t('workbench.meeting.draft.kept'))
  visible.value = false
  reset()
}

/**
 * 本次新建且一段都没有的草稿在关闭时回滚：删掉记录与宿主条目。
 * 续录模式（createdItemId 为空）绝不回滚，那是用户已有的草稿。
 */
async function rollbackIfEmpty() {
  const id = draftId.value
  const itemId = createdItemId.value
  if (!id || !itemId || parts.value.length > 0) return
  try {
    await deleteMeetingRecording(id)
    await discardMeetingItem(itemId)
  } catch {
    // 尽力而为：残留一条空草稿可以在列表里手动删除
  }
  draftId.value = null
  createdItemId.value = null
  parts.value = []
}

function goDetail(id: string) {
  stopPartAudio()
  draftId.value = null
  createdItemId.value = null
  visible.value = false
  reset()
  void router.push({ name: 'workbenchMeetingDetail', params: { recordingId: id } })
}

function reset() {
  title.value = ''
  savedTitle.value = ''
  titleSaving.value = false
  hotwords.value = ''
  language.value = 'zh'
  clearFile()
  failureReason.value = null
  draftId.value = null
  createdItemId.value = null
  parts.value = []
  stopPartAudio()
}

/** 录音中不允许关抽屉：关掉等于麦克风失去可视状态，用户会以为没在录。 */
async function onClose() {
  if (recorderLive.value) {
    MessagePlugin.warning(t('workbench.meeting.rec.stopFirst'))
    return
  }
  const id = draftId.value
  await rollbackIfEmpty()
  emit('created', id ?? '')
  reset()
  visible.value = false
}

/** 时长 mm:ss（录音很少超过一小时，超过也继续按 mm:ss 累加分钟）。 */
function formatElapsed(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000))
  const minutes = Math.floor(total / 60)
  const seconds = total % 60
  return `${String(minutes).padStart(2, '0')}:${String(seconds).padStart(2, '0')}`
}

/** 抽屉关闭时清空失败提示，避免下次打开还带着上一次的错误。 */
watch(visible, (open) => {
  if (!open) {
    failureReason.value = null
    stopPartAudio()
  }
})
</script>

<style lang="less" scoped>
.mnd-body {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-4);
  padding: var(--app-space-1) 0 var(--app-space-2);
}

.mnd-src-tabs {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: var(--app-space-2);
}

.mnd-src-tab {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-container);
  text-align: left;
  transition: border-color var(--app-motion-fast) ease;

  &:hover:not(:disabled) {
    border-color: var(--td-brand-color-4);
  }

  &.is-on {
    border-color: var(--td-brand-color);
    background: var(--td-brand-color-1);
  }

  &:disabled {
    opacity: 0.6;
    cursor: not-allowed;
  }
}

.mnd-src-head {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.mnd-src-tab.is-on .mnd-src-head :deep(.t-icon) {
  color: var(--td-brand-color);
}

.mnd-src-desc {
  font-size: var(--app-text-2xs);
  line-height: 1.6;
  color: var(--td-text-color-placeholder);
}

.mnd-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.mnd-label {
  font-size: var(--app-text-xs);
  font-weight: 500;
  color: var(--td-text-color-secondary);
}

.mnd-hint,
.mnd-note {
  display: flex;
  gap: 6px;
  margin: 0;
  font-size: var(--app-text-2xs);
  line-height: 1.7;
  color: var(--td-text-color-placeholder);
}

.mnd-file-input {
  display: none;
}

.mnd-drop {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 5px;
  padding: 22px 14px;
  border: 1.5px dashed var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-secondarycontainer);
  text-align: center;
  cursor: pointer;
  transition: border-color var(--app-motion-fast) ease;

  &:hover:not(.is-busy),
  &:focus-visible {
    border-color: var(--td-brand-color);
    outline: none;
  }

  &.is-busy {
    opacity: 0.6;
    cursor: not-allowed;
  }
}

.mnd-drop-glyph {
  width: 42px;
  height: 42px;
  display: grid;
  place-items: center;
  margin-bottom: 4px;
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-stroke);
  color: var(--td-brand-color);
}

.mnd-drop b {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-primary);
}

.mnd-drop p {
  margin: 0;
  font-size: var(--app-text-xs);
  line-height: 1.7;
  color: var(--td-text-color-placeholder);
}

.mnd-formats {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.mnd-file-chip {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: var(--app-space-2);
  padding: 10px 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-secondarycontainer);
}

.mnd-chip-glyph {
  width: 30px;
  height: 30px;
  flex: none;
  display: grid;
  place-items: center;
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-stroke);
  color: var(--td-brand-color);
}

.mnd-chip-copy {
  min-width: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.mnd-chip-name {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-primary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.mnd-chip-size {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.mnd-chip-remove {
  display: grid;
  place-items: center;
  width: 22px;
  height: 22px;
  border-radius: var(--app-radius-sm);
  color: var(--td-text-color-placeholder);

  &:hover:not(:disabled) {
    background: var(--td-bg-color-container-hover);
    color: var(--td-text-color-primary);
  }
}

/* ---- 录音段列表 ---- */
.mnd-parts {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  padding: 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-container);
}

.mnd-parts-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-text-color-secondary);
}

.mnd-parts-count {
  min-width: 20px;
  padding: 0 6px;
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-secondarycontainer);
  font-size: var(--app-text-2xs);
  line-height: 18px;
  text-align: center;
  color: var(--td-text-color-secondary);
}

.mnd-parts-empty {
  margin: 0;
  padding: 8px 0;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.mnd-part-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.mnd-part {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 6px 8px;
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-secondarycontainer);
}

.mnd-part-play,
.mnd-part-del {
  display: grid;
  place-items: center;
  width: 26px;
  height: 26px;
  flex: none;
  border-radius: var(--app-radius-sm);
  color: var(--td-brand-color);

  &:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }
}

.mnd-part-del {
  color: var(--td-text-color-placeholder);

  &:hover:not(:disabled) {
    color: var(--td-error-color);
    background: var(--td-error-color-1);
  }
}

.mnd-part-copy {
  min-width: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 1px;

  b {
    font-size: var(--app-text-xs);
    font-weight: 500;
    color: var(--td-text-color-primary);
  }
}

.mnd-part-meta {
  font-size: var(--app-text-2xs);
  font-variant-numeric: tabular-nums;
  color: var(--td-text-color-placeholder);
}

.mnd-mic-stage {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  padding: 20px 14px 16px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-secondarycontainer);
  text-align: center;

  &.is-live {
    background: var(--td-error-color-1);
    border-color: var(--td-error-color-3);
  }

  b {
    font-size: var(--app-text-sm);
    color: var(--td-text-color-primary);
  }

  p {
    margin: 0;
    font-size: var(--app-text-xs);
    line-height: 1.7;
    color: var(--td-text-color-placeholder);
  }
}

.mnd-rec-label {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.mnd-rec-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--td-error-color);
  animation: mnd-pulse 1.3s infinite;
}

@keyframes mnd-pulse {
  0%,
  100% {
    opacity: 1;
  }
  50% {
    opacity: 0.45;
  }
}

.mnd-rec-timer {
  font-size: 34px;
  font-weight: 600;
  letter-spacing: -0.02em;
  font-variant-numeric: tabular-nums;
  color: var(--td-text-color-primary);
}

.mnd-rec-meta {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
  font-variant-numeric: tabular-nums;
}

.mnd-error {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  margin: 0;
  padding: 9px 11px;
  border-radius: var(--app-radius-md);
  background: var(--td-error-color-1);
  color: var(--td-error-color-7);
  font-size: var(--app-text-xs);
  line-height: 1.7;
}

.mnd-foot {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: var(--app-space-2);
  padding-top: var(--app-space-2);
}
</style>
