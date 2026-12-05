<template>
  <!--
    甘特图视图（工作台自绘的第四种视图，不改上游 data-view）。

    布局对齐参考图：上方是「月份 + 日/周/月 + 翻页」，下方是「左侧任务列表 + 右侧按天网格」。
    只读展示：点击左侧行打开现有的行详情抽屉；日期在表格里编辑。
  -->
  <section class="gantt-view" :class="`is-scale-${scale}`">
    <header class="gantt-head">
      <div class="gantt-title">{{ rangeLabel }}</div>
      <span class="spacer" />
      <div class="gantt-scale" role="tablist" :aria-label="$t('workbench.database.gantt.scale')">
        <button
          v-for="item in SCALE_ITEMS"
          :key="item.value"
          type="button"
          role="tab"
          class="scale-btn"
          :class="{ 'is-active': scale === item.value }"
          :aria-selected="scale === item.value"
          @click="scale = item.value"
        >
          {{ $t(item.labelKey) }}
        </button>
      </div>
      <div class="gantt-nav">
        <button type="button" class="nav-btn" :aria-label="$t('workbench.database.gantt.prev')" @click="shift(-1)">
          <t-icon name="chevron-left" size="14px" />
        </button>
        <button type="button" class="nav-btn is-today" @click="goToday">
          {{ $t('workbench.database.gantt.today') }}
        </button>
        <button type="button" class="nav-btn" :aria-label="$t('workbench.database.gantt.next')" @click="shift(1)">
          <t-icon name="chevron-right" size="14px" />
        </button>
      </div>
    </header>

    <div class="gantt-scroll" ref="scrollRef">
      <div class="gantt-table" :style="{ width: `${LEFT_WIDTH + timelineWidth}px` }">
        <!-- 表头：左侧任务列 + 右侧日期列，随滚动吸附 -->
        <div class="gantt-header-row">
          <div class="gantt-left-head">{{ $t('workbench.database.gantt.task') }}</div>
          <div class="gantt-cols">
            <div
              v-for="column in ganttWin.columns"
              :key="column.key"
              class="gantt-col"
              :class="{ 'is-weekend': column.isWeekend, 'is-today': column.isToday }"
              :style="{ width: `${column.width}px` }"
            >
              <template v-if="scale === 'day'">
                <span class="col-date">{{ dayLabel(column.startIso) }}</span>
                <span class="col-week">{{ weekLabel(column.startIso) }}</span>
              </template>
              <template v-else-if="scale === 'week'">
                <!-- 周档表头：起止区间（对齐参考图的「11月23日 – 11月29日」）+ 第几周 -->
                <span class="col-date">{{ weekRangeLabel(column) }}</span>
                <span class="col-week">{{ weekNumberLabel(column) }}</span>
              </template>
              <span v-else class="col-date">{{ monthLabel(column.startIso) }}</span>
            </div>
          </div>
        </div>

        <div v-if="!rows.length" class="gantt-empty">
          {{ $t('workbench.database.gantt.empty') }}
        </div>

        <!-- 任务行：左列常驻吸附，右列是可横向滚动的日期轨道 -->
        <div
          v-for="row in rows"
          :key="row.rowId"
          class="gantt-row"
          @click="onRowClick(row)"
        >
          <div class="gantt-left-cell">
            <div class="task-line">
              <span class="task-title" :title="row.title">{{ row.title || $t('workbench.item.untitled') }}</span>
              <span v-if="row.statusLabel" class="task-status" :class="`is-${row.statusTone || 'todo'}`">
                {{ row.statusLabel }}
              </span>
            </div>
            <div class="task-meta">
              <span v-if="row.owner" class="task-owner">
                <span class="avatar">{{ row.owner.slice(0, 1) }}</span>{{ row.owner }}
              </span>
              <span class="task-range">{{ rangeOf(row) }}</span>
            </div>
          </div>

          <div class="gantt-track" :style="{ width: `${timelineWidth}px` }">
            <div class="track-cells">
              <div
                v-for="column in ganttWin.columns"
                :key="column.key"
                class="track-cell"
                :class="{ 'is-weekend': column.isWeekend, 'is-today': column.isToday }"
                :style="{ width: `${column.width}px` }"
              />
            </div>
            <!-- 任务条：浅色胶囊 + 左侧圆点；完成态变绿并带勾。
                 两端各有一个拖拽手柄：拖左端改开始日、拖右端改截止日，拖条身整体平移。 -->
            <div
              v-if="barMap[row.rowId]"
              class="gantt-bar"
              :class="[
                `is-${row.statusTone || 'todo'}`,
                {
                  'is-tiny': isBarTiny(barMap[row.rowId]),
                  'is-dragging': drag?.rowId === row.rowId,
                },
              ]"
              :style="barStyle(barMap[row.rowId])"
              @pointerdown.stop="onBarPointerDown($event, row, 'move')"
              @click.stop="onBarClick(row)"
            >
              <span
                v-if="canResize(row)"
                class="bar-handle is-start"
                @pointerdown.stop="onBarPointerDown($event, row, 'start')"
              />
              <span class="bar-dot" />
              <span v-if="isBarWide(barMap[row.rowId])" class="bar-text">
                {{ row.title || $t('workbench.item.untitled') }}
              </span>
              <span v-if="row.statusTone === 'done' && !isBarTiny(barMap[row.rowId])" class="bar-check">✓</span>
              <span
                v-if="canResize(row)"
                class="bar-handle is-end"
                @pointerdown.stop="onBarPointerDown($event, row, 'end')"
              />
            </div>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
/**
 * 甘特图视图组件（纯展示）。
 *
 * 日期换算全部在 `database-gantt.ts`（可单测），这里只负责布局与交互：
 * 档位切换、翻页、今日定位、点行开详情。数据由控制器按当前视图顺序给出。
 */
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import {
  ganttBarFor,
  ganttDaysFromPixels,
  ganttDragRange,
  ganttShiftMonths,
  ganttWindow,
  todayIso,
  type GanttBar,
  type GanttColumn,
  type GanttDragMode,
  type GanttRowInput,
  type GanttScale,
} from '@/workbench/editor/database-gantt'
import { shiftDateOnly } from '@/workbench/editor/database-dates'

const props = defineProps<{
  rows: GanttRowInput[]
  /** 只读时不显示拖拽手柄、不接受拖动（与表格的 readonly 状态一致） */
  readonly?: boolean
}>()

const emit = defineEmits<{
  /** 点击行：打开现有的行详情抽屉 */
  open: [rowId: string]
  /** 拖拽结束：把新的起止日期交给父级写回数据库 */
  'resize-range': [payload: { rowId: string; startIso: string; dueIso: string }]
}>()

const { t, locale } = useI18n()

/** 左侧任务列宽度（px）。 */
const LEFT_WIDTH = 248

const SCALE_ITEMS: Array<{ value: GanttScale; labelKey: string }> = [
  { value: 'day', labelKey: 'workbench.database.gantt.scaleDay' },
  { value: 'week', labelKey: 'workbench.database.gantt.scaleWeek' },
  { value: 'month', labelKey: 'workbench.database.gantt.scaleMonth' },
]

const scale = ref<GanttScale>('day')
/** 当前锚点：今天或翻页后的日期；切换档位时保留锚点。 */
const anchor = ref(todayIso())
const today = todayIso()

// ---- 容器宽度 → 窗口铺满 ----
// 时间轴可用宽 = 容器宽 − 左侧任务列；量不到时回退 0（用档位下限）。
const scrollRef = ref<HTMLElement | null>(null)
const availableWidth = ref(0)
let resizeObserver: ResizeObserver | null = null

function measureWidth() {
  const el = scrollRef.value
  if (!el) return
  availableWidth.value = Math.max(0, el.clientWidth - LEFT_WIDTH)
}

const ganttWin = computed(() => ganttWindow(scale.value, anchor.value, today, availableWidth.value))
const timelineWidth = computed(() => ganttWin.value.totalDays * ganttWin.value.dayWidth)

/** 翻页步长：日档 14 天、周档 8 周、月档 6 个自然月。 */
function shift(direction: number) {
  if (scale.value === 'month') {
    anchor.value = ganttShiftMonths(anchor.value, direction * 6)
    return
  }
  anchor.value = shiftDateOnly(anchor.value, direction * ganttWin.value.totalDays)
}

function goToday() {
  anchor.value = today
}

/** 顶部标题：同月显示「2026年12月」，跨月显示首尾月份。 */
const rangeLabel = computed(() => {
  const columns = ganttWin.value.columns
  if (!columns.length) return ''
  const first = columns[0].startIso
  const last = columns[columns.length - 1].startIso
  return first.slice(0, 7) === last.slice(0, 7) ? monthLabel(first) : `${monthLabel(first)} – ${monthLabel(last)}`
})

/** 日期格式化统一走 Intl，六种语言都能显示本地写法。 */
const dayFormatter = computed(() => new Intl.DateTimeFormat(locale.value, { month: 'numeric', day: 'numeric' }))
const weekdayFormatter = computed(() => new Intl.DateTimeFormat(locale.value, { weekday: 'short' }))
const monthFormatter = computed(() => new Intl.DateTimeFormat(locale.value, { year: 'numeric', month: 'long' }))

function toDate(iso: string): Date | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(iso)
  if (!match) return null
  return new Date(Number(match[1]), Number(match[2]) - 1, Number(match[3]))
}

function dayLabel(iso: string): string {
  const date = toDate(iso)
  return date ? dayFormatter.value.format(date) : iso
}

function weekLabel(iso: string): string {
  const date = toDate(iso)
  return date ? weekdayFormatter.value.format(date) : ''
}

function monthLabel(iso: string): string {
  const date = toDate(iso)
  return date ? monthFormatter.value.format(date) : iso
}

/** 周档表头首行：起止区间（如「11月30日 – 12月6日」）。 */
function weekRangeLabel(column: GanttColumn): string {
  return `${dayLabel(column.startIso)} – ${dayLabel(column.endIso)}`
}

/** 周档表头次行：ISO 周号；跨年周带上年份（如「第 1 周 · 2027」）。 */
function weekNumberLabel(column: GanttColumn): string {
  const weekText = t('workbench.database.gantt.weekOf', { week: column.isoWeek })
  return column.isoWeekYear === Number(column.startIso.slice(0, 4))
    ? weekText
    : `${weekText} · ${column.isoWeekYear}`
}

/** 左列的时间范围文案（数字写法，跨语言都可读）。 */
function rangeOf(row: GanttRowInput): string {
  const short = (iso: string) => iso.slice(5).replace('-', '/')
  if (row.startIso && row.dueIso) return `${short(row.startIso)} — ${short(row.dueIso)}`
  if (row.dueIso) return short(row.dueIso)
  if (row.startIso) return short(row.startIso)
  return t('workbench.database.gantt.noDate')
}

/**
 * 每行的条形几何（rowId → bar）。
 *
 * 一次算出所有行的位置：模板里既用它判断「是否画条」，又用它取定位，
 * 避免每行在渲染时重复计算两次。
 */
const barMap = computed<Record<string, GanttBar>>(() => {
  const result: Record<string, GanttBar> = {}
  const win = ganttWin.value
  for (const row of props.rows) {
    // 拖动中的那一行用预览区间，松手前不写库也能看到条跟着走。
    const dragging = dragPreview.value?.rowId === row.rowId
    const source = dragging ? dragPreview.value! : row
    let bar = ganttBarFor(source, win)
    // 拖出窗口时贴边显示：否则条会整个消失，看起来像拖丢了。
    if (!bar && dragging) {
      const pastLeft = (source.dueIso || source.startIso) < win.startIso
      bar = { offsetDays: pastLeft ? 0 : win.totalDays - 1, spanDays: 1 }
    }
    if (bar) result[row.rowId] = bar
  }
  return result
})

/** 条形几何：按天宽度定位，两端各留 1px 让相邻条不粘连（box-sizing 含内边距）。 */
function barStyle(bar: GanttBar): Record<string, string> {
  const dayWidth = ganttWin.value.dayWidth
  return {
    left: `${bar.offsetDays * dayWidth + 2}px`,
    width: `${Math.max(bar.spanDays * dayWidth - 4, 6)}px`,
  }
}

/** 条宽是否够放文字：窄于 40px 时只保留圆点，避免半个字。 */
function isBarWide(bar: GanttBar): boolean {
  return bar.spanDays * ganttWin.value.dayWidth >= 40
}

/** 条极窄（月档的单日条）：连勾都放不下，只留圆点。 */
function isBarTiny(bar: GanttBar): boolean {
  return bar.spanDays * ganttWin.value.dayWidth < 16
}

// ---- 拖拽改期 ----
// 只在 pointerup 时写一次库：拖动过程中用本地预览覆盖条的位置，
// 避免每移动一像素就写一次 Y.Doc。
interface DragState {
  rowId: string
  mode: GanttDragMode
  pointerId: number
  originX: number
  startIso: string
  dueIso: string
  /** 当前已换算出的天数（四舍五入），变化时才重算预览 */
  deltaDays: number
}

const drag = ref<DragState | null>(null)
/** 拖动中的预览区间：有值就用它渲染这一行，其余行照旧。 */
const dragPreview = ref<{ rowId: string; startIso: string; dueIso: string } | null>(null)
/**
 * 拖拽结束后短暂屏蔽点击。
 *
 * 拖完松手时浏览器仍会在条的父级（行）上补发一次 click，
 * 不屏蔽的话「拖一下」会顺带把行详情抽屉打开。
 */
let suppressClickUntil = 0

function isClickSuppressed(): boolean {
  return Date.now() < suppressClickUntil
}

function onRowClick(row: GanttRowInput) {
  if (isClickSuppressed()) return
  emit('open', row.rowId)
}

function onBarClick(row: GanttRowInput) {
  if (isClickSuppressed()) return
  emit('open', row.rowId)
}

/** 只读时不提供拖拽手柄；有任一端日期就能拖（缺的一端可拉出来）。 */
function canResize(row: GanttRowInput): boolean {
  return !props.readonly && Boolean(row.startIso || row.dueIso)
}

function onBarPointerDown(event: PointerEvent, row: GanttRowInput, mode: GanttDragMode) {
  if (props.readonly) return
  // 只响应主键，避免右键菜单触发拖拽。
  if (event.button !== 0) return
  drag.value = {
    rowId: row.rowId,
    mode,
    pointerId: event.pointerId,
    originX: event.clientX,
    startIso: row.startIso,
    dueIso: row.dueIso,
    deltaDays: 0,
  }
  dragPreview.value = { rowId: row.rowId, startIso: row.startIso, dueIso: row.dueIso }
  window.addEventListener('pointermove', onPointerMove)
  window.addEventListener('pointerup', onPointerUp)
  window.addEventListener('pointercancel', onPointerCancel)
  event.preventDefault()
}

function onPointerMove(event: PointerEvent) {
  const state = drag.value
  if (!state || event.pointerId !== state.pointerId) return
  const deltaDays = ganttDaysFromPixels(event.clientX - state.originX, ganttWin.value.dayWidth)
  if (deltaDays === state.deltaDays) return
  state.deltaDays = deltaDays
  dragPreview.value = { rowId: state.rowId, ...ganttDragRange(state) }
}

function onPointerUp(event: PointerEvent) {
  const state = drag.value
  if (!state || event.pointerId !== state.pointerId) return
  // 位移为 0 视为点击：不写库，交给 click 打开详情。
  if (state.deltaDays !== 0 && dragPreview.value) {
    suppressClickUntil = Date.now() + 300
    emit('resize-range', {
      rowId: state.rowId,
      startIso: dragPreview.value.startIso,
      dueIso: dragPreview.value.dueIso,
    })
  }
  cleanupDrag()
}

function onPointerCancel() {
  cleanupDrag()
}

function cleanupDrag() {
  drag.value = null
  dragPreview.value = null
  window.removeEventListener('pointermove', onPointerMove)
  window.removeEventListener('pointerup', onPointerUp)
  window.removeEventListener('pointercancel', onPointerCancel)
}

// ---- 容器宽度监听 ----
onMounted(() => {
  measureWidth()
  if (typeof ResizeObserver !== 'undefined' && scrollRef.value) {
    resizeObserver = new ResizeObserver(measureWidth)
    resizeObserver.observe(scrollRef.value)
  }
})

onBeforeUnmount(() => {
  cleanupDrag()
  resizeObserver?.disconnect()
  resizeObserver = null
})
</script>

<style lang="less" scoped>
/* 根容器铺满宿主给它的矩形；top 由父级按工具条下沿注入，背景不透明以免透出表格 */
.gantt-view {
  position: absolute;
  right: 0;
  bottom: 0;
  left: 0;
  z-index: 8;
  display: flex;
  flex-direction: column;
  background: var(--td-bg-color-container);
}

.gantt-head {
  display: flex;
  flex: none;
  align-items: center;
  gap: 10px;
  padding: 8px 16px;
  border-bottom: 1px solid var(--td-component-stroke);
}

.gantt-head .spacer {
  flex: 1;
}

.gantt-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--td-text-color-primary);
}

/* 日 / 周 / 月：分段按钮，选中项按品牌色描边 */
.gantt-scale {
  display: inline-flex;
  padding: 2px;
  border: 1px solid var(--td-component-stroke);
  border-radius: 6px;
}

.scale-btn {
  height: 22px;
  padding: 0 10px;
  border: 0;
  border-radius: 4px;
  background: none;
  color: var(--td-text-color-secondary);
  font-size: 12px;
  cursor: pointer;
}

.scale-btn.is-active {
  background: var(--td-bg-color-container-hover);
  color: var(--td-text-color-primary);
  font-weight: 600;
}

.gantt-nav {
  display: inline-flex;
  gap: 4px;
}

.nav-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 24px;
  height: 24px;
  padding: 0 6px;
  border: 1px solid var(--td-component-stroke);
  border-radius: 4px;
  background: var(--td-bg-color-container);
  color: var(--td-text-color-secondary);
  font-size: 12px;
  cursor: pointer;
}

.nav-btn:hover {
  color: var(--td-text-color-primary);
  background: var(--td-bg-color-container-hover);
}

.nav-btn.is-today {
  padding: 0 10px;
}

/* 单一滚动容器：竖向滚动整行，横向滚动只走右侧轨道（左列 sticky） */
.gantt-scroll {
  flex: 1;
  min-height: 0;
  overflow: auto;
}

.gantt-table {
  min-width: 100%;
}

.gantt-header-row {
  position: sticky;
  top: 0;
  z-index: 3;
  display: flex;
  background: var(--td-bg-color-container);
  border-bottom: 1px solid var(--td-component-stroke);
}

.gantt-left-head {
  position: sticky;
  left: 0;
  z-index: 4;
  display: flex;
  flex: none;
  align-items: center;
  width: 248px;
  height: 44px;
  padding: 0 12px;
  border-right: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-placeholder);
  font-size: 11px;
  /* 宽度必须含内边距与边框：JS 按 248px 计算时间轴可用宽度 */
  box-sizing: border-box;
}

.gantt-cols {
  display: flex;
}

.gantt-col {
  display: flex;
  flex: none;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  height: 44px;
  border-right: 1px solid var(--td-component-stroke);
  color: var(--td-text-color-secondary);
  font-size: 11px;
  white-space: nowrap;
  /* 宽度必须含边框：条形按 dayWidth 按天定位，多出的 1px 会逐列累积成明显错位 */
  box-sizing: border-box;
}

.gantt-col .col-date {
  color: var(--td-text-color-primary);
  font-weight: 500;
}

.gantt-col .col-week {
  margin-top: 2px;
  color: var(--td-text-color-placeholder);
  font-size: 10px;
}

/* 周档表头需要容纳两行（区间 + 周号），列宽也较宽 */
.gantt-view.is-scale-week .gantt-col {
  line-height: 1.3;
  text-align: center;
}

.gantt-col.is-weekend {
  background: color-mix(in srgb, var(--td-text-color-primary) 3%, transparent);
}

/* 今日列：浅绿高亮（表头与轨道一致） */
.gantt-col.is-today,
.track-cell.is-today {
  background: color-mix(in srgb, #0b9a6a 10%, transparent);
}

.gantt-empty {
  padding: 24px 16px;
  color: var(--td-text-color-placeholder);
  font-size: 12px;
}

.gantt-row {
  display: flex;
  border-bottom: 1px solid var(--td-component-stroke);
  cursor: pointer;
}

.gantt-row:hover .gantt-left-cell,
.gantt-row:hover .track-cell {
  background-color: var(--td-bg-color-container-hover);
}

.gantt-left-cell {
  position: sticky;
  left: 0;
  z-index: 2;
  display: flex;
  flex: none;
  flex-direction: column;
  justify-content: center;
  gap: 4px;
  width: 248px;
  min-height: 62px;
  padding: 8px 12px;
  border-right: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
  /* 与表头同口径：宽 248px 含内边距，时间轴可用宽度才量得准 */
  box-sizing: border-box;
}

.task-line {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.task-title {
  overflow: hidden;
  color: var(--td-text-color-primary);
  font-size: 13px;
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.task-status {
  flex: none;
  padding: 1px 6px;
  border-radius: 999px;
  font-size: 10px;
  white-space: nowrap;
}

.task-status.is-todo {
  background: #f1f1ef;
  color: #777;
}

.task-status.is-doing {
  background: #e9f2ff;
  color: #3b64a8;
}

.task-status.is-done {
  background: #e9f8ec;
  color: #0b7a42;
}

.task-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  color: var(--td-text-color-placeholder);
  font-size: 11px;
}

.task-owner {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex: none;
}

.avatar {
  display: grid;
  place-items: center;
  width: 16px;
  height: 16px;
  border-radius: 50%;
  background: #d9f1e2;
  color: #0b5c36;
  font-size: 9px;
  font-weight: 600;
}

.task-range {
  overflow: hidden;
  font-variant-numeric: tabular-nums;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* 右侧轨道：列背景 + 绝对定位的任务条 */
.gantt-track {
  position: relative;
  flex: none;
  min-height: 62px;
}

.track-cells {
  display: flex;
  height: 100%;
}

.track-cell {
  flex: none;
  height: 100%;
  border-right: 1px solid var(--td-component-stroke);
  /* 与表头列同一口径：宽度含边框，条形才不会逐列左偏 */
  box-sizing: border-box;
}

.track-cell.is-weekend {
  background: color-mix(in srgb, var(--td-text-color-primary) 3%, transparent);
}

.track-cell.is-weekend.is-today {
  background: color-mix(in srgb, #0b9a6a 10%, transparent);
}

/* 任务条：浅灰胶囊 + 左侧小圆点；完成态绿色带勾 */
.gantt-bar {
  position: absolute;
  top: 50%;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 22px;
  padding: 0 8px;
  border-radius: 6px;
  background: color-mix(in srgb, var(--td-text-color-primary) 7%, transparent);
  transform: translateY(-50%);
  /* 手柄要伸出条外才能抓住（条宽可能只有 6px），文字截断交给 .bar-text 自己处理 */
  overflow: visible;
  /* 宽度由 JS 按天数算出：必须含内边距，否则条的右端会越过列线 */
  box-sizing: border-box;
  cursor: grab;
  /* 拖动期间不要触发浏览器的文本选择 */
  user-select: none;
  touch-action: none;
}

.gantt-bar.is-dragging {
  cursor: grabbing;
  /* 拖动中的条浮起来，和未拖动的条区分开 */
  z-index: 2;
  box-shadow: 0 2px 8px rgb(0 0 0 / 12%);
}

/* 两侧手柄：伸出条外，保证单日小胶囊也能分别抓住左右两端 */
.bar-handle {
  position: absolute;
  top: 0;
  bottom: 0;
  width: 8px;
  cursor: ew-resize;
}

.bar-handle.is-start {
  left: -4px;
}

.bar-handle.is-end {
  right: -4px;
}

/* 极窄条：手柄再往外挪，避免左右两个手柄叠在一起 */
.gantt-view .gantt-bar.is-tiny .bar-handle {
  width: 9px;
}

.gantt-bar.is-tiny .bar-handle.is-start {
  left: -9px;
}

.gantt-bar.is-tiny .bar-handle.is-end {
  right: -9px;
}

.bar-handle::after {
  content: '';
  position: absolute;
  top: 50%;
  width: 2px;
  height: 10px;
  border-radius: 1px;
  background: rgb(0 0 0 / 32%);
  transform: translateY(-50%);
  opacity: 0;
  transition: opacity 0.12s;
}

.bar-handle.is-start::after {
  right: 1px;
}

.bar-handle.is-end::after {
  left: 1px;
}

.gantt-bar:hover .bar-handle::after {
  opacity: 1;
}

/* 窄条：去掉左右内边距，圆点与勾居中，宽度才够 */
.gantt-view.is-scale-week .gantt-bar,
.gantt-view.is-scale-month .gantt-bar {
  justify-content: center;
  gap: 2px;
  padding: 0 2px;
}

/* 极窄条：只放圆点，勾也收起，否则圆点与勾都会被裁掉一半 */
.gantt-bar.is-tiny {
  gap: 0;
  padding: 0 1px;
}

.bar-dot {
  flex: none;
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: #9aa29b;
}

.bar-text {
  overflow: hidden;
  color: var(--td-text-color-primary);
  font-size: 11px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.gantt-bar.is-doing {
  background: #e9f2ff;
}

.gantt-bar.is-doing .bar-dot {
  background: #4a7fd4;
}

.gantt-bar.is-done {
  background: #e9f8ec;
}

.gantt-bar.is-done .bar-dot {
  background: #0b9a6a;
}

.gantt-bar.is-done .bar-text {
  color: #0b7a42;
}

.bar-check {
  flex: none;
  color: #0b9a6a;
  font-size: 10px;
  font-weight: 700;
}

/* 深色主题：浅色胶囊在暗底上过亮，换成半透明 */
:global(:root[theme-mode='dark']) .gantt-bar {
  background: rgba(255, 255, 255, 0.1);
}

:global(:root[theme-mode='dark']) .gantt-bar.is-doing {
  background: rgba(74, 127, 212, 0.24);
}

:global(:root[theme-mode='dark']) .gantt-bar.is-done {
  background: rgba(11, 154, 106, 0.24);
}

:global(:root[theme-mode='dark']) .task-status.is-todo {
  background: rgba(255, 255, 255, 0.08);
  color: var(--td-text-color-secondary);
}

:global(:root[theme-mode='dark']) .task-status.is-doing {
  background: rgba(74, 127, 212, 0.2);
  color: #8db4f2;
}

:global(:root[theme-mode='dark']) .task-status.is-done {
  background: rgba(11, 154, 106, 0.2);
  color: #6fd6a8;
}

:global(:root[theme-mode='dark']) .avatar {
  background: rgba(11, 154, 106, 0.24);
  color: #8fe3c2;
}
</style>
