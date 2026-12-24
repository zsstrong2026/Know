<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { getCompileMetrics } from '@/api/compile'
import type { CompileMetricsResponse } from '@/api/compile/types'
import { assetKindLabel } from '../utils'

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

const pct = (value: number) => `${(Number(value || 0) * 100).toFixed(1)}%`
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
const dateOnly = (value: unknown) => String(value || '').slice(0, 10)
const windowText = computed(() => {
  const d = data.value
  if (!d) return `近 ${days.value} 天`
  return `窗口 ${dateOnly(d.window_start)} ~ ${dateOnly(d.window_end)} · 近 ${d.window_days} 天`
})
const failedCount = computed(() => {
  const d = data.value
  if (!d) return 0
  return Math.max(0, d.query_count - Math.round(d.query_count * d.success_rate))
})
const noResultCount = computed(() => {
  const d = data.value
  if (!d) return 0
  return Math.round(d.query_count * d.no_result_rate)
})
const dailyAvg = computed(() => {
  const d = data.value
  if (!d) return 0
  return Math.round(d.query_count / Math.max(1, d.window_days))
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
  <div class="drawer-mask" :class="{ 'is-on': props.visible }" @click.self="close">
    <aside class="drawer" role="dialog" aria-modal="true" aria-label="编译效果指标">
      <div class="drawer__head">
        <div class="drawer__head-row">
          <div style="min-width: 0">
            <div class="eyebrow"><i class="pulse"></i>Metrics · 编译效果</div>
            <h3>编译效果 · {{ props.spaceName || '全部空间' }}</h3>
            <p class="drawer__sub">查询来源、工具调用、Agent 引用率与质量快照（仅统计元数据，不记录原文）</p>
          </div>
          <div class="drawer__acts">
            <button class="drawer__close" type="button" aria-label="关闭" @click="close">✕</button>
          </div>
        </div>
        <div class="drawer__tools">
          <select v-model.number="days" class="field" aria-label="统计窗口" @change="load">
            <option :value="7">近 7 天</option>
            <option :value="14">近 14 天</option>
            <option :value="30">近 30 天</option>
          </select>
          <button class="btn btn--sm" type="button" :disabled="loading" @click="load">刷新</button>
          <span class="window-note">{{ windowText }}</span>
        </div>
      </div>

      <div class="drawer__body">
        <div v-if="loading" class="rp-muted" style="padding: 24px; text-align: center">加载中…</div>
        <div v-else-if="error" class="rp-muted" style="padding: 24px; text-align: center; color: var(--red)">{{ error }}</div>
        <template v-else-if="data">
          <!-- 核心指标 -->
          <div class="m-grid">
            <div class="m-cell">
              <span class="m-cell__k"><i class="k-moss"></i>查询次数</span>
              <span class="m-cell__v">{{ data.query_count }}<small>次</small></span>
              <span class="m-cell__sub">近 {{ data.window_days }} 天 · 日均 {{ dailyAvg }} 次</span>
            </div>
            <div class="m-cell">
              <span class="m-cell__k"><i class="k-bright"></i>查询成功率</span>
              <span class="m-cell__v is-moss">{{ pct(data.success_rate).replace('%', '') }}<small>%</small></span>
              <span class="m-cell__sub">失败 {{ failedCount }} 次</span>
            </div>
            <div class="m-cell">
              <span class="m-cell__k"><i class="k-amber"></i>无结果率</span>
              <span class="m-cell__v">{{ pct(data.no_result_rate).replace('%', '') }}<small>%</small></span>
              <span class="m-cell__sub">{{ noResultCount }} 次无结果</span>
            </div>
            <div class="m-cell">
              <span class="m-cell__k"><i class="k-slate"></i>平均耗时</span>
              <span class="m-cell__v">{{ data.avg_latency_ms.toFixed(0) }}<small>ms</small></span>
              <span class="m-cell__sub">全部来源平均耗时</span>
            </div>
            <div class="m-cell">
              <span class="m-cell__k"><i class="k-blue"></i>Agent 引用率</span>
              <span class="m-cell__v">{{ pct(data.agent_citation_rate).replace('%', '') }}<small>%</small></span>
              <span class="m-cell__sub">{{ data.agent_cited_turns }} / {{ data.agent_turns }} 轮 · 无引用 {{ data.agent_no_citation_turns }}</span>
            </div>
            <div class="m-cell">
              <span class="m-cell__k"><i></i>活跃资产</span>
              <span class="m-cell__v">{{ data.top_assets.length }}<small>份</small></span>
              <span class="m-cell__sub">被查询资产数{{ data.quality ? ` / 共 ${data.quality.asset_count} 份` : '' }}</span>
            </div>
          </div>

          <!-- 趋势 -->
          <div class="dblock">
            <div class="dsec">
              <span class="dsec__k">Trend</span><b>近 {{ data.window_days }} 天趋势</b>
              <span class="dsec__meta">查询 / 无结果 / Agent 轮次</span>
            </div>
            <div class="m-trend">
              <div v-for="point in data.trend" :key="point.date" class="m-trend-row">
                <span class="m-trend-date">{{ point.date.slice(5) }}</span>
                <div class="m-trend-track">
                  <div class="m-trend-bar" :style="{ width: `${Math.round((point.queries / maxTrendQueries) * 100)}%` }"></div>
                </div>
                <span class="m-trend-meta">查询 <b>{{ point.queries }}</b> · 无结果 {{ point.no_result }} · Agent {{ point.agent_turns }}</span>
              </div>
              <div v-if="data.trend.length === 0" class="rp-muted">暂无趋势数据</div>
            </div>
          </div>

          <!-- 按来源 / 按工具 -->
          <div class="dblock">
            <div class="dsec">
              <span class="dsec__k">Breakdown</span><b>按来源与按工具</b>
              <span class="dsec__meta">成功率 / 无结果率 / 耗时</span>
            </div>
            <div class="m-split">
              <div class="m-table-wrap">
                <table class="m-table">
                  <thead><tr><th>来源</th><th>次数</th><th>成功率</th><th>无结果率</th><th>耗时</th></tr></thead>
                  <tbody>
                    <tr v-for="row in data.by_source" :key="row.source">
                      <td class="m-name">{{ sourceLabel(row.source) }}</td>
                      <td class="m-num">{{ row.query_count }}</td>
                      <td class="m-num">{{ pct(row.success_rate) }}</td>
                      <td class="m-num m-muted">{{ pct(row.no_result_rate) }}</td>
                      <td class="m-num">{{ row.avg_latency_ms.toFixed(0) }}ms</td>
                    </tr>
                    <tr v-if="!data.by_source.length"><td colspan="5" class="m-muted" style="text-align: center">暂无数据</td></tr>
                  </tbody>
                </table>
              </div>
              <div class="m-table-wrap">
                <table class="m-table">
                  <thead><tr><th>工具</th><th>调用</th><th>成功率</th><th>命中</th><th>耗时</th></tr></thead>
                  <tbody>
                    <tr v-for="row in data.by_tool" :key="row.tool_name">
                      <td class="m-name">{{ row.tool_name }}</td>
                      <td class="m-num">{{ row.calls }}</td>
                      <td class="m-num">{{ pct(row.success_rate) }}</td>
                      <td class="m-num">{{ row.hit_count }}</td>
                      <td class="m-num">{{ row.avg_latency_ms.toFixed(0) }}ms</td>
                    </tr>
                    <tr v-if="!data.by_tool.length"><td colspan="5" class="m-muted" style="text-align: center">暂无数据</td></tr>
                  </tbody>
                </table>
              </div>
            </div>
          </div>

          <!-- 活跃资产 Top -->
          <div class="dblock">
            <div class="dsec">
              <span class="dsec__k">Top Assets</span><b>活跃资产 Top 5</b>
              <span class="dsec__meta">按查询次数排序</span>
            </div>
            <div class="m-table-wrap">
              <table class="m-table">
                <thead><tr><th>资产</th><th>类型</th><th>查询</th><th>成功率</th><th>无结果率</th><th>耗时</th></tr></thead>
                <tbody>
                  <tr v-for="row in data.top_assets" :key="row.asset_id">
                    <td class="m-name">{{ row.asset_name }}</td>
                    <td>{{ assetKindLabel(row.asset_kind) }}</td>
                    <td class="m-num">{{ row.query_count }}</td>
                    <td class="m-num">{{ pct(row.success_rate) }}</td>
                    <td class="m-num m-muted">{{ pct(row.no_result_rate) }}</td>
                    <td class="m-num">{{ row.avg_latency_ms.toFixed(0) }}ms</td>
                  </tr>
                  <tr v-if="!data.top_assets.length"><td colspan="6" class="m-muted" style="text-align: center">暂无数据</td></tr>
                </tbody>
              </table>
            </div>
          </div>

          <!-- 质量快照 -->
          <div v-if="data.quality" class="dblock">
            <div class="dsec">
              <span class="dsec__k">Quality</span><b>质量快照</b>
              <span class="dsec__meta">实例置信度 / 冲突 / 证据</span>
            </div>
            <div class="m-grid">
              <div class="m-cell">
                <span class="m-cell__k"><i class="k-moss"></i>实例总数</span>
                <span class="m-cell__v">{{ data.quality.total_instances }}<small>条</small></span>
                <span class="m-cell__sub">{{ data.quality.asset_count }} 个实例资产</span>
              </div>
              <div class="m-cell">
                <span class="m-cell__k"><i class="k-amber"></i>低质量占比</span>
                <span class="m-cell__v">{{ pct(data.quality.low_quality_rate).replace('%', '') }}<small>%</small></span>
                <span class="m-cell__sub">{{ data.quality.low_quality_instances }} 条低质量实例</span>
              </div>
              <div class="m-cell">
                <span class="m-cell__k"><i class="k-slate"></i>属性冲突</span>
                <span class="m-cell__v">{{ data.quality.conflict_count }}<small>处</small></span>
                <span class="m-cell__sub">需人工复核</span>
              </div>
              <div class="m-cell">
                <span class="m-cell__k"><i class="k-bright"></i>证据覆盖率</span>
                <span class="m-cell__v">{{ pct(data.quality.evidence_coverage).replace('%', '') }}<small>%</small></span>
                <span class="m-cell__sub">{{ data.quality.evidence_covered }} 条含证据</span>
              </div>
              <div class="m-cell">
                <span class="m-cell__k"><i class="k-blue"></i>平均置信度</span>
                <span class="m-cell__v">{{ data.quality.average_confidence.toFixed(3) }}</span>
                <span class="m-cell__sub">质量提示 {{ data.quality.flagged_count }} 条</span>
              </div>
              <div class="m-cell">
                <span class="m-cell__k"><i></i>实例资产</span>
                <span class="m-cell__v">{{ data.quality.asset_count }}<small>份</small></span>
                <span class="m-cell__sub">参与质量统计的实例资产</span>
              </div>
            </div>
          </div>
        </template>
      </div>
    </aside>
  </div>
</template>
