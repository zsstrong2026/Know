import assert from 'node:assert/strict'
import { test } from 'node:test'

import {
  GANTT_SCALES,
  ganttBarFor,
  ganttDaysFromPixels,
  ganttDragRange,
  ganttWindow,
  isWeekend,
  isoWeekOf,
  todayIso,
} from './database-gantt'

const TODAY = '2026-12-05' // 周六

test('todayIso：本地日历日，不受时区影响', () => {
  assert.equal(todayIso(new Date(2026, 11, 5, 23, 30)), '2026-12-05')
  assert.equal(todayIso(new Date(2026, 0, 1, 0, 30)), '2026-01-01')
})

test('ganttWindow：日档以今天为准留出前导天，共 14 列', () => {
  const window = ganttWindow('day', TODAY, TODAY)
  assert.equal(window.columns.length, GANTT_SCALES.day.spanDays)
  // 今天左侧留 1 天：窗口首日是 12-04
  assert.equal(window.startIso, '2026-12-04')
  assert.equal(window.totalDays, 14)
  const todayColumn = window.columns.find((column) => column.isToday)
  assert.ok(todayColumn)
  assert.equal(todayColumn.startIso, TODAY)
  assert.equal(todayColumn.width, GANTT_SCALES.day.dayWidth)
})

test('ganttWindow：日档只有周末列打标记', () => {
  const window = ganttWindow('day', TODAY, TODAY)
  assert.equal(isWeekend('2026-12-05'), true)
  assert.equal(isWeekend('2026-12-07'), false)
  // 12-05 是周六 → 对应列 isWeekend；12-07 周一是普通列
  assert.equal(window.columns.find((column) => column.startIso === '2026-12-05')?.isWeekend, true)
  assert.equal(window.columns.find((column) => column.startIso === '2026-12-07')?.isWeekend, false)
})

test('ganttWindow：周档从本周周一开始，共 8 列', () => {
  const window = ganttWindow('week', TODAY, TODAY)
  assert.equal(window.columns.length, 8)
  // 2026-12-05 是周六，所在周周一为 11-30
  assert.equal(window.startIso, '2026-11-30')
  assert.equal(window.columns[0].days, 7)
  assert.equal(window.columns[0].width, GANTT_SCALES.week.dayWidth * 7)
})

test('ganttWindow：月档从上一自然月起共 6 个自然月', () => {
  const window = ganttWindow('month', TODAY, TODAY)
  assert.equal(window.columns.length, 6)
  assert.equal(window.startIso, '2026-11-01')
  assert.equal(window.columns[0].days, 30)
  assert.equal(window.columns[1].days, 31)
  assert.equal(window.columns[2].key, '2027-01')
  // 宽度按天算：12 月 31 天
  assert.equal(window.columns[2].width, 31 * GANTT_SCALES.month.dayWidth)
})

test('ganttBarFor：起止都有时按区间取跨度（含首尾）', () => {
  const window = ganttWindow('day', TODAY, TODAY)
  const bar = ganttBarFor({ startIso: '2026-12-04', dueIso: '2026-12-08' }, window)
  assert.deepEqual(bar, { offsetDays: 0, spanDays: 5 })
})

test('ganttBarFor：起止颠倒时按区间处理', () => {
  const window = ganttWindow('day', TODAY, TODAY)
  const bar = ganttBarFor({ startIso: '2026-12-08', dueIso: '2026-12-04' }, window)
  assert.deepEqual(bar, { offsetDays: 0, spanDays: 5 })
})

test('ganttBarFor：只有截止日时画单日胶囊', () => {
  const window = ganttWindow('day', TODAY, TODAY)
  const bar = ganttBarFor({ startIso: '', dueIso: '2026-12-07' }, window)
  assert.deepEqual(bar, { offsetDays: 3, spanDays: 1 })
})

test('ganttBarFor：只有开始日时也画单日胶囊', () => {
  const window = ganttWindow('day', TODAY, TODAY)
  const bar = ganttBarFor({ startIso: '2026-12-06', dueIso: '' }, window)
  assert.deepEqual(bar, { offsetDays: 2, spanDays: 1 })
})

test('ganttBarFor：没有日期或无法解析时返回 null', () => {
  const window = ganttWindow('day', TODAY, TODAY)
  assert.equal(ganttBarFor({ startIso: '', dueIso: '' }, window), null)
  assert.equal(ganttBarFor({ startIso: 'bad-date', dueIso: '' }, window), null)
})

test('ganttBarFor：完全落在窗口外时不画条', () => {
  const window = ganttWindow('day', TODAY, TODAY)
  assert.equal(ganttBarFor({ startIso: '2026-11-01', dueIso: '2026-11-03' }, window), null)
  assert.equal(ganttBarFor({ startIso: '2027-01-01', dueIso: '2027-01-02' }, window), null)
})

test('ganttBarFor：跨窗口边界时裁剪到窗口内', () => {
  const window = ganttWindow('day', TODAY, TODAY)
  // 起点在窗口之前、终点在窗口内
  const bar = ganttBarFor({ startIso: '2026-11-20', dueIso: '2026-12-06' }, window)
  assert.deepEqual(bar, { offsetDays: 0, spanDays: 3 })
})

test('isoWeekOf：ISO 周序号与所属年份（跨年周归属下一年）', () => {
  // 2026-12-05 是周六，属于第 49 周
  assert.deepEqual(isoWeekOf('2026-12-05'), { week: 49, year: 2026 })
  // 2026-11-30 是周一，第 49 周的开始
  assert.deepEqual(isoWeekOf('2026-11-30'), { week: 49, year: 2026 })
  // 2026 年有 53 个 ISO 周：12-28 起的这一周是 2026 年第 53 周
  assert.deepEqual(isoWeekOf('2026-12-28'), { week: 53, year: 2026 })
  // 2027-01-04 是 2027 年第 1 周的周一
  assert.deepEqual(isoWeekOf('2027-01-04'), { week: 1, year: 2027 })
})

test('ganttWindow：给了可用宽度就按宽度铺满，右侧不再留空', () => {
  const narrow = ganttWindow('day', TODAY, TODAY, 800)
  const wide = ganttWindow('day', TODAY, TODAY, 1600)
  // 800 / 48 ≈ 17 天（四舍五入取最近整列）
  assert.equal(narrow.totalDays, 17)
  assert.ok(wide.totalDays > narrow.totalDays)
  // 有效天宽回算后，轨道总宽必须正好等于可用宽度（既不空白也不溢出）
  assert.ok(Math.abs(narrow.totalDays * narrow.dayWidth - 800) < 0.001)
  assert.ok(Math.abs(wide.totalDays * wide.dayWidth - 1600) < 0.001)
})

test('ganttWindow：周档按宽度补整周，列宽仍均匀', () => {
  const window = ganttWindow('week', TODAY, TODAY, 1400)
  // 1400 / (20×7) = 10 周
  assert.equal(window.columns.length, 10)
  assert.ok(Math.abs(window.columns.length * window.columns[0].width - 1400) < 0.001)
  // 每列都是 7 天，且列宽一致
  for (const column of window.columns) assert.equal(column.days, 7)
  assert.ok(Math.abs(window.columns[9].width - window.columns[0].width) < 0.001)
})

test('ganttWindow：月档按宽度补月，总宽正好铺满', () => {
  const window = ganttWindow('month', TODAY, TODAY, 1400)
  assert.ok(window.columns.length >= 6)
  assert.ok(Math.abs(window.totalDays * window.dayWidth - 1400) < 0.001)
})

test('ganttWindow：宽度小于下限时保持档位下限，不缩到看不全', () => {
  const window = ganttWindow('day', TODAY, TODAY, 200)
  assert.equal(window.totalDays, GANTT_SCALES.day.spanDays)
})

test('ganttWindow：不给宽度时退回下限（单测与首帧）', () => {
  assert.equal(ganttWindow('day', TODAY, TODAY).totalDays, GANTT_SCALES.day.spanDays)
  assert.equal(ganttWindow('week', TODAY, TODAY).columns.length, 8)
  assert.equal(ganttWindow('month', TODAY, TODAY).columns.length, 6)
})

test('ganttWindow：周档列带起止区间与 ISO 周号', () => {
  const window = ganttWindow('week', TODAY, TODAY)
  const first = window.columns[0]
  assert.equal(first.startIso, '2026-11-30')
  assert.equal(first.endIso, '2026-12-06')
  assert.equal(first.isoWeek, 49)
  assert.equal(first.isoWeekYear, 2026)
})

test('ganttDragRange：整体平移保持跨度不变', () => {
  const next = ganttDragRange({ mode: 'move', startIso: '2026-12-04', dueIso: '2026-12-08', deltaDays: 3 })
  assert.deepEqual(next, { startIso: '2026-12-07', dueIso: '2026-12-11' })
})

test('ganttDragRange：拖左端不越过截止日（最小跨度 1 天）', () => {
  const next = ganttDragRange({ mode: 'start', startIso: '2026-12-04', dueIso: '2026-12-08', deltaDays: 30 })
  assert.deepEqual(next, { startIso: '2026-12-08', dueIso: '2026-12-08' })
})

test('ganttDragRange：拖右端不越过开始日', () => {
  const next = ganttDragRange({ mode: 'end', startIso: '2026-12-04', dueIso: '2026-12-08', deltaDays: -30 })
  assert.deepEqual(next, { startIso: '2026-12-04', dueIso: '2026-12-04' })
})

test('ganttDragRange：正常拖两端各自生效', () => {
  assert.deepEqual(
    ganttDragRange({ mode: 'start', startIso: '2026-12-04', dueIso: '2026-12-08', deltaDays: -2 }),
    { startIso: '2026-12-02', dueIso: '2026-12-08' },
  )
  assert.deepEqual(
    ganttDragRange({ mode: 'end', startIso: '2026-12-04', dueIso: '2026-12-08', deltaDays: 5 }),
    { startIso: '2026-12-04', dueIso: '2026-12-13' },
  )
})

test('ganttDragRange：只有截止日时，左端可以拉出开始日', () => {
  assert.deepEqual(
    ganttDragRange({ mode: 'start', startIso: '', dueIso: '2026-12-08', deltaDays: -3 }),
    { startIso: '2026-12-05', dueIso: '2026-12-08' },
  )
  // 往右拖左端不能越过截止日
  assert.deepEqual(
    ganttDragRange({ mode: 'start', startIso: '', dueIso: '2026-12-08', deltaDays: 5 }),
    { startIso: '2026-12-08', dueIso: '2026-12-08' },
  )
})

test('ganttDragRange：只有开始日时，右端可以拉出截止日', () => {
  assert.deepEqual(
    ganttDragRange({ mode: 'end', startIso: '2026-12-04', dueIso: '', deltaDays: 4 }),
    { startIso: '2026-12-04', dueIso: '2026-12-08' },
  )
  // 往左拖右端不能越过开始日
  assert.deepEqual(
    ganttDragRange({ mode: 'end', startIso: '2026-12-04', dueIso: '', deltaDays: -2 }),
    { startIso: '2026-12-04', dueIso: '2026-12-04' },
  )
})

test('ganttDragRange：没有日期时拖拽不产生脏值', () => {
  assert.deepEqual(
    ganttDragRange({ mode: 'start', startIso: '', dueIso: '', deltaDays: 3 }),
    { startIso: '', dueIso: '' },
  )
})

test('ganttDaysFromPixels：按天宽换算并四舍五入', () => {
  assert.equal(ganttDaysFromPixels(96, 48), 2)
  assert.equal(ganttDaysFromPixels(70, 48), 1)
  // 向左拖：Math.round(-2.5) 在 JS 里是 -2（朝 +∞ 取整），这里按「拖过半格才换天」处理
  assert.equal(ganttDaysFromPixels(-50, 20), -2)
  assert.equal(ganttDaysFromPixels(-130, 20), -6)
  assert.equal(ganttDaysFromPixels(10, 0), 0)
})
