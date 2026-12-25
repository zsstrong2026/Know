/**
 * 工作台 API 客户端。
 *
 * 约束（§9.3）：
 *   - 组件里禁止手写 URL，一律从这里导入；
 *   - owner 从不作为参数传递，由后端从 JWT 上下文取；
 *   - 统一在后端响应 `{ success, data }` 上解包，调用方直接拿业务对象；
 *   - 错误码统一用 workbenchErrorCode() 读取，不要在别处再抄一份判断。
 */
import { get, getDown, patch, post, postUpload, put, del } from '@/utils/request'
import { downloadTimeoutMs, uploadTimeoutMs } from '@/utils/requestTimeouts'
import { WORKBENCH_ERROR, workbenchConflictVersion, workbenchErrorCode } from '@/workbench/error-code'
import {
  meetingAudioUrl,
  meetingRecordingPath,
  meetingStatusKey,
  meetingStatusLabel,
} from './workbench.meeting'
import type {
  ArchiveSourceType,
  MeetingEchoArticle,
  MeetingRecording,
  MeetingStartMicResult,
  SaveWorkbenchContentResult,
  WorkbenchArchiveState,
  WorkbenchAsset,
  WorkbenchBootstrap,
  WorkbenchFolder,
  WorkbenchTag,
  WorkbenchBacklink,
  WorkbenchExplicitLink,
  WorkbenchHeadingRef,
  ResolveWorkbenchLinksResult,
  WorkbenchImportDocument,
  WorkbenchItem,
  WorkbenchItemContent,
  WorkbenchItemKind,
  WorkbenchItemPage,
  WorkbenchItemSort,
  WorkbenchJournalDay,
  WorkbenchJournalMonth,
  WorkbenchLeavePreview,
  WorkbenchNoticePage,
  WorkbenchReindexResult,
  WorkbenchTemplateContent,
  WorkbenchTemplateItem,
  WorkbenchTemplateSource,
  WorkbenchTemplateSummary,
  WorkbenchTemplateType,
  WorkbenchVersionSummary,
} from '@/types/workbench'

const BASE = '/api/v1/workbench'

// 工作台内的 AI 调用都是非流式整包返回（追问/方案、事项候选、补丁、关联判断），
// 模型耗时经常超过 axios 默认的 30s 而被前端先行中断，这里统一放宽。
const WORKBENCH_AI_TIMEOUT_MS = 180 * 1000

// 错误码与解析函数放在 workbench/error-code.ts（无依赖，可在 node 单测里直接加载），
// 这里再导出一次，业务侧仍然只从 @/api/workbench 导入。
export { WORKBENCH_ERROR, workbenchConflictVersion, workbenchErrorCode }

export function getWorkbenchBootstrap(): Promise<WorkbenchBootstrap> {
  return get<{ success: boolean; data: WorkbenchBootstrap }>(`${BASE}/bootstrap`).then((r) => r.data)
}

/**
 * 启用语义检索：为当前用户的工作知识库绑定 embedding 模型并重建索引（§7.8）。
 *
 * 不接受 kb_id —— 服务端固定操作调用者自己的工作库，避免变成任意库重建入口。
 * model_id 留空则用默认 Embedding 模型；没有可用模型时返回 2406。
 */
export function requestSemanticIndex(modelId = ''): Promise<WorkbenchReindexResult> {
  return post<{ success: boolean; data: WorkbenchReindexResult }>(
    `${BASE}/kb/semantic-index`,
    { model_id: modelId },
  ).then((r) => r.data)
}

export interface ListWorkbenchItemsParams {
  kind?: WorkbenchItemKind
  /**
   * 排除某类条目：「最近」用它挡掉事项（kind=database）与会议（kind=meeting）。
   *
   * 类型放宽成 string 是为了支持逗号分隔的多值（`database,meeting`）：枚举类型
   * 表达不了「枚举的逗号连接」，而这里只是拼进 query，不做本地校验，放宽的
   * 代价最小；真正的枚举校验在后端。
   */
  exclude_kind?: string
  folder_id?: string
  favorite?: boolean
  trashed?: boolean
  q?: string
  /** 按标签过滤（P4-2） */
  tag_id?: string
  /** 列表排序（B5）：updated（默认）/ created / title */
  sort?: WorkbenchItemSort
  cursor?: string
  limit?: number
}

export function listWorkbenchItems(params: ListWorkbenchItemsParams = {}): Promise<WorkbenchItemPage> {
  const query = new URLSearchParams()
  if (params.kind) query.set('kind', params.kind)
  if (params.exclude_kind) query.set('exclude_kind', params.exclude_kind)
  if (params.folder_id) query.set('folder_id', params.folder_id)
  if (params.favorite) query.set('favorite', '1')
  if (params.trashed) query.set('trashed', '1')
  if (params.q) query.set('q', params.q)
  if (params.tag_id) query.set('tag_id', params.tag_id)
  if (params.sort) query.set('sort', params.sort)
  if (params.cursor) query.set('cursor', params.cursor)
  query.set('limit', String(params.limit ?? 30))
  return get<{ success: boolean; data: WorkbenchItemPage }>(`${BASE}/items?${query.toString()}`)
    .then((r) => r.data)
}

export function createWorkbenchItem(payload: {
  kind: WorkbenchItemKind
  title: string
  folder_id?: string | null
  journal_date?: string | null
  current_mode?: 'page' | 'edgeless'
}): Promise<WorkbenchItem> {
  return post<{ success: boolean; data: WorkbenchItem }>(`${BASE}/items`, payload).then((r) => r.data)
}

export function getWorkbenchItem(id: string): Promise<WorkbenchItem> {
  return get<{ success: boolean; data: WorkbenchItem }>(`${BASE}/items/${encodeURIComponent(id)}`)
    .then((r) => r.data)
}

export function updateWorkbenchItem(
  id: string,
  payload: Partial<Pick<WorkbenchItem, 'title' | 'icon' | 'folder_id' | 'is_favorite'>> & {
    move_to_root?: boolean
    /** 三态：缺省/null=不改，''=取消钉，YYYY-MM-DD=改期（§7.4） */
    journal_date?: string
    current_mode?: 'page' | 'edgeless'
  },
): Promise<WorkbenchItem> {
  return put<{ success: boolean; data: WorkbenchItem }>(
    `${BASE}/items/${encodeURIComponent(id)}`,
    payload,
  ).then((r) => r.data)
}

/**
 * 上传列表封面缩略图（编辑器保存后截取的当前视图）。
 *
 * 直接传图片字节而不是 multipart：单张图很小，服务端会嗅探真实类型；
 * version 是截取时的 snapshot_version，服务端只接受不旧于当前封面的写入。
 */
export function saveWorkbenchThumbnail(
  id: string,
  image: Blob,
  version: number,
): Promise<{ thumbnail_version: number }> {
  return put<{ success: boolean; data: { thumbnail_version: number } }>(
    `${BASE}/items/${encodeURIComponent(id)}/thumbnail?version=${version}`,
    image,
    { headers: { 'Content-Type': image.type || 'image/jpeg' } },
  ).then((r) => r.data)
}

/** 读取列表封面；没有封面时接口返回 404，由调用方回退到骨架封面。 */
export function getWorkbenchThumbnail(id: string, version: number): Promise<Blob> {
  return getDown(
    `${BASE}/items/${encodeURIComponent(id)}/thumbnail?v=${version}`,
  )
}

export function deleteWorkbenchItem(
  id: string,
  opts: { delete_archives?: boolean; purge?: boolean } = {},
): Promise<void> {
  const query = new URLSearchParams()
  if (opts.delete_archives) query.set('delete_archives', '1')
  if (opts.purge) query.set('purge', '1')
  const suffix = query.toString()
  return del<{ success: boolean }>(
    `${BASE}/items/${encodeURIComponent(id)}${suffix ? `?${suffix}` : ''}`,
  ).then(() => undefined)
}

export function restoreWorkbenchItem(id: string): Promise<WorkbenchItem> {
  return post<{ success: boolean; data: WorkbenchItem }>(
    `${BASE}/items/${encodeURIComponent(id)}/restore`,
    {},
  ).then((r) => r.data)
}

/**
 * 一键清空回收站：永久删除当前用户回收站里的全部条目。
 *
 * 幂等：回收站为空时返回 purged=0；已归档知识不受影响。
 */
export function emptyWorkbenchTrash(): Promise<number> {
  return post<{ success: boolean; data: { purged: number } }>(`${BASE}/trash/empty`, {})
    .then((r) => r.data.purged)
}

export function getWorkbenchContent(id: string): Promise<WorkbenchItemContent> {
  return get<{ success: boolean; data: WorkbenchItemContent }>(
    `${BASE}/items/${encodeURIComponent(id)}/content`,
  ).then((r) => r.data)
}

export function saveWorkbenchContent(
  id: string,
  payload: {
    base_version: number
    editor_schema_version: number
    ydoc: string
    text_content: string
    client_id: string
    force?: boolean
    checkpoint?: boolean
    /** 显式链接清单：不传=不改（旧客户端），空数组=清空 */
    links?: WorkbenchExplicitLink[]
    /** 本文档标题索引：不传=不改，空数组=覆盖为空 */
    headings?: WorkbenchHeadingRef[]
  },
): Promise<SaveWorkbenchContentResult> {
  return put<{ success: boolean; data: SaveWorkbenchContentResult }>(
    `${BASE}/items/${encodeURIComponent(id)}/content`,
    payload,
  ).then((r) => r.data)
}

export function listWorkbenchVersions(id: string, limit = 20): Promise<WorkbenchVersionSummary[]> {
  return get<{ success: boolean; data: { versions: WorkbenchVersionSummary[] } }>(
    `${BASE}/items/${encodeURIComponent(id)}/versions?limit=${limit}`,
  ).then((r) => r.data.versions)
}

export function restoreWorkbenchVersion(
  id: string,
  version: number,
  baseVersion: number,
): Promise<SaveWorkbenchContentResult> {
  return post<{ success: boolean; data: SaveWorkbenchContentResult }>(
    `${BASE}/items/${encodeURIComponent(id)}/versions/${version}/restore`,
    { base_version: baseVersion },
  ).then((r) => r.data)
}

// ---- 条目资产（§12.1） ----
// 上传走 multipart（postUpload 会自动带 boundary 与更长的超时）；
// 下载不在这里：BlockSuite 需要 Blob，由 workbench/editor/assets.ts 直接 fetch。

export function uploadWorkbenchAsset(itemId: string, file: File): Promise<WorkbenchAsset> {
  const form = new FormData()
  form.append('file', file)
  return postUpload(`${BASE}/items/${encodeURIComponent(itemId)}/assets`, form).then(
    (r) => r.data as WorkbenchAsset,
  )
}

/**
 * 导入资料：上传文件并解析为 Markdown。
 *
 * 服务端只返回 Markdown，前端再通过 saveMarkdownAsWorkbenchDoc 生成可编辑文档。
 */
export function parseWorkbenchImportDocument(file: File): Promise<WorkbenchImportDocument> {
  const form = new FormData()
  form.append('file', file)
  return postUpload(`${BASE}/imports/parse`, form).then(
    (r) => r.data as WorkbenchImportDocument,
  )
}

export function listWorkbenchAssets(itemId: string): Promise<WorkbenchAsset[]> {
  return get<{ success: boolean; data: { assets: WorkbenchAsset[] } }>(
    `${BASE}/items/${encodeURIComponent(itemId)}/assets`,
  ).then((r) => r.data.assets)
}

export function deleteWorkbenchAsset(itemId: string, assetId: string): Promise<void> {
  return del<void>(
    `${BASE}/items/${encodeURIComponent(itemId)}/assets/${encodeURIComponent(assetId)}`,
  ).then(() => undefined)
}

/**
 * 上报实际引用的资产，刷新服务端 last_seen_at。
 *
 * 服务端不解析 Y.Doc，只能靠这个调用判断“文件是否还被引用”。
 * 失败不应影响编辑与保存，调用方自行吞掉错误。
 */
export function touchWorkbenchAssets(itemId: string, assetIds: string[]): Promise<number> {
  if (assetIds.length === 0) return Promise.resolve(0)
  return post<{ success: boolean; data: { touched: number } }>(
    `${BASE}/items/${encodeURIComponent(itemId)}/assets/touch`,
    { asset_ids: assetIds },
  ).then((r) => r.data.touched)
}

export function listWorkbenchFolders(): Promise<WorkbenchFolder[]> {
  return get<{ success: boolean; data: { folders: WorkbenchFolder[] } }>(`${BASE}/folders`)
    .then((r) => r.data.folders)
}

export function createWorkbenchFolder(payload: {
  name: string
  parent_id?: string | null
}): Promise<WorkbenchFolder> {
  return post<{ success: boolean; data: WorkbenchFolder }>(`${BASE}/folders`, payload)
    .then((r) => r.data)
}

export function updateWorkbenchFolder(
  id: string,
  payload: { name?: string; parent_id?: string | null },
): Promise<WorkbenchFolder> {
  return put<{ success: boolean; data: WorkbenchFolder }>(
    `${BASE}/folders/${encodeURIComponent(id)}`,
    payload,
  ).then((r) => r.data)
}

/**
 * 拖拽排序 / 跨层移动（P4-2）。
 *
 * position 是「目标父级下、排除自己之后」的插入下标；传 -1 表示追加到该层末尾。
 * 服务端会按新的顺序把整层 sort_order 重写成 0..n-1（幂等归一），
 * 因此这里不需要先读一次当前顺序。
 */
export function moveWorkbenchFolder(
  id: string,
  payload: { parent_id: string | null; position?: number },
): Promise<WorkbenchFolder> {
  return put<{ success: boolean; data: WorkbenchFolder }>(
    `${BASE}/folders/${encodeURIComponent(id)}/move`,
    { parent_id: payload.parent_id, position: payload.position ?? -1 },
  ).then((r) => r.data)
}

// ---- 个人标签（P4-2） ----

export function listWorkbenchTags(): Promise<WorkbenchTag[]> {
  return get<{ success: boolean; data: { tags: WorkbenchTag[] } }>(`${BASE}/tags`).then((r) => r.data.tags)
}

export function createWorkbenchTag(payload: { name: string; color?: string }): Promise<WorkbenchTag> {
  return post<{ success: boolean; data: WorkbenchTag }>(`${BASE}/tags`, payload).then((r) => r.data)
}

export function updateWorkbenchTag(
  id: string,
  payload: { name?: string; color?: string },
): Promise<WorkbenchTag> {
  return put<{ success: boolean; data: WorkbenchTag }>(`${BASE}/tags/${encodeURIComponent(id)}`, payload)
    .then((r) => r.data)
}

export function deleteWorkbenchTag(id: string): Promise<void> {
  return del<{ success: boolean }>(`${BASE}/tags/${encodeURIComponent(id)}`).then(() => undefined)
}

/** 某条目上的标签。 */
export function listWorkbenchItemTags(itemId: string): Promise<WorkbenchTag[]> {
  return get<{ success: boolean; data: { tags: WorkbenchTag[] } }>(
    `${BASE}/items/${encodeURIComponent(itemId)}/tags`,
  ).then((r) => r.data.tags)
}

/** 覆盖式设置条目标签；传空数组即清空。 */
export function setWorkbenchItemTags(itemId: string, tagIds: string[]): Promise<WorkbenchTag[]> {
  return put<{ success: boolean; data: { tags: WorkbenchTag[] } }>(
    `${BASE}/items/${encodeURIComponent(itemId)}/tags`,
    { tag_ids: tagIds },
  ).then((r) => r.data.tags)
}

/** 反向链接：显式链接在前、自动提及在后；调用方按 link_kind 分组展示。 */
export function getWorkbenchBacklinks(itemId: string): Promise<WorkbenchBacklink[]> {
  return get<{ success: boolean; data: { backlinks: WorkbenchBacklink[] } }>(
    `${BASE}/items/${encodeURIComponent(itemId)}/backlinks`,
  ).then((r) => r.data.backlinks)
}

/** 显式双链目标批量解析（渲染 reference 节点与 [[ 选择器共用）。 */
export function resolveWorkbenchLinks(payload: {
  item_ids: string[]
  anchors: Array<{ item_id: string; anchor_id: string }>
  include_headings_for?: string[]
}): Promise<ResolveWorkbenchLinksResult> {
  return post<{ success: boolean; data: ResolveWorkbenchLinksResult }>(
    `${BASE}/links/resolve`,
    payload,
  ).then((r) => r.data)
}

export function deleteWorkbenchFolder(id: string): Promise<void> {
  return del<{ success: boolean }>(`${BASE}/folders/${encodeURIComponent(id)}`).then(() => undefined)
}

// ---- 文档模板（§9.16） ----
// 没有 apply-template 端点：套用由客户端取快照后走普通保存链路。

/** 只取人工模板（Y.Doc 快照），供套用与「总结」沿用既有口径。 */
export function listWorkbenchTemplates(): Promise<WorkbenchTemplateSummary[]> {
  return get<{ success: boolean; data: { templates: WorkbenchTemplateSummary[] } }>(
    `${BASE}/templates?type=manual`,
  ).then((r) => r.data.templates ?? [])
}

/** 统一模板列表：人工 + AI，可按 type / source 两维筛选。 */
export function listWorkbenchTemplateItems(params?: {
  type?: WorkbenchTemplateType
  source?: WorkbenchTemplateSource
}): Promise<WorkbenchTemplateItem[]> {
  const query = new URLSearchParams()
  if (params?.type) query.set('type', params.type)
  if (params?.source) query.set('source', params.source)
  const suffix = query.toString()
  return get<{ success: boolean; data: { templates: WorkbenchTemplateItem[] } }>(
    `${BASE}/templates${suffix ? `?${suffix}` : ''}`,
  ).then((r) => r.data.templates ?? [])
}

/**
 * 创建模板，两种来源二选一：
 *   - 传 source_item_id：服务端从已保存的文档复制快照（「另存为模板」）；
 *   - 不传 source_item_id：模板管理页「新建模板」，快照由客户端提交。
 */
export function createWorkbenchTemplate(payload: {
  source_item_id?: string
  name: string
  description?: string
  /** 仅新建模式使用，base64 编码的 Y.Doc 字节 */
  ydoc?: string
  /** 与 ydoc 配套的模板文本投影 */
  text_content?: string
  editor_schema_version?: number
}): Promise<WorkbenchTemplateSummary> {
  return post<{ success: boolean; data: WorkbenchTemplateSummary }>(`${BASE}/templates`, payload)
    .then((r) => r.data)
}

export function updateWorkbenchTemplate(
  id: string,
  payload: { name?: string; description?: string },
): Promise<WorkbenchTemplateSummary> {
  return patch<{ success: boolean; data: WorkbenchTemplateSummary }>(
    `${BASE}/templates/${encodeURIComponent(id)}`,
    payload,
  ).then((r) => r.data)
}

export function deleteWorkbenchTemplate(id: string): Promise<void> {
  return del<{ success: boolean }>(`${BASE}/templates/${encodeURIComponent(id)}`).then(() => undefined)
}

/**
 * 覆盖模板正文（模板管理页的编辑器提交）。
 *
 * 与 createWorkbenchTemplate 的区别：创建时服务端从已保存条目复制字节；
 * 这里没有源文档，快照只能由客户端提交。
 */
export function updateWorkbenchTemplateContent(
  id: string,
  payload: { ydoc: string; text_content?: string; editor_schema_version: number },
): Promise<WorkbenchTemplateSummary> {
  return put<{ success: boolean; data: WorkbenchTemplateSummary }>(
    `${BASE}/templates/${encodeURIComponent(id)}/content`,
    payload,
  ).then((r) => r.data)
}

export function getWorkbenchTemplateContent(id: string): Promise<WorkbenchTemplateContent> {
  return get<{ success: boolean; data: WorkbenchTemplateContent }>(
    `${BASE}/templates/${encodeURIComponent(id)}/content`,
  ).then((r) => r.data)
}

export function getArchiveState(
  sourceType: ArchiveSourceType,
  sourceId: string,
): Promise<WorkbenchArchiveState> {
  const query = new URLSearchParams({ source_type: sourceType, source_id: sourceId })
  return get<{ success: boolean; data: WorkbenchArchiveState }>(
    `${BASE}/archives/state?${query.toString()}`,
  ).then((r) => r.data)
}

export function createArchive(payload: {
  source_type: ArchiveSourceType
  source_id: string
  base_version?: number
  markdown?: string
  force?: boolean
}): Promise<WorkbenchArchiveState> {
  return post<{ success: boolean; data: WorkbenchArchiveState }>(`${BASE}/archives`, payload)
    .then((r) => r.data)
}

export function refreshArchive(payload: {
  source_type: ArchiveSourceType
  source_id: string
  base_version?: number
  markdown?: string
}): Promise<WorkbenchArchiveState> {
  return post<{ success: boolean; data: WorkbenchArchiveState }>(`${BASE}/archives/refresh`, payload)
    .then((r) => r.data)
}

export function deleteArchive(payload: {
  source_type: ArchiveSourceType
  source_id: string
  delete_knowledge: boolean
}): Promise<WorkbenchArchiveState> {
  return post<{ success: boolean; data: WorkbenchArchiveState }>(`${BASE}/archives/delete`, payload)
    .then((r) => r.data)
}

// ---- 数据库 AI（P3-5） ----
// 非流式：模型必须整包返回补丁，前端先预览再写入（§11.7）。
// 这里只发请求，补丁校验与写入分别在 workbench/ai/database-patch.ts 与
// workbench/editor/database-ai.ts。

export interface DatabaseAIPayload {
  item_id: string
  prompt: string
  agent_id?: string
  columns: Array<{ id: string; name: string; type: string }>
  rows: Array<{ id: string; title: string; cells: Record<string, string> }>
  truncated?: boolean
}

export function requestDatabasePatch(payload: DatabaseAIPayload): Promise<{
  patch: { ops: unknown[] }
  model_id?: string
  agent_id?: string
}> {
  return post<{ success: boolean; data: { patch: { ops: unknown[] }; model_id?: string; agent_id?: string } }>(
    `${BASE}/ai/database`,
    payload,
    { timeout: WORKBENCH_AI_TIMEOUT_MS },
  ).then((r) => r.data)
}

// ---- 事项识别 ----
// 文档正文 → 事项候选：非流式整包 JSON，前端确认后写入事项表。
// 归档后的自动抽取复用同一个端点，只是来源标签不同。

export interface ItemExtractPayload {
  item_id: string
  /** 来源类型：item（墨匣条目）/ doc（章节文档任务）；缺省按 item。 */
  source_type?: 'item' | 'doc'
  markdown: string
  agent_id?: string
  source_title?: string
  status_options?: string[]
  priority_options?: string[]
  existing_titles?: string[]
  limit?: number
}

export interface ItemExtractCandidate {
  title: string
  status?: string
  owner?: string
  due?: string
  priority?: string
  relation?: string
  evidence?: string
  confidence?: number
}

export function requestItemCandidates(payload: ItemExtractPayload): Promise<{
  items: ItemExtractCandidate[]
  model_id?: string
  agent_id?: string
}> {
  return post<{
    success: boolean
    data: { items: ItemExtractCandidate[]; model_id?: string; agent_id?: string }
  }>(`${BASE}/ai/items`, payload, { timeout: WORKBENCH_AI_TIMEOUT_MS }).then((r) => r.data)
}

// ---- 归档识别候选池 ----
// 归档后识别出的事项先落候选，用户在事项模块确认后才写事项表。

export interface WorkbenchItemCandidateRow {
  id: string
  source_type: string
  source_id: string
  source_title: string
  title: string
  due_date: string
  owner_name: string
  priority: string
  relation: string
  relation_href: string
  evidence: string
  confidence: number
  status: string
  consumed_row_id: string
  created_at: string
  updated_at: string
}

export interface ItemCandidateSavePayload {
  source_type: 'item' | 'doc'
  source_id: string
  source_version: number
  source_title: string
  items: Array<{
    title: string
    due?: string
    owner?: string
    priority?: string
    relation?: string
    relation_href?: string
    evidence?: string
    confidence?: number
  }>
}

export interface ItemCandidateSaveResult {
  inserted: number
  updated: number
  skipped: number
  pending_count: number
}

export function saveArchiveItemCandidates(
  payload: ItemCandidateSavePayload,
): Promise<ItemCandidateSaveResult> {
  return post<{ success: boolean; data: ItemCandidateSaveResult }>(
    `${BASE}/item-candidates`,
    payload,
  ).then((r) => r.data)
}

export function listArchiveItemCandidates(
  status: 'pending' | 'dismissed' = 'pending',
): Promise<WorkbenchItemCandidateRow[]> {
  return get<{ success: boolean; data: { items: WorkbenchItemCandidateRow[] } }>(
    `${BASE}/item-candidates`,
    { params: { status } },
  ).then((r) => r.data?.items ?? [])
}

export function countArchiveItemCandidates(): Promise<number> {
  return get<{ success: boolean; data: { pending: number } }>(
    `${BASE}/item-candidates/count`,
  ).then((r) => r.data?.pending ?? 0)
}

export function consumeArchiveItemCandidates(
  items: Array<{ id: string; row_id: string; title: string; due?: string }>,
): Promise<number> {
  return post<{ success: boolean; data: { consumed: number } }>(
    `${BASE}/item-candidates/consume`,
    { items },
  ).then((r) => r.data?.consumed ?? 0)
}

export function dismissArchiveItemCandidates(ids: string[]): Promise<number> {
  return post<{ success: boolean; data: { dismissed: number } }>(
    `${BASE}/item-candidates/dismiss`,
    { ids },
  ).then((r) => r.data?.dismissed ?? 0)
}

export function reopenArchiveItemCandidates(ids: string[]): Promise<number> {
  return post<{ success: boolean; data: { reopened: number } }>(
    `${BASE}/item-candidates/reopen`,
    { ids },
  ).then((r) => r.data?.reopened ?? 0)
}

// ---- AI 新建目标 ----
// 非流式整包 JSON：两个阶段（追问 / 方案）都要整卡渲染，半截 JSON 无法展示。
// 无状态多轮：历史由前端带回，服务端不落会话，刷新后重来不会串台。

export interface PlanAIRequest {
  goal: string
  history: Array<{ role: 'user' | 'assistant'; content: string }>
  round: number
  force_plan?: boolean
  agent_id?: string
  use_knowledge?: boolean
  existing_titles?: string[]
}

export interface PlanAIQuestion {
  question: string
  guess?: string
}

export interface PlanAIGoal {
  title: string
  summary?: string
  due?: string
  priority?: string
}

export interface PlanAITask {
  title: string
  start?: string
  due?: string
  /** 模型估算的工期（天）；起止日由前端按目标截止日倒排，不直接采用模型日期。 */
  duration_days?: number
  priority?: string
  note?: string
}

export interface PlanAIReference {
  knowledge_id: string
  knowledge_title: string
  chunk_index: number
  score: number
}

export interface PlanAICard {
  phase: 'clarify' | 'plan'
  round: number
  questions?: PlanAIQuestion[]
  goal?: PlanAIGoal
  tasks?: PlanAITask[]
  acceptance?: string
  markdown?: string
  references?: PlanAIReference[]
  model_id?: string
  agent_id?: string
}

// 规划是非流式整包输出（追问或完整方案 + 决策记录），模型耗时经常超过默认 30s：
// 不显式放宽会在服务端还在生成时就被前端中断，表现为「生成失败」。
export function requestPlanAI(payload: PlanAIRequest): Promise<PlanAICard> {
  return post<{ success: boolean; data: PlanAICard }>(`${BASE}/ai/plan`, payload, {
    timeout: WORKBENCH_AI_TIMEOUT_MS,
  }).then((r) => r.data)
}

// ---- 画布 AI（P2-6） ----
// 与数据库 AI 同构：非流式整包补丁，前端预览确认后一次性写入。
// 元素快照由前端带上，服务端不解析 Y.Doc。

export interface CanvasAIPayload {
  item_id: string
  prompt: string
  agent_id?: string
  elements: Array<{
    id: string
    kind: string
    text: string
    x: number
    y: number
    w: number
    h: number
    frame_id: string
  }>
  frames: Array<{ id: string; title: string; x: number; y: number; w: number; h: number }>
  truncated?: boolean
}

export function requestCanvasPatch(payload: CanvasAIPayload): Promise<{
  patch: { ops: unknown[] }
  model_id?: string
  agent_id?: string
}> {
  return post<{ success: boolean; data: { patch: { ops: unknown[] }; model_id?: string; agent_id?: string } }>(
    `${BASE}/ai/canvas`,
    payload,
    { timeout: WORKBENCH_AI_TIMEOUT_MS },
  ).then((r) => r.data)
}

// ---- 智能关联（P3） ----
// 与画布 AI 的区别：候选文档的正文只在服务端可见（列表 DTO 不返回 text_content），
// 因此召回必须由服务端做，前端只提交「我是谁 / 要几条 / 已忽略哪些」。

/** 一条关联结果：quote / target_quote 是原文句，用于卡片高亮与原文定位。 */
export interface WorkbenchRelation {
  item_id: string
  title: string
  reason: string
  strength: 'strong' | 'weak'
  quote: string
  target_quote: string
  label: string
  source: string
}

export interface WorkbenchRelationsPayload {
  item_id: string
  agent_id?: string
  limit?: number
  /** 已应用 / 已忽略的条目，召回时直接剔除 */
  exclude_item_ids?: string[]
}

export interface WorkbenchRelationsResult {
  relations: WorkbenchRelation[]
  /** 非空表示没走模型（如 no_model），语义关联不可用 */
  degraded_reason?: string
  truncated?: boolean
  model_id?: string
  agent_id?: string
}

export function requestWorkbenchRelations(
  payload: WorkbenchRelationsPayload,
): Promise<WorkbenchRelationsResult> {
  return post<{ success: boolean; data: WorkbenchRelationsResult }>(
    `${BASE}/ai/relations`,
    payload,
    { timeout: WORKBENCH_AI_TIMEOUT_MS },
  ).then((r) => r.data)
}

/** 月历数据：只返回 kind='canvas' 且 journal_date 落在该月的条目（§7.11）。 */
export function getJournalsMonth(month?: string): Promise<WorkbenchJournalMonth> {
  const query = month ? `?month=${encodeURIComponent(month)}` : ''
  return get<{ success: boolean; data: WorkbenchJournalMonth }>(`${BASE}/journals/month${query}`)
    .then((r) => r.data)
}

/** 某天的 Journal：不存在返回空数组而非 404（§7.11.4）。 */
export function getJournalDay(date: string): Promise<WorkbenchJournalDay> {
  return get<{ success: boolean; data: WorkbenchJournalDay }>(
    `${BASE}/journals/${encodeURIComponent(date)}`,
  ).then((r) => r.data)
}

/** 离开 workspace 前的只读统计；失败由调用方退化为通用确认。 */
export function getLeavePreview(): Promise<WorkbenchLeavePreview> {
  return get<{ success: boolean; data: WorkbenchLeavePreview }>(`${BASE}/leave-preview`)
    .then((r) => r.data)
}

// 用户级通知不走 /workbench：被移出最后一个 workspace 后仍要能读到（§5.7）。
const NOTICE_BASE = '/api/v1/me/workbench-notices'

export function listWorkbenchNotices(
  opts: { unreadOnly?: boolean; limit?: number } = {},
): Promise<WorkbenchNoticePage> {
  const query = new URLSearchParams()
  if (opts.unreadOnly) query.set('unread_only', '1')
  query.set('limit', String(opts.limit ?? 20))
  return get<{ success: boolean; data: WorkbenchNoticePage }>(
    `${NOTICE_BASE}?${query.toString()}`,
  ).then((r) => r.data)
}

export function markWorkbenchNoticeRead(id: string): Promise<void> {
  return post<{ success: boolean }>(
    `${NOTICE_BASE}/${encodeURIComponent(id)}/read`,
    {},
  ).then(() => undefined)
}

export function markAllWorkbenchNoticesRead(): Promise<void> {
  return post<{ success: boolean }>(`${NOTICE_BASE}/read-all`, {}).then(() => undefined)
}

// ---- 会议录音（kind=meeting） ----
// 纯函数（路径与状态标签）在 workbench.meeting.ts：本文件静态依赖 axios 与 i18n，
// 单测加载不起来。这里再导出一次，业务侧仍然只从 @/api/workbench 导入。

export { meetingAudioUrl, meetingRecordingPath, meetingStatusKey, meetingStatusLabel }

/**
 * 会议记录列表：后端按 created_at 倒序，limit 缺省由服务层兜底。
 *
 * 响应外层是 `{recordings}` 而不是裸数组。列表刻意不含 segments/summary
 * （体积大），所以这些字段只在详情里有值；slice_state 在列表里，用来画进度条。
 */
export function listMeetingRecordings(limit = 50): Promise<MeetingRecording[]> {
  return get<{ success: boolean; data: { recordings: MeetingRecording[] } }>(
    `${BASE}/meeting-recordings?limit=${limit}`,
  ).then((r) => r.data.recordings ?? [])
}

export function getMeetingRecording(id: string): Promise<MeetingRecording> {
  return get<{ success: boolean; data: MeetingRecording }>(meetingRecordingPath(id))
    .then((r) => r.data)
}

/**
 * 声浪峰值：0..1 的数组（后端固定 600 桶）。
 *
 * 后端用 ffmpeg 解码后按桶取峰值并进程内缓存；音频已被清理时返回 404，
 * 调用方据此回落到伪波形，不要把这里当成必须成功的请求。
 */
export function fetchMeetingWaveform(id: string): Promise<number[]> {
  return get<{ success: boolean; data: { peaks: number[] } }>(
    `${meetingRecordingPath(id)}/waveform`,
  ).then((r) => r.data?.peaks ?? [])
}

/** 一键安装的阶段标识，与后端 asrsupervisor.Stage 保持一致。 */
export type MeetingASRInstallStage =
  | 'check'
  | 'pull-image'
  | 'create-container'
  | 'start-container'
  | 'wait-engine'
  | 'ready'

/** 一键安装的进度快照。 */
export interface MeetingASRInstallState {
  /** idle / installing / done / failed */
  state: 'idle' | 'installing' | 'done' | 'failed'
  stage?: MeetingASRInstallStage
  /** 阶段细节：镜像名、容器名等 */
  detail?: string
  /** 失败原因，仅 failed 时有值 */
  error?: string
}

/** 语音转写（ASR sidecar）可用状态：enabled=部署是否启用，available=此刻能否转写。 */
export interface MeetingASRStatus {
  enabled: boolean
  available: boolean
  /** 容器是否已创建：false=未安装，true=装过（运行中或已关闭） */
  installed?: boolean
  /** 一键安装进度；老后端没有该字段时按 idle 处理 */
  install?: MeetingASRInstallState
}

/**
 * 探测语音转写服务状态（后端 3 秒限时健康检查）。
 *
 * 前端只在「回声」里用它决定是否提示安装/启动 sidecar：speech 服务默认不在
 * compose 里启动（profiles: meetings），没有这个探测就只能等转写失败再报错。
 */
export function getMeetingASRStatus(): Promise<MeetingASRStatus> {
  return get<{ success: boolean; data: MeetingASRStatus }>(
    `${BASE}/meeting-recordings/asr-status`,
  ).then((r) => r.data)
}

/**
 * 一键安装 ASR 服务（拉镜像 / 建容器 / 启动），后端立即返回。
 *
 * 安装可能持续数分钟（首次拉几 GB 镜像），进度靠轮询 getMeetingASRStatus 的
 * install 字段获取；部署没有容器控制能力时后端返回 501，调用方退回到「复制命令」。
 */
export function startMeetingASRSidecar(): Promise<void> {
  return post<{ success: boolean }>(
    `${BASE}/meeting-recordings/asr-sidecar/start`,
  ).then(() => undefined)
}

/**
 * 关闭 ASR 服务（停容器、保留镜像与模型卷），下次开启无需重新下载。
 *
 * 后端在仍有转写任务时返回 409，调用方应提示「等待完成或先取消」。
 * 仅管理员可用；普通成员调用会得到权限错误。
 */
export function stopMeetingASRSidecar(): Promise<void> {
  return post<{ success: boolean }>(
    `${BASE}/meeting-recordings/asr-sidecar/stop`,
  ).then(() => undefined)
}

/**
 * 拉音频字节（带 Bearer 鉴权），交给调用方 createObjectURL 给 `<audio>`。
 *
 * 不能把 meetingAudioUrl(id) 直接塞进 `src`：`<audio>` 不会带 Authorization，
 * 服务端按属主鉴权，直连必然 401。代价是整段音频先进内存并且丢掉 Range 能力
 * （拖动仍可用，因为 blob URL 是可 seek 的本地资源）。
 *
 * `expectedBytes` 取记录的 `audio_bytes`：axios 默认 30s 是给 JSON 调的，后端
 * 允许 500MB 音频，按默认超时整段录音必然报超时、播放器只剩「音频不可用」。
 * 超时预算按体积线性放大（见 requestTimeouts.downloadTimeoutMs）。
 */
export function fetchMeetingAudio(id: string, expectedBytes = 0): Promise<Blob> {
  return getDown(meetingAudioUrl(id), { timeout: downloadTimeoutMs(expectedBytes) })
}

/** 单文件上传：multipart 的 file/item_id/title/language/hotwords。 */
export function uploadMeetingRecording(form: FormData): Promise<MeetingRecording> {
  return postUpload(meetingRecordingPath(), form).then((r) => r.data as MeetingRecording)
}

/**
 * 开一条麦克风录音：返回记录与期望分片长度（后端 MicChunkMs）。
 *
 * 记录先以 uploading 落库，分片上传期间详情页就能显示「录音中」。
 */
export function startMicRecording(body: {
  item_id: string
  title?: string
}): Promise<MeetingStartMicResult> {
  return post<{ success: boolean; data: MeetingStartMicResult }>(
    `${BASE}/meeting-recordings/mic`,
    body,
  ).then((r) => r.data)
}

/**
 * 上传一片录音（multipart 的 file/start_ms），同一 seq 幂等。
 *
 * 必须手动带 multipart 头：axios 实例默认是 application/json，而 transformRequest
 * 见到 FormData + JSON 类型会把整个表单序列化成 JSON（见 axios defaults），
 * 服务端就收不到文件。带上 multipart/form-data 后 axios 会交给浏览器补 boundary。
 * 超时沿用上传预算（instance 默认 30s 传不完 8MB 的分片）。
 */
export function putMeetingChunk(id: string, seq: number, form: FormData): Promise<void> {
  return put(`${meetingRecordingPath(id)}/chunks/${seq}`, form, {
    headers: { 'Content-Type': 'multipart/form-data' },
    timeout: uploadTimeoutMs(form),
  }).then(() => undefined)
}

/** 结束录音：拼装分片入队转写，返回已进入 queued 的记录。 */
export function finalizeMeetingRecording(id: string): Promise<MeetingRecording> {
  return post<{ success: boolean; data: MeetingRecording }>(
    `${meetingRecordingPath(id)}/finalize`,
    {},
  ).then((r) => r.data)
}

/**
 * 收尾当前段：把尚未归档的分片落成一段，返回最新记录（含 parts）。
 *
 * 幂等：没有待归档分片时直接返回现有段。抽屉打开时会先调一次，
 * 用来把浏览器崩溃留下的半截录音自动收成一段。
 */
export function closeMeetingPart(id: string): Promise<MeetingRecording> {
  return post<{ success: boolean; data: MeetingRecording }>(
    `${meetingRecordingPath(id)}/close-part`,
    {},
  ).then((r) => r.data)
}

/** 删除草稿里的某一段（连带音频，不可恢复）。 */
export function deleteMeetingPart(id: string, partNo: number): Promise<MeetingRecording> {
  return del<{ success: boolean; data: MeetingRecording }>(
    `${meetingRecordingPath(id)}/parts/${partNo}`,
  ).then((r) => r.data)
}

/**
 * 拉取单段音频字节（带 Bearer 鉴权），交给调用方 createObjectURL 试听。
 * 与整段音频同理：`<audio src>` 发不出 Authorization，必须走 axios 拉 blob。
 */
export function fetchMeetingPartAudio(
  id: string,
  partNo: number,
  expectedBytes = 0,
): Promise<Blob> {
  return getDown(`${meetingRecordingPath(id)}/parts/${partNo}/audio`, {
    timeout: downloadTimeoutMs(expectedBytes),
  })
}

/**
 * 发起回音壁生成（异步任务）。
 *
 * skill_names 三态：不传/null = 跟随智能体绑定技能；[] = 本次不用技能；
 * 数组 = 只启用这些技能。
 */
export function generateEchoArticle(
  id: string,
  body: { agent_id: string; skill_names?: string[] | null },
): Promise<MeetingEchoArticle> {
  return post<{ success: boolean; data: MeetingEchoArticle }>(
    `${meetingRecordingPath(id)}/echo`,
    body,
  ).then((r) => r.data)
}

/** 查询当前回音壁文章；没生成过时返回 null。 */
export function getEchoArticle(id: string): Promise<MeetingEchoArticle | null> {
  return get<{ success: boolean; data: MeetingEchoArticle | null }>(
    `${meetingRecordingPath(id)}/echo`,
  ).then((r) => r.data)
}

/** 标记文章已保存为墨匣文档，记录回指信息。 */
export function markEchoArticleSaved(
  id: string,
  body: { item_id: string; title: string },
): Promise<MeetingEchoArticle> {
  return put<{ success: boolean; data: MeetingEchoArticle }>(
    `${meetingRecordingPath(id)}/echo/saved`,
    body,
  ).then((r) => r.data)
}

/** 改回声标题：纯展示属性，转写中与草稿都可改；空标题由前端渲染成「未命名回声」。 */
export function renameMeetingRecording(id: string, title: string): Promise<MeetingRecording> {
  return patch<{ success: boolean; data: MeetingRecording }>(meetingRecordingPath(id), {
    title,
  }).then((r) => r.data)
}

/** 取消录音：清理已上传分片。后端也返回记录，这里只关心是否成功。 */
export function cancelMeetingRecording(id: string): Promise<void> {
  return post<{ success: boolean; data: MeetingRecording }>(
    `${meetingRecordingPath(id)}/cancel`,
    {},
  ).then(() => undefined)
}

/**
 * 按范围重跑：不传 scope 即整条重转，`summary` 只重生成纪要，
 * `slice:N` 只重跑第 N 片（N 从 0 起）。
 */
export function retryMeetingRecording(
  id: string,
  scope?: 'summary' | `slice:${number}`,
): Promise<MeetingRecording> {
  const q = scope ? `?scope=${encodeURIComponent(scope)}` : ''
  return post<{ success: boolean; data: MeetingRecording }>(
    `${meetingRecordingPath(id)}/retry${q}`,
    {},
  ).then((r) => r.data)
}

/** 改名说话人；recompute=1 时后端按新映射重算摘要里的 owner。 */
export function renameMeetingSpeakers(
  id: string,
  map: Record<string, string>,
  recompute = false,
): Promise<MeetingRecording> {
  return put<{ success: boolean; data: MeetingRecording }>(
    `${meetingRecordingPath(id)}/speakers?recompute=${recompute ? 1 : 0}`,
    { map },
  ).then((r) => r.data)
}

export function deleteMeetingRecording(id: string): Promise<void> {
  return del<{ success: boolean }>(meetingRecordingPath(id)).then(() => undefined)
}
