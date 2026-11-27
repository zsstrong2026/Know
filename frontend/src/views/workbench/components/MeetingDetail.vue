<template>
  <!--
    会议详情页（对齐原型 .detail-head / .player / .statebar / .tabs）。
  -->
  <section class="mdt">
    <header class="mdt-head">
      <t-button variant="text" shape="square" :aria-label="t('workbench.meeting.detail.back')" @click="emit('back')">
        <template #icon><t-icon name="chevron-left" size="18px" /></template>
      </t-button>
      <div class="mdt-title">
        <h2>{{ record?.title || t('workbench.item.untitled') }}</h2>
        <div class="mdt-meta">
          <span v-if="record" class="mdt-tag" :class="tagTone">
            {{ meetingStatusLabel(record.status, t) }}
          </span>
          <span v-if="record" class="mdt-meta-item">
            <t-icon :name="record.source === 'mic' ? 'microphone' : 'upload'" size="12px" />
            {{ t(`workbench.meeting.source.${record.source}`) }}
          </span>
          <span v-if="record" class="mdt-meta-item">{{ formatDate(record.created_at) }}</span>
          <span v-if="record" class="mdt-meta-item mono">{{ formatDuration(record.duration_ms) }}</span>
          <span v-if="speakerCount > 0" class="mdt-meta-item">
            {{ t('workbench.meeting.detail.speakers', { count: speakerCount }) }}
          </span>
        </div>
      </div>
    </header>

    <div v-if="loading && !record" class="mdt-loading">
      <t-loading :loading="true" size="small" />
      <span>{{ t('workbench.meeting.detail.loading') }}</span>
    </div>

    <div v-else-if="!record" class="mdt-empty">
      <t-icon name="error-circle" size="22px" />
      <span>{{ t('workbench.meeting.detail.notFound') }}</span>
    </div>

    <div v-else class="mdt-body">
      <!-- 状态条：转写中四步 / 部分完成缺片 / 失败重试 / 已取消 -->
      <div v-if="stateTone" class="mdt-statebar" :class="`is-${stateTone}`">
        <t-icon :name="stateTone === 'inflight' ? 'refresh' : 'error-circle'" size="15px" />
        <div class="mdt-state-text">
          <template v-if="record.status === 'transcribing' || record.status === 'summarizing'">
            <b>{{ t('workbench.meeting.detail.statebar.transcribing') }}</b>
            <div class="mdt-steps">
              <span class="mdt-step is-done">
                <span class="mdt-step-n">1</span>{{ t('workbench.meeting.detail.statebar.stages.upload') }}
              </span>
              <span class="mdt-step is-done">
                <span class="mdt-step-n">2</span>{{ t('workbench.meeting.detail.statebar.stages.preprocess') }}
              </span>
              <span class="mdt-step" :class="summarizing ? 'is-done' : 'is-now'">
                <span class="mdt-step-n">3</span>{{ t('workbench.meeting.detail.statebar.stages.transcribe') }}
              </span>
              <span class="mdt-step" :class="summarizing ? 'is-now' : ''">
                <span class="mdt-step-n">4</span>{{ t('workbench.meeting.detail.statebar.stages.summarize') }}
              </span>
            </div>
          </template>
          <template v-else-if="record.status === 'uploading' || record.status === 'queued' || record.status === 'preprocessing'">
            {{ meetingStatusLabel(record.status, t) }}
          </template>
          <template v-else-if="record.status === 'partial'">
            {{
              t('workbench.meeting.detail.statebar.partial', {
                slices: failedSliceNumbers,
                ranges: failedSliceRanges,
              })
            }}
          </template>
          <template v-else-if="record.status === 'failed'">
            <div>{{ record.error_message || t('workbench.meeting.failedNote') }}</div>
            <div class="mdt-state-sub">{{ t('workbench.meeting.detail.statebar.failedHint') }}</div>
          </template>
          <template v-else-if="record.status === 'cancelled'">
            {{ t('workbench.meeting.detail.statebar.cancelled') }}
          </template>
        </div>
        <div v-if="canRetry" class="mdt-state-right">
          <t-button
            size="small"
            variant="outline"
            :loading="retrying"
            @click="retry"
          >
            <template #icon><t-icon name="refresh" size="13px" /></template>
            {{ retryLabel }}
          </t-button>
        </div>
      </div>

      <!-- 音频临近过期：7 天内提醒一次，到期后纪要与时间轴仍在 -->
      <div v-if="audioExpiringSoon" class="mdt-statebar is-warn">
        <t-icon name="time" size="15px" />
        <div class="mdt-state-text">
          {{ t('workbench.meeting.detail.expiry.soon', { date: formatDate(record.audio_expires_at) }) }}
        </div>
      </div>

      <!-- 播放器：src 用带鉴权拉下来的 blob，<audio> 本身发不出 Authorization -->
      <div class="mdt-player">
        <button
          type="button"
          class="mdt-play"
          :disabled="!audioReady"
          :aria-label="playing ? t('workbench.meeting.detail.player.pause') : t('workbench.meeting.detail.player.play')"
          @click="togglePlay"
        >
          <t-icon :name="playing ? 'pause' : 'play'" size="16px" />
        </button>
        <div class="mdt-track">
          <div
            ref="barRef"
            class="mdt-bar"
            role="slider"
            tabindex="0"
            :aria-label="t('workbench.meeting.detail.player.seek')"
            :aria-valuemin="0"
            :aria-valuemax="Math.round(totalMs / 1000)"
            :aria-valuenow="Math.round(currentMs / 1000)"
            @click="seekByEvent"
            @keydown.left.prevent="nudge(-5000)"
            @keydown.right.prevent="nudge(5000)"
          >
            <i class="mdt-bar-fill" :style="{ width: `${progressPercent}%` }" />
            <span class="mdt-bar-knob" :style="{ left: `${progressPercent}%` }" />
          </div>
          <div class="mdt-times">
            <span class="mono">{{ formatMeetingTimestamp(currentMs) }}</span>
            <span class="mono">{{ formatMeetingTimestamp(totalMs) }}</span>
          </div>
          <div v-if="audioError" class="mdt-player-note">{{ audioError }}</div>
          <div v-else-if="audioLoading" class="mdt-player-note">{{ t('workbench.meeting.detail.player.loading') }}</div>
        </div>
        <div class="mdt-rates">
          <button
            v-for="rate in RATES"
            :key="rate"
            type="button"
            class="mdt-rate"
            :class="{ 'is-on': playbackRate === rate }"
            :disabled="!audioReady"
            @click="setRate(rate)"
          >
            {{ rate }}x
          </button>
        </div>
      </div>

      <!-- Tabs：本任务只实现时间轴；纪要 / 事项是 Task 16b 的占位 -->
      <t-tabs v-model="activeTab" class="mdt-tabs">
        <t-tab-panel value="summary" :label="t('workbench.meeting.detail.tabs.summary')">
          <!-- Task 16b -->
          <div class="mdt-placeholder">{{ t('workbench.meeting.detail.placeholder.summary') }}</div>
        </t-tab-panel>
        <t-tab-panel value="timeline" :label="t('workbench.meeting.detail.tabs.timeline')">
          <MeetingTimeline
            :segments="record.segments"
            :speaker-map="record.speaker_map"
            :slice-state="record.slice_state"
            :current-ms="currentMs"
            @seek="seekTo"
          />
        </t-tab-panel>
        <t-tab-panel value="actions" :label="t('workbench.meeting.detail.tabs.actions')">
          <!-- Task 16b -->
          <div class="mdt-placeholder">{{ t('workbench.meeting.detail.placeholder.actions') }}</div>
        </t-tab-panel>
      </t-tabs>
    </div>

    <!-- 隐藏的 <audio>：只是解码与时钟源，交互全部走上面的自绘播放条 -->
    <audio
      ref="audioRef"
      class="mdt-audio"
      :src="audioUrl || undefined"
      preload="metadata"
      @timeupdate="onTimeUpdate"
      @loadedmetadata="onLoadedMetadata"
      @play="playing = true"
      @pause="playing = false"
      @ended="playing = false"
    />
  </section>
</template>

<script setup lang="ts">
/**
 * 会议详情容器。
 *
 * 轮询：只有非终态才每 3 秒回源。ready / partial / failed / cancelled 都不会
 * 再自己变化，继续轮询只是白打接口。终态后立刻清定时器，等用户触发的重试
 * （重试接口返回新状态）会通过 refresh 重新把轮询拉起来。
 *
 * 音频：`<audio src>` 发不出 Authorization 头，而音频端点按属主鉴权，所以先
 * 用 axios 拉成 Blob 再 createObjectURL。代价是整段音频进内存、丢掉 Range，
 * 但 blob URL 在本地可 seek，拖动进度与点击跳播都不受影响。
 */
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import MeetingTimeline from './MeetingTimeline.vue'
import {
  fetchMeetingAudio,
  getMeetingRecording,
  meetingStatusLabel,
  retryMeetingRecording,
} from '@/api/workbench'
import { formatMeetingTimestamp, meetingSliceRanges } from '@/workbench/meeting-slice'
import type { MeetingRecording, MeetingStatus } from '@/types/workbench'

const props = defineProps<{
  recordingId: string
}>()

const emit = defineEmits<{
  /** 返回列表：路由跳转由父视图负责，详情页不自己 push */
  back: []
}>()

const POLL_MS = 3000

/** 终态：这些状态下服务端不会再推进，轮询可以停。 */
const TERMINAL: ReadonlySet<MeetingStatus> = new Set<MeetingStatus>([
  'ready',
  'partial',
  'failed',
  'cancelled',
])

/** 音频到期前多久开始提醒（7 天）。 */
const EXPIRY_WARN_MS = 7 * 24 * 60 * 60 * 1000

const RATES = [1, 1.5, 2] as const

const { t, locale } = useI18n()

const record = ref<MeetingRecording | null>(null)
const loading = ref(false)
const retrying = ref(false)
/**
 * 默认落在时间轴：纪要 / 事项两个 Tab 目前只有「Task 16b」占位，把默认页
 * 停在一个空壳上会让人以为详情页坏了。16b 补齐后改回 'summary' 即可。
 */
const activeTab = ref<'summary' | 'timeline' | 'actions'>('timeline')

const audioRef = ref<HTMLAudioElement | null>(null)
const barRef = ref<HTMLElement | null>(null)
const audioUrl = ref('')
const audioLoading = ref(false)
const audioError = ref('')
const currentMs = ref(0)
const totalMs = ref(0)
const playing = ref(false)
const playbackRate = ref<number>(1)

let timer: ReturnType<typeof setInterval> | null = null
/** 组件是否已销毁：迟到的异步结果不得再写状态、重启轮询。 */
let disposed = false
/** 请求代次：recordingId 换掉后，旧请求晚到不能把数据写回来。 */
let loadToken = 0

const tagTone = computed(() => {
  const status = record.value?.status
  if (status === 'ready') return 'is-green'
  if (status === 'partial') return 'is-amber'
  if (status === 'failed') return 'is-red'
  if (status === 'cancelled') return 'is-gray'
  return 'is-blue'
})

const stateTone = computed(() => {
  const status = record.value?.status
  if (status === 'transcribing' || status === 'summarizing') return 'inflight'
  if (status === 'uploading' || status === 'queued' || status === 'preprocessing') return 'inflight'
  if (status === 'partial') return 'warn'
  if (status === 'failed') return 'err'
  if (status === 'cancelled') return 'err'
  return ''
})

/** 说话人数量：speaker_map 的键数，没跑过说话人分离时为空。 */
const speakerCount = computed(() => Object.keys(record.value?.speaker_map ?? {}).length)

const audioReady = computed(() => !!audioUrl.value)

/**
 * 四步指示的当前位置。
 *
 * 后端没有给「预处理完成/开始转写」的独立事件，只有 transcribing → summarizing
 * 这一次跃迁；因此整理成两段：转写前把第 3 步点亮，进入 summarizing 后第 3 步
 * 算完成、第 4 步点亮。不按 slice_state 的 done/total 猜——那是片级进度，
 * 在转写开始前是 0、结束后不会变，拿它驱动步骤会闪。
 */
const summarizing = computed(() => record.value?.status === 'summarizing')

const failedSliceNumbers = computed(() => {
  const failed = record.value?.slice_state?.failed ?? []
  // 后端片号从 0 起，文案里给人看的是从 1 起
  return failed.map((n) => n + 1).join(', ')
})

const failedSliceRanges = computed(() =>
  meetingSliceRanges(record.value?.slice_state)
    .map((range) => range.label)
    .join(', '),
)

/** 部分完成重试第一个失败片；失败态整单重试。 */
const canRetry = computed(() => {
  const status = record.value?.status
  if (status === 'failed') return true
  return status === 'partial' && (record.value?.slice_state?.failed?.length ?? 0) > 0
})

const retryLabel = computed(() =>
  record.value?.status === 'partial'
    ? t('workbench.meeting.detail.statebar.retrySlice')
    : t('workbench.meeting.detail.statebar.retry'),
)

/** 距到期不足 7 天：还没过期且确实给了时间。 */
const audioExpiringSoon = computed(() => {
  const raw = record.value?.audio_expires_at
  if (!raw) return false
  const expires = new Date(raw).getTime()
  if (!Number.isFinite(expires)) return false
  const left = expires - Date.now()
  return left > 0 && left <= EXPIRY_WARN_MS
})

const progressPercent = computed(() => {
  if (totalMs.value <= 0) return 0
  return Math.min(100, Math.max(0, (currentMs.value / totalMs.value) * 100))
})

function formatDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return '—'
  return formatMeetingTimestamp(ms)
}

function formatDate(raw?: string | null): string {
  if (!raw) return ''
  const time = new Date(raw)
  if (!Number.isFinite(time.getTime())) return ''
  return time.toLocaleDateString(locale.value, { month: 'numeric', day: 'numeric' })
}

/** 只在该记录的终态之外轮询；进终态就停，重试会把它重新拉起来。 */
function syncPolling() {
  const status = record.value?.status
  if (!status || TERMINAL.has(status)) {
    stopPolling()
    return
  }
  startPolling()
}

function startPolling() {
  if (timer !== null) return
  timer = setInterval(() => {
    void load(true)
  }, POLL_MS)
}

function stopPolling() {
  if (timer === null) return
  clearInterval(timer)
  timer = null
}

async function load(silent = false) {
  const token = ++loadToken
  if (!silent) loading.value = true
  try {
    const rec = await getMeetingRecording(props.recordingId)
    if (token !== loadToken || disposed) return
    record.value = rec
    syncPolling()
  } catch {
    if (token === loadToken && !disposed && !silent) {
      record.value = null
      MessagePlugin.error(t('workbench.meeting.detail.loadFailed'))
    }
  } finally {
    if (!silent && token === loadToken && !disposed) loading.value = false
  }
}

/** 拉音频字节；失败只提示「音频不可用」，文字与时间轴仍可看。 */
async function loadAudio() {
  releaseAudio()
  const id = props.recordingId
  audioLoading.value = true
  try {
    const blob = await fetchMeetingAudio(id)
    // id 已换 / 已销毁：丢弃这次结果，避免把上一条的音频播出来
    if (disposed || props.recordingId !== id) return
    audioUrl.value = URL.createObjectURL(blob)
    audioError.value = ''
    // src 由模板绑定，这里只把速率补回去：换 src 会把 playbackRate 重置为 1
    const el = audioRef.value
    if (el) el.playbackRate = playbackRate.value
  } catch {
    if (disposed || props.recordingId !== id) return
    audioError.value = t('workbench.meeting.detail.player.unavailable')
  } finally {
    if (!disposed && props.recordingId === id) audioLoading.value = false
  }
}

function releaseAudio() {
  const el = audioRef.value
  if (el) {
    el.pause()
    el.removeAttribute('src')
    el.load()
  }
  if (audioUrl.value) {
    URL.revokeObjectURL(audioUrl.value)
    audioUrl.value = ''
  }
  playing.value = false
  currentMs.value = 0
  totalMs.value = 0
  audioError.value = ''
}

function onTimeUpdate() {
  const el = audioRef.value
  if (!el) return
  currentMs.value = el.currentTime * 1000
}

function onLoadedMetadata() {
  const el = audioRef.value
  if (!el) return
  totalMs.value = Number.isFinite(el.duration) ? el.duration * 1000 : 0
}

async function togglePlay() {
  const el = audioRef.value
  if (!el || !audioReady.value) return
  if (el.paused) {
    try {
      await el.play()
    } catch {
      // 自动播放策略或解码失败：状态槽已经由 play/pause 事件维护，这里不重复报错
    }
  } else {
    el.pause()
  }
}

function setRate(rate: number) {
  playbackRate.value = rate
  const el = audioRef.value
  if (el) el.playbackRate = rate
}

/** 点击轨道：按比例换算成毫秒，先暂停不必要——直接改 currentTime 即可。 */
function seekByEvent(event: MouseEvent) {
  const bar = barRef.value
  if (!bar) return
  const rect = bar.getBoundingClientRect()
  if (rect.width <= 0) return
  const ratio = Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width))
  const target = totalMs.value > 0 ? ratio * totalMs.value : 0
  seekTo(target)
}

function nudge(deltaMs: number) {
  seekTo(currentMs.value + deltaMs)
}

/**
 * 跳播：时间轴的点击与纪要里的时间点最终都走这里。
 *
 * 超范围按 0..totalMs 夹住；还没拿到时长（metadata 未到）时仍允许设
 * currentTime——浏览器会自己夹到合法范围。
 */
function seekTo(ms: number) {
  const el = audioRef.value
  if (!el) return
  const upper = totalMs.value > 0 ? totalMs.value : el.duration * 1000
  const target = Math.min(Math.max(0, ms), Number.isFinite(upper) && upper > 0 ? upper : ms)
  el.currentTime = target / 1000
  currentMs.value = target
}

async function retry() {
  const rec = record.value
  if (!rec || retrying.value) return
  retrying.value = true
  try {
    const scope =
      rec.status === 'partial' && (rec.slice_state?.failed?.length ?? 0) > 0
        ? (`slice:${rec.slice_state!.failed[0]}` as const)
        : undefined
    const next = await retryMeetingRecording(rec.id, scope)
    record.value = next
    // 服务端已回到非终态：立刻恢复轮询，用户不必手动刷新
    syncPolling()
    MessagePlugin.success(t('workbench.meeting.detail.statebar.retryQueued'))
  } catch {
    MessagePlugin.error(t('workbench.meeting.detail.statebar.retryFailed'))
  } finally {
    retrying.value = false
  }
}

/**
 * 换 recordingId：清掉上一条的全部本地状态（包括音频 blob 与轮询），
 * 再重新拉。`WorkbenchLayout` 的 RouterView 不带 key，进出详情可能复用实例。
 */
watch(
  () => props.recordingId,
  (id) => {
    if (disposed) return
    loadToken += 1
    stopPolling()
    releaseAudio()
    record.value = null
    loading.value = false
    if (id) {
      void load()
      void loadAudio()
    }
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  disposed = true
  loadToken += 1
  stopPolling()
  releaseAudio()
})

/** 供 Task 16b 的纪要/事项 Tab 跳播；暴露当前播放位置给需要联动的地方。 */
defineExpose({
  seekTo,
  currentMs,
})
</script>

<style lang="less" scoped>
.mdt {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  /* 详情直接挂在 workbench-main 下（没有列表页的 .wb-page 包裹），内边距自己补 */
  padding: var(--app-space-5) var(--app-space-6) 0;
  overflow: hidden;
}

.mdt-head {
  display: flex;
  align-items: flex-start;
  gap: var(--app-space-2);
  padding: 0 0 var(--app-space-3);
}

.mdt-title {
  min-width: 0;
  flex: 1;

  h2 {
    margin: 0;
    font-size: var(--app-text-3xl);
    font-weight: 600;
    line-height: 1.3;
    color: var(--td-text-color-primary);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
}

.mdt-meta {
  margin-top: 6px;
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.mdt-meta-item {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.mono {
  font-variant-numeric: tabular-nums;
}

.mdt-tag {
  display: inline-flex;
  align-items: center;
  padding: 2px 7px;
  border-radius: var(--app-radius-pill);
  font-size: var(--app-text-2xs);
  font-weight: 500;
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);

  &.is-green {
    background: var(--td-success-color-1);
    color: var(--td-success-color-7);
  }

  &.is-blue {
    background: var(--td-brand-color-1);
    color: var(--td-brand-color-7);
  }

  &.is-amber {
    background: var(--td-warning-color-1);
    color: var(--td-warning-color-7);
  }

  &.is-red {
    background: var(--td-error-color-1);
    color: var(--td-error-color-7);
  }
}

.mdt-loading,
.mdt-empty {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-2);
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

.mdt-body {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow-y: auto;
  padding-bottom: var(--app-space-6);
}

/* 原型 .statebar */
.mdt-statebar {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  margin-bottom: var(--app-space-3);
  padding: 10px 12px;
  border-radius: var(--app-radius-md);
  font-size: var(--app-text-sm);
  line-height: 1.7;
  border: 1px solid transparent;

  &.is-inflight {
    background: var(--td-brand-color-1);
    border-color: var(--td-brand-color-3);
    color: var(--td-brand-color-7);
  }

  &.is-warn {
    background: var(--td-warning-color-1);
    border-color: var(--td-warning-color-3);
    color: var(--td-warning-color-7);
  }

  &.is-err {
    background: var(--td-error-color-1);
    border-color: var(--td-error-color-3);
    color: var(--td-error-color-7);
  }
}

.mdt-state-text {
  flex: 1;
  min-width: 0;
}

.mdt-state-sub {
  margin-top: 3px;
  opacity: 0.8;
  font-size: var(--app-text-xs);
}

.mdt-state-right {
  flex: none;
}

.mdt-steps {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 8px;
  flex-wrap: wrap;
}

.mdt-step {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);

  &.is-done {
    color: var(--td-brand-color-7);
  }

  &.is-now {
    color: var(--td-text-color-primary);
    font-weight: 500;
  }
}

.mdt-step-n {
  width: 15px;
  height: 15px;
  display: grid;
  place-items: center;
  border-radius: 50%;
  border: 1.5px solid var(--td-component-stroke);
  font-size: 9px;
}

.mdt-step.is-done .mdt-step-n {
  background: var(--td-brand-color);
  border-color: var(--td-brand-color);
  color: #fff;
}

.mdt-step.is-now .mdt-step-n {
  border-color: var(--td-brand-color);
  color: var(--td-brand-color-7);
}

/* 原型 .player */
.mdt-player {
  display: flex;
  align-items: center;
  gap: var(--app-space-3);
  margin-bottom: var(--app-space-4);
  padding: 10px 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-secondarycontainer);
}

.mdt-play {
  width: 36px;
  height: 36px;
  flex: none;
  display: grid;
  place-items: center;
  border-radius: 50%;
  background: var(--td-brand-color);
  color: #fff;

  &:hover:not(:disabled) {
    filter: brightness(1.05);
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.mdt-track {
  flex: 1;
  min-width: 0;
}

.mdt-bar {
  position: relative;
  height: 6px;
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-container);
  cursor: pointer;

  &:focus-visible {
    outline: 2px solid var(--td-brand-color-4);
    outline-offset: 3px;
  }
}

.mdt-bar-fill {
  position: absolute;
  left: 0;
  top: 0;
  bottom: 0;
  border-radius: var(--app-radius-pill);
  background: var(--td-brand-color);
}

.mdt-bar-knob {
  position: absolute;
  top: 50%;
  width: 11px;
  height: 11px;
  border-radius: 50%;
  background: var(--td-bg-color-container);
  border: 2px solid var(--td-brand-color-7);
  transform: translate(-50%, -50%);
}

.mdt-times {
  display: flex;
  justify-content: space-between;
  margin-top: 3px;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.mdt-player-note {
  margin-top: 3px;
  font-size: var(--app-text-2xs);
  color: var(--td-warning-color-7);
}

.mdt-rates {
  flex: none;
  display: flex;
  gap: 4px;
}

.mdt-rate {
  min-width: 32px;
  height: 24px;
  padding: 0 6px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container);
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);

  &.is-on {
    border-color: var(--td-brand-color);
    background: var(--td-brand-color-1);
    color: var(--td-brand-color-7);
    font-weight: 600;
  }

  &:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }
}

.mdt-tabs {
  flex: 1;
  min-height: 0;
}

.mdt-placeholder {
  padding: 40px 0;
  text-align: center;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

.mdt-audio {
  display: none;
}
</style>
