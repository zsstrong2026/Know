import { get, post, patch, del, postUpload } from '@/utils/request'
import type {
  CompileAsset,
  CompileAssetDetail,
  CompileAssetRevision,
  CompileEntity,
  CompileGraphResponse,
  CompileInstanceFilter,
  CompileInstanceListResponse,
  CompileRelation,
  CompileQualityReport,
  CompileRun,
  CompileSchema,
  CompileSkill,
  CompileSource,
  CompileSourceSyncResult,
  CompileInstanceEvidence,
  CompileParsedFile,
  CompilePublishedAssetInfo,
  CompileSpace,
  CompileSpaceShareListResponse,
  CompileSkillInstallResponse,
  CompileSkillStatus,
  CompileTemplateListResponse,
  CreateCompileSpaceFromTemplateResult,
  ShareCompileSpaceResult,
  SyncCompileGraphResponse,
  MergeCompileEntitiesResult,
  SplitCompileEntityResult,
  CompileMetricsResponse,
  CompileOfficialSkillListResponse,
} from './types'

export function listCompileSpaces() {
  return get<{ spaces: CompileSpace[] }>('/api/v1/compile/spaces')
}

export function createCompileSpace(data: {
  name: string
  description?: string
  visibility?: 'workspace' | 'private'
  default_model_id?: string
  auto_approve_enabled?: boolean
  auto_approve_threshold?: number
}) {
  return post<CompileSpace>('/api/v1/compile/spaces', data)
}

export function getCompileSpace(id: string) {
  return get<CompileSpace>(`/api/v1/compile/spaces/${encodeURIComponent(id)}`)
}

export function updateCompileSpace(
  id: string,
  data: Partial<
    Pick<
      CompileSpace,
      | 'name'
      | 'description'
      | 'visibility'
      | 'default_model_id'
      | 'auto_approve_enabled'
      | 'auto_approve_threshold'
    >
  >,
) {
  return patch<CompileSpace>(`/api/v1/compile/spaces/${encodeURIComponent(id)}`, data)
}

export function deleteCompileSpace(id: string) {
  return del<void>(`/api/v1/compile/spaces/${encodeURIComponent(id)}`)
}

export function listCompileSources(spaceId: string) {
  return get<{ sources: CompileSource[] }>(
    `/api/v1/compile/spaces/${encodeURIComponent(spaceId)}/sources`,
  )
}

export function addCompileSource(
  spaceId: string,
  data: {
    kb_id: string
    scope_type: 'kb' | 'folder' | 'knowledge' | 'wiki'
    scope_ids?: string[]
    mode?: 'once' | 'continuous'
  },
) {
  return post<CompileSource>(
    `/api/v1/compile/spaces/${encodeURIComponent(spaceId)}/sources`,
    data,
  )
}

export function removeCompileSource(sourceId: string) {
  return del<void>(`/api/v1/compile/sources/${encodeURIComponent(sourceId)}`)
}

/** 按水位扫描来源变更并触发增量构建 */
export function syncCompileSource(sourceId: string, assetId?: string) {
  return post<CompileSourceSyncResult>(
    `/api/v1/compile/sources/${encodeURIComponent(sourceId)}/sync`,
    assetId ? { asset_id: assetId } : {},
  )
}

/** 合并两条同类型实体到 target */
export function mergeCompileEntities(
  assetId: string,
  data: { source_entity_id: string; target_entity_id: string },
) {
  return post<MergeCompileEntitiesResult>(
    `/api/v1/compile/assets/${encodeURIComponent(assetId)}/merge`,
    data,
  )
}

/** 从原实体拆分出新实体 */
export function splitCompileEntity(
  assetId: string,
  data: {
    entity_id: string
    name: string
    entity_type?: string
    properties?: Record<string, unknown>
    relation_ids?: string[]
  },
) {
  return post<SplitCompileEntityResult>(
    `/api/v1/compile/assets/${encodeURIComponent(assetId)}/split`,
    data,
  )
}

export function createCompileRun(
  spaceId: string,
  data: {
    type: 'plan' | 'build'
    template?: string
    prompt?: string
    input_schema?: unknown
    target_asset_id?: string
    model_id?: string
    /** @ 引用的来源 ID；为空表示使用空间全部引用知识 */
    source_ids?: string[]
    /** 会话中调用的 Skill（官方 Skill 或工作区技能目录 ID） */
    skill_ids?: string[]
  },
) {
  return post<CompileRun>(`/api/v1/compile/spaces/${encodeURIComponent(spaceId)}/runs`, data)
}

export function getCompileRun(runId: string) {
  return get<CompileRun>(`/api/v1/compile/runs/${encodeURIComponent(runId)}`)
}

export function cancelCompileRun(runId: string) {
  return post<void>(`/api/v1/compile/runs/${encodeURIComponent(runId)}/cancel`)
}

export function listCompileAssets(spaceId: string) {
  return get<{ assets: CompileAsset[] }>(
    `/api/v1/compile/spaces/${encodeURIComponent(spaceId)}/assets`,
  )
}

export function getCompileAsset(assetId: string) {
  return get<CompileAssetDetail>(`/api/v1/compile/assets/${encodeURIComponent(assetId)}`)
}

export function updateCompileAssetDraft(assetId: string, schema: CompileSchema) {
  return patch<CompileAsset>(`/api/v1/compile/assets/${encodeURIComponent(assetId)}`, {
    properties: schema,
  })
}

export function deleteCompileAsset(assetId: string) {
  return del<void>(`/api/v1/compile/assets/${encodeURIComponent(assetId)}`)
}

export function publishCompileAsset(
  assetId: string,
  data: { change_summary?: string; target_asset_id?: string; instance_asset_name?: string } = {},
) {
  return post<CompileAsset>(`/api/v1/compile/assets/${encodeURIComponent(assetId)}/publish`, data)
}

export function offlineCompileAsset(assetId: string) {
  return post<CompileAsset>(`/api/v1/compile/assets/${encodeURIComponent(assetId)}/offline`)
}

export function listCompileRevisions(assetId: string) {
  return get<{ revisions: CompileAssetRevision[] }>(
    `/api/v1/compile/assets/${encodeURIComponent(assetId)}/revisions`,
  )
}

export function revertCompileAsset(assetId: string, version: number) {
  return post<CompileAsset>(`/api/v1/compile/assets/${encodeURIComponent(assetId)}/revert`, {
    version,
  })
}

function buildFilterQuery(filter: CompileInstanceFilter = {}) {
  const query: Record<string, string | number> = {}
  if (filter.entity_type) query.entity_type = filter.entity_type
  if (filter.relation_type) query.relation_type = filter.relation_type
  if (filter.status) query.status = filter.status
  if (filter.query) query.query = filter.query
  if (filter.source_doc_id) query.source_doc_id = filter.source_doc_id
  if (filter.page) query.page = filter.page
  if (filter.page_size) query.page_size = filter.page_size
  return query
}

export function listCompileEntities(assetId: string, filter: CompileInstanceFilter = {}) {
  return get<CompileInstanceListResponse<CompileEntity>>(
    `/api/v1/compile/assets/${encodeURIComponent(assetId)}/entities`,
    { params: buildFilterQuery(filter) },
  )
}

/** 图谱探索视图：返回资产工作区的节点、边与属性 */
export function getCompileGraph(assetId: string, params: { status?: string; limit?: number } = {}) {
  const query: Record<string, string | number> = {}
  if (params.status) query.status = params.status
  if (params.limit) query.limit = params.limit
  return get<CompileGraphResponse>(`/api/v1/compile/assets/${encodeURIComponent(assetId)}/graph`, {
    params: query,
  })
}

export function listCompileRelations(assetId: string, filter: CompileInstanceFilter = {}) {
  return get<CompileInstanceListResponse<CompileRelation>>(
    `/api/v1/compile/assets/${encodeURIComponent(assetId)}/relations`,
    { params: buildFilterQuery(filter) },
  )
}

export function updateCompileEntityDraft(entityId: string, properties: Record<string, unknown>) {
  return patch<CompileEntity>(`/api/v1/compile/entities/${encodeURIComponent(entityId)}`, {
    properties,
  })
}

export function updateCompileRelationDraft(
  relationId: string,
  properties: Record<string, unknown>,
) {
  return patch<CompileRelation>(`/api/v1/compile/relations/${encodeURIComponent(relationId)}`, {
    properties,
  })
}

export function reviewCompileInstances(
  assetId: string,
  data: {
    kind: 'entity' | 'relation'
    decision: 'approved' | 'rejected'
    ids?: string[]
    all?: boolean
    filter?: CompileInstanceFilter
  },
) {
  return post<{ reviewed: number }>(
    `/api/v1/compile/assets/${encodeURIComponent(assetId)}/review`,
    data,
  )
}

export async function downloadCompileExport(assetId: string, format: 'zip' | 'json' | 'yaml' | 'ttl') {
  const blob = await get<Blob>(`/api/v1/compile/assets/${encodeURIComponent(assetId)}/export`, {
    params: { format },
    responseType: 'blob',
  })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `compile-asset-${assetId}.${format}`
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  URL.revokeObjectURL(url)
}

/** 已发布资产查询（Agent / MCP / REST 共用） */
export function queryCompileAsset(assetId: string, data: Record<string, unknown>) {
  return post<Record<string, unknown>>(
    `/api/v1/compile/assets/${encodeURIComponent(assetId)}/query`,
    data,
  )
}

export function listCompileSkills(spaceId: string) {
  return get<{ skills: CompileSkill[] }>(
    `/api/v1/compile/spaces/${encodeURIComponent(spaceId)}/skills`,
  )
}

export function generateCompileSkill(
  spaceId: string,
  assetId: string,
  mode: 'embedded' | 'query_only' = 'embedded',
) {
  return post<CompileSkill>(`/api/v1/compile/spaces/${encodeURIComponent(spaceId)}/skills`, {
    asset_id: assetId,
    mode,
  })
}

/** 内置行业模板列表（P2-A） */
export function listCompileTemplates() {
  return get<CompileTemplateListResponse>('/api/v1/compile/templates')
}

/** 内置官方 Skill 列表（编译模板 + 行业模板） */
export function listCompileOfficialSkills() {
  return get<CompileOfficialSkillListResponse>('/api/v1/compile/official-skills')
}

/** 按行业模板一键创建空间并生成初始 Schema 草稿（P2-A） */
export function createCompileSpaceFromTemplate(
  templateId: string,
  data: { name?: string; description?: string; visibility?: 'workspace' | 'private' } = {},
) {
  return post<CreateCompileSpaceFromTemplateResult>(
    `/api/v1/compile/templates/${encodeURIComponent(templateId)}/spaces`,
    data,
  )
}

/** 全局可见的已发布编译资产（带空间名），供 SOP / 会议 / 工作台引用入口（P3） */
export function listCompilePublishedAssets(kind?: string) {
  return get<{ assets: CompilePublishedAssetInfo[] }>('/api/v1/compile/published-assets', {
    params: kind ? { kind } : {},
  })
}

/** 解析上传的提示词 / Schema 辅助文件（最多 5 个，单个 ≤ 20MB，P3） */
export async function parseCompileFiles(files: File[]) {
  const form = new FormData()
  files.forEach((file) => form.append('files', file))
  const resp: any = await postUpload('/api/v1/compile/files/parse', form)
  return (resp?.data ?? resp) as { files: CompileParsedFile[] }
}

/** 实例证据与冲突候选（P3） */
export function getCompileInstanceEvidence(assetId: string, kind: 'entity' | 'relation', instanceId: string) {
  return get<CompileInstanceEvidence>(
    `/api/v1/compile/assets/${encodeURIComponent(assetId)}/instances/${kind}/${encodeURIComponent(instanceId)}/evidence`,
  )
}

/** 编译 Skill 在各沙箱的安装状态（P3） */
export function getCompileSkillStatus(skillId: string) {
  return get<CompileSkillStatus>(
    `/api/v1/compile/skills/${encodeURIComponent(skillId)}/status`,
  )
}

/** 把已发布的编译图谱实例同步到 Neo4j，供 GraphRAG 检索（P2-C） */
export function syncCompileAssetNeo4j(assetId: string) {
  return post<SyncCompileGraphResponse>(
    `/api/v1/compile/assets/${encodeURIComponent(assetId)}/sync-neo4j`,
  )
}

/** 资产质量报告：关键指标与低质量实例清单（P2-A） */
export function getCompileQualityReport(
  assetId: string,
  params: { low_confidence_threshold?: number; limit?: number } = {},
) {
  const query: Record<string, string | number> = {}
  if (params.low_confidence_threshold) query.low_confidence_threshold = params.low_confidence_threshold
  if (params.limit) query.limit = params.limit
  return get<CompileQualityReport>(
    `/api/v1/compile/assets/${encodeURIComponent(assetId)}/quality-report`,
    { params: query },
  )
}

/** 列出编译空间的组织共享配置（P2-B） */
export function listCompileSpaceShares(spaceId: string) {
  return get<CompileSpaceShareListResponse>(
    `/api/v1/compile/spaces/${encodeURIComponent(spaceId)}/shares`,
  )
}

/** 把编译空间共享到组织（只读已发布资产） */
export function shareCompileSpace(spaceId: string, organizationId: string) {
  return post<ShareCompileSpaceResult>(
    `/api/v1/compile/spaces/${encodeURIComponent(spaceId)}/shares`,
    { organization_id: organizationId, permission: 'viewer' },
  )
}

/** 取消编译空间到组织的共享 */
export function removeCompileSpaceShare(spaceId: string, shareId: string) {
  return del<void>(
    `/api/v1/compile/spaces/${encodeURIComponent(spaceId)}/shares/${encodeURIComponent(shareId)}`,
  )
}

/** 把编译轻量 Skill 安装到沙箱配置（P2-B，复用现有技能安装链路） */
export function installCompileSkill(skillId: string, sandboxConfigIds: string[]) {
  return post<CompileSkillInstallResponse>(
    `/api/v1/compile/skills/${encodeURIComponent(skillId)}/install`,
    { sandbox_config_ids: sandboxConfigIds },
  )
}

export async function downloadCompileSkill(skillId: string, name: string) {
  const blob = await get<Blob>(
    `/api/v1/compile/skills/${encodeURIComponent(skillId)}/download`,
    { responseType: 'blob' },
  )
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `${name || 'compile-skill'}.zip`
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  URL.revokeObjectURL(url)
}

/** 获取编译消费效果指标（P4-C） */
export function getCompileMetrics(params: {
  space_id?: string
  asset_kind?: string
  source?: string
  days?: number
}) {
  const qs = new URLSearchParams()
  if (params.space_id) qs.set('space_id', params.space_id)
  if (params.asset_kind) qs.set('asset_kind', params.asset_kind)
  if (params.source) qs.set('source', params.source)
  if (params.days) qs.set('days', String(params.days))
  const suffix = qs.toString()
  return get<CompileMetricsResponse>(`/api/v1/compile/metrics${suffix ? `?${suffix}` : ''}`)
}
