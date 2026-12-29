/**
 * 洞察 API 客户端。
 *
 * 约束与工作台一致：组件不拼 URL；owner 由服务端从上下文取；
 * 响应统一为 { success, data }，这里直接解包成业务对象。
 */
import { del, get, post, put } from '@/utils/request'

const BASE = '/api/v1/workbench/insights'

export interface InsightDimension {
  name: string
  criteria: string
  scale: string
}

export interface InsightTheme {
  id: string
  name: string
  description: string
  builtin: boolean
  sensitive: boolean
  glyph: string
  instructions: string
  dimensions: InsightDimension[]
  report_count: number
  last_run_at: string | null
  running: boolean
  /** 上次报告之后有更新的文档数；仅用于提醒，不代表一定未覆盖。 */
  updated_docs: number
  created_at: string
  updated_at: string
}

export interface InsightThemeStats {
  report_count: number
  doc_count: number
}

export interface InsightThemeList {
  themes: InsightTheme[]
  stats: InsightThemeStats
}

export interface InsightCheckup {
  archived: number
  analyzable: number
  too_short: number
  empty: number
  attachment: number
  duplicate: number
  sample_size: number
  folders: string[]
}

export type InsightRunStatus =
  | 'pending'
  | 'stage1'
  | 'waiting_confirm'
  | 'stage2'
  | 'done'
  | 'failed'
  | 'cancelled'

export interface InsightRun {
  id: string
  theme_id: string
  status: InsightRunStatus
  stage: string
  progress: number
  docs_total: number
  docs_processed: number
  evidence_count: number
  message: string
  error: string
  created_at: string
  finished_at: string | null
}

export interface InsightEvidence {
  id: string
  run_id: string
  knowledge_id: string
  knowledge_title: string
  chunk_index: number
  dimension: string
  quote: string
  evidence_type: 'evidence' | 'inference'
  confidence: string
  excluded: boolean
  created_at: string
}

export interface InsightReportSummary {
  id: string
  theme_id: string
  run_id: string
  title: string
  created_at: string
  docs_covered: number
  evidence_count: number
  model_id: string
}

export interface InsightFinding {
  title: string
  detail: string
  kind: 'evidence' | 'inference'
  confidence: string
  refs: string[]
}

export interface InsightScore {
  name: string
  value: number
  label: string
}

/** 主题报告的结构化正文（由模型按固定骨架输出后解析而来）。 */
export interface InsightReportContent {
  coverage_note: string
  findings: InsightFinding[]
  evidence_groups: { quote: string; source: string }[]
  counterpoints: string[]
  scores: InsightScore[]
  conclusion: string
  conclusion_basis: string
  actions: string[]
}

export interface InsightReportDetail extends InsightReportSummary {
  theme_name: string
  content: InsightReportContent
}

/** 报告追问的一条会话消息。 */
export interface InsightReportMessage {
  id: string
  report_id: string
  role: 'user' | 'assistant'
  content: string
  refs: string[] | null
  created_at: string
}

/** 自我洞悉追问的一条会话消息。 */
export interface InsightSelfMessage {
  id: string
  role: 'user' | 'assistant'
  content: string
  created_at: string
}

export interface InsightSelfGate {
  required: number
  completed: number
  missing: string[]
}

export interface InsightSelfDim {
  name: string
  status: 'evidence' | 'partial' | 'inference' | 'blank'
  text: string
  source: string
}

export interface InsightSelfLayer {
  no: number | string
  name: string
  question: string
  coverage: string
  lead: string
  dims: InsightSelfDim[]
}

export interface InsightSelfOverview {
  key: string
  title: string
  text: string
  link: string
}

export interface InsightSelfContent {
  portrait: string
  overview: InsightSelfOverview[]
  layers: InsightSelfLayer[]
  cross: { title: string; text: string }[]
  trios: { trait: string; situation: string; cost: string }[]
  next: { title: string; text: string }[]
}

/** 某一版综合时单个内置主题的报告份数。 */
export interface InsightSelfThemeCount {
  name: string
  reports: number
}

/** 某一层的维度覆盖情况。 */
export interface InsightSelfLayerCoverage {
  no: number
  name: string
  evidenced: number
  total: number
}

/** 自我洞悉历史版本摘要（列表卡片用）。 */
export interface InsightSelfVersionSummary {
  id: string
  version_no: number
  created_at: string
  model_id: string
  reports: number
  docs: number
  themes: InsightSelfThemeCount[]
  gate_completed: number
  gate_required: number
  evidenced: number
  total: number
  layers: InsightSelfLayerCoverage[]
  portrait: string
  delta: string
  changed: boolean
  baseline: boolean
  latest: boolean
}

/** 单个历史版本详情（含完整说明书正文）。 */
export interface InsightSelfVersionDetail extends InsightSelfVersionSummary {
  content: InsightSelfContent
}

export interface InsightSelf {
  gate: InsightSelfGate
  status: 'idle' | 'generating' | 'ready' | 'failed'
  updated_at: string | null
  error: string
  model_id: string
  versions: InsightSelfVersionSummary[]
  version_count: number
  /** 下一份新版本将使用的版本号（删除旧版后也不复用）。 */
  next_version_no: number
}

/* ================= 我的改变（最新一份个人变化分析） ================= */

export interface InsightSelfChangeTimelineItem {
  version_no: number
  stage: string
  note: string
}

export interface InsightSelfChangeTheme {
  title: string
  tag: string
  opening: string
  past: string
  turning: string
  now: string
  tension: string
  refs: string
}

export interface InsightSelfChangeNote {
  title: string
  text: string
}

export interface InsightSelfChangeVersionRef {
  version_no: number
  created_at: string
  model_id: string
  evidenced: number
  total: number
  docs: number
  reports: number
}

export interface InsightSelfChangeMatrixDim {
  name: string
  cells: string[]
  change: string
  change_kind: string
}

export interface InsightSelfChangeMatrixLayer {
  no: number
  name: string
  evidenced_from: number
  evidenced_to: number
  total: number
  dims: InsightSelfChangeMatrixDim[]
}

export interface InsightSelfChangeStructure {
  versions: InsightSelfChangeVersionRef[]
  layers: InsightSelfChangeMatrixLayer[]
  new_count: number
  loosening_count: number
  steady_count: number
  total_dims: number
}

export interface InsightSelfChangeContent {
  summary: string
  timeline: InsightSelfChangeTimelineItem[]
  themes: InsightSelfChangeTheme[]
  loosening: InsightSelfChangeNote[]
  stable: InsightSelfChangeNote[]
  origins: string[]
  next: InsightSelfChangeNote[]
  structure: InsightSelfChangeStructure
}

export interface InsightSelfChange {
  status: 'idle' | 'generating' | 'ready' | 'failed'
  content: InsightSelfChangeContent | null
  model_id: string
  version_nos: number[]
  versions: InsightSelfVersionSummary[]
  error: string
  created_at: string | null
  updated_at: string | null
  min_versions: number
}

/** 「我的改变」追问的一条会话消息。 */
export interface InsightSelfChangeMessage {
  id: string
  role: 'user' | 'assistant'
  content: string
  created_at: string
}

/** 导出层脱敏设置；只作用于复制 / 导出 / 存为文档。 */
export interface InsightPrivacy {
  persons: string[]
  organizations: string[]
  projects: string[]
  hide_evidence_quotes: boolean
}

export interface CreateThemePayload {
  name: string
  description: string
  sensitive: boolean
  instructions: string
  dimensions: InsightDimension[]
}

export interface StartRunPayload {
  sample: boolean
  max_docs: number
  folder_path?: string
  recent_days?: number
  /** 为 true 时证据抽取完成后直接生成报告，不再等待手动确认。 */
  skip_evidence_confirm?: boolean
}

/** 一次分析的范围筛选；零值表示全部归档。 */
export interface InsightScope {
  folder_path: string
  recent_days: number
}

export function listInsightThemes(): Promise<InsightThemeList> {
  return get<{ success: boolean; data: InsightThemeList }>(`${BASE}/themes`).then((r) => r.data)
}

export function createInsightTheme(payload: CreateThemePayload): Promise<InsightTheme> {
  return post<{ success: boolean; data: InsightTheme }>(`${BASE}/themes`, payload).then((r) => r.data)
}

export function updateInsightTheme(id: string, payload: CreateThemePayload): Promise<InsightTheme> {
  return put<{ success: boolean; data: InsightTheme }>(`${BASE}/themes/${id}`, payload).then((r) => r.data)
}

export function deleteInsightTheme(id: string): Promise<void> {
  return del<{ success: boolean }>(`${BASE}/themes/${id}`).then(() => undefined)
}

export function getInsightCheckup(
  themeId: string,
  scope?: Partial<InsightScope>,
): Promise<InsightCheckup> {
  const query = new URLSearchParams()
  if (scope?.folder_path) query.set('folder_path', scope.folder_path)
  if (scope?.recent_days) query.set('recent_days', String(scope.recent_days))
  const suffix = query.toString() ? `?${query.toString()}` : ''
  return get<{ success: boolean; data: InsightCheckup }>(
    `${BASE}/themes/${themeId}/checkup${suffix}`,
  ).then((r) => r.data)
}

export function listInsightReports(themeId: string): Promise<InsightReportSummary[]> {
  return get<{ success: boolean; data: InsightReportSummary[] }>(
    `${BASE}/themes/${themeId}/reports`,
  ).then((r) => r.data)
}

export function listInsightRuns(themeId: string): Promise<InsightRun[]> {
  return get<{ success: boolean; data: InsightRun[] }>(`${BASE}/themes/${themeId}/runs`).then(
    (r) => r.data,
  )
}

/** AI 辅助创建：一句需求 → 可编辑的主题草稿（不落库）。 */
export function suggestInsightTheme(requirement: string): Promise<CreateThemePayload> {
  return post<{ success: boolean; data: CreateThemePayload }>(`${BASE}/theme-suggest`, {
    requirement,
  }).then((r) => r.data)
}

export function startInsightRun(themeId: string, payload: StartRunPayload): Promise<InsightRun> {
  return post<{ success: boolean; data: InsightRun }>(`${BASE}/themes/${themeId}/runs`, payload).then(
    (r) => r.data,
  )
}

export function getInsightRun(runId: string): Promise<InsightRun> {
  return get<{ success: boolean; data: InsightRun }>(`${BASE}/runs/${runId}`).then((r) => r.data)
}

export function cancelInsightRun(runId: string): Promise<void> {
  return post<{ success: boolean }>(`${BASE}/runs/${runId}/cancel`).then(() => undefined)
}

/** 删除一次运行及其证据；报告保留可读。 */
export function deleteInsightRun(runId: string): Promise<void> {
  return del<{ success: boolean }>(`${BASE}/runs/${runId}`).then(() => undefined)
}

export function listInsightEvidence(
  runId: string,
): Promise<{ items: InsightEvidence[]; total: number; excluded: number }> {
  return get<{ success: boolean; data: { items: InsightEvidence[]; total: number; excluded: number } }>(
    `${BASE}/runs/${runId}/evidence`,
  ).then((r) => r.data)
}

export function excludeInsightEvidence(runId: string, ids: string[], excluded: boolean): Promise<void> {
  return post<{ success: boolean }>(`${BASE}/runs/${runId}/evidence/exclude`, { ids, excluded }).then(
    () => undefined,
  )
}

export function confirmInsightRun(runId: string): Promise<void> {
  return post<{ success: boolean }>(`${BASE}/runs/${runId}/confirm`).then(() => undefined)
}

export function getInsightReport(reportId: string): Promise<InsightReportDetail> {
  return get<{ success: boolean; data: InsightReportDetail }>(`${BASE}/reports/${reportId}`).then(
    (r) => r.data,
  )
}

export function deleteInsightReport(reportId: string): Promise<void> {
  return del<{ success: boolean }>(`${BASE}/reports/${reportId}`).then(() => undefined)
}

export function listInsightReportMessages(reportId: string): Promise<InsightReportMessage[]> {
  return get<{ success: boolean; data: { items: InsightReportMessage[] } }>(
    `${BASE}/reports/${reportId}/messages`,
  ).then((r) => r.data.items ?? [])
}

/** 报告追问：服务端只使用这份报告与它的证据集作答。 */
export function askInsightReport(reportId: string, question: string): Promise<string> {
  return post<{ success: boolean; data: { answer: string } }>(`${BASE}/reports/${reportId}/ask`, {
    question,
  }).then((r) => r.data.answer)
}

export function getInsightSelf(): Promise<InsightSelf> {
  return get<{ success: boolean; data: InsightSelf }>(`${BASE}/self`).then((r) => r.data)
}

export function generateInsightSelf(): Promise<void> {
  return post<{ success: boolean }>(`${BASE}/self/generate`).then(() => undefined)
}

export function getInsightSelfVersion(id: string): Promise<InsightSelfVersionDetail> {
  return get<{ success: boolean; data: InsightSelfVersionDetail }>(
    `${BASE}/self/versions/${id}`,
  ).then((r) => r.data)
}

/** 删除单个历史版本及其追问记录；不影响其他版本编号。 */
export function deleteInsightSelfVersion(id: string): Promise<void> {
  return del<{ success: boolean }>(`${BASE}/self/versions/${id}`).then(() => undefined)
}

export function listInsightSelfMessages(versionId: string): Promise<InsightSelfMessage[]> {
  return get<{ success: boolean; data: { items: InsightSelfMessage[] } }>(
    `${BASE}/self/versions/${versionId}/messages`,
  ).then((r) => r.data.items ?? [])
}

/** 自我洞悉追问：服务端只使用这一版说明书与它引用的报告摘要作答。 */
export function askInsightSelf(versionId: string, question: string): Promise<string> {
  return post<{ success: boolean; data: { answer: string } }>(
    `${BASE}/self/versions/${versionId}/ask`,
    { question },
  ).then((r) => r.data.answer)
}

export function getInsightSelfChange(): Promise<InsightSelfChange> {
  return get<{ success: boolean; data: InsightSelfChange }>(`${BASE}/self/change`).then(
    (r) => r.data,
  )
}

/** 生成「我的改变」：覆盖上一份分析与追问记录，异步生成需轮询 getInsightSelfChange。 */
export function generateInsightSelfChange(versionIds: string[]): Promise<void> {
  return post<{ success: boolean }>(`${BASE}/self/change/generate`, {
    version_ids: versionIds,
  }).then(() => undefined)
}

export function listInsightSelfChangeMessages(): Promise<InsightSelfChangeMessage[]> {
  return get<{ success: boolean; data: { items: InsightSelfChangeMessage[] } }>(
    `${BASE}/self/change/messages`,
  ).then((r) => r.data.items ?? [])
}

/** 变化分析追问：服务端只使用本次分析报告与它引用的版本说明书作答。 */
export function askInsightSelfChange(question: string): Promise<string> {
  return post<{ success: boolean; data: { answer: string } }>(`${BASE}/self/change/ask`, {
    question,
  }).then((r) => r.data.answer)
}

export function getInsightPrivacy(): Promise<InsightPrivacy> {
  return get<{ success: boolean; data: InsightPrivacy }>(`${BASE}/privacy`).then((r) => r.data)
}

export function updateInsightPrivacy(payload: InsightPrivacy): Promise<InsightPrivacy> {
  return put<{ success: boolean; data: InsightPrivacy }>(`${BASE}/privacy`, payload).then(
    (r) => r.data,
  )
}

/* ================= 个性探索 ================= */

export type ExploreIntent = 'interest' | 'growth' | 'both'
export type ExploreSourceKind = 'builtin' | 'ai' | 'custom'
export type ExploreResultStatus = 'generating' | 'ready' | 'failed' | 'cancelled'

export interface ExploreRef {
  label: string
  kind: 'profile' | 'report' | 'self'
}

export interface ExploreSource {
  title: string
  url: string
  domain: string
  date: string
}

export interface ExploreItem {
  name: string
  cat: string
  why: string
  /** 兴趣向：与你的关联 */
  link?: string
  /** 成长向：对应短板依据 */
  gap?: string
  /** 成长向：门槛 低/中/高 */
  level?: string
  /** 成长向：最小起步动作 */
  step?: string
  source?: ExploreSource | null
}

export interface ExploreGroup {
  key: 'interest' | 'growth'
  title: string
  items: ExploreItem[]
}

export interface ExploreContent {
  interpretation: string
  refs: ExploreRef[]
  groups: ExploreGroup[]
  tips: string[]
  warnings: string[]
  resistance: string[]
  queries: string[]
  count: number
}

export interface ExploreSnapshot {
  reports_completed: number
  reports_total: number
  self_ready: boolean
  self_updated_at: string
  profile_dims: number
  fingerprint: string
}

export interface ExploreCompleteness {
  reports_completed: number
  reports_total: number
  self_ready: boolean
  self_updated_at: string | null
  profile_dims: number
  can_generate: boolean
}

export interface ExploreResultSummary {
  id: string
  direction_id: string
  status: ExploreResultStatus
  stage: string
  progress: number
  web: boolean
  error: string
  count: number
  queries: string[]
  created_at: string
  finished_at: string | null
  stale: boolean
  stale_reason: string
}

export interface ExploreResultView extends ExploreResultSummary {
  content: ExploreContent | null
  snapshot: ExploreSnapshot | null
}

export interface ExploreDirection {
  id: string
  name: string
  description: string
  intent: ExploreIntent
  source: ExploreSourceKind
  created_at: string
  updated_at: string
  results_count: number
  latest: ExploreResultSummary | null
}

export interface ExploreOverview {
  completeness: ExploreCompleteness
  directions: ExploreDirection[]
}

export interface ExploreCandidate {
  name: string
  intent: ExploreIntent
  description: string
  reason: string
  refs: string[]
}

export interface ExploreDirectionPayload {
  name: string
  description: string
  intent: ExploreIntent
}

export function getExploreOverview(): Promise<ExploreOverview> {
  return get<{ success: boolean; data: ExploreOverview }>(`${BASE}/explore/overview`).then((r) => r.data)
}

export function createExploreDirection(payload: ExploreDirectionPayload): Promise<ExploreDirection> {
  return post<{ success: boolean; data: ExploreDirection }>(
    `${BASE}/explore/directions`,
    payload,
  ).then((r) => r.data)
}

export function updateExploreDirection(
  id: string,
  payload: ExploreDirectionPayload,
): Promise<ExploreDirection> {
  return put<{ success: boolean; data: ExploreDirection }>(
    `${BASE}/explore/directions/${id}`,
    payload,
  ).then((r) => r.data)
}

export function deleteExploreDirection(id: string): Promise<void> {
  return del<{ success: boolean }>(`${BASE}/explore/directions/${id}`).then(() => undefined)
}

export function restoreBuiltinExploreDirections(): Promise<ExploreOverview> {
  return post<{ success: boolean; data: ExploreOverview }>(
    `${BASE}/explore/directions/restore-builtin`,
  ).then((r) => r.data)
}

export function listExploreResults(directionId: string): Promise<ExploreResultSummary[]> {
  return get<{ success: boolean; data: ExploreResultSummary[] }>(
    `${BASE}/explore/directions/${directionId}/results`,
  ).then((r) => r.data)
}

/** 生成探索结果：返回生成中的任务，前端轮询 getExploreResult 直到结束。 */
export function generateExplore(directionId: string, web: boolean): Promise<ExploreResultView> {
  return post<{ success: boolean; data: ExploreResultView }>(
    `${BASE}/explore/directions/${directionId}/generate`,
    { web },
  ).then((r) => r.data)
}

export function getExploreResult(resultId: string): Promise<ExploreResultView> {
  return get<{ success: boolean; data: ExploreResultView }>(
    `${BASE}/explore/results/${resultId}`,
  ).then((r) => r.data)
}

export function cancelExploreResult(resultId: string): Promise<void> {
  return post<{ success: boolean }>(`${BASE}/explore/results/${resultId}/cancel`).then(() => undefined)
}

export function deleteExploreResult(resultId: string): Promise<void> {
  return del<{ success: boolean }>(`${BASE}/explore/results/${resultId}`).then(() => undefined)
}

export function suggestExploreDirections(scope: ExploreIntent): Promise<ExploreCandidate[]> {
  return post<{ success: boolean; data: { candidates: ExploreCandidate[] } }>(
    `${BASE}/explore/suggest`,
    { scope },
  ).then((r) => r.data.candidates ?? [])
}
