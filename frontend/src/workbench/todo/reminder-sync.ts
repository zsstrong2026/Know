/**
 * 「同步到提醒」：把 To-do 数据库的当前行上报给服务端镜像（Task 9）。
 *
 * 分工：
 *   - 本文件只读 `DatabaseBlockDataSource`（`rows$` / `cellValueGet`），不写 store，
 *     因此不会与用户的编辑争抢，也不产生第二份数据库状态；
 *   - 状态归一化与日期格式化是两个**纯函数**，可在 `tsx --test` 里直接跑
 *     （不引入 BlockSuite，见 `reminder-sync.test.ts`）。
 *
 * 契约（Task-3 Ruling #2）：上报的 `status` 必须是归一化小写值
 * `todo` / `doing` / `done`（以及反馈车道的 `cancelled`），而不是选项 id。
 * 服务端提醒调度与反馈定位都按这些字面量判断，发选项 id 等于让提醒永远发不出去
 * 或对已完成的行继续唠叨。
 */
import { WORKBENCH_DB_COLUMNS } from '../editor/database-columns'
import { timestampToDateOnly } from '../editor/database-dates'
import { columnsFromModel, optionsOf } from '../editor/database-csv'
import type { TodoMirrorRow } from '@/api/workbench-todo'

/**
 * 状态选项 id → 归一化小写状态。
 *
 * 只映射内置三档（seed 里的稳定 id）；用户自建的选项按选项**文案**小写透传，
 * 这样至少不会把未知 id 当成状态语义。空值返回空串（服务端按「未知」处理，
 * 提醒调度不会把它当成 done）。
 */
const STATUS_BY_OPTION_ID: Record<string, string> = {
  'wb-opt-todo': 'todo',
  'wb-opt-doing': 'doing',
  'wb-opt-done': 'done',
}

/** 没有截止日时不上报提醒时间：服务端 `remind_at` 是时间类型，空串解析失败。 */
const DEFAULT_REMIND_HOUR = 9

/**
 * 状态选项 id → 归一化状态（纯函数）。
 *
 * @param optionId 状态列的原始单元格值（选项 id）
 * @param optionLabel 该选项的文案；未传时未知 id 原样小写透传
 */
export function normalizeStatus(optionId: unknown, optionLabel?: string): string {
  if (typeof optionId !== 'string') return ''
  const id = optionId.trim()
  if (!id) return ''
  const mapped = STATUS_BY_OPTION_ID[id]
  if (mapped) return mapped
  // 未知选项：优先用文案（用户可能自建「已交」这类选项），否则退回 id 本身。
  const fallback = (optionLabel ?? id).trim()
  return fallback.toLowerCase()
}

/**
 * 日期单元格（毫秒时间戳或已格式化的 `YYYY-MM-DD`）→ `YYYY-MM-DD`。
 *
 * 非法/空值返回空串。刻意不用 `toISOString`：东八区晚上会退到前一天
 * （见 database-dates.ts 的铁律）。
 */
export function dueDateOf(value: unknown): string {
  if (typeof value === 'string') {
    const trimmed = value.trim()
    if (!trimmed) return ''
    if (/^\d{4}-\d{2}-\d{2}$/.test(trimmed)) return trimmed
    // 字符串里存着时间戳的极端情况：按数字再走一次。
    const stamp = Number(trimmed)
    return Number.isFinite(stamp) && stamp > 0 ? timestampToDateOnly(stamp) : ''
  }
  // 0 是 1970-01-01，对截止日没有意义；日期列未填时上游读到的是 undefined，
  // 但历史数据里可能存过 0，这里一并当空处理。
  if (typeof value !== 'number' || !Number.isFinite(value) || value <= 0) return ''
  return timestampToDateOnly(value)
}

/**
 * 截止日 → 默认提醒时间：当天 09:00 本地时间，RFC3339（带时区偏移）。
 *
 * 返回空串表示「不设提醒」（没有合法截止日）。服务端把 `remind_at` 的零值
 * 视作「不参与提醒」，因此这里宁可不传也不传一个错误的时间。
 */
export function remindAtOf(dueDate: string): string {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(dueDate)) return ''
  const [year, month, day] = dueDate.split('-').map(Number)
  const at = new Date(year, month - 1, day, DEFAULT_REMIND_HOUR, 0, 0, 0)
  if (Number.isNaN(at.getTime())) return ''
  // 手写偏移而不是 toISOString：后端按 RFC3339 解析，带本地偏移能保留「本地 9 点」语义。
  const pad = (value: number) => String(Math.abs(value)).padStart(2, '0')
  const offset = -at.getTimezoneOffset()
  const sign = offset >= 0 ? '+' : '-'
  return (
    `${at.getFullYear()}-${pad(at.getMonth() + 1)}-${pad(at.getDate())}` +
    `T${pad(at.getHours())}:${pad(at.getMinutes())}:00` +
    `${sign}${pad(Math.floor(Math.abs(offset) / 60))}:${pad(Math.abs(offset) % 60)}`
  )
}

/** 从 dataSource 读出的原始行（纯字段，便于先算后发）。 */
export interface MirrorSource {
  rowId: string
  title: string
  statusId: string
  statusLabel: string
  priorityLabel: string
  dueDate: string
}

/** 单元格 → 纯文本（富文本是 Y.Text，直接 String 会得到 "[object Object]"）。 */
function cellText(dataSource: any, rowId: string, columnId: string): string {
  const raw = dataSource.cellValueGet(rowId, columnId)
  if (raw == null) return ''
  return typeof raw?.toString === 'function' ? String(raw.toString()).trim() : String(raw).trim()
}

/**
 * 读出 To-do 数据库当前的全部行（不受视图筛选影响：提醒要覆盖整张表）。
 *
 * 只读 dataSource，不写任何状态；行顺序沿用 `rows$`。
 */
export function readMirrorSources(model: any, dataSource: any): MirrorSource[] {
  const columns = columnsFromModel(model, dataSource)
  const byId = new Map(columns.map((column) => [column.id, column]))
  const titleColumn = byId.get(WORKBENCH_DB_COLUMNS.title)
  const statusColumn = byId.get(WORKBENCH_DB_COLUMNS.status)
  const priorityColumn = byId.get(WORKBENCH_DB_COLUMNS.priority)
  const statusOptions = statusColumn ? optionsOf(statusColumn) : []
  const priorityOptions = priorityColumn ? optionsOf(priorityColumn) : []
  const rowIds: string[] = (dataSource.rows$.value as string[]) ?? []

  return rowIds.map((rowId) => {
    const statusId = statusColumn ? String(dataSource.cellValueGet(rowId, statusColumn.id) ?? '') : ''
    const priorityId = priorityColumn
      ? String(dataSource.cellValueGet(rowId, priorityColumn.id) ?? '')
      : ''
    return {
      rowId,
      title: titleColumn ? cellText(dataSource, rowId, titleColumn.id) : '',
      statusId,
      // 文案用于未知选项的兜底归一化（用户自建的选项没有稳定 id）。
      statusLabel: statusOptions.find((option) => option.id === statusId)?.value ?? '',
      priorityLabel: priorityOptions.find((option) => option.id === priorityId)?.value ?? '',
      dueDate: dueDateOf(dataSource.cellValueGet(rowId, WORKBENCH_DB_COLUMNS.date)),
    }
  })
}

/**
 * 镜像源 → 上报行（纯函数）。
 *
 * 空标题的行跳过：提醒推一条没有内容的通知没有意义，也会污染反馈车道的定位池。
 */
export function buildMirrorRows(sources: MirrorSource[]): TodoMirrorRow[] {
  const rows: TodoMirrorRow[] = []
  for (const source of sources) {
    const title = source.title.trim()
    if (!title) continue
    const remindAt = remindAtOf(source.dueDate)
    rows.push({
      row_id: source.rowId,
      title,
      status: normalizeStatus(source.statusId, source.statusLabel),
      priority: source.priorityLabel,
      due_date: source.dueDate,
      ...(remindAt ? { remind_at: remindAt } : {}),
    })
  }
  return rows
}

/** 上报依赖：`sync` 由调用方注入（默认发 HTTP，单测里换成假实现）。 */
export interface ReminderSyncDeps {
  sync: (itemID: string, rows: TodoMirrorRow[]) => Promise<{ synced: number }>
}

export interface ReminderSyncOutcome {
  rows: number
  synced: number
  error?: string
}

/**
 * 读取当前 To-do 表并一次性上报镜像。
 *
 * 失败不抛错：这是用户主动点的按钮，调用方需要拿到「成功/失败」来提示，
 * 而不是让异常冒到 Vue 事件处理器里变成未捕获错误。
 */
export async function syncToReminders(
  options: { itemID: string; model: any; dataSource: any } & ReminderSyncDeps,
): Promise<ReminderSyncOutcome> {
  if (!options.itemID) return { rows: 0, synced: 0, error: 'item_id is required' }
  const rows = buildMirrorRows(readMirrorSources(options.model, options.dataSource))
  if (!rows.length) return { rows: 0, synced: 0 }
  try {
    const result = await options.sync(options.itemID, rows)
    return { rows: rows.length, synced: result?.synced ?? rows.length }
  } catch (error) {
    return { rows: rows.length, synced: 0, error: String(error) }
  }
}
