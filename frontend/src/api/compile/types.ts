export interface CompileSpace {
  id: string
  tenant_id: number
  name: string
  description: string
  visibility: 'workspace' | 'private'
  default_model_id: string
  /** 高置信度自动通过开关，默认关闭 */
  auto_approve_enabled: boolean
  /** 自动通过置信度阈值，仅开关开启时生效 */
  auto_approve_threshold: number
  created_by: string
  created_at: string
  updated_at: string
  /** 组织共享只读空间元信息（仅共享接收方返回） */
  shared?: boolean
  source_tenant_id?: number
  permission?: string
  organization_id?: string
  organization_name?: string
  source_count?: number
  asset_count?: number
  /** 更新空间响应：本次自动通过回扫命中的实例数（仅 UpdateSpace 返回） */
  auto_approved_count?: number
}

export interface CompileSpaceShare {
  id: string
  tenant_id: number
  space_id: string
  organization_id: string
  shared_by_user_id: string
  permission: 'viewer' | string
  created_at: string
  updated_at: string
  space_name?: string
  organization_name?: string
}

export interface CompileSpaceShareListResponse {
  shares: CompileSpaceShare[]
}

export interface ShareCompileSpaceResult {
  share: CompileSpaceShare
}

export interface CompileSkillInstallResponse {
  skill_id: string
  catalog_id: string
  success: boolean
  installs: Record<string, string>
  errors?: Record<string, string>
  started: string[]
  failed?: string[]
  rollback_note?: string
}

/** 编译图谱同步到 Neo4j 的结果（P2-C） */
export interface SyncCompileGraphResponse {
  asset_id: string
  synced: boolean
  nodes: number
  relations: number
  knowledge_bases: string[]
  synced_at: string
}

/** 全局已发布资产引用项（P3） */
export interface CompilePublishedAssetInfo {
  asset: CompileAsset
  space_name: string
}

/** 上传文件解析结果（P3） */
export interface CompileParsedFile {
  name: string
  kind: 'schema' | 'text' | string
  text?: string
  error?: string
}

/** 实例证据与冲突候选（P3） */
export interface CompileEvidenceChunk {
  chunk_id: string
  knowledge_id?: string
  knowledge_title?: string
  content: string
  start_at?: number
  end_at?: number
  source: 'chunk' | 'wiki' | string
  wiki_slug?: string
  wiki_version?: number
}

export interface CompileInstanceEvidence {
  asset_id: string
  kind: 'entity' | 'relation' | string
  instance_id: string
  name: string
  type: string
  confidence: number
  review_status: string
  source_refs: string[]
  chunk_refs: string[]
  conflicts?: CompileConflict[]
  chunks: CompileEvidenceChunk[]
  missing_chunks?: string[]
}

/** 编译 Skill 安装状态（P3） */
export interface CompileSkillInstallation {
  skill_id: string
  sandbox_config_id: string
  sandbox_config_name?: string
  sandbox_type?: string
  status: string
  enabled: boolean
  error?: string
  version?: string
  served_version?: string
  updated_at: string
}

export interface CompileSkillStatus {
  skill_id: string
  catalog_id: string
  installations: CompileSkillInstallation[]
}

export interface CompileSource {
  id: string
  tenant_id: number
  space_id: string
  mode: 'once' | 'continuous' | string
  kb_id: string
  scope_type: 'kb' | 'folder' | 'knowledge' | 'wiki'
  scope_ids: string[]
  status: string
  last_synced_at?: string | null
  created_at: string
  updated_at: string
}

export interface CompileSourceSyncResult {
  source_id: string
  asset_id: string
  mode: string
  added: number
  updated: number
  changed: number
  doc_ids?: string[]
  run?: CompileRun
  already_running?: boolean
  message?: string
}

export interface MergeCompileEntitiesResult {
  entity: CompileEntity
  moved_relations: number
  merged_relations: number
}

export interface SplitCompileEntityResult {
  entity: CompileEntity
  relations?: CompileRelation[]
}

export interface CompileProgress {
  stage: string
  total: number
  done: number
  failed: number
  current_step?: string
  completed_docs?: string[]
}

export interface CompileRun {
  id: string
  tenant_id: number
  space_id: string
  type: 'plan' | 'build'
  template: string
  prompt: string
  target_asset_id: string
  model_id: string
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled'
  progress?: CompileProgress
  error: string
  created_by: string
  created_at: string
  updated_at: string
  started_at?: string
  finished_at?: string
}

export interface CompileAttributeSchema {
  name: string
  label?: string
  type: string
  required?: boolean
  enum?: string[]
  description?: string
}

export interface CompileObjectSchema {
  name: string
  label?: string
  description?: string
  attributes?: CompileAttributeSchema[]
}

export interface CompileRelationSchema {
  name: string
  label?: string
  from: string
  to: string
  cardinality?: string
  description?: string
}

export interface CompileSchema {
  objects: CompileObjectSchema[]
  relations: CompileRelationSchema[]
}

export interface CompileConflictCandidate {
  value: unknown
  evidence_count: number
  confidence: number
  source_refs?: string[]
  chunk_refs?: string[]
}

export interface CompileConflict {
  attribute: string
  chosen?: unknown
  candidates?: CompileConflictCandidate[]
}

export interface CompileAsset {
  id: string
  tenant_id: number
  space_id: string
  kind: 'ontology_schema' | 'ontology' | 'knowledge_graph'
  schema_asset_id: string
  name: string
  description: string
  status: 'draft' | 'published' | 'offline'
  current_version: number
  content?: unknown
  stats?: Record<string, unknown>
  source_refs: string[]
  source_state?: CompileSourceState
  published_at?: string
  created_by: string
  created_at: string
  updated_at: string
}

export interface CompileSourceState {
  missing_docs?: string[]
  updated_docs?: string[]
  checked_at?: string
}

export interface CompileAssetRevision {
  id: string
  tenant_id: number
  asset_id: string
  version: number
  content?: unknown
  change_summary: string
  created_by: string
  created_at: string
}

export interface CompileAssetDetail {
  asset: CompileAsset
  revisions?: CompileAssetRevision[]
  schema?: CompileSchema
}

/** 轻量 Skill 指令包记录（仅含 SKILL.md，说明如何调用编译 MCP / REST 工具） */
export interface CompileSkill {
  id: string
  tenant_id: number
  space_id: string
  asset_id: string
  catalog_id: string
  name: string
  description: string
  created_by: string
  created_at: string
  updated_at: string
}

export interface CompileQueryRequest {
  entity_type?: string
  relation_type?: string
  query?: string
  entity_keys?: string[]
  limit?: number
  include_schema?: boolean
}

export interface CompileEntity {
  id: string
  tenant_id: number
  asset_id: string
  stable_key: string
  entity_type: string
  name: string
  label: string
  aliases: string[]
  properties: Record<string, unknown>
  draft_properties?: Record<string, unknown> | null
  conflicts?: CompileConflict[]
  quality_flags?: string[]
  source_refs: string[]
  chunk_refs: string[]
  confidence: number
  review_status: 'pending' | 'approved' | 'rejected'
  review_note: string
  created_at: string
  updated_at: string
}

export interface CompileRelation {
  id: string
  tenant_id: number
  asset_id: string
  stable_key: string
  relation_type: string
  name: string
  label: string
  source_entity_id: string
  target_entity_id: string
  properties: Record<string, unknown>
  draft_properties?: Record<string, unknown> | null
  conflicts?: CompileConflict[]
  quality_flags?: string[]
  source_refs: string[]
  chunk_refs: string[]
  confidence: number
  review_status: 'pending' | 'approved' | 'rejected'
  review_note: string
  created_at: string
  updated_at: string
}

export interface CompileInstanceListResponse<T> {
  items: T[]
  total: number
  page: number
  page_size: number
}

export interface CompileInstanceFilter {
  entity_type?: string
  relation_type?: string
  status?: string
  query?: string
  source_doc_id?: string
  page?: number
  page_size?: number
}

/** 图谱探索视图数据（P1-C） */
export interface CompileGraphNode {
  id: string
  stable_key: string
  entity_type: string
  name: string
  label: string
  properties: Record<string, unknown>
  quality_flags?: string[]
  review_status: 'pending' | 'approved' | 'rejected' | string
  confidence: number
  degree: number
}

export interface CompileGraphEdge {
  id: string
  stable_key: string
  relation_type: string
  name: string
  label: string
  source: string
  target: string
  properties: Record<string, unknown>
  review_status: string
  confidence: number
}

export interface CompileGraphResponse {
  asset_id: string
  asset_name: string
  asset_kind: string
  nodes: CompileGraphNode[]
  edges: CompileGraphEdge[]
  total_nodes: number
  total_edges: number
}

/** 资产质量报告（P2-A） */
export interface CompileQualityIssue {
  kind: 'entity' | 'relation' | string
  id: string
  type: string
  name: string
  confidence: number
  review_status: string
  quality_flags?: string[]
  conflicts: number
  has_evidence: boolean
  reasons: string[]
}

export interface CompileQualityReport {
  asset_id: string
  asset_name: string
  asset_kind: string
  asset_status: string
  current_version: number
  generated_at: string
  entity_total: number
  entity_pending: number
  entity_approved: number
  entity_rejected: number
  relation_total: number
  relation_pending: number
  relation_approved: number
  relation_rejected: number
  review_progress: number
  evidence_covered: number
  evidence_coverage: number
  average_confidence: number
  low_confidence_count: number
  conflict_count: number
  flagged_count: number
  quality_flag_counts?: Record<string, number>
  schema_covered_docs: number
  schema_total_docs: number
  schema_coverage: number
  schema_objects?: number
  schema_relations?: number
  missing_docs: number
  updated_docs: number
  low_confidence_threshold: number
  issue_total: number
  issues: CompileQualityIssue[]
}

/** 行业模板（P2-A） */
export interface CompileTemplateInfo {
  id: string
  name: string
  description: string
  scenario: string
  goal: string
  schema: CompileSchema
}

export interface CompileTemplateListResponse {
  templates: CompileTemplateInfo[]
}

/** 内置官方 Skill：在编译会话中可调用，指令注入编译提示词 */
export interface CompileOfficialSkill {
  id: string
  name: string
  template: 'ontology' | 'graph' | string
  description: string
  usage: string
  recommended_prompt?: string
  instructions?: string
  schema?: CompileSchema | null
}

export interface CompileOfficialSkillListResponse {
  skills: CompileOfficialSkill[]
}

export interface CreateCompileSpaceFromTemplateResult {
  space: CompileSpace
  asset: CompileAsset
  template: CompileTemplateInfo
}

/** 编译消费效果指标（P4-C） */
export interface CompileSourceMetrics {
  source: string
  query_count: number
  success_rate: number
  no_result_rate: number
  avg_latency_ms: number
}

export interface CompileToolMetrics {
  tool_name: string
  calls: number
  success_count: number
  success_rate: number
  hit_count: number
  avg_latency_ms: number
}

export interface CompileMetricsTrendPoint {
  date: string
  queries: number
  no_result: number
  avg_latency_ms: number
  agent_turns: number
  cited_turns: number
}

export interface CompileAssetMetrics {
  asset_id: string
  asset_name: string
  asset_kind: string
  space_id: string
  query_count: number
  success_rate: number
  no_result_rate: number
  avg_latency_ms: number
}

export interface CompileQualitySummary {
  asset_count: number
  total_instances: number
  low_quality_instances: number
  low_quality_rate: number
  conflict_count: number
  evidence_covered: number
  evidence_coverage: number
  average_confidence: number
  flagged_count: number
}

export interface CompileMetricsResponse {
  generated_at: string
  window_days: number
  window_start: string
  window_end: string
  query_count: number
  success_rate: number
  no_result_rate: number
  avg_latency_ms: number
  by_source: CompileSourceMetrics[]
  by_tool: CompileToolMetrics[]
  trend: CompileMetricsTrendPoint[]
  top_assets: CompileAssetMetrics[]
  agent_turns: number
  agent_hit_turns: number
  agent_cited_turns: number
  agent_no_citation_turns: number
  agent_citation_rate: number
  quality?: CompileQualitySummary
}
