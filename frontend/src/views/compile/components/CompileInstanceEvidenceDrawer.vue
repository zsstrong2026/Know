<script setup lang="ts">
import { ref, watch } from 'vue'
import { getCompileInstanceEvidence } from '@/api/compile'
import type { CompileInstanceEvidence } from '@/api/compile/types'

const props = defineProps<{
  visible: boolean
  assetId: string
  kind: 'entity' | 'relation'
  instanceId: string
  instanceName?: string
}>()
const emit = defineEmits<{ (e: 'close'): void }>()

const loading = ref(false)
const error = ref('')
const data = ref<CompileInstanceEvidence | null>(null)

const load = async () => {
  if (!props.assetId || !props.kind || !props.instanceId) return
  loading.value = true
  error.value = ''
  try {
    data.value = await getCompileInstanceEvidence(props.assetId, props.kind, props.instanceId)
  } catch (e: any) {
    error.value = e?.message || '加载证据失败'
    data.value = null
  } finally {
    loading.value = false
  }
}

watch(
  () => [props.visible, props.assetId, props.kind, props.instanceId],
  ([visible]) => {
    if (visible) load()
  },
)

const formatValue = (value: unknown) => {
  if (value === null || value === undefined) return '—'
  return typeof value === 'string' ? value : JSON.stringify(value)
}

const close = () => emit('close')
</script>

<template>
  <div v-if="props.visible" class="ev-mask" @click.self="close">
    <div class="ev-panel">
      <div class="ev-head">
        <div>
          <div class="ev-title">实例证据 · {{ data?.name || props.instanceName || '' }}</div>
          <div class="ev-sub">
            {{ props.kind === 'relation' ? '关系实例' : '对象实例' }}
            <template v-if="data"> · 类型 {{ data.type }} · 置信度 {{ data.confidence.toFixed(3) }} · {{ data.review_status }}</template>
          </div>
        </div>
        <div class="ev-actions">
          <button class="btn small" :disabled="loading" @click="load">刷新</button>
          <button class="btn small" @click="close">关闭</button>
        </div>
      </div>

      <div v-if="loading" class="placeholder">加载中…</div>
      <div v-else-if="error" class="placeholder error">{{ error }}</div>
      <template v-else-if="data">
        <div class="ev-section">
          <div class="section-label">来源引用</div>
          <div v-if="data.source_refs?.length" class="ref-list">
            <span v-for="ref in data.source_refs" :key="ref" class="ref-chip">{{ ref }}</span>
          </div>
          <div v-else class="muted">无来源引用</div>
        </div>

        <div v-if="data.conflicts && data.conflicts.length" class="ev-section">
          <div class="section-label">冲突对比（{{ data.conflicts.length }}）</div>
          <div v-for="(conflict, index) in data.conflicts" :key="index" class="conflict-card">
            <div class="conflict-attr">
              属性：<strong>{{ conflict.attribute }}</strong>
              <span class="chosen">采用值：{{ formatValue(conflict.chosen) }}</span>
            </div>
            <table v-if="conflict.candidates?.length" class="conflict-table">
              <thead>
                <tr>
                  <th>候选值</th>
                  <th>证据数</th>
                  <th>置信度</th>
                  <th>来源引用</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="(cand, ci) in conflict.candidates" :key="ci">
                  <td>{{ formatValue(cand.value) }}</td>
                  <td>{{ cand.evidence_count }}</td>
                  <td>{{ cand.confidence.toFixed(3) }}</td>
                  <td class="ref-cell">
                    {{ [...(cand.source_refs || []), ...(cand.chunk_refs || [])].join('、') || '—' }}
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>

        <div class="ev-section">
          <div class="section-label">证据切片（{{ data.chunks?.length || 0 }}）</div>
          <div v-if="!data.chunks?.length" class="muted">暂无可展示的切片证据</div>
          <div v-for="chunk in data.chunks" :key="chunk.chunk_id" class="chunk-card">
            <div class="chunk-head">
              <span class="chunk-id">{{ chunk.chunk_id }}</span>
              <span v-if="chunk.source === 'wiki'" class="chunk-tag wiki">
                Wiki 段落 · {{ chunk.wiki_slug }}@v{{ chunk.wiki_version }}
              </span>
              <span v-else class="chunk-tag">
                {{ chunk.knowledge_title || chunk.knowledge_id || '切片' }}
                <template v-if="chunk.start_at !== undefined && chunk.end_at !== undefined">
                  · 位置 {{ chunk.start_at }}–{{ chunk.end_at }}
                </template>
              </span>
            </div>
            <pre class="chunk-content">{{ chunk.content || '（空）' }}</pre>
          </div>
          <div v-if="data.missing_chunks && data.missing_chunks.length" class="missing">
            未找到的切片：{{ data.missing_chunks.join('、') }}
          </div>
        </div>
      </template>
    </div>
  </div>
</template>

<style scoped>
.ev-mask {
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
.ev-panel {
  width: 760px;
  max-width: 100%;
  background: #fff;
  border-radius: 12px;
  padding: 18px 20px;
  box-shadow: 0 18px 48px rgba(15, 23, 42, 0.18);
  color: #1f2937;
}
.ev-head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 12px;
  margin-bottom: 12px;
}
.ev-title {
  font-size: 16px;
  font-weight: 600;
}
.ev-sub {
  margin-top: 3px;
  font-size: 12px;
  color: #6b7280;
}
.ev-actions {
  display: flex;
  gap: 6px;
  flex-shrink: 0;
}
.placeholder {
  padding: 20px;
  text-align: center;
  color: #9ca3af;
  font-size: 13px;
}
.placeholder.error {
  color: #dc2626;
}
.ev-section {
  margin-top: 14px;
}
.section-label {
  font-size: 13px;
  font-weight: 600;
  margin-bottom: 8px;
}
.muted {
  font-size: 12px;
  color: #9ca3af;
}
.ref-list {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.ref-chip {
  padding: 2px 8px;
  border-radius: 999px;
  background: #eff6ff;
  color: #1d4ed8;
  font-size: 11px;
  word-break: break-all;
}
.conflict-card {
  border: 1px solid #e5e7eb;
  border-radius: 8px;
  padding: 10px;
  margin-bottom: 8px;
}
.conflict-attr {
  font-size: 12px;
  margin-bottom: 6px;
}
.chosen {
  margin-left: 12px;
  color: #047857;
}
.conflict-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 12px;
}
.conflict-table th,
.conflict-table td {
  padding: 6px 8px;
  border-bottom: 1px solid #f3f4f6;
  text-align: left;
  vertical-align: top;
}
.conflict-table th {
  color: #6b7280;
  font-weight: 500;
  background: #fafafa;
}
.ref-cell {
  word-break: break-all;
  color: #6b7280;
}
.chunk-card {
  border: 1px solid #e5e7eb;
  border-radius: 8px;
  margin-bottom: 8px;
  overflow: hidden;
}
.chunk-head {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 10px;
  background: #f9fafb;
  border-bottom: 1px solid #e5e7eb;
  font-size: 11px;
}
.chunk-id {
  font-family: monospace;
  color: #4b5563;
}
.chunk-tag {
  color: #6b7280;
}
.chunk-tag.wiki {
  color: #7c3aed;
}
.chunk-content {
  margin: 0;
  padding: 10px;
  font-size: 12px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-word;
  max-height: 240px;
  overflow: auto;
}
.missing {
  font-size: 12px;
  color: #b45309;
}
.btn {
  height: 26px;
  padding: 0 8px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  background: #fff;
  cursor: pointer;
  font-size: 11px;
}
.btn:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}
</style>
