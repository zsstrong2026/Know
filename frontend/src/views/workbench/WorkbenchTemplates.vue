<template>
  <!-- 模板管理：列出「我的模板」，支持编辑正文/重命名/删除（§9.16） -->
  <section class="tpl-page wb-paper">
    <!-- 开篇简报：模板口径一句话 + 四格统计（全部 / 人工 / AI / 配额） -->
    <section class="brief">
      <div>
        <div class="eyebrow">
          <span class="pulse" />
          <span>TEMPLATES · {{ t('workbench.templates.paper.eyebrow') }}</span>
          <span class="eyebrow-date">{{ todayText }}</span>
        </div>
        <h1><em>{{ rows.length }}</em> {{ t('workbench.templates.paper.headline') }}</h1>
        <p class="brief-sub">{{ t('workbench.templates.paper.hint') }}</p>
        <div class="chips">
          <span class="chip"><i />copy-on-use</span>
          <span class="chip"><i />{{ t('workbench.templates.paper.chipTypes') }}</span>
          <span class="chip chip--ghost">{{ t('workbench.templates.paper.chipScope') }}</span>
        </div>
      </div>
      <div class="stats">
        <div class="stat stat--all is-on">
          <span class="stat-k"><i />{{ t('workbench.templates.paper.all') }}</span>
          <span class="stat-v">{{ rows.length }}</span>
        </div>
        <div class="stat s-own">
          <span class="stat-k"><i />{{ t('workbench.templates.manage.typeManual') }}</span>
          <span class="stat-v">{{ manualRows.length }}</span>
        </div>
        <div class="stat s-builtin">
          <span class="stat-k"><i />{{ t('workbench.templates.manage.typeAi') }}</span>
          <span class="stat-v">{{ aiCount }}</span>
        </div>
        <div class="stat stat--quota">
          <span class="stat-k"><i />{{ t('workbench.templates.paper.quota') }}</span>
          <span class="stat-v">{{ manualRows.length }}<small>/ {{ TEMPLATE_QUOTA }}</small></span>
        </div>
      </div>
    </section>

    <!-- 工具条：搜索 / 类型 / 排序 / 视图 / 新建 -->
    <div class="paper-toolbar">
      <t-input
        v-model="keyword"
        class="list-search"
        :placeholder="t('workbench.templates.manage.searchPlaceholder')"
        clearable
      >
        <template #prefix-icon><t-icon name="search" /></template>
      </t-input>
      <t-select
        v-model="typeFilter"
        class="list-tag-filter"
        :aria-label="t('workbench.templates.manage.columns.type')"
        :options="typeOptions"
      />
      <t-select
        v-model="sortKey"
        class="list-sort"
        :aria-label="t('workbench.templates.manage.columns.updatedAt')"
        :options="sortOptions"
      />
      <span class="tool-sep" />
      <t-button variant="text" size="small" :loading="loading" @click="load">
        {{ t('workbench.templates.manage.refresh') }}
      </t-button>
      <span class="spacer" />
      <span class="meta">{{ t('workbench.templates.manage.total', { count: sortedRows.length }) }}</span>
      <div class="seg" role="group" :aria-label="t('workbench.list.list')">
        <button
          type="button"
          :class="{ 'is-on': viewMode === 'list' }"
          :aria-label="t('workbench.list.list')"
          @click="viewMode = 'list'"
        >
          <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7">
            <path d="M4 6h16M4 12h16M4 18h16" />
          </svg>
        </button>
        <button
          type="button"
          :class="{ 'is-on': viewMode === 'cards' }"
          :aria-label="t('workbench.list.cards')"
          @click="viewMode = 'cards'"
        >
          <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7">
            <rect x="3" y="3" width="7" height="7" /><rect x="14" y="3" width="7" height="7" />
            <rect x="3" y="14" width="7" height="7" /><rect x="14" y="14" width="7" height="7" />
          </svg>
        </button>
      </div>
      <t-button v-if="aiEnabled" size="small" variant="outline" @click="recordsOpen = true">
        <template #icon><t-icon name="history" /></template>
        {{ t('workbench.templates.ai.recordsTitle') }}
      </t-button>
      <t-button size="small" theme="primary" :disabled="quotaLeft === 0" @click="openCreate">
        <template #icon><t-icon name="add" /></template>
        {{ t('workbench.templates.manage.create') }}
      </t-button>
    </div>

    <div v-if="loading && rows.length === 0" class="wb-loading tpl-loading">
      <t-loading :loading="true" size="small" />
    </div>

    <div v-else-if="loadError" class="paper-empty">
      <div class="empty-title">{{ t('workbench.templates.manage.loadFailed') }}</div>
      <t-button size="small" variant="outline" @click="load">
        {{ t('workbench.templates.retry') }}
      </t-button>
    </div>

    <div v-else-if="rows.length === 0" class="paper-empty">
      <div class="empty-title">{{ t('workbench.templates.mineEmpty') }}</div>
      <div class="empty-sub">{{ t('workbench.templates.mineEmptyHint') }}</div>
      <t-button size="small" theme="primary" :disabled="manualEnabled && quotaLeft === 0" @click="openCreate">
        <template #icon><t-icon name="add" /></template>
        {{ t('workbench.templates.manage.create') }}
      </t-button>
    </div>

    <div v-else-if="sortedRows.length === 0" class="paper-empty">
      <div class="empty-title">{{ t('workbench.templates.noResult') }}</div>
      <t-button size="small" variant="text" @click="keyword = ''">
        {{ t('workbench.templates.clearSearch') }}
      </t-button>
    </div>

    <div v-else class="columns">
      <div>
        <div class="paper-group-head">
          <b>{{ groupLabel }}</b>
          <span class="n">{{ sortedRows.length }}</span>
        </div>

        <!-- 列表视图：名称 + 类型/来源标签 + 描述，右侧大小/更新时间，悬停出操作 -->
        <div v-if="viewMode === 'list'" class="paper-rows tpl-rows">
          <div v-for="row in sortedRows" :key="row.id" class="tpl-row">
            <span class="tpl-row__glyph">
              <t-icon :name="row.type === 'ai' ? 'chat-bubble' : 'file'" size="15px" />
            </span>
            <div class="tpl-row__main">
              <div class="tpl-row__title">
                <span class="t" :title="row.name">{{ row.name }}</span>
                <span class="tag" :class="row.type === 'ai' ? 'is-blue' : 'is-moss'">
                  {{ row.type === 'ai' ? t('workbench.templates.manage.typeAi') : t('workbench.templates.manage.typeManual') }}
                </span>
                <span class="tag">{{ sourceLabel(row) }}</span>
              </div>
              <div class="tpl-row__desc">
                {{ row.description || t('workbench.templates.manage.noDescription') }}
              </div>
            </div>
            <span class="tpl-row__size">{{ sizeText(row) }}</span>
            <span class="tpl-row__upd">{{ formatTime(row.updated_at) }}</span>
            <div class="tpl-row__acts">
              <button v-if="row.type === 'manual'" type="button" class="act" @click="openContent(row)">
                {{ t('workbench.templates.manage.editContent') }}
              </button>
              <button type="button" class="act" @click="openEdit(row)">
                {{ t('workbench.templates.manage.edit') }}
              </button>
              <button type="button" class="act act--danger" @click="confirmDelete(row)">
                {{ t('workbench.templates.manage.delete') }}
              </button>
            </div>
          </div>
        </div>

        <!-- 卡片视图：一张纸的封面骨架，操作压到底部 -->
        <div v-else class="paper-cards tpl-cards">
          <article v-for="row in sortedRows" :key="row.id" class="tpl-card">
            <div class="tpl-card__cover">
              <span class="tpl-card__kind">{{ row.type === 'ai' ? 'AI' : 'DOC' }}</span>
              <span class="tpl-card__paper">
                <span class="ln ln--title" />
                <span class="ln" /><span class="ln" /><span class="ln ln--short" />
              </span>
            </div>
            <div class="tpl-card__body">
              <div class="tpl-card__title" :title="row.name">{{ row.name }}</div>
              <div class="tpl-card__desc">
                {{ row.description || t('workbench.templates.manage.noDescription') }}
              </div>
              <div class="tpl-card__foot">
                <span class="tag" :class="row.type === 'ai' ? 'is-blue' : 'is-moss'">
                  {{ row.type === 'ai' ? t('workbench.templates.manage.typeAi') : t('workbench.templates.manage.typeManual') }}
                </span>
                <span class="tpl-card__time">{{ formatTime(row.updated_at) }}</span>
              </div>
              <div class="tpl-card__acts">
                <button v-if="row.type === 'manual'" type="button" class="act" @click="openContent(row)">
                  {{ t('workbench.templates.manage.editContent') }}
                </button>
                <button type="button" class="act" @click="openEdit(row)">
                  {{ t('workbench.templates.manage.edit') }}
                </button>
                <button type="button" class="act act--danger" @click="confirmDelete(row)">
                  {{ t('workbench.templates.manage.delete') }}
                </button>
              </div>
            </div>
          </article>
        </div>
      </div>

      <!-- 侧记：配额进度 + 边界说明 -->
      <aside class="rail">
        <div class="panel">
          <div class="panel-head">
            <span>{{ t('workbench.templates.paper.quota') }}</span>
            <span class="more">{{ manualRows.length }} / {{ TEMPLATE_QUOTA }}</span>
          </div>
          <div class="quota">
            <div class="quota-nums">
              <span class="quota-v">{{ manualRows.length }}</span>
              <span class="quota-of">/ {{ TEMPLATE_QUOTA }}</span>
            </div>
            <div class="quota-bar"><div class="quota-fill" :style="{ width: `${quotaPct}%` }" /></div>
            <div class="quota-note">{{ t('workbench.templates.paper.quotaNote') }}</div>
          </div>
        </div>

        <div class="panel">
          <div class="panel-head"><span>{{ t('workbench.templates.paper.boundary') }}</span></div>
          <div class="rules">
            <div v-for="(rule, index) in boundaryRules" :key="index" class="rule">
              <i /><span>{{ rule }}</span>
            </div>
          </div>
          <p class="rail-note">{{ t('workbench.templates.paper.railNote') }}</p>
        </div>
      </aside>
    </div>

    <!-- 编辑元数据：只改名称与描述；正文在独立的模板编辑器里改 -->
    <t-dialog
      v-model:visible="editOpen"
      :header="t('workbench.templates.manage.editTitle')"
      :confirm-btn="t('workbench.templates.manage.save')"
      :cancel-btn="t('workbench.templates.manage.cancel')"
      :confirm-loading="saving"
      width="480px"
      @confirm="submitEdit"
      @cancel="editOpen = false"
      @close="editOpen = false"
    >
      <div class="edit-form">
        <label class="edit-field">
          <span class="edit-label">{{ t('workbench.templates.manage.name') }}</span>
          <t-input
            v-model="editName"
            :maxlength="NAME_MAX"
            :placeholder="t('workbench.templates.save.namePlaceholder')"
            size="small"
          />
        </label>
        <label class="edit-field">
          <span class="edit-label">{{ t('workbench.templates.save.description') }}</span>
          <t-textarea
            v-model="editDescription"
            :maxlength="DESC_MAX"
            :autosize="{ minRows: 2, maxRows: 4 }"
            :placeholder="t('workbench.templates.save.descriptionPlaceholder')"
          />
        </label>
      </div>
    </t-dialog>

    <!-- 新建模板：先收名称/描述，再进空白模板编辑器；首次保存才真正落库 -->
    <t-dialog
      v-model:visible="createOpen"
      :header="t('workbench.templates.manage.createTitle')"
      :confirm-btn="t('workbench.templates.manage.createConfirm')"
      :cancel-btn="t('workbench.templates.manage.cancel')"
      width="480px"
      @confirm="submitCreate"
      @cancel="createOpen = false"
      @close="createOpen = false"
    >
      <div class="edit-form">
        <label class="edit-field">
          <span class="edit-label">{{ t('workbench.templates.manage.createType') }}</span>
          <t-radio-group v-model="createType" variant="default-filled" size="small">
            <t-radio-button v-if="manualEnabled" value="manual">{{ t('workbench.templates.manage.typeManual') }}</t-radio-button>
            <t-radio-button v-if="aiEnabled" value="ai">{{ t('workbench.templates.manage.typeAi') }}</t-radio-button>
          </t-radio-group>
        </label>
        <template v-if="createType === 'manual'">
          <label class="edit-field">
            <span class="edit-label">{{ t('workbench.templates.manage.name') }}</span>
            <t-input
              v-model="createName"
              :maxlength="NAME_MAX"
              :placeholder="t('workbench.templates.save.namePlaceholder')"
              size="small"
            />
          </label>
          <label class="edit-field">
            <span class="edit-label">{{ t('workbench.templates.save.description') }}</span>
            <t-textarea
              v-model="createDescription"
              :maxlength="DESC_MAX"
              :autosize="{ minRows: 2, maxRows: 4 }"
              :placeholder="t('workbench.templates.save.descriptionPlaceholder')"
            />
          </label>
          <p class="edit-hint">{{ t('workbench.templates.manage.createHint') }}</p>
        </template>
        <p v-else class="edit-hint">{{ t('workbench.templates.ai.createHint') }}</p>
      </div>
    </t-dialog>

    <!-- 编辑正文：全屏浮层，内部挂一份 BlockSuite，保存即整体覆盖模板快照 -->
    <TemplateContentEditor
      v-if="contentTarget"
      :template-id="contentTarget.id"
      :template-name="contentTarget.name"
      @close="contentTarget = null"
      @saved="onContentSaved"
    />

    <!-- 新建模板正文：同一浮层，mode=create 时从空白页开始 -->
    <TemplateContentEditor
      v-if="createTarget"
      mode="create"
      :template-name="createTarget.name"
      :template-description="createTarget.description"
      @close="createTarget = null"
      @saved="onCreated"
    />

    <!-- AI 模板：新建/编辑复用方案助手的章节编辑器字段 -->
    <AiTemplateDialog
      v-model:visible="aiDialogOpen"
      :template-id="aiEditingId"
      @saved="onAiSaved"
    />

    <!-- AI 生成记录：后台任务回访 -->
    <AiGenerationRecordsDrawer v-model:visible="recordsOpen" />
  </section>
</template>

<script setup lang="ts">
/**
 * 模板管理页。
 *
 * 入口与两类编辑：
 *   - 「新建模板」直接在这里起步：收名称/描述 → 打开空白模板编辑器 → 首次保存才落库；
 *     不需要先建一份文档再去 ⋯ 里另存为模板；
 *   - 「编辑」只改名称/描述，走 PATCH /templates/:id；正文不在这个弹窗里改；
 *   - 「编辑内容」打开全屏模板编辑器，保存时整体覆盖模板快照；
 *     已用该模板创建的文档不受影响（copy-on-use）。
 */
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
import TemplateContentEditor from './components/TemplateContentEditor.vue'
import AiTemplateDialog from './components/AiTemplateDialog.vue'
import AiGenerationRecordsDrawer from './components/AiGenerationRecordsDrawer.vue'
import {
  deleteWorkbenchTemplate,
  listWorkbenchTemplateItems,
  updateWorkbenchTemplate,
} from '@/api/workbench'
import { deleteDocTemplate } from '@/api/doc-assistant'
import { TEMPLATE_QUOTA, templateQuotaLeft } from '@/workbench/templates/apply'
import { formatFileSize } from '@/utils/files'
import { useWorkbenchStore } from '@/stores/workbench'
import type { WorkbenchTemplateItem, WorkbenchTemplateSummary } from '@/types/workbench'

const NAME_MAX = 60
const DESC_MAX = 200

const { t } = useI18n()
const store = useWorkbenchStore()

/** 人工 / AI 各自受对应门禁控制。 */
const aiEnabled = computed(() => store.features.ai)
const manualEnabled = computed(() => store.features.templates)

const rows = ref<WorkbenchTemplateItem[]>([])
const loading = ref(false)
const loadError = ref(false)
const keyword = ref('')
/** 类型筛选：all / manual / ai；取值放宽为 string，方便直接绑到 t-select */
const typeFilter = ref('all')
/** 纸感布局的视图与排序（默认列表 + 更新时间倒序） */
const viewMode = ref<'list' | 'cards'>('list')
const sortKey = ref<'updated' | 'name' | 'size'>('updated')

const recordsOpen = ref(false)
const aiDialogOpen = ref(false)
const aiEditingId = ref('')

const editOpen = ref(false)
const saving = ref(false)
const editingId = ref('')
const editName = ref('')
const editDescription = ref('')
/** 正在编辑正文的模板；非空时渲染全屏模板编辑器（仅人工模板） */
const contentTarget = ref<WorkbenchTemplateItem | null>(null)

const createOpen = ref(false)
const createType = ref<'manual' | 'ai'>('manual')
const createName = ref('')
const createDescription = ref('')
/** 新建模板的「草稿」：名称/描述已确认，但正文还没保存落库 */
const createTarget = ref<{ name: string; description: string } | null>(null)

/** 配额只约束人工模板，AI 模板不占 Y.Doc 配额。 */
const manualRows = computed(() => rows.value.filter((row) => row.type === 'manual'))
const quotaLeft = computed(() => templateQuotaLeft(manualRows.value.length))

const aiCount = computed(() => rows.value.filter((row) => row.type === 'ai').length)
const quotaPct = computed(() =>
  Math.min(100, Math.round((manualRows.value.length / TEMPLATE_QUOTA) * 100)),
)

const todayText = computed(() => {
  const now = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${now.getFullYear()}.${pad(now.getMonth() + 1)}.${pad(now.getDate())}`
})

/** 类型筛选下拉：按能力门禁裁剪，关掉人工模板时连选项都不出现。 */
const typeOptions = computed(() => {
  const options = [{ label: t('workbench.templates.manage.typeAll'), value: 'all' }]
  if (manualEnabled.value) {
    options.push({ label: t('workbench.templates.manage.typeManual'), value: 'manual' })
  }
  if (aiEnabled.value) {
    options.push({ label: t('workbench.templates.manage.typeAi'), value: 'ai' })
  }
  return options
})

const sortOptions = computed(() => [
  { label: t('workbench.templates.paper.sortUpdated'), value: 'updated' },
  { label: t('workbench.templates.paper.sortName'), value: 'name' },
  { label: t('workbench.templates.paper.sortSize'), value: 'size' },
])

/** 列表标题：跟着筛选条件变，与设计稿的分组头同口径。 */
const groupLabel = computed(() => {
  if (typeFilter.value === 'manual') return t('workbench.templates.manage.typeManual')
  if (typeFilter.value === 'ai') return t('workbench.templates.manage.typeAi')
  return t('workbench.templates.paper.all')
})

const boundaryRules = computed(() => [
  t('workbench.templates.paper.boundary1'),
  t('workbench.templates.paper.boundary2'),
  t('workbench.templates.paper.boundary3'),
])

const sourceLabel = (row: WorkbenchTemplateItem) =>
  row.source === 'builtin'
    ? t('workbench.templates.manage.sourceBuiltin')
    : t('workbench.templates.manage.sourceUser')

/** AI 模板不存快照体积，大小列留占位符，避免被误读成 0 字节。 */
const sizeText = (row: WorkbenchTemplateItem) =>
  row.type === 'manual' ? formatFileSize(row.size_bytes ?? 0) || '—' : '—'

/** 搜索按名称与描述，类型筛选按 type 两维过滤（不分页）。 */
const filteredRows = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  return rows.value.filter((row) => {
    // 人工模板关闭时，历史人工模板不展示。
    if (!manualEnabled.value && row.type === 'manual') return false
    if (typeFilter.value !== 'all' && row.type !== typeFilter.value) return false
    if (!q) return true
    return `${row.name} ${row.description ?? ''}`.toLowerCase().includes(q)
  })
})

/** 排序：更新时间倒序为默认；名称按本地化比较；大小只对人工模板有值。 */
const sortedRows = computed(() => {
  const list = [...filteredRows.value]
  if (sortKey.value === 'name') return list.sort((a, b) => a.name.localeCompare(b.name))
  if (sortKey.value === 'size') return list.sort((a, b) => (b.size_bytes ?? 0) - (a.size_bytes ?? 0))
  return list.sort((a, b) => Date.parse(b.updated_at) - Date.parse(a.updated_at))
})

function formatTime(value: string): string {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

async function load() {
  loading.value = true
  loadError.value = false
  try {
    rows.value = await listWorkbenchTemplateItems()
  } catch {
    loadError.value = true
    rows.value = []
  } finally {
    loading.value = false
  }
}

/** 人工模板摘要 → 统一视图项。 */
function toManualItem(summary: WorkbenchTemplateSummary): WorkbenchTemplateItem {
  return { ...summary, type: 'manual', source: 'user' }
}

function openEdit(row: WorkbenchTemplateItem) {
  // AI 模板的字段与方案助手一致，直接进章节编辑器。
  if (row.type === 'ai') {
    aiEditingId.value = row.id
    aiDialogOpen.value = true
    return
  }
  editingId.value = row.id
  editName.value = row.name
  editDescription.value = row.description ?? ''
  editOpen.value = true
}

/** 打开新建弹窗：每次重置输入与类型，不复用上一次的值。 */
function openCreate() {
  createName.value = ''
  createDescription.value = ''
  // 只有一种能力时直接落在可用类型上，避免默认值不可用。
  createType.value = manualEnabled.value ? 'manual' : 'ai'
  createOpen.value = true
}

/** 确认类型：人工进空白模板编辑器（首次保存才落库），AI 进章节编辑器。 */
function submitCreate() {
  if (createType.value === 'ai') {
    aiEditingId.value = ''
    aiDialogOpen.value = true
    createOpen.value = false
    return
  }
  if (quotaLeft.value === 0) return
  const name = createName.value.trim()
  if (!name) {
    MessagePlugin.warning(t('workbench.templates.manage.nameRequired'))
    return
  }
  createTarget.value = { name, description: createDescription.value.trim() }
  createOpen.value = false
}

/** 新建人工模板保存成功：直接把新模板插到列表最前，不必重拉整个列表。 */
function onCreated(created: WorkbenchTemplateSummary) {
  rows.value = [toManualItem(created), ...rows.value]
  createTarget.value = null
}

/** 打开模板正文编辑器；关闭/保存后由子组件回传。 */
function openContent(row: WorkbenchTemplateItem) {
  contentTarget.value = row
}

/** 保存正文成功后只更新列表里的元数据（名称/大小/更新时间），不重拉整个列表。 */
function onContentSaved(updated: WorkbenchTemplateSummary) {
  rows.value = rows.value.map((row) =>
    row.id === updated.id ? { ...row, ...toManualItem(updated) } : row,
  )
}

/** AI 模板保存后重拉列表：AI 与人工合并排序由服务端给出。 */
async function onAiSaved() {
  await load()
}

async function submitEdit() {
  const name = editName.value.trim()
  if (!name) {
    MessagePlugin.warning(t('workbench.templates.manage.nameRequired'))
    return
  }
  saving.value = true
  try {
    const updated = await updateWorkbenchTemplate(editingId.value, {
      name,
      description: editDescription.value.trim(),
    })
    rows.value = rows.value.map((row) =>
      row.id === updated.id ? { ...row, ...toManualItem(updated) } : row,
    )
    editOpen.value = false
    MessagePlugin.success(t('workbench.templates.manage.saved'))
  } catch {
    MessagePlugin.error(t('workbench.templates.manage.saveFailed'))
  } finally {
    saving.value = false
  }
}

/** 删除是硬删：模板不进回收站，已用该模板创建的文档/任务不受影响。 */
function confirmDelete(row: WorkbenchTemplateItem) {
  const dialog = DialogPlugin.confirm({
    header: t('workbench.templates.manage.deleteTitle'),
    body: t('workbench.templates.manage.deleteBody', { name: row.name }),
    theme: 'warning',
    confirmBtn: t('workbench.templates.manage.deleteConfirm'),
    cancelBtn: t('workbench.templates.manage.cancel'),
    onConfirm: async () => {
      try {
        // 两张表各自删除：AI 模板走文档助手接口，人工模板走墨匣接口。
        if (row.type === 'ai') {
          await deleteDocTemplate(row.id)
        } else {
          await deleteWorkbenchTemplate(row.id)
        }
        rows.value = rows.value.filter((item) => item.id !== row.id)
        MessagePlugin.success(t('workbench.templates.manage.deleted'))
        dialog.hide()
      } catch {
        MessagePlugin.error(t('workbench.templates.manage.deleteFailed'))
      }
    },
  })
}

onMounted(() => {
  void load()
})
</script>

<style lang="less" scoped>
/* 纸感布局：整页滚动，简报与工具条随内容滚走（与最近页一致） */
.tpl-page {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: var(--app-space-5) var(--app-space-6) var(--app-space-8);
  background: var(--sop-paper);
}

.spacer {
  flex: 1;
}

.list-search {
  width: 260px;
  flex: none;
}

/* 类型 / 排序下拉：与搜索框同高，宽度按最长文案留余量 */
.list-tag-filter {
  width: 168px;
  flex: none;
}

.list-sort {
  width: 132px;
  flex: none;
}

.tpl-loading {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-2);
  min-height: 240px;
  text-align: center;
}

.empty-title {
  font-size: var(--app-text-lg);
  color: var(--td-text-color-primary);
}

.empty-sub {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

.edit-form {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
}

.edit-field {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-1);
}

.edit-label {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-primary);
}

.edit-hint {
  margin: 0;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}
</style>
