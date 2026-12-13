<template>
  <!-- 右侧 Journals 面板：月历卡 + 当天卡 + 说明卡（设计稿 .j-side 的三段式） -->
  <aside class="jp" :aria-label="$t('workbench.journals.panelTitle')">
    <!-- 月历卡：月份导航 + 月历 + 图例 + 计数 -->
    <section class="jp-cal">
      <div class="jp-head">
        <span class="jp-title">{{ monthLabel }}</span>
        <span class="spacer" />
        <div class="jp-nav">
          <button type="button" :aria-label="$t('workbench.journals.prevMonth')" @click="emit('month-step', -1)">
            <t-icon name="chevron-left" size="13px" />
          </button>
          <button class="jp-today" type="button" @click="emit('select', today)">{{ $t('workbench.journals.today') }}</button>
          <button type="button" :aria-label="$t('workbench.journals.nextMonth')" @click="emit('month-step', 1)">
            <t-icon name="chevron-right" size="13px" />
          </button>
        </div>
      </div>

      <JournalMonthGrid
        :month="month"
        :selected-date="selectedDate"
        :entries="entries"
        :dragging-id="draggingId"
        @select="(date) => emit('select', date)"
        @move="(payload) => emit('move', payload)"
      />
      <JournalArchiveLegend />

      <div class="jp-counts">
        <span>{{ $t('workbench.journals.monthCount', { count: summary.total }) }}</span>
        <span>{{ $t('workbench.journals.dayCount', { count: dayEntries.length }) }}</span>
      </div>
    </section>

    <!-- 当天卡：当日手记列表（可拖到其他日期）+ 新建入口 -->
    <section class="jp-day">
      <div class="jp-day-head">
        <span class="jp-day-title">{{ dayLabel }}</span>
        <span class="jp-day-count">{{ $t('workbench.journals.dayCount', { count: dayEntries.length }) }}</span>
      </div>

      <!-- 滚动时才显示滚动条，静止时完全隐去，避免右侧多出一条常驻灰条 -->
      <div class="jp-list" :class="{ 'is-scrolling': scrolling }" @scroll.passive="onScroll">
        <div
          v-for="entry in dayEntries"
          :key="entry.id"
          class="jp-row"
          :class="{ 'is-active': entry.id === selectedItemId, 'is-dragging': entry.id === draggingId }"
          role="button"
          tabindex="0"
          draggable="true"
          :aria-pressed="entry.id === selectedItemId"
          @click="emit('open', entry.id)"
          @keydown.enter.prevent="emit('open', entry.id)"
          @keydown.space.prevent="emit('open', entry.id)"
          @dragstart="onDragStart(entry.id, $event)"
          @dragend="onDragEnd"
        >
          <span class="jr-date">{{ entry.journal_date.slice(5) }}</span>
          <span class="jr-body">
            <span class="jr-title">{{ entry.title }}</span>
            <span class="jr-meta">
              <i class="jr-dot" :class="`is-${entry.archive_status}`" aria-hidden="true" />
              {{ $t(`workbench.archive.status.${entry.archive_status}`) }}
              <span class="jr-mode">{{ $t(`workbench.journals.mode.${entry.current_mode}`) }}</span>
            </span>
          </span>
          <!-- 悬停显示的删除入口：只移入回收站，二次确认由宿主页负责 -->
          <button
            class="jr-delete"
            type="button"
            draggable="false"
            :aria-label="$t('workbench.journals.deleteEntry')"
            :title="$t('workbench.journals.deleteEntry')"
            @pointerdown.stop
            @click.stop="emit('delete', entry.id)"
            @dragstart.stop.prevent
          >
            <t-icon name="delete" size="13px" />
          </button>
        </div>

        <div v-if="dayEntries.length === 0" class="jp-empty">
          {{ $t('workbench.journals.emptyDay') }}
        </div>
        <div v-else-if="truncated" class="jp-truncated">
          {{ $t('workbench.journals.truncated', { count: entries.length }) }}
        </div>
      </div>

      <button class="jp-new" type="button" @click="emit('create')">
        <t-icon name="add" size="12px" />
        {{ $t('workbench.journals.new') }}
      </button>
    </section>

    <!-- 说明卡：只解释 Journals 的定位，不放操作 -->
    <section class="jp-note">
      <div class="jp-note-head">NOTE</div>
      <p>{{ $t('workbench.journals.newHint') }}</p>
    </section>
  </aside>
</template>

<script setup lang="ts">
/**
 * Journals 右侧面板。
 *
 * 只接收已加载的月数据与当天条目，不再自行请求；
 * 拖拽只上抛 { id, date }，改期与回滚由 JournalsView 负责。
 */
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAutoHideScroll } from '@/composables/useAutoHideScroll'
import JournalMonthGrid from './JournalMonthGrid.vue'
import JournalArchiveLegend from './JournalArchiveLegend.vue'
import { groupByDate, monthSummary } from '@/workbench/journals/month-cells'
import { todayISO } from '@/workbench/journals/date-only'
import type { WorkbenchJournalEntry } from '@/types/workbench'

const props = defineProps<{
  month: string
  selectedDate: string
  selectedItemId: string
  entries: WorkbenchJournalEntry[]
  truncated: boolean
}>()

const emit = defineEmits<{
  select: [date: string]
  'month-step': [delta: number]
  open: [id: string]
  create: []
  move: [payload: { id: string; date: string }]
  delete: [id: string]
}>()

const { t, locale } = useI18n()
const today = todayISO()
const draggingId = ref('')
/** 列表滚动状态：驱动滚动条显隐 */
const { scrolling, onScroll } = useAutoHideScroll()

const monthLabel = computed(() => {
  void locale.value
  const year = props.month.slice(0, 4)
  const mon = Number(props.month.slice(5, 7))
  return t('workbench.journals.monthLabel', { year, month: mon })
})

const grouped = computed(() => groupByDate(props.entries))
const dayEntries = computed(() => grouped.value.get(props.selectedDate) ?? [])
const summary = computed(() => monthSummary(props.entries, props.month))

/** 当天卡标题：只写「12 月 13 日」，条数单独放右侧 */
const dayLabel = computed(() => {
  void locale.value
  return t('workbench.journals.dateLabel', {
    month: Number(props.selectedDate.slice(5, 7)),
    day: Number(props.selectedDate.slice(8, 10)),
  })
})

function onDragStart(id: string, event: DragEvent) {
  // 从删除按钮起手不触发整行拖拽（改期只允许拖条目主体）
  if ((event.target as HTMLElement | null)?.closest?.('.jr-delete')) {
    event.preventDefault()
    return
  }
  draggingId.value = id
  // 保留 text/plain 便于浏览器允许 drop；真实 id 走 props 传递更可靠
  event.dataTransfer?.setData('text/plain', id)
  if (event.dataTransfer) event.dataTransfer.effectAllowed = 'move'
}

function onDragEnd() {
  draggingId.value = ''
}
</script>

<style lang="less" scoped>
@import '@/components/css/auto-hide-scrollbar.less';

/* 右侧栏本身不画卡片：月历 / 当天 / 说明是三张独立纸卡 */
.jp {
  width: auto;
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
  min-height: 0;
}

.jp-cal,
.jp-day {
  flex: none;
  display: flex;
  flex-direction: column;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-card);
  overflow: hidden;
}

/* 当天卡吃掉剩余高度，列表在卡内滚动 */
.jp-day {
  flex: 1;
  min-height: 0;
}

.jp-head {
  display: flex;
  align-items: center;
  gap: var(--app-space-1);
  padding: var(--app-space-3) var(--app-space-3) var(--app-space-2);
  border-bottom: 1px solid var(--sop-line);
  margin-bottom: var(--app-space-1);
}

.jp-title {
  font-family: var(--sop-serif);
  font-size: var(--app-text-md);
  font-weight: 600;
  color: var(--sop-ink);
}

.spacer {
  flex: 1;
}

.jp-nav {
  display: flex;
  align-items: center;
  gap: 2px;

  button {
    width: 22px;
    height: 22px;
    display: grid;
    place-items: center;
    border-radius: var(--app-radius-xs);
    color: var(--sop-muted);

    &:hover {
      background: var(--sop-surface-soft);
      color: var(--sop-ink);
    }
  }

  .jp-today {
    width: auto;
    padding: 0 var(--app-space-1);
    font-size: var(--app-text-2xs);
  }
}

/* 计数是纯文字行，不用底色块，避免和月历卡打架 */
.jp-counts {
  display: flex;
  justify-content: space-between;
  padding: var(--app-space-2) var(--app-space-3) var(--app-space-3);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

.jp-day-head {
  flex: none;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: var(--app-space-3) var(--app-space-3) var(--app-space-2);
  border-bottom: 1px solid var(--sop-line);
}

.jp-day-title {
  font-family: var(--sop-serif);
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--sop-ink);
}

.jp-day-count {
  margin-left: auto;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

.jp-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: var(--app-space-1) var(--app-space-2);
  /* 滚动条静止时完全透明，滚动中才显形（见 auto-hide-scrollbar.less） */
  .auto-hide-scrollbar();
}

.jp-row {
  width: 100%;
  box-sizing: border-box;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  margin-bottom: var(--app-space-1);
  padding: var(--app-space-2);
  border: 1px solid transparent;
  border-radius: var(--app-radius-sm);
  text-align: left;
  cursor: grab;

  &:hover {
    background: var(--sop-surface-soft);
  }

  &:focus-visible {
    outline: 2px solid color-mix(in srgb, var(--sop-moss) 35%, transparent);
    outline-offset: -2px;
  }

  &.is-active {
    border-color: color-mix(in srgb, var(--sop-moss) 22%, transparent);
    background: var(--sop-moss-tint);
  }

  &.is-dragging {
    opacity: 0.45;
  }
}

/* 删除入口：默认隐藏，悬停或键盘聚焦到该行时出现 */
.jr-delete {
  flex: none;
  width: 24px;
  height: 24px;
  display: grid;
  place-items: center;
  border-radius: var(--app-radius-xs);
  color: var(--sop-muted);
  opacity: 0;
  pointer-events: none;
  cursor: pointer;
  transition:
    opacity var(--app-motion-fast) ease,
    color var(--app-motion-fast) ease,
    background-color var(--app-motion-fast) ease;

  &:hover {
    background: var(--sop-red-bg);
    color: var(--sop-red);
  }
}

.jp-row:hover .jr-delete,
.jp-row:focus-within .jr-delete {
  opacity: 1;
  pointer-events: auto;
}

.jr-date {
  flex: none;
  width: 32px;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
  font-variant-numeric: tabular-nums;
}

.jr-body {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.jr-title {
  overflow: hidden;
  font-size: var(--app-text-sm);
  color: var(--sop-ink);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.jr-meta {
  display: flex;
  align-items: center;
  gap: var(--app-space-1);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

.jr-dot {
  width: 4px;
  height: 4px;
  flex: none;
  border-radius: var(--app-radius-pill);
}

.jr-mode {
  margin-left: auto;
}

.is-active.jr-dot { background: var(--sop-moss); }
.is-processing.jr-dot { background: var(--sop-blue); }
.is-stale.jr-dot { background: var(--sop-amber); }
.is-partial.jr-dot { background: var(--sop-red); }
.is-none.jr-dot { background: var(--sop-line-2); }
.is-deleted.jr-dot { background: var(--sop-muted); opacity: 0.55; }

.jp-empty {
  padding: var(--app-space-3);
  font-size: var(--app-text-xs);
  line-height: 1.9;
  color: var(--sop-muted);
}

.jp-truncated {
  padding: 0 var(--app-space-3) var(--app-space-2);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

/* 新建入口：卡内一条描边按钮，与设计稿一致 */
.jp-new {
  flex: none;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  height: 30px;
  margin: 0 var(--app-space-3) var(--app-space-3);
  border: 1px solid var(--sop-line-2);
  border-radius: var(--app-radius-sm);
  background: var(--sop-card);
  font-size: var(--app-text-xs);
  color: var(--sop-ink-2);
  cursor: pointer;
  transition:
    border-color var(--app-motion-fast) ease,
    color var(--app-motion-fast) ease;

  &:hover {
    border-color: color-mix(in srgb, var(--sop-moss) 45%, transparent);
    color: var(--sop-moss);
  }
}

/* 说明卡：虚线描边，纯说明不带操作 */
.jp-note {
  flex: none;
  padding: var(--app-space-3);
  border: 1px dashed var(--sop-line-2);
  border-radius: var(--app-radius-lg);
}

.jp-note-head {
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.16em;
  color: var(--sop-muted);
}

.jp-note p {
  margin: var(--app-space-1) 0 0;
  font-size: var(--app-text-2xs);
  line-height: 1.75;
  color: var(--sop-muted);
}
</style>
