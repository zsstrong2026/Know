/**
 * IM 待办（子项目 B / Task 9）HTTP 客户端。
 *
 * 六个端点与 Task 8 的 handler 一一对应（`internal/handler/workbench_todo.go`）：
 *   - `GET  /workbench/todo/candidates`                     本人待确认候选（仅 pending）
 *   - `POST /workbench/todo/candidates/:id/consume`         应用成功后标记已取走
 *   - `POST /workbench/todo/candidates/:id/dismiss`         用户忽略
 *   - `POST /workbench/todo/mirror`                         上报「同步到提醒」的行镜像
 *   - `GET  /workbench/todo/updates?item_id=`               本人某张表待应用的变更
 *   - `POST /workbench/todo/updates/:id/applied?item_id=`   应用成功后标记
 *
 * 与工作台其它接口同一约束：owner 由服务端从 JWT 取，这里绝不传；路径统一从
 * 本文件出，组件里不要手写 URL。`markUpdateApplied` 的 `item_id` 是**必需**的
 * （服务层靠它列出本人 pending 集合做归属校验，缺失直接 400）。
 */
import { get, post } from '@/utils/request'

const BASE = '/api/v1/workbench/todo'
const enc = encodeURIComponent

/**
 * 待确认的待办候选。
 *
 * `patch_json` 是服务端生成时落库的整包补丁。Task 8 的列表 DTO 目前**不下发**
 * 该字段（只给标题/置信度，避免泄漏原文），因此这里的 `patch_json` 是可选的：
 * 拿不到补丁时应用车道只能计入「无法应用」而不报错，等后端补一个按 id 取详情
 * 的端点即可无缝启用（见 candidates-panel 的注释）。
 */
export interface TodoCandidate {
  id: string
  item_id: string
  title: string
  confidence: number
  created_at: string
  patch_json?: unknown
}

/** 一条待应用的变更（反馈车道生成的 set_cell 补丁）。 */
export interface TodoUpdate {
  id: string
  item_id: string
  row_id: string
  /** 整包补丁（jsonb 原样下发，对象或 JSON 字符串都可能） */
  patch_json: unknown
  status: string
  created_at: string
  applied_at?: string | null
}

/**
 * 「同步到提醒」上报的一行。
 *
 * `remind_at` 是 RFC3339 字符串；没有截止日的行**不传**该键（后端是 time.Time，
 * 空串会解析失败）。
 */
export interface TodoMirrorRow {
  row_id: string
  title: string
  status: string
  priority: string
  due_date: string
  remind_at?: string
}

/** 本人待确认候选（新→旧，服务端上限 100 条）。 */
export function listCandidates(): Promise<{ items: TodoCandidate[] }> {
  return get<{ success: boolean; data: { items: TodoCandidate[] } }>(`${BASE}/candidates`).then(
    (r) => r.data,
  )
}

/** 标记候选已取走：调用方必须在补丁**应用成功之后**才发。 */
export function consumeCandidate(id: string): Promise<{ id: string; status: string }> {
  return post<{ success: boolean; data: { id: string; status: string } }>(
    `${BASE}/candidates/${enc(id)}/consume`,
    {},
  ).then((r) => r.data)
}

/** 标记候选被忽略（不应用补丁）。 */
export function dismissCandidate(id: string): Promise<{ id: string; status: string }> {
  return post<{ success: boolean; data: { id: string; status: string } }>(
    `${BASE}/candidates/${enc(id)}/dismiss`,
    {},
  ).then((r) => r.data)
}

/** 上报某张待办表的提醒镜像（按 tenant+owner+item+row 幂等 Upsert）。 */
export function syncMirror(
  itemID: string,
  rows: TodoMirrorRow[],
): Promise<{ synced: number }> {
  return post<{ success: boolean; data: { synced: number } }>(`${BASE}/mirror`, {
    item_id: itemID,
    rows,
  }).then((r) => r.data)
}

/** 本人某张待办表待应用的变更（新→旧）。 */
export function listUpdates(itemID: string): Promise<{ items: TodoUpdate[] }> {
  return get<{ success: boolean; data: { items: TodoUpdate[] } }>(
    `${BASE}/updates?item_id=${enc(itemID)}`,
  ).then((r) => r.data)
}

/** 标记变更已应用；`itemID` 必填（缺失后端 400）。 */
export function markUpdateApplied(
  id: string,
  itemID: string,
): Promise<{ id: string; status: string }> {
  return post<{ success: boolean; data: { id: string; status: string } }>(
    `${BASE}/updates/${enc(id)}/applied?item_id=${enc(itemID)}`,
    {},
  ).then((r) => r.data)
}
