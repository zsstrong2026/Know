<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  getCompileInstanceEvidence,
  listCompileEntities,
  listCompileRelations,
  reviewCompileInstances,
  splitCompileEntity,
  updateCompileEntityDraft,
  updateCompileRelationDraft,
} from '@/api/compile'
import type {
  CompileEntity,
  CompileInstanceEvidence,
  CompileRelation,
  CompileSchema,
} from '@/api/compile/types'
import {
  apiReviewStatus,
  findObjectDef,
  findRelationDef,
  normalizeEntity,
  normalizeRelation,
  propsToPairs,
  STATE_LABEL,
  truncateText,
  type ReviewInstance,
} from '../utils'

const props = defineProps<{
  visible: boolean
  assetId: string
  schema: CompileSchema | null
  readonly?: boolean
  instance: ReviewInstance | null
}>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'changed'): void }>()

const STATE_PILL: Record<string, string> = {
  pending: 'pill pill--amber',
  passed: 'pill pill--run',
  rejected: 'pill pill--red',
}

const cloneInstance = (inst: ReviewInstance): ReviewInstance => ({
  ...inst,
  properties: { ...(inst.properties || {}) },
  draftProperties: inst.draftProperties ? { ...inst.draftProperties } : null,
  sourceRefs: [...(inst.sourceRefs || [])],
  chunkRefs: [...(inst.chunkRefs || [])],
  conflicts: [...(inst.conflicts || [])],
  qualityFlags: [...(inst.qualityFlags || [])],
})

const current = ref<ReviewInstance | null>(null)
const pane = ref<'detail' | 'graph'>('detail')
const editing = ref(false)
const draftRows = ref<[string, string][]>([])
const splitOpen = ref(false)
const splitName = ref('')
const evidence = ref<CompileInstanceEvidence | null>(null)
const loadingEvidence = ref(false)
const busy = ref(false)

// 实体索引：关系端点展示、实例图谱邻居与切换审阅都依赖
const entityById = ref<Map<string, CompileEntity>>(new Map())
const allRelations = ref<CompileRelation[]>([])
const relationsLoaded = ref(false)

interface QueueEntry {
  key: string
  instance: ReviewInstance
  raw: CompileEntity | CompileRelation
}
const queue = ref<QueueEntry[]>([])

const queueKey = computed(() => (current.value ? `${current.value.kind}:${current.value.id}` : ''))
const queueIndex = computed(() => queue.value.findIndex((entry) => entry.key === queueKey.value))
const queueLabel = computed(() => (props.readonly ? '已发布实例' : '待审阅队列'))
const currentInQueue = computed(() => queueIndex.value >= 0)
const currentStateLabel = computed(() => (props.readonly ? '已发布' : '非待审阅'))

const fmtValue = (value: unknown): string => {
  if (value === null || value === undefined) return '—'
  if (typeof value === 'string') return value
  return JSON.stringify(value)
}

// 草稿属性与基础属性合并展示（关系实例保留端点在属性表内）
const displayProps = computed<Record<string, unknown>>(() => {
  if (!current.value) return {}
  const base = current.value.properties || {}
  const draft = current.value.draftProperties || {}
  return { ...base, ...draft }
})

const stateLabelOf = (state: string): string =>
  STATE_LABEL[state as keyof typeof STATE_LABEL] || state
const displayPairs = computed(() => propsToPairs(displayProps.value))
const hasDraftSaved = computed(() => {
  const draft = current.value?.draftProperties
  return Boolean(draft && Object.keys(draft).length > 0)
})

const refs = computed<string[]>(() => {
  const ev = evidence.value
  const list = ev?.source_refs?.length ? ev.source_refs : current.value?.sourceRefs || []
  if (list.length) return list
  return (ev?.chunks || []).map((c) => c.knowledge_title || c.wiki_slug || c.chunk_id).filter(Boolean)
})
const conflicts = computed(() => {
  const ev = evidence.value
  if (ev?.conflicts?.length) return ev.conflicts
  return current.value?.conflicts || []
})
const chunks = computed(() => evidence.value?.chunks || [])

const objectDef = computed(() => (current.value ? findObjectDef(props.schema, current.value.type) : null))
const relationDef = computed(() => (current.value ? findRelationDef(props.schema, current.value.type) : null))

const endpointText = (which: 'from' | 'to'): string => {
  const inst = current.value
  if (!inst) return '—'
  const rel = inst.relation
  const entityId = which === 'from' ? rel?.source_entity_id : rel?.target_entity_id
  const entity = entityId ? entityById.value.get(entityId) : null
  if (entity) return `${entity.name}（${entity.entity_type}）`
  const propValue = displayProps.value[which]
  if (propValue) return fmtValue(propValue)
  return entityId || '—'
}

const metaText = computed(() => {
  const inst = current.value
  if (!inst) return ''
  const parts = [
    `置信度 ${inst.confidence.toFixed(2)}`,
    `文档 ${refs.value.length}`,
    `切片 ${chunks.value.length}`,
  ]
  if (conflicts.value.length) parts.push(`冲突 ${conflicts.value.length}`)
  if (inst.qualityFlags.length) parts.push(`质量提示 ${inst.qualityFlags.length}`)
  if (hasDraftSaved.value) parts.push('属性草稿已保存')
  return parts.join(' · ')
})
const statePillClass = computed(() => (current.value ? STATE_PILL[current.value.state] : 'pill'))
const stateLabel = computed(() => (current.value ? STATE_LABEL[current.value.state] : ''))

const displayCode = computed(() => {
  const id = current.value?.id || ''
  return id ? id.replace(/-/g, '').slice(0, 6).toUpperCase() : '—'
})

/* ---------- 关系图谱数据 ---------- */
const connectedRelations = computed(() => {
  if (!current.value || current.value.kind !== 'entity') return []
  return allRelations.value.filter(
    (r) => r.source_entity_id === current.value!.id || r.target_entity_id === current.value!.id,
  )
})

// 图谱布局：以当前对象为中心，环形排布邻居（与原型一致）
interface GraphItem {
  id: string
  name: string
  type: string
  state: string
  x: number
  y: number
  label: string
}
const graphModel = computed(() => {
  const cx = 360
  const cy = 190
  const base = {
    kind: 'entity' as 'entity' | 'relation',
    fromText: '',
    toText: '',
    label: '',
    stateLabel: '',
    cx,
    cy,
    center: { x: cx - 85, y: cy - 26, name: '', sub: '' },
    items: [] as GraphItem[],
  }
  const inst = current.value
  if (!inst) return base
  if (inst.kind === 'relation') {
    return {
      ...base,
      kind: 'relation' as const,
      fromText: truncateText(endpointText('from'), 12),
      toText: truncateText(endpointText('to'), 12),
      label: inst.type,
      stateLabel: stateLabelOf(inst.state),
    }
  }
  const map = new Map<string, { id: string; name: string; type: string; state: string; labels: string[] }>()
  for (const rel of connectedRelations.value) {
    const otherId =
      rel.source_entity_id === inst.id ? rel.target_entity_id : rel.source_entity_id
    if (!otherId) continue
    const entity = entityById.value.get(otherId)
    const otherName = entity?.name || rel.name || otherId
    const otherType = entity?.entity_type || '实体'
    const state = entity ? (entity.review_status === 'approved' ? 'passed' : entity.review_status) : 'pending'
    if (!map.has(otherId)) {
      map.set(otherId, { id: otherId, name: otherName, type: otherType, state, labels: [] })
    }
    map.get(otherId)!.labels.push(rel.relation_type || rel.label || rel.name)
  }
  const neighbors = Array.from(map.values()).slice(0, 8)
  const rx = 246
  const ry = 126
  const items: GraphItem[] = neighbors.map((item, index) => {
    const angle = -Math.PI / 2 + (index * 2 * Math.PI) / Math.max(1, neighbors.length)
    return {
      id: item.id,
      name: item.name,
      type: item.type,
      state: item.state,
      x: cx + Math.cos(angle) * rx,
      y: cy + Math.sin(angle) * ry,
      label: truncateText(item.labels.join(' / '), 16),
    }
  })
  return {
    ...base,
    kind: 'entity' as const,
    center: {
      x: cx - 85,
      y: cy - 26,
      name: truncateText(inst.name, 13),
      sub: `当前审阅 · ${inst.type}`,
    },
    items,
  }
})

const relationTableRows = computed(() => {
  const inst = current.value
  if (!inst) return []
  if (inst.kind === 'relation' && inst.relation) {
    return [
      {
        key: inst.relation.id,
        relation: inst.relation.relation_type || inst.relation.name,
        from: endpointText('from'),
        to: endpointText('to'),
        otherId: '',
        otherName: inst.name,
        state: inst.state,
      },
    ]
  }
  return connectedRelations.value.map((rel) => {
    const otherId =
      rel.source_entity_id === inst.id ? rel.target_entity_id : rel.source_entity_id
    const other = entityById.value.get(otherId)
    return {
      key: rel.id,
      relation: rel.relation_type || rel.label || rel.name,
      from: entityById.value.get(rel.source_entity_id)?.name || rel.source_entity_id,
      to: entityById.value.get(rel.target_entity_id)?.name || rel.target_entity_id,
      otherId,
      otherName: other?.name || otherId,
      state: other ? (other.review_status === 'approved' ? 'passed' : other.review_status) : 'pending',
    }
  })
})

/* ---------- 数据加载 ---------- */
const loadEvidence = async () => {
  const inst = current.value
  if (!inst || !props.assetId) return
  loadingEvidence.value = true
  try {
    evidence.value = await getCompileInstanceEvidence(props.assetId, inst.kind, inst.id)
  } catch {
    evidence.value = null
  } finally {
    loadingEvidence.value = false
  }
}

const loadEntityIndex = async () => {
  if (!props.assetId) return
  try {
    const resp = await listCompileEntities(props.assetId, { page: 1, page_size: 200 })
    const map = new Map<string, CompileEntity>()
    for (const item of resp.items || []) map.set(item.id, item)
    entityById.value = map
  } catch {
    entityById.value = new Map()
  }
}

const loadRelationsForGraph = async () => {
  if (!props.assetId || relationsLoaded.value) return
  try {
    const resp = await listCompileRelations(props.assetId, { page: 1, page_size: 200 })
    allRelations.value = resp.items || []
    relationsLoaded.value = true
  } catch {
    allRelations.value = []
  }
}

// 关系端点展示用的轻量映射
const relationEntityMap = () => {
  const map = new Map<string, { name: string; type: string }>()
  for (const [id, entity] of entityById.value) {
    map.set(id, { name: entity.name, type: entity.entity_type })
  }
  return map
}

const loadQueue = async (inst: ReviewInstance | null) => {
  if (!props.assetId) return
  const status = apiReviewStatus(props.readonly ? 'passed' : 'pending')
  try {
    const [entityResp, relationResp] = await Promise.all([
      listCompileEntities(props.assetId, { status, page: 1, page_size: 100 }),
      listCompileRelations(props.assetId, { status, page: 1, page_size: 100 }),
    ])
    const map = relationEntityMap()
    const entityEntries: QueueEntry[] = (entityResp.items || []).map((item) => {
      const normalized = normalizeEntity(item)
      return { key: `entity:${item.id}`, instance: normalized, raw: item }
    })
    const relationEntries: QueueEntry[] = (relationResp.items || []).map((item) => {
      const normalized = normalizeRelation(item, map)
      return { key: `relation:${item.id}`, instance: normalized, raw: item }
    })
    queue.value = [...entityEntries, ...relationEntries]
    // 当前实例不在队列时，兜底保证下拉框展示当前项
    if (inst && !queue.value.some((entry) => entry.key === `${inst.kind}:${inst.id}`)) {
      queue.value = queue.value
    }
  } catch {
    queue.value = []
  }
}

const initFromProps = async () => {
  const inst = props.instance
  if (!inst) return
  current.value = cloneInstance(inst)
  pane.value = 'detail'
  editing.value = false
  draftRows.value = []
  splitOpen.value = false
  splitName.value = ''
  evidence.value = null
  relationsLoaded.value = false
  allRelations.value = []
  await loadEntityIndex()
  await Promise.all([loadEvidence(), loadQueue(current.value)])
}

watch(
  () => props.visible,
  (visible) => {
    if (visible && props.instance) void initFromProps()
  },
)

watch(pane, (value) => {
  if (value === 'graph' && current.value?.kind === 'entity') void loadRelationsForGraph()
})

/* ---------- 队列切换 ---------- */
const switchToInstance = async (inst: ReviewInstance) => {
  current.value = cloneInstance(inst)
  pane.value = 'detail'
  editing.value = false
  draftRows.value = []
  splitOpen.value = false
  splitName.value = ''
  evidence.value = null
  await Promise.all([loadEvidence(), loadQueue(current.value)])
  const body = document.querySelector('#reviewModal .rm__body')
  if (body) body.scrollTop = 0
}

const stepQueue = async (delta: number) => {
  if (!queue.value.length) {
    MessagePlugin.info(props.readonly ? '暂无已发布实例' : '暂无待审阅实例')
    return
  }
  const len = queue.value.length
  const base = queueIndex.value < 0 ? (delta > 0 ? -1 : len) : queueIndex.value
  const next = (base + delta + len) % len
  const entry = queue.value[next]
  await switchToInstance(entry.instance)
}

const onQueueSelect = async (event: Event) => {
  const key = (event.target as HTMLSelectElement).value
  if (!key) return
  const entry = queue.value.find((item) => item.key === key)
  if (!entry) return
  await switchToInstance(entry.instance)
}

const switchToNeighbor = async (entityId: string) => {
  const entity = entityById.value.get(entityId)
  if (!entity) {
    MessagePlugin.info('该实例不在已加载的实例索引中，请回到列表查看')
    return
  }
  await switchToInstance(normalizeEntity(entity))
}

/* ---------- 属性编辑 / 拆分 / 通过驳回 ---------- */
const startEdit = () => {
  if (props.readonly) {
    MessagePlugin.warning('组织共享空间为只读，不可编辑实例')
    return
  }
  editing.value = true
  draftRows.value = propsToPairs(displayProps.value)
}

const cancelEdit = () => {
  editing.value = false
  draftRows.value = []
}

const saveDraft = async () => {
  const inst = current.value
  if (!inst) return
  if (props.readonly) {
    MessagePlugin.warning('组织共享空间为只读，不可保存草稿')
    return
  }
  const cleaned = draftRows.value.map(([key, value]) => [String(key).trim(), String(value ?? '')] as [string, string])
  if (cleaned.some(([key]) => !key)) {
    MessagePlugin.warning('属性名不能为空')
    return
  }
  const payload: Record<string, unknown> = {}
  for (const [key, value] of cleaned) payload[key] = value
  busy.value = true
  try {
    if (inst.kind === 'entity') {
      const updated = await updateCompileEntityDraft(inst.id, payload)
      current.value = normalizeEntity(updated)
      entityById.value = new Map(entityById.value).set(updated.id, updated)
    } else {
      const updated = await updateCompileRelationDraft(inst.id, payload)
      current.value = normalizeRelation(updated, relationEntityMap())
    }
    editing.value = false
    draftRows.value = []
    MessagePlugin.success('属性草稿已保存（待审阅），请继续通过或驳回')
    emit('changed')
    await Promise.all([loadEvidence(), loadQueue(current.value)])
  } catch (e: any) {
    MessagePlugin.error(e?.message || '保存草稿失败')
  } finally {
    busy.value = false
  }
}

const openSplit = () => {
  if (props.readonly) {
    MessagePlugin.warning('组织共享空间为只读，不可拆分实例')
    return
  }
  splitOpen.value = true
  splitName.value = ''
  setTimeout(() => {
    const input = document.getElementById('rmSplitName') as HTMLInputElement | null
    input?.focus()
  }, 0)
}

const confirmSplit = async () => {
  const inst = current.value
  if (!inst || props.readonly) {
    MessagePlugin.warning('组织共享空间为只读，不可拆分实例')
    return
  }
  const name = splitName.value.trim()
  if (!name) {
    MessagePlugin.warning('请输入新实体名称')
    return
  }
  busy.value = true
  try {
    const resp = await splitCompileEntity(props.assetId, { entity_id: inst.id, name })
    splitOpen.value = false
    splitName.value = ''
    MessagePlugin.success(`已拆分出新实体「${resp.entity.name}」，可在关系实例中迁移端点（新实体已加入待审阅）`)
    emit('changed')
    await loadQueue(current.value)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '拆分失败')
  } finally {
    busy.value = false
  }
}

const setVerdict = async (state: 'passed' | 'rejected') => {
  const inst = current.value
  if (!inst) return
  if (props.readonly) {
    MessagePlugin.warning('组织共享空间为只读，不可通过或驳回实例')
    return
  }
  busy.value = true
  try {
    const resp = await reviewCompileInstances(props.assetId, {
      kind: inst.kind,
      decision: state === 'passed' ? 'approved' : 'rejected',
      ids: [inst.id],
    })
    if (!resp || resp.reviewed === 0) {
      MessagePlugin.warning('实例状态未变更，请刷新列表后重试')
      return
    }
    inst.state = state
    current.value = { ...inst }
    if (editing.value) {
      editing.value = false
      draftRows.value = []
    }
    MessagePlugin.success(state === 'passed' ? `已通过：${inst.name}` : `已驳回：${inst.name}`)
    emit('changed')
    await Promise.all([loadEvidence(), loadQueue(current.value)])
  } catch (e: any) {
    MessagePlugin.error(e?.message || '审阅失败')
  } finally {
    busy.value = false
  }
}

const close = () => emit('close')

// Esc 关闭审阅弹窗（与原型一致）
const onKeydown = (event: KeyboardEvent) => {
  if (event.key === 'Escape' && props.visible) close()
}
onMounted(() => window.addEventListener('keydown', onKeydown))
onUnmounted(() => window.removeEventListener('keydown', onKeydown))
</script>

<template>
  <!-- 传送到 body：避开页面内 overflow / 位移动画祖先，保证遮罩铺满整个视口 -->
  <Teleport to="body">
    <div class="cp-scope cp-portal">
  <div
    id="reviewModal"
    class="rm-mask"
    :class="{ 'is-on': props.visible, 'is-readonly': props.readonly }"
    @click.self="close"
  >
    <div v-if="current" class="rm" role="dialog" aria-modal="true" aria-label="实例审阅">
      <div class="rm__head">
        <div class="rm__head-main">
          <div class="eyebrow"><i class="pulse"></i>Review · 实例审阅<span class="rm__code">{{ displayCode }}</span></div>
          <div class="rm__title-row">
            <h3 class="rm__title">{{ current.name }}</h3>
            <span class="pill pill--mute"><i></i>{{ current.kind === 'relation' ? '关系' : '实体' }}</span>
            <span class="pill"><i></i>{{ current.type }}</span>
            <span :class="statePillClass"><i></i>{{ stateLabel }}</span>
          </div>
          <div class="rm__meta">{{ metaText }}</div>
        </div>
        <div class="rm__head-actions">
          <button class="drawer__close" type="button" aria-label="关闭" @click="close">✕</button>
        </div>
      </div>

      <div class="rm__queue">
        <span class="q-k">{{ queueLabel }}</span>
        <button class="btn btn--sm" type="button" :disabled="!queue.length" @click="stepQueue(-1)">◀ 上一条</button>
        <select class="field" aria-label="快捷切换实例" :value="currentInQueue ? queueKey : ''" @change="onQueueSelect">
          <option v-if="!currentInQueue" value="">{{ queue.length ? `当前：${current.name}（${currentStateLabel}）` : (props.readonly ? '暂无已发布实例' : '暂无待审阅实例') }}</option>
          <option v-for="entry in queue" :key="entry.key" :value="entry.key">{{ entry.instance.name }}</option>
        </select>
        <span class="rm__queue-count">
          <b>{{ currentInQueue ? queueIndex + 1 : '—' }}</b> / <b>{{ queue.length }}</b>
        </span>
        <button class="btn btn--sm" type="button" :disabled="!queue.length" @click="stepQueue(1)">下一条 ▶</button>
        <span class="rm__queue-hint">{{ props.readonly ? '仅已发布实例进入队列，可快速连续查看' : '仅待审阅实例进入队列，可快速连续审阅' }}</span>
      </div>

      <div class="rm__tabs">
        <div class="seg" role="group" aria-label="审阅弹窗视图切换">
          <button type="button" :class="{ 'is-on': pane === 'detail' }" @click="pane = 'detail'">审阅详情</button>
          <button type="button" :class="{ 'is-on': pane === 'graph' }" @click="pane = 'graph'">实例关系图谱</button>
        </div>
        <span class="rm__tab-hint">
          {{ pane === 'graph' ? '查看当前审阅对象通过关系实例关联到的其他实例，点击节点或行可切换审阅' : '查看实例属性与证据切片，在底部给出通过或驳回结论' }}
        </span>
      </div>

      <div class="rm__body">
        <!-- 审阅详情 -->
        <div v-if="pane === 'detail'" class="rm-pane">
          <div class="rm-grid">
            <div class="rm-col">
              <section v-if="current.kind === 'relation'" class="rm-sec">
                <div class="rm-sec__head"><span class="notes-k">Endpoints</span><b>关系端点</b></div>
                <div class="rp-table-wrap">
                  <table class="rp-table">
                    <thead><tr><th style="width: 32%">端点</th><th>对象</th></tr></thead>
                    <tbody>
                      <tr><td>起点</td><td>{{ endpointText('from') }}</td></tr>
                      <tr><td>终点</td><td>{{ endpointText('to') }}</td></tr>
                    </tbody>
                  </table>
                </div>
              </section>

              <section class="rm-sec">
                <div class="rm-sec__head">
                  <span class="notes-k">Properties</span><b>实例属性</b>
                  <span v-if="hasDraftSaved" class="rm-draft-pill"><i></i>草稿已保存 · 待审阅</span>
                </div>
                <div v-if="!editing" id="rmPropsView">
                  <div class="rp-table-wrap">
                    <table class="rp-table">
                      <thead><tr><th style="width: 34%">属性</th><th>值</th></tr></thead>
                      <tbody id="rmProps">
                        <tr v-for="[key, value] in displayPairs" :key="key">
                          <td style="width: 34%">{{ key }}</td>
                          <td>{{ value }}</td>
                        </tr>
                        <tr v-if="displayPairs.length === 0">
                          <td colspan="2" class="rp-muted" style="text-align: center">（无属性）</td>
                        </tr>
                      </tbody>
                    </table>
                  </div>
                </div>
                <div v-else id="rmPropsEdit" style="display: flex">
                  <div class="rm-edit-note">编辑属性草稿：修改后点「保存草稿」，再在底部通过或驳回；保存后会标记为「草稿已保存 · 待审阅」。</div>
                  <div class="rm-edit-table">
                    <div class="rm-edit-head"><span>属性名</span><span>属性值</span></div>
                    <div class="rm-edit-rows">
                      <div v-for="(row, index) in draftRows" :key="index" class="rm-edit-row">
                        <input v-model="row[0]" class="field field--sm" placeholder="属性名" aria-label="属性名" />
                        <input v-model="row[1]" class="field field--sm" placeholder="属性值" aria-label="属性值" />
                      </div>
                      <div v-if="draftRows.length === 0" class="rm-props-empty">暂无属性；可取消编辑后重新拆分或补充属性</div>
                    </div>
                  </div>
                  <div class="rm-edit-foot">
                    <span class="rm-edit-hint">修改仅保存为草稿，不影响已发布快照</span>
                    <button class="btn btn--sm" type="button" :disabled="busy" @click="cancelEdit">取消</button>
                    <button class="btn btn--sm btn--pri" type="button" :disabled="busy" @click="saveDraft">保存草稿</button>
                  </div>
                </div>

                <div v-if="splitOpen" id="rmSplitBox" class="rm-split" style="display: flex">
                  <div class="rm-sec__head"><span class="notes-k">Split</span><b>拆分新实体</b></div>
                  <div class="rm-split__row">
                    <input id="rmSplitName" v-model="splitName" class="field" placeholder="新实体名称（必填）" @keyup.enter="confirmSplit" />
                    <button class="btn btn--sm btn--pri" type="button" :disabled="busy" @click="confirmSplit">确认拆分</button>
                    <button class="btn btn--sm" type="button" @click="splitOpen = false">取消</button>
                  </div>
                  <div class="rm-split__hint">从「<b>{{ current.name }}</b>」拆分出新实体；拆分后可在关系实例中迁移端点。</div>
                </div>
              </section>

              <section class="rm-sec">
                <div class="rm-sec__head">
                  <span class="notes-k">Schema</span><b>Schema 定义</b>
                  <span class="rm-sec__hint">
                    {{ current.kind === 'relation' ? `关系类型：${current.type}` : objectDef ? `匹配对象：${objectDef.name}${objectDef.label ? `（${objectDef.label}）` : ''}` : '未匹配到对象 Schema' }}
                  </span>
                </div>
                <template v-if="current.kind === 'relation'">
                  <div class="rp-schema-head">
                    关系 <b>{{ current.type }}</b>{{ relationDef?.label ? `（${relationDef.label}）` : '' }}：{{ endpointText('from') }} → {{ endpointText('to') }}
                  </div>
                  <div class="rp-muted">
                    {{ relationDef ? `Schema 定义：${relationDef.from} → ${relationDef.to}（基数 ${relationDef.cardinality || 'many_to_one'}）` : '暂未匹配到该关系类型的 Schema 定义' }}
                  </div>
                </template>
                <template v-else-if="objectDef">
                  <div class="rp-schema-head">
                    对象 <b>{{ objectDef.name }}</b>{{ objectDef.label ? `（${objectDef.label}）` : '' }}：{{ objectDef.description || '' }}
                  </div>
                  <div class="rp-table-wrap">
                    <table class="rp-table">
                      <thead><tr><th>属性</th><th>类型</th><th>必填</th><th>说明</th></tr></thead>
                      <tbody>
                        <tr v-for="attr in objectDef.attributes || []" :key="attr.name">
                          <td>{{ attr.name }}{{ attr.label ? `（${attr.label}）` : '' }}</td>
                          <td>{{ attr.type }}</td>
                          <td>{{ attr.required ? '是' : '否' }}</td>
                          <td class="rp-muted">{{ attr.description || '—' }}</td>
                        </tr>
                        <tr v-if="!(objectDef.attributes || []).length">
                          <td colspan="4" class="rp-muted" style="text-align: center">该对象未定义属性</td>
                        </tr>
                      </tbody>
                    </table>
                  </div>
                </template>
                <div v-else class="rp-muted">暂未匹配到该实例类型的 Schema 定义</div>
              </section>
            </div>

            <div class="rm-col">
              <section class="rm-sec">
                <div class="rm-sec__head"><span class="notes-k">Source Refs</span><b>来源引用</b><span class="rm-sec__hint">{{ refs.length }} 条</span></div>
                <div class="ev-refs">
                  <span v-for="(ref, index) in refs" :key="`${ref}-${index}`" class="ev-ref"><i></i>{{ ref }}</span>
                  <span v-if="refs.length === 0" class="rp-muted">无来源引用</span>
                </div>
              </section>

              <section class="rm-sec">
                <div class="rm-sec__head">
                  <span class="notes-k">Conflicts</span><b>冲突对比</b>
                  <span class="rm-sec__hint">{{ conflicts.length ? `${conflicts.length} 处 · 已自动采用高置信度值` : '无冲突' }}</span>
                </div>
                <div v-if="conflicts.length">
                  <div v-for="(conflict, conflictIndex) in conflicts" :key="conflictIndex" class="conflict">
                    <div class="conflict__head">
                      <span>属性：<b>{{ conflict.attribute }}</b></span>
                      <span class="chosen">采用值：{{ fmtValue(conflict.chosen) }}</span>
                    </div>
                    <table>
                      <thead><tr><th>候选值</th><th>证据数</th><th>置信度</th><th>来源引用</th></tr></thead>
                      <tbody>
                        <tr v-for="(candidate, index) in conflict.candidates || []" :key="index" :class="{ 'is-chosen': index === 0 }">
                          <td>{{ fmtValue(candidate.value) }}</td>
                          <td class="m-num">{{ candidate.evidence_count }}</td>
                          <td class="m-num">{{ Number(candidate.confidence ?? 0).toFixed(3) }}</td>
                          <td class="ev-src">{{ (candidate.source_refs || []).join('、') || '—' }}</td>
                        </tr>
                      </tbody>
                    </table>
                  </div>
                </div>
                <div v-else class="rp-muted">该实例未检测到冲突值。</div>
              </section>

              <section class="rm-sec">
                <div class="rm-sec__head">
                  <span class="notes-k">Evidence</span><b>证据切片</b>
                  <span class="rm-sec__hint">{{ loadingEvidence ? '加载中…' : `共 ${chunks.length} 段` }}</span>
                </div>
                <div v-if="chunks.length">
                  <div v-for="chunk in chunks" :key="chunk.chunk_id" class="rp-ev">
                    <div class="rp-ev__head">
                      来源：<b>{{ chunk.knowledge_title || chunk.wiki_slug || chunk.chunk_id }}</b>
                      <template v-if="chunk.source === 'wiki' && chunk.wiki_version"> · wiki@v{{ chunk.wiki_version }}</template>
                      <template v-else-if="chunk.start_at !== undefined && chunk.end_at !== undefined"> · 位置 {{ chunk.start_at }}–{{ chunk.end_at }}</template>
                    </div>
                    <div class="rp-ev__body">{{ chunk.content }}</div>
                  </div>
                </div>
                <div v-else class="rp-muted">{{ loadingEvidence ? '加载证据中…' : '（无证据切片）' }}</div>
              </section>
            </div>
          </div>
        </div>

        <!-- 实例关系图谱 -->
        <div v-else class="rm-pane">
          <div class="rm-graph">
            <div class="graph-wrap rm-graph__canvas">
              <svg viewBox="0 0 720 380" role="img" aria-label="当前审阅对象的实例关系图谱">
                <template v-if="graphModel?.kind === 'relation'">
                  <line class="g-edge is-hi" x1="200" y1="190" x2="520" y2="190" />
                  <text class="rm-edge-label" x="360" y="178" text-anchor="middle">{{ graphModel.label }}</text>
                  <g class="g-node rm-node rm-node--center">
                    <rect x="60" y="160" width="150" height="60" rx="12" />
                    <text x="74" y="184">{{ graphModel.fromText }}</text>
                    <text class="sub" x="74" y="202">起点对象</text>
                  </g>
                  <g class="g-node rm-node rm-node--center">
                    <rect x="510" y="160" width="150" height="60" rx="12" />
                    <text x="524" y="184">{{ graphModel.toText }}</text>
                    <text class="sub" x="524" y="202">终点对象</text>
                  </g>
                  <text class="rm-edge-label" x="360" y="236" text-anchor="middle">关系实例：{{ graphModel.label }} · {{ graphModel.stateLabel }}</text>
                </template>
                <template v-else-if="graphModel">
                  <template v-if="graphModel.items.length === 0">
                    <g class="g-node rm-node rm-node--center">
                      <rect :x="graphModel.center.x" :y="graphModel.center.y" width="170" height="52" rx="12" />
                      <text :x="graphModel.center.x + 12" :y="graphModel.center.y + 23">{{ graphModel.center.name }}</text>
                      <text class="sub" :x="graphModel.center.x + 12" :y="graphModel.center.y + 40">{{ graphModel.center.sub }}</text>
                    </g>
                    <text class="rm-edge-label" :x="graphModel.cx" :y="graphModel.cy + 64" text-anchor="middle">暂无关联实例关系</text>
                  </template>
                  <template v-else>
                    <template v-for="item in graphModel.items" :key="`edge-${item.id}`">
                      <line class="g-edge is-hi" :x1="graphModel.cx" :y1="graphModel.cy" :x2="item.x" :y2="item.y" />
                      <text class="rm-edge-label" :x="(graphModel.cx + item.x) / 2" :y="(graphModel.cy + item.y) / 2 - 6" text-anchor="middle">{{ item.label }}</text>
                    </template>
                    <g
                      v-for="item in graphModel.items"
                      :key="`node-${item.id}`"
                      class="g-node rm-node"
                      @click="switchToNeighbor(item.id)"
                    >
                      <rect :x="item.x - 71" :y="item.y - 22" width="142" height="44" rx="10" />
                      <text :x="item.x - 61" :y="item.y - 2">{{ truncateText(item.name, 11) }}</text>
                      <text class="sub" :x="item.x - 61" :y="item.y + 13">
                        {{ truncateText(item.type, 8) }} · {{ stateLabelOf(item.state) }}
                      </text>
                      <circle v-if="item.state === 'pending'" :cx="item.x + 61" :cy="item.y - 12" r="3.5" fill="var(--amber)" />
                    </g>
                    <g class="g-node rm-node rm-node--center">
                      <rect x="275" y="164" width="170" height="52" rx="12" />
                      <text x="287" y="193">{{ graphModel.center.name }}</text>
                      <text class="sub" x="287" y="210">{{ graphModel.center.sub }}</text>
                    </g>
                  </template>
                </template>
              </svg>
            </div>
            <div class="g-legend">
              <span><i style="background: var(--moss)"></i>当前审阅对象</span>
              <span><i style="background: var(--amber)"></i>待审阅邻居</span>
              <span>点击邻居节点可切换到该实例审阅；关系标签来自关系实例</span>
            </div>
          </div>
          <div class="rm-graph-rel">
            <div class="notes-k">Relations · 与当前对象相关的实例关系</div>
            <div class="rp-table-wrap">
              <table class="rp-table">
                <thead><tr><th>关系</th><th>起点 → 终点</th><th>关联实例</th><th style="width: 96px">状态</th></tr></thead>
                <tbody>
                  <tr
                    v-for="row in relationTableRows"
                    :key="row.key"
                    :style="row.otherId ? 'cursor:pointer' : ''"
                    @click="row.otherId && switchToNeighbor(row.otherId)"
                  >
                    <td>{{ row.relation }}</td>
                    <td>{{ row.from }} <span class="rel-arrow">→</span> {{ row.to }}</td>
                    <td>{{ row.otherName }}</td>
                    <td><span :class="STATE_PILL[row.state] || 'pill'"><i></i>{{ stateLabelOf(row.state) }}</span></td>
                  </tr>
                  <tr v-if="relationTableRows.length === 0">
                    <td colspan="4" class="rp-muted" style="text-align: center">暂无关联关系</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </div>
      </div>

      <div class="rm__foot">
        <div class="rm__foot-left">
          <button class="btn btn--sm" type="button" :disabled="busy" @click="startEdit">编辑</button>
          <button v-if="current.kind === 'entity'" class="btn btn--sm" type="button" :disabled="busy" @click="openSplit">拆分</button>
        </div>
        <div class="rm__foot-right">
          <span class="rm__foot-hint">当前：{{ stateLabel }}</span>
          <button
            class="rm-btn-reject"
            :class="{ 'is-on': current.state === 'rejected' }"
            type="button"
            :disabled="busy"
            @click="setVerdict('rejected')"
          >驳回</button>
          <button
            class="rm-btn-approve"
            :class="{ 'is-on': current.state === 'passed' }"
            type="button"
            :disabled="busy"
            @click="setVerdict('passed')"
          >通过</button>
        </div>
      </div>
    </div>
  </div>
    </div>
  </Teleport>
</template>

<style scoped>
.erp-none {
  display: none;
}
</style>
