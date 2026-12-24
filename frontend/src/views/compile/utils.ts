import type {
  CompileAsset,
  CompileConflict,
  CompileEntity,
  CompileRelation,
  CompileSchema,
} from '@/api/compile/types'

/** 审阅状态：后端用 approved，界面按原型统一展示为 passed（已通过） */
export type ReviewState = 'pending' | 'passed' | 'rejected'

export interface ReviewInstance {
  id: string
  kind: 'entity' | 'relation'
  name: string
  type: string
  label: string
  confidence: number
  state: ReviewState
  properties: Record<string, unknown>
  draftProperties?: Record<string, unknown> | null
  sourceRefs: string[]
  chunkRefs: string[]
  conflicts: CompileConflict[]
  qualityFlags: string[]
  relation?: CompileRelation
}

export const STATE_LABEL: Record<ReviewState, string> = {
  pending: '待审阅',
  passed: '已通过',
  rejected: '已驳回',
}

export const mapReviewState = (raw?: string): ReviewState => {
  if (raw === 'approved' || raw === 'passed') return 'passed'
  if (raw === 'rejected') return 'rejected'
  return 'pending'
}

/** 界面状态转后端筛选 / 审阅参数 */
export const apiReviewStatus = (state: ReviewState) => (state === 'passed' ? 'approved' : state)

export const normalizeEntity = (entity: CompileEntity): ReviewInstance => ({
  id: entity.id,
  kind: 'entity',
  name: entity.name || '未命名实体',
  type: entity.entity_type || '未分类',
  label: entity.label || '',
  confidence: Number(entity.confidence ?? 0),
  state: mapReviewState(entity.review_status),
  properties: entity.properties || {},
  draftProperties: entity.draft_properties || null,
  sourceRefs: entity.source_refs || [],
  chunkRefs: entity.chunk_refs || [],
  conflicts: entity.conflicts || [],
  qualityFlags: entity.quality_flags || [],
})

export const normalizeRelation = (
  relation: CompileRelation,
  entityMap?: Map<string, { name: string; type: string }>,
): ReviewInstance => {
  const from = entityMap?.get(relation.source_entity_id)
  const to = entityMap?.get(relation.target_entity_id)
  const props: Record<string, unknown> = { ...(relation.properties || {}) }
  // 关系实例补充端点展示字段，审阅弹窗的属性表与端点区可直接复用
  if (from || relation.source_entity_id) {
    props.from = from ? `${from.name}（${from.type}）` : relation.source_entity_id
  }
  if (to || relation.target_entity_id) {
    props.to = to ? `${to.name}（${to.type}）` : relation.target_entity_id
  }
  return {
    id: relation.id,
    kind: 'relation',
    name: relation.name || relation.label || '未命名关系',
    type: relation.relation_type || '未分类',
    label: relation.label || '',
    confidence: Number(relation.confidence ?? 0),
    state: mapReviewState(relation.review_status),
    properties: props,
    draftProperties: relation.draft_properties || null,
    sourceRefs: relation.source_refs || [],
    chunkRefs: relation.chunk_refs || [],
    conflicts: relation.conflicts || [],
    qualityFlags: relation.quality_flags || [],
    relation,
  }
}

/** 审阅时优先使用草稿属性 */
export const effectiveProperties = (inst: ReviewInstance): Record<string, unknown> =>
  (inst.draftProperties && Object.keys(inst.draftProperties).length > 0
    ? inst.draftProperties
    : inst.properties) || {}

export const propsToPairs = (props: Record<string, unknown>): [string, string][] =>
  Object.entries(props || {}).map(([key, value]) => [
    key,
    typeof value === 'string' ? value : JSON.stringify(value ?? ''),
  ])

export const propsSummary = (inst: ReviewInstance): string => {
  const list = propsToPairs(effectiveProperties(inst))
  const text = list
    .slice(0, 3)
    .map(([k, v]) => `${k}: ${v}`)
    .join('，')
  return text + (list.length > 3 ? ' …' : '')
}

const pad = (n: number) => String(n).padStart(2, '0')

/** 短时间：12-20 14:32 */
export const formatShortTime = (value?: string | null): string => {
  if (!value) return '—'
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return String(value)
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

/** 完整时间：2026-12-20 14:32 */
export const formatDateTime = (value?: string | null): string => {
  if (!value) return '—'
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return String(value)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export const assetKindLabel = (kind: string): string => {
  if (kind === 'ontology_schema') return '本体 Schema'
  if (kind === 'knowledge_graph') return '知识图谱'
  if (kind === 'ontology') return '本体实例'
  return kind || '资产'
}

export const assetStatusLabel = (status: string): string => {
  if (status === 'published') return '已发布'
  if (status === 'offline') return '已下线'
  return '草稿'
}

export const assetStatusPill = (status: string): string => {
  if (status === 'published') return 'pill pill--run'
  if (status === 'offline') return 'pill pill--blue'
  return 'pill pill--amber'
}

/** 匹配 Schema 定义：按对象 / 关系名称或展示名 */
export const findObjectDef = (schema: CompileSchema | null | undefined, type: string) => {
  if (!schema?.objects) return null
  return schema.objects.find((o) => o.name === type || o.label === type) || null
}

export const findRelationDef = (schema: CompileSchema | null | undefined, type: string) => {
  if (!schema?.relations) return null
  return schema.relations.find((r) => r.name === type || r.label === type) || null
}

export const truncateText = (value: string, max: number): string =>
  value.length > max ? `${value.slice(0, max - 1)}…` : value

/** 资产概览文案：按类型展示关键规格（stats 口径：Schema=objects/relations，实例=entities/relations） */
export const assetMetaLine = (asset: CompileAsset, schema?: CompileSchema | null): string => {
  const base = `v${asset.current_version}`
  const stats = (asset.stats || {}) as Record<string, any>
  if (asset.kind === 'ontology_schema') {
    const objCount = schema?.objects?.length ?? Number(stats.objects ?? 0)
    const relCount = schema?.relations?.length ?? Number(stats.relations ?? 0)
    return `${base} · ${objCount} 对象 / ${relCount} 关系`
  }
  const entities = Number(stats.entities ?? 0)
  const relations = Number(stats.relations ?? 0)
  if (asset.kind === 'knowledge_graph') {
    return `${base} · ${entities} 节点 / ${relations} 关系`
  }
  return `${base} · ${entities + relations} 条实例（对象 ${entities} / 关系 ${relations}）`
}

/** 资产卡简略数量文案 */
export const assetCountText = (asset: CompileAsset): string => {
  const stats = (asset.stats || {}) as Record<string, any>
  if (asset.kind === 'ontology_schema') {
    return `${Number(stats.objects ?? 0)} 对象 / ${Number(stats.relations ?? 0)} 关系`
  }
  const entities = Number(stats.entities ?? 0)
  const relations = Number(stats.relations ?? 0)
  return asset.kind === 'knowledge_graph'
    ? `${entities} 节点 / ${relations} 关系`
    : `${entities + relations} 条实例`
}
