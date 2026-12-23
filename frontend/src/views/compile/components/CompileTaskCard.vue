<script setup lang="ts">
import { computed } from 'vue'
import type { CompileRun } from '@/api/compile/types'

const props = defineProps<{ run: CompileRun | null }>()
const emit = defineEmits<{ (e: 'cancel', runId: string): void }>()

const progress = computed(() => props.run?.progress)
const percent = computed(() => {
  const p = progress.value
  if (!p || !p.total) return 0
  return Math.min(100, Math.round(((p.done + p.failed) / p.total) * 100))
})
const statusText = computed(() => {
  switch (props.run?.status) {
    case 'queued':
      return '排队中'
    case 'running':
      return '执行中'
    case 'succeeded':
      return '已完成'
    case 'failed':
      return '失败'
    case 'cancelled':
      return '已取消'
    default:
      return ''
  }
})
</script>

<template>
  <div v-if="run" class="task-card">
    <div class="task-head">
      <div>
        <span class="task-title">{{ run.type === 'plan' ? 'Schema 提案任务' : '实例构建任务' }}</span>
        <span class="task-status" :class="run.status">{{ statusText }}</span>
      </div>
      <button
        v-if="run.status === 'queued' || run.status === 'running'"
        class="btn small"
        @click="emit('cancel', run.id)"
      >
        取消
      </button>
    </div>
    <div v-if="progress" class="task-progress">
      <div class="progress-bar">
        <div class="progress-fill" :style="{ width: percent + '%' }" />
      </div>
      <div class="progress-text">
        {{ progress.stage }} · {{ progress.done }}/{{ progress.total }}
        <span v-if="progress.failed">（失败 {{ progress.failed }}）</span>
        <span v-if="progress.current_step"> · {{ progress.current_step }}</span>
      </div>
    </div>
    <div v-if="run.error" class="task-error">{{ run.error }}</div>
  </div>
</template>

<style scoped>
.task-card {
  border: 1px solid #e5e7eb;
  border-radius: 10px;
  padding: 10px 12px;
  background: #fff;
}
.task-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
}
.task-title {
  font-size: 13px;
  font-weight: 600;
}
.task-status {
  margin-left: 8px;
  font-size: 11px;
  padding: 2px 8px;
  border-radius: 999px;
  background: #f3f4f6;
  color: #4b5563;
}
.task-status.running,
.task-status.queued {
  background: #eff6ff;
  color: #2563eb;
}
.task-status.succeeded {
  background: #ecfdf5;
  color: #059669;
}
.task-status.failed {
  background: #fef2f2;
  color: #dc2626;
}
.task-status.cancelled {
  background: #f3f4f6;
  color: #6b7280;
}
.task-progress {
  margin-top: 8px;
}
.progress-bar {
  height: 6px;
  border-radius: 999px;
  background: #e5e7eb;
  overflow: hidden;
}
.progress-fill {
  height: 100%;
  background: #2563eb;
  transition: width 0.3s ease;
}
.progress-text {
  margin-top: 4px;
  font-size: 11px;
  color: #6b7280;
}
.task-error {
  margin-top: 6px;
  font-size: 12px;
  color: #dc2626;
  word-break: break-all;
}
.btn.small {
  height: 26px;
  padding: 0 10px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  background: #fff;
  cursor: pointer;
  font-size: 12px;
}
</style>
