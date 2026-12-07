/**
 * 待办补丁的纯逻辑部分（Task 9）。
 *
 * 单独成文件而不是放在 `candidates-panel.ts` 里：那边静态引入了
 * `../editor/database-ai`，而它依赖 `@blocksuite/store`，`tsx --test` 加载不起来。
 * 这里只有「解析 + 覆盖策略」两个常量函数，可被单测直接引用。
 */

/** 两条车道的覆盖策略（稳定契约，Task-7 评审结论）。 */
export const TODO_LANE_OVERWRITE = {
  /**
   * 候选车道：`add_row`。新建行没有可覆盖的旧值，传 true 反而会让模型顺带的
   * set_cell 悄悄改掉用户已填的单元格。
   */
  candidates: false,
  /**
   * 变更车道：反馈车道的 `set_cell` 改的是状态 / 截止日这类**本来就非空**的
   * 单元格。`applyDatabasePatch` 对 `overwrite && !allowOverwrite` 的 op 直接
   * `continue`（database-ai.ts 的 set_cell 分支），因此这里必须为 true，
   * 否则每次「应用更新」都会静默无操作。
   */
  updates: true,
} as const

/** 补丁里的 op 列表；只做形状判断，具体字段校验交给 `resolvePatch`。 */
export interface RawPatchLike {
  ops: unknown[]
}

/**
 * 把服务端下发的 `patch_json` 收敛成 `{ ops }`。
 *
 * 两种形态都要支持：Postgres 的 jsonb 列驱动给的是对象，SQLite 的 TEXT 列给的是
 * JSON 文本。解析不出来返回 null，由调用方计入「跳过」而不是抛错。
 */
export function parsePatchJSON(raw: unknown): RawPatchLike | null {
  if (raw == null) return null
  const value = typeof raw === 'string' ? safeJSON(raw) : raw
  if (!value || typeof value !== 'object') return null
  const ops = (value as { ops?: unknown }).ops
  if (!Array.isArray(ops) || ops.length === 0) return null
  return value as RawPatchLike
}

function safeJSON(text: string): unknown {
  const trimmed = text.trim()
  if (!trimmed) return null
  try {
    return JSON.parse(trimmed)
  } catch {
    return null
  }
}
