<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { getCompileQualityReport } from '@/api/compile'
import type { CompileQualityIssue, CompileQualityReport } from '@/api/compile/types'

const props = defineProps<{
  visible: boolean
  assetId: string
  assetName?: string
}>()
const emit = defineEmits<{
  (e: 'close'): void
  (e: 'locate', issue: CompileQualityIssue): void
}>()

const loading = ref(false)
const error = ref('')
const report = ref<CompileQualityReport | null>(null)

const pct = (value: number) => `${(Number(value || 0) * 100).toFixed(1)}`
const totalInstances = computed(() =>
  report.value ? report.value.entity_total + report.value.relation_total : 0,
)
const reviewedTotal = computed(() =>
  report.value
    ? report.value.entity_approved + report.value.entity_rejected + report.value.relation_approved + report.value.relation_rejected
    : 0,
)
const flagEntries = computed(() => {
  const src = report.value
  if (!src) return [] as [string, number][]
  const dist: Record<string, number> = { ...(src.quality_flag_counts || {}) }
  if (src.conflict_count > 0) {
    dist['属性冲突'] = (dist['属性冲突'] || 0) + src.conflict_count
  }
  return Object.entries(dist)
    .filter(([, count]) => count > 0)
    .sort((a, b) => b[1] - a[1])
})
const maxFlagCount = computed(() => Math.max(1, ...flagEntries.value.map(([, count]) => count)))
const statusLabel = (status: string) => {
  if (status === 'approved') return '已通过'
  if (status === 'rejected') return '已驳回'
  return '待审阅'
}

const load = async () => {
  if (!props.assetId) return
  loading.value = true
  error.value = ''
  try {
    report.value = await getCompileQualityReport(props.assetId)
  } catch (e: any) {
    error.value = e?.message || '加载质量报告失败'
    report.value = null
  } finally {
    loading.value = false
  }
}

watch(
  () => [props.visible, props.assetId],
  ([visible]) => {
    if (visible && props.assetId) load()
  },
)

const close = () => emit('close')
const goReview = (issue: CompileQualityIssue) => emit('locate', issue)
</script>

<template>
  <div class="drawer-mask" :class="{ 'is-on': props.visible }" @click.self="close">
    <aside class="drawer drawer--panel" role="dialog" aria-modal="true" aria-label="质量报告">
      <div class="drawer__head">
        <div class="drawer__head-row">
          <div style="min-width: 0">
            <div class="eyebrow"><i class="pulse"></i>Quality · 质量报告</div>
            <h3>质量报告 · {{ report?.asset_name || props.assetName || '编译资产' }}</h3>
            <p class="drawer__sub">基于已发布快照统计：Schema 与来源、实例审阅进度、证据覆盖率、冲突与质量提示。</p>
          </div>
          <div class="drawer__acts">
            <button class="btn btn--sm" type="button" :disabled="loading" @click="load">刷新</button>
            <button class="drawer__close" type="button" aria-label="关闭" @click="close">✕</button>
          </div>
        </div>
      </div>
      <div class="drawer__body">
        <div v-if="loading" class="rp-muted" style="padding: 24px; text-align: center">加载中…</div>
        <div v-else-if="error" class="rp-muted" style="padding: 24px; text-align: center; color: var(--red)">{{ error }}</div>
        <template v-else-if="report">
          <div class="dsec"><span class="dsec__k">Schema</span><b>Schema 与来源</b></div>
          <div class="m-grid">
            <div class="m-cell">
              <span class="m-cell__k"><i class="k-moss"></i>Schema 对象</span>
              <span class="m-cell__v">{{ report.schema_objects ?? 0 }}<small>个</small></span>
              <span class="m-cell__sub">本体 Schema 对象类型</span>
            </div>
            <div class="m-cell">
              <span class="m-cell__k"><i class="k-bright"></i>Schema 关系</span>
              <span class="m-cell__v">{{ report.schema_relations ?? 0 }}<small>条</small></span>
              <span class="m-cell__sub">本体 Schema 关系类型</span>
            </div>
            <div class="m-cell">
              <span class="m-cell__k"><i class="k-slate"></i>引用文档数</span>
              <span class="m-cell__v">{{ report.schema_total_docs }}<small>份</small></span>
              <span class="m-cell__sub">Schema 覆盖 {{ report.schema_covered_docs }} 份（{{ pct(report.schema_coverage) }}%）</span>
            </div>
            <div class="m-cell">
              <span class="m-cell__k"><i class="k-amber"></i>来源缺失 / 过期</span>
              <span class="m-cell__v">{{ report.missing_docs }}<small>份</small></span>
              <span class="m-cell__sub">过期 {{ report.updated_docs }} 份 · 建议重新同步来源</span>
            </div>
          </div>

          <div class="dsec"><span class="dsec__k">Instances</span><b>实例质量</b><span class="dsec__meta">实时随审阅结果更新</span></div>
          <div class="m-grid">
            <div class="m-cell">
              <span class="m-cell__k"><i class="k-moss"></i>实例总数</span>
              <span class="m-cell__v">{{ totalInstances }}<small>条</small></span>
              <span class="m-cell__sub">对象 {{ report.entity_total }} / 关系 {{ report.relation_total }}</span>
            </div>
            <div class="m-cell">
              <span class="m-cell__k"><i class="k-bright"></i>审阅进度</span>
              <span class="m-cell__v">{{ pct(report.review_progress) }}<small>%</small></span>
              <span class="m-cell__sub">{{ reviewedTotal }} / {{ totalInstances }} 已审阅</span>
            </div>
            <div class="m-cell">
              <span class="m-cell__k"><i class="k-blue"></i>证据覆盖率</span>
              <span class="m-cell__v">{{ pct(report.evidence_coverage) }}<small>%</small></span>
              <span class="m-cell__sub">{{ report.evidence_covered }} 条含证据切片</span>
            </div>
            <div class="m-cell">
              <span class="m-cell__k"><i class="k-slate"></i>平均置信度</span>
              <span class="m-cell__v">{{ report.average_confidence.toFixed(3) }}</span>
              <span class="m-cell__sub">低置信度 {{ report.low_confidence_count }} 条（阈值 {{ report.low_confidence_threshold }}）</span>
            </div>
            <div class="m-cell">
              <span class="m-cell__k"><i class="k-amber"></i>属性冲突</span>
              <span class="m-cell__v">{{ report.conflict_count }}<small>处</small></span>
              <span class="m-cell__sub">需人工复核</span>
            </div>
            <div class="m-cell">
              <span class="m-cell__k"><i></i>质量提示</span>
              <span class="m-cell__v">{{ report.flagged_count }}<small>条</small></span>
              <span class="m-cell__sub">低置信度 / 属性冲突</span>
            </div>
          </div>

          <div class="dsec">
            <span class="dsec__k">Flags</span><b>质量提示分布</b>
            <span class="dsec__meta">{{ flagEntries.length ? `${flagEntries.length} 类` : '无' }}</span>
          </div>
          <div v-if="flagEntries.length" class="q-bars">
            <div v-for="[flag, count] in flagEntries" :key="flag" class="q-bar-row">
              <span class="q-bar-k" :title="flag">{{ flag }}</span>
              <span class="q-bar-track"><i :style="{ width: `${Math.round((count / maxFlagCount) * 100)}%` }"></i></span>
              <span class="q-bar-v">{{ count }} 条</span>
            </div>
          </div>
          <div v-else class="rp-muted">当前无质量提示</div>

          <div class="dsec">
            <span class="dsec__k">Issues</span><b>低质量实例</b>
            <span class="dsec__meta">{{ report.issue_total }} 条</span>
          </div>
          <div class="m-table-wrap">
            <table class="m-table">
              <thead><tr><th>实例</th><th>类型</th><th>问题</th><th style="width: 78px">操作</th></tr></thead>
              <tbody>
                <tr v-for="issue in report.issues" :key="`${issue.kind}-${issue.id}`">
                  <td class="m-name">{{ issue.name }}</td>
                  <td>{{ issue.type }}<span v-if="issue.kind === 'relation'" class="m-muted"> · 关系</span></td>
                  <td>
                    <div style="display: flex; gap: 4px; flex-wrap: wrap">
                      <span v-if="issue.conflicts > 0" class="pill pill--red"><i></i>冲突 {{ issue.conflicts }}</span>
                      <span v-for="flag in issue.quality_flags || []" :key="flag" class="pill pill--amber"><i></i>{{ flag }}</span>
                      <span v-if="issue.review_status !== 'approved'" class="pill pill--mute"><i></i>{{ statusLabel(issue.review_status) }}</span>
                    </div>
                  </td>
                  <td>
                    <button class="btn btn--sm btn--moss" type="button" @click="goReview(issue)">去审阅</button>
                  </td>
                </tr>
                <tr v-if="report.issues.length === 0">
                  <td colspan="4" class="m-muted" style="text-align: center">暂无低质量实例</td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
      </div>
    </aside>
  </div>
</template>
