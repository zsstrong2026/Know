<template>
  <!--
    时间轴 Tab（对齐原型 .tl-tools / .tl-group / .utt）。

    行结构：`HH:MM:SS 说话人: 文本`；播放位置落在哪一句就高亮哪一句，点击整行
    请求父组件跳播。搜索只在内存里过滤——详情接口一次把 segments 全量给出，
    再走服务端搜索既没必要，也会让高亮与过滤结果对不上。
  -->
  <div class="mtl">
    <div class="mtl-tools">
      <label class="mtl-search">
        <t-icon name="search" size="13px" />
        <input
          v-model="query"
          type="search"
          :placeholder="t('workbench.meeting.detail.timeline.searchPlaceholder')"
          :aria-label="t('workbench.meeting.detail.timeline.searchPlaceholder')"
        />
      </label>
      <button class="mtl-copy" type="button" :disabled="segmentRows.length === 0" @click="copyAll">
        <t-icon name="file-copy" size="13px" />
        {{ t('workbench.meeting.detail.timeline.copyAll') }}
      </button>
    </div>

    <div v-if="visibleRows.length === 0" class="mtl-empty">
      {{ query ? t('workbench.meeting.detail.timeline.noMatch') : t('workbench.meeting.detail.timeline.empty') }}
    </div>

    <div v-else class="mtl-list">
      <div
        v-for="row in visibleRows"
        :key="row.key"
        class="mtl-row"
        :class="{
          'is-gap': row.kind === 'gap',
          'is-playing': row.kind === 'segment' && row.key === activeKey,
        }"
        role="button"
        tabindex="0"
        @click="onRowClick(row)"
        @keydown.enter.prevent="onRowClick(row)"
        @keydown.space.prevent="onRowClick(row)"
      >
        <span class="mtl-ts mono">{{ formatMeetingTimestamp(row.startMs) }}</span>
        <span v-if="row.kind === 'gap'" class="mtl-say mtl-gap-text">
          <t-icon name="error-circle" size="13px" />
          {{ t('workbench.meeting.detail.timeline.sliceGap', { index: row.index + 1, range: row.range }) }}
        </span>
        <template v-else>
          <span class="mtl-who">
            <i class="spk" :class="`spk-${speakerTone(row.speaker)}`" />
            <b>{{ row.speaker }}</b>
          </span>
          <span class="mtl-say">{{ row.text }}</span>
        </template>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
/**
 * 时间轴：转写行 + 缺片占位 + 搜索 + 复制全文。
 *
 * 缺片区间来自 `workbench/meeting-slice.ts` 的纯函数（不在这里就地算）：
 * 同一条区间在详情页的状态条里也要显示，两处必须用同一份常量与格式化，
 * 否则状态条说 32:00–52:01、占位行说 32:00–52:00，用户会以为丢了两段。
 */
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { copyToClipboard } from '@/utils/clipboard'
import { formatMeetingTimestamp, meetingSliceRanges } from '@/workbench/meeting-slice'
import type { MeetingSegment, MeetingSliceState } from '@/types/workbench'

const props = defineProps<{
  segments?: MeetingSegment[] | null
  speakerMap?: Record<string, string> | null
  sliceState?: MeetingSliceState | null
  /** 录音总时长（毫秒）：只用来夹住最后一片的片尾，避免占位行报出不存在的区间 */
  durationMs?: number
  /** 当前播放位置（毫秒），由详情页的 <audio> 驱动 */
  currentMs: number
}>()

const emit = defineEmits<{
  /** 点击某一行：请求父组件跳播到该句起点 */
  seek: [ms: number]
}>()

const { t } = useI18n()

const query = ref('')

interface SegmentRow {
  kind: 'segment'
  key: string
  startMs: number
  endMs: number
  speaker: string
  text: string
}

interface GapRow {
  kind: 'gap'
  key: string
  index: number
  startMs: number
  range: string
}

type Row = SegmentRow | GapRow

/** 说话人：映射优先，其次原始标签，再退回占位名（与后端 speakerName 同口径）。 */
function speakerLabel(raw: string): string {
  const mapped = props.speakerMap?.[raw]?.trim()
  if (mapped) return mapped
  const label = (raw ?? '').trim()
  return label || t('workbench.meeting.detail.timeline.speakerUnknown')
}

/** 只含转写的行：复制全文与「有内容可复制」的判断都基于它。 */
const segmentRows = computed<SegmentRow[]>(() =>
  (props.segments ?? []).flatMap((seg, index) => {
    const text = (seg.text ?? '').trim()
    // 空白段整段跳过：后端 BuildTranscript 也不会为它们输出行，
    // 时间轴上留一条只有时间戳的空壳只会让人以为这里丢了内容。
    if (!text) return []
    return [
      {
        kind: 'segment' as const,
        key: `s-${index}`,
        startMs: seg.startMs,
        endMs: seg.endMs,
        speaker: speakerLabel(seg.speaker),
        text,
      },
    ]
  }),
)

/** 全部行（转写 + 缺片占位），按起点排序，让占位落在它真正缺失的位置。 */
const rows = computed<Row[]>(() => {
  const gaps: GapRow[] = meetingSliceRanges(props.sliceState, props.durationMs ?? 0).map((range) => ({
    kind: 'gap',
    key: `g-${range.index}`,
    index: range.index,
    startMs: range.startMs,
    range: range.label,
  }))
  return [...segmentRows.value, ...gaps].sort((a, b) => a.startMs - b.startMs)
})

/**
 * 搜索过滤。
 *
 * 有关键词时把缺片占位一起藏掉：占位行没有可搜索的正文，留着只会让用户
 * 以为「命中了缺失区间」；清空搜索后它们回来，时间轴仍是完整的那一份。
 */
const visibleRows = computed<Row[]>(() => {
  const keyword = query.value.trim().toLowerCase()
  if (!keyword) return rows.value
  return segmentRows.value.filter(
    (row) => row.text.toLowerCase().includes(keyword) || row.speaker.toLowerCase().includes(keyword),
  )
})

/** 当前播放位置所在行的 key：落在缺片区间时没有对应行，自然不高亮。 */
const activeKey = computed(() => {
  const ms = props.currentMs
  if (!Number.isFinite(ms)) return ''
  const hit = segmentRows.value.find((row) => ms >= row.startMs && ms < row.endMs)
  return hit?.key ?? ''
})

/** 说话人配色：按名字散列到 4 个色点，保证同一人整段颜色一致（原型 .spk-0..3）。 */
function speakerTone(name: string): number {
  let hash = 0
  for (let i = 0; i < name.length; i += 1) hash = (hash * 31 + name.charCodeAt(i)) % 4
  return hash
}

function onRowClick(row: Row) {
  // 缺片行也发 seek：它只是把播放头挪到该片起点，用户能听到前面最后一句的
  // 尾巴并确认「这里确实没有转写」，比点不动更不让人困惑。
  emit('seek', row.startMs)
}

/**
 * 复制全文：`HH:MM:SS 说话人: 文本`，与后端 BuildTranscript 同格式，
 * 粘到别处（文档、群聊）时不丢时间锚点。缺片行不进全文——它不是转写内容。
 */
async function copyAll() {
  const text = segmentRows.value
    .map((row) => `${formatMeetingTimestamp(row.startMs)} ${row.speaker}: ${row.text}`)
    .join('\n')
  if (!text) return
  const ok = await copyToClipboard(text)
  if (ok) MessagePlugin.success(t('workbench.meeting.detail.timeline.copyDone'))
  else MessagePlugin.error(t('workbench.meeting.detail.timeline.copyFailed'))
}
</script>

<style lang="less" scoped>
.mtl {
  display: flex;
  flex-direction: column;
  min-height: 0;
}

.mtl-tools {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  margin-bottom: var(--app-space-3);
}

/* 搜索：与纸感工具条同一档胶囊 */
.mtl-search {
  display: flex;
  align-items: center;
  gap: 6px;
  width: 220px;
  height: 30px;
  padding: 0 9px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-md);
  background: var(--sop-card);
  color: var(--sop-muted);

  &:focus-within {
    border-color: color-mix(in srgb, var(--sop-moss) 45%, transparent);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--sop-moss) 6%, transparent);
  }

  input {
    flex: 1;
    min-width: 0;
    border: 0;
    outline: 0;
    background: transparent;
    font: inherit;
    font-size: var(--app-text-sm);
    color: var(--sop-ink);
  }
}

.mtl-copy {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 30px;
  padding: 0 10px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-md);
  background: var(--sop-card);
  font-size: var(--app-text-xs);
  color: var(--sop-ink-2);
  cursor: pointer;

  &:hover {
    border-color: var(--sop-line-2);
    color: var(--sop-ink);
  }

  &:disabled {
    opacity: 0.5;
    pointer-events: none;
  }
}

.mtl-empty {
  padding: 40px 0;
  text-align: center;
  font-size: var(--app-text-sm);
  color: var(--sop-muted);
}

.mtl-list {
  display: flex;
  flex-direction: column;
}

/* 原型 .utt：时间戳 / 说话人 / 正文三栏 */
.mtl-row {
  display: grid;
  grid-template-columns: 54px 62px minmax(0, 1fr);
  gap: 10px;
  padding: 6px 8px;
  border-radius: var(--app-radius-sm);
  font-size: var(--app-text-xs);
  line-height: 1.85;
  cursor: pointer;

  &:hover,
  &:focus-visible {
    background: var(--sop-surface-soft);
    outline: none;
  }

  &.is-playing {
    background: var(--sop-moss-tint);

    .mtl-ts {
      color: var(--sop-moss);
    }
  }

  &.is-gap {
    background: color-mix(in srgb, var(--sop-amber-bg) 45%, transparent);

    .mtl-ts {
      color: var(--sop-amber);
    }
  }
}

/* 缺片行没有说话人列，正文跨到末尾 */
.mtl-row.is-gap .mtl-say {
  grid-column: 2 / -1;
}

.mono {
  font-variant-numeric: tabular-nums;
}

.mtl-ts {
  padding-top: 2px;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

.mtl-who {
  display: flex;
  align-items: flex-start;
  gap: 5px;
  min-width: 0;
  padding-top: 2px;

  b {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--app-text-2xs);
    font-weight: 500;
    color: var(--sop-ink-2);
  }
}

/* 说话人色点：4 色循环，同一人整段一致 */
.spk {
  width: 6px;
  height: 6px;
  margin-top: 6px;
  flex: none;
  border-radius: var(--app-radius-pill);
}

.spk-0 { background: var(--sop-moss-bright); }
.spk-1 { background: var(--sop-blue); }
.spk-2 { background: var(--sop-amber); }
.spk-3 { background: #7b53d3; }

.mtl-say {
  min-width: 0;
  color: var(--sop-ink);
  word-break: break-word;
}

.mtl-gap-text {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--sop-amber);
}
</style>
