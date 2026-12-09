/**
 * 待办候选 / 待应用变更的前端应用车道（Task 9）。
 *
 * 与后端的分工（「排队 + 前端应用」）：
 *   - 服务端只把补丁落库（候选是 add_row，变更是 set_cell），从不写 Y.Doc；
 *   - 前端在用户点「待确认 N 条」「应用 M 条更新」时，把补丁交给
 *     `applyDatabasePatch` 一次性写进当前打开的 To-do 数据库，成功后回调标记接口。
 *
 * 两条车道的**覆盖策略不同**，这是 Task-7 评审的硬结论：
 *   - 候选（add_row）：`allowOverwrite:false` —— 新建行没有可覆盖的旧值，
 *     传 true 反而会让模型顺带的 set_cell 改动悄悄改掉用户已有行；
 *   - 变更（set_cell）：`allowOverwrite:true` —— 反馈车道改的是「状态/截止日」
 *     这类本来就非空的单元格，不传 true 会被 `database-ai.ts` 第 161 行整条跳过，
 *     表现为「点了应用什么也没发生」。
 *
 * 本文件只依赖注入进来的 dataSource / model，不自己 new 数据源（§10.7.1：
 * 不能出现第二份数据库状态）。
 */
import { applyDatabasePatch } from '../editor/database-ai'
import type { DatabasePatchOutcome } from '../editor/database-ai'
import { buildDatabaseContext } from '../editor/database-ai'
import { columnsFromModel, optionsOf } from '../editor/database-csv'
import { resolvePatch } from '../ai/database-patch'
import type { AIPatch, ResolvedPatch } from '../ai/database-patch'
import { TODO_LANE_OVERWRITE, parsePatchJSON } from './patch-json'
import { normalizeTodoPatch } from './patch-normalize'
import type { NormalizeColumn } from './patch-normalize'
import type { TodoCandidate, TodoUpdate } from '@/api/workbench-todo'

/** 应用一条补丁的结果；`skipped` 表示补丁本身不可用（不是错误）。 */
export interface PatchApplyResult {
  ok: boolean
  /** 成功写入的行 / 单元格数 */
  outcome?: DatabasePatchOutcome
  /** 不可应用的原因（补丁缺失、解析出错、行 id 不在本表…） */
  reason?: string
}

/**
 * 列快照（id / 本地化列名 / 类型 / 选项），供补丁归一化反查。
 *
 * 与 `columnsFromModel` 同一份来源；选项必须带上，状态值要靠「id → 文案」翻译。
 */
function normalizeColumns(model: any, dataSource: any): NormalizeColumn[] {
  return columnsFromModel(model, dataSource).map((column) => ({
    id: column.id,
    name: column.name,
    type: column.type,
    options: optionsOf(column),
  }))
}

/**
 * 解析 + 写入一条补丁。
 *
 * 先 `resolvePatch` 做第二道校验（列/行必须存在），再交给 `applyDatabasePatch`
 * 落盘；解析出错时整包不写，避免「写了一半才发现某条 op 引用不到列」。
 */
export function applyTodoPatch(options: {
  store: any
  dataSource: any
  model: any
  rawPatch: unknown
  allowOverwrite: boolean
}): PatchApplyResult {
  const parsed = parsePatchJSON(options.rawPatch)
  if (!parsed) return { ok: false, reason: 'patch-missing' }
  // 服务端补丁的 cells 以列 id 为 key、状态写归一化小写：先翻成本地可执行形状
  // （列名 key + 选项文案），否则 resolvePatch 会判 column-not-found（见 patch-normalize.ts）。
  const patch = normalizeTodoPatch(parsed, normalizeColumns(options.model, options.dataSource))

  const context = buildDatabaseContext(options.model, options.dataSource)
  const resolved: ResolvedPatch = resolvePatch(patch as unknown as AIPatch, context)
  // 解析错误整包拒绝：服务端已校验过一次，这里再拦一次防止老数据/脏数据写坏表。
  if (resolved.errors.length > 0 || resolved.ops.length === 0) {
    return { ok: false, reason: resolved.errors[0] ?? 'patch-empty' }
  }

  try {
    const outcome = applyDatabasePatch({
      store: options.store,
      dataSource: options.dataSource,
      model: options.model,
      patch: resolved,
      allowOverwrite: options.allowOverwrite,
    })
    return { ok: true, outcome }
  } catch (error) {
    return { ok: false, reason: String(error) }
  }
}

/** 车道依赖：网络调用与编辑器上下文都由调用方注入（单测可换假实现）。 */
export interface TodoLaneDeps {
  store: any
  dataSource: any
  model: any
  /** 目标的 To-do 数据库条目 id（变更车道的归属校验必需参数） */
  itemID: string
  /** 拉候选（默认 `listCandidates`） */
  fetchCandidates: () => Promise<{ items: TodoCandidate[] }>
  /** 拉变更（默认 `listUpdates`） */
  fetchUpdates: (itemID: string) => Promise<{ items: TodoUpdate[] }>
  /** 标记候选已取走（默认 `consumeCandidate`） */
  consume: (id: string) => Promise<unknown>
  /** 标记变更已应用（默认 `markUpdateApplied(id, itemID)`） */
  markApplied: (id: string, itemID: string) => Promise<unknown>
}

export interface CandidateLaneOutcome {
  /** 候选总数 */
  total: number
  /** 成功应用并标记的条数 */
  applied: number
  /** 补丁缺失/解析失败被跳过的条数（不消耗候选，下次还会出现） */
  skipped: number
  /** 应用或标记接口失败的原因（只保留第一条，便于日志） */
  error?: string
}

/**
 * 应用全部候选行。
 *
 * 顺序很重要：**先 apply 成功、再 consume**。反过来的话，网络抖动会让候选
 * 已消费但行没写进去，用户永远看不到那条待办。
 */
export async function applyTodoCandidates(
  deps: TodoLaneDeps,
  /** 只写入这些候选；不传表示应用队列里的全部候选 */
  onlyIds?: ReadonlySet<string>,
): Promise<CandidateLaneOutcome> {
  let items: TodoCandidate[] = []
  try {
    items = (await deps.fetchCandidates()).items ?? []
  } catch (error) {
    return { total: 0, applied: 0, skipped: 0, error: String(error) }
  }
  // 预览弹窗里未勾选的候选本次不入表：保留 pending，用户下次仍可确认。
  if (onlyIds) items = items.filter((candidate) => onlyIds.has(candidate.id))

  let applied = 0
  let skipped = 0
  let firstError: string | undefined
  for (const candidate of items) {
    const result = applyTodoPatch({
      store: deps.store,
      dataSource: deps.dataSource,
      model: deps.model,
      rawPatch: candidate.patch_json,
      // 候选是 add_row：不覆盖任何已有单元格（Task-7 结论）。
      allowOverwrite: TODO_LANE_OVERWRITE.candidates,
    })
    if (!result.ok) {
      skipped += 1
      firstError ??= result.reason
      continue
    }
    try {
      await deps.consume(candidate.id)
      applied += 1
    } catch (error) {
      // 行已写进 Y.Doc 但标记失败：下次仍会出现，重复应用会得到一条重复行。
      // 这是可接受的降级（用户可手动删），记录原因供排查即可。
      firstError ??= String(error)
    }
  }
  return { total: items.length, applied, skipped, error: firstError }
}

export interface UpdateLaneOutcome {
  total: number
  applied: number
  skipped: number
  error?: string
}

/**
 * 应用全部待应用变更。
 *
 * **必须 `allowOverwrite:true`**（Task-7 Q1）：反馈车道改的是状态/截止日，
 * 目标单元格本来就非空，不覆盖的话整条变更会被静默跳过。
 */
export async function applyTodoUpdates(deps: TodoLaneDeps): Promise<UpdateLaneOutcome> {
  if (!deps.itemID) return { total: 0, applied: 0, skipped: 0, error: 'item_id is required' }
  let items: TodoUpdate[] = []
  try {
    items = (await deps.fetchUpdates(deps.itemID)).items ?? []
  } catch (error) {
    return { total: 0, applied: 0, skipped: 0, error: String(error) }
  }

  let applied = 0
  let skipped = 0
  let firstError: string | undefined
  for (const update of items) {
    const result = applyTodoPatch({
      store: deps.store,
      dataSource: deps.dataSource,
      model: deps.model,
      rawPatch: update.patch_json,
      // 状态/截止日原本非空：必须允许覆盖（Task-7 Q1）。
      allowOverwrite: TODO_LANE_OVERWRITE.updates,
    })
    if (!result.ok) {
      skipped += 1
      firstError ??= result.reason
      continue
    }
    try {
      await deps.markApplied(update.id, deps.itemID)
      applied += 1
    } catch (error) {
      firstError ??= String(error)
    }
  }
  return { total: items.length, applied, skipped, error: firstError }
}
