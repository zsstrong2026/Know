<script setup lang="ts">
import type { CompileAsset } from '@/api/compile/types'

const props = defineProps<{ assets: CompileAsset[]; activeAssetId?: string; readonly?: boolean }>()
const emit = defineEmits<{
  (e: 'open', asset: CompileAsset): void
  (e: 'publish', asset: CompileAsset): void
  (e: 'offline', asset: CompileAsset): void
  (e: 'export', asset: CompileAsset, format: 'zip' | 'json' | 'yaml' | 'ttl'): void
  (e: 'revisions', asset: CompileAsset): void
  (e: 'quality', asset: CompileAsset): void
  (e: 'sync-neo4j', asset: CompileAsset): void
  (e: 'remove', asset: CompileAsset): void
}>()

const kindLabel = (kind: string) => {
  if (kind === 'ontology_schema') return '本体 Schema'
  if (kind === 'knowledge_graph') return '知识图谱'
  return '本体实例'
}
const isInstanceKind = (kind: string) => kind === 'ontology' || kind === 'knowledge_graph'
const statusLabel = (status: string) => {
  if (status === 'published') return '已发布'
  if (status === 'offline') return '已下线'
  return '草稿'
}
const missingCount = (asset: CompileAsset) => asset.source_state?.missing_docs?.length || 0
const updatedCount = (asset: CompileAsset) => asset.source_state?.updated_docs?.length || 0
</script>

<template>
  <div class="asset-list">
    <div v-if="props.assets.length === 0" class="empty">暂无编译资产</div>
    <div
      v-for="asset in props.assets"
      :key="asset.id"
      class="asset-card"
      :class="{ active: props.activeAssetId === asset.id }"
    >
      <div class="asset-head">
        <div class="asset-name">{{ asset.name }}</div>
        <span class="badge kind">{{ kindLabel(asset.kind) }}</span>
        <span class="badge" :class="asset.status">{{ statusLabel(asset.status) }}</span>
      </div>
      <div class="asset-meta">
        版本 v{{ asset.current_version }} · 更新于 {{ new Date(asset.updated_at).toLocaleString() }}
      </div>
      <div v-if="missingCount(asset) || updatedCount(asset)" class="stale-row">
        <span v-if="missingCount(asset)" class="badge stale">来源缺失 {{ missingCount(asset) }}</span>
        <span v-if="updatedCount(asset)" class="badge stale">已过期 {{ updatedCount(asset) }}</span>
      </div>
      <div class="asset-actions">
        <button class="btn small primary" @click="emit('open', asset)">打开</button>
        <button
          v-if="!props.readonly && asset.status !== 'published'"
          class="btn small primary"
          @click="emit('publish', asset)"
        >
          发布
        </button>
        <button
          v-if="!props.readonly && asset.status === 'published'"
          class="btn small"
          @click="emit('offline', asset)"
        >
          下线
        </button>
        <button class="btn small" @click="emit('quality', asset)">质量报告</button>
        <details class="more-actions">
          <summary class="btn small">更多</summary>
          <div class="more-menu">
            <button
              v-if="isInstanceKind(asset.kind) && asset.status === 'published'"
              class="btn small success"
              @click="emit('export', asset, 'zip')"
            >
              导出 ZIP
            </button>
            <button
              v-if="isInstanceKind(asset.kind) && asset.status === 'published'"
              class="btn small"
              @click="emit('export', asset, 'ttl')"
            >
              导出 TTL
            </button>
            <button v-if="asset.kind === 'ontology_schema'" class="btn small" @click="emit('export', asset, 'json')">
              导出 JSON
            </button>
            <button
              v-if="!props.readonly && isInstanceKind(asset.kind) && asset.status === 'published'"
              class="btn small"
              @click="emit('sync-neo4j', asset)"
            >
              同步 Neo4j
            </button>
            <button class="btn small" @click="emit('revisions', asset)">版本</button>
            <button v-if="!props.readonly" class="btn small danger" @click="emit('remove', asset)">删除</button>
          </div>
        </details>
      </div>
    </div>
  </div>
</template>

<style scoped>
.asset-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.asset-card {
  border: 1px solid #e5e7eb;
  border-radius: 8px;
  padding: 10px;
  background: #fff;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.asset-card.active {
  border-color: #2563eb;
  box-shadow: 0 0 0 1px #bfdbfe;
}
.asset-head {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.asset-name {
  font-weight: 600;
  font-size: 13px;
  color: #111827;
  flex: 1;
  min-width: 100px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.badge {
  padding: 2px 7px;
  border-radius: 999px;
  font-size: 10px;
  background: #f3f4f6;
  color: #4b5563;
}
.badge.kind {
  background: #eff6ff;
  color: #2563eb;
}
.badge.published {
  background: #ecfdf5;
  color: #059669;
}
.badge.offline {
  background: #f3f4f6;
  color: #6b7280;
}
.badge.stale {
  background: #fef3c7;
  color: #92400e;
}
.asset-meta {
  font-size: 11px;
  color: #9ca3af;
}
.stale-row {
  display: flex;
  gap: 4px;
  flex-wrap: wrap;
}
.asset-actions {
  display: flex;
  gap: 4px;
  flex-wrap: wrap;
  align-items: center;
}
.more-actions {
  position: relative;
}
.more-actions summary {
  list-style: none;
  display: inline-flex;
  align-items: center;
}
.more-actions summary::-webkit-details-marker {
  display: none;
}
.more-actions summary::after {
  content: '▾';
  margin-left: 3px;
  font-size: 9px;
}
.more-menu {
  position: absolute;
  right: 0;
  top: calc(100% + 4px);
  z-index: 20;
  min-width: 110px;
  padding: 4px;
  border: 1px solid #e5e7eb;
  border-radius: 8px;
  background: #fff;
  box-shadow: 0 8px 20px rgba(15, 23, 42, 0.12);
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.more-menu .btn {
  width: 100%;
  justify-content: flex-start;
  border-color: transparent;
  text-align: left;
}
.more-menu .btn:hover {
  background: #f3f4f6;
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
.btn.primary {
  background: #2563eb;
  border-color: #2563eb;
  color: #fff;
}
.btn.success {
  background: #059669;
  border-color: #059669;
  color: #fff;
}
.btn.danger {
  color: #dc2626;
  border-color: #fecaca;
}
.empty {
  padding: 16px;
  text-align: center;
  color: #9ca3af;
  font-size: 12px;
  border: 1px dashed #e5e7eb;
  border-radius: 8px;
}
</style>
