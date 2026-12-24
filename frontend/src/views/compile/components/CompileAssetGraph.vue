<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { getCompileGraph } from '@/api/compile'
import type { CompileGraphEdge, CompileGraphNode } from '@/api/compile/types'
import { mapReviewState, STATE_LABEL, truncateText } from '../utils'
import {
  graphNodeRadius,
  initialGraphViewport,
  stepGraphLayout,
  type ForceNode,
  type LayoutPlacement,
} from '@/views/knowledge/wiki/wikiGraphLayout'

const props = defineProps<{
  assetId: string
  readonly?: boolean
  refreshToken?: number
}>()
const emit = defineEmits<{ (e: 'select', node: CompileGraphNode): void }>()

// 画布尺寸：与页面其它图谱视图一致，保证足够的浏览高度
const W = 1000
const H = 560
const NODE_PALETTE = ['#2563eb', '#059669', '#d97706', '#7c3aed', '#dc2626', '#0891b2', '#4f46e5', '#be185d']

const svgRef = ref<SVGSVGElement | null>(null)
const loading = ref(false)
const nodes = ref<CompileGraphNode[]>([])
const edges = ref<CompileGraphEdge[]>([])
const statusFilter = ref<'all' | 'pending' | 'passed' | 'rejected'>('all')
const nodeLimit = ref(12)

const positions = ref<Map<string, { x: number; y: number; r: number }>>(new Map())
const viewport = ref({ scale: 1, x: 0, y: 0 })
const selectedNodeId = ref('')
const selectedEdgeId = ref('')
const hoveredNodeId = ref('')

const stateOf = (node: CompileGraphNode) => mapReviewState(node.review_status)

// 只读空间仅展示已通过（已发布）节点
const baseNodes = computed(() =>
  props.readonly ? nodes.value.filter((n) => stateOf(n) === 'passed') : nodes.value,
)
const baseIds = computed(() => new Set(baseNodes.value.map((n) => n.id)))
const baseEdges = computed(() =>
  edges.value.filter((e) => baseIds.value.has(e.source) && baseIds.value.has(e.target)),
)
const counts = computed(() => {
  const c = { all: baseNodes.value.length, pending: 0, passed: 0, rejected: 0 }
  for (const node of baseNodes.value) {
    c[stateOf(node)] += 1
  }
  return c
})

const displayNodes = computed(() => {
  const filtered = baseNodes.value.filter(
    (node) => statusFilter.value === 'all' || stateOf(node) === statusFilter.value,
  )
  return filtered.slice(0, nodeLimit.value)
})
const displayIds = computed(() => new Set(displayNodes.value.map((n) => n.id)))
const displayEdges = computed(() =>
  baseEdges.value.filter((e) => displayIds.value.has(e.source) && displayIds.value.has(e.target)),
)

const nodeById = computed(() => new Map(baseNodes.value.map((n) => [n.id, n])))
const typeColors = computed(() => {
  const unique = Array.from(new Set(displayNodes.value.map((n) => n.entity_type))).sort()
  return new Map(unique.map((t, i) => [t, NODE_PALETTE[i % NODE_PALETTE.length]]))
})
const typeLegend = computed(() =>
  Array.from(typeColors.value.entries()).slice(0, 8).map(([type, color]) => ({ type, color })),
)

const selectedNode = computed<CompileGraphNode | null>(() =>
  selectedNodeId.value ? nodeById.value.get(selectedNodeId.value) || null : null,
)
const selectedEdge = computed<CompileGraphEdge | null>(() =>
  selectedEdgeId.value ? edges.value.find((e) => e.id === selectedEdgeId.value) || null : null,
)
const connectedEdges = computed(() => {
  if (!selectedNode.value) return []
  const id = selectedNode.value.id
  return edges.value.filter((e) => e.source === id || e.target === id)
})

// 高亮上下文：选中或悬停节点时，突出其关联边与邻居
const activeNodeId = computed(() => selectedNodeId.value || hoveredNodeId.value)
const highlightedNodeIds = computed(() => {
  const ids = new Set<string>()
  const active = activeNodeId.value
  if (!active) return ids
  ids.add(active)
  for (const edge of displayEdges.value) {
    if (edge.source === active) ids.add(edge.target)
    if (edge.target === active) ids.add(edge.source)
  }
  return ids
})

const edgeGeometry = computed(() => {
  const map = new Map<string, { x1: number; y1: number; x2: number; y2: number; mx: number; my: number }>()
  for (const edge of displayEdges.value) {
    const s = positions.value.get(edge.source)
    const t = positions.value.get(edge.target)
    if (!s || !t) continue
    map.set(edge.id, {
      x1: s.x,
      y1: s.y,
      x2: t.x,
      y2: t.y,
      mx: (s.x + t.x) / 2,
      my: (s.y + t.y) / 2,
    })
  }
  return map
})

interface RenderEdge {
  edge: CompileGraphEdge
  x1: number
  y1: number
  x2: number
  y2: number
  mx: number
  my: number
}
const renderEdges = computed<RenderEdge[]>(() => {
  const list: RenderEdge[] = []
  for (const edge of displayEdges.value) {
    const geo = edgeGeometry.value.get(edge.id)
    if (geo) list.push({ edge, ...geo })
  }
  return list
})

const isEdgeHighlighted = (edge: CompileGraphEdge) => {
  if (selectedEdgeId.value === edge.id) return true
  const active = activeNodeId.value
  return Boolean(active && (edge.source === active || edge.target === active))
}
const isEdgeDimmed = (edge: CompileGraphEdge) =>
  Boolean(activeNodeId.value) && !isEdgeHighlighted(edge)

const edgeLabel = (edge: CompileGraphEdge) => edge.label || edge.relation_type || '关系'
const statusLabel = (status: string) => {
  if (status === 'approved') return '已通过'
  if (status === 'rejected') return '已驳回'
  return '待审阅'
}
const stateStroke = (node: CompileGraphNode) => {
  const state = stateOf(node)
  if (state === 'pending') return 'var(--amber, #d97706)'
  if (state === 'passed') return 'var(--moss, #0b6b44)'
  if (state === 'rejected') return 'var(--red, #dc2626)'
  return 'var(--line-2, #cbd5e1)'
}
const shortName = (name: string) => (name.length > 12 ? `${name.slice(0, 12)}…` : name)

/* ---------- 力导向布局 ---------- */
const resetViewport = () => {
  const points = Array.from(positions.value.values())
  viewport.value = initialGraphViewport(points, W, H)
}

const layout = () => {
  const list = displayNodes.value
  const total = Math.max(1, list.length)
  const forceNodes: ForceNode[] = list.map((node, i) => {
    const angle = (i / total) * Math.PI * 2
    const ring = i % 2 === 0 ? 200 : 120
    return {
      slug: node.id,
      x: Math.cos(angle) * ring,
      y: Math.sin(angle) * ring,
      vx: 0,
      vy: 0,
      linkCount: node.degree || 0,
      pinned: false,
    }
  })
  const links = displayEdges.value
    .filter((e) => e.source !== e.target)
    .map((e) => ({ source: e.source, target: e.target }))
  const placements = new Map<string, LayoutPlacement>()
  const steps = 160
  for (let i = 0; i < steps; i++) {
    stepGraphLayout(forceNodes, links, placements, Math.max(0.05, 1 - i / steps))
  }
  const next = new Map<string, { x: number; y: number; r: number }>()
  for (const fn of forceNodes) {
    next.set(fn.slug, { x: fn.x, y: fn.y, r: Math.max(9, graphNodeRadius(fn.linkCount)) })
  }
  positions.value = next
  selectedNodeId.value = ''
  selectedEdgeId.value = ''
  hoveredNodeId.value = ''
  resetViewport()
}

const load = async () => {
  if (!props.assetId) return
  loading.value = true
  try {
    const resp = await getCompileGraph(props.assetId, { limit: 300 })
    nodes.value = resp.nodes || []
    edges.value = resp.edges || []
    layout()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '加载图谱失败')
    nodes.value = []
    edges.value = []
    positions.value = new Map()
  } finally {
    loading.value = false
  }
}

watch(
  () => props.assetId,
  () => {
    statusFilter.value = 'all'
    nodeLimit.value = 12
    load()
  },
)
watch(
  () => props.refreshToken,
  () => load(),
)
watch([statusFilter, nodeLimit], () => layout())
onMounted(load)

/* ---------- 交互：缩放 / 平移 / 拖拽节点 / 选中 ---------- */
interface PanDrag {
  startX: number
  startY: number
  originX: number
  originY: number
}
interface NodeDrag {
  id: string
  startX: number
  startY: number
  originX: number
  originY: number
  moved: boolean
}
const panDrag = ref<PanDrag | null>(null)
const nodeDrag = ref<NodeDrag | null>(null)

/** 把客户端坐标转换为 SVG viewBox 坐标 */
const clientToSvg = (clientX: number, clientY: number) => {
  const svg = svgRef.value
  if (!svg) return { x: 0, y: 0 }
  const pt = svg.createSVGPoint()
  pt.x = clientX
  pt.y = clientY
  const ctm = svg.getScreenCTM()
  if (!ctm) return { x: 0, y: 0 }
  const p = pt.matrixTransform(ctm.inverse())
  return { x: p.x, y: p.y }
}

const onWheel = (event: WheelEvent) => {
  const p = clientToSvg(event.clientX, event.clientY)
  const vp = viewport.value
  const factor = event.deltaY > 0 ? 0.9 : 1.1
  const nextScale = Math.max(0.35, Math.min(3, vp.scale * factor))
  if (nextScale === vp.scale) return
  const worldX = (p.x - vp.x) / vp.scale
  const worldY = (p.y - vp.y) / vp.scale
  viewport.value = {
    scale: nextScale,
    x: p.x - worldX * nextScale,
    y: p.y - worldY * nextScale,
  }
}

const onBackgroundPointerDown = (event: PointerEvent) => {
  if (event.button !== 0) return
  const p = clientToSvg(event.clientX, event.clientY)
  panDrag.value = { startX: p.x, startY: p.y, originX: viewport.value.x, originY: viewport.value.y }
  svgRef.value?.setPointerCapture(event.pointerId)
}

const onNodePointerDown = (event: PointerEvent, node: CompileGraphNode) => {
  if (event.button !== 0) return
  event.stopPropagation()
  const pos = positions.value.get(node.id)
  if (!pos) return
  const p = clientToSvg(event.clientX, event.clientY)
  nodeDrag.value = {
    id: node.id,
    startX: p.x,
    startY: p.y,
    originX: pos.x,
    originY: pos.y,
    moved: false,
  }
  svgRef.value?.setPointerCapture(event.pointerId)
}

const onPointerMove = (event: PointerEvent) => {
  if (panDrag.value) {
    const p = clientToSvg(event.clientX, event.clientY)
    viewport.value = {
      ...viewport.value,
      x: panDrag.value.originX + (p.x - panDrag.value.startX),
      y: panDrag.value.originY + (p.y - panDrag.value.startY),
    }
    return
  }
  const drag = nodeDrag.value
  if (!drag) return
  const p = clientToSvg(event.clientX, event.clientY)
  const dx = (p.x - drag.startX) / viewport.value.scale
  const dy = (p.y - drag.startY) / viewport.value.scale
  if (!drag.moved && Math.hypot(p.x - drag.startX, p.y - drag.startY) < 2) return
  drag.moved = true
  const cur = positions.value.get(drag.id)
  if (!cur) return
  const next = new Map(positions.value)
  next.set(drag.id, { ...cur, x: drag.originX + dx, y: drag.originY + dy })
  positions.value = next
}

const onPointerUp = (event: PointerEvent) => {
  if (svgRef.value?.hasPointerCapture(event.pointerId)) {
    svgRef.value.releasePointerCapture(event.pointerId)
  }
  if (panDrag.value) {
    panDrag.value = null
    return
  }
  const drag = nodeDrag.value
  nodeDrag.value = null
  if (!drag) return
  if (!drag.moved) {
    // 未发生位移视为点击：选中节点查看详情
    selectedEdgeId.value = ''
    selectedNodeId.value = selectedNodeId.value === drag.id ? '' : drag.id
  }
}

const onEdgeClick = (event: MouseEvent, edge: CompileGraphEdge) => {
  event.stopPropagation()
  selectedNodeId.value = ''
  selectedEdgeId.value = selectedEdgeId.value === edge.id ? '' : edge.id
}

const clearSelection = () => {
  selectedNodeId.value = ''
  selectedEdgeId.value = ''
}

const selectNeighbor = (entityId: string) => {
  selectedEdgeId.value = ''
  selectedNodeId.value = entityId
}

const openReview = (node: CompileGraphNode) => {
  emit('select', node)
}
</script>

<template>
  <div class="graph-pane">
    <div class="graph-toolbar">
      <div class="seg" role="group" aria-label="图谱状态筛选">
        <button type="button" :class="{ 'is-on': statusFilter === 'all' }" @click="statusFilter = 'all'">
          全部 <span>{{ counts.all }}</span>
        </button>
        <button v-if="!props.readonly" type="button" :class="{ 'is-on': statusFilter === 'pending' }" @click="statusFilter = 'pending'">
          待审阅 <span>{{ counts.pending }}</span>
        </button>
        <button type="button" :class="{ 'is-on': statusFilter === 'passed' }" @click="statusFilter = 'passed'">
          已通过 <span>{{ counts.passed }}</span>
        </button>
        <button v-if="!props.readonly" type="button" :class="{ 'is-on': statusFilter === 'rejected' }" @click="statusFilter = 'rejected'">
          已驳回 <span>{{ counts.rejected }}</span>
        </button>
      </div>
      <label class="graph-limit">
        节点上限
        <select v-model.number="nodeLimit" class="field field--sm" aria-label="节点上限">
          <option :value="8">8</option>
          <option :value="12">12</option>
          <option :value="20">20</option>
        </select>
      </label>
      <button class="btn btn--sm" type="button" @click="resetViewport">适应视图</button>
      <button class="btn btn--sm" type="button" :disabled="loading" @click="load">刷新</button>
      <span class="shown" style="margin-left: auto">
        显示 {{ displayNodes.length }} 个节点 / {{ displayEdges.length }} 条关系（共 {{ baseNodes.length }} 个节点 / {{ baseEdges.length }} 条关系）
      </span>
    </div>

    <div class="cg-body">
      <div class="graph-wrap cg-canvas">
        <div v-if="loading" class="rp-muted" style="padding: 40px; text-align: center">加载图谱中…</div>
        <div v-else-if="displayNodes.length === 0" class="cg-empty">
          {{ props.readonly ? '暂无可查看的已发布图谱节点' : '当前筛选条件下暂无图谱节点' }}
        </div>
        <svg
          v-else
          ref="svgRef"
          class="cg-svg"
          :viewBox="`0 0 ${W} ${H}`"
          preserveAspectRatio="xMidYMid meet"
          role="img"
          aria-label="资产知识图谱"
          @wheel.prevent="onWheel"
          @pointerdown="onBackgroundPointerDown"
          @pointermove="onPointerMove"
          @pointerup="onPointerUp"
          @pointercancel="onPointerUp"
          @click="clearSelection"
        >
          <g :transform="`translate(${viewport.x} ${viewport.y}) scale(${viewport.scale})`">
            <!-- 连线 -->
            <template v-for="item in renderEdges" :key="item.edge.id">
              <line
                class="cg-edge"
                :class="{ 'is-hi': isEdgeHighlighted(item.edge), 'is-dim': isEdgeDimmed(item.edge) }"
                :x1="item.x1"
                :y1="item.y1"
                :x2="item.x2"
                :y2="item.y2"
                @click="onEdgeClick($event, item.edge)"
              />
            </template>
            <!-- 关系标签：仅高亮边显示，避免密集图谱文字重叠 -->
            <template v-for="item in renderEdges" :key="`label-${item.edge.id}`">
              <text
                v-if="isEdgeHighlighted(item.edge)"
                class="cg-edge-label"
                :x="item.mx"
                :y="item.my - 6"
                text-anchor="middle"
              >
                {{ truncateText(edgeLabel(item.edge), 14) }}
              </text>
            </template>
            <!-- 节点 -->
            <template v-for="node in displayNodes" :key="node.id">
              <g
                v-if="positions.get(node.id)"
                :data-graph-node="node.id"
                class="cg-node"
                :class="{
                  'is-selected': selectedNodeId === node.id,
                  'is-dim': activeNodeId && !highlightedNodeIds.has(node.id),
                }"
                :transform="`translate(${positions.get(node.id)!.x} ${positions.get(node.id)!.y})`"
                @pointerdown="onNodePointerDown($event, node)"
                @mouseenter="hoveredNodeId = node.id"
                @mouseleave="hoveredNodeId = ''"
                @dblclick.stop="openReview(node)"
              >
                <title>{{ node.name }} · {{ node.entity_type }} · {{ STATE_LABEL[stateOf(node)] }}</title>
                <circle
                  v-if="selectedNodeId === node.id || hoveredNodeId === node.id"
                  class="cg-node-ring"
                  :r="positions.get(node.id)!.r + 5"
                  :stroke="typeColors.get(node.entity_type) || '#2563eb'"
                />
                <circle
                  class="cg-node-circle"
                  :r="positions.get(node.id)!.r"
                  :fill="typeColors.get(node.entity_type) || '#2563eb'"
                  :stroke="stateStroke(node)"
                  stroke-width="2.5"
                />
                <text
                  class="cg-node-label"
                  text-anchor="middle"
                  :y="positions.get(node.id)!.r + 15"
                >
                  {{ shortName(node.name) }}
                </text>
              </g>
            </template>
          </g>
        </svg>
      </div>

      <!-- 右侧详情面板：参考知识图谱视图，点击节点/关系查看详情 -->
      <aside class="cg-detail">
        <template v-if="selectedNode">
          <div class="cg-detail-head">
            <div class="cg-detail-name">{{ selectedNode.name }}</div>
            <span class="cg-type-badge" :style="{ borderColor: typeColors.get(selectedNode.entity_type), color: typeColors.get(selectedNode.entity_type) }">
              {{ selectedNode.entity_type }}
            </span>
          </div>
          <div class="cg-detail-meta">
            {{ STATE_LABEL[stateOf(selectedNode)] }} · 置信度 {{ Number(selectedNode.confidence ?? 0).toFixed(2) }} · 连接 {{ selectedNode.degree }}
          </div>
          <button class="btn btn--sm btn--moss" type="button" @click="openReview(selectedNode)">审阅该实例</button>
          <div v-if="selectedNode.quality_flags?.length" class="cg-flags">
            <span v-for="flag in selectedNode.quality_flags" :key="flag" class="cg-flag">{{ flag }}</span>
          </div>
          <div class="cg-detail-sec">属性</div>
          <div v-if="Object.keys(selectedNode.properties || {}).length" class="cg-props">
            <div v-for="(value, key) in selectedNode.properties" :key="key" class="cg-prop-row">
              <span class="cg-prop-k">{{ key }}</span>
              <span class="cg-prop-v">{{ typeof value === 'string' ? value : JSON.stringify(value) }}</span>
            </div>
          </div>
          <div v-else class="cg-detail-empty">暂无属性</div>
          <div class="cg-detail-sec">关联关系（{{ connectedEdges.length }}）</div>
          <div v-if="connectedEdges.length === 0" class="cg-detail-empty">暂无关系</div>
          <button
            v-for="edge in connectedEdges"
            :key="edge.id"
            class="cg-rel-item"
            type="button"
            @click="selectedNodeId = ''; selectedEdgeId = edge.id"
          >
            <span class="cg-rel-type">{{ edgeLabel(edge) }}</span>
            <span class="cg-rel-end">
              {{ shortName(nodeById.get(edge.source)?.name || '?') }} → {{ shortName(nodeById.get(edge.target)?.name || '?') }}
            </span>
          </button>
        </template>
        <template v-else-if="selectedEdge">
          <div class="cg-detail-head">
            <div class="cg-detail-name">{{ edgeLabel(selectedEdge) }}</div>
            <span class="cg-type-badge">{{ selectedEdge.relation_type }}</span>
          </div>
          <div class="cg-detail-meta">{{ statusLabel(selectedEdge.review_status) }} · 置信度 {{ Number(selectedEdge.confidence ?? 0).toFixed(2) }}</div>
          <div class="cg-detail-sec">端点</div>
          <button class="cg-rel-item" type="button" @click="selectNeighbor(selectedEdge.source)">
            <span class="cg-rel-type">起点</span>
            <span class="cg-rel-end">{{ nodeById.get(selectedEdge.source)?.name || selectedEdge.source }}</span>
          </button>
          <button class="cg-rel-item" type="button" @click="selectNeighbor(selectedEdge.target)">
            <span class="cg-rel-type">终点</span>
            <span class="cg-rel-end">{{ nodeById.get(selectedEdge.target)?.name || selectedEdge.target }}</span>
          </button>
          <div class="cg-detail-sec">属性</div>
          <pre class="cg-json">{{ JSON.stringify(selectedEdge.properties || {}, null, 2) }}</pre>
        </template>
        <div v-else class="cg-detail-empty cg-detail-hint">
          点击节点或关系查看详情<br />滚轮缩放 · 拖拽平移 · 拖动节点调整布局
        </div>
      </aside>
    </div>

    <div class="g-legend">
      <span v-if="!props.readonly"><i style="background: var(--amber)"></i>待审阅</span>
      <span><i style="background: var(--moss)"></i>已通过</span>
      <span v-if="!props.readonly"><i style="background: var(--red)"></i>已驳回</span>
      <span v-for="item in typeLegend" :key="item.type">
        <i :style="{ background: item.color }"></i>{{ item.type }}
      </span>
      <span>单击节点查看详情，双击或点击「审阅该实例」打开审阅弹窗；滚轮缩放、拖拽平移、拖动节点调整布局</span>
    </div>
  </div>
</template>

<style scoped>
.graph-pane {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.graph-toolbar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.graph-toolbar .seg button span {
  font-family: var(--mono, monospace);
  font-size: 9px;
  color: var(--muted, #8b9088);
  margin-left: 2px;
}
.cg-body {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 250px;
  gap: 10px;
  align-items: stretch;
}
@media (max-width: 1000px) {
  .cg-body {
    grid-template-columns: 1fr;
  }
}
.graph-wrap.cg-canvas {
  height: 580px;
  position: relative;
  background:
    radial-gradient(circle at 1px 1px, color-mix(in srgb, var(--line-2, #cbd5e1) 55%, transparent) 1px, transparent 0) 0 0 / 18px 18px,
    var(--surface-soft, #fafafa);
}
.cg-canvas .cg-svg {
  display: block;
  width: 100%;
  height: 580px;
  cursor: grab;
  user-select: none;
  touch-action: none;
}
.cg-canvas .cg-svg:active {
  cursor: grabbing;
}
.cg-empty {
  padding: 48px;
  text-align: center;
  color: var(--muted, #9ca3af);
  font-size: 12px;
}
.cg-edge {
  stroke: var(--line-2, #cbd5e1);
  stroke-width: 1.4;
  stroke-opacity: 0.85;
  cursor: pointer;
  transition: stroke 0.16s, stroke-width 0.16s, stroke-opacity 0.16s;
}
.cg-edge.is-hi {
  stroke: var(--moss, #0b6b44);
  stroke-width: 2.2;
  stroke-opacity: 1;
}
.cg-edge.is-dim {
  stroke-opacity: 0.18;
}
.cg-edge-label {
  font-family: var(--mono, monospace);
  font-size: 9.5px;
  fill: var(--moss, #0b6b44);
  paint-order: stroke;
  stroke: var(--surface-soft, #fafafa);
  stroke-width: 3px;
  stroke-linejoin: round;
  pointer-events: none;
}
.cg-node {
  cursor: pointer;
  transition: opacity 0.16s;
}
.cg-node.is-dim {
  opacity: 0.22;
}
.cg-node-circle {
  transition: stroke-width 0.16s;
}
.cg-node.is-selected .cg-node-circle {
  stroke-width: 4;
}
.cg-node-ring {
  fill: none;
  stroke-width: 1.5;
  stroke-opacity: 0.55;
  pointer-events: none;
}
.cg-node-label {
  font-family: var(--sans, sans-serif);
  font-size: 10.5px;
  fill: var(--ink-2, #374151);
  paint-order: stroke;
  stroke: var(--surface-soft, #fafafa);
  stroke-width: 3px;
  stroke-linejoin: round;
  pointer-events: none;
}
.cg-detail {
  border: 1px solid var(--line, #e5e7eb);
  border-radius: 10px;
  background: var(--card, #fff);
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-height: 580px;
  overflow: auto;
  min-width: 0;
}
.cg-detail-head {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.cg-detail-name {
  font-size: 13px;
  font-weight: 600;
  color: var(--ink, #1f2937);
  word-break: break-word;
}
.cg-type-badge {
  padding: 1px 7px;
  border-radius: 999px;
  border: 1px solid var(--line-2, #cbd5e1);
  font-family: var(--mono, monospace);
  font-size: 9px;
  color: var(--muted, #6b7280);
  white-space: nowrap;
}
.cg-detail-meta {
  font-family: var(--mono, monospace);
  font-size: 9.5px;
  line-height: 1.6;
  color: var(--muted, #6b7280);
}
.cg-detail-sec {
  margin-top: 4px;
  font-family: var(--mono, monospace);
  font-size: 9px;
  letter-spacing: 0.12em;
  text-transform: uppercase;
  color: var(--muted, #6b7280);
}
.cg-props {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.cg-prop-row {
  display: grid;
  grid-template-columns: minmax(60px, 0.8fr) minmax(0, 1.2fr);
  gap: 6px;
  font-size: 11px;
  line-height: 1.5;
}
.cg-prop-k {
  font-family: var(--mono, monospace);
  font-size: 10px;
  color: var(--ink-2, #4b5563);
  word-break: break-all;
}
.cg-prop-v {
  color: var(--ink, #1f2937);
  word-break: break-word;
}
.cg-json {
  margin: 0;
  padding: 7px 8px;
  border: 1px solid var(--line, #e5e7eb);
  border-radius: 7px;
  background: var(--surface-soft, #f9fafb);
  font-family: var(--mono, monospace);
  font-size: 10px;
  line-height: 1.6;
  color: var(--ink-2, #4b5563);
  white-space: pre-wrap;
  word-break: break-all;
  max-height: 160px;
  overflow: auto;
}
.cg-flags {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}
.cg-flag {
  padding: 1px 6px;
  border-radius: 4px;
  background: var(--amber-bg, #fef3c7);
  color: var(--amber, #92400e);
  font-size: 10px;
}
.cg-rel-item {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
  width: 100%;
  padding: 6px 7px;
  border: 1px solid var(--line, #e5e7eb);
  border-radius: 7px;
  background: var(--card, #fff);
  text-align: left;
  cursor: pointer;
  font-size: 11px;
}
.cg-rel-item:hover {
  border-color: var(--moss, #0b6b44);
  background: var(--moss-tint, #f0fdf4);
}
.cg-rel-type {
  font-weight: 600;
  color: var(--ink, #1f2937);
}
.cg-rel-end {
  color: var(--muted, #6b7280);
  font-size: 10.5px;
}
.cg-detail-empty {
  padding: 6px 0;
  font-size: 11px;
  color: var(--muted, #9ca3af);
}
.cg-detail-hint {
  text-align: center;
  padding: 28px 8px;
  line-height: 1.9;
}
.cg-detail .btn--moss {
  align-self: flex-start;
}
</style>
