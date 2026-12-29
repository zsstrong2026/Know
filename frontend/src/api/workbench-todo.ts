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
 * `patch_json` 是服务端生成时落库的整包补丁，列表接口现在随候选一并下发，
 * 前端确认后即可 applyDatabasePatch 落库。字段保持可选：旧部署或缺少补丁时
 * 应用车道计入「无法应用」而不报错。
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

// 推送审计（GET /workbench/todo/pushes?days=7）。P0 方案落地后由后端提供；
// 未提供时该端点 404，调用方应降级为空列表（记录页显示空态）。
export interface PushLogEntry {
  id: string
  kind: string
  outcome: string
  text: string
  source_type: string
  source_id: string
  /** 展示用的 HH:mm，前端格式化 */
  time: string
  created_at: string
}

export async function listPushes(days = 7): Promise<{ items: PushLogEntry[] }> {
  // 接口返回 { success, data: { items } }，需先取 data 再取 items（直接取 res.items 永远为空）
  const res = await get<{ success: boolean; data: { items: PushLogEntry[] } }>(
    `${BASE}/pushes?days=${days}`,
  )
  return { items: res?.data?.items ?? [] }
}

/** 本人全部提醒镜像（不限状态，最新优先），记录页用。 */
export function listMirrors(): Promise<{ items: TodoMirrorView[] }> {
  return get<{ success: boolean; data: { items: TodoMirrorView[] } }>(`${BASE}/mirror`).then(
    (r) => r.data,
  )
}

/** 本人跨表全部变更（最新优先），记录页用。 */
export function listAllUpdates(): Promise<{ items: TodoUpdate[] }> {
  return get<{ success: boolean; data: { items: TodoUpdate[] } }>(`${BASE}/updates/all`).then(
    (r) => r.data,
  )
}

/** 提醒镜像的展示视图。 */
export interface TodoMirrorView {
  id: string
  item_id: string
  row_id: string
  title: string
  status: string
  priority: string
  due_date: string
  remind_at: string
  reminders_sent: number
  synced_at: string
}

/** 本人发起的 SOP 运行摘要，记录页「运行」分类用。 */
export interface SopRunBrief {
  id: string
  status: string
  item_id: string
  /** 关联事项编号（如 SEC-003，后端尽力补齐） */
  item_no?: string
  /** 关联事项标题（后端尽力补齐，取不到时为空） */
  item_title?: string
  template_id?: string
  /** SOP 模板名（后端按 template_id 补齐） */
  template_name?: string
  /** 触发来源：manual / schedule / webhook 等 */
  trigger_kind?: string
  created_at: string
}

export function listMyRuns(): Promise<{ items: SopRunBrief[] }> {
  return get<{ success: boolean; data: { items: SopRunBrief[] } }>(`${BASE}/runs`).then(
    (r) => r.data,
  )
}
