<script setup lang="ts">
import { ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { listCompileRevisions, revertCompileAsset } from '@/api/compile'
import type { CompileAssetRevision } from '@/api/compile/types'

const props = defineProps<{ visible: boolean; assetId: string }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'reverted'): void }>()

const loading = ref(false)
const revisions = ref<CompileAssetRevision[]>([])

const load = async () => {
  if (!props.assetId) return
  loading.value = true
  try {
    const resp = await listCompileRevisions(props.assetId)
    revisions.value = resp.revisions || []
  } catch (e: any) {
    MessagePlugin.error(e?.message || '加载版本失败')
  } finally {
    loading.value = false
  }
}

watch(
  () => [props.visible, props.assetId],
  () => {
    if (props.visible) load()
  },
  { immediate: true },
)

const revert = async (version: number) => {
  if (!window.confirm(`确认回滚到 v${version}？将生成新的草稿，不直接覆盖线上。`)) return
  try {
    await revertCompileAsset(props.assetId, version)
    MessagePlugin.success('已生成回滚草稿')
    emit('reverted')
    emit('close')
  } catch (e: any) {
    MessagePlugin.error(e?.message || '回滚失败')
  }
}
</script>

<template>
  <div v-if="props.visible" class="drawer-mask" @click.self="emit('close')">
    <div class="drawer">
      <div class="drawer-head">
        <span>版本历史</span>
        <button class="btn small" @click="emit('close')">关闭</button>
      </div>
      <div v-if="loading" class="empty">加载中…</div>
      <div v-else-if="revisions.length === 0" class="empty">暂无发布版本</div>
      <div v-else class="revision-list">
        <div v-for="rev in revisions" :key="rev.id" class="revision-item">
          <div class="revision-head">
            <span class="version">v{{ rev.version }}</span>
            <span class="time">{{ new Date(rev.created_at).toLocaleString() }}</span>
          </div>
          <div class="summary">{{ rev.change_summary || '无变更说明' }}</div>
          <div class="actions">
            <button class="btn small" @click="revert(rev.version)">回滚为草稿</button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.drawer-mask {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.25);
  display: flex;
  justify-content: flex-end;
  z-index: 1250;
}
.drawer {
  width: 420px;
  max-width: 90vw;
  height: 100%;
  background: #fff;
  padding: 16px;
  box-sizing: border-box;
  overflow: auto;
}
.drawer-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-weight: 600;
  margin-bottom: 12px;
}
.revision-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.revision-item {
  border: 1px solid #e5e7eb;
  border-radius: 8px;
  padding: 10px;
}
.revision-head {
  display: flex;
  justify-content: space-between;
  font-size: 12px;
}
.version {
  font-weight: 600;
}
.time {
  color: #9ca3af;
}
.summary {
  margin: 6px 0;
  font-size: 12px;
  color: #4b5563;
}
.actions {
  display: flex;
  justify-content: flex-end;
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
.btn.small {
  height: 26px;
}
.empty {
  padding: 24px;
  text-align: center;
  color: #9ca3af;
  font-size: 12px;
}
</style>
