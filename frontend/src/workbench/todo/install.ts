/**
 * To-do 助手入口（Task 9）：把三条车道收成一个对象，供 To-do 视图宿主挂按钮。
 *
 * 为什么是「安装函数 + 待挂载说明」而不是直接改 Vue：
 *   - 三条车道的逻辑都在本目录的纯模块里（候选/变更/同步），它们只依赖
 *     `{store, dataSource, model, itemID}`，不依赖组件树；
 *   - 宿主（`WorkbenchItemView.vue` + `DatabaseToolbar.vue`）当前的挂载点只为
 *     数据库条目服务，且工具条布局紧凑。硬塞三个按钮属于 UI 决策，
 *     本任务先交付可类型检查、可单测的入口，挂载点写清楚留给后续。
 *
 * 用法（宿主里）：
 * ```ts
 * const helper = installTodoAssistant({
 *   itemID, store: handle.store, dataSource, model,
 * })
 * const counts = await helper.refresh()      // { candidates: N, updates: M }
 * await helper.applyCandidates()             // 写行 + consume
 * await helper.applyUpdates()                // 写状态/截止日 + applied
 * await helper.syncToReminders()             // 上报镜像
 * ```
 */
import {
  consumeCandidate,
  dismissCandidate,
  listCandidates,
  listUpdates,
  markUpdateApplied,
  syncMirror,
} from '@/api/workbench-todo'
import type { TodoCandidate, TodoMirrorRow, TodoUpdate } from '@/api/workbench-todo'
import { applyTodoCandidates, applyTodoUpdates } from './candidates-panel'
import type { CandidateLaneOutcome, UpdateLaneOutcome } from './candidates-panel'
import { syncToReminders } from './reminder-sync'
import type { ReminderSyncOutcome } from './reminder-sync'

/** 安装输入：编辑器上下文 + 目标 To-do 数据库条目 id。 */
export interface TodoAssistantOptions {
  /** 当前打开的 To-do 数据库条目 id（候选没有 item_id，变更按其校验归属） */
  itemID: string
  store: any
  dataSource: any
  model: any
}

/** 计数：宿主用它渲染「待确认 N 条」「应用 M 条更新」。 */
export interface TodoAssistantCounts {
  candidates: number
  updates: number
}

/** 安装返回的操作面。 */
export interface TodoAssistant {
  /** 刷新两侧计数（只读，不写 Y.Doc）。失败时返回 0 并把原因写进 error。 */
  refresh(): Promise<TodoAssistantCounts & { error?: string }>
  /** 应用候选：传 ids 时只写入选中的候选，不传则应用全部；apply → consume。 */
  applyCandidates(ids?: string[]): Promise<CandidateLaneOutcome>
  /** 应用全部待应用变更：apply(allowOverwrite) → applied，返回统计。 */
  applyUpdates(): Promise<UpdateLaneOutcome>
  /** 把当前表上报为提醒镜像，返回统计。 */
  syncToReminders(): Promise<ReminderSyncOutcome>
  /** 忽略一条候选（不应用补丁）。 */
  dismissCandidate(id: string): Promise<void>
  /** 批量忽略候选（全部不入表），只刷新一次队列。 */
  dismissCandidates(ids: string[]): Promise<void>
  /** 最近一次 refresh 拿到的候选/变更原件（宿主展示标题用）。 */
  pending(): { candidates: TodoCandidate[]; updates: TodoUpdate[] }
}

/**
 * 安装 To-do 助手。
 *
 * 不订阅 dataSource 信号：候选/变更都是「用户点按钮」时才拉取的远程数据，
 * 与本地行变化无关，订阅只会带来无谓的请求。
 */
export function installTodoAssistant(options: TodoAssistantOptions): TodoAssistant {
  const deps = {
    store: options.store,
    dataSource: options.dataSource,
    model: options.model,
    itemID: options.itemID,
    fetchCandidates: listCandidates,
    fetchUpdates: listUpdates,
    consume: consumeCandidate,
    markApplied: markUpdateApplied,
  }

  let cached: { candidates: TodoCandidate[]; updates: TodoUpdate[] } = {
    candidates: [],
    updates: [],
  }

  // 用具名函数而不是在对象字面量里用 this：宿主可能把方法解构出来传参，
  // this 绑定会丢。
  const refresh = async (): Promise<TodoAssistantCounts & { error?: string }> => {
    // 两侧并行：互不依赖，串行只会让首屏多等一个 RTT。
    const [candidates, updates] = await Promise.allSettled([
      listCandidates(),
      options.itemID ? listUpdates(options.itemID) : Promise.resolve({ items: [] as TodoUpdate[] }),
    ])
    const candidateItems = candidates.status === 'fulfilled' ? (candidates.value.items ?? []) : []
    const updateItems = updates.status === 'fulfilled' ? (updates.value.items ?? []) : []
    cached = { candidates: candidateItems, updates: updateItems }
    const failure =
      candidates.status === 'rejected'
        ? String(candidates.reason)
        : updates.status === 'rejected'
          ? String(updates.reason)
          : undefined
    return {
      candidates: candidateItems.length,
      updates: updateItems.length,
      ...(failure ? { error: failure } : {}),
    }
  }

  const refreshQuietly = () => refresh().then(() => undefined, () => undefined)

  return {
    refresh,

    async applyCandidates(ids?: string[]) {
      const outcome = await applyTodoCandidates(deps, ids ? new Set(ids) : undefined)
      // 应用成功后刷新缓存，避免宿主继续展示已消费的候选。
      await refreshQuietly()
      return outcome
    },

    async applyUpdates() {
      const outcome = await applyTodoUpdates(deps)
      await refreshQuietly()
      return outcome
    },

    syncToReminders() {
      return syncToReminders({
        itemID: options.itemID,
        model: options.model,
        dataSource: options.dataSource,
        sync: (itemID: string, rows: TodoMirrorRow[]) => syncMirror(itemID, rows),
      })
    },

    async dismissCandidate(id: string) {
      await dismissCandidate(id)
      await refreshQuietly()
    },

    async dismissCandidates(ids: string[]) {
      // 串行调用：dismiss 是幂等的单条接口，并发没有收益且更难定位失败项。
      for (const id of ids) await dismissCandidate(id)
      await refreshQuietly()
    },

    pending() {
      return { ...cached }
    },
  }
}
