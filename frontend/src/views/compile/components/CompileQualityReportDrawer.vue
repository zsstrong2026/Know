<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { getCompileQualityReport } from '@/api/compile'
import type { CompileQualityReport } from '@/api/compile/types'

const props = defineProps<{
  visible: boolean
  assetId: string
  assetName?: string
}>()
const emit = defineEmits<{ (e: 'close'): void }>()

const loading = ref(false)
const error = ref('')
const report = ref<CompileQualityReport | null>(null)

const isSchemaAsset = computed(() => report.value?.asset_kind === 'ontology_schema')
const totalInstances = computed(() =>
  report.value ? report.value.entity_total + report.value.relation_total : 0,
)
const pendingTotal = computed(() =>
  report.value ? report.value.entity_pending + report.value.relation_pending : 0,
)
const pct = (value: number) => `${(value * 100).toFixed(1)}%`
const flagEntries = computed(() =>
  Object.entries(report.value?.quality_flag_counts || {}).sort((a, b) => b[1] - a[1]),
)
const kindLabel = (kind: string) => (kind === 'relation' ? '关系' : '对象')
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

// 每次打开或切换资产时重新拉取报告
watch(
  () => [props.visible, props.assetId],
  ([visible]) => {
    if (visible && props.assetId) load()
  },
)

const close = () => emit('close')
</script>

<template>
  <div v-if="props.visible" class="drawer-mask" @click.self="close">
    <div class="drawer-panel">
      <div class="drawer-head">
        <div>
          <div class="drawer-title">质量报告 · {{ report?.asset_name || props.assetName || '编译资产' }}</div>
          <div class="drawer-sub">
            按资产汇总实例质量指标，并列出低质量实例以便优先审阅
            <template v-if="report">
              · 低置信度阈值 {{ report.low_confidence_threshold }}
            </template>
          </div>
        </div>
        <div class="drawer-actions">
          <button class="btn small" :disabled="loading" @click="load">刷新</button>
          <button class="btn small" @click="close">关闭</button>
        </div>
      </div>

      <div v-if="loading" class="placeholder">加载中…</div>
      <div v-else-if="error" class="placeholder error">{{ error }}</div>
      <template v-else-if="report">
        <div v-if="isSchemaAsset" class="schema-summary">
          <div class="metric-card">
            <div class="metric-label">Schema 对象</div>
            <div class="metric-value">{{ report.schema_objects || 0 }}</div>
          </div>
          <div class="metric-card">
            <div class="metric-label">Schema 关系</div>
            <div class="metric-value">{{ report.schema_relations || 0 }}</div>
          </div>
          <div class="metric-card">
            <div class="metric-label">引用文档数</div>
            <div class="metric-value">{{ report.schema_total_docs }}</div>
          </div>
          <div class="metric-card">
            <div class="metric-label">来源缺失 / 过期</div>
            <div class="metric-value">{{ report.missing_docs }} / {{ report.updated_docs }}</div>
          </div>
          <div class="schema-hint">
            当前为 Schema 资产；发布并构建实例后可查看审阅进度、证据覆盖率与低质量实例清单。
          </div>
        </div>

        <template v-else>
          <div class="metric-grid">
            <div class="metric-card">
              <div class="metric-label">实例总数</div>
              <div class="metric-value">{{ totalInstances }}</div>
              <div class="metric-sub">对象 {{ report.entity_total }} · 关系 {{ report.relation_total }}</div>
            </div>
            <div class="metric-card">
              <div class="metric-label">审阅进度</div>
              <div class="metric-value">{{ pct(report.review_progress) }}</div>
              <div class="metric-sub">待审阅 {{ pendingTotal }}</div>
            </div>
            <div class="metric-card">
              <div class="metric-label">证据覆盖率</div>
              <div class="metric-value">{{ pct(report.evidence_coverage) }}</div>
              <div class="metric-sub">{{ report.evidence_covered }} / {{ totalInstances }} 含来源与证据</div>
            </div>
            <div class="metric-card">
              <div class="metric-label">平均置信度</div>
              <div class="metric-value">{{ report.average_confidence.toFixed(3) }}</div>
              <div class="metric-sub">低置信度 {{ report.low_confidence_count }}</div>
            </div>
            <div class="metric-card">
              <div class="metric-label">属性冲突</div>
              <div class="metric-value">{{ report.conflict_count }}</div>
              <div class="metric-sub">带冲突的实例数</div>
            </div>
            <div class="metric-card">
              <div class="metric-label">质量提示</div>
              <div class="metric-value">{{ report.flagged_count }}</div>
              <div class="metric-sub">带质量提示的实例数</div>
            </div>
            <div class="metric-card">
              <div class="metric-label">Schema 覆盖率</div>
              <div class="metric-value">{{ pct(report.schema_coverage) }}</div>
              <div class="metric-sub">{{ report.schema_covered_docs }} / {{ report.schema_total_docs }} 源文档被覆盖</div>
            </div>
            <div class="metric-card">
              <div class="metric-label">来源缺失 / 过期</div>
              <div class="metric-value">{{ report.missing_docs }} / {{ report.updated_docs }}</div>
              <div class="metric-sub">当前版本 v{{ report.current_version }}</div>
            </div>
          </div>

          <div v-if="flagEntries.length" class="flag-block">
            <div class="section-label">质量提示分布</div>
            <div class="flag-list">
              <span v-for="[flag, count] in flagEntries" :key="flag" class="flag-chip">
                {{ flag }} × {{ count }}
              </span>
            </div>
          </div>

          <div class="issues-block">
            <div class="section-label">
              低质量实例清单
              <span class="section-sub">
                共 {{ report.issue_total }} 条，当前展示 {{ report.issues.length }} 条
              </span>
            </div>
            <div v-if="report.issues.length === 0" class="placeholder">暂无低质量实例</div>
            <table v-else class="issue-table">
              <thead>
                <tr>
                  <th>类别</th>
                  <th>类型</th>
                  <th>名称</th>
                  <th>置信度</th>
                  <th>状态</th>
                  <th>问题原因</th>
                  <th>质量提示</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="issue in report.issues" :key="`${issue.kind}-${issue.id}`">
                  <td>{{ kindLabel(issue.kind) }}</td>
                  <td>{{ issue.type }}</td>
                  <td class="name-cell">{{ issue.name }}</td>
                  <td>{{ issue.confidence.toFixed(3) }}</td>
                  <td>{{ statusLabel(issue.review_status) }}</td>
                  <td>
                    <span v-for="reason in issue.reasons" :key="reason" class="reason-chip">
                      {{ reason }}
                    </span>
                  </td>
                  <td>
                    <div v-for="flag in issue.quality_flags || []" :key="flag" class="flag-cell">
                      {{ flag }}
                    </div>
                    <span v-if="issue.conflicts > 0" class="conflict-chip">冲突 × {{ issue.conflicts }}</span>
                  </td>
                </tr>
              </tbody>
            </table>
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
  align-items: flex-start;
  gap: 12px;
  margin-bottom: 12px;
}
.drawer-title {
  font-size: 16px;
  font-weight: 600;
}
.drawer-sub {
  margin-top: 3px;
  font-size: 12px;
  color: #6b7280;
}
.drawer-actions {
  display: flex;
  gap: 6px;
}
.placeholder {
  padding: 24px;
  text-align: center;
  color: #9ca3af;
  font-size: 13px;
}
.placeholder.error {
  color: #dc2626;
}
.metric-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
}
.schema-summary {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
}
.schema-hint {
  grid-column: 1 / -1;
  padding: 10px 12px;
  border-radius: 8px;
  background: #f8fafc;
  color: #6b7280;
  font-size: 12px;
}
.metric-card {
  border: 1px solid #e5e7eb;
  border-radius: 8px;
  padding: 10px 12px;
  background: #fafafa;
}
.metric-label {
  font-size: 11px;
  color: #6b7280;
}
.metric-value {
  margin-top: 4px;
  font-size: 20px;
  font-weight: 600;
  color: #111827;
}
.metric-sub {
  margin-top: 3px;
  font-size: 11px;
  color: #9ca3af;
}
.flag-block,
.issues-block {
  margin-top: 14px;
}
.section-label {
  font-size: 13px;
  font-weight: 600;
  margin-bottom: 8px;
}
.section-sub {
  margin-left: 8px;
  font-weight: 400;
  font-size: 11px;
  color: #9ca3af;
}
.flag-list {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.flag-chip {
  padding: 2px 8px;
  border-radius: 999px;
  background: #fef3c7;
  color: #92400e;
  font-size: 11px;
}
.issue-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 12px;
}
.issue-table th,
.issue-table td {
  padding: 7px 8px;
  border-bottom: 1px solid #f3f4f6;
  text-align: left;
  vertical-align: top;
}
.issue-table th {
  color: #6b7280;
  font-weight: 500;
  background: #fafafa;
}
.issues-block {
  overflow-x: auto;
}
.issue-table {
  min-width: 640px;
}
.name-cell {
  max-width: 160px;
  word-break: break-all;
  font-weight: 500;
}
.reason-chip {
  display: inline-block;
  margin: 0 4px 4px 0;
  padding: 1px 6px;
  border-radius: 999px;
  background: #fee2e2;
  color: #b91c1c;
  font-size: 11px;
}
.conflict-chip {
  display: inline-block;
  padding: 1px 6px;
  border-radius: 999px;
  background: #ede9fe;
  color: #6d28d9;
  font-size: 11px;
}
.flag-cell {
  color: #92400e;
  font-size: 11px;
  line-height: 1.5;
}
.btn {
  height: 26px;
  padding: 0 10px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  background: #fff;
  cursor: pointer;
  font-size: 12px;
}
.btn:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}
@media (max-width: 900px) {
  .metric-grid,
  .schema-summary {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
