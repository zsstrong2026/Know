/**
 * 服务端补丁 → 本地可执行的形状（Task 9 / Task-7 验收条件 (a)）。
 *
 * 两处必须在前端翻译，否则补丁会被静默拒绝或写出脏数据：
 *
 * 1. **行内单元格的 key 是列 id**。识别车道写的是 `{op:"add_row", cells:{"wb-col-origin":"wb-src-ai"}}`
 *    （见后端 todo_identify.go），而 `resolvePatch` 的 add_row 只按**列名**查列
 *    （set_cell 才支持 column_id）。列名是本地化的（「来源」/「Source」），id 永远对不上，
 *    于是整包被判 `column-not-found`。这里把 key 换成当前表的列名。
 *
 * 2. **状态值是归一化小写 `done`/`doing`/`todo`/`cancelled`**，而状态列是
 *    select，写入层 `ensureOption` 只按**选项文案**匹配，直接写 "done" 会新建一个
 *    名为 "done" 的选项（看板多出一列，Task-7 记录的已知偏差）。这里按选项 id 反查
 *    真实文案，`cancelled` 归到「已完成」档（该行不再参与提醒；取消语义由镜像状态承载）。
 *
 * 3. **其它下拉列同理**：服务端补丁写的是选项 id（如 `wb-src-ai`），必须按 id 反查
 *    文案，否则会新建一个名为 "wb-src-ai" 的脏选项。
 *
 * 纯函数、不依赖 BlockSuite，可在 `tsx --test` 里直接跑（见 patch-normalize.test.ts）。
 */
import { normalizeStatus } from './reminder-sync'
import { WORKBENCH_DB_COLUMNS } from '../editor/database-columns'

/** 归一化需要的列快照（`CsvColumnLike` 的最小子集）。 */
export interface NormalizeColumn {
  id: string
  name: string
  type: string
  options?: Array<{ id: string; value: string }>
}

/** 补丁 op 的宽松形状：只认本模块要改的字段，其余原样透传。 */
interface LooseOp {
  op?: string
  title?: string
  cells?: Record<string, string>
  row_id?: string
  column?: string
  column_id?: string
  value?: string
  [key: string]: unknown
}

/**
 * 归一化后的补丁；结构与输入一致，只改 `cells` 的 key 与状态值。
 *
 * 返回新对象，不修改入参（缓存里的补丁可能被重复应用）。
 */
export function normalizeTodoPatch<T extends { ops: unknown[] }>(patch: T, columns: NormalizeColumn[]): T {
  const byId = new Map(columns.map((column) => [column.id, column]))
  const byName = new Map(columns.map((column) => [column.name.trim().toLowerCase(), column]))
  const statusColumn = byId.get(WORKBENCH_DB_COLUMNS.status)

  /** 归一化状态 → 选项文案；找不到对应档位时返回 null（保持原值）。 */
  const statusLabel = (value: string): string | null => {
    if (!statusColumn) return null
    const target = normalizeStatus(value, value)
    if (!target) return null
    // cancelled 没有内置选项：落到「已完成」，让该行退出提醒与看板的进行中列。
    const wanted = target === 'cancelled' ? 'done' : target
    const options = statusColumn.options ?? []
    const matched = options.find(
      (option) => normalizeStatus(option.id, option.value) === wanted,
    )
    if (matched) return matched.value
    // 状态已收敛为两态（进行中 / 已完成）：后端遗留的 doing / todo 都落到内置待办档。
    if (wanted === 'doing' || wanted === 'todo') {
      const pending = options.find((option) => option.id === 'wb-opt-todo')
      return pending ? pending.value : null
    }
    return null
  }

  const ops = patch.ops.map((raw) => {
    const op = raw as LooseOp
    if (!op || typeof op !== 'object') return raw

    if (op.op === 'add_row' && op.cells) {
      const cells: Record<string, string> = {}
      for (const [key, value] of Object.entries(op.cells)) {
        const column =
          byId.get(key) ?? byName.get(key.trim().toLowerCase())
        if (!column) {
          // 认不出的 key 原样保留，交给 resolvePatch 报错（不吞掉问题）。
          cells[key] = value
          continue
        }
        if (column.id === WORKBENCH_DB_COLUMNS.status) {
          cells[column.name] = statusLabel(value) ?? value
          continue
        }
        // 其它下拉列（来源/负责人等）：服务端写的是选项 id，写入层只按选项文案匹配，
        // 直接把 id 塞进去会新建一个名为 "wb-src-ai" 的脏选项。这里按 id 反查文案。
        if (column.type === 'select' || column.type === 'multi-select') {
          const matched = (column.options ?? []).find((option) => option.id === value)
          cells[column.name] = matched ? matched.value : value
          continue
        }
        cells[column.name] = value
      }
      return { ...op, cells }
    }

    if (op.op === 'set_cell') {
      const column =
        byId.get(String(op.column_id ?? '')) ??
        byId.get(String(op.column ?? '')) ??
        byName.get(String(op.column ?? '').trim().toLowerCase())
      if (!column) return raw
      if (column.id === WORKBENCH_DB_COLUMNS.status) {
        const value = String(op.value ?? '')
        const mapped = statusLabel(value)
        if (mapped) {
          // 用列名引用（同时丢掉 column_id）：resolvePatch 按名优先，避免两处引用打架。
          const { column_id: _ignored, ...rest } = op
          return { ...rest, column: column.name, value: mapped }
        }
      }
      return raw
    }

    return raw
  })

  return { ...patch, ops } as T
}
