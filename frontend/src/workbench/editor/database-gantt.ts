/**
 * 甘特图纯逻辑（工作台事项的第四个视图，工作台自绘）。
 *
 * 只做「日期 → 列 / 条形几何」的换算，不碰 DOM 与 store：
 * 组件负责渲染，控制器负责取行数据，单测直接跑这里的函数。
 *
 * 口径（与需求确认一致）：
 *   - 日 / 周 / 月只改「一天占多少像素」和表头分组，条形始终按天精确定位；
 *   - 行内只有截止日 → 画单日胶囊（里程碑）；只有开始日 → 画在开始日；
 *     两者都空 → 不画条，但左侧仍列出行。
 */
import { diffDateOnly, formatLocalDate, parseDateOnly, shiftDateOnly } from './database-dates'

export type GanttScale = 'day' | 'week' | 'month'

/**
 * 每档的一天宽度与窗口长度（天）。
 *
 * `spanDays` 是**最小**窗口长度：实际列数会按容器可用宽度向上取整，
 * 避免右侧留下一大片空白（用户反馈：日档右侧还有空间却没日期）。
 */
export const GANTT_SCALES: Record<GanttScale, { dayWidth: number; spanDays: number; leadDays: number }> = {
  // 日档：今天左侧留 1 天，最少 14 天（一屏能看全时正好铺满）。
  day: { dayWidth: 48, spanDays: 14, leadDays: 1 },
  // 周档：从本周周一（含）起最少 8 周（每列 7 天 × 20px）。
  week: { dayWidth: 20, spanDays: 56, leadDays: 0 },
  // 月档：从上一自然月 1 日起共 6 个自然月（列宽按天数算，保证条形定位准确）。
  month: { dayWidth: 10, spanDays: 0, leadDays: 0 },
}

/** 月档的窗口月数。 */
const MONTH_COLUMNS = 6

/** 一列日期网格。 */
export interface GanttColumn {
  /** 唯一键：日档是日期，周档是周一日期，月档是 `YYYY-MM`。 */
  key: string
  /** 该列第一天（本地日历日）。 */
  startIso: string
  /** 该列覆盖的自然日数。 */
  days: number
  /** 该列的像素宽度 = days × dayWidth。 */
  width: number
  /** 是否包含今天（表头高亮 + 一条竖线）。 */
  isToday: boolean
  /** 日档的周末列（底色区分）；周 / 月档恒为 false。 */
  isWeekend: boolean
  /** 该列最后一个自然日（含），便于表头显示区间。 */
  endIso: string
  /** ISO 周序号（周档显示「第 49 周」）。 */
  isoWeek: number
  /** ISO 周所属年份（跨年周需要，如「第 1 周 · 2027」）。 */
  isoWeekYear: number
}

/** 一个甘特窗口：起始日 + 列 + 总天数。 */
export interface GanttWindow {
  startIso: string
  columns: GanttColumn[]
  /** 窗口总天数（条形几何的分母）。 */
  totalDays: number
  dayWidth: number
}

/** 行输入：只带甘特需要的字段，来源是数据库当前视图的行。 */
export interface GanttRowInput {
  rowId: string
  title: string
  owner: string
  statusLabel: string
  /** 状态语义档位，用于条形与状态点的配色；无状态时为空。 */
  statusTone: 'todo' | 'doing' | 'done' | ''
  startIso: string
  dueIso: string
}

/** 条形几何：距窗口第一天的天数 + 覆盖天数。 */
export interface GanttBar {
  offsetDays: number
  spanDays: number
}

/** 今天（本地日历日）。 */
export function todayIso(now: Date = new Date()): string {
  return formatLocalDate(now)
}

/** 某天所在周的周一（周一为一周起点）。 */
function mondayOf(iso: string): string {
  const stamp = new Date(`${iso}T00:00:00`).getTime()
  if (Number.isNaN(stamp)) return iso
  const weekday = (new Date(stamp).getDay() + 6) % 7 // 周一=0 … 周日=6
  return shiftDateOnly(iso, -weekday)
}

/** 某天所在自然月的 1 日。 */
function monthStartOf(iso: string): string {
  const parsed = parseDateOnly(iso)
  return parsed ? `${parsed.slice(0, 7)}-01` : iso
}

/** 自然月平移（按月份算，不按 30 天算，避免 2 月把起点提前两个月）。 */
function shiftMonthStart(iso: string, delta: number): string {
  const start = monthStartOf(iso)
  const year = Number(start.slice(0, 4))
  const month = Number(start.slice(5, 7))
  const date = new Date(year, month - 1 + delta, 1)
  return formatLocalDate(date)
}

/** 自然月的天数。 */
function daysInMonth(iso: string): number {
  const parts = /\d{4}-(\d{2})/.exec(iso)
  const month = parts ? Number(parts[1]) : 1
  const year = Number(iso.slice(0, 4))
  return new Date(year, month, 0).getDate()
}

/** 生成一列；宽度按天数换算，保证条形与列边界同基准。 */
function makeColumn(
  key: string,
  startIso: string,
  days: number,
  dayWidth: number,
  today: string,
  isWeekend: boolean,
): GanttColumn {
  const offset = diffDateOnly(startIso, today)
  const isToday = offset !== null && offset >= 0 && offset < days
  const { week, year } = isoWeekOf(startIso)
  return {
    key,
    startIso,
    days,
    width: days * dayWidth,
    isToday,
    isWeekend,
    endIso: shiftDateOnly(startIso, days - 1),
    isoWeek: week,
    isoWeekYear: year,
  }
}

/**
 * ISO 8601 周序号（周一为一周起点，含 1 月 4 日的那周是第 1 周）。
 *
 * 用 UTC 计算避免本地时区把日期推前/推后一天；跨年时 `year` 是周所属年份，
 * 例如 2026-12-28 属于「2027 年第 1 周」，表头才能标对。
 */
export function isoWeekOf(iso: string): { week: number; year: number } {
  const parts = /^(\d{4})-(\d{2})-(\d{2})$/.exec(iso)
  if (!parts) return { week: 1, year: 0 }
  const date = new Date(Date.UTC(Number(parts[1]), Number(parts[2]) - 1, Number(parts[3])))
  // 取当周周四：ISO 规定「周所属年份」由该周周四落在哪一年决定。
  const dayNumber = (date.getUTCDay() + 6) % 7 // 周一=0 … 周日=6
  date.setUTCDate(date.getUTCDate() - dayNumber + 3)
  const year = date.getUTCFullYear()
  const firstThursday = new Date(Date.UTC(year, 0, 4))
  const firstDayNumber = (firstThursday.getUTCDay() + 6) % 7
  firstThursday.setUTCDate(firstThursday.getUTCDate() - firstDayNumber + 3)
  const week = 1 + Math.round((date.getTime() - firstThursday.getTime()) / (7 * 86_400_000))
  return { week, year }
}

/**
 * 按容器可用宽度决定列数，并回算「有效天宽」让轨道刚好铺满。
 *
 * 只取整列数会让右侧余出不足一列的空白，或反过来溢出一条横向滚动条；
 * 这里先按标准天宽取最近的整列数，再把天宽微调成 available / 天数，
 * 列宽仍均匀、条形仍按天定位，且轨道宽度正好等于可用宽度。
 */
function fitTimeline(
  minDays: number,
  unitDays: number,
  baseDayWidth: number,
  availableWidth: number | undefined,
): { totalDays: number; dayWidth: number } {
  const minUnits = Math.max(1, Math.round(minDays / unitDays))
  if (!availableWidth || availableWidth <= 0) {
    return { totalDays: minUnits * unitDays, dayWidth: baseDayWidth }
  }
  const units = Math.max(minUnits, Math.round(availableWidth / (baseDayWidth * unitDays)))
  const totalDays = units * unitDays
  return { totalDays, dayWidth: availableWidth / totalDays }
}

/**
 * 计算甘特窗口。
 *
 * `anchorIso` 是「今天 / 翻页」的锚点；列宽度与组成由档位决定。
 * `availableWidth` 是时间轴可用像素宽：给了就按它把列数向上取整铺满，
 * 不给（单测 / 首帧）就退回档位下限。
 * 月档按自然月切列（28~31 天），因此每列宽度略有差异，但条形仍按天对齐。
 */
export function ganttWindow(
  scale: GanttScale,
  anchorIso: string,
  today = todayIso(),
  availableWidth?: number,
): GanttWindow {
  const config = GANTT_SCALES[scale]
  const dayWidth = config.dayWidth

  if (scale === 'month') {
    // 上一个自然月起，避免「今天所在的月」被切成残缺的第一列。
    const startIso = shiftMonthStart(anchorIso, -1)
    // 先按标准天宽排出足够多的自然月，再按总天数回算有效天宽，保证刚好铺满。
    const buildMonths = (dayWidthOf: number) => {
      const columns: GanttColumn[] = []
      let cursor = startIso
      for (let index = 0; index < 60; index += 1) {
        const days = daysInMonth(cursor)
        columns.push(makeColumn(cursor.slice(0, 7), cursor, days, dayWidthOf, today, false))
        cursor = shiftDateOnly(cursor, days)
        const totalDays = columns.reduce((sum, column) => sum + column.days, 0)
        // 至少 6 个月；给了宽度就排到铺满为止。
        const enough = availableWidth ? totalDays * dayWidthOf >= availableWidth : index + 1 >= MONTH_COLUMNS
        if (index + 1 >= MONTH_COLUMNS && enough) break
      }
      return columns
    }
    const probe = buildMonths(dayWidth)
    const totalDays = probe.reduce((sum, column) => sum + column.days, 0)
    const effectiveDayWidth = availableWidth && availableWidth > 0 ? availableWidth / totalDays : dayWidth
    const columns = effectiveDayWidth === dayWidth ? probe : buildMonths(effectiveDayWidth)
    return { startIso, columns, totalDays, dayWidth: effectiveDayWidth }
  }

  const startIso =
    scale === 'day' ? shiftDateOnly(anchorIso, -config.leadDays) : mondayOf(anchorIso)
  const columnDays = scale === 'day' ? 1 : 7
  const fitted = fitTimeline(config.spanDays, columnDays, dayWidth, availableWidth)
  const count = fitted.totalDays / columnDays
  const columns: GanttColumn[] = []
  for (let index = 0; index < count; index += 1) {
    const columnStart = shiftDateOnly(startIso, index * columnDays)
    columns.push(
      makeColumn(
        columnStart,
        columnStart,
        columnDays,
        fitted.dayWidth,
        today,
        // 周末只在日档区分；周列本身跨周末，不做底色。
        scale === 'day' ? isWeekend(columnStart) : false,
      ),
    )
  }
  return { startIso, columns, totalDays: fitted.totalDays, dayWidth: fitted.dayWidth }
}

/** 周六 / 周日。 */
export function isWeekend(iso: string): boolean {
  const stamp = new Date(`${iso}T00:00:00`).getTime()
  if (Number.isNaN(stamp)) return false
  const day = new Date(stamp).getDay()
  return day === 0 || day === 6
}

/** 之后某个月 1 日（用于月档翻页）。 */
export function ganttShiftMonths(anchorIso: string, delta: number): string {
  return shiftMonthStart(anchorIso, delta)
}

/**
 * 计算一行的条形；返回 `null` 表示没有日期可画。
 *
 * 起止都有 → 取区间（起止颠倒时自动交换，跨度含首尾）；
 * 只有一端 → 单日胶囊；完全落在窗口外 → null（避免画出看不见的条）。
 */
export function ganttBarFor(
  row: Pick<GanttRowInput, 'startIso' | 'dueIso'>,
  window: Pick<GanttWindow, 'startIso' | 'totalDays'>,
): GanttBar | null {
  const start = row.startIso || row.dueIso
  const end = row.dueIso || row.startIso
  if (!start || !end) return null
  const startOffset = diffDateOnly(window.startIso, start)
  const endOffset = diffDateOnly(window.startIso, end)
  if (startOffset === null || endOffset === null) return null
  // 起止颠倒（用户先填截止日再补开始日）时按区间处理，不丢条。
  const from = Math.min(startOffset, endOffset)
  const to = Math.max(startOffset, endOffset)
  if (to < 0 || from >= window.totalDays) return null
  const offsetDays = Math.max(0, from)
  const clampedEnd = Math.min(window.totalDays - 1, to)
  return { offsetDays, spanDays: clampedEnd - offsetDays + 1 }
}

/** 拖拽模式：整体平移 / 拖左端改开始日 / 拖右端改截止日。 */
export type GanttDragMode = 'move' | 'start' | 'end'

/** 一次拖拽的输入：初始区间 + 指针移动的天数（可为负）。 */
export interface GanttDragInput {
  mode: GanttDragMode
  startIso: string
  dueIso: string
  deltaDays: number
}

/**
 * 拖拽后的新起止日期（纯函数，便于单测）。
 *
 * 规则：
 *   - `move` 整体平移，两端同时移动，保持跨度不变；
 *   - `start` 只动开始日、`end` 只动截止日，且不允许越过另一端
 *     （最小跨度为 1 天，开始日不能晚于截止日）；
 *   - 只有一端有日期时，缺失的一端当作与现有日期同一天：
 *     例如只有截止日的单日胶囊，往左拖左端就会「长出」开始日，
 *     从而把单日点变成一个区间。
 */
export function ganttDragRange(input: GanttDragInput): { startIso: string; dueIso: string } {
  const { mode, deltaDays } = input
  if (mode === 'move') {
    return {
      startIso: input.startIso ? shiftDateOnly(input.startIso, deltaDays) : '',
      dueIso: input.dueIso ? shiftDateOnly(input.dueIso, deltaDays) : '',
    }
  }
  // 缺失的一端以另一端为锚点：单日胶囊也能从一端拉出区间。
  const anchorStart = input.startIso || input.dueIso
  const anchorDue = input.dueIso || input.startIso
  if (!anchorStart || !anchorDue) return { startIso: input.startIso, dueIso: input.dueIso }
  if (mode === 'start') {
    let nextStart = shiftDateOnly(anchorStart, deltaDays)
    // 左端最多推到截止日当天（最小跨度 1 天）。
    if ((diffDateOnly(nextStart, anchorDue) ?? 0) < 0) nextStart = anchorDue
    return { startIso: nextStart, dueIso: input.dueIso }
  }
  let nextDue = shiftDateOnly(anchorDue, deltaDays)
  // 右端最多退到开始日当天。
  if ((diffDateOnly(anchorStart, nextDue) ?? 0) < 0) nextDue = anchorStart
  return { startIso: input.startIso, dueIso: nextDue }
}

/** 指针横向位移 → 天数（按当档的一天像素宽换算，至少 1 天的粒度）。 */
export function ganttDaysFromPixels(pixels: number, dayWidth: number): number {
  if (!Number.isFinite(pixels) || dayWidth <= 0) return 0
  return Math.round(pixels / dayWidth)
}
