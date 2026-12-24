<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { getCompileGraph } from '@/api/compile'
import type { CompileGraphEdge, CompileGraphNode } from '@/api/compile/types'
import { mapReviewState, STATE_LABEL, truncateText } from '../utils'

const props = defineProps<{
  assetId: string
  readonly?: boolean
  refreshToken?: number
}>()
const emit = defineEmits<{ (e: 'select', node: CompileGraphNode): void }>()

const W = 760
const H = 320
const loading = ref(false)
const nodes = ref<CompileGraphNode[]>([])
const edges = ref<CompileGraphEdge[]>([])
const statusFilter = ref<'all' | 'pending' | 'passed' | 'rejected'>('all')
const nodeLimit = ref(12)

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

// 环形布局：按当前展示节点均匀分布，与原型一致
const layout = computed(() => {
  const map = new Map<string, { x: number; y: number }>()
  const cx = W / 2
  const cy = H / 2
  const count = displayNodes.value.length
  const rx = Math.min(300, 80 + count * 18)
  const ry = 112
  displayNodes.value.forEach((node, index) => {
    const angle = -Math.PI / 2 + (index * 2 * Math.PI) / Math.max(1, count)
    map.set(node.id, { x: cx + Math.cos(angle) * rx, y: cy + Math.sin(angle) * ry })
  })
  return map
})

const edgeLabel = (edge: CompileGraphEdge) => edge.label || edge.relation_type || ''

const load = async () => {
  if (!props.assetId) return
  loading.value = true
  try {
    const resp = await getCompileGraph(props.assetId, { limit: 200 })
    nodes.value = resp.nodes || []
    edges.value = resp.edges || []
  } catch (e: any) {
    MessagePlugin.error(e?.message || '加载图谱失败')
    nodes.value = []
    edges.value = []
  } finally {
    loading.value = false
  }
}

watch(
  () => props.assetId,
  () => {
    statusFilter.value = 'all'
    load()
  },
)
watch(
  () => props.refreshToken,
  () => load(),
)
onMounted(load)

defineExpose({ reload: load })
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
      <button class="btn btn--sm" type="button" :disabled="loading" @click="load">刷新</button>
      <span class="shown" style="margin-left: auto">
        显示 {{ displayNodes.length }} 个节点 / {{ displayEdges.length }} 条关系（共 {{ baseNodes.length }} 个节点 / {{ baseEdges.length }} 条关系）
      </span>
    </div>
    <div class="graph-wrap">
      <div v-if="loading" class="rp-muted" style="padding: 40px; text-align: center">加载图谱中…</div>
      <svg v-else id="assetGraphSvg" viewBox="0 0 760 320" role="img" aria-label="资产知识图谱">
        <text v-if="displayNodes.length === 0" class="rm-edge-label" x="380" y="160" text-anchor="middle">
          {{ props.readonly ? '暂无可查看的已发布图谱节点' : '当前筛选条件下暂无图谱节点' }}
        </text>
        <template v-for="edge in displayEdges" :key="edge.id">
          <template v-if="layout.get(edge.source) && layout.get(edge.target)">
            <line
              class="g-edge"
              :x1="layout.get(edge.source)!.x"
              :y1="layout.get(edge.source)!.y"
              :x2="layout.get(edge.target)!.x"
              :y2="layout.get(edge.target)!.y"
            />
            <text
              class="rm-edge-label"
              :x="(layout.get(edge.source)!.x + layout.get(edge.target)!.x) / 2"
              :y="(layout.get(edge.source)!.y + layout.get(edge.target)!.y) / 2 - 4"
              text-anchor="middle"
            >
              {{ truncateText(edgeLabel(edge), 14) }}
            </text>
          </template>
        </template>
        <template v-for="node in displayNodes" :key="node.id">
          <g v-if="layout.get(node.id)" class="g-node" @click="emit('select', node)">
            <title>{{ node.name }} · {{ node.entity_type }} · {{ STATE_LABEL[stateOf(node)] }}</title>
            <rect
              :x="layout.get(node.id)!.x - 59"
              :y="layout.get(node.id)!.y - 18"
              width="118"
              height="36"
              rx="8"
              :style="{
                stroke:
                  stateOf(node) === 'pending'
                    ? 'var(--amber)'
                    : stateOf(node) === 'passed'
                      ? 'var(--moss)'
                      : stateOf(node) === 'rejected'
                        ? 'var(--red)'
                        : 'var(--line-2)',
              }"
            />
            <text :x="layout.get(node.id)!.x - 50" :y="layout.get(node.id)!.y + 1">{{ truncateText(node.name, 10) }}</text>
            <text class="sub" :x="layout.get(node.id)!.x - 50" :y="layout.get(node.id)!.y + 14">
              {{ truncateText(node.entity_type || '实体', 6) }} · {{ STATE_LABEL[stateOf(node)] }}
            </text>
          </g>
        </template>
      </svg>
    </div>
    <div class="g-legend">
      <span v-if="!props.readonly"><i style="background: var(--amber)"></i>待审阅</span>
      <span><i style="background: var(--moss)"></i>已通过</span>
      <span v-if="!props.readonly"><i style="background: var(--red)"></i>已驳回</span>
      <span>点击节点打开该实例的审阅弹窗；节点按状态筛选、数量受节点上限约束</span>
    </div>
  </div>
</template>

<style scoped>
.graph-pane {
  display: flex;
  flex-direction: column;
}
.graph-toolbar .seg button span {
  font-family: var(--mono, monospace);
  font-size: 9px;
  color: var(--muted, #8b9088);
  margin-left: 2px;
}
</style>
