<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  listCompileEntities,
  listCompileRelations,
  mergeCompileEntities,
  reviewCompileInstances,
} from '@/api/compile'
import type {
  CompileAsset,
  CompileEntity,
  CompileGraphNode,
  CompileRelation,
  CompileSchema,
} from '@/api/compile/types'
import CompileAssetGraph from './CompileAssetGraph.vue'
import CompileInstanceReviewModal from './CompileInstanceReviewModal.vue'
import {
  apiReviewStatus,
  mapReviewState,
  normalizeEntity,
  normalizeRelation,
  propsSummary,
  type ReviewInstance,
  type ReviewState,
} from '../utils'

const props = defineProps<{
  asset: CompileAsset
  schema: CompileSchema | null
  readonly?: boolean
  autoApproveEnabled?: boolean
  autoApproveThreshold?: number
}>()
const emit = defineEmits<{ (e: 'publish'): void; (e: 'changed'): void }>()

const PAGE_SIZE = 8
const STATE_PILL: Record<ReviewState, string> = {
  pending: 'pill pill--amber',
  passed: 'pill pill--run',
  rejected: 'pill pill--red',
}

const pane = ref<'review' | 'graph'>('review')
const tab = ref<'entity' | 'relation'>('entity')
const statusFilter = ref<'all' | ReviewState>('all')
const typeFilter = ref('')
const keyword = ref('')
const page = ref(1)
const total = ref(0)
const loading = ref(false)
const entityRows = ref<ReviewInstance[]>([])
const relationRows = ref<ReviewInstance[]>([])
const selectedIds = ref<string[]>([])
const focusedId = ref('')

// 数量统计：当前 Tab 列表总数 + 各状态计数
const tabTotals = ref({ entity: 0, relation: 0 })
const statusCounts = ref({ all: 0, pending: 0, passed: 0, rejected: 0 })

// 审阅大弹窗
const modalVisible = ref(false)
const modalInstance = ref<ReviewInstance | null>(null)
const graphRefreshToken = ref(0)
let keywordTimer: number | null = null

const rows = computed(() => (tab.value === 'entity' ? entityRows.value : relationRows.value))
const totalPages = computed(() => Math.max(1, Math.ceil(total.value / PAGE_SIZE)))

const typeOptions = computed(() => {
  const values = new Set<string>()
  for (const row of rows.value) if (row.type) values.add(row.type)
  if (props.schema) {
    if (tab.value === 'entity') {
      for (const obj of props.schema.objects || []) if (obj.name) values.add(obj.name)
    } else {
      for (const rel of props.schema.relations || []) if (rel.name) values.add(rel.name)
    }
  }
  return Array.from(values)
})

const selectedRows = computed(() => rows.value.filter((row) => selectedIds.value.includes(row.id)))
const pendingSelectedIds = computed(() =>
  selectedRows.value.filter((row) => row.state === 'pending').map((row) => row.id),
)
const canMerge = computed(() => {
  if (tab.value !== 'entity' || selectedRows.value.length !== 2) return false
  return (
    selectedRows.value.every((row) => row.kind === 'entity') &&
    selectedRows.value[0].type === selectedRows.value[1].type
  )
})

// 只读（组织共享）空间隐藏状态筛选、批量通过、合并与选择列
const showWriteControls = computed(() => !props.readonly)

// 列表数据加载
const fetchCounts = async () => {
  const assetId = props.asset.id
  const typeKey = tab.value === 'entity' ? 'entity_type' : 'relation_type'
  const baseFilter: Record<string, any> = { page: 1, page_size: 1 }
  if (typeFilter.value) baseFilter[typeKey] = typeFilter.value
  if (keyword.value.trim()) baseFilter.query = keyword.value.trim()
  const statuses: Array<'all' | ReviewState> = props.readonly
    ? ['passed']
    : ['all', 'pending', 'passed', 'rejected']
  try {
    const requests = statuses.map((status) => {
      const filter = { ...baseFilter }
      if (status !== 'all') filter.status = apiReviewStatus(status)
      return tab.value === 'entity'
        ? listCompileEntities(assetId, filter)
        : listCompileRelations(assetId, filter)
    })
    const results = await Promise.all(requests)
    const counts = { all: 0, pending: 0, passed: 0, rejected: 0 }
    statuses.forEach((status, index) => {
      const value = results[index]?.total || 0
      if (props.readonly) {
        counts.all = value
        counts.passed = value
      } else {
        counts[status] = value
      }
    })
    statusCounts.value = counts
  } catch {
    // 计数失败不阻塞列表展示
  }
  try {
    const status = props.readonly ? 'approved' : undefined
    const [entityResp, relationResp] = await Promise.all([
      listCompileEntities(assetId, { status, page: 1, page_size: 1 }),
      listCompileRelations(assetId, { status, page: 1, page_size: 1 }),
    ])
    tabTotals.value = { entity: entityResp.total || 0, relation: relationResp.total || 0 }
  } catch {
    // 忽略总数失败
  }
}

const load = async () => {
  if (!props.asset.id) return
  loading.value = true
  try {
    const typeKey = tab.value === 'entity' ? 'entity_type' : 'relation_type'
    const filter: Record<string, any> = {
      page: page.value,
      page_size: PAGE_SIZE,
    }
    if (typeFilter.value) filter[typeKey] = typeFilter.value
    if (keyword.value.trim()) filter.query = keyword.value.trim()
    if (props.readonly) {
      filter.status = 'approved'
    } else if (statusFilter.value !== 'all') {
      filter.status = apiReviewStatus(statusFilter.value)
    }
    if (tab.value === 'entity') {
      const resp = await listCompileEntities(props.asset.id, filter)
      entityRows.value = (resp.items || []).map(normalizeEntity)
      total.value = resp.total || 0
    } else {
      const resp = await listCompileRelations(props.asset.id, filter)
      relationRows.value = (resp.items || []).map((item: CompileRelation) => normalizeRelation(item))
      total.value = resp.total || 0
    }
    if (page.value > totalPages.value) page.value = totalPages.value
  } catch (e: any) {
    MessagePlugin.error(e?.message || '加载实例失败')
    entityRows.value = []
    relationRows.value = []
    total.value = 0
  } finally {
    loading.value = false
  }
  await fetchCounts()
}

const resetAndLoad = () => {
  page.value = 1
  selectedIds.value = []
  load()
}

const switchTab = (next: 'entity' | 'relation') => {
  if (tab.value === next) return
  tab.value = next
  statusFilter.value = 'all'
  typeFilter.value = ''
  keyword.value = ''
  resetAndLoad()
}

const setStatus = (value: 'all' | ReviewState) => {
  statusFilter.value = value
  page.value = 1
  selectedIds.value = []
  load()
}

const onKeywordInput = () => {
  if (keywordTimer !== null) window.clearTimeout(keywordTimer)
  keywordTimer = window.setTimeout(() => {
    page.value = 1
    selectedIds.value = []
    load()
  }, 260)
}

const onTypeChange = () => {
  page.value = 1
  selectedIds.value = []
  load()
}

const refresh = () => {
  load()
  MessagePlugin.success('实例列表已刷新')
}

const changePage = (delta: number) => {
  const next = page.value + delta
  if (next < 1 || next > totalPages.value) return
  page.value = next
  selectedIds.value = []
  load()
}

const allChecked = computed(() => rows.value.length > 0 && rows.value.every((row) => selectedIds.value.includes(row.id)))

const toggleSelect = (id: string) => {
  const index = selectedIds.value.indexOf(id)
  if (index >= 0) selectedIds.value.splice(index, 1)
  else selectedIds.value.push(id)
}

const toggleAll = (event: Event) => {
  const checked = (event.target as HTMLInputElement).checked
  if (checked) {
    selectedIds.value = Array.from(new Set([...selectedIds.value, ...rows.value.map((row) => row.id)]))
  } else {
    const pageIds = new Set(rows.value.map((row) => row.id))
    selectedIds.value = selectedIds.value.filter((id) => !pageIds.has(id))
  }
}

const batchApprove = async () => {
  if (props.readonly) {
    MessagePlugin.warning('组织共享空间为只读，不可通过实例')
    return
  }
  const ids = pendingSelectedIds.value
  if (!ids.length) {
    MessagePlugin.warning('请先勾选待审阅实例')
    return
  }
  try {
    const resp = await reviewCompileInstances(props.asset.id, {
      kind: tab.value,
      decision: 'approved',
      ids,
    })
    MessagePlugin.success(`已一键通过 ${resp.reviewed ?? ids.length} 条待审阅实例`)
    selectedIds.value = []
    await load()
    emit('changed')
  } catch (e: any) {
    MessagePlugin.error(e?.message || '批量通过失败')
  }
}

const mergeSelected = async () => {
  if (props.readonly) {
    MessagePlugin.warning('组织共享空间为只读，不可合并实例')
    return
  }
  if (!canMerge.value) {
    MessagePlugin.warning('请勾选两条同类型实体进行合并')
    return
  }
  const [target, source] = selectedRows.value
  try {
    const resp = await mergeCompileEntities(props.asset.id, {
      source_entity_id: source.id,
      target_entity_id: target.id,
    })
    MessagePlugin.success(
      `已合并：「${source.name}」并入「${target.name}」，迁移关系 ${resp.moved_relations} 条、合并重复关系 ${resp.merged_relations} 条`,
    )
    selectedIds.value = []
    await load()
    emit('changed')
  } catch (e: any) {
    MessagePlugin.error(e?.message || '合并失败')
  }
}

// 图谱节点点击 → 找到完整实例后打开审阅弹窗
const openFromGraphNode = async (node: CompileGraphNode) => {
  try {
    const resp = await listCompileEntities(props.asset.id, {
      query: node.name,
      page: 1,
      page_size: 20,
    })
    const matched = (resp.items || []).find((item) => item.id === node.id || item.name === node.name)
    if (matched) {
      openReview(normalizeEntity(matched))
      return
    }
  } catch {
    // 查询失败时退回使用图谱节点数据
  }
  const fallback: ReviewInstance = {
    id: node.id,
    kind: 'entity',
    name: node.name,
    type: node.entity_type || '未分类',
    label: node.label || '',
    confidence: Number(node.confidence ?? 0),
    state: mapReviewState(node.review_status),
    properties: node.properties || {},
    sourceRefs: [],
    chunkRefs: [],
    conflicts: [],
    qualityFlags: node.quality_flags || [],
  }
  openReview(fallback)
}

const openReview = (row: ReviewInstance) => {
  focusedId.value = row.id
  modalInstance.value = row
  modalVisible.value = true
}

const closeModal = () => {
  modalVisible.value = false
  load()
  if (pane.value === 'graph') graphRefreshToken.value += 1
}

const onModalChanged = () => {
  load()
  emit('changed')
  graphRefreshToken.value += 1
}

// 质量报告「去审阅」定位入口：按名称/ID 反查实例并直接打开弹窗
const openInstanceById = async (kind: 'entity' | 'relation', id: string, name: string) => {
  try {
    const filter = { query: name || undefined, page: 1, page_size: 30 }
    if (kind === 'entity') {
      const resp = await listCompileEntities(props.asset.id, filter)
      const matched = (resp.items || []).find((item: CompileEntity) => item.id === id || item.name === name)
      if (matched) {
        openReview(normalizeEntity(matched))
        return
      }
    } else {
      const resp = await listCompileRelations(props.asset.id, filter)
      const matched = (resp.items || []).find((item: CompileRelation) => item.id === id || item.name === name)
      if (matched) {
        openReview(normalizeRelation(matched))
        return
      }
    }
  } catch {
    // 查询失败时转提示
  }
  MessagePlugin.info('未在当前实例资产中找到该实例，请刷新列表后重试')
}

defineExpose({ openInstanceById, reload: load })

watch(
  () => props.asset.id,
  () => {
    // 审阅并发布实例步骤统一默认展示实例审阅视图（知识图谱资产可手动切到图谱视图）
    pane.value = 'review'
    tab.value = 'entity'
    statusFilter.value = 'all'
    typeFilter.value = ''
    keyword.value = ''
    selectedIds.value = []
    focusedId.value = ''
    modalVisible.value = false
    page.value = 1
    load()
  },
  { immediate: true },
)

watch(pane, (value) => {
  if (value === 'review') load()
})

onUnmounted(() => {
  if (keywordTimer !== null) window.clearTimeout(keywordTimer)
})
</script>

<template>
  <div class="panel">
    <div class="panel__head">
      <div>
        <div class="panel__eyebrow">Step 04 · Review</div>
        <div class="panel__title">
          {{ pane === 'graph' ? '图谱探索' : '实例审阅' }}
          <small>{{ props.asset.name }} · v{{ props.asset.current_version }}</small>
        </div>
        <div class="panel__sub">
          {{ props.readonly
            ? '组织共享空间（只读）：仅展示已发布资产与证据，不可编辑、拆分或审阅。'
            : pane === 'graph'
              ? '展示节点、关系与属性，点击节点打开审阅弹窗'
              : '点击实例进入审阅弹窗：来源引用 / 冲突对比 / 证据切片 / 编辑 / 拆分 / 通过或驳回 / 实例关系图谱；勾选待审阅实例可一键通过；恰好勾选 2 条同类型实体可合并' }}
        </div>
      </div>
      <div class="panel__acts">
        <div class="seg" role="group" aria-label="审阅视图切换">
          <button type="button" :class="{ 'is-on': pane === 'review' }" @click="pane = 'review'">实例审阅</button>
          <button type="button" :class="{ 'is-on': pane === 'graph' }" @click="pane = 'graph'">图谱视图</button>
        </div>
      </div>
    </div>

    <!-- 实例审阅列表 -->
    <div v-if="pane === 'review'">
      <div class="review-top review-top--tabs">
        <div class="seg" role="group" aria-label="实例类型切换">
          <button type="button" :class="{ 'is-on': tab === 'entity' }" @click="switchTab('entity')">
            对象实例 <span>{{ tabTotals.entity }}</span>
          </button>
          <button type="button" :class="{ 'is-on': tab === 'relation' }" @click="switchTab('relation')">
            关系实例 <span>{{ tabTotals.relation }}</span>
          </button>
        </div>
        <select v-model="typeFilter" class="field field--sm rt-type" aria-label="类型筛选" @change="onTypeChange">
          <option value="">全部类型</option>
          <option v-for="type in typeOptions" :key="type" :value="type">{{ type }}</option>
        </select>
        <input v-model="keyword" class="field field--sm rt-kw" placeholder="名称 / 关键词" aria-label="名称或关键词" @input="onKeywordInput" />
        <button class="btn btn--sm" type="button" :disabled="loading" @click="refresh">刷新</button>
      </div>

      <div class="review-top">
        <div v-if="showWriteControls" class="seg rt-status-seg" role="group" aria-label="审阅状态筛选">
          <button type="button" :class="{ 'is-on': statusFilter === 'all' }" @click="setStatus('all')">全部 <span>{{ statusCounts.all }}</span></button>
          <button type="button" :class="{ 'is-on': statusFilter === 'pending' }" @click="setStatus('pending')">待审阅 <span>{{ statusCounts.pending }}</span></button>
          <button type="button" :class="{ 'is-on': statusFilter === 'passed' }" @click="setStatus('passed')">已通过 <span>{{ statusCounts.passed }}</span></button>
          <button type="button" :class="{ 'is-on': statusFilter === 'rejected' }" @click="setStatus('rejected')">已驳回 <span>{{ statusCounts.rejected }}</span></button>
        </div>
        <span class="shown">已选 <b>{{ selectedIds.length }}</b> 条</span>
        <button
          v-if="showWriteControls && tab === 'entity'"
          class="btn btn--sm"
          type="button"
          :disabled="!canMerge"
          :title="canMerge ? '勾选两条同类型实体后可合并：第一条保留，第二条并入' : '勾选两条同类型对象实例后可合并'"
          @click="mergeSelected"
        >
          合并所选（{{ selectedIds.length }}/2）
        </button>
        <button
          v-if="showWriteControls"
          class="btn btn--sm btn--moss"
          type="button"
          :disabled="pendingSelectedIds.length === 0"
          title="仅勾选的待审阅实例会被通过"
          @click="batchApprove"
        >
          一键通过所选（{{ pendingSelectedIds.length }}）
        </button>
      </div>

      <div class="rt-wrap">
        <table class="rtable">
          <thead>
            <tr>
              <th v-if="showWriteControls" style="width: 28px">
                <input type="checkbox" aria-label="全选本页" :checked="allChecked" @change="toggleAll" />
              </th>
              <th style="width: 190px">名称 / 类型</th>
              <th>属性</th>
              <th style="width: 92px">证据</th>
              <th style="width: 68px">置信度</th>
              <th style="width: 96px">冲突</th>
              <th style="width: 78px">状态</th>
              <th style="width: 58px">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="row in rows"
              :key="row.id"
              :class="{ 'is-focus': row.id === focusedId }"
              @click="openReview(row)"
            >
              <td v-if="showWriteControls">
                <input
                  type="checkbox"
                  :checked="selectedIds.includes(row.id)"
                  :aria-label="`选择 ${row.name}`"
                  @click.stop
                  @change="toggleSelect(row.id)"
                />
              </td>
              <td>
                <div class="ent">{{ row.name }}</div>
                <div class="ent-type">{{ row.type }}{{ row.kind === 'relation' ? ' · 关系' : '' }}</div>
              </td>
              <td>
                <div class="rt-props" :title="propsSummary(row)">{{ propsSummary(row) }}</div>
              </td>
              <td>
                <div class="rt-meta">文档 {{ row.sourceRefs.length }}<br />切片 {{ row.chunkRefs.length }}</div>
              </td>
              <td>
                <!-- 低置信度阈值与质量报告默认口径一致（0.85），低于阈值高亮提示 -->
                <span
                  class="rt-conf"
                  :class="{ 'is-low': row.confidence < 0.85 }"
                  :title="row.confidence < 0.85 ? '低置信度（低于 0.85）' : '当前置信度'"
                >{{ row.confidence.toFixed(2) }}</span>
              </td>
              <td>
                <span v-if="row.conflicts.length" class="pill pill--red"><i></i>冲突 {{ row.conflicts.length }}</span>
                <span v-else-if="row.qualityFlags.length" class="pill pill--amber"><i></i>质量提示 {{ row.qualityFlags.length }}</span>
                <span v-else class="src">—</span>
              </td>
              <td>
                <span :class="STATE_PILL[row.state]"><i></i>{{ row.state === 'pending' ? '待审阅' : row.state === 'passed' ? '已通过' : '已驳回' }}</span>
              </td>
              <td class="rt-actions">
                <button class="btn btn--sm btn--moss" type="button" @click.stop="openReview(row)">审阅</button>
              </td>
            </tr>
            <tr v-if="!loading && rows.length === 0">
              <td :colspan="showWriteControls ? 8 : 7" style="text-align: center; padding: 26px; color: var(--muted)">
                {{ loading ? '加载中…' : props.readonly ? '暂无可查看的已发布实例' : '没有符合筛选条件的实例' }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div class="rt-pager">
        <span class="rt-pager__meta">
          共 <b>{{ total }}</b> 条 · 第 <b>{{ page }}</b> / <b>{{ totalPages }}</b> 页{{ props.readonly ? ' · 仅已发布' : '' }}
        </span>
        <span style="flex: 1"></span>
        <button class="btn btn--sm" type="button" :disabled="page <= 1" @click="changePage(-1)">上一页</button>
        <button class="btn btn--sm" type="button" :disabled="page >= totalPages" @click="changePage(1)">下一页</button>
      </div>

      <div class="review-foot">
        <span class="hint">
          点击任意实例进入大弹窗审阅；勾选待审阅实例可「一键通过所选」；恰好勾选 2 条同类型实体可「合并所选」；仅已通过实例进入发布快照
        </span>
        <span style="flex: 1"></span>
        <button v-if="showWriteControls" class="btn btn--sm btn--moss" type="button" @click="emit('publish')">发布实例</button>
      </div>
    </div>

    <!-- 图谱视图 -->
    <CompileAssetGraph
      v-else
      :asset-id="props.asset.id"
      :readonly="props.readonly"
      :refresh-token="graphRefreshToken"
      @select="openFromGraphNode"
    />

    <CompileInstanceReviewModal
      :visible="modalVisible"
      :asset-id="props.asset.id"
      :schema="props.schema"
      :readonly="props.readonly"
      :instance="modalInstance"
      @close="closeModal"
      @changed="onModalChanged"
    />
  </div>
</template>

<style scoped>
.review-top .seg span {
  font-family: var(--mono, monospace);
  font-size: 9px;
  color: var(--muted, #8b9088);
  margin-left: 2px;
}
</style>
