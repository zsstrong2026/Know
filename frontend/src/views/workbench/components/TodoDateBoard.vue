<template>
  <!--
    To-do 日期分组视图（对照 docs/design/workbench-todo-redesign-v1.html）。

    为什么自绘：设计稿按「今天 / 明天 / 本周内 / 以后 / 已完成」分组，
    这是相对时间语义，上游 database 视图只能按列的原始值分组，做不到。
    数据与写入都走同一个 dataSource：这里只读行、只上抛勾选与打开，
    行内字段编辑仍交给行详情抽屉。
  -->
  <section class="todo-board" :class="`is-${view}`">
    <!-- 简报：今天还剩多少、逾期多少；右侧四格统计，点一格即按该类筛选 -->
    <section class="brief">
      <div>
        <div class="eyebrow">
          <span class="pulse" />
          <span>{{ t('workbench.todo.paperEyebrow') }}</span>
          <span class="eyebrow-date">{{ todayLabel }}</span>
        </div>
        <h1>{{ headline }}</h1>
        <p class="brief-sub">{{ t('workbench.todo.paperHint') }}</p>
        <div class="chips">
          <span class="chip"><i />{{ t('workbench.todo.group.today') }} {{ stats.today }}</span>
          <span class="chip"><i class="is-over" />{{ t('workbench.todo.overdue') }} {{ stats.overdue }}</span>
          <span v-for="item in priorityStats" :key="item.priority" class="chip">
            <i :class="item.tone" />{{ item.priority }} {{ item.count }}
          </span>
          <span class="chip"><i class="is-done" />{{ t('workbench.todo.group.done') }} {{ stats.done }}</span>
        </div>
      </div>
      <div class="stats">
        <button
          v-for="card in statCards"
          :key="card.key"
          type="button"
          class="stat"
          :class="{ 'is-on': filter === card.key }"
          @click="filter = card.key"
        >
          <span class="stat-k"><i :class="card.tone" />{{ card.label }}</span>
          <span class="stat-v">{{ card.value }}<small>{{ t('workbench.todo.unitTask') }}</small></span>
        </button>
      </div>
    </section>

    <!-- 工具条：搜索 + 范围胶囊 + 总数（设计稿 .toolbar） -->
    <div class="td-toolbar">
      <label class="td-search">
        <t-icon name="search" size="13px" />
        <input
          v-model="keyword"
          type="search"
          :placeholder="t('workbench.todo.searchPlaceholder')"
          :aria-label="t('workbench.todo.searchPlaceholder')"
        />
      </label>
      <div class="bfilters">
        <button
          v-for="option in filterOptions"
          :key="option.value"
          type="button"
          class="bpill"
          :class="{ 'is-on': filter === option.value }"
          @click="filter = option.value"
        >
          {{ option.label }}
        </button>
      </div>
      <span class="spacer" />
      <!-- 右侧：共 N 条 + 视图切换。设计稿用绝对定位贴齐主视图右边缘（右栏宽度 + 间距） -->
      <div class="td-viewswitch">
        <span class="td-count">{{ t('workbench.todo.countTotal', { count: visibleRows.length }) }}</span>
        <div class="td-seg" role="group" :aria-label="t('workbench.database.menu.layout')">
          <button
            v-for="option in viewOptions"
            :key="option.value"
            type="button"
            class="td-seg-btn"
            :class="{ 'is-on': option.active }"
            @click="emit('view', option.value)"
          >
            {{ option.label }}
          </button>
        </div>
      </div>
    </div>

    <!-- 主视图 + 右侧栏（待确认 / 本周节奏 / 说明），与设计稿 .columns 同构 -->
    <div class="td-body">
      <div class="td-main">
        <!-- 表格：一张纸上的台账，列头 + 按截止日分组的行 -->
        <template v-if="view === 'table'">
          <div class="tsheet">
            <div class="tbl-head">
              <span class="th-check" />
              <span>{{ t('workbench.todo.colTitle') }}</span>
              <span>{{ t('workbench.todo.colPriority') }}</span>
              <span>{{ t('workbench.todo.colSource') }}</span>
              <span>{{ t('workbench.todo.colGoal') }}</span>
              <span class="th-due">{{ t('workbench.todo.colDue') }}</span>
              <span class="th-op" />
            </div>

            <section v-for="group in groups" :key="group.key" class="tgroup">
              <div class="tgroup-head">
                <span class="tgroup-name">{{ group.label }}</span>
                <span v-if="group.dateText" class="tgroup-date">{{ group.dateText }}</span>
                <span class="tgroup-bar"><i :style="{ width: `${group.pct}%` }" /></span>
                <span class="tgroup-count">{{ group.doneCount }} / {{ group.rows.length }}</span>
              </div>

              <div
                v-for="row in group.rows"
                :key="row.rowId"
                class="trow"
                :class="{ 'is-done': row.done, 'is-over': isOverdue(row) }"
                @click="emit('open', row)"
              >
                <button
                  class="tcheck"
                  type="button"
                  :aria-pressed="row.done"
                  :aria-label="row.done ? t('workbench.todo.markUndone') : t('workbench.todo.markDone')"
                  :disabled="readonly"
                  @click.stop="emit('toggle', row)"
                >
                  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3">
                    <path d="M4 12l6 6L20 6" />
                  </svg>
                </button>

                <div class="tbody">
                  <span class="ttitle">{{ row.title || t('workbench.item.untitled') }}</span>
                  <span v-if="row.sourceDoc" class="tsub">↳ {{ row.sourceDoc }}</span>
                </div>

                <span class="tpri" :class="priorityClass(row.priority)">{{ row.priority || '—' }}</span>

                <span class="tsrc" :class="sourceTone(row)">
                  <i class="tdot" /><span class="tsrc-text">{{ row.source || t('workbench.todo.manual') }}</span>
                </span>

                <span class="tgoal" :class="{ 'is-empty': !row.goal }" :title="row.goal || undefined">
                  {{ row.goal || '—' }}
                </span>

                <span class="tdue" :class="{ 'is-over': isOverdue(row) }">{{ dueCell(row) }}</span>

                <button
                  class="tmore"
                  type="button"
                  :aria-label="t('workbench.item.more')"
                  @click.stop="emit('open', row)"
                >
                  ⋯
                </button>
              </div>

              <div v-if="group.rows.length === 0" class="tempty">{{ t('workbench.todo.emptyGroup') }}</div>
            </section>
          </div>
        </template>

    <!-- 看板：五列泳道，卡片用优先级左侧色条，列底是虚线「添加事项」 -->
    <div v-else-if="view === 'board'" class="kcols">
      <div v-for="group in groups" :key="group.key" class="kcol">
        <div class="khead">
          <span class="kname">{{ group.label }}</span>
          <span class="kn">{{ group.rows.length }}</span>
        </div>
        <!-- 添加入口统一放在列头下方，五列位置一致 -->
        <button class="kadd" type="button" @click="emit('add-row')">
          <t-icon name="add" size="11px" />
          {{ t('workbench.todo.addGroup') }}
        </button>
        <!-- 卡片滚动区：列头与「添加事项」固定，数量多时只在列内滚动 -->
        <div class="kcards">
          <div
            v-for="row in group.rows"
            :key="row.rowId"
            class="kcard"
            :class="[priorityClass(row.priority), { 'is-done': row.done, 'is-over': isOverdue(row) }]"
            @click="emit('open', row)"
          >
            <span class="kt">{{ row.title || t('workbench.item.untitled') }}</span>
            <span class="kmeta">
              <i class="tdot" :class="{ 'is-over': isOverdue(row) }" />
              {{ row.source || t('workbench.todo.manual') }}
              <template v-if="row.sourceDoc"> · {{ row.sourceDoc }}</template>
            </span>
            <div class="kfoot">
              <span class="tpri" :class="priorityClass(row.priority)">{{ row.priority || '—' }}</span>
              <span class="kdue" :class="{ 'is-over': isOverdue(row) }">
                {{ dueText(row) || t('workbench.todo.noDue') }}
              </span>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- 日历：月视图，按截止日铺事项，P0/P1/P2 用底色区分 -->
    <div v-else-if="view === 'calendar'" class="tcal">
      <div class="tcal-head">
        <span class="tcal-month">{{ calendarMonthLabel }}</span>
        <div class="tcal-nav">
          <button type="button" :aria-label="t('workbench.journals.prevMonth')" @click="shiftCalendarMonth(-1)">‹</button>
          <button type="button" :aria-label="t('workbench.journals.nextMonth')" @click="shiftCalendarMonth(1)">›</button>
        </div>
        <div class="tcal-legend">
          <em><i class="is-p0" />P0</em>
          <em><i class="is-p1" />P1</em>
          <em><i class="is-p2" />P2</em>
        </div>
      </div>
      <div class="tcal-week">
        <span v-for="head in weekHeads" :key="head">{{ head }}</span>
      </div>
      <div class="tcal-grid">
        <div
          v-for="cell in calendarCells"
          :key="cell.date"
          class="tcal-cell"
          :class="{ 'is-out': !cell.inMonth, 'is-today': cell.isToday }"
        >
          <span class="tcal-d">{{ cell.day }}</span>
          <button
            v-for="item in cell.items"
            :key="item.rowId"
            type="button"
            class="tcal-item"
            :class="[priorityClass(item.priority), { 'is-done': item.done }]"
            :title="item.title"
            @click="emit('open', item)"
          >
            {{ item.title || t('workbench.item.untitled') }}
          </button>
          <span v-if="cell.more > 0" class="tcal-more">+{{ cell.more }}</span>
          <!-- 悬停才出现的快捷新建：直接带上这一格的日期 -->
          <button
            class="tcal-add"
            type="button"
            :aria-label="t('workbench.todo.addGroup')"
            :title="t('workbench.todo.addGroup')"
            @click.stop="emit('add-row', cell.date)"
          >
            <t-icon name="add" size="11px" />
          </button>
        </div>
      </div>
      <div class="tcal-foot">
        <span>{{ t('workbench.todo.countTotal', { count: calendarMonthCount }) }}</span>
      </div>
    </div>

    <!-- 甘特：左侧事项名 + 右侧时间轴，日 / 周 / 月三档刻度 -->
    <div v-else class="tgantt">
      <div class="gt-top">
        <span class="gt-title">{{ t('workbench.todo.viewGantt') }}</span>
        <div class="gt-seg" role="group" :aria-label="t('workbench.todo.ganttDate')">
          <button
            v-for="scale in ganttScales"
            :key="scale.value"
            type="button"
            :class="{ 'is-on': ganttScale === scale.value }"
            @click="ganttScale = scale.value"
          >
            {{ scale.label }}
          </button>
        </div>
        <span class="gt-range">{{ ganttRangeLabel }}</span>
      </div>
      <div class="gt-head">
        <div class="gt-hname">{{ t('workbench.todo.ganttDate') }}</div>
        <div class="gt-days" :style="{ gridTemplateColumns: `repeat(${ganttTicks.length}, minmax(0, 1fr))` }">
          <span v-for="tick in ganttTicks" :key="tick.key" :class="{ 'is-today': tick.isToday }">{{ tick.label }}</span>
        </div>
      </div>
      <div class="gt-body">
        <div v-for="row in ganttRows" :key="row.rowId" class="gt-row" @click="onRowClick(row)">
          <div class="gt-label">
            <span class="tpri" :class="priorityClass(row.priority)">{{ row.priority || '—' }}</span>
            <span class="gt-name">{{ row.title || t('workbench.item.untitled') }}</span>
          </div>
          <div class="gt-track" :style="{ backgroundSize: `calc(100% / ${ganttTicks.length}) 100%` }">
            <span
              v-if="row.bar"
              class="gt-bar"
              :class="[priorityClass(row.priority), { 'is-over': isOverdue(row), 'is-dragging': dragRowId === row.rowId }]"
              :style="{ left: `${row.bar.left}%`, width: `${row.bar.width}%` }"
              @pointerdown="onBarPointerDown(row, $event, 'move')"
              @click.stop="onRowClick(row)"
            >
              <span class="gt-handle is-start" @pointerdown.stop="onBarPointerDown(row, $event, 'start')" />
              <span class="gt-bar-label">{{ row.barLabel }}</span>
              <span class="gt-handle is-end" @pointerdown.stop="onBarPointerDown(row, $event, 'end')" />
            </span>
          </div>
        </div>
        <div v-if="!ganttRows.length" class="gt-empty">{{ t('workbench.todo.emptyGroup') }}</div>
      </div>
    </div>
      </div>

      <aside class="td-rail">
        <!-- 待确认：来自文档归档 / IM 识别的候选，确认即写入本表 -->
        <section class="rail-card">
          <div class="rail-head">
            <span>{{ t('workbench.todo.railPending') }}</span>
            <span class="rail-n">{{ candidates.length }}</span>
          </div>
          <div v-if="candidates.length" class="rail-list">
            <div v-for="item in candidates" :key="item.id" class="rail-item">
              <span class="ri-title">{{ item.title }}</span>
              <span v-if="item.due" class="ri-meta">{{ item.due }}</span>
              <div class="ri-acts">
                <button class="ri-confirm" type="button" @click="emit('confirm-candidate', item.id)">
                  {{ t('workbench.todo.confirm') }}
                </button>
                <button class="ri-dismiss" type="button" @click="emit('dismiss-candidate', item.id)">
                  {{ t('workbench.candidates.ignore') }}
                </button>
              </div>
            </div>
          </div>
          <p v-else class="rail-empty">{{ t('workbench.todo.railPendingEmpty') }}</p>
        </section>

        <!-- 本周节奏：按截止日分布在周一到周日，柱高相对本周最大值 -->
        <section class="rail-card">
          <div class="rail-head">
            <span>{{ t('workbench.todo.railRhythm') }}</span>
            <span class="rail-n">W{{ weekNo }}</span>
          </div>
          <div class="rail-bars" aria-hidden="true">
            <div v-for="day in weekBars" :key="day.date" class="rail-bar" :class="{ 'is-today': day.isToday }">
              <i :style="{ height: `${day.height}%` }" />
              <span>{{ day.week }}</span>
            </div>
          </div>
          <div class="rail-cap">
            <span>{{ t('workbench.todo.railDone') }}</span>
            <b>{{ weekDone }}</b>
          </div>
          <div class="rail-cap">
            <span>{{ t('workbench.todo.railOverdue') }}</span>
            <b>{{ stats.overdue }}</b>
          </div>
        </section>

        <!-- 说明卡：只解释边界，不放操作 -->
        <section class="rail-note">
          <div class="rail-note-head">NOTE</div>
          <p>{{ t('workbench.todo.paperHint') }}</p>
        </section>
      </aside>
    </div>
  </section>
</template>

<script setup lang="ts">
/**
 * To-do 日期分组视图。
 *
 * 分组口径（与设计稿一致）：
 *   - 已完成：勾选即归入最后一组，不再看截止日；
 *   - 今天：截止日 ≤ 今天（逾期的也留在这里，截止文案标红）；
 *   - 明天：截止日为明天；
 *   - 本周内：去除今天、明天后，截止日仍落在本周（周一至周日）的剩余几天；
 *   - 以后：无截止日，或截止日在下一周及更晚。
 */
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { addDays, parseDate, shiftMonth, todayISO } from '@/workbench/journals/date-only'
import { WORKBENCH_SOURCE_OPTIONS } from '@/workbench/editor/database-columns'
import type { TodoRow } from '@/workbench/editor/database-session'

const props = defineProps<{
  rows: TodoRow[]
  /** 当前视图：由宿主顶栏切换，四种视图都在本组件内渲染，不再跳上游视图 */
  view: 'table' | 'board' | 'calendar' | 'gantt'
  readonly: boolean
  /** 右栏「待确认」候选：确认后写入本表，忽略后不再提示 */
  candidates?: Array<{ id: string; title: string; due: string }>
}>()

const emit = defineEmits<{
  toggle: [row: TodoRow]
  open: [row: TodoRow]
  view: [mode: string]
  'add-row': [dueIso?: string]
  'move-range': [payload: { rowId: string; startIso: string; dueIso: string }]
  'confirm-candidate': [id: string]
  'dismiss-candidate': [id: string]
}>()

const { t, locale } = useI18n()

type GroupKey = 'today' | 'tomorrow' | 'week' | 'later' | 'done'

const ORDER: GroupKey[] = ['today', 'tomorrow', 'week', 'later', 'done']

/** 今天与目标日相差的天数；无法解析时按「以后」处理。 */
function dayDiff(iso: string): number {
  const today = parseDate(todayISO())
  const target = parseDate(iso)
  if (today == null || target == null) return Number.POSITIVE_INFINITY
  return Math.round((target - today) / 86_400_000)
}

/** 本周（周一至周日）的最后一天；与右栏「本周节奏」同一周口径。 */
function weekEndISO(): string {
  return addDays(mondayISO(), 6)
}

function groupOf(row: TodoRow): GroupKey {
  if (row.done) return 'done'
  if (!row.dueIso) return 'later'
  const diff = dayDiff(row.dueIso)
  if (diff <= 0) return 'today'
  if (diff === 1) return 'tomorrow'
  // 本周内：去掉今天与明天后，仍落在本周（周一至周日）的剩余日期
  if (diff >= 2 && row.dueIso <= weekEndISO()) return 'week'
  return 'later'
}

function labelOf(key: GroupKey): string {
  return t(`workbench.todo.group.${key}`)
}

function weekdayText(iso: string): string {
  const stamp = parseDate(iso)
  if (stamp == null) return ''
  return new Date(stamp).toLocaleDateString(locale.value, { weekday: 'short' })
}

function monthDay(iso: string): string {
  const stamp = parseDate(iso)
  if (stamp == null) return iso
  const date = new Date(stamp)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(date.getUTCMonth() + 1)} / ${pad(date.getUTCDate())}`
}

/** 组头日期：今天/明天写「月 / 日 · 周几」，本周写区间，以后写「无明确截止」。 */
function dateTextOf(key: GroupKey): string {
  const today = todayISO()
  if (key === 'today') return `${monthDay(today)} · ${weekdayText(today)}`
  if (key === 'tomorrow') {
    const tomorrow = addDays(today, 1)
    return `${monthDay(tomorrow)} · ${weekdayText(tomorrow)}`
  }
  if (key === 'week') {
    // 与分组口径一致：今天 +2 到本周周日；周六/周日时本周已无剩余日期
    const start = addDays(today, 2)
    const end = weekEndISO()
    if (start > end) return ''
    return start === end ? monthDay(start) : `${monthDay(start)} – ${monthDay(end)}`
  }
  if (key === 'later') return t('workbench.todo.noDue')
  return ''
}

const groups = computed(() =>
  ORDER.map((key) => {
    const rows = visibleRows.value
      .filter((row) => groupOf(row) === key)
      .sort((a, b) => (a.dueIso || '9999').localeCompare(b.dueIso || '9999'))
    const doneCount = rows.filter((row) => row.done).length
    return {
      key,
      label: labelOf(key),
      dateText: dateTextOf(key),
      rows,
      doneCount,
      pct: rows.length ? Math.round((doneCount / rows.length) * 100) : 0,
    }
  }),
)

// ---- 顶部统计与范围筛选（设计稿口径：今天 / 本周 / 逾期 / 已完成）----
type FilterKey = 'all' | 'today' | 'week' | 'overdue' | 'done'

const filter = ref<FilterKey>('all')
/** 关键词：只匹标题、来源与来源文档，不做全文检索 */
const keyword = ref('')

/** 简报标题：今天还剩几件，有逾期时补一句（与设计稿同措辞） */
const headline = computed(() =>
  stats.value.overdue
    ? t('workbench.todo.paperHeadlineOverdue', {
        today: stats.value.today,
        overdue: stats.value.overdue,
      })
    : t('workbench.todo.paperHeadline', { today: stats.value.today }),
)

const todayLabel = computed(() => {
  const iso = todayISO()
  return `${iso.slice(0, 4)} / ${iso.slice(5, 7)} / ${iso.slice(8, 10)}`
})

const stats = computed(() => {
  let today = 0
  let week = 0
  let overdue = 0
  let done = 0
  for (const row of props.rows) {
    const key = groupOf(row)
    if (row.done) {
      done += 1
      continue
    }
    if (key === 'today') today += 1
    // 「本周内」与分组同口径：只统计去除今天、明天后的本周剩余日期
    if (key === 'week') week += 1
    if (isOverdue(row)) overdue += 1
  }
  return { today, week, overdue, done }
})

/** 四格统计同时充当范围筛选：点哪一格就只看那一类。 */
const statCards = computed(() => [
  { key: 'today' as FilterKey, label: t('workbench.todo.group.today'), value: stats.value.today, tone: 'is-today' },
  { key: 'week' as FilterKey, label: t('workbench.todo.group.week'), value: stats.value.week, tone: 'is-week' },
  { key: 'overdue' as FilterKey, label: t('workbench.todo.overdue'), value: stats.value.overdue, tone: 'is-over' },
  { key: 'done' as FilterKey, label: t('workbench.todo.group.done'), value: stats.value.done, tone: 'is-done' },
])

const filterOptions = computed(() => [
  { value: 'all' as FilterKey, label: t('workbench.todo.filterAll') },
  { value: 'today' as FilterKey, label: t('workbench.todo.group.today') },
  { value: 'week' as FilterKey, label: t('workbench.todo.group.week') },
  { value: 'overdue' as FilterKey, label: t('workbench.todo.overdue') },
  { value: 'done' as FilterKey, label: t('workbench.todo.group.done') },
])

const visibleRows = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  return props.rows.filter((row) => {
    if (kw) {
      const hay = `${row.title} ${row.source} ${row.sourceDoc}`.toLowerCase()
      if (!hay.includes(kw)) return false
    }
    switch (filter.value) {
      case 'today':
        return groupOf(row) === 'today'
      case 'week': {
        // 与「本周内」统计/分组同口径：只保留本周剩余日期（不含今天、明天）
        return groupOf(row) === 'week'
      }
      case 'overdue':
        return isOverdue(row)
      case 'done':
        return row.done
      default:
        return true
    }
  })
})

/** 未完成事项按优先级分档统计：P0 红 / P1 橙 / P2 灰，与优先级选项同口径 */
const priorityStats = computed(() => {
  const counts: Record<string, number> = { P0: 0, P1: 0, P2: 0 }
  for (const row of props.rows) {
    if (row.done || !(row.priority in counts)) continue
    counts[row.priority] += 1
  }
  return [
    { priority: 'P0', tone: 'is-p0', count: counts.P0 },
    { priority: 'P1', tone: 'is-p1', count: counts.P1 },
    { priority: 'P2', tone: 'is-p2', count: counts.P2 },
  ]
})

// ---- 日历视图：月网格，按截止日铺事项 ----
const calendarMonth = ref(todayISO().slice(0, 7))

const calendarMonthLabel = computed(() =>
  t('workbench.journals.monthLabel', {
    year: calendarMonth.value.slice(0, 4),
    month: Number(calendarMonth.value.slice(5, 7)),
  }),
)

function shiftCalendarMonth(delta: number) {
  calendarMonth.value = shiftMonth(calendarMonth.value, delta)
}

/** 星期表头：固定取一个周一起点，避免受时区影响；只取窄名（一 / 二 / …） */
const weekHeads = computed(() => {
  const monday = '2024-01-01'
  return Array.from({ length: 7 }, (_, index) => {
    const stamp = parseDate(addDays(monday, index))
    return stamp == null ? '' : new Date(stamp).toLocaleDateString(locale.value, { weekday: 'narrow' })
  })
})

function priorityRank(priority: string): number {
  if (priority === 'P0') return 0
  if (priority === 'P1') return 1
  if (priority === 'P2') return 2
  return 3
}

/** 当月 42 格（6 周，周一开头），格内最多铺 3 条，其余收成 +N */
const calendarCells = computed(() => {
  const first = `${calendarMonth.value}-01`
  const stamp = parseDate(first)
  if (stamp == null) return []
  const dow = new Date(stamp).getUTCDay()
  const start = addDays(first, -(dow === 0 ? 6 : dow - 1))
  const byDate = new Map<string, TodoRow[]>()
  for (const row of visibleRows.value) {
    if (!row.dueIso) continue
    const list = byDate.get(row.dueIso)
    if (list) list.push(row)
    else byDate.set(row.dueIso, [row])
  }
  return Array.from({ length: 42 }, (_, index) => {
    const date = addDays(start, index)
    const rows = (byDate.get(date) ?? []).sort(
      (a, b) => priorityRank(a.priority) - priorityRank(b.priority),
    )
    return {
      date,
      day: Number(date.slice(8, 10)),
      inMonth: date.slice(0, 7) === calendarMonth.value,
      isToday: date === todayISO(),
      items: rows.slice(0, 3),
      more: Math.max(0, rows.length - 3),
    }
  })
})

const calendarMonthCount = computed(
  () => props.rows.filter((row) => row.dueIso?.slice(0, 7) === calendarMonth.value).length,
)

// ---- 甘特视图：按开始 / 截止日画条，日 / 周 / 月三档刻度 ----
type GanttScale = 'day' | 'week' | 'month'

const ganttScale = ref<GanttScale>('day')

const ganttScales = computed(() => [
  { value: 'day' as GanttScale, label: t('workbench.todo.ganttDay') },
  { value: 'week' as GanttScale, label: t('workbench.todo.ganttWeek') },
  { value: 'month' as GanttScale, label: t('workbench.todo.ganttMonth') },
])

function diffDays(fromIso: string, toIso: string): number {
  const from = parseDate(fromIso)
  const to = parseDate(toIso)
  if (from == null || to == null) return 0
  return Math.round((to - from) / 86_400_000)
}

/** 数据范围：最早开始 ~ 最晚截止，不足 14 天补齐 */
const baseWindow = computed(() => {
  const dates: string[] = []
  for (const row of props.rows) {
    if (row.startIso) dates.push(row.startIso)
    if (row.dueIso) dates.push(row.dueIso)
  }
  if (!dates.length) dates.push(todayISO())
  dates.sort()
  const start = dates[0]
  let end = dates[dates.length - 1]
  if (diffDays(start, end) + 1 < 14) end = addDays(start, 13)
  return { start, end }
})

/** 任意日期所在周的周一 */
function mondayOf(iso: string): string {
  const stamp = parseDate(iso)
  if (stamp == null) return iso
  const day = (new Date(stamp).getUTCDay() + 6) % 7
  return addDays(iso, -day)
}

/** 任意日期所在月的最后一天 */
function monthEnd(iso: string): string {
  return addDays(`${shiftMonth(iso.slice(0, 7), 1)}-01`, -1)
}

/**
 * 甘特时间窗：
 *   - 日刻度：按数据自适应，最多 21 列，避免一天一列挤到不可读；
 *   - 周刻度：向外扩到整周（周一 ~ 周日）；
 *   - 月刻度：固定三个月，中间那格永远是当月（上月 / 当月 / 下月）。
 */
const ganttWindow = computed(() => {
  const { start, end } = baseWindow.value
  let from = start
  let to = end
  if (ganttScale.value === 'week') {
    from = mondayOf(start)
    to = addDays(mondayOf(end), 6)
  } else if (ganttScale.value === 'month') {
    const thisMonth = todayISO().slice(0, 7)
    from = `${shiftMonth(thisMonth, -1)}-01`
    to = monthEnd(`${shiftMonth(thisMonth, 1)}-01`)
  } else if (diffDays(from, to) > 20) {
    to = addDays(from, 20)
  }
  return { start: from, end: to, days: diffDays(from, to) + 1 }
})

const ganttRangeLabel = computed(
  () => `${monthDay(ganttWindow.value.start)} – ${monthDay(ganttWindow.value.end)}`,
)

const ganttTicks = computed(() => {
  const { start, end, days } = ganttWindow.value
  const today = todayISO()
  if (ganttScale.value === 'day') {
    return Array.from({ length: days }, (_, index) => {
      const date = addDays(start, index)
      return { key: date, label: date.slice(8), isToday: date === today }
    })
  }
  if (ganttScale.value === 'week') {
    const ticks: Array<{ key: string; label: string; isToday: boolean }> = []
    let cursor = start
    while (diffDays(cursor, end) >= 0) {
      ticks.push({
        key: cursor,
        label: `W${isoWeekNo(cursor)} · ${cursor.slice(5, 7)}/${cursor.slice(8, 10)}`,
        isToday: mondayOf(today) === cursor,
      })
      cursor = addDays(cursor, 7)
    }
    return ticks
  }
  const ticks: Array<{ key: string; label: string; isToday: boolean }> = []
  let month = start.slice(0, 7)
  while (diffDays(`${month}-01`, end) >= 0) {
    ticks.push({
      key: month,
      label: String(Number(month.slice(5, 7))),
      isToday: today.slice(0, 7) === month,
    })
    month = shiftMonth(month, 1)
  }
  return ticks
})

// ---- 甘特拖拽：移动整条 / 拖左右手柄改起止 ----
type DragMode = 'move' | 'start' | 'end'

const dragRowId = ref('')
const drag = ref<{
  rowId: string
  mode: DragMode
  from: string
  to: string
  originX: number
  dayWidth: number
  delta: number
} | null>(null)

/** 把位移换算成新的起止日，并保证结束不早于开始 */
function applyDragDelta(state: NonNullable<typeof drag.value>): { startIso: string; dueIso: string } {
  const { mode, from, to, delta } = state
  if (mode === 'move') {
    return { startIso: addDays(from, delta), dueIso: addDays(to, delta) }
  }
  if (mode === 'start') {
    const next = addDays(from, delta)
    return { startIso: diffDays(next, to) >= 0 ? next : to, dueIso: to }
  }
  const next = addDays(to, delta)
  return { startIso: from, dueIso: diffDays(from, next) >= 0 ? next : from }
}

function onBarPointerDown(
  row: TodoRow & { bar: { left: number; width: number } | null },
  event: PointerEvent,
  mode: DragMode,
) {
  if (props.readonly || !row.bar) return
  const track = (event.currentTarget as HTMLElement).closest('.gt-track') as HTMLElement | null
  if (!track) return
  event.preventDefault()
  const dayWidth = track.getBoundingClientRect().width / ganttWindow.value.days
  if (!dayWidth) return
  dragRowId.value = row.rowId
  drag.value = {
    rowId: row.rowId,
    mode,
    from: row.startIso || row.dueIso,
    to: row.dueIso || row.startIso,
    originX: event.clientX,
    dayWidth,
    delta: 0,
  }
  window.addEventListener('pointermove', onBarPointerMove)
  window.addEventListener('pointerup', onBarPointerUp, { once: true })
  window.addEventListener('pointercancel', onBarPointerUp, { once: true })
}

function onBarPointerMove(event: PointerEvent) {
  const state = drag.value
  if (!state) return
  const delta = Math.round((event.clientX - state.originX) / state.dayWidth)
  if (delta !== state.delta) drag.value = { ...state, delta }
}

function onBarPointerUp() {
  window.removeEventListener('pointermove', onBarPointerMove)
  const state = drag.value
  drag.value = null
  dragRowId.value = ''
  if (!state || !state.delta) return
  // 拖完松手浏览器仍会在行 / 条上补发一次 click，屏蔽掉，避免顺带打开详情抽屉
  suppressOpenUntil = Date.now() + 300
  const range = applyDragDelta(state)
  emit('move-range', { rowId: state.rowId, ...range })
}

// 拖拽结束后的短暂时间窗内不响应打开详情（同 GanttView 的处理）
let suppressOpenUntil = 0

/** 点击事项行（左列或右侧时间轴空白处）或条身：打开行详情抽屉 */
function onRowClick(row: TodoRow) {
  if (Date.now() < suppressOpenUntil) return
  emit('open', row)
}

/** 每行的条：拖拽中就按预览位置画，宽度按天数换算成百分比；完全落在窗口外的行不画 */
const ganttRows = computed(() => {
  const { start, end, days } = ganttWindow.value
  const dragState = drag.value
  return props.rows
    .filter((row) => row.startIso || row.dueIso)
    .filter((row) => {
      // 月刻度是固定的三个月：区间完全在窗外的事项不占行，避免条被挤到边缘
      // diffDays(a, b) 返回 b - a，所以「有交集」= 截止 ≥ 窗口起点 且 开始 ≤ 窗口终点
      const from = row.startIso || row.dueIso
      const to = row.dueIso || row.startIso
      return diffDays(start, to) >= 0 && diffDays(from, end) >= 0
    })
    .map((row) => {
      const preview = dragState && dragState.rowId === row.rowId ? applyDragDelta(dragState) : null
      const from = preview?.startIso ?? (row.startIso || row.dueIso)
      const to = preview?.dueIso ?? (row.dueIso || row.startIso)
      const offset = Math.min(Math.max(0, diffDays(start, from)), days - 1)
      const length = Math.max(1, Math.min(diffDays(from, to) + 1, days - offset))
      return {
        ...row,
        bar: { left: (offset / days) * 100, width: (length / days) * 100 },
        barLabel: `${monthDay(from)} – ${monthDay(to)}`,
      }
    })
})

const isOverdue = (row: TodoRow) => !row.done && !!row.dueIso && dayDiff(row.dueIso) < 0

/** 相对截止文案：今天 / 明天用相对词，其余写月 / 日（不加「截止」前缀） */
function dueText(row: TodoRow): string {
  if (!row.dueIso) return ''
  const diff = dayDiff(row.dueIso)
  if (diff < 0) return monthDay(row.dueIso)
  if (diff === 0) return t('workbench.todo.group.today')
  if (diff === 1) return t('workbench.todo.group.tomorrow')
  return monthDay(row.dueIso)
}

/** 表格里的截止列：今天 / 明天用相对词，逾期写天数，其余写月 / 日 */
function dueCell(row: TodoRow): string {
  if (!row.dueIso) return '—'
  const diff = dayDiff(row.dueIso)
  if (diff < 0) return t('workbench.todo.overdueDays', { count: Math.abs(diff) })
  if (diff === 0) return t('workbench.todo.group.today')
  if (diff === 1) return t('workbench.todo.group.tomorrow')
  return monthDay(row.dueIso)
}

/** 来源列的点色：按选项 id 判定，文案随语言变、id 不变 */
function sourceTone(row: TodoRow): string {
  if (row.sourceId === WORKBENCH_SOURCE_OPTIONS.ai) return 'is-ai'
  if (row.sourceId === WORKBENCH_SOURCE_OPTIONS.archive) return 'is-archive'
  return 'is-manual'
}

/** 视图切换选项：四种视图都由本组件渲染，只切内部视图，不碰上游数据库 */
const viewOptions = computed(() => [
  { value: 'table', label: t('workbench.database.menu.table'), active: props.view === 'table' },
  { value: 'board', label: t('workbench.database.menu.kanban'), active: props.view === 'board' },
  { value: 'calendar', label: t('workbench.database.menu.calendar'), active: props.view === 'calendar' },
  { value: 'gantt', label: t('workbench.todo.viewGantt'), active: props.view === 'gantt' },
])

/** 周一为一周起点的 ISO 周号，右栏显示「W50」 */
function isoWeekNo(iso: string): number {
  const stamp = parseDate(iso)
  if (stamp == null) return 0
  const date = new Date(stamp)
  const day = (date.getUTCDay() + 6) % 7
  date.setUTCDate(date.getUTCDate() - day + 3)
  const first = new Date(Date.UTC(date.getUTCFullYear(), 0, 4))
  const firstDay = (first.getUTCDay() + 6) % 7
  first.setUTCDate(first.getUTCDate() - firstDay + 3)
  return 1 + Math.round((date.getTime() - first.getTime()) / 604_800_000)
}

/** 本周周一；无法解析时退回今天 */
function mondayISO(): string {
  const today = todayISO()
  const stamp = parseDate(today)
  if (stamp == null) return today
  const day = (new Date(stamp).getUTCDay() + 6) % 7
  return addDays(today, -day)
}

const weekNo = computed(() => isoWeekNo(todayISO()))

/** 本周七天：柱高取当天未完成截止数与本周最大值的比例 */
const weekBars = computed(() => {
  const today = todayISO()
  const monday = mondayISO()
  const counts = new Map<string, number>()
  for (const row of props.rows) {
    if (!row.dueIso || row.done) continue
    counts.set(row.dueIso, (counts.get(row.dueIso) ?? 0) + 1)
  }
  const days = Array.from({ length: 7 }, (_, index) => addDays(monday, index))
  const max = Math.max(1, ...days.map((date) => counts.get(date) ?? 0))
  return days.map((date) => {
    const stamp = parseDate(date)
    const week = stamp == null ? '' : new Date(stamp).toLocaleDateString(locale.value, { weekday: 'narrow' })
    return {
      date,
      week,
      isToday: date === today,
      height: Math.round(((counts.get(date) ?? 0) / max) * 100),
    }
  })
})

/** 本周完成：已完成且截止日落在本周的行数 */
const weekDone = computed(() => {
  const monday = mondayISO()
  const days = new Set(Array.from({ length: 7 }, (_, index) => addDays(monday, index)))
  return props.rows.filter((row) => row.done && row.dueIso && days.has(row.dueIso)).length
})

function priorityClass(priority: string): string {
  if (priority === 'P0') return 'is-p0'
  if (priority === 'P1') return 'is-p1'
  if (priority === 'P2') return 'is-p2'
  return 'is-p3'
}
</script>

<style lang="less" scoped>
/* 纸感日期分组：与最近页同一套发丝线、苔绿强调，不引入新的色板 */
.todo-board {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
}

/* ===== 简报：左侧文案 + 右侧 2×2 统计（设计稿 .brief） ===== */
.brief {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 400px;
  gap: var(--app-space-8);
  align-items: start;
  padding: 20px 22px 18px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-xl);
  background: var(--sop-card);
  box-shadow: var(--sop-shadow-panel);
}

.eyebrow {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.16em;
  color: var(--sop-muted);
}

.eyebrow .pulse {
  width: 5px;
  height: 5px;
  border-radius: var(--app-radius-pill);
  background: var(--sop-moss-bright);
  animation: todo-pulse 2.4s infinite;
}

.eyebrow-date {
  margin-left: auto;
  color: var(--sop-line-2);
  letter-spacing: 0.1em;
}

.brief h1 {
  margin: var(--app-space-2) 0 0;
  font-family: var(--sop-serif);
  font-size: var(--app-text-4xl);
  font-weight: 600;
  line-height: 1.35;
  letter-spacing: 0.02em;
  color: var(--sop-ink);
}

.brief-sub {
  margin: var(--app-space-2) 0 0;
  max-width: 46em;
  font-size: var(--app-text-xs);
  line-height: 1.7;
  color: var(--sop-muted);
}

.chips {
  display: flex;
  flex-wrap: wrap;
  gap: var(--app-space-2);
  margin-top: var(--app-space-3);
}

.chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 22px;
  padding: 0 9px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-pill);
  background: var(--sop-card);
  font-size: var(--app-text-2xs);
  color: var(--sop-ink-2);
}

.chip i {
  width: 5px;
  height: 5px;
  border-radius: var(--app-radius-pill);
  background: var(--sop-moss);
}

.chip i.is-over { background: var(--sop-amber); }
.chip i.is-done { background: var(--sop-red); }
/* 优先级胶囊色点：P0 红 / P1 橙 / P2 灰，与事项卡片的优先级配色一致 */
.chip i.is-p0 { background: var(--sop-red); }
.chip i.is-p1 { background: var(--sop-amber); }
.chip i.is-p2 { background: var(--sop-muted); }

/* 统计马赛克：1px 描边拼贴，点一格即按该类筛选 */
.stats {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 1px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-line);
  overflow: hidden;
}

.stat {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 5px;
  padding: 12px 13px 11px;
  background: var(--sop-card);
  text-align: left;
  transition: background var(--app-motion-fast) ease;

  &:hover {
    background: var(--sop-surface-soft);
  }

  &.is-on {
    background: var(--sop-moss-tint);
    box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--sop-moss) 20%, transparent);
  }
}

.stat-k {
  display: flex;
  align-items: center;
  gap: 6px;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.1em;
  color: var(--sop-muted);
}

.stat-k i {
  width: 5px;
  height: 5px;
  border-radius: var(--app-radius-pill);
  background: var(--sop-line-2);
}

.stat-k i.is-today { background: var(--sop-moss-bright); }
.stat-k i.is-week { background: var(--sop-blue); }
.stat-k i.is-over { background: var(--sop-amber); }
.stat-k i.is-done { background: var(--sop-red); }

.stat-v {
  font-family: var(--sop-mono);
  font-size: var(--app-text-3xl);
  line-height: 1;
  color: var(--sop-ink);
  font-variant-numeric: tabular-nums;
}

.stat-v small {
  margin-left: 3px;
  font-family: var(--app-font-family);
  font-size: var(--app-text-2xs);
  font-weight: 400;
  color: var(--sop-muted);
}

/* ===== 工具条：搜索 + 范围胶囊 + 总数 ===== */
.td-toolbar {
  position: relative;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  flex-wrap: wrap;
}

/* 切换组：与设计稿 .viewswitch 同口径，绝对贴齐主视图右边缘（268 右栏 + 20 间距） */
.td-viewswitch {
  position: absolute;
  top: 50%;
  right: calc(268px + var(--app-space-5));
  transform: translateY(-50%);
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

.td-search {
  display: flex;
  align-items: center;
  gap: 6px;
  width: 250px;
  height: 32px;
  padding: 0 10px;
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

.td-count {
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.04em;
  color: var(--sop-muted);
}

/* ===== 主视图 + 右栏（设计稿 .columns） ===== */
.td-body {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 268px;
  gap: var(--app-space-5);
  align-items: start;
}

.td-main {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
}

/* 右栏：待确认 / 本周节奏 / 说明三张独立纸卡 */
.td-rail {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
  min-width: 0;
}

.rail-card {
  padding: var(--app-space-3);
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-card);
}

.rail-head {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding-bottom: var(--app-space-2);
  border-bottom: 1px solid var(--sop-line);
  font-family: var(--sop-serif);
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--sop-ink);
}

.rail-n {
  margin-left: auto;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  font-weight: 400;
  color: var(--sop-muted);
}

.rail-list {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  padding-top: var(--app-space-2);
}

.rail-item {
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: var(--app-space-2);
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-md);
}

.ri-title {
  font-size: var(--app-text-xs);
  line-height: 1.5;
  color: var(--sop-ink);
}

.ri-meta {
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

.ri-acts {
  display: flex;
  gap: var(--app-space-2);
  margin-top: 2px;
}

.ri-confirm,
.ri-dismiss {
  height: 22px;
  padding: 0 8px;
  border-radius: var(--app-radius-xs);
  font-size: var(--app-text-2xs);
  cursor: pointer;
}

.ri-confirm {
  border: 1px solid color-mix(in srgb, var(--sop-moss) 30%, transparent);
  background: var(--sop-moss-tint);
  color: var(--sop-moss);
}

.ri-dismiss {
  border: 1px solid var(--sop-line);
  background: var(--sop-card);
  color: var(--sop-muted);

  &:hover {
    color: var(--sop-ink-2);
  }
}

.rail-empty {
  margin: var(--app-space-2) 0 0;
  font-size: var(--app-text-2xs);
  line-height: 1.7;
  color: var(--sop-muted);
}

/* 本周节奏：七天柱图 + 两行计数 */
.rail-bars {
  display: flex;
  align-items: flex-end;
  gap: 5px;
  height: 52px;
  margin: var(--app-space-2) 0 2px;
}

.rail-bar {
  flex: 1;
  height: 100%;
  display: flex;
  flex-direction: column;
  justify-content: flex-end;
  overflow: hidden;
  border-radius: var(--app-radius-xs) var(--app-radius-xs) 0 0;
  background: var(--sop-surface-mute);
  text-align: center;

  i {
    display: block;
    margin-top: auto;
    background: var(--sop-moss-tint);
    border-top: 2px solid var(--sop-moss);
    transition: height var(--app-motion-base) ease;
  }

  span {
    display: block;
    padding-top: 2px;
    font-family: var(--sop-mono);
    font-size: var(--app-text-2xs);
    color: var(--sop-muted);
    background: var(--sop-card);
  }

  &.is-today span {
    color: var(--sop-moss);
    font-weight: 600;
  }
}

.rail-cap {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: var(--app-space-2);
  padding-top: var(--app-space-2);
  border-top: 1px solid var(--sop-line);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);

  b {
    font-family: var(--sop-mono);
    font-size: var(--app-text-xs);
    font-weight: 600;
    color: var(--sop-ink);
  }
}

/* 说明卡：虚线描边，纯说明不带操作 */
.rail-note {
  padding: var(--app-space-3);
  border: 1px dashed var(--sop-line-2);
  border-radius: var(--app-radius-lg);
}

.rail-note-head {
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.16em;
  color: var(--sop-muted);
}

.rail-note p {
  margin: var(--app-space-1) 0 0;
  font-size: var(--app-text-2xs);
  line-height: 1.75;
  color: var(--sop-muted);
}

/* 视图切换：分段控件，和设计稿的表格 / 看板 / 日历 / 甘特同构 */
.td-seg {
  display: inline-flex;
  align-items: center;
  gap: 1px;
  padding: 2px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-md);
  background: var(--sop-surface-mute);
}

.td-seg-btn {
  height: 28px;
  padding: 0 10px;
  border-radius: var(--app-radius-sm);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
  cursor: pointer;

  &:hover {
    color: var(--sop-ink);
  }

  &.is-on {
    background: var(--sop-card);
    color: var(--sop-ink);
    box-shadow: var(--sop-shadow-panel);
  }
}

/* 窄屏：右栏下沉为两列，说明卡占满一行 */
@media (max-width: 1180px) {
  .td-body {
    grid-template-columns: minmax(0, 1fr);
  }

  /* 右栏不在同一行时，切换组回到正常流式排布 */
  .td-viewswitch {
    position: static;
    transform: none;
    margin-left: auto;
  }

  .td-rail {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .rail-note {
    grid-column: 1 / -1;
  }
}

.spacer {
  flex: 1;
}

@keyframes todo-pulse {
  0% { box-shadow: 0 0 0 0 color-mix(in srgb, var(--sop-moss-bright) 40%, transparent); }
  70% { box-shadow: 0 0 0 6px transparent; }
  100% { box-shadow: 0 0 0 0 transparent; }
}

/* 窄屏：简报收窄统计栏，再窄就整块单列 */
@media (max-width: 1180px) {
  .brief {
    grid-template-columns: minmax(0, 1fr) 320px;
  }
}

@media (max-width: 900px) {
  .brief {
    grid-template-columns: minmax(0, 1fr);
  }

  .td-search {
    width: 100%;
  }
}

.bfilters {
  display: flex;
  align-items: center;
  gap: var(--app-space-1);
  flex-wrap: wrap;
}

.bpill {
  height: 32px;
  padding: 0 11px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-md);
  background: var(--sop-card);
  font-size: var(--app-text-xs);
  color: var(--sop-ink-2);
  transition:
    border-color var(--app-motion-fast) ease,
    color var(--app-motion-fast) ease;

  &:hover {
    border-color: var(--sop-line-2);
    color: var(--sop-ink);
  }

  &.is-on {
    border-color: color-mix(in srgb, var(--sop-moss) 35%, transparent);
    background: var(--sop-moss-tint);
    color: var(--sop-moss);
  }
}

/* ===== 表格：一张纸上的台账（列头 + 分组行） ===== */
.tsheet {
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-card);
  box-shadow: var(--sop-shadow-panel);
  overflow: hidden;
}

/* 列头与行共用同一套栅格；窄屏时按比例收缩，超出部分用省略号收口 */
.tbl-head,
.trow {
  display: grid;
  grid-template-columns:
    26px
    minmax(0, 2.6fr)
    62px
    minmax(0, 1.05fr)
    minmax(0, 1.3fr)
    78px
    26px;
  align-items: center;
  gap: var(--app-space-2);
  padding: 0 14px;
}

/* 列头：等宽小字，当作台账的字段名 */
.tbl-head {
  height: 34px;
  border-bottom: 1px solid var(--sop-line);
  background: var(--sop-surface-soft);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.08em;
  color: var(--sop-muted);
}

/* 分组之间只看发丝线，不再各自起一张卡片 */
.tgroup + .tgroup {
  border-top: 1px solid var(--sop-line);
}

.tgroup-head {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: 7px 14px;
  border-bottom: 1px solid var(--sop-line);
  background: color-mix(in srgb, var(--sop-surface-soft) 70%, transparent);
}

.tgroup-name {
  font-family: var(--sop-serif);
  font-size: var(--app-text-sm);
  font-weight: 600;
  letter-spacing: 0.03em;
  color: var(--sop-ink);
}

.tgroup-date {
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.05em;
  color: var(--sop-muted);
}

.tgroup-bar {
  flex: 1;
  max-width: 180px;
  height: 3px;
  border-radius: var(--app-radius-xs);
  background: var(--sop-track);
  overflow: hidden;
}

.tgroup-bar i {
  display: block;
  height: 100%;
  border-radius: var(--app-radius-xs);
  background: var(--sop-moss);
  transition: width var(--app-motion-base) ease;
}

.tgroup-count {
  margin-left: auto;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

/* 行：一条 46px，悬停只提亮底色，不抢勾选与优先级 */
.trow {
  min-height: 46px;
  border-bottom: 1px solid color-mix(in srgb, var(--sop-line) 55%, transparent);
  cursor: pointer;
  transition: background var(--app-motion-fast) ease;

  &:last-child {
    border-bottom: 0;
  }

  &:hover {
    background: var(--sop-surface-soft);
  }

  &:hover .tmore {
    opacity: 1;
  }
}

.tcheck {
  width: 16px;
  height: 16px;
  display: grid;
  place-items: center;
  border: 1.4px solid var(--sop-line-2);
  border-radius: var(--app-radius-pill);
  color: transparent;
  transition:
    border-color var(--app-motion-fast) ease,
    background var(--app-motion-fast) ease,
    color var(--app-motion-fast) ease;

  svg {
    width: 9px;
    height: 9px;
  }

  &:hover {
    border-color: var(--sop-moss);
    color: var(--sop-moss);
  }
}

.trow.is-done .tcheck {
  border-color: var(--sop-moss);
  background: var(--sop-moss);
  color: #fff;
}

.tbody {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 1px;
  cursor: pointer;
}

.ttitle {
  font-size: var(--app-text-md);
  line-height: 1.45;
  color: var(--sop-ink);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* 来源文档：折在标题下面做一行弱化的注脚，不额外占列 */
.tsub {
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.02em;
  color: var(--sop-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.trow.is-done .ttitle {
  color: var(--sop-muted);
  text-decoration: line-through;
  text-decoration-color: var(--sop-line-2);
}

/* 已完成整行降噪：优先让「还没做完的」留在视线里 */
.trow.is-done .tsub,
.trow.is-done .tsrc,
.trow.is-done .tgoal,
.trow.is-done .tdue {
  color: var(--sop-line-2);
}

.trow.is-done .tpri {
  opacity: 0.6;
}

/* 来源：色点标识来源类型，文字保持墨色，避免一行里出现三种彩色 */
.tsrc {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
  font-size: var(--app-text-xs);
  color: var(--sop-ink-2);
}

.tsrc .tdot {
  flex: none;
  background: var(--sop-moss);
}

.tsrc.is-ai .tdot {
  background: var(--sop-blue);
}

.tsrc.is-archive .tdot {
  background: var(--sop-amber);
}

.tsrc-text {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* 所属目标：菱形小标记 + 目标标题，弱化到「可追溯」而不是第二个标题 */
.tgoal {
  position: relative;
  min-width: 0;
  padding-left: 13px;
  font-size: var(--app-text-xs);
  color: var(--sop-ink-2);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.tgoal::before {
  content: '';
  position: absolute;
  left: 2px;
  top: 50%;
  width: 5px;
  height: 5px;
  margin-top: -3px;
  border: 1px solid var(--sop-moss);
  background: var(--sop-moss-tint);
  transform: rotate(45deg);
}

.tgoal.is-empty {
  color: var(--sop-line-2);
}

.tgoal.is-empty::before {
  border-color: var(--sop-line-2);
  background: transparent;
}

/* 截止：等宽数字对齐，逾期只换文字色 */
.tdue {
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.tdue.is-over {
  color: var(--sop-red);
}

.tdot {
  width: 4px;
  height: 4px;
  border-radius: var(--app-radius-pill);
  background: var(--sop-moss);
}

.tpri {
  padding: 2px 6px;
  border-radius: var(--app-radius-xs);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.06em;
}

/* 表格里的优先级：左侧色点 + 底色，和看板卡片的色彩口径一致 */
.trow .tpri {
  justify-self: start;
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.trow .tpri::before {
  content: '';
  width: 4px;
  height: 4px;
  border-radius: var(--app-radius-pill);
  background: currentColor;
}

.tpri.is-p0 {
  color: var(--sop-red);
  background: var(--sop-red-bg);
}

.tpri.is-p1 {
  color: var(--sop-amber);
  background: var(--sop-amber-bg);
}

.tpri.is-p2,
.tpri.is-p3 {
  color: var(--sop-muted);
  background: var(--sop-surface-mute);
}

.tmore {
  width: 22px;
  height: 22px;
  border-radius: var(--app-radius-sm);
  color: var(--sop-muted);
  opacity: 0;
  transition: opacity var(--app-motion-fast) ease;

  &:hover {
    background: var(--sop-surface-mute);
    color: var(--sop-ink);
  }
}

.tempty {
  padding: 9px 14px;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-line-2);
}

/* 看板：五列泳道（设计稿 .kb），列底是虚线「添加事项」 */
.kcols {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: var(--app-space-2);
  align-items: start;
}

/* 细滚动条：默认透明，悬停才轻微显形，避免抢视觉 */
.subtle-scrollbar() {
  scrollbar-width: thin;
  scrollbar-color: transparent transparent;

  &:hover {
    scrollbar-color: color-mix(in srgb, var(--sop-muted) 35%, transparent) transparent;
  }

  &::-webkit-scrollbar {
    width: 5px;
  }

  &::-webkit-scrollbar-track {
    background: transparent;
  }

  &::-webkit-scrollbar-thumb {
    border-radius: var(--app-radius-pill);
    background: transparent;
  }

  &:hover::-webkit-scrollbar-thumb {
    background: color-mix(in srgb, var(--sop-muted) 28%, transparent);
  }

  &::-webkit-scrollbar-thumb:hover {
    background: color-mix(in srgb, var(--sop-muted) 48%, transparent);
  }
}

/* 看板定高：高度吃满覆盖层剩余空间，卡片多时只在列内滚动，页面不再被撑高 */
@media (min-width: 1181px) {
  .todo-board.is-board {
    overflow: hidden;
  }

  .is-board .td-body {
    flex: 1;
    min-height: 0;
    align-items: stretch;
  }

  .is-board .td-main {
    min-height: 0;
  }

  .is-board .kcols {
    flex: 1;
    min-height: 0;
    align-items: stretch;
  }

  .is-board .kcol {
    min-height: 0;
  }

  /* 右栏同样受定高约束，候选多时自身滚动，不被裁掉 */
  .is-board .td-rail {
    min-height: 0;
    overflow-y: auto;
    overscroll-behavior: contain;
    .subtle-scrollbar();
  }
}

/* 列内卡片滚动区 */
.kcards {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  overflow-y: auto;
  overscroll-behavior: contain;
  scrollbar-gutter: stable;
  .subtle-scrollbar();
}

.kcol {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  min-width: 0;
  min-height: 140px;
  padding: var(--app-space-2) var(--app-space-2) var(--app-space-3);
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-surface-soft);
}

.khead {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: 0 2px var(--app-space-2);
  margin-bottom: var(--app-space-1);
  border-bottom: 1px solid var(--sop-line);
}

.kname {
  font-family: var(--sop-serif);
  font-size: var(--app-text-xs);
  font-weight: 600;
  letter-spacing: 0.02em;
  color: var(--sop-ink);
}

.kn {
  margin-left: auto;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  font-weight: 400;
  color: var(--sop-muted);
}

/* 卡片：左侧 2px 优先级色条，逾期时整条变红 */
.kcard {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: var(--app-space-2);
  border: 1px solid var(--sop-line);
  border-left: 2px solid var(--sop-line-2);
  border-radius: var(--app-radius-md);
  background: var(--sop-card);
  cursor: pointer;
  transition: box-shadow var(--app-motion-fast) ease, border-color var(--app-motion-fast) ease;

  &:hover {
    border-color: var(--sop-line-2);
    box-shadow: 0 3px 10px -6px rgba(22, 29, 24, 0.4);
  }

  &.is-p0 { border-left-color: var(--sop-red); }
  &.is-p1 { border-left-color: var(--sop-amber); }
  &.is-over { border-left-color: var(--sop-red); }

  &.is-done {
    opacity: 0.62;

    .kt {
      color: var(--sop-muted);
      text-decoration: line-through;
      text-decoration-color: var(--sop-line-2);
    }
  }
}

.kt {
  font-size: var(--app-text-xs);
  line-height: 1.45;
  color: var(--sop-ink);
}

.kmeta {
  display: flex;
  align-items: center;
  gap: 4px;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

.tdot {
  width: 4px;
  height: 4px;
  flex: none;
  border-radius: var(--app-radius-pill);
  background: var(--sop-moss);

  &.is-over {
    background: var(--sop-red);
  }
}

.kfoot {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  margin-top: 2px;
}

.kdue {
  margin-left: auto;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);

  &.is-over {
    color: var(--sop-red);
  }
}

.kadd {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  width: 100%;
  height: 26px;
  border: 1px dashed var(--sop-line-2);
  border-radius: var(--app-radius-sm);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
  cursor: pointer;
  transition: border-color var(--app-motion-fast) ease, color var(--app-motion-fast) ease;

  &:hover {
    border-color: var(--sop-moss);
    background: var(--sop-card);
    color: var(--sop-moss);
  }
}

/* ===== 日历：月视图（设计稿 .cal） ===== */
.tcal {
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-card);
  overflow: hidden;
}

.tcal-head {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: 9px 13px;
  border-bottom: 1px solid var(--sop-line);
  background: var(--sop-surface-soft);
}

.tcal-month {
  font-family: var(--sop-serif);
  font-size: var(--app-text-md);
  font-weight: 600;
  letter-spacing: 0.02em;
  color: var(--sop-ink);
}

.tcal-nav {
  display: flex;
  gap: 1px;

  button {
    width: 22px;
    height: 22px;
    display: grid;
    place-items: center;
    border-radius: var(--app-radius-xs);
    font-family: var(--sop-mono);
    color: var(--sop-muted);
    cursor: pointer;

    &:hover {
      background: var(--sop-card);
      color: var(--sop-ink);
    }
  }
}

.tcal-legend {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: var(--app-space-3);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);

  em {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-style: normal;
  }

  i {
    width: 5px;
    height: 5px;
    border-radius: var(--app-radius-pill);
    background: var(--sop-line-2);

    &.is-p0 { background: var(--sop-red); }
    &.is-p1 { background: var(--sop-amber); }
    &.is-p2 { background: var(--sop-muted); }
  }
}

.tcal-week,
.tcal-grid {
  display: grid;
  grid-template-columns: repeat(7, minmax(0, 1fr));
  gap: 1px;
  background: var(--sop-line);
}

.tcal-week span {
  padding: 6px 0;
  text-align: center;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.1em;
  color: var(--sop-muted);
  background: var(--sop-card);
}

.tcal-cell {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-height: 90px;
  padding: 5px 6px 6px;
  background: var(--sop-card);

  &.is-out {
    background: var(--sop-surface-soft);
  }

  &.is-today .tcal-d {
    background: var(--sop-moss);
    color: #fff;
  }
}

.tcal-d {
  width: 17px;
  height: 17px;
  align-self: flex-start;
  display: grid;
  place-items: center;
  border-radius: var(--app-radius-pill);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

.tcal-item {
  display: block;
  width: 100%;
  padding: 2px 5px;
  border-left: 2px solid var(--sop-line-2);
  border-radius: var(--app-radius-xs);
  background: var(--sop-surface-mute);
  font-size: var(--app-text-2xs);
  line-height: 1.35;
  color: var(--sop-ink-2);
  text-align: left;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  cursor: pointer;

  &.is-p0 {
    background: var(--sop-red-bg);
    border-left-color: var(--sop-red);
    color: var(--sop-red);
  }

  &.is-p1 {
    background: var(--sop-amber-bg);
    border-left-color: var(--sop-amber);
    color: var(--sop-amber);
  }

  &.is-done {
    background: transparent;
    border-left-color: var(--sop-line);
    color: var(--sop-muted);
    text-decoration: line-through;
    text-decoration-color: var(--sop-line-2);
  }
}

.tcal-more {
  padding-left: 2px;
  font-size: var(--app-text-2xs);
  color: var(--sop-line-2);
}

/* 悬停才出现的「添加事项」：直接带上该格日期 */
.tcal-add {
  position: absolute;
  top: 4px;
  right: 4px;
  width: 18px;
  height: 18px;
  display: grid;
  place-items: center;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-xs);
  background: var(--sop-card);
  color: var(--sop-muted);
  opacity: 0;
  pointer-events: none;
  cursor: pointer;
  transition: opacity var(--app-motion-fast) ease, color var(--app-motion-fast) ease;

  &:hover {
    border-color: var(--sop-moss);
    color: var(--sop-moss);
  }
}

.tcal-cell:hover .tcal-add,
.tcal-cell:focus-within .tcal-add {
  opacity: 1;
  pointer-events: auto;
}

/* 触屏没有 hover：常显，避免无法新建 */
@media (hover: none) {
  .tcal-add {
    opacity: 1;
    pointer-events: auto;
  }
}

.tcal-foot {
  display: flex;
  align-items: center;
  gap: var(--app-space-3);
  padding: 8px 13px;
  border-top: 1px solid var(--sop-line);
  background: var(--sop-surface-soft);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

/* ===== 甘特：左事项名 + 右时间轴（设计稿 .gt） ===== */
.tgantt {
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-card);
  overflow: hidden;
}

.gt-top {
  display: flex;
  align-items: center;
  gap: var(--app-space-3);
  padding: 8px 12px;
  border-bottom: 1px solid var(--sop-line);
}

.gt-title {
  font-family: var(--sop-serif);
  font-size: var(--app-text-sm);
  font-weight: 600;
  letter-spacing: 0.02em;
  color: var(--sop-ink);
}

.gt-seg {
  display: flex;
  gap: 1px;
  padding: 1px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-sm);
  background: var(--sop-surface-mute);

  button {
    height: 19px;
    padding: 0 8px;
    border-radius: var(--app-radius-xs);
    font-family: var(--sop-mono);
    font-size: var(--app-text-2xs);
    color: var(--sop-muted);
    cursor: pointer;

    &:hover { color: var(--sop-ink); }

    &.is-on {
      background: var(--sop-card);
      color: var(--sop-moss);
      box-shadow: var(--sop-shadow-panel);
    }
  }
}

.gt-range {
  margin-left: auto;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

.gt-head {
  display: grid;
  grid-template-columns: 210px minmax(0, 1fr);
  border-bottom: 1px solid var(--sop-line);
  background: var(--sop-surface-soft);
}

.gt-hname {
  display: flex;
  align-items: center;
  padding: 0 12px;
  border-right: 1px solid var(--sop-line);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.1em;
  color: var(--sop-muted);
}

.gt-days {
  display: grid;

  span {
    padding: 7px 0;
    text-align: center;
    font-family: var(--sop-mono);
    font-size: var(--app-text-2xs);
    color: var(--sop-muted);
    white-space: nowrap;
    overflow: hidden;

    &.is-today {
      background: var(--sop-moss-tint);
      color: var(--sop-moss);
      font-weight: 600;
    }
  }
}

.gt-body {
  position: relative;
}

.gt-row {
  display: grid;
  grid-template-columns: 210px minmax(0, 1fr);
  border-bottom: 1px solid var(--sop-line);

  &:last-child { border-bottom: 0; }
  &:hover { background: var(--sop-surface-soft); }
}

.gt-label {
  display: flex;
  align-items: center;
  gap: 7px;
  height: 34px;
  min-width: 0;
  padding: 0 12px;
  border-right: 1px solid var(--sop-line);
}

.gt-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: var(--app-text-xs);
  color: var(--sop-ink);
}

.gt-track {
  position: relative;
  height: 34px;
  background-image: linear-gradient(to right, var(--sop-line) 1px, transparent 1px);
  background-repeat: repeat-x;
}

.gt-bar {
  position: absolute;
  top: 8px;
  height: 18px;
  display: flex;
  align-items: center;
  gap: 2px;
  padding: 0 3px 0 5px;
  border: 1px solid color-mix(in srgb, var(--sop-moss) 30%, transparent);
  border-left: 3px solid var(--sop-moss);
  border-radius: var(--app-radius-xs);
  background: var(--sop-moss-tint);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-moss);
  white-space: nowrap;
  overflow: hidden;
  /* 宽度按天数百分比算：必须含内边距与边框，否则条的右端会越过截止日列线 */
  box-sizing: border-box;
  cursor: grab;
  user-select: none;

  &.is-dragging {
    cursor: grabbing;
    box-shadow: 0 3px 10px -6px rgba(22, 29, 24, 0.5);
  }

  &.is-p0 {
    border-color: color-mix(in srgb, var(--sop-red) 28%, transparent);
    border-left-color: var(--sop-red);
    background: var(--sop-red-bg);
    color: var(--sop-red);
  }

  &.is-p1 {
    border-color: color-mix(in srgb, var(--sop-amber) 28%, transparent);
    border-left-color: var(--sop-amber);
    background: var(--sop-amber-bg);
    color: var(--sop-amber);
  }

  &.is-p2,
  &.is-p3 {
    border-color: var(--sop-line);
    border-left-color: var(--sop-line-2);
    background: var(--sop-surface-mute);
    color: var(--sop-muted);
  }

  &.is-over {
    border-color: color-mix(in srgb, var(--sop-red) 30%, transparent);
    border-left-color: var(--sop-red);
    background: var(--sop-red-bg);
    color: var(--sop-red);
  }
}

/* 条内文字：放不下就省略，不撑破条宽 */
.gt-bar-label {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
}

/* 左右手柄：悬停整条时出现，拖它可以只改开始或截止 */
.gt-handle {
  flex: none;
  width: 5px;
  align-self: stretch;
  border-radius: 2px;
  background: color-mix(in srgb, currentColor 45%, transparent);
  opacity: 0;
  cursor: ew-resize;
  transition: opacity var(--app-motion-fast) ease;

  &.is-start {
    margin-left: -2px;
  }
}

.gt-bar:hover .gt-handle,
.gt-bar.is-dragging .gt-handle {
  opacity: 0.7;
}

.gt-empty {
  padding: var(--app-space-3) 12px;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

/* 窄屏：看板降为两列，甘特左侧列收窄 */
@media (max-width: 1180px) {
  .kcols {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }

  .gt-head,
  .gt-row {
    grid-template-columns: 160px minmax(0, 1fr);
  }
}

@media (max-width: 900px) {
  .kcols {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
