<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { getCompileGraph } from '@/api/compile'
import type { CompileGraphEdge, CompileGraphNode, CompileGraphResponse } from '@/api/compile/types'
import {
  graphNodeRadius,
  initialGraphViewport,
  stepGraphLayout,
  type ForceNode,
  type LayoutPlacement,
} from '@/views/knowledge/wiki/wikiGraphLayout'

const props = defineProps<{ assetId: string; refreshToken?: number }>()
const emit = defineEmits<{ (e: 'locate', payload: { entityType: string; query: string }): void }>()

const SVG_W = 960
const SVG_H = 560
const NODE_PALETTE = ['#2563eb', '#059669', '#d97706', '#7c3aed', '#dc2626', '#0891b2', '#4f46e5', '#be185d']

const loading = ref(false)
const statusFilter = ref('')
const graph = ref<CompileGraphResponse | null>(null)
const positions = ref<Map<string, { x: number; y: number; r: number }>>(new Map())
const selectedNodeId = ref('')
const selectedEdgeId = ref('')
const viewport = ref({ scale: 1, x: 0, y: 0 })

const nodes = computed(() => graph.value?.nodes || [])
const edges = computed(() => graph.value?.edges || [])
const nodeById = computed(() => new Map(nodes.value.map((n) => [n.id, n])))
const typeColors = computed(() => {
  const unique = Array.from(new Set(nodes.value.map((n) => n.entity_type))).sort()
  return new Map(unique.map((t, i) => [t, NODE_PALETTE[i % NODE_PALETTE.length]]))
})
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

// 复用 wikiGraphLayout 的力导向布局：节点按度数决定半径，边作为弹簧连接。
const layout = () => {
  const resp = graph.value
  if (!resp) return
  const list = resp.nodes || []
  const total = Math.max(1, list.length)
  const forceNodes: ForceNode[] = list.map((node, i) => {
    const angle = (i / total) * Math.PI * 2
    const radius = 180 + (i % 5) * 26
    return {
      slug: node.id,
      x: Math.cos(angle) * radius,
      y: Math.sin(angle) * radius,
      vx: 0,
      vy: 0,
      linkCount: node.degree || 0,
      pinned: false,
    }
  })
  const links = (resp.edges || [])
    .filter((e) => e.source !== e.target)
    .map((e) => ({ source: e.source, target: e.target }))
  const placements = new Map<string, LayoutPlacement>()
  const steps = 160
  for (let i = 0; i < steps; i++) {
    stepGraphLayout(forceNodes, links, placements, Math.max(0.05, 1 - i / steps))
  }
  const next = new Map<string, { x: number; y: number; r: number }>()
  for (const fn of forceNodes) {
    next.set(fn.slug, { x: fn.x, y: fn.y, r: graphNodeRadius(fn.linkCount) })
  }
  positions.value = next
  resetViewport()
}

const resetViewport = () => {
  const points = Array.from(positions.value.values())
  viewport.value = initialGraphViewport(points, SVG_W, SVG_H)
}

const load = async () => {
  if (!props.assetId) return
  loading.value = true
  try {
    graph.value = await getCompileGraph(props.assetId, {
      status: statusFilter.value || undefined,
      limit: 300,
    })
    selectedNodeId.value = ''
    selectedEdgeId.value = ''
    layout()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '加载图谱失败')
  } finally {
    loading.value = false
  }
}

const selectNode = (id: string) => {
  selectedEdgeId.value = ''
  selectedNodeId.value = id
}
const selectEdge = (id: string) => {
  selectedNodeId.value = ''
  selectedEdgeId.value = id
}
const clearSelection = () => {
  selectedNodeId.value = ''
  selectedEdgeId.value = ''
}
const locateSelectedNode = () => {
  if (!selectedNode.value) return
  emit('locate', { entityType: selectedNode.value.entity_type, query: selectedNode.value.name })
}

const edgeLabel = (edge: CompileGraphEdge) => edge.label || edge.relation_type
const statusLabel = (status: string) => {
  if (status === 'approved') return '已通过'
  if (status === 'rejected') return '已驳回'
  return '待审阅'
}
const shortName = (name: string) => (name.length > 10 ? `${name.slice(0, 10)}…` : name)

interface EdgeGeometry {
  x1: number
  y1: number
  x2: number
  y2: number
  mx: number
  my: number
}
const edgeGeometry = computed(() => {
  const map = new Map<string, EdgeGeometry>()
  for (const edge of edges.value) {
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
const selectedEdgeLabelGeo = computed<EdgeGeometry | null>(() => {
  if (!selectedEdge.value) return null
  return edgeGeometry.value.get(selectedEdge.value.id) || null
})

watch([() => props.assetId, () => props.refreshToken, statusFilter], load)
onMounted(load)
</script>

<template>
  <div class="graph-view">
    <div class="graph-toolbar">
      <div class="graph-filters">
        <select v-model="statusFilter" class="input select">
          <option value="">全部状态</option>
          <option value="pending">待审阅</option>
          <option value="approved">已通过</option>
          <option value="rejected">已驳回</option>
        </select>
        <button class="btn" @click="load">刷新</button>
        <button class="btn" @click="resetViewport">适应视图</button>
      </div>
      <div class="graph-meta">
        节点 {{ graph?.total_nodes || 0 }} · 关系 {{ graph?.total_edges || 0 }}
      </div>
    </div>

    <div class="graph-body">
      <div class="graph-canvas">
        <div v-if="loading" class="graph-empty">加载图谱中…</div>
        <div v-else-if="nodes.length === 0" class="graph-empty">暂无图谱实例，请先构建图谱</div>
        <svg
          v-else
          class="graph-svg"
          :viewBox="`0 0 ${SVG_W} ${SVG_H}`"
          preserveAspectRatio="xMidYMid meet"
          @click="clearSelection"
        >
          <g :transform="`translate(${viewport.x} ${viewport.y}) scale(${viewport.scale})`">
            <template v-for="[edgeId, geo] in edgeGeometry" :key="edgeId">
              <line
                :x1="geo.x1"
                :y1="geo.y1"
                :x2="geo.x2"
                :y2="geo.y2"
                class="graph-edge"
                :class="{ selected: selectedEdgeId === edgeId }"
                @click.stop="selectEdge(edgeId)"
              />
            </template>
            <text
              v-if="selectedEdge && selectedEdgeLabelGeo"
              :x="selectedEdgeLabelGeo.mx"
              :y="selectedEdgeLabelGeo.my - 6"
              class="graph-edge-label"
            >
              {{ edgeLabel(selectedEdge) }}
            </text>

            <template v-for="node in nodes" :key="node.id">
              <g
                v-if="positions.get(node.id)"
                :transform="`translate(${positions.get(node.id)!.x} ${positions.get(node.id)!.y})`"
                class="graph-node"
                :class="{ selected: selectedNodeId === node.id }"
                @click.stop="selectNode(node.id)"
              >
                <circle
                  :r="positions.get(node.id)!.r"
                  :fill="typeColors.get(node.entity_type) || '#2563eb'"
                  :stroke="selectedNodeId === node.id ? '#111827' : '#ffffff'"
                  :stroke-width="selectedNodeId === node.id ? 3 : 1.5"
                />
                <text class="graph-node-label" :y="positions.get(node.id)!.r + 14">
                  {{ shortName(node.name) }}
                </text>
                <title>{{ node.name }}（{{ node.entity_type }}）</title>
              </g>
            </template>
          </g>
        </svg>
      </div>

      <aside class="graph-detail">
        <template v-if="selectedNode">
          <div class="detail-head">
            <div class="detail-name">{{ selectedNode.name }}</div>
            <span class="badge type" :style="{ borderColor: typeColors.get(selectedNode.entity_type) }">
              {{ selectedNode.entity_type }}
            </span>
          </div>
          <div class="detail-meta">
            状态 {{ statusLabel(selectedNode.review_status) }} · 置信度
            {{ selectedNode.confidence?.toFixed?.(2) ?? selectedNode.confidence }} · 连接 {{ selectedNode.degree }}
          </div>
          <button class="btn primary small" @click="locateSelectedNode">在实例列表查看</button>
          <div v-if="selectedNode.quality_flags?.length" class="detail-flags">
            <span v-for="flag in selectedNode.quality_flags" :key="flag" class="flag">{{ flag }}</span>
          </div>
          <div class="detail-section">属性</div>
          <pre class="detail-json">{{ JSON.stringify(selectedNode.properties || {}, null, 2) }}</pre>
          <div class="detail-section">关联关系（{{ connectedEdges.length }}）</div>
          <div v-if="connectedEdges.length === 0" class="detail-empty">暂无关系</div>
          <div
            v-for="edge in connectedEdges"
            :key="edge.id"
            class="relation-item"
            @click="selectEdge(edge.id)"
          >
            <span class="relation-type">{{ edgeLabel(edge) }}</span>
            <span class="relation-end">
              {{ shortName(nodeById.get(edge.source)?.name || '?') }} →
              {{ shortName(nodeById.get(edge.target)?.name || '?') }}
            </span>
          </div>
        </template>
        <template v-else-if="selectedEdge">
          <div class="detail-head">
            <div class="detail-name">{{ edgeLabel(selectedEdge) }}</div>
            <span class="badge">{{ selectedEdge.relation_type }}</span>
          </div>
          <div class="detail-meta">状态 {{ statusLabel(selectedEdge.review_status) }}</div>
          <div class="detail-section">端点</div>
          <div class="relation-item" @click="selectNode(selectedEdge.source)">
            {{ nodeById.get(selectedEdge.source)?.name || selectedEdge.source }}
          </div>
          <div class="relation-item" @click="selectNode(selectedEdge.target)">
            {{ nodeById.get(selectedEdge.target)?.name || selectedEdge.target }}
          </div>
          <div class="detail-section">属性</div>
          <pre class="detail-json">{{ JSON.stringify(selectedEdge.properties || {}, null, 2) }}</pre>
        </template>
        <div v-else class="detail-empty">点击图谱中的节点或关系查看属性</div>
      </aside>
    </div>
  </div>
</template>

<style scoped>
.graph-view {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.graph-toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.graph-filters {
  display: flex;
  gap: 6px;
  align-items: center;
}
.graph-meta {
  font-size: 12px;
  color: #6b7280;
}
.graph-body {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 240px;
  gap: 10px;
}
@media (max-width: 900px) {
  .graph-body {
    grid-template-columns: 1fr;
  }
}
.graph-canvas {
  border: 1px solid #e5e7eb;
  border-radius: 8px;
  background: #fafafa;
  min-height: 360px;
  display: flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;
}
.graph-svg {
  width: 100%;
  height: 480px;
  display: block;
}
.graph-empty {
  padding: 48px;
  color: #9ca3af;
  font-size: 13px;
}
.graph-edge {
  stroke: #cbd5e1;
  stroke-width: 1.4;
  cursor: pointer;
}
.graph-edge.selected {
  stroke: #2563eb;
  stroke-width: 3;
}
.graph-edge-label {
  font-size: 10px;
  fill: #1d4ed8;
  text-anchor: middle;
  pointer-events: none;
}
.graph-node {
  cursor: pointer;
}
.graph-node-label {
  font-size: 10px;
  fill: #374151;
  text-anchor: middle;
  pointer-events: none;
}
.graph-detail {
  border: 1px solid #e5e7eb;
  border-radius: 8px;
  padding: 10px;
  background: #fff;
  display: flex;
  flex-direction: column;
  gap: 6px;
  max-height: 480px;
  overflow: auto;
}
.detail-head {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.detail-name {
  font-weight: 600;
  font-size: 13px;
}
.badge {
  padding: 1px 7px;
  border-radius: 999px;
  font-size: 10px;
  background: #f3f4f6;
  color: #4b5563;
  border: 1px solid transparent;
}
.detail-meta {
  font-size: 11px;
  color: #6b7280;
}
.detail-section {
  margin-top: 4px;
  font-size: 11px;
  font-weight: 600;
  color: #374151;
}
.detail-json {
  margin: 0;
  padding: 6px;
  background: #f9fafb;
  border-radius: 6px;
  font-size: 11px;
  max-height: 160px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-all;
}
.detail-flags {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}
.flag {
  font-size: 10px;
  padding: 1px 6px;
  border-radius: 4px;
  background: #fef3c7;
  color: #92400e;
}
.relation-item {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 5px 6px;
  border: 1px solid #f3f4f6;
  border-radius: 6px;
  cursor: pointer;
  font-size: 11px;
}
.relation-item:hover {
  border-color: #bfdbfe;
  background: #eff6ff;
}
.relation-type {
  font-weight: 600;
  color: #1f2937;
}
.relation-end {
  color: #6b7280;
}
.detail-empty {
  font-size: 12px;
  color: #9ca3af;
  padding: 8px 0;
}
.input.select {
  height: 30px;
  padding: 0 8px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  background: #fff;
  font-size: 12px;
}
.btn {
  height: 30px;
  padding: 0 10px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  background: #fff;
  cursor: pointer;
  font-size: 12px;
}
.btn.primary {
  background: #2563eb;
  border-color: #2563eb;
  color: #fff;
}
.btn.small {
  height: 26px;
  padding: 0 8px;
  font-size: 11px;
}
</style>
