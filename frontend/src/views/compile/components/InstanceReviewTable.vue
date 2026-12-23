<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  listCompileEntities,
  listCompileRelations,
  mergeCompileEntities,
  reviewCompileInstances,
  splitCompileEntity,
  updateCompileEntityDraft,
  updateCompileRelationDraft,
} from '@/api/compile'
import type { CompileEntity, CompileRelation } from '@/api/compile/types'
import CompileInstanceEvidenceDrawer from './CompileInstanceEvidenceDrawer.vue'

const props = defineProps<{
  assetId: string
  /** 组织共享等只读场景：隐藏审阅、编辑与发布操作 */
  readonly?: boolean
  /** 图谱视图联动：定位到指定类型 / 名称的实例 */
  locate?: { entityType?: string; query?: string; token?: number } | null
}>()
const emit = defineEmits<{ (e: 'publish'): void }>()

const tab = ref<'entity' | 'relation'>('entity')
const statusFilter = ref('')
const entityTypeFilter = ref('')
const queryFilter = ref('')
const page = ref(1)
const pageSize = 50
const total = ref(0)
const loading = ref(false)
const entities = ref<CompileEntity[]>([])
const relations = ref<CompileRelation[]>([])
const editingId = ref('')
const editText = ref('')
// 实体合并：勾选两条同类型实体，第一条作为保留目标，第二条并入目标
const selectedEntityIds = ref<string[]>([])
// 证据与冲突对比抽屉
const evidenceVisible = ref(false)
const evidenceTarget = ref<{ kind: 'entity' | 'relation'; id: string; name: string } | null>(null)

const openEvidence = (kind: 'entity' | 'relation', item: CompileEntity | CompileRelation) => {
  evidenceTarget.value = { kind, id: item.id, name: item.name }
  evidenceVisible.value = true
}

const load = async () => {
  if (!props.assetId) return
  loading.value = true
  try {
    const filter = {
      status: statusFilter.value || undefined,
      entity_type: entityTypeFilter.value.trim() || undefined,
      query: queryFilter.value.trim() || undefined,
      page: page.value,
      page_size: pageSize,
    }
    if (tab.value === 'entity') {
      const resp = await listCompileEntities(props.assetId, filter)
      entities.value = resp.items || []
      total.value = resp.total || 0
    } else {
      const resp = await listCompileRelations(props.assetId, filter)
      relations.value = resp.items || []
      total.value = resp.total || 0
    }
  } catch (e: any) {
    MessagePlugin.error(e?.message || '加载实例失败')
  } finally {
    loading.value = false
  }
}

watch([tab, statusFilter, entityTypeFilter, queryFilter, () => props.assetId], () => {
  page.value = 1
  editingId.value = ''
  selectedEntityIds.value = []
  load()
})

watch(
  () => props.locate,
  (locate) => {
    if (!locate) return
    tab.value = 'entity'
    entityTypeFilter.value = locate.entityType || ''
    queryFilter.value = locate.query || ''
    statusFilter.value = ''
    page.value = 1
    load()
  },
)

const toggleSelectEntity = (id: string) => {
  const index = selectedEntityIds.value.indexOf(id)
  if (index >= 0) {
    selectedEntityIds.value.splice(index, 1)
  } else {
    selectedEntityIds.value.push(id)
  }
}

const mergeSelectedEntities = async () => {
  if (selectedEntityIds.value.length !== 2) {
    MessagePlugin.warning('请勾选两条同类型实体进行合并')
    return
  }
  const targetId = selectedEntityIds.value[0]
  const sourceId = selectedEntityIds.value[1]
  const target = entities.value.find((e) => e.id === targetId)
  const source = entities.value.find((e) => e.id === sourceId)
  if (!target || !source) return
  if (target.entity_type !== source.entity_type) {
    MessagePlugin.warning('只能合并同一类型的实体')
    return
  }
  if (!window.confirm(`将「${source.name}」合并到「${target.name}」？合并后来源实体将被移除，关系端点会自动重连。`)) {
    return
  }
  try {
    const resp = await mergeCompileEntities(props.assetId, {
      target_entity_id: targetId,
      source_entity_id: sourceId,
    })
    MessagePlugin.success(
      `已合并：迁移关系 ${resp.moved_relations} 条，合并重复关系 ${resp.merged_relations} 条`,
    )
    selectedEntityIds.value = []
    await load()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '合并失败')
  }
}

const splitOneEntity = async (item: CompileEntity) => {
  const name = window.prompt(`从「${item.name}」拆分新实体，请输入新实体名称：`)
  if (!name || !name.trim()) return
  try {
    const resp = await splitCompileEntity(props.assetId, {
      entity_id: item.id,
      name: name.trim(),
    })
    MessagePlugin.success(`已拆分出新实体「${resp.entity.name}」，可在关系实例中迁移端点`)
    await load()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '拆分失败')
  }
}

const startEdit = (item: CompileEntity | CompileRelation) => {
  editingId.value = item.id
  editText.value = JSON.stringify(item.draft_properties || item.properties || {}, null, 2)
}

const cancelEdit = () => {
  editingId.value = ''
  editText.value = ''
}

const saveDraft = async (item: CompileEntity | CompileRelation) => {
  let parsed: Record<string, unknown>
  try {
    parsed = JSON.parse(editText.value)
  } catch {
    MessagePlugin.warning('属性不是合法 JSON')
    return
  }
  try {
    if (tab.value === 'entity') {
      await updateCompileEntityDraft(item.id, parsed)
    } else {
      await updateCompileRelationDraft(item.id, parsed)
    }
    MessagePlugin.success('属性草稿已保存')
    cancelEdit()
    await load()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '保存草稿失败')
  }
}

const reviewOne = async (item: CompileEntity | CompileRelation, decision: 'approved' | 'rejected') => {
  try {
    await reviewCompileInstances(props.assetId, {
      kind: tab.value,
      decision,
      ids: [item.id],
    })
    await load()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '审阅失败')
  }
}

const approveAllPending = async () => {
  if (!window.confirm('确认一键通过当前筛选范围内所有待审阅实例？')) return
  try {
    const resp = await reviewCompileInstances(props.assetId, {
      kind: tab.value,
      decision: 'approved',
      all: true,
      filter: { status: 'pending' },
    })
    MessagePlugin.success(`已通过 ${resp.reviewed} 条`)
    await load()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '批量通过失败')
  }
}

const changePage = (delta: number) => {
  const next = page.value + delta
  if (next < 1) return
  if ((next - 1) * pageSize >= total.value) return
  page.value = next
  load()
}

onMounted(load)
</script>

<template>
  <div class="review-panel">
    <div class="review-toolbar">
      <div class="tabs">
        <button class="tab" :class="{ active: tab === 'entity' }" @click="tab = 'entity'">对象实例</button>
        <button class="tab" :class="{ active: tab === 'relation' }" @click="tab = 'relation'">关系实例</button>
      </div>
      <div class="filters">
        <select v-model="statusFilter" class="input select">
          <option value="">全部状态</option>
          <option value="pending">待审阅</option>
          <option value="approved">已通过</option>
          <option value="rejected">已驳回</option>
        </select>
        <input
          v-if="tab === 'entity'"
          v-model="entityTypeFilter"
          class="input"
          placeholder="类型筛选"
        />
        <input v-model="queryFilter" class="input" placeholder="名称/关键词" />
        <button class="btn" @click="load">刷新</button>
        <button
          v-if="tab === 'entity' && !props.readonly"
          class="btn"
          :disabled="selectedEntityIds.length !== 2"
          @click="mergeSelectedEntities"
        >
          合并所选（{{ selectedEntityIds.length }}）
        </button>
        <button v-if="!props.readonly" class="btn primary" @click="approveAllPending">一键通过待审阅</button>
        <button v-if="!props.readonly" class="btn success" @click="emit('publish')">发布实例</button>
      </div>
    </div>

    <div v-if="loading" class="empty">加载中…</div>
    <div v-else-if="(tab === 'entity' ? entities : relations).length === 0" class="empty">暂无实例</div>
    <div v-else class="table-wrap">
      <table class="table">
        <thead>
          <tr>
            <th v-if="tab === 'entity' && !props.readonly" style="width: 32px">选</th>
            <th>名称 / 类型</th>
            <th>属性</th>
            <th>证据</th>
            <th>冲突</th>
            <th>状态</th>
            <th style="width: 220px">操作</th>
          </tr>
        </thead>
        <tbody v-if="tab === 'entity'">
          <tr v-for="item in entities" :key="item.id">
            <td v-if="!props.readonly">
              <input
                type="checkbox"
                :checked="selectedEntityIds.includes(item.id)"
                @change="toggleSelectEntity(item.id)"
              />
            </td>
            <td>
              <div class="name">{{ item.name }}</div>
              <div class="meta">{{ item.entity_type }}</div>
            </td>
            <td>
              <pre v-if="editingId === item.id" class="edit-box">
                <textarea v-model="editText" rows="6" class="textarea" />
              </pre>
              <pre v-else class="props">{{ JSON.stringify(item.draft_properties || item.properties || {}, null, 2) }}</pre>
            </td>
            <td>
              <div class="meta">文档 {{ item.source_refs?.length || 0 }}</div>
              <div class="meta">切片 {{ item.chunk_refs?.length || 0 }}</div>
            </td>
            <td>
              <span v-if="item.conflicts && item.conflicts.length" class="badge conflict" :title="JSON.stringify(item.conflicts)">
                冲突 {{ item.conflicts.length }}
              </span>
              <span v-if="item.quality_flags && item.quality_flags.length" class="badge quality" :title="item.quality_flags.join('\n')">
                质量提示 {{ item.quality_flags.length }}
              </span>
              <span v-if="!(item.conflicts && item.conflicts.length) && !(item.quality_flags && item.quality_flags.length)" class="meta">—</span>
            </td>
            <td>
              <span class="badge" :class="item.review_status">{{ item.review_status }}</span>
            </td>
            <td>
              <div class="row-actions">
                <button class="btn small" @click="openEvidence('entity', item)">查看证据</button>
                <span v-if="props.readonly" class="meta">只读</span>
                <template v-else-if="editingId === item.id">
                  <button class="btn small primary" @click="saveDraft(item)">保存草稿</button>
                  <button class="btn small" @click="cancelEdit">取消</button>
                </template>
                <template v-else>
                  <button class="btn small" @click="startEdit(item)">编辑</button>
                  <button class="btn small success" @click="reviewOne(item, 'approved')">通过</button>
                  <button class="btn small danger" @click="reviewOne(item, 'rejected')">驳回</button>
                  <button class="btn small" @click="splitOneEntity(item)">拆分</button>
                </template>
              </div>
            </td>
          </tr>
        </tbody>
        <tbody v-else>
          <tr v-for="item in relations" :key="item.id">
            <td>
              <div class="name">{{ item.name }}</div>
              <div class="meta">{{ item.relation_type }}</div>
            </td>
            <td>
              <pre v-if="editingId === item.id" class="edit-box">
                <textarea v-model="editText" rows="6" class="textarea" />
              </pre>
              <pre v-else class="props">{{ JSON.stringify(item.draft_properties || item.properties || {}, null, 2) }}</pre>
            </td>
            <td>
              <div class="meta">文档 {{ item.source_refs?.length || 0 }}</div>
              <div class="meta">切片 {{ item.chunk_refs?.length || 0 }}</div>
            </td>
            <td>
              <span v-if="item.conflicts && item.conflicts.length" class="badge conflict" :title="JSON.stringify(item.conflicts)">
                冲突 {{ item.conflicts.length }}
              </span>
              <span v-if="item.quality_flags && item.quality_flags.length" class="badge quality" :title="item.quality_flags.join('\n')">
                质量提示 {{ item.quality_flags.length }}
              </span>
              <span v-if="!(item.conflicts && item.conflicts.length) && !(item.quality_flags && item.quality_flags.length)" class="meta">—</span>
            </td>
            <td>
              <span class="badge" :class="item.review_status">{{ item.review_status }}</span>
            </td>
            <td>
              <div class="row-actions">
                <button class="btn small" @click="openEvidence('relation', item)">查看证据</button>
                <span v-if="props.readonly" class="meta">只读</span>
                <template v-else-if="editingId === item.id">
                  <button class="btn small primary" @click="saveDraft(item)">保存草稿</button>
                  <button class="btn small" @click="cancelEdit">取消</button>
                </template>
                <template v-else>
                  <button class="btn small" @click="startEdit(item)">编辑</button>
                  <button class="btn small success" @click="reviewOne(item, 'approved')">通过</button>
                  <button class="btn small danger" @click="reviewOne(item, 'rejected')">驳回</button>
                </template>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
      <div class="pager">
        <span>共 {{ total }} 条</span>
        <button class="btn small" :disabled="page <= 1" @click="changePage(-1)">上一页</button>
        <span>第 {{ page }} 页</span>
        <button class="btn small" :disabled="(page) * pageSize >= total" @click="changePage(1)">下一页</button>
      </div>
    </div>

    <CompileInstanceEvidenceDrawer
      :visible="evidenceVisible"
      :asset-id="props.assetId"
      :kind="evidenceTarget?.kind || 'entity'"
      :instance-id="evidenceTarget?.id || ''"
      :instance-name="evidenceTarget?.name"
      @close="evidenceVisible = false"
    />
  </div>
</template>

<style scoped>
.review-panel {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.review-toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.tabs {
  display: flex;
  gap: 4px;
}
.tab {
  height: 30px;
  padding: 0 12px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  background: #fff;
  cursor: pointer;
  font-size: 12px;
}
.tab.active {
  background: #eff6ff;
  border-color: #2563eb;
  color: #2563eb;
  font-weight: 600;
}
.filters {
  display: flex;
  gap: 6px;
  align-items: center;
  flex-wrap: wrap;
}
.filters .input {
  min-width: 0;
  max-width: 180px;
}
.input.select {
  height: 30px;
  padding: 0 8px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  font-size: 12px;
  background: #fff;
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
.btn.success {
  background: #059669;
  border-color: #059669;
  color: #fff;
}
.btn.danger {
  color: #dc2626;
  border-color: #fecaca;
}
.btn.small {
  height: 26px;
  padding: 0 8px;
  font-size: 11px;
}
.btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}
.table-wrap {
  border: 1px solid #e5e7eb;
  border-radius: 8px;
  overflow: auto;
}
.table {
  width: 100%;
  border-collapse: collapse;
  font-size: 12px;
}
.table th,
.table td {
  padding: 8px;
  border-bottom: 1px solid #f3f4f6;
  text-align: left;
  vertical-align: top;
}
.table th {
  background: #fafafa;
  color: #4b5563;
  font-weight: 600;
  white-space: nowrap;
}
.name {
  font-weight: 600;
  color: #111827;
}
.meta {
  color: #6b7280;
  font-size: 11px;
}
.props {
  margin: 0;
  max-width: 320px;
  max-height: 120px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-all;
  font-size: 11px;
  color: #374151;
  background: #f9fafb;
  padding: 4px;
  border-radius: 4px;
}
.edit-box {
  margin: 0;
}
.textarea {
  width: 100%;
  min-width: 240px;
  box-sizing: border-box;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  padding: 6px;
  font-size: 11px;
  font-family: monospace;
}
.badge {
  display: inline-block;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 11px;
  background: #f3f4f6;
  color: #4b5563;
}
.badge.pending {
  background: #fef3c7;
  color: #92400e;
}
.badge.approved {
  background: #ecfdf5;
  color: #059669;
}
.badge.rejected {
  background: #fef2f2;
  color: #dc2626;
}
.badge.conflict {
  background: #fef2f2;
  color: #b91c1c;
}
.badge.quality {
  background: #fffbeb;
  color: #b45309;
}
.row-actions {
  display: flex;
  gap: 4px;
  flex-wrap: wrap;
}
.pager {
  display: flex;
  gap: 8px;
  align-items: center;
  padding: 8px;
  font-size: 12px;
  color: #4b5563;
}
.empty {
  padding: 24px;
  text-align: center;
  color: #9ca3af;
  border: 1px dashed #e5e7eb;
  border-radius: 8px;
  font-size: 12px;
}
</style>
