<template>
  <!-- 右侧栏（对齐原型 .detail-side / .side-sec / .spk-row / .kv） -->
  <aside class="msp">
    <section v-if="speakers.length > 0" class="msp-sec">
      <h3>
        <t-icon name="user" size="13px" />
        {{ t('workbench.meeting.detail.side.speakers') }}
        <span class="msp-right">{{ t('workbench.meeting.detail.side.speakersHint') }}</span>
      </h3>

      <div v-for="speaker in speakers" :key="speaker.label" class="msp-spk">
        <span class="msp-dot" :class="`is-${speaker.tone}`" />
        <input
          class="msp-input"
          :value="draft[speaker.label] ?? speaker.name"
          :aria-label="t('workbench.meeting.detail.side.renameLabel', { label: speaker.label })"
          maxlength="64"
          @input="onInput(speaker.label, ($event.target as HTMLInputElement).value)"
          @blur="flushRename"
          @keydown.enter.prevent="flushRename"
        />
        <!-- 句数 + 首次出现时间：长会议靠这两个数字判断编号是否错位 -->
        <span class="msp-cnt">{{ t('workbench.meeting.detail.side.sentenceCount', { count: speaker.count }) }}</span>
        <button
          type="button"
          class="msp-ts mono"
          :aria-label="t('workbench.meeting.detail.side.jumpToFirst', { time: formatMeetingTimestamp(speaker.firstMs) })"
          @click="emit('seek', speaker.firstMs)"
        >
          {{ formatMeetingTimestamp(speaker.firstMs) }}
        </button>
      </div>

      <div v-if="longMeeting" class="msp-hint">
        <t-icon name="error-circle" size="12px" />
        <span>{{ t('workbench.meeting.detail.side.longMeetingHint') }}</span>
      </div>

      <t-button
        class="msp-recompute"
        size="small"
        variant="outline"
        :loading="recomputing"
        :disabled="!dirty"
        @click="recompute"
      >
        <template #icon><t-icon name="refresh" size="13px" /></template>
        {{ t('workbench.meeting.detail.side.recompute') }}
      </t-button>
    </section>

    <section class="msp-sec">
      <h3><t-icon name="info-circle" size="13px" />{{ t('workbench.meeting.detail.side.source') }}</h3>
      <div class="msp-kv">
        <span>{{ t('workbench.meeting.detail.side.mode') }}</span>
        <b>{{ t(`workbench.meeting.source.${record.source}`) }}</b>
      </div>
      <div class="msp-kv">
        <span>{{ t('workbench.meeting.detail.side.duration') }}</span>
        <b class="mono">{{ formatMeetingTimestamp(record.duration_ms) }}</b>
      </div>
      <div class="msp-kv">
        <span>{{ t('workbench.meeting.detail.side.asrModel') }}</span>
        <b>{{ asrModel }}</b>
      </div>
      <div class="msp-kv">
        <span>{{ t('workbench.meeting.detail.side.audioRetention') }}</span>
        <b>{{ retention }}</b>
      </div>
    </section>
  </aside>
</template>

<script setup lang="ts">
/**
 * 说话人侧栏 + 来源信息。
 *
 * 说话人集合 = speaker_map 的键 ∪ segments 里出现过的标签。
 * 只列映射会在「没跑过说话人分离 / 映射缺一条」时漏人：时间轴里明明有
 * spk2，侧栏却没有它，用户会以为那句是无主的。
 *
 * 改名两条路径：
 *   - 失焦 / 回车 → `renameMeetingSpeakers(recompute=false)`，只改映射，立刻生效；
 *   - 「按新名字重算纪要」→ `recompute=true`，后端异步入队一次摘要（几十秒），
 *     所以不做成自动：自动会让每敲一个字都排一次 LLM 任务。
 */
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { renameMeetingSpeakers } from '@/api/workbench'
import { formatMeetingTimestamp } from '@/workbench/meeting-slice'
import type { MeetingRecording } from '@/types/workbench'

const props = defineProps<{
  record: MeetingRecording
}>()

const emit = defineEmits<{
  seek: [ms: number]
  /** 改名成功：把服务端返回的新记录交给父层覆盖 */
  updated: [record: MeetingRecording]
  /** 重算已入队（记录已回到 summarizing）：父层需要把轮询重新拉起来 */
  recomputeStarted: []
}>()

/** 重算请求在飞：按钮 loading，避免连点排出两次摘要任务。 */
const recomputing = ref(false)

const { t } = useI18n()

/** 超过 40 分钟才提示编号错位：切片按 20 分钟切，两片以上才有拆人的可能。 */
const LONG_MEETING_MS = 40 * 60 * 1000

interface SpeakerRow {
  label: string
  name: string
  count: number
  firstMs: number
  /** 配色下标：与时间轴的 spk-0..3 同一套，按标签序稳定分配 */
  tone: number
}

const draft = ref<Record<string, string>>({})

/** 说话人标签排序：spk0、spk1… 按数字，其余按字典序，避免列表顺序随机跳。 */
function labelOrder(a: string, b: string): number {
  const na = /^spk(\d+)$/i.exec(a)
  const nb = /^spk(\d+)$/i.exec(b)
  if (na && nb) return Number(na[1]) - Number(nb[1])
  if (na) return -1
  if (nb) return 1
  return a.localeCompare(b)
}

const speakers = computed<SpeakerRow[]>(() => {
  const map = props.record.speaker_map ?? {}
  const segments = props.record.segments ?? []
  const labels = new Set<string>(Object.keys(map))
  for (const segment of segments) {
    const label = (segment.speaker ?? '').trim()
    if (label) labels.add(label)
  }

  const rows: SpeakerRow[] = []
  const sorted = [...labels].sort(labelOrder)
  sorted.forEach((label, index) => {
    // segments 落库前已把映射就地套进去了，所以「按原始标签统计」与
    // 「按姓名统计」可能都对不上；两种都算一次，取句数多的那个。
    const mapped = (map[label] ?? '').trim()
    let count = 0
    let firstMs = Number.POSITIVE_INFINITY
    for (const segment of segments) {
      const speaker = (segment.speaker ?? '').trim()
      if (speaker !== label && (!mapped || speaker !== mapped)) continue
      if (!(segment.text ?? '').trim()) continue
      count += 1
      if (segment.startMs < firstMs) firstMs = segment.startMs
    }
    rows.push({
      label,
      name: mapped || label,
      count,
      firstMs: Number.isFinite(firstMs) ? firstMs : 0,
      tone: index % 4,
    })
  })
  return rows
})

const asrModel = computed(() => {
  // asr_model_id 是可选的：未配置时后端留空，界面给一个明确的「默认模型」而不是空行
  const model = props.record.asr_model_id ?? ''
  return model.trim() || t('workbench.meeting.detail.side.asrDefault')
})

const retention = computed(() => {
  const raw = props.record.audio_expires_at
  if (!raw) return t('workbench.meeting.detail.side.audioKeptForever')
  const time = new Date(raw)
  if (!Number.isFinite(time.getTime())) return t('workbench.meeting.detail.side.audioUnknown')
  return t('workbench.meeting.detail.side.audioUntil', {
    date: time.toLocaleDateString(undefined, { year: 'numeric', month: 'numeric', day: 'numeric' }),
  })
})

const longMeeting = computed(() => (props.record.duration_ms ?? 0) > LONG_MEETING_MS)

/** 有一处待提交的改动：只有这时「重算」才可点，避免无意义的 LLM 任务。 */
const dirty = computed(() =>
  speakers.value.some((row) => {
    const pending = draft.value[row.label]
    if (pending === undefined) return false
    return pending.trim() !== (row.name ?? '').trim()
  }),
)

function onInput(label: string, value: string) {
  draft.value = { ...draft.value, [label]: value }
}

let renameTimer: ReturnType<typeof setTimeout> | null = null
let renameInFlight = false

/**
 * 提交改名（防抖 400ms）。
 *
 * 防抖不是为了省请求，而是为了不把「半个名字」写成映射：输入法组合期间
 * 每次 input 都会触发，直接发请求会让服务端短暂存下「张」再存「张三」，
 * 中间态被摘要任务读到就成了错误负责人。
 */
function flushRename() {
  if (renameTimer !== null) clearTimeout(renameTimer)
  renameTimer = setTimeout(() => {
    renameTimer = null
    void submitRename()
  }, 400)
}

async function submitRename() {
  if (renameInFlight) return
  const changes = speakers.value.filter((row) => {
    const pending = draft.value[row.label]
    return pending !== undefined && pending.trim() !== (row.name ?? '').trim()
  })
  if (changes.length === 0) return

  // 空名字表示「取消这条改名」：后端保留键、值置空，读的时候回退到原始标签
  const map: Record<string, string> = {}
  for (const row of speakers.value) {
    const pending = draft.value[row.label]
    map[row.label] = (pending ?? row.name).trim()
  }

  renameInFlight = true
  try {
    const rec = await renameMeetingSpeakers(props.record.id, map, false)
    draft.value = {}
    emit('updated', rec)
  } catch {
    MessagePlugin.error(t('workbench.meeting.detail.side.renameFailed'))
  } finally {
    renameInFlight = false
  }
}

/** 按新名字重算纪要：先确保映射落库，再带 recompute=1 入队一次摘要任务。 */
async function recompute() {
  if (recomputing.value) return
  recomputing.value = true
  const map: Record<string, string> = {}
  for (const row of speakers.value) {
    map[row.label] = (draft.value[row.label] ?? row.name).trim()
  }
  try {
    const rec = await renameMeetingSpeakers(props.record.id, map, true)
    draft.value = {}
    emit('updated', rec)
    emit('recomputeStarted')
    MessagePlugin.success(t('workbench.meeting.detail.side.recomputeQueued'))
  } catch {
    MessagePlugin.error(t('workbench.meeting.detail.side.recomputeFailed'))
  } finally {
    recomputing.value = false
  }
}

/** 换记录：待提交的草稿属于上一条，必须清掉，否则会写到新记录的映射上。 */
watch(
  () => props.record.id,
  () => {
    draft.value = {}
  },
)

onBeforeUnmount(() => {
  if (renameTimer !== null) clearTimeout(renameTimer)
})
</script>

<style lang="less" scoped>
.msp {
  display: flex;
  flex-direction: column;
}

.msp-sec + .msp-sec {
  margin-top: 18px;
  padding-top: 16px;
  border-top: 1px solid var(--td-component-stroke);
}

.msp-sec h3 {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 0 0 10px;
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-text-color-secondary);
}

.msp-right {
  margin-left: auto;
  font-size: var(--app-text-2xs);
  font-weight: 400;
  color: var(--td-text-color-placeholder);
}

/* 原型 .spk-row */
.msp-spk {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 8px 9px;
  margin-bottom: 7px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
}

.msp-dot {
  width: 9px;
  height: 9px;
  flex: none;
  border-radius: 50%;
  background: var(--td-brand-color);

  &.is-1 {
    background: var(--td-warning-color);
  }

  &.is-2 {
    background: var(--td-error-color);
  }

  &.is-3 {
    background: var(--td-text-color-secondary);
  }
}

.msp-input {
  flex: 1;
  min-width: 0;
  padding: 0;
  border: none;
  background: transparent;
  color: var(--td-text-color-primary);
  font-size: var(--app-text-sm);
  font-weight: 500;
  font-family: inherit;

  &:focus {
    padding: 2px 5px;
    margin: -2px -5px;
    border-radius: var(--app-radius-xs);
    background: var(--td-bg-color-container-hover);
    outline: none;
  }
}

.msp-cnt {
  flex: none;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
  white-space: nowrap;
}

.msp-ts {
  flex: none;
  padding: 0 4px;
  border-radius: var(--app-radius-xs);
  color: var(--td-text-color-placeholder);
  font-family: var(--app-font-mono, monospace);
  font-size: var(--app-text-2xs);

  &:hover {
    background: var(--td-brand-color-1);
    color: var(--td-brand-color-7);
  }
}

.msp-hint {
  display: flex;
  gap: 7px;
  padding: 9px 10px;
  margin-top: 8px;
  border-radius: var(--app-radius-md);
  background: var(--td-warning-color-1);
  color: var(--td-warning-color-7);
  font-size: var(--app-text-2xs);
  line-height: 1.65;
}

.msp-recompute {
  width: 100%;
  margin-top: 10px;
}

.msp-kv {
  display: flex;
  justify-content: space-between;
  gap: 10px;
  padding: 6px 0;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);

  b {
    font-weight: 500;
    color: var(--td-text-color-primary);
    text-align: right;
    word-break: break-all;
  }
}

.mono {
  font-variant-numeric: tabular-nums;
}
</style>
