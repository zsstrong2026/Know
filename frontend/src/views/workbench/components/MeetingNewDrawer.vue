<template>
  <!--
    新建会议记录抽屉（对齐原型 .drawer / .src-tabs）。

    两条路径都先建 workbench_item：后端 Upload / StartMic 会校验 item_id
    归属，没有条目就 400。建完后再建录音记录，最后才上传或开麦。
  -->
  <t-drawer
    v-model:visible="visible"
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
      <div class="mnd-src-tabs">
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
        <t-input
          v-model="title"
          :placeholder="t('workbench.meeting.field.titlePlaceholder')"
          :disabled="busy"
          @enter="tab === 'upload' ? submitUpload() : undefined"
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
            <b>{{ t('workbench.meeting.rec.ready') }}</b>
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
          {{ t('workbench.meeting.drawer.startMic') }}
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
      </template>
    </div>
  </t-drawer>
</template>

<script setup lang="ts">
/**
 * 新建会议记录抽屉：上传音视频 / 麦克风边录边传。
 *
 * 两路共用的前置步骤是「先建 workbench_item」：
 * - upload → store.createItem('meeting') → uploadMeetingRecording(form)
 * - mic    → store.createItem('meeting') → startMicRecording() → useMeetingRecorder
 *
 * 录音器由 Task 14 提供，这里只负责把真实的上传/收尾函数接进去，并把
 * state / elapsedMs / uploadedChunks / pendingChunks / failureReason 显示出来。
 */
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  deleteWorkbenchItem,
  finalizeMeetingRecording,
  listMeetingRecordings,
  putMeetingChunk,
  startMicRecording,
  uploadMeetingRecording,
} from '@/api/workbench'
import { useMeetingRecorder } from '@/composables/useMeetingRecorder'
import { useWorkbenchStore } from '@/stores/workbench'
import { formatFileSize } from '@/utils/files'

/** 与后端 AudioMimeFor 支持的扩展名保持一致。 */
const ACCEPT = '.m4a,.mp3,.wav,.mp4,.mov,.aac,.flac,.ogg'

const visible = defineModel<boolean>('visible', { default: false })

const emit = defineEmits<{
  /** 录音记录建好（上传成功 / 录音收尾完成）后通知列表回源 */
  created: [id: string]
}>()

const router = useRouter()
const { t } = useI18n()
const store = useWorkbenchStore()

const tab = ref<'upload' | 'mic'>('upload')
const title = ref('')
const language = ref('zh')
/**
 * 热词只对「上传」生效：`startMicRecording` 只收 item_id / title，后端开麦接口
 * 没有热词参数，所以麦克风 Tab 不再展示这个输入框（否则用户以为填了会生效）。
 * 要支持麦克风热词得先给后端加参数，属于后端改动，本任务不做。
 */
const hotwords = ref('')
const file = ref<File | null>(null)
const fileInputRef = ref<HTMLInputElement | null>(null)

const submitting = ref(false)
const starting = ref(false)
const stopping = ref(false)

/** 当前麦克风录音记录 id；录音器每次上传都从闭包里读它。 */
const micRecordingId = ref<string | null>(null)

const languageOptions = computed(() => [
  { label: t('workbench.meeting.language.zh'), value: 'zh' },
  { label: t('workbench.meeting.language.en'), value: 'en' },
  { label: t('workbench.meeting.language.auto'), value: '' },
])

// ---- 录音器（Task 14） ----
const recorder = useMeetingRecorder({
  recordingId: () => micRecordingId.value,
  upload: async (id, seq, blob, startMs) => {
    const form = new FormData()
    form.append('file', blob, `chunk-${seq}.webm`)
    form.append('start_ms', String(startMs))
    await putMeetingChunk(id, seq, form)
  },
  finalize: (id) => finalizeMeetingRecording(id).then(() => undefined),
})

const { state: recorderState, elapsedMs, uploadedChunks, pendingChunks, failureReason } = recorder

/** 录音器在 preparing/recording/uploading 时算「活跃」：锁定抽屉与 Tab 切换。 */
const recorderLive = computed(
  () =>
    recorderState.value === 'preparing' ||
    recorderState.value === 'recording' ||
    recorderState.value === 'uploading',
)

const busy = computed(() => submitting.value || starting.value || recorderLive.value)

/** 失败原因文案：preparing 阶段没有失败态，因此这里只映射 recorder 的 reason。 */
const failureText = computed(() => {
  const reason = failureReason.value
  return reason ? t(`workbench.meeting.failReason.${reason}`) : ''
})

onBeforeUnmount(() => {
  // 组件销毁时录音器自己会停麦并取消收尾；这里只清掉本地 id，避免旧值被下次读到。
  micRecordingId.value = null
})

function switchTab(next: 'upload' | 'mic') {
  if (busy.value) return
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

/**
 * 回滚刚建的空条目。
 *
 * 建条目与建录音记录是两步，第二步失败时条目会变成一个正文永远不会有的
 * 「会议」空文档。做法与 `saveMarkdownAsWorkbenchDoc` 的失败路径一致：
 * 调 `deleteWorkbenchItem` 硬删，再清掉本地列表里的那一行。
 *
 * 整体 try/catch 吞掉异常：清理失败不能盖住调用方要报的原始错误（用户
 * 看到的应该是「上传失败」而不是「删除失败」），残留条目也能手动删。
 */
async function discardMeetingItem(itemId: string): Promise<void> {
  try {
    await deleteWorkbenchItem(itemId)
    store.removeItem(itemId)
  } catch {
    // 有意忽略：见函数注释
  }
}

/**
 * 上传失败后的条件回滚：只有「确实没有录音记录」时才删条目。
 *
 * 上传接口的失败不等于服务端没写成：响应超时、连接被切断都发生在请求发出
 * 之后，此时录音行可能已经落库并指向这个条目。无条件删条目会留下一条指向
 * 已删除条目的孤儿录音——列表里看不到宿主，转写线程也还在往里写。
 *
 * 因此先回查一次列表（客户端侧按 item_id 过滤，不改后端接口面）：只要有一条
 * 属于这个条目就保留条目，让用户能打开那条录音重试或删除。
 *
 * 回查本身失败时也选择「不删」：残留一个空条目可以手动删，而误删宿主是不可
 * 逆的——两害相权取其轻。
 */
async function discardMeetingItemUnlessRecorded(itemId: string): Promise<void> {
  let recorded = true
  try {
    const rows = await listMeetingRecordings(50)
    recorded = rows.some((row) => row.item_id === itemId)
  } catch {
    // 回查不了就当「可能已写成」，保留条目（见函数注释）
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
    // 录音记录没建起来才回滚；若其实已经写成（超时/断连），保留条目，
    // 否则会留下指向已删条目的孤儿录音。
    await discardMeetingItemUnlessRecorded(itemId)
    MessagePlugin.error(t('workbench.meeting.upload.failed'))
  } finally {
    submitting.value = false
  }
}

async function startMic() {
  if (starting.value) return
  starting.value = true
  failureReason.value = null
  const itemId = await createMeetingItem().catch(() => null)
  if (!itemId) {
    starting.value = false
    MessagePlugin.error(t('workbench.meeting.micFailed'))
    return
  }
  // 本地标记而不是读 micRecordingId：它可能还留着上一条已结束的录音 id，
  // 拿它当「这次是否建成」会让回滚判断失灵。
  let recordingCreated = false
  try {
    const result = await startMicRecording({
      item_id: itemId,
      title: title.value.trim() || undefined,
    })
    recordingCreated = true
    micRecordingId.value = result.recording.id
    emit('created', result.recording.id)
    await recorder.start()
  } catch {
    // 只有录音记录也没建起来时才回滚条目：若记录已建（失败的只是开麦），
    // 它仍挂在条目下，删条目会让那条记录失去宿主。
    if (!recordingCreated) await discardMeetingItem(itemId)
    MessagePlugin.error(t('workbench.meeting.micFailed'))
  } finally {
    starting.value = false
  }
}

async function stopMic() {
  if (stopping.value) return
  stopping.value = true
  const id = micRecordingId.value
  try {
    await recorder.stop()
  } finally {
    stopping.value = false
  }
  // 收尾成功（done）或某片失败但记录仍在时都进详情页：那里能看到已上传内容与重试入口
  if (id && (recorderState.value === 'done' || recorderState.value === 'failed')) {
    goDetail(id)
  }
}

function goDetail(id: string) {
  micRecordingId.value = null
  visible.value = false
  reset()
  void router.push({ name: 'workbenchMeetingDetail', params: { recordingId: id } })
}

function reset() {
  title.value = ''
  hotwords.value = ''
  language.value = 'zh'
  clearFile()
  failureReason.value = null
}

/** 录音中不允许关抽屉：关掉等于麦克风失去可视状态，用户会以为没在录。 */
function onClose() {
  if (recorderLive.value) {
    MessagePlugin.warning(t('workbench.meeting.rec.stopFirst'))
    return
  }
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
  if (!open) failureReason.value = null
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
  justify-content: flex-end;
  gap: var(--app-space-2);
  padding-top: var(--app-space-2);
}
</style>
