<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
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
import { formatDateTime } from './utils'
import './compile-paper.css'

const router = useRouter()
const spaces = ref<CompileSpace[]>([])
const templates = ref<CompileTemplateInfo[]>([])
const loading = ref(false)
const keyword = ref('')
const visFilter = ref<'all' | 'workspace' | 'private' | 'shared'>('all')

// 新建 / 编辑 / 删除弹窗状态
const createVisible = ref(false)
const creating = ref(false)
const createForm = ref({ name: '', description: '', visibility: 'workspace' as 'workspace' | 'private' })
const editingId = ref('')
const editForm = ref({ name: '', description: '', visibility: 'workspace' as 'workspace' | 'private' })
const savingEdit = ref(false)
const deletingSpace = ref<CompileSpace | null>(null)
const deleting = ref(false)
const creatingTemplateId = ref('')

const isShared = (space: CompileSpace) => Boolean(space.shared)
const isPrivate = (space: CompileSpace) => !space.shared && space.visibility === 'private'
const isWorkspace = (space: CompileSpace) => !space.shared && space.visibility !== 'private'

const stats = computed(() => ({
  total: spaces.value.length,
  workspace: spaces.value.filter(isWorkspace).length,
  private: spaces.value.filter(isPrivate).length,
  shared: spaces.value.filter(isShared).length,
  assets: spaces.value.reduce((sum, s) => sum + Number(s.asset_count || 0), 0),
  templates: templates.value.length,
  workspaceVisible: spaces.value.filter(isWorkspace).length,
  privateVisible: spaces.value.filter(isPrivate).length,
  sharedVisible: spaces.value.filter(isShared).length,
}))

const latestSpaceName = computed(() => {
  const sorted = [...spaces.value].sort(
    (a, b) => new Date(b.updated_at).getTime() - new Date(a.updated_at).getTime(),
  )
  return sorted[0]?.name || '—'
})

const filteredSpaces = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  return spaces.value.filter((space) => {
    if (visFilter.value === 'shared' && !space.shared) return false
    if (
      visFilter.value &&
      visFilter.value !== 'all' &&
      visFilter.value !== 'shared' &&
      (space.visibility !== visFilter.value || space.shared)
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

const setVis = (value: typeof visFilter.value) => {
  visFilter.value = value
}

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

// 按行业模板一键创建空间，并带上生成的 Schema 资产 ID 直接进入工作台
const applyTemplate = async (template: CompileTemplateInfo) => {
  if (creatingTemplateId.value) return
  creatingTemplateId.value = template.id
  try {
    const res = await createCompileSpaceFromTemplate(template.id)
    MessagePlugin.success(`已按「${template.name}」创建空间并生成初始 Schema 草稿`)
    router.push({ path: `/platform/compile/${res.space.id}`, query: { asset: res.asset.id } })
  } catch (e: any) {
    MessagePlugin.error(e?.message || '模板创建失败')
  } finally {
    creatingTemplateId.value = ''
  }
}

const openCreate = () => {
  createForm.value = { name: '', description: '', visibility: 'workspace' }
  createVisible.value = true
}

const submitCreate = async () => {
  if (!createForm.value.name.trim()) {
    MessagePlugin.warning('请输入空间名称')
    return
  }
  creating.value = true
  try {
    const space = await createCompileSpace({
      name: createForm.value.name.trim(),
      description: createForm.value.description.trim(),
      visibility: createForm.value.visibility,
    })
    spaces.value.unshift({ ...space, source_count: 0, asset_count: 0 })
    createVisible.value = false
    setVis('all')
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

const submitEdit = async () => {
  if (!editingId.value) return
  if (!editForm.value.name.trim()) {
    MessagePlugin.warning('请输入空间名称')
    return
  }
  savingEdit.value = true
  try {
    const updated = await updateCompileSpace(editingId.value, {
      name: editForm.value.name.trim(),
      description: editForm.value.description.trim(),
      visibility: editForm.value.visibility,
    })
    spaces.value = spaces.value.map((s) =>
      s.id === updated.id
        ? {
            ...s,
            ...updated,
            source_count: s.source_count,
            asset_count: s.asset_count,
            shared: s.shared,
          }
        : s,
    )
    editingId.value = ''
    MessagePlugin.success('编译空间已更新')
  } catch (e: any) {
    MessagePlugin.error(e?.message || '更新失败')
  } finally {
    savingEdit.value = false
  }
}

const openDelete = (space: CompileSpace) => {
  deletingSpace.value = space
}

const submitDelete = async () => {
  if (!deletingSpace.value) return
  deleting.value = true
  try {
    await deleteCompileSpace(deletingSpace.value.id)
    spaces.value = spaces.value.filter((s) => s.id !== deletingSpace.value?.id)
    deletingSpace.value = null
    MessagePlugin.success('编译空间已删除')
  } catch (e: any) {
    MessagePlugin.error(e?.message || '删除失败')
  } finally {
    deleting.value = false
  }
}

const closeModals = () => {
  createVisible.value = false
  editingId.value = ''
  deletingSpace.value = null
}

const onKeydown = (e: KeyboardEvent) => {
  if (e.key === 'Escape') closeModals()
}

onMounted(() => {
  load()
  loadTemplates()
  window.addEventListener('keydown', onKeydown)
})
onUnmounted(() => window.removeEventListener('keydown', onKeydown))
</script>

<template>
  <div class="cp-scope">
    <header class="cp-topbar">
      <div class="cp-brand" @click="router.push('/platform/compile')">
        <span class="cp-brand__mark">知</span>
        <span class="cp-brand__word">知识编译</span>
      </div>
      <button class="cp-back" type="button" @click="router.push('/platform/knowledge-bases')">
        <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M19 12H5m6-6-6 6 6 6" /></svg>
        知识库
      </button>
      <span class="cp-topbar__crumb"><b>编译空间</b></span>
      <div class="cp-topbar__right">
        <span class="cp-topbar__meta">文档 → 本体 Schema → 实例审阅 → 发布</span>
      </div>
    </header>

    <main class="scroll-y">
      <div class="page">
        <!-- 开篇简报 -->
        <section class="brief rise">
          <div class="brief__main">
            <div class="eyebrow"><i class="pulse"></i>知识编译 · 编译空间</div>
            <h1><em>{{ stats.total }}</em> 个编译空间，<em>{{ stats.assets }}</em> 份编译资产在管理。</h1>
            <p class="brief__sub">
              按业务域将文档编译为本体 Schema 与结构化实例，经人工审阅后发布与导出。最近更新
              <b>{{ latestSpaceName }}</b>
            </p>
            <div class="chips">
              <span class="chip"><i></i>工作空间可见 {{ stats.workspaceVisible }}</span>
              <span class="chip">私有 {{ stats.privateVisible }}</span>
              <span class="chip">组织共享 {{ stats.sharedVisible }}（只读）</span>
              <span class="chip chip--ghost">行业模板 {{ stats.templates }} 套 · 一键创建空间</span>
            </div>
          </div>
          <div class="stats" role="group" aria-label="按空间属性筛选">
            <button
              class="stat stat--all"
              :class="{ 'is-on': visFilter === 'all' }"
              type="button"
              :aria-pressed="visFilter === 'all'"
              @click="setVis('all')"
            >
              <span class="stat__k"><i style="background: var(--moss)"></i>空间总数</span>
              <span class="stat__v">{{ stats.total }}<small>个</small></span>
            </button>
            <button
              class="stat s-ws"
              :class="{ 'is-on': visFilter === 'workspace' }"
              type="button"
              :aria-pressed="visFilter === 'workspace'"
              @click="setVis('workspace')"
            >
              <span class="stat__k"><i></i>工作空间</span>
              <span class="stat__v">{{ stats.workspace }}<small>个</small></span>
            </button>
            <button
              class="stat s-pri"
              :class="{ 'is-on': visFilter === 'private' }"
              type="button"
              :aria-pressed="visFilter === 'private'"
              @click="setVis('private')"
            >
              <span class="stat__k"><i></i>私有</span>
              <span class="stat__v">{{ stats.private }}<small>个</small></span>
            </button>
            <button
              class="stat s-shared"
              :class="{ 'is-on': visFilter === 'shared' }"
              type="button"
              :aria-pressed="visFilter === 'shared'"
              @click="setVis('shared')"
            >
              <span class="stat__k"><i></i>组织共享</span>
              <span class="stat__v">{{ stats.shared }}<small>个</small></span>
            </button>
            <div class="stat s-asset">
              <span class="stat__k"><i></i>编译资产</span>
              <span class="stat__v">{{ stats.assets }}<small>份</small></span>
            </div>
            <div class="stat s-tpl">
              <span class="stat__k"><i></i>行业模板</span>
              <span class="stat__v">{{ stats.templates }}<small>套</small></span>
            </div>
          </div>
        </section>

        <!-- 编译约定注记 -->
        <section class="policy rise">
          <span class="policy__k">编译口径</span>
          <span>Schema 发布后 <b>自动创建 / 更新实例资产</b>并触发构建</span>
          <i class="policy__sep"></i>
          <span>仅 <b>已通过审阅</b>的实例进入发布快照</span>
          <i class="policy__sep"></i>
          <span>组织共享空间 <b>只读</b>，仅暴露已发布资产</span>
          <i class="policy__sep"></i>
          <span>发布后可导出 ZIP / JSON / YAML / TTL</span>
        </section>

        <!-- 工具条 -->
        <div class="toolbar rise">
          <label class="search">
            <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="11" cy="11" r="7" /><path d="m20 20-3.5-3.5" /></svg>
            <input v-model="keyword" type="search" placeholder="搜索空间名称 / 描述" autocomplete="off" />
          </label>
          <div class="seg" role="group" aria-label="可见性筛选">
            <button type="button" :class="{ 'is-on': visFilter === 'all' }" @click="setVis('all')">全部</button>
            <button type="button" :class="{ 'is-on': visFilter === 'workspace' }" @click="setVis('workspace')">工作空间</button>
            <button type="button" :class="{ 'is-on': visFilter === 'private' }" @click="setVis('private')">私有</button>
            <button type="button" :class="{ 'is-on': visFilter === 'shared' }" @click="setVis('shared')">组织共享</button>
          </div>
          <span class="toolbar__spacer"></span>
          <span class="shown"><b>{{ filteredSpaces.length }}</b> 个空间</span>
          <button class="btn btn--pri" type="button" @click="openCreate">
            <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round"><path d="M12 5v14M5 12h14" /></svg>
            新建空间
          </button>
        </div>

        <!-- 空间卡片 -->
        <section v-if="filteredSpaces.length > 0" class="grid rise">
          <article v-for="space in filteredSpaces" :key="space.id" class="scard">
            <div class="scard__top">
              <h3 class="scard__name" @click="enter(space)">{{ space.name }}</h3>
              <span v-if="space.shared" class="pill pill--blue"><i></i>组织共享 · {{ space.organization_name || '只读' }}</span>
              <span v-else-if="space.visibility === 'private'" class="pill pill--amber"><i></i>私有</span>
              <span v-else class="pill pill--run"><i></i>工作空间</span>
            </div>
            <p class="scard__desc">{{ space.description || '暂无描述' }}</p>
            <div class="scard__meta">
              <span>引用知识 <span class="ref" :class="{ 'is-zero': !space.source_count }">{{ space.source_count ?? 0 }}</span></span>
              <i></i>
              <span>资产 <span class="ref" :class="{ 'is-zero': !space.asset_count }">{{ space.asset_count ?? 0 }}</span></span>
              <i></i>
              <span>更新于 {{ formatDateTime(space.updated_at) }}</span>
            </div>
            <div class="scard__acts">
              <button class="btn btn--moss" type="button" @click="enter(space)">进入</button>
              <template v-if="!space.shared">
                <button class="btn" type="button" @click="openEdit(space)">编辑</button>
                <button class="btn btn--danger" type="button" @click="openDelete(space)">删除</button>
              </template>
              <span v-else class="pill pill--mute" style="margin-left: auto"><i></i>只读</span>
            </div>
          </article>
        </section>
        <section v-else class="empty rise">
          <b>{{ loading ? '加载中…' : '没有符合筛选条件的编译空间' }}</b>
          <template v-if="!loading">调整关键字或可见性筛选，或直接新建一个业务域空间。</template>
        </section>

        <!-- 行业模板 -->
        <section v-if="templates.length > 0" class="tpl-section rise">
          <div class="sec-head">
            <div>
              <h2><em>TEMPLATES</em>行业模板 · 一键创建空间</h2>
              <p>选择模板将自动创建编译空间，并生成可继续编辑的初始 Schema 草稿。</p>
            </div>
            <span class="shown"><b>{{ templates.length }}</b> 套模板</span>
          </div>
          <div class="tpl-grid">
            <article v-for="tpl in templates" :key="tpl.id" class="tcard">
              <div class="tcard__top">
                <h3 class="tcard__name">{{ tpl.name }}</h3>
                <span class="pill pill--mute"><i></i>{{ tpl.schema?.objects?.length || 0 }} 对象 / {{ tpl.schema?.relations?.length || 0 }} 关系</span>
              </div>
              <p class="tcard__desc">{{ tpl.description }}</p>
              <div class="tcard__kv">
                <span><b>适用场景</b> · {{ tpl.scenario }}</span>
                <span><b>推荐目标</b> · {{ tpl.goal }}</span>
              </div>
              <div class="tcard__acts">
                <button
                  class="btn btn--pri"
                  type="button"
                  :disabled="creatingTemplateId === tpl.id"
                  @click="applyTemplate(tpl)"
                >
                  {{ creatingTemplateId === tpl.id ? '创建中…' : '用此模板创建空间' }}
                </button>
              </div>
            </article>
          </div>
        </section>
      </div>
    </main>

    <!-- 新建空间弹窗 -->
    <div class="modal-mask" :class="{ 'is-on': createVisible }" @click.self="createVisible = false">
      <div class="modal" role="dialog" aria-modal="true" aria-label="新建编译空间">
        <div class="modal__head">
          <div>
            <h3>新建编译空间</h3>
            <p>按业务域组织引用知识与编译资产，创建后可继续添加引用知识。</p>
          </div>
          <button class="modal__close" type="button" aria-label="关闭" @click="createVisible = false">✕</button>
        </div>
        <div class="modal__field">
          <label>空间名称 · 必填</label>
          <input v-model="createForm.name" class="field" maxlength="80" placeholder="如：安防硬件知识编译" @keyup.enter="submitCreate" />
        </div>
        <div class="modal__field">
          <label>可见性</label>
          <select v-model="createForm.visibility" class="field">
            <option value="workspace">工作空间可见</option>
            <option value="private">私有（仅创建者）</option>
          </select>
        </div>
        <div class="modal__field">
          <label>描述 · 可选</label>
          <input v-model="createForm.description" class="field" maxlength="200" placeholder="这个空间要编译哪类知识？" @keyup.enter="submitCreate" />
        </div>
        <div class="modal__foot">
          <button class="btn" type="button" @click="createVisible = false">取消</button>
          <button class="btn btn--pri" type="button" :disabled="creating" @click="submitCreate">
            {{ creating ? '创建中…' : '创建空间' }}
          </button>
        </div>
      </div>
    </div>

    <!-- 编辑编译空间弹窗 -->
    <div class="modal-mask" :class="{ 'is-on': Boolean(editingId) }" @click.self="editingId = ''">
      <div class="modal" role="dialog" aria-modal="true" aria-label="编辑编译空间">
        <div class="modal__head">
          <div>
            <h3>编辑编译空间</h3>
            <p>修改空间名称、可见性与描述；组织共享空间为只读，不可编辑。</p>
          </div>
          <button class="modal__close" type="button" aria-label="关闭" @click="editingId = ''">✕</button>
        </div>
        <div class="modal__field">
          <label>空间名称 · 必填</label>
          <input v-model="editForm.name" class="field" maxlength="80" placeholder="如：安防硬件知识编译" @keyup.enter="submitEdit" />
        </div>
        <div class="modal__field">
          <label>可见性</label>
          <select v-model="editForm.visibility" class="field">
            <option value="workspace">工作空间可见</option>
            <option value="private">私有（仅创建者）</option>
          </select>
        </div>
        <div class="modal__field">
          <label>描述 · 可选</label>
          <input v-model="editForm.description" class="field" maxlength="200" placeholder="这个空间要编译哪类知识？" @keyup.enter="submitEdit" />
        </div>
        <div class="modal__foot">
          <button class="btn" type="button" @click="editingId = ''">取消</button>
          <button class="btn btn--pri" type="button" :disabled="savingEdit" @click="submitEdit">
            {{ savingEdit ? '保存中…' : '保存修改' }}
          </button>
        </div>
      </div>
    </div>

    <!-- 删除编译空间确认弹窗 -->
    <div class="modal-mask" :class="{ 'is-on': Boolean(deletingSpace) }" @click.self="deletingSpace = null">
      <div class="modal modal--danger" role="dialog" aria-modal="true" aria-label="删除编译空间">
        <div class="modal__head">
          <div>
            <h3>删除编译空间</h3>
            <p>删除后不可恢复，请确认影响范围。</p>
          </div>
          <button class="modal__close" type="button" aria-label="关闭" @click="deletingSpace = null">✕</button>
        </div>
        <div class="modal__warn">
          将删除编译空间「<b>{{ deletingSpace?.name }}</b>」及其引用知识、编译资产与实例；已共享到组织的共享配置将一并移除，接收方立即不可见。
        </div>
        <div class="modal__foot">
          <button class="btn" type="button" @click="deletingSpace = null">取消</button>
          <button class="btn--danger-solid" type="button" :disabled="deleting" @click="submitDelete">
            {{ deleting ? '删除中…' : '确认删除' }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
