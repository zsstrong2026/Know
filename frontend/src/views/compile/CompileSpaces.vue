<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  createCompileSpace,
  createCompileSpaceFromTemplate,
  deleteCompileSpace,
  listCompileSpaces,
  listCompileTemplates,
  updateCompileSpace,
} from '@/api/compile'
import type { CompileSpace, CompileTemplateInfo } from '@/api/compile/types'

const router = useRouter()
const spaces = ref<CompileSpace[]>([])
const templates = ref<CompileTemplateInfo[]>([])
const loading = ref(false)
const creating = ref(false)
const creatingVisible = ref(false)
const creatingTemplateId = ref('')
const form = ref({ name: '', description: '', visibility: 'workspace' as 'workspace' | 'private' })
const keyword = ref('')
const visibilityFilter = ref('')
const editingId = ref('')
const editForm = ref({ name: '', description: '', visibility: 'workspace' as 'workspace' | 'private' })
const savingEdit = ref(false)

const filteredSpaces = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  return spaces.value.filter((space) => {
    if (visibilityFilter.value === 'shared' && !space.shared) return false
    if (
      visibilityFilter.value &&
      visibilityFilter.value !== 'shared' &&
      (space.visibility !== visibilityFilter.value || space.shared)
    ) {
      return false
    }
    if (!kw) return true
    return (
      space.name.toLowerCase().includes(kw) ||
      (space.description || '').toLowerCase().includes(kw)
    )
  })
})

const load = async () => {
  loading.value = true
  try {
    const resp = await listCompileSpaces()
    spaces.value = resp.spaces || []
  } catch (e: any) {
    MessagePlugin.error(e?.message || '加载编译空间失败')
  } finally {
    loading.value = false
  }
}

const loadTemplates = async () => {
  try {
    const resp = await listCompileTemplates()
    templates.value = resp.templates || []
  } catch {
    templates.value = []
  }
}

// 按行业模板一键创建空间，并带上生成的 Schema 资产 ID 直接进入编辑
const applyTemplate = async (template: CompileTemplateInfo) => {
  creatingTemplateId.value = template.id
  try {
    const res = await createCompileSpaceFromTemplate(template.id)
    MessagePlugin.success(`已按「${template.name}」创建空间并生成初始 Schema`)
    router.push({
      path: `/platform/compile/${res.space.id}`,
      query: { asset: res.asset.id },
    })
  } catch (e: any) {
    MessagePlugin.error(e?.message || '模板创建失败')
  } finally {
    creatingTemplateId.value = ''
  }
}

const submitCreate = async () => {
  if (!form.value.name.trim()) {
    MessagePlugin.warning('请输入空间名称')
    return
  }
  creating.value = true
  try {
    const space = await createCompileSpace({
      name: form.value.name.trim(),
      description: form.value.description,
      visibility: form.value.visibility,
    })
    spaces.value.unshift(space)
    form.value = { name: '', description: '', visibility: 'workspace' }
    creatingVisible.value = false
    MessagePlugin.success('编译空间已创建')
  } catch (e: any) {
    MessagePlugin.error(e?.message || '创建失败')
  } finally {
    creating.value = false
  }
}

const enter = (space: CompileSpace) => {
  router.push(`/platform/compile/${space.id}`)
}

const openEdit = (space: CompileSpace) => {
  editingId.value = space.id
  editForm.value = {
    name: space.name,
    description: space.description || '',
    visibility: space.visibility === 'private' ? 'private' : 'workspace',
  }
}

const saveEdit = async () => {
  if (!editingId.value) return
  if (!editForm.value.name.trim()) {
    MessagePlugin.warning('请输入空间名称')
    return
  }
  savingEdit.value = true
  try {
    const updated = await updateCompileSpace(editingId.value, {
      name: editForm.value.name.trim(),
      description: editForm.value.description,
      visibility: editForm.value.visibility,
    })
    spaces.value = spaces.value.map((s) => (s.id === updated.id ? { ...s, ...updated, source_count: s.source_count, asset_count: s.asset_count, shared: s.shared } : s))
    editingId.value = ''
    MessagePlugin.success('编译空间已更新')
  } catch (e: any) {
    MessagePlugin.error(e?.message || '更新失败')
  } finally {
    savingEdit.value = false
  }
}

const remove = async (space: CompileSpace) => {
  if (!window.confirm(`确认删除编译空间「${space.name}」？其资产与实例将一并清理。`)) return
  try {
    await deleteCompileSpace(space.id)
    spaces.value = spaces.value.filter((s) => s.id !== space.id)
    MessagePlugin.success('已删除')
  } catch (e: any) {
    MessagePlugin.error(e?.message || '删除失败')
  }
}

onMounted(() => {
  load()
  loadTemplates()
})
</script>

<template>
  <div class="compile-spaces-page">
    <div class="page-header">
      <div>
        <h2>知识编译</h2>
        <p class="subtitle">按业务域将文档编译为本体 Schema 与结构化实例，经人工审阅后发布与导出。</p>
      </div>
      <div class="header-actions">
        <button class="btn primary" @click="creatingVisible = true">新建空间</button>
      </div>
    </div>

    <div class="section-head">
      <div>
        <div class="section-title">我的编译空间</div>
        <div class="section-sub">共 {{ spaces.length }} 个空间，已筛选 {{ filteredSpaces.length }} 个</div>
      </div>
    </div>

    <div class="filter-row">
      <input v-model="keyword" class="input" placeholder="搜索空间名称 / 描述" />
      <select v-model="visibilityFilter" class="input select">
        <option value="">全部可见性</option>
        <option value="workspace">工作空间</option>
        <option value="private">私有</option>
        <option value="shared">组织共享</option>
      </select>
    </div>

    <div v-if="loading" class="empty">加载中…</div>
    <div v-else-if="spaces.length === 0" class="empty">暂无编译空间，先新建一个业务域空间。</div>
    <div v-else-if="filteredSpaces.length === 0" class="empty">没有符合筛选条件的编译空间。</div>
    <div v-else class="space-grid">
      <div v-for="space in filteredSpaces" :key="space.id" class="space-card">
        <div class="space-card-head">
          <div class="space-name">{{ space.name }}</div>
          <span v-if="space.shared" class="badge shared">
            组织共享 · {{ space.organization_name || '只读' }}
          </span>
          <span v-else class="badge" :class="space.visibility">
            {{ space.visibility === 'private' ? '私有' : '工作空间' }}
          </span>
        </div>
        <div class="space-desc">{{ space.description || '暂无描述' }}</div>
        <div class="space-meta">
          引用知识 {{ space.source_count ?? 0 }} · 资产 {{ space.asset_count ?? 0 }} · 更新于
          {{ new Date(space.updated_at).toLocaleString() }}
        </div>
        <div class="space-actions">
          <button class="btn primary small" @click="enter(space)">进入</button>
          <button v-if="!space.shared" class="btn small" @click="openEdit(space)">编辑</button>
          <button v-if="!space.shared" class="btn danger small" @click="remove(space)">删除</button>
        </div>
      </div>
    </div>

    <div v-if="templates.length" class="template-section">
      <div class="section-head">
        <div>
          <div class="section-title">行业模板 · 一键创建空间</div>
          <div class="section-sub">选择模板将自动创建编译空间，并生成可继续编辑的初始 Schema 草稿。</div>
        </div>
      </div>
      <div class="template-grid">
        <div v-for="tpl in templates" :key="tpl.id" class="template-card">
          <div class="template-head">
            <div class="template-name">{{ tpl.name }}</div>
            <span class="badge">
              {{ tpl.schema?.objects?.length || 0 }} 对象 / {{ tpl.schema?.relations?.length || 0 }} 关系
            </span>
          </div>
          <div class="template-desc">{{ tpl.description }}</div>
          <div class="template-scenario">{{ tpl.scenario }}</div>
          <div class="template-goal">推荐目标：{{ tpl.goal }}</div>
          <button
            class="btn primary small"
            :disabled="creatingTemplateId === tpl.id"
            @click="applyTemplate(tpl)"
          >
            {{ creatingTemplateId === tpl.id ? '创建中…' : '用此模板创建空间' }}
          </button>
        </div>
      </div>
    </div>

    <div v-if="creatingVisible" class="edit-mask" @click.self="creatingVisible = false">
      <div class="edit-panel create-panel">
        <div class="create-title">新建编译空间</div>
        <input v-model="form.name" class="input full" placeholder="空间名称（必填）" maxlength="80" />
        <select v-model="form.visibility" class="input full">
          <option value="workspace">工作空间可见</option>
          <option value="private">私有（仅创建者）</option>
        </select>
        <input v-model="form.description" class="input full" placeholder="描述（可选）" maxlength="200" />
        <div class="space-actions">
          <button class="btn primary small" :disabled="creating" @click="submitCreate">
            {{ creating ? '创建中…' : '创建空间' }}
          </button>
          <button class="btn small" @click="creatingVisible = false">取消</button>
        </div>
      </div>
    </div>

    <div v-if="editingId" class="edit-mask" @click.self="editingId = ''">
      <div class="edit-panel">
        <div class="create-title">编辑编译空间</div>
        <div class="edit-row">
          <input v-model="editForm.name" class="input full" placeholder="空间名称（必填）" maxlength="80" />
        </div>
        <div class="edit-row">
          <select v-model="editForm.visibility" class="input full">
            <option value="workspace">工作空间可见</option>
            <option value="private">私有（仅创建者）</option>
          </select>
        </div>
        <div class="edit-row">
          <input v-model="editForm.description" class="input full" placeholder="描述（可选）" maxlength="200" />
        </div>
        <div class="space-actions">
          <button class="btn primary small" :disabled="savingEdit" @click="saveEdit">
            {{ savingEdit ? '保存中…' : '保存' }}
          </button>
          <button class="btn small" @click="editingId = ''">取消</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.compile-spaces-page {
  padding: 24px 32px;
  color: #1f2937;
  height: 100%;
  min-height: 0;
  overflow-y: auto;
  box-sizing: border-box;
}
.page-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 12px;
  flex-wrap: wrap;
}
.page-header h2 {
  margin: 0 0 6px;
  font-size: 22px;
}
.header-actions {
  display: flex;
  gap: 8px;
  margin-left: auto;
}
.subtitle {
  margin: 0;
  color: #6b7280;
  font-size: 13px;
}
.section-head {
  margin-top: 20px;
}
.section-title {
  font-weight: 600;
  font-size: 14px;
}
.section-sub {
  margin-top: 4px;
  color: #6b7280;
  font-size: 12px;
}
.filter-row {
  margin-top: 16px;
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
}
.filter-row .input {
  flex: 1 1 180px;
  min-width: 0;
}
.edit-mask {
  position: fixed;
  inset: 0;
  background: rgba(17, 24, 39, 0.35);
  display: flex;
  justify-content: center;
  align-items: center;
  z-index: 1250;
}
.create-panel {
  width: 440px;
}
.edit-panel {
  width: 420px;
  max-width: 92vw;
  background: #fff;
  border-radius: 10px;
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.edit-row {
  display: flex;
}
.create-card {
  margin-top: 20px;
  padding: 16px;
  border: 1px solid #e5e7eb;
  border-radius: 10px;
  background: #fafafa;
}
.create-title {
  font-weight: 600;
  margin-bottom: 10px;
}
.create-row {
  display: flex;
  gap: 10px;
  margin-bottom: 10px;
  flex-wrap: wrap;
}
.create-row .input {
  min-width: 0;
  flex: 1 1 160px;
}
.input {
  height: 34px;
  padding: 0 10px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  background: #fff;
  font-size: 13px;
  outline: none;
}
.input:focus {
  border-color: #2563eb;
}
.input.full {
  width: 100%;
  box-sizing: border-box;
}
.input.select {
  min-width: 160px;
}
.btn {
  height: 34px;
  padding: 0 14px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  background: #fff;
  cursor: pointer;
  font-size: 13px;
}
.btn.primary {
  background: #2563eb;
  border-color: #2563eb;
  color: #fff;
}
.btn.danger {
  color: #dc2626;
  border-color: #fecaca;
}
.btn.small {
  height: 28px;
  padding: 0 10px;
  font-size: 12px;
}
.btn:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}
.empty {
  margin-top: 24px;
  padding: 32px;
  text-align: center;
  color: #9ca3af;
  border: 1px dashed #e5e7eb;
  border-radius: 10px;
}
.template-section {
  margin-top: 28px;
  padding-top: 18px;
  border-top: 1px solid #f3f4f6;
}
.template-grid {
  margin-top: 10px;
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: 12px;
}
.template-card {
  padding: 14px;
  border: 1px solid #e5e7eb;
  border-radius: 10px;
  background: #fff;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.template-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
}
.template-name {
  font-weight: 600;
  font-size: 14px;
}
.template-desc {
  color: #4b5563;
  font-size: 12px;
  line-height: 1.6;
}
.template-scenario {
  color: #6b7280;
  font-size: 11px;
  line-height: 1.6;
}
.template-goal {
  color: #6b7280;
  font-size: 11px;
  line-height: 1.6;
  flex: 1;
}
.template-card .btn {
  align-self: flex-start;
  margin-top: 4px;
}
.space-grid {
  margin-top: 20px;
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: 14px;
}
.space-card {
  padding: 14px;
  border: 1px solid #e5e7eb;
  border-radius: 10px;
  background: #fff;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.space-card-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
}
.space-name {
  font-weight: 600;
  font-size: 15px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.badge {
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 11px;
  background: #eff6ff;
  color: #2563eb;
  flex-shrink: 0;
}
.badge.private {
  background: #fef3c7;
  color: #b45309;
}
.badge.shared {
  background: #ecfdf5;
  color: #047857;
}
.space-desc {
  color: #4b5563;
  font-size: 13px;
  min-height: 34px;
}
.space-meta {
  color: #9ca3af;
  font-size: 11px;
}
.space-actions {
  display: flex;
  gap: 8px;
  margin-top: 4px;
  flex-wrap: wrap;
}
@media (max-width: 768px) {
  .compile-spaces-page {
    padding: 16px;
  }
  .template-head {
    flex-wrap: wrap;
  }
}
</style>
