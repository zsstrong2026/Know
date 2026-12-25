/**
 * 工作台 DTO（与后端 internal/types/workbench.go 的 json tag 一一对应）。
 *
 * 约定：
 *   - 时间统一为 RFC3339 UTC 字符串，展示层再本地化；
 *   - archive_status 只在列表响应里批量填充，创建/详情可能没有；
 *   - current_mode 为 null 时按 kind 兜底为 edgeless（后端 DefaultModeForKind 同口径）。
 */

/**
 * 条目类型。meeting 是会议记录（录音转写 + 纪要），只能由会议流程创建，
 * 不出现在画布/数据库的常规入口里。
 */
export type WorkbenchItemKind = 'canvas' | 'database' | 'meeting'

export type WorkbenchScope = 'recent' | 'database' | 'folder' | 'favorites' | 'trash'

/** 列表排序（B5）：最近更新 / 创建时间 / 名称。 */
export type WorkbenchItemSort = 'updated' | 'created' | 'title'

/** 新建菜单的四个入口（§9.5 / §9.16.2）。 */
export type WorkbenchCreateAction = 'document' | 'canvas' | 'database' | 'folder'

export type ArchiveSourceType = 'item' | 'doc'

/** 七态：后端由映射行 + 知识存在性实时聚合，不落库（§7.6）。 */
export type ArchiveStatus =
  | 'none'
  | 'processing'
  | 'active'
  | 'stale'
  | 'partial'
  | 'source_deleted'
  | 'deleted'

export interface WorkbenchKbCapabilities {
  vector: boolean
  keyword: boolean
}

export interface WorkbenchKbSummary {
  id: string
  name: string
  is_system: boolean
  system_key: string
  visibility: 'private' | 'workspace'
  embedding_model_id: string
  /** 工作库真实文档数（含归档与导入），不是墨匣条目数 */
  knowledge_count: number
  capabilities: WorkbenchKbCapabilities
}

export interface WorkbenchBootstrapCounts {
  items: number
  folders: number
  documents: number
  archive_parts: number
}

export interface WorkbenchBootstrapLimits {
  item_content_bytes: number
  archive_total_bytes: number
  archive_parts: number
}

/** 发布门禁状态（§9.1）：由 bootstrap 下发，前端据此隐藏入口，不硬编码。 */
export interface WorkbenchFeatureToggles {
  templates: boolean
  journals: boolean
  ai: boolean
  dual_mode: boolean
  /** 会议记录：与 WEKNORA_WORKBENCH_MEETINGS_ENABLED 同源，关闭时侧栏不出现入口 */
  meetings: boolean
  /** 墨匣「总结」：服务端按 AI && 模板派生，前端只读 */
  summaries: boolean
  /** 墨匣显式双链子开关：默认开启（跟随总开关），可单独关闭 */
  links: boolean
}

export interface WorkbenchBootstrap {
  work_kb: WorkbenchKbSummary
  needs_semantic_index: boolean
  counts: WorkbenchBootstrapCounts
  unread_notices: number
  limits: WorkbenchBootstrapLimits
  features: WorkbenchFeatureToggles
  server_time: string
}

/** 语义索引重建结果（§7.8）：queued 是已重新入队的知识条数。 */
export interface WorkbenchReindexResult {
  queued: number
  model_id: string
}

export interface WorkbenchItem {
  id: string
  kind: WorkbenchItemKind
  title: string
  icon: string
  folder_id: string | null
  snapshot_version: number
  visibility: 'private' | 'workspace'
  is_favorite: boolean
  /** 路线 1：YYYY-MM-DD 或 null（未钉日历）；后端 DateOnly 无值时为 null。 */
  journal_date: string | null
  /** 路线 2：null 表示未显式设置，前端按 edgeless 兜底。 */
  current_mode: 'page' | 'edgeless' | null
  last_opened_at: string | null
  created_at: string
  updated_at: string
  /** 大于 0 表示服务端已有列表封面；前端据此请求缩略图接口。 */
  thumbnail_version: number
  archive_status?: ArchiveStatus
  archived_version?: number
  /**
   * 条目标签（P4-2）。列表接口批量填充，卡片直接展示；
   * 创建/更新/详情响应不带该字段，没有标签时也为 undefined。
   */
  tags?: WorkbenchItemTag[]
}

/** 列表里展示的标签精简结构（只有 id/name/color，不含计数与时间）。 */
export interface WorkbenchItemTag {
  id: string
  name: string
  /** 白名单色名：gray / blue / green / yellow / red / purple */
  color: string
}

/** 个人标签（P4-2）：tenant_id + owner_id 隔离，同 workspace 的其他人不可见。 */
export interface WorkbenchTag {
  id: string
  name: string
  /** 白名单色名：gray / blue / green / yellow / red / purple */
  color: string
  item_count: number
  created_at: string
  updated_at: string
}

/** 反向链接（自动提及 + 显式双链）：谁引用过本条目。 */
export interface WorkbenchBacklink {
  /** 引用方条目 id，点击可跳转 */
  id: string
  title: string
  kind: string
  updated_at: string
  /** 链接分类：explicit 显式链接 / mention 自动提及；缺省按提及处理 */
  link_kind?: 'explicit' | 'mention'
  /** 显式链接的来源块 id */
  source_block_id?: string
  anchor_type?: 'item' | 'heading'
  anchor_id?: string
  /** 显式链接的来源块上下文摘要 */
  context_snippet?: string
}

/** 客户端随保存上报的一条显式链接。 */
export interface WorkbenchExplicitLink {
  source_block_id: string
  target_item_id: string
  anchor_type: 'item' | 'heading'
  anchor_id?: string
  context?: string
}

/** 条目正文中的一个标题块（上报标题索引用）。 */
export interface WorkbenchHeadingRef {
  id: string
  text: string
}

export interface ResolvedWorkbenchLinkItem {
  id: string
  title: string
  kind: string
  exists: boolean
  headings?: WorkbenchHeadingRef[]
}

export interface ResolvedWorkbenchAnchor {
  item_id: string
  anchor_id: string
  exists: boolean
  title: string
}

export interface ResolveWorkbenchLinksResult {
  items: ResolvedWorkbenchLinkItem[]
  anchors: ResolvedWorkbenchAnchor[]
}

export interface WorkbenchItemPage {
  items: WorkbenchItem[]
  next_cursor: string
}

export interface WorkbenchFolder {
  id: string
  name: string
  parent_id: string | null
  sort_order: number
  /** 该文件夹直属的未删除文档数；列表接口聚合返回 */
  item_count: number
  created_at: string
  updated_at: string
}

export interface WorkbenchItemContent {
  id: string
  snapshot_version: number
  editor_schema_version: number
  /** base64 编码的 Y.Doc 字节。 */
  ydoc: string
  text_content: string
  updated_at: string
}

export interface WorkbenchVersionSummary {
  version: number
  editor_schema_version: number
  size_bytes: number
  created_at: string
}

/**
 * 条目资产元数据（§12.1）。
 *
 * 不含 storage_path：服务端从不在响应里给出存储路径，下载只认 asset id。
 */
export interface WorkbenchAsset {
  id: string
  item_id: string
  original_name: string
  mime_type: string
  size_bytes: number
  created_at: string
}

/** 导入资料解析结果：只含 Markdown，Y.Doc 由前端离屏生成。 */
export interface WorkbenchImportDocument {
  name: string
  markdown: string
  truncated: boolean
}

/** 文档模板元数据（§9.16）；不含 ydoc，最多 50 条，不分页。 */
export interface WorkbenchTemplateSummary {
  id: string
  name: string
  description: string
  size_bytes: number
  editor_schema_version: number
  source_item_id?: string
  created_at: string
  updated_at: string
}

/** 统一模板视图：人工模板（Y.Doc）与 AI 模板（章节）聚合后的列表项。 */
export type WorkbenchTemplateType = 'manual' | 'ai'
export type WorkbenchTemplateSource = 'builtin' | 'user'

/** AI 模板的全局配置摘要（与方案助手一致）。 */
export interface WorkbenchAIGlobalConfig {
  default_tone?: string
  target_audience?: string
  default_extra_requirement?: string
  top_k?: number
}

export interface WorkbenchTemplateItem {
  id: string
  name: string
  description: string
  type: WorkbenchTemplateType
  source: WorkbenchTemplateSource
  /** 人工模板专有 */
  size_bytes?: number
  editor_schema_version?: number
  source_item_id?: string
  /** AI 模板专有 */
  chapters_count?: number
  global_config?: WorkbenchAIGlobalConfig
  created_at: string
  updated_at: string
}

/** 套用模板时取到的快照；ydoc 为 base64。 */
export interface WorkbenchTemplateContent {
  id: string
  name: string
  ydoc: string
  /** 编辑器投影后的模板文本；「总结」直接引用，无需解析 Y.Doc */
  text_content: string
  editor_schema_version: number
  size_bytes: number
}

export interface WorkbenchArchivePart {
  part_no: number
  part_count: number
  title: string
  knowledge_id: string
  parse_status: string
  source_version: number
  knowledge_exists: boolean
}

export interface WorkbenchArchiveState {
  source_type: ArchiveSourceType
  source_id: string
  current_version: number | null
  archived_version: number | null
  status: ArchiveStatus
  stale_reason?: string
  kb_id: string
  parts: WorkbenchArchivePart[]
  updated_at: string | null
}

export interface SaveWorkbenchContentResult {
  snapshot_version: number
  editor_schema_version: number
  checkpointed: boolean
  updated_at: string
}

/** Journals 月历条目（§7.11，与 Go 的 WorkbenchJournalEntry 一一对应）。 */
export interface WorkbenchJournalEntry {
  id: string
  title: string
  icon?: string
  /** 已兜底为 YYYY-MM-DD，不会是 null */
  journal_date: string
  /** 已按 DefaultModeForKind 兜底，不会为 null */
  current_mode: 'page' | 'edgeless'
  updated_at: string
  archive_status: ArchiveStatus
  /** 各 part source_version 最小值；0 表示没有归档 */
  archived_version: number
}

export interface WorkbenchJournalMonth {
  month: string
  entries: WorkbenchJournalEntry[]
  truncated: boolean
}

export interface WorkbenchJournalDay {
  date: string
  /** 0 条是合法的“这天还没写” */
  entries: WorkbenchJournalEntry[]
}

/** 用户级通知类型（§5.7）。 */
export type WorkbenchNoticeKind =
  | 'membership_removed'
  | 'membership_restored'
  | 'cleanup_warning'
  | 'archive_failed'

/** 通知 payload：只有数量与时间，不含任何正文。 */
export interface WorkbenchNoticePayload {
  kb_count?: number
  knowledge_count?: number
  item_count?: number
  doc_count?: number
  tenant_name?: string
  purge_after?: string
  task_id?: string
  doc_id?: string
  [key: string]: unknown
}

export interface WorkbenchNotice {
  id: string
  kind: WorkbenchNoticeKind
  tenant_id: number
  payload: WorkbenchNoticePayload
  created_at: string
  read_at: string | null
}

export interface WorkbenchNoticePage {
  items: WorkbenchNotice[]
  unread: number
}

// ---- 会议录音（kind=meeting） ----
// 与后端 internal/types/meeting_recording.go 的 json tag 一一对应；
// segments / speaker_map / summary / slice_state 是 JSONB 列，后端下发的是
// 已解析对象而不是字符串，因此这里按结构化类型声明（不要 JSON.parse）。

/** 状态机（spec §3.4）。draft 是草稿：可挂多段录音、尚未结束转写。 */
export type MeetingStatus =
  | 'draft' | 'uploading' | 'queued' | 'preprocessing' | 'transcribing'
  | 'summarizing' | 'ready' | 'partial' | 'failed' | 'cancelled'

export type MeetingSource = 'upload' | 'mic'

/** 时间轴上的一句话。 */
export interface MeetingSegment {
  startMs: number
  endMs: number
  text: string
  speaker: string
}

/** 纪要里带时间点的一条：前端据此跳到播放位置回听。 */
export interface MeetingPoint {
  text: string
  atMs: number
}

/** 事项候选；evidence 是原文摘录，owner 未识别时为空串。 */
export interface MeetingActionItem {
  description: string
  owner: string
  due?: string
  evidence: string
  atMs: number
}

export interface MeetingSummary {
  title: string
  durationMinutes: number
  attendees: string[]
  keyPoints: MeetingPoint[]
  decisions: MeetingPoint[]
  openQuestions: MeetingPoint[]
  blockers: MeetingPoint[]
  actionItems: MeetingActionItem[]
}

/** 切片转写进度：failed 是失败片号，done 与 total 的差额即缺失量。 */
export interface MeetingSliceState {
  total: number
  done: number
  failed: number[]
}

/** 草稿下的一段录音；结束转写时后端会把全部段拼成一条完整音频。 */
export interface MeetingRecordingPart {
  id: string
  recording_id: string
  part_no: number
  /** 该段在合并音频中的起点（毫秒） */
  start_ms: number
  duration_ms: number
  bytes: number
  created_at: string
}

/** 回音壁文章：一条回声只保留最新一篇，历史由保存后的墨匣文档承载。 */
export type MeetingEchoArticleStatus = 'queued' | 'running' | 'ready' | 'failed'

export interface MeetingEchoArticle {
  id: string
  recording_id: string
  status: MeetingEchoArticleStatus
  agent_id: string
  agent_name: string
  /** null 表示跟随智能体绑定技能；[] 表示本次显式禁用全部技能 */
  skill_names?: string[] | null
  markdown: string
  error_message: string
  /** 保存成墨匣文档后的回指；为空表示还没保存 */
  saved_item_id: string
  saved_title: string
  created_at: string
  updated_at: string
}

export interface MeetingRecording {
  id: string
  item_id: string
  source: MeetingSource
  status: MeetingStatus
  title: string
  audio_mime: string
  audio_bytes: number
  duration_ms: number
  /** 音频保留到期的时刻；null 表示未计算或永久保留 */
  audio_expires_at: string | null
  language: string
  /** 转写用的 ASR 模型 id；未配置时为空串，侧栏按「默认模型」展示 */
  asr_model_id?: string
  segments?: MeetingSegment[] | null
  speaker_map?: Record<string, string> | null
  summary?: MeetingSummary | null
  slice_state?: MeetingSliceState | null
  /** 草稿的录音段；仅 draft 状态返回 */
  parts?: MeetingRecordingPart[] | null
  /** 空串表示没有错误；partial 时这里也可能为空 */
  error_code: string
  error_message: string
  created_at: string
  updated_at: string
}

/** 开一条麦克风录音的返回：记录 + 前端应按多长切一片。 */
export interface MeetingStartMicResult {
  recording: MeetingRecording
  chunkMs: number
}

/** 离开 workspace 前的只读统计（§7.7）。 */
export interface WorkbenchLeavePreview {
  kb_count: number
  knowledge_count: number
  item_count: number
  doc_count: number
  purge_after_days: number
  export_links: Array<{ label: string; href: string }>
}
