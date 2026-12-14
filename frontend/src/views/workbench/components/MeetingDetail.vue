<template>
  <!--
    会议详情页（对齐原型 .detail-head / .player / .statebar / .tabs）。
  -->
  <section class="mdt">
    <header class="mdt-head">
      <t-button
        class="mdt-back"
        variant="outline"
        shape="square"
        size="small"
        :aria-label="t('workbench.meeting.detail.back')"
        @click="emit('back')"
      >
        <template #icon><t-icon name="chevron-left" size="16px" /></template>
      </t-button>
      <div class="mdt-title">
        <!-- 标题即点即改：空标题显示「未命名回声」占位，点击或聚焦进入内联编辑 -->
        <input
          v-if="titleEditing"
          ref="titleInputRef"
          v-model="titleDraft"
          class="mdt-title-input"
          :placeholder="t('workbench.meeting.untitled')"
          :aria-label="t('workbench.meeting.rename')"
          :disabled="titleSaving"
          maxlength="200"
          @blur="commitTitle"
          @keydown.enter.prevent="commitTitle"
          @keydown.esc.prevent="cancelTitleEdit"
        />
        <h2 v-else>
          <button
            type="button"
            class="mdt-title-btn"
            :class="{ 'is-placeholder': !record?.title }"
            :title="t('workbench.meeting.rename')"
            :aria-label="t('workbench.meeting.rename')"
            @click="startTitleEdit"
          >
            {{ record?.title || t('workbench.meeting.untitled') }}
          </button>
        </h2>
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
      <!-- 导出与同步是两个独立按钮（spec §6.5）：分开才能避免「只想导出却顺手写了事项」。
           位置对齐原型：两者并排放在详情页头部右侧。 -->
      <div v-if="record" class="mdt-actions">
        <t-button size="small" variant="outline" :disabled="!canExport" @click="exportOpen = true">
          <template #icon><t-icon name="file-paste" size="13px" /></template>
          {{ t('workbench.meeting.detail.export.entry') }}
        </t-button>
        <t-button
          size="small"
          variant="outline"
          :disabled="!hasActionItems"
          @click="openSyncConfirm"
        >
          <template #icon><t-icon name="task" size="13px" /></template>
          {{ t('workbench.meeting.detail.actions.sync') }}
        </t-button>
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
            <div v-if="summaryFailed" class="mdt-state-sub">
              {{ t('workbench.meeting.detail.statebar.error.summaryFailed') }}
            </div>
          </template>
          <template v-else-if="record.status === 'ready' && summaryFailed">
            <div>{{ t('workbench.meeting.detail.statebar.error.summaryFailed') }}</div>
          </template>
          <template v-else-if="record.status === 'failed'">
            <div>{{ failedHeadline }}</div>
          </template>
          <template v-else-if="record.status === 'cancelled'">
            {{ t('workbench.meeting.detail.statebar.cancelled') }}
          </template>
        </div>
        <div v-if="canRetrySlices || canRetrySummary || canRetryFailed" class="mdt-state-right mdt-state-actions">
          <t-button
            v-if="canRetrySlices"
            size="small"
            variant="outline"
            :loading="retrying"
            @click="retry('slice')"
          >
            <template #icon><t-icon name="refresh" size="13px" /></template>
            {{ t('workbench.meeting.detail.statebar.retrySlice') }}
          </t-button>
          <t-button
            v-if="canRetrySummary"
            size="small"
            variant="outline"
            :loading="retrying"
            @click="retry('summary')"
          >
            <template #icon><t-icon name="refresh" size="13px" /></template>
            {{ t('workbench.meeting.detail.statebar.retrySummary') }}
          </t-button>
          <t-button
            v-if="canRetryFailed"
            size="small"
            variant="outline"
            :loading="retrying"
            @click="retry(failedRetryScope)"
          >
            <template #icon><t-icon name="refresh" size="13px" /></template>
            {{ t('workbench.meeting.detail.statebar.retry') }}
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
          <!-- 声浪：96 根柱，播放头之前的柱子加深（原型 .pwave） -->
          <div class="mdt-wave" aria-hidden="true">
            <i
              v-for="(height, index) in waveBars"
              :key="index"
              :class="{ 'is-past': isWavePast(index) }"
              :style="{ height: `${height}%` }"
            />
          </div>
          <div
            ref="barRef"
            class="mdt-bar"
            role="slider"
            tabindex="0"
            :aria-label="t('workbench.meeting.detail.player.seek')"
            :aria-valuemin="0"
            :aria-valuemax="Math.round(displayTotalMs / 1000)"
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
            <span class="mono">{{ formatMeetingTimestamp(displayTotalMs) }}</span>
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

      <!-- 主区（Tab）与右栏（说话人 / 来源）两列；窄屏时右栏落到下方 -->
      <div class="mdt-grid">
        <div class="mdt-main">
          <!-- 详情页签：下划线式，转写 / 事项带计数（原型 .dtabs） -->
          <div class="mdt-tabs" role="tablist">
            <button
              v-for="tab in detailTabs"
              :key="tab.value"
              type="button"
              class="mdt-tab"
              :class="{ 'is-on': activeTab === tab.value }"
              role="tab"
              :aria-selected="activeTab === tab.value"
              @click="activeTab = tab.value"
            >
              {{ tab.label }}
              <span v-if="tab.count" class="mdt-tab-n">{{ tab.count }}</span>
            </button>
          </div>
          <div class="mdt-tabbody">
            <MeetingSummary
              v-show="activeTab === 'summary'"
              :record="record"
              :summary="record.summary ?? null"
              @seek="seekTo"
              @show-actions="activeTab = 'actions'"
            />
            <MeetingTimeline
              v-show="activeTab === 'timeline'"
              :segments="record.segments"
              :speaker-map="record.speaker_map"
              :slice-state="record.slice_state"
              :duration-ms="record.duration_ms"
              :current-ms="currentMs"
              @seek="seekTo"
            />
            <MeetingActions
              v-show="activeTab === 'actions'"
              ref="actionsRef"
              :record="record"
              :linked-doc-title="linkedDocTitle"
              @seek="seekTo"
              @synced="onActionsSynced"
            />
            <MeetingEchoWall v-show="activeTab === 'echo'" :record="record" />
          </div>
        </div>

        <div class="mdt-side">
          <MeetingSidePanel
            :record="record"
            @seek="seekTo"
            @updated="onRecordUpdated"
            @recompute-started="syncPolling"
          />
        </div>
      </div>
    </div>

    <MeetingExportDialog
      v-if="record"
      v-model:visible="exportOpen"
      :record="record"
      @exported="onExported"
    />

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
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import MeetingTimeline from './MeetingTimeline.vue'
import MeetingSummary from './MeetingSummary.vue'
import MeetingActions from './MeetingActions.vue'
import MeetingEchoWall from './MeetingEchoWall.vue'
import MeetingSidePanel from './MeetingSidePanel.vue'
import MeetingExportDialog from './MeetingExportDialog.vue'
import {
  fetchMeetingAudio,
  fetchMeetingWaveform,
  getMeetingRecording,
  getWorkbenchItem,
  meetingStatusLabel,
  renameMeetingRecording,
  retryMeetingRecording,
} from '@/api/workbench'
import {
  MEETING_ERR_AUDIO_TOO_LARGE,
  MEETING_ERR_LOCAL_FILE_UNREADABLE,
  MEETING_ERR_SUMMARY_FAILED,
  MEETING_ERR_UNSUPPORTED_FORMAT,
  formatMeetingTimestamp,
  meetingErrorHintKey,
  meetingSliceRanges,
} from '@/workbench/meeting-slice'
import { buildMeetingSpeakerRows } from '@/workbench/meeting-speakers'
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
 * 默认落在纪要：录音转写的主要产出就是纪要，时间轴是「回听核对」时的第二落点。
 * （16a 期间纪要与事项还是占位，才临时默认到时间轴。）
 */
const activeTab = ref<'summary' | 'timeline' | 'actions'>('summary')

/** 导出弹窗；只有转写成功的记录才给入口（failed / 转写中没有可导出的正文）。 */
const exportOpen = ref(false)
/**
 * 关联文档标题。
 *
 * 会议记录自带一个 kind=meeting 的容器条目（新建时创建，正文是录音元数据），
 * 它不算「关联文档」——导出/同步写到它上面没有意义。只有 item_id 指向别的
 * 形态（用户把会议挂到普通文档上）时才展示「同时写入关联文档」。
 */
const linkedDocTitle = ref('')
/** 「包含事项」导出完成后要接着打开同步确认，靠这个句柄拉起子组件的弹窗。 */
const actionsRef = ref<{ openConfirm: () => void } | null>(null)

/**
 * 标题内联编辑。
 *
 * 空标题也允许保存（后端会存空串，界面回落到「未命名回声」）：这是用户
 * 清空一条取错名字的记录的正当需求，不该被输入校验挡住。
 */
const titleEditing = ref(false)
const titleDraft = ref('')
const titleSaving = ref(false)
const titleInputRef = ref<HTMLInputElement | null>(null)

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
/** 关联文档标题是否已尝试加载：轮询期间不必重复取。 */
let linkedLoaded = false
/** 请求代次：recordingId 换掉后，旧请求晚到不能把数据写回来。 */
let loadToken = 0
/**
 * 待落地的跳播目标（毫秒）。
 *
 * 用户可能在音频还没加载完时点时间轴（尤其是 blob 刚换、metadata 未到）；
 * 那时写 `currentTime` 不生效，先存这里，等 `loadedmetadata` 再设。
 */
let pendingSeekMs: number | null = null
/**
 * 是否正在跑「Infinity 时长」修复。
 *
 * 修复会把 `currentTime` 设成 1e101 再回 0，这期间的 timeupdate 报的是天文数字，
 * 不能写进 `currentMs`，否则进度条会瞬间冲到 100% 再跳回 0。
 */
let resolvingDuration = false
/** 修复只跑一次/源：同一条 webm 再触发 loadedmetadata 也不重复跑。 */
let durationFixDone = false
/** durationchange / seeked 监听器的解绑函数；`releaseAudio` 必须清掉。 */
let detachDurationFix: (() => void) | null = null

const tagTone = computed(() => {
  const rec = record.value
  const status = rec?.status
  // 转写成功但纪要失败：状态条已经转 warn，标签继续绿会让同一屏出现两种说法。
  // 直接读 record 而不引 summaryFailed：后者在本文件更靠后声明，向前引用会被
  // no-use-before-define 拦下。
  if (rec && rec.status !== 'failed' && rec.error_code === MEETING_ERR_SUMMARY_FAILED) return 'is-amber'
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
  if (status === 'failed' || status === 'cancelled') return 'err'
  // 转写成功但纪要失败是终态 ready/partial + error_code=summary_failed：
  // 状态本身不是错误，但用户需要看到「纪要没生成」与重跑入口。
  if (summaryFailed.value || status === 'partial') return 'warn'
  return ''
})

/**
 * 说话人数量：与右侧栏同一份行集（`buildMeetingSpeakerRows`）。
 *
 * 只数 `speaker_map` 的键会少算：没跑过说话人分离、或映射缺一条时，时间轴里
 * 明明有人，头部却说「1 位说话人」；两处口径必须一致，否则用户不知道该信哪个。
 */
const speakerCount = computed(() => buildMeetingSpeakerRows(record.value).length)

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

/**
 * 纪要失败但转写还在：状态停在 ready/partial，只有 error_code 说明问题。
 *
 * 排除 failed：`runSummaryOnly` 在「没有可用转写」时也会写 summary_failed，
 * 那时整条记录是失败的，只重跑摘要必然再失败一次，不能给「重跑摘要」按钮。
 */
const summaryFailed = computed(() => {
  const rec = record.value
  if (!rec || rec.status === 'failed') return false
  return rec.error_code === MEETING_ERR_SUMMARY_FAILED
})

/**
 * 失败态的头部文案按 error_code 分流。
 *
 * 后端只给稳定错误码 + 一句面向开发者的 error_message；直接展示原文会让用户
 * 看到英文堆栈。认不出的码退回 error_message（至少是服务端的真实描述），
 * 再退回通用「转写失败」。
 *
 * summary_failed 单独处理：它在「转写成功、纪要失败」时是 ready/partial，
 * 文案是「可只重跑摘要」；但 `runSummaryOnly` 发现没有转写时会把状态落到
 * failed，这时说「转写已完成」就是假的，退回 error_message 更诚实。
 */
const failedHeadline = computed(() => {
  const rec = record.value
  if (!rec) return ''
  if (rec.error_code === MEETING_ERR_SUMMARY_FAILED) {
    return rec.error_message || t('workbench.meeting.failedNote')
  }
  const key = meetingErrorHintKey(rec.error_code)
  if (key) return t(key)
  return rec.error_message || t('workbench.meeting.failedNote')
})

const failedSliceNumbers = computed(() => {
  const failed = record.value?.slice_state?.failed ?? []
  // 后端片号从 0 起，文案里给人看的是从 1 起
  return failed.map((n) => n + 1).join(', ')
})

const failedSliceRanges = computed(() =>
  meetingSliceRanges(record.value?.slice_state, record.value?.duration_ms ?? 0)
    .map((range) => range.label)
    .join(', '),
)

/**
 * 本次会话已经点过重试的片号。
 *
 * 后端重试接口会先把记录推回 queued，成功返回后按钮就消失了；但如果那片又
 * 失败（记录回到 partial），再点一次会重新打同一个 `slice:N`。记下已试过的
 * 片号，让连续点击依次覆盖所有失败片，而不是在原地打转。
 */
const attemptedSlices = ref<Set<number>>(new Set())

/** partial 下可重试的下一片；全都试过就回到第一个（引擎恢复后仍值得再试）。 */
const nextFailedSlice = computed<number | null>(() => {
  const failed = record.value?.slice_state?.failed ?? []
  if (failed.length === 0) return null
  const fresh = failed.find((index) => !attemptedSlices.value.has(index))
  return fresh ?? failed[0]
})

const canRetrySlices = computed(
  () => record.value?.status === 'partial' && (record.value?.slice_state?.failed?.length ?? 0) > 0,
)

/** 只重跑纪要：转写已在，失败的是摘要。 */
const canRetrySummary = computed(() => summaryFailed.value)

/**
 * 失败态是否给「重试」按钮。
 *
 * unsupported_format / audio_too_large / local_file_unreadable 三种码重试也不会
 * 变（换文件 / 换小文件 / 重传才有用），后端 meetingErrorCode 的注释也是这个
 * 口径：只对「引擎不可用」这一档显示重试。其余码（含空串、认不出的新码）
 * 仍给整单重试——第一次失败没带码时，让用户无处可点更糟。
 */
const NON_RETRYABLE_FAILED_CODES: ReadonlySet<string> = new Set([
  MEETING_ERR_UNSUPPORTED_FORMAT,
  MEETING_ERR_AUDIO_TOO_LARGE,
  MEETING_ERR_LOCAL_FILE_UNREADABLE,
])

const canRetryFailed = computed(() => {
  const rec = record.value
  if (!rec || rec.status !== 'failed') return false
  return !NON_RETRYABLE_FAILED_CODES.has(rec.error_code)
})

/** 失败态一律整单重跑（不传 scope），免得把整条失败只重跑了一片。 */
const failedRetryScope = 'whole' as const

/** 距到期不足 7 天：还没过期且确实给了时间。 */
const audioExpiringSoon = computed(() => {
  const raw = record.value?.audio_expires_at
  if (!raw) return false
  const expires = new Date(raw).getTime()
  if (!Number.isFinite(expires)) return false
  const left = expires - Date.now()
  return left > 0 && left <= EXPIRY_WARN_MS
})

/**
 * 展示用的总时长。
 *
 * 麦克风录音是逐段拼接的裸 `audio/webm`，Chrome 解出 `duration === Infinity`
 * （或 NaN），元素自己报不出总长；这一段时间轴的「总长」用后端的 `duration_ms`
 * 顶上，用户看到的永远是一个真实数字，而不是 Infinity / NaN。
 */
const displayTotalMs = computed(() => {
  if (totalMs.value > 0) return totalMs.value
  const backend = record.value?.duration_ms ?? 0
  return Number.isFinite(backend) && backend > 0 ? backend : 0
})

const progressPercent = computed(() => {
  if (displayTotalMs.value <= 0) return 0
  return Math.min(100, Math.max(0, (currentMs.value / displayTotalMs.value) * 100))
})

// ---- 声浪：优先用后端算出的真实峰值，拿不到时回落到确定性伪波形 ----
/** 柱子数量：与原型 .pwave 一致 96 根 */
const WAVE_BARS = 96

/** 后端返回的 0..1 峰值（600 桶）；空数组表示当前没有可用峰值 */
const wavePeaks = ref<number[]>([])

const waveBars = computed(() => {
  const real = wavePeaks.value
  if (real.length > 0) {
    // 真实峰值：按柱子数重采样，每根取所在区间的最大值
    return Array.from({ length: WAVE_BARS }, (_, index) => {
      const start = Math.floor((index / WAVE_BARS) * real.length)
      const end = Math.max(start + 1, Math.floor(((index + 1) / WAVE_BARS) * real.length))
      let peak = 0
      for (let i = start; i < end && i < real.length; i += 1) {
        peak = Math.max(peak, real[i])
      }
      return Math.round(10 + peak * 86)
    })
  }

  // 回落：由记录 id 派生的伪波形，同一段录音每次进来形状一致
  const rec = record.value
  const seed = `${rec?.id ?? ''}:${rec?.duration_ms ?? 0}`
  let hash = 2166136261
  for (let i = 0; i < seed.length; i += 1) {
    hash ^= seed.charCodeAt(i)
    hash = Math.imul(hash, 16777619)
  }
  const rand = (index: number) => {
    let h = hash ^ Math.imul(index + 1, 2654435761)
    h = Math.imul(h ^ (h >>> 13), 1274126177)
    return ((h ^ (h >>> 16)) >>> 0) / 4294967295
  }
  return Array.from({ length: WAVE_BARS }, (_, index) => {
    // 正弦包络让中段高、首尾低，看起来像一段真实录音
    const envelope = 0.55 + 0.45 * Math.sin(((index + 1) / WAVE_BARS) * Math.PI)
    return Math.round(14 + (0.35 + rand(index) * 0.65) * envelope * 80)
  })
})

/** 拉一次真实峰值；失败（音频已清理 / 后端未升级）就静默回落 */
async function loadWaveform(id: string) {
  try {
    wavePeaks.value = await fetchMeetingWaveform(id)
  } catch {
    wavePeaks.value = []
  }
}

watch(
  () => record.value?.id ?? '',
  (id) => {
    wavePeaks.value = []
    if (id) void loadWaveform(id)
  },
  { immediate: true },
)

/** 播放头是否已经越过某根柱子：与进度条同一口径 */
function isWavePast(index: number): boolean {
  const total = displayTotalMs.value
  if (!total) return false
  return ((index + 1) / WAVE_BARS) * total <= currentMs.value
}

/** 有转写与纪要才有可导出的正文；failed / 转写中只给重试入口。 */
const canExport = computed(() => {
  const rec = record.value
  if (!rec) return false
  if (rec.status !== 'ready' && rec.status !== 'partial') return false
  return Boolean(rec.summary) || (rec.segments?.length ?? 0) > 0
})

/** 头部「同步事项」入口是否可用：与事项 Tab 同一份数据源。 */
const hasActionItems = computed(() => (record.value?.summary?.actionItems?.length ?? 0) > 0)

/**
 * 详情页签：纪要 / 转写 / 事项 / 回音壁。
 *
 * 原型里转写与事项后面带计数徽标，这里用同一份数据算：
 * 转写 = 片段数，事项 = 纪要抽出的待办数。
 */
const detailTabs = computed(() => {
  const rec = record.value
  return [
    { value: 'summary' as const, label: t('workbench.meeting.detail.tabs.summary'), count: 0 },
    {
      value: 'timeline' as const,
      label: t('workbench.meeting.detail.tabs.timeline'),
      count: rec?.segments?.length ?? 0,
    },
    {
      value: 'actions' as const,
      label: t('workbench.meeting.detail.tabs.actions'),
      count: rec?.summary?.actionItems?.length ?? 0,
    },
    { value: 'echo' as const, label: t('workbench.meeting.detail.tabs.echo'), count: 0 },
  ]
})

/**
 * 头部「同步事项」：先切到事项 Tab 再拉起确认弹窗。
 *
 * 子组件（MeetingActions）只在事项 Tab 挂载，直接调用 ref 会是 null；
 * 切 Tab 后等一个 tick 再调它的 openConfirm，弹窗与列表页入口完全同一套。
 */
function openSyncConfirm() {
  if (!hasActionItems.value) return
  activeTab.value = 'actions'
  void nextTick(() => actionsRef.value?.openConfirm())
}

/** 侧栏改名成功：用服务端返回的记录直接覆盖，不额外回源一次。 */
function onRecordUpdated(next: MeetingRecording) {
  if (disposed) return
  record.value = next
  syncPolling()
}

/** 进入标题编辑：草稿取当前标题，随后聚焦并全选，方便直接输入新名字。 */
function startTitleEdit() {
  if (!record.value || titleSaving.value) return
  titleDraft.value = record.value.title ?? ''
  titleEditing.value = true
  void nextTick(() => {
    titleInputRef.value?.focus()
    titleInputRef.value?.select()
  })
}

function cancelTitleEdit() {
  titleEditing.value = false
  titleDraft.value = ''
}

/**
 * 提交标题。
 *
 * 失焦与回车都会走到这里，所以必须自己判「无变化」早退：否则点开又点走也会
 * 打一次写请求，列表里的 updated_at 跟着无谓地刷新。
 * 失败只提示、不退出编辑态之外的其他状态：用户改的名字还在输入框里。
 */
async function commitTitle() {
  if (!titleEditing.value || titleSaving.value) return
  const id = record.value?.id
  if (!id) return
  const next = titleDraft.value.trim()
  if (next === (record.value?.title ?? '')) {
    cancelTitleEdit()
    return
  }
  titleSaving.value = true
  try {
    const updated = await renameMeetingRecording(id, next)
    if (disposed) return
    record.value = updated
    titleEditing.value = false
    titleDraft.value = ''
  } catch {
    if (!disposed) MessagePlugin.error(t('workbench.meeting.renameFailed'))
  } finally {
    if (!disposed) titleSaving.value = false
  }
}

/**
 * 同步事项后回源一次。
 *
 * 事项页消费暂存是异步的（要等数据视图就绪），这里只是把本条记录的最新
 * 状态取回来——会议记录本身不会因同步而变化，回源是为了把「刚离开又返回」
 * 期间可能错过的轮询结果补齐。
 */
function onActionsSynced() {
  void load(true)
}

/**
 * 导出完成。
 *
 * 「包含事项」勾了就在这里接着拉起同步确认弹窗：用户明确表示要把事项也带上，
 * 再让他自己回事项 Tab 点一次是多余的一步；弹窗仍是同一个确认流程。
 */
function onExported(_itemId: string, wantActions: boolean) {
  if (!wantActions) return
  activeTab.value = 'actions'
  // 子组件在 Tab 切换后才挂载，等一个 tick 再调它的 openConfirm
  void nextTick(() => actionsRef.value?.openConfirm())
}

/** 关联文档标题：只有条目不是会议容器时才取，失败静默（侧栏少一行不影响主流程）。 */
async function loadLinkedDocTitle(itemId: string) {
  linkedDocTitle.value = ''
  if (!itemId) return
  try {
    const item = await getWorkbenchItem(itemId)
    if (disposed) return
    linkedDocTitle.value = item.kind === 'meeting' ? '' : item.title
  } catch {
    // 条目可能已被删除：没有关联文档就不显示那一行
  }
}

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
    // 关联文档标题只在首次加载时取：轮询每 3 秒一次，没必要为一行标题重复请求
    if (!linkedLoaded) {
      linkedLoaded = true
      void loadLinkedDocTitle(rec.item_id)
    }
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

/**
 * 拉音频字节；失败只提示「音频不可用」，文字与时间轴仍可看。
 *
 * 超时预算按记录的 `audio_bytes` 推算：后端允许 500MB，axios 默认 30s 只够
 * 小文件，真正长的录音会整段超时、播放器只剩「音频不可用」。
 */
async function loadAudio() {
  releaseAudio()
  const id = props.recordingId
  const expectedBytes = record.value?.audio_bytes ?? 0
  audioLoading.value = true
  try {
    const blob = await fetchMeetingAudio(id, expectedBytes)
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
  // 逼时长的监听器挂在元素上，源一换就必须摘掉：否则下一条录音的 durationchange
  // 会把旧闭包跑一遍，把 currentTime 抢回 0
  if (detachDurationFix) detachDurationFix()
  detachDurationFix = null
  resolvingDuration = false
  durationFixDone = false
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
  // 待跳位置属于上一条音频：换 src 后不能让旧目标落到新录音上
  pendingSeekMs = null
}

function onTimeUpdate() {
  const el = audioRef.value
  if (!el) return
  // 仍不可 seek 时不要拿元素的位置覆盖乐观高亮：metadata 到达前 timeupdate 会报 0，
  // 那一瞬间时间轴会跳回第一句，等落地后再跳回来。判断只看「能不能 seek」，
  // 不看 duration 是否有限——麦克风 webm 的 duration 长期是 Infinity。
  if (pendingSeekMs !== null || resolvingDuration || !mediaReady(el)) return
  currentMs.value = el.currentTime * 1000
}

/**
 * metadata 到了才真正能 seek：在此之前写 `currentTime` 会被浏览器丢掉（或只
 * 生效到 0），于是时间轴高亮已经跳到目标句、音频却还停在开头。
 *
 * 麦克风录音（拼接的裸 webm）在这里读到的是 `duration === Infinity`：浏览器只
 * 给了能播的字节，没给总长。这条路径走 `resolveInfiniteDuration()` 把真实总长
 * 逼出来（Chrome/Firefox 的经典做法），落地后由 `landPendingSeek()` 接管。
 */
function onLoadedMetadata() {
  const el = audioRef.value
  if (!el) return
  if (hasFiniteDuration(el)) {
    totalMs.value = el.duration * 1000
    landPendingSeek()
    return
  }
  // 总长未知：展示层退回 record.duration_ms，同时把元素的总长逼出来
  totalMs.value = 0
  resolveInfiniteDuration(el)
}

/**
 * 逼出 webm 的真实时长。
 *
 * 原理：给 `currentTime` 一个远超任何真实文件的值，浏览器会跳到「流末尾」并
 * 借此算出总长，随后触发 `durationchange`（`duration` 变成有限值）与
 * `seeked`。拿到后立刻把 `currentTime` 归 0 并落地待跳位置。
 *
 * 只在 duration 不是有限值时跑，每条源最多一次（`durationFixDone`），
 * 监听器由 `releaseAudio` 统一清理。
 */
function resolveInfiniteDuration(el: HTMLAudioElement) {
  if (resolvingDuration || durationFixDone) return
  resolvingDuration = true
  durationFixDone = true
  let giveUpTimer: ReturnType<typeof setTimeout> | null = null

  const detach = () => {
    el.removeEventListener('durationchange', onDurationChange)
    el.removeEventListener('seeked', onSeeked)
    if (giveUpTimer !== null) {
      clearTimeout(giveUpTimer)
      giveUpTimer = null
    }
    if (detachDurationFix === detach) detachDurationFix = null
  }

  /** 拿到有限时长就收工：归零（或直接落到待跳位置），随后恢复 timeupdate。 */
  const settle = () => {
    if (!hasFiniteDuration(el)) return
    detach()
    resolvingDuration = false
    totalMs.value = el.duration * 1000
    if (pendingSeekMs === null) el.currentTime = 0
    landPendingSeek()
  }

  function onDurationChange() {
    settle()
  }

  function onSeeked() {
    // 少数实现只发 seeked 不发 durationchange；此时 duration 仍可能是 Infinity，
    // 不能就此收工，继续等 durationchange（兜底计时器会处理顽固路径）
    settle()
  }

  detachDurationFix = detach
  el.addEventListener('durationchange', onDurationChange)
  el.addEventListener('seeked', onSeeked)
  // 兜底：浏览器始终不给总长时也要解除「修复中」，否则高亮与时钟会永久冻住。
  // 展示总长仍由 record.duration_ms 顶着，不影响可读性。
  giveUpTimer = setTimeout(() => {
    detach()
    resolvingDuration = false
    landPendingSeek()
  }, 3000)
  el.currentTime = 1e101
}

/** 有可以落地的总长时才把待跳位置写进去。 */
function landPendingSeek() {
  const el = audioRef.value
  if (!el || pendingSeekMs === null) return
  const target = clampToDuration(pendingSeekMs, el, totalMs.value)
  pendingSeekMs = null
  el.currentTime = target / 1000
  currentMs.value = target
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
  // 总长用展示值：元素自己还是 Infinity 时，按 Infinity 换算会得到 Infinity
  const target = ratio * displayTotalMs.value
  seekTo(target)
}

function nudge(deltaMs: number) {
  seekTo(currentMs.value + deltaMs)
}

/**
 * 跳播：时间轴的点击与纪要里的时间点最终都走这里。
 *
 * 元素还没到 `loadedmetadata` 时 `currentTime` 写不进去（浏览器要么忽略、要么
 * 立刻被重置为 0），所以这种情况下只记下目标位置，等 metadata 事件到达后由
 * `onLoadedMetadata` 落地。乐观更新 `currentMs` 保留：时间轴高亮要立刻响应，
 * 那里也不依赖音频真的已经开始播。
 */
function seekTo(ms: number) {
  const el = audioRef.value
  if (!el) return
  const target = clampToDuration(ms, el, totalMs.value)
  currentMs.value = target
  // 正在逼时长时写 currentTime 会被修复用的 1e101 覆盖，先存下来等落地
  if (resolvingDuration || !mediaReady(el)) {
    pendingSeekMs = target
    return
  }
  pendingSeekMs = null
  el.currentTime = target / 1000
}

/**
 * 元素是否已经能接受 seek：只看 `readyState >= HAVE_METADATA`。
 *
 * 不能把 `Number.isFinite(duration)` 算进就绪条件：麦克风录音拼接出的裸 webm
 * 在这里报 `duration === Infinity`，真实总长要等到流末尾才由浏览器算出。按有限
 * 时长判定会让 `mediaReady` 永远为 false——`seekTo` 把目标塞进 pending 后没人
 * 落地，`onTimeUpdate` 永远早退，时间轴高亮与时钟就冻在乐观值上。
 */
function mediaReady(el: HTMLAudioElement): boolean {
  return el.readyState >= HTMLMediaElement.HAVE_METADATA
}

/** 元素是否已经报出可用总长（Infinity / NaN 都不算）。 */
function hasFiniteDuration(el: HTMLAudioElement): boolean {
  return Number.isFinite(el.duration) && el.duration > 0
}

/** 把目标位置夹进 0..时长；时长未知时只保证非负，绝不夹到 Infinity。 */
function clampToDuration(ms: number, el: HTMLAudioElement, durationMs: number): number {
  const known = durationMs > 0 ? durationMs : hasFiniteDuration(el) ? el.duration * 1000 : 0
  const safe = Math.max(0, Number.isFinite(ms) ? ms : 0)
  return known > 0 ? Math.min(safe, known) : safe
}

/**
 * 重试。
 *
 * `target` 由模板上的按钮给出（`slice` / `summary` / `whole`），不再靠读当前
 * 状态猜：summary_failed 时状态是 ready/partial，同样的状态下 partial 也可能
 * 同时在缺片，靠猜很容易把「只重跑摘要」点成「重跑某一片」。
 */
async function retry(target: 'slice' | 'summary' | 'whole') {
  const rec = record.value
  if (!rec || retrying.value) return
  // 抢占代次：在途的轮询 / 首次加载拿到的是更小的 token，结果会被丢弃，
  // 不会把重试后的新状态覆盖回旧的；卸载或换记录后 loadToken 又加一，
  // 本请求晚到也会被同一道检查拦下（包括不再重启轮询）。
  const token = ++loadToken
  const sliceIndex = target === 'slice' ? nextFailedSlice.value : null
  const scope: 'summary' | `slice:${number}` | undefined =
    target === 'summary'
      ? 'summary'
      : target === 'slice' && sliceIndex !== null
        ? (`slice:${sliceIndex}` as const)
        : undefined
  retrying.value = true
  try {
    const next = await retryMeetingRecording(rec.id, scope)
    if (disposed || token !== loadToken) return
    // 片号只在请求成功后才记账：失败时下次仍从这一片开始，不至于白白跳过
    if (sliceIndex !== null) {
      attemptedSlices.value = new Set(attemptedSlices.value).add(sliceIndex)
    }
    record.value = next
    // 服务端已回到非终态：立刻恢复轮询，用户不必手动刷新
    syncPolling()
    MessagePlugin.success(
      t(
        target === 'summary'
          ? 'workbench.meeting.detail.statebar.retrySummaryQueued'
          : 'workbench.meeting.detail.statebar.retryQueued',
      ),
    )
  } catch {
    if (!disposed && token === loadToken) {
      MessagePlugin.error(t('workbench.meeting.detail.statebar.retryFailed'))
    }
  } finally {
    // 不看 token：重试按钮的 loading 属于当前实例，任何路径都必须落回可点状态，
    // 否则一次被打断的重试会让按钮永远转圈
    retrying.value = false
  }
}

/**
 * 换 recordingId：清掉上一条的全部本地状态（包括音频 blob 与轮询），
 * 再重新拉。`WorkbenchLayout` 的 RouterView 不带 key，进出详情可能复用实例。
 *
 * 音频在记录到达之后再拉：超时预算要按 `audio_bytes` 算，先发请求只能拿到 0
 * 字节、退化成 60 秒下限，大录音反而更容易被误判超时。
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
    // 「本次会话试过哪些片」属于上一条记录，换 id 后必须清空
    attemptedSlices.value = new Set()
    // 关联文档标题同理：上一条的标题不能留在这一条的侧栏里
    linkedLoaded = false
    linkedDocTitle.value = ''
    exportOpen.value = false
    // 标题编辑态属于上一条记录：草稿留在输入框里会写错对象
    titleEditing.value = false
    titleDraft.value = ''
    titleSaving.value = false
    if (!id) return
    void (async () => {
      await load()
      if (disposed || props.recordingId !== id) return
      void loadAudio()
    })()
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
/* 原型 .surface：白色卡片壳由父级 MeetingsView 提供，这里只负责撑满 */
.mdt {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.mdt-head {
  display: flex;
  align-items: flex-start;
  gap: var(--app-space-3);
  flex: none;
  padding: var(--app-space-4) var(--app-space-5) var(--app-space-3);
  border-bottom: 1px solid var(--sop-line);
}

/* 原型 .detail-head .back：描边方形返回键 */
.mdt-back {
  width: 30px;
  height: 30px;
  flex: none;
  margin-top: 2px;
  border-radius: var(--app-radius-md);
  color: var(--sop-ink-2);

  &:hover {
    border-color: var(--sop-moss);
    color: var(--sop-moss);
  }
}

.mdt-title {
  min-width: 0;
  flex: 1;

  h2 {
    margin: 0;
    font-family: var(--sop-serif);
    font-size: var(--app-text-xl);
    font-weight: 600;
    line-height: 1.3;
    letter-spacing: 0.02em;
    color: var(--sop-ink);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
}

/* 标题即点即改：外观与 h2 一致，只在悬停时露出「可编辑」的底色 */
.mdt-title-btn {
  display: block;
  max-width: 100%;
  padding: 1px 6px;
  margin: -1px -6px;
  border: none;
  border-radius: var(--app-radius-xs);
  background: transparent;
  color: inherit;
  font: inherit;
  text-align: left;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  cursor: text;

  &:hover {
    background: var(--sop-surface-soft);
  }

  &.is-placeholder {
    color: var(--sop-muted);
  }
}

.mdt-title-input {
  display: block;
  width: 100%;
  padding: 1px 6px;
  margin: -1px -6px;
  border: 1px solid var(--sop-moss);
  border-radius: var(--app-radius-xs);
  background: var(--sop-card);
  color: var(--sop-ink);
  font-size: var(--app-text-xl);
  font-weight: 600;
  line-height: 1.3;
  font-family: inherit;
  outline: none;

  &::placeholder {
    color: var(--sop-muted);
  }
}

.mdt-meta {
  margin-top: 6px;
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  font-size: var(--app-text-xs);
  color: var(--sop-muted);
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
  background: var(--sop-surface-soft);
  color: var(--sop-ink-2);

  &.is-green {
    background: var(--sop-moss-tint);
    color: var(--sop-moss);
  }

  &.is-blue {
    background: var(--sop-moss-tint);
    color: var(--sop-moss);
  }

  &.is-amber {
    background: var(--sop-amber-bg);
    color: var(--sop-amber);
  }

  &.is-red {
    background: var(--sop-red-bg);
    color: var(--sop-red);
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
  color: var(--sop-muted);
}

.mdt-body {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  padding: 0;
}

/* 原型 .statebar */
.mdt-statebar {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  flex: none;
  margin: var(--app-space-3) var(--app-space-5) 0;
  padding: 10px 12px;
  border-radius: var(--app-radius-md);
  font-size: var(--app-text-sm);
  line-height: 1.7;
  border: 1px solid transparent;

  &.is-inflight {
    background: var(--sop-moss-tint);
    border-color: var(--sop-moss-bright);
    color: var(--sop-moss);
  }

  &.is-warn {
    background: var(--sop-amber-bg);
    border-color: var(--sop-amber-3);
    color: var(--sop-amber);
  }

  &.is-err {
    background: var(--sop-red-bg);
    border-color: var(--sop-red-3);
    color: var(--sop-red);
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

/* 状态条右侧可能同时出现「重试片段」与「重跑摘要」：并排而不是叠成一列 */
.mdt-state-actions {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  flex-wrap: wrap;
  justify-content: flex-end;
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
  color: var(--sop-muted);

  &.is-done {
    color: var(--sop-moss);
  }

  &.is-now {
    color: var(--sop-ink);
    font-weight: 500;
  }
}

.mdt-step-n {
  width: 15px;
  height: 15px;
  display: grid;
  place-items: center;
  border-radius: 50%;
  border: 1.5px solid var(--sop-line);
  font-size: 9px;
}

.mdt-step.is-done .mdt-step-n {
  background: var(--sop-moss);
  border-color: var(--sop-moss);
  color: #fff;
}

.mdt-step.is-now .mdt-step-n {
  border-color: var(--sop-moss);
  color: var(--sop-moss);
}

/* 原型 .player */
.mdt-player {
  display: flex;
  align-items: center;
  gap: var(--app-space-3);
  flex: none;
  margin: var(--app-space-3) var(--app-space-5) 0;
  padding: 12px 14px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-xl);
  background: var(--sop-surface-soft);
}

.mdt-play {
  width: 38px;
  height: 38px;
  flex: none;
  display: grid;
  place-items: center;
  border-radius: 50%;
  background: var(--sop-moss);
  color: #fff;
  box-shadow: 0 6px 14px color-mix(in srgb, var(--sop-moss) 30%, transparent);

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

/* 声浪：柱子底部对齐，过去的加深；高度由伪波形给出 */
.mdt-wave {
  display: flex;
  align-items: flex-end;
  gap: 2px;
  height: 26px;
  margin-bottom: 7px;

  i {
    flex: 1;
    min-height: 3px;
    border-radius: 1px;
    background: color-mix(in srgb, var(--sop-moss) 20%, transparent);
    transition: background-color var(--app-motion-fast) ease;

    &.is-past {
      background: color-mix(in srgb, var(--sop-moss) 55%, transparent);
    }
  }
}

.mdt-bar {
  position: relative;
  height: 4px;
  border-radius: var(--app-radius-pill);
  background: var(--sop-track);
  cursor: pointer;

  &:focus-visible {
    outline: 2px solid var(--sop-moss-bright);
    outline-offset: 3px;
  }
}

.mdt-bar-fill {
  position: absolute;
  left: 0;
  top: 0;
  bottom: 0;
  border-radius: var(--app-radius-pill);
  background: var(--sop-moss);
}

.mdt-bar-knob {
  position: absolute;
  top: 50%;
  width: 11px;
  height: 11px;
  border-radius: 50%;
  background: var(--sop-card);
  border: 2px solid var(--sop-moss);
  transform: translate(-50%, -50%);
}

.mdt-times {
  display: flex;
  justify-content: space-between;
  margin-top: 3px;
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

.mdt-player-note {
  margin-top: 3px;
  font-size: var(--app-text-2xs);
  color: var(--sop-amber);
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
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-sm);
  background: var(--sop-card);
  font-size: var(--app-text-2xs);
  color: var(--sop-ink-2);

  &.is-on {
    border-color: var(--sop-moss);
    background: var(--sop-moss-tint);
    color: var(--sop-moss);
    font-weight: 600;
  }

  &:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }
}

/* 详情页签：下划线式，选中项苔绿文字 + 2px 底线（原型 .dtabs） */
.mdt-tabs {
  flex: none;
  display: flex;
  align-items: center;
  gap: 2px;
  margin-top: var(--app-space-4);
  border-bottom: 1px solid var(--sop-line);
}

.mdt-tab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 8px 11px;
  margin-bottom: -1px;
  border-bottom: 2px solid transparent;
  font-size: var(--app-text-xs);
  color: var(--sop-ink-2);
  cursor: pointer;
  transition: color var(--app-motion-fast) ease;

  &:hover {
    color: var(--sop-ink);
  }

  &.is-on {
    color: var(--sop-moss);
    border-bottom-color: var(--sop-moss);
    font-weight: 500;
  }
}

/* 计数徽标：未选中是纸灰胶囊，选中转苔绿 */
.mdt-tab-n {
  padding: 0 4px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-xs);
  background: var(--sop-surface-soft);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);

  .mdt-tab.is-on & {
    border-color: color-mix(in srgb, var(--sop-moss) 20%, transparent);
    background: var(--sop-moss-tint);
    color: var(--sop-moss);
  }
}

.mdt-tabbody {
  padding-top: var(--app-space-3);
}

/*
 * 主区 + 右栏（原型 .detail-body 的 1fr / 320px）。
 *
 * 用 grid 而不是 flex：右栏宽度固定，主区拿走剩下的全部；窄屏（<1100px）
 * 收起成单列并把右栏落到下方——两列挤在手机上会让时间轴的说话人列被压没。
 * grid-template-rows 用 minmax(0, 1fr)：默认 auto 行会按内容撑高，
 * 把滚动交给外层后两栏就都滚不动了。
 */
.mdt-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 320px;
  grid-template-rows: minmax(0, 1fr);
  gap: 0;
  flex: 1;
  min-height: 0;
  overflow: hidden;
  margin: 0;
}

/* 原型 .detail-main（padding:14px 22px 26px）：主区独立滚动 */
.mdt-main {
  min-width: 0;
  min-height: 0;
  /* 只允许纵向滚动：主区宽度固定，任何子内容溢出都不该变成底部横向滚动条 */
  overflow-x: hidden;
  overflow-y: auto;
  padding: var(--app-space-3) var(--app-space-5) var(--app-space-6);
}

/* 原型 .detail-side：右栏浅灰底 + 左侧分割线，独立滚动 */
.mdt-side {
  min-height: 0;
  overflow-y: auto;
  padding: var(--app-space-3) var(--app-space-4) var(--app-space-6);
  border-left: 1px solid var(--sop-line);
  background: var(--sop-surface-soft);
}

@media (max-width: 1100px) {
  .mdt-grid {
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: auto auto;
    overflow-y: auto;
  }

  .mdt-main,
  .mdt-side {
    overflow: visible;
  }

  .mdt-side {
    border-left: none;
    border-top: 1px solid var(--sop-line);
  }
}

/* 导出 / 同步按钮：头部右侧，与标题同一行 */
.mdt-actions {
  flex: none;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding-top: 2px;
}

.mdt-audio {
  display: none;
}
</style>
