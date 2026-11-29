<template>
  <!-- 纪要 Tab（对齐原型 .sum-head / .sum-sec / .sum-item） -->
  <div class="msum">
    <div class="msum-head">
      <div class="msum-title">{{ summary?.title || record.title || t('workbench.meeting.untitled') }}</div>
      <div class="msum-facts">
        <span class="mono">{{ formatMeetingTimestamp(record.duration_ms) }}</span>
        <span>{{ t('workbench.meeting.detail.speakers', { count: attendeeCount }) }}</span>
        <span>{{ t('workbench.meeting.summary.actionCount', { count: actionItems.length }) }}</span>
        <span class="msum-ai">
          <t-icon name="star" size="12px" />
          {{ t('workbench.meeting.summary.aiNote') }}
        </span>
      </div>
      <!-- 纪要的引导段落：summary 里没有独立字段，取第一条要点之前的上下文无从还原，
           因此这里只在 title 与录音标题不同时补一句「AI 归纳的主题」，不臆造正文。 -->
      <p v-if="leadText" class="msum-lead">{{ leadText }}</p>
    </div>

    <div v-if="!hasAnySection && actionItems.length === 0" class="msum-empty">
      <t-icon name="info-circle" size="18px" />
      <span>{{ t('workbench.meeting.summary.empty') }}</span>
    </div>

    <!-- 四个分区：空分区整段不渲染，避免一屏四个「暂无」 -->
    <section v-for="section in sections" :key="section.key" class="msum-sec" :class="`is-${section.key}`">
      <h4>
        <span class="msum-n">{{ section.no }}</span>
        {{ section.title }}
        <span class="msum-count">{{ section.points.length }}</span>
      </h4>
      <div
        v-for="(point, index) in section.points"
        :key="`${section.key}-${index}`"
        class="msum-item"
        role="button"
        tabindex="0"
        @click="emit('seek', point.atMs)"
        @keydown.enter.prevent="emit('seek', point.atMs)"
        @keydown.space.prevent="emit('seek', point.atMs)"
      >
        <button type="button" class="msum-ts mono" @click.stop="emit('seek', point.atMs)">
          {{ formatMeetingTimestamp(point.atMs) }}
        </button>
        <span class="msum-text">{{ point.text }}</span>
      </div>
    </section>

    <!-- 事项预览：与事项 Tab 同一个行组件，但这里不可勾选 -->
    <!-- 不跟四个固定分区共用编号：分区是 1-4 的固定顺序（空分区不渲染也不重排），
         事项是另一类内容，编号只能靠 sections.length 猜，猜出来还会撞车（只剩阻塞时
         是 4，事项也变成 2）。给它一个固定文字标签，不再参与数字序号。 -->
    <section v-if="actionItems.length > 0" class="msum-sec is-actions">
      <h4>
        <span class="msum-tag">{{ t('workbench.meeting.summary.actions') }}</span>
        <span class="msum-count">{{ actionItems.length }}</span>
        <button type="button" class="msum-more" @click="emit('showActions')">
          {{ t('workbench.meeting.summary.viewAll') }}
        </button>
      </h4>
      <MeetingActionRow
        v-for="(item, index) in actionItems.slice(0, 3)"
        :key="`preview-${index}`"
        :item="item"
        :checked="false"
        :selectable="false"
        @seek="emit('seek', item.atMs)"
      />
    </section>
  </div>
</template>

<script setup lang="ts">
/**
 * 纪要 Tab。
 *
 * 为什么单独成组件：MeetingDetail 已经背着播放器时钟、轮询与音频修复，
 * 纪要与事项再塞进去会轻易越过 900 行。这里只做展示，跳播仍由父层
 * 的 `seekTo` 承担——时间轴与纪要必须走同一条跳播路径，否则两边对
 * 「待跳位置」的处理会分叉。
 */
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import MeetingActionRow from './MeetingActionRow.vue'
import { formatMeetingTimestamp } from '@/workbench/meeting-slice'
import { buildMeetingSpeakerRows } from '@/workbench/meeting-speakers'
import type { MeetingPoint, MeetingRecording, MeetingSummary } from '@/types/workbench'

const props = defineProps<{
  record: MeetingRecording
  summary: MeetingSummary | null
}>()

const emit = defineEmits<{
  seek: [ms: number]
  /** 「全部」：切到事项 Tab */
  showActions: []
}>()

const { t } = useI18n()

const actionItems = computed(() => props.summary?.actionItems ?? [])

/**
 * 参会人数。
 *
 * 优先用纪要里的 attendees（模型按发言人映射提炼的真实姓名），它比
 * 说话人行数更贴近「来了几个人」；模型没给时退回与侧栏同一份行集。
 */
const attendeeCount = computed(() => {
  const attendees = props.summary?.attendees ?? []
  if (attendees.length > 0) return attendees.length
  return buildMeetingSpeakerRows(props.record).length
})

/** 分区顺序与编号固定 1-4：空分区不渲染，但编号仍按固定顺序给（不重新连号）。 */
const sections = computed(() => {
  const summary = props.summary
  if (!summary) return []
  const rows: Array<{
    key: string
    no: number
    title: string
    points: MeetingPoint[]
  }> = [
    { key: 'points', no: 1, title: t('workbench.meeting.summary.points'), points: summary.keyPoints ?? [] },
    { key: 'decisions', no: 2, title: t('workbench.meeting.summary.decisions'), points: summary.decisions ?? [] },
    { key: 'questions', no: 3, title: t('workbench.meeting.summary.questions'), points: summary.openQuestions ?? [] },
    { key: 'blockers', no: 4, title: t('workbench.meeting.summary.blockers'), points: summary.blockers ?? [] },
  ]
  return rows.filter((row) => row.points.length > 0)
})

const hasAnySection = computed(() => sections.value.length > 0)

/**
 * 引导段落。
 *
 * MeetingSummary 没有「概述」字段，模型只给结构化条目。硬把第一条要点
 * 复制成概述会让同一句话在一屏出现两次，所以这里只在模型给出的标题与录音
 * 标题不同时，用那句标题充当「本次会议主题」——它确实是模型对全文的归纳。
 */
const leadText = computed(() => {
  const title = props.summary?.title?.trim()
  const recordTitle = (props.record.title ?? '').trim()
  if (!title || title === recordTitle) return ''
  return t('workbench.meeting.summary.lead', { title })
})
</script>

<style lang="less" scoped>
/* 原型 .sum-head：浅绿渐变底 + 绿色描边 */
.msum-head {
  padding: 12px 14px;
  border: 1px solid var(--td-brand-color-2);
  border-radius: var(--app-radius-xl);
  background: linear-gradient(135deg, var(--td-brand-color-1), var(--td-bg-color-container));
}

.msum-title {
  font-size: var(--app-text-lg);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.msum-facts {
  display: flex;
  flex-wrap: wrap;
  gap: 14px;
  margin-top: 6px;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.msum-ai {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  margin-left: auto;
  color: var(--td-brand-color-7);
}

.msum-lead {
  margin: 10px 0 0;
  font-size: var(--app-text-sm);
  line-height: 1.85;
  color: var(--td-text-color-secondary);
}

.msum-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-2);
  padding: 40px 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

/* 原型 .sum-sec */
.msum-sec {
  margin-top: 14px;
}

.msum-sec h4 {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 0 0 8px;
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-secondary);
}

.msum-n {
  width: 18px;
  height: 18px;
  display: grid;
  place-items: center;
  border-radius: var(--app-radius-xs);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-2xs);
  font-weight: 600;
}

.msum-count {
  font-size: var(--app-text-2xs);
  font-weight: 400;
  color: var(--td-text-color-placeholder);
}

/* 事项分区的固定文字标签：与数字序号同尺寸，让两行标题的基线对齐 */
.msum-tag {
  padding: 0 5px;
  height: 18px;
  display: inline-flex;
  align-items: center;
  border-radius: var(--app-radius-xs);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-2xs);
  font-weight: 600;
}

.msum-more {
  margin-left: auto;
  font-size: var(--app-text-xs);
  font-weight: 400;
  color: var(--td-brand-color-7);

  &:hover {
    text-decoration: underline;
    text-underline-offset: 2px;
  }
}

.msum-item {
  display: flex;
  gap: 9px;
  padding: 8px 10px;
  border: 1px solid transparent;
  border-radius: var(--app-radius-md);
  font-size: var(--app-text-sm);
  line-height: 1.75;
  cursor: pointer;

  &:hover,
  &:focus-visible {
    background: var(--td-bg-color-container-hover);
    border-color: var(--td-component-stroke);
    outline: none;
  }
}

.msum-ts {
  flex: none;
  height: 19px;
  padding: 0 6px;
  margin-top: 1px;
  display: inline-flex;
  align-items: center;
  border-radius: var(--app-radius-xs);
  background: var(--td-brand-color-1);
  color: var(--td-brand-color-7);
  font-family: var(--app-font-mono, monospace);
  font-size: var(--app-text-2xs);
}

/* 由分区决定时间点配色，与原型 .decision / .question / .blocker 一致 */
.msum-sec.is-decisions .msum-ts {
  background: var(--td-brand-color-1);
  color: var(--td-brand-color-7);
}

.msum-sec.is-questions .msum-ts {
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
}

.msum-sec.is-blockers .msum-ts {
  background: var(--td-warning-color-1);
  color: var(--td-warning-color-7);
}

.msum-text {
  min-width: 0;
  color: var(--td-text-color-primary);
  word-break: break-word;
}

.mono {
  font-variant-numeric: tabular-nums;
}
</style>
