<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { getCompileMetrics } from '@/api/compile'
import type { CompileMetricsResponse } from '@/api/compile/types'

const props = defineProps<{
  visible: boolean
  spaceId?: string
  spaceName?: string
}>()
const emit = defineEmits<{ (e: 'close'): void }>()

const loading = ref(false)
const error = ref('')
const days = ref(7)
const data = ref<CompileMetricsResponse | null>(null)

const pct = (value: number) => `${(value * 100).toFixed(1)}%`
const sourceLabel = (source: string) => {
  if (source === 'rest') return 'REST'
  if (source === 'mcp') return 'MCP'
  if (source === 'agent') return 'Agent'
  return source || '其他'
}
const maxTrendQueries = computed(() => {
  const trend = data.value?.trend || []
  return Math.max(1, ...trend.map((item) => item.queries))
})

const load = async () => {
  loading.value = true
  error.value = ''
  try {
    data.value = await getCompileMetrics({
      space_id: props.spaceId || undefined,
      days: days.value,
    })
  } catch (e: any) {
    error.value = e?.message || '加载编译效果指标失败'
    data.value = null
  } finally {
    loading.value = false
  }
}

watch(
  () => [props.visible, props.spaceId],
  ([visible]) => {
    if (visible) load()
  },
)

const close = () => emit('close')
</script>

<template>
  <div v-if="props.visible" class="drawer-mask" @click.self="close">
    <div class="drawer-panel">
      <div class="drawer-head">
        <div>
          <div class="drawer-title">编译效果 · {{ props.spaceName || '全部空间' }}</div>
          <div class="drawer-sub">查询来源、工具调用、Agent 引用率与质量快照（仅统计元数据，不记录原文）</div>
        </div>
        <div class="drawer-actions">
          <select v-model.number="days" class="select" @change="load">
            <option :value="7">近 7 天</option>
            <option :value="14">近 14 天</option>
            <option :value="30">近 30 天</option>
          </select>
          <button class="btn small" :disabled="loading" @click="load">刷新</button>
          <button class="btn small" @click="close">关闭</button>
        </div>
      </div>

      <div v-if="loading" class="placeholder">加载中…</div>
      <div v-else-if="error" class="placeholder error">{{ error }}</div>
      <template v-else-if="data">
        <div class="metric-grid">
          <div class="metric-card">
            <div class="metric-label">查询次数</div>
            <div class="metric-value">{{ data.query_count }}</div>
            <div class="metric-sub">近 {{ data.window_days }} 天</div>
          </div>
          <div class="metric-card">
            <div class="metric-label">查询成功率</div>
            <div class="metric-value">{{ pct(data.success_rate) }}</div>
          </div>
          <div class="metric-card">
            <div class="metric-label">无结果率</div>
            <div class="metric-value">{{ pct(data.no_result_rate) }}</div>
          </div>
          <div class="metric-card">
            <div class="metric-label">平均耗时</div>
            <div class="metric-value">{{ data.avg_latency_ms.toFixed(0) }}ms</div>
          </div>
          <div class="metric-card">
            <div class="metric-label">Agent 引用率</div>
            <div class="metric-value">{{ pct(data.agent_citation_rate) }}</div>
            <div class="metric-sub">
              {{ data.agent_cited_turns }} / {{ data.agent_turns }} 轮 · 无引用 {{ data.agent_no_citation_turns }}
            </div>
          </div>
        </div>

        <div class="section-label">近 {{ data.window_days }} 天趋势</div>
        <div class="trend-list">
          <div v-for="point in data.trend" :key="point.date" class="trend-row">
            <span class="trend-date">{{ point.date.slice(5) }}</span>
            <div class="trend-track">
              <div class="trend-bar" :style="{ width: `${(point.queries / maxTrendQueries) * 100}%` }" />
            </div>
            <span class="trend-meta">
              查询 {{ point.queries }} · 无结果 {{ point.no_result }} · Agent {{ point.agent_turns }}
            </span>
          </div>
        </div>

        <div class="section-grid">
          <div>
            <div class="section-label">按来源</div>
            <table class="mini-table">
              <thead><tr><th>来源</th><th>次数</th><th>成功率</th><th>无结果率</th><th>耗时</th></tr></thead>
              <tbody>
                <tr v-for="row in data.by_source" :key="row.source">
                  <td>{{ sourceLabel(row.source) }}</td>
                  <td>{{ row.query_count }}</td>
                  <td>{{ pct(row.success_rate) }}</td>
                  <td>{{ pct(row.no_result_rate) }}</td>
                  <td>{{ row.avg_latency_ms.toFixed(0) }}ms</td>
                </tr>
                <tr v-if="!data.by_source.length"><td colspan="5" class="muted">暂无数据</td></tr>
              </tbody>
            </table>
          </div>
          <div>
            <div class="section-label">按工具</div>
            <table class="mini-table">
              <thead><tr><th>工具</th><th>调用</th><th>成功率</th><th>命中</th><th>耗时</th></tr></thead>
              <tbody>
                <tr v-for="row in data.by_tool" :key="row.tool_name">
                  <td>{{ row.tool_name }}</td>
                  <td>{{ row.calls }}</td>
                  <td>{{ pct(row.success_rate) }}</td>
                  <td>{{ row.hit_count }}</td>
                  <td>{{ row.avg_latency_ms.toFixed(0) }}ms</td>
                </tr>
                <tr v-if="!data.by_tool.length"><td colspan="5" class="muted">暂无数据</td></tr>
              </tbody>
            </table>
          </div>
        </div>

        <div class="section-label">活跃资产 Top</div>
        <table class="mini-table">
          <thead><tr><th>资产</th><th>类型</th><th>查询</th><th>成功率</th><th>无结果率</th><th>耗时</th></tr></thead>
          <tbody>
            <tr v-for="row in data.top_assets" :key="row.asset_id">
              <td>{{ row.asset_name }}</td>
              <td>{{ row.asset_kind === 'ontology' ? '本体实例' : row.asset_kind }}</td>
              <td>{{ row.query_count }}</td>
              <td>{{ pct(row.success_rate) }}</td>
              <td>{{ pct(row.no_result_rate) }}</td>
              <td>{{ row.avg_latency_ms.toFixed(0) }}ms</td>
            </tr>
            <tr v-if="!data.top_assets.length"><td colspan="6" class="muted">暂无数据</td></tr>
          </tbody>
        </table>

        <template v-if="data.quality">
          <div class="section-label">质量快照</div>
          <div class="metric-grid">
            <div class="metric-card">
              <div class="metric-label">实例总数</div>
              <div class="metric-value">{{ data.quality.total_instances }}</div>
              <div class="metric-sub">{{ data.quality.asset_count }} 个实例资产</div>
            </div>
            <div class="metric-card">
              <div class="metric-label">低质量占比</div>
              <div class="metric-value">{{ pct(data.quality.low_quality_rate) }}</div>
              <div class="metric-sub">{{ data.quality.low_quality_instances }} 条低质量实例</div>
            </div>
            <div class="metric-card">
              <div class="metric-label">属性冲突</div>
              <div class="metric-value">{{ data.quality.conflict_count }}</div>
            </div>
            <div class="metric-card">
              <div class="metric-label">证据覆盖率</div>
              <div class="metric-value">{{ pct(data.quality.evidence_coverage) }}</div>
              <div class="metric-sub">{{ data.quality.evidence_covered }} 条含证据</div>
            </div>
            <div class="metric-card">
              <div class="metric-label">平均置信度</div>
              <div class="metric-value">{{ data.quality.average_confidence.toFixed(3) }}</div>
              <div class="metric-sub">质量提示 {{ data.quality.flagged_count }} 条</div>
            </div>
          </div>
        </template>
      </template>
    </div>
  </div>
</template>

<style scoped>
.drawer-mask {
  position: fixed;
  inset: 0;
  background: rgba(17, 24, 39, 0.35);
  display: flex;
  justify-content: center;
  align-items: flex-start;
  padding: 48px 24px;
  z-index: 1250;
  overflow-y: auto;
}
.drawer-panel {
  width: 860px;
  max-width: 100%;
  background: #fff;
  border-radius: 12px;
  padding: 18px 20px;
  box-shadow: 0 18px 48px rgba(15, 23, 42, 0.18);
  color: #1f2937;
}
.drawer-head {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 12px;
}
.drawer-title { font-size: 16px; font-weight: 600; }
.drawer-sub { margin-top: 3px; font-size: 12px; color: #6b7280; }
.drawer-actions { display: flex; gap: 6px; align-items: flex-start; }
.btn {
  height: 28px;
  padding: 0 10px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  background: #fff;
  font-size: 12px;
  cursor: pointer;
}
.select {
  height: 28px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  padding: 0 6px;
  font-size: 12px;
}
.metric-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
  gap: 10px;
  margin-bottom: 14px;
}
.metric-card {
  border: 1px solid #e5e7eb;
  border-radius: 8px;
  padding: 10px;
  background: #fafafa;
}
.metric-label { font-size: 12px; color: #6b7280; }
.metric-value { font-size: 20px; font-weight: 600; margin-top: 4px; }
.metric-sub { font-size: 11px; color: #9ca3af; margin-top: 3px; }
.section-label { font-size: 13px; font-weight: 600; margin: 14px 0 8px; }
.trend-list { display: flex; flex-direction: column; gap: 5px; }
.trend-row { display: flex; align-items: center; gap: 8px; font-size: 12px; }
.trend-date { width: 40px; color: #6b7280; }
.trend-track { flex: 1; height: 8px; background: #f3f4f6; border-radius: 4px; overflow: hidden; }
.trend-bar { height: 100%; background: #2563eb; border-radius: 4px; min-width: 2px; }
.trend-meta { width: 220px; color: #6b7280; text-align: right; }
.section-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 16px; }
.mini-table { width: 100%; border-collapse: collapse; font-size: 12px; }
.mini-table th, .mini-table td {
  padding: 6px 8px;
  border-bottom: 1px solid #f3f4f6;
  text-align: left;
  vertical-align: top;
}
.mini-table th { color: #6b7280; font-weight: 500; }
.muted { color: #9ca3af; text-align: center; }
.placeholder { padding: 24px; text-align: center; color: #9ca3af; font-size: 13px; }
.placeholder.error { color: #dc2626; }
@media (max-width: 900px) {
  .drawer-panel {
    padding: 14px;
  }
  .section-grid {
    grid-template-columns: 1fr;
  }
  .trend-meta {
    width: auto;
    min-width: 150px;
  }
}
</style>
