<template>
  <!-- 列表页：最近 / 数据库 / 收藏 / 回收站 / 文件夹 共用一个组件，靠 scope 区分 -->
  <section class="wb-page" :class="{ 'wb-paper': isPaperScope, 'is-paper': isPaperScope }">
    <!-- 事项是全局单例：不渲染列表，进入后直接打开唯一事项 -->
    <div v-if="scope === 'database'" class="wb-loading">
      <t-loading :loading="true" size="small" />
    </div>

    <template v-else>
    <!-- ============ 纸感列表：最近 / 收藏 / 回收站（对照 docs/design/workbench-*-redesign-v1.html） ============ -->
    <template v-if="isPaperScope">
      <!-- 开篇简报：左边一句话交代语境，右边四格统计 -->
      <section class="brief">
        <div>
          <div class="eyebrow">
            <span class="pulse" />
            <span>{{ paperEyebrow }}</span>
            <span class="eyebrow-date">{{ todayLabel }}</span>
          </div>
          <h1>{{ title }} · <em>{{ store.items.length }}</em> {{ $t('workbench.paper.unit') }}</h1>
          <p class="brief-sub">{{ paperHint }}</p>
          <div class="chips">
            <span v-for="chip in kindChips" :key="chip.key" class="chip">
              <i />{{ chip.label }} {{ chip.count }}
            </span>
            <span class="chip chip--ghost">{{ $t('workbench.paper.groupedHint') }}</span>
          </div>
        </div>
        <div class="stats">
          <div class="stat stat--all is-on">
            <span class="stat-k s-today"><i />{{ $t('workbench.paper.todayUpdated') }}</span>
            <span class="stat-v">{{ statCounts.today }}<small>{{ $t('workbench.paper.unit') }}</small></span>
          </div>
          <div class="stat">
            <span class="stat-k s-week"><i />{{ $t('workbench.paper.weekAdded') }}</span>
            <span class="stat-v">{{ statCounts.week }}<small>{{ $t('workbench.paper.unit') }}</small></span>
          </div>
          <div class="stat">
            <span class="stat-k s-pending"><i />{{ $t('workbench.paper.pendingArchive') }}</span>
            <span class="stat-v">{{ statCounts.pending }}<small>{{ $t('workbench.paper.unit') }}</small></span>
          </div>
          <div class="stat">
            <span class="stat-k s-star"><i />{{ $t('workbench.paper.favorites') }}</span>
            <span class="stat-v">{{ statCounts.favorite }}<small>{{ $t('workbench.paper.unit') }}</small></span>
          </div>
        </div>
      </section>

      <div class="paper-toolbar">
        <t-input
          v-model="keyword"
          class="list-search"
          :placeholder="$t('workbench.list.searchPlaceholder')"
          clearable
          @change="reload"
        >
          <template #prefix-icon><t-icon name="search" /></template>
        </t-input>
        <t-select
          v-if="tags.length > 0 && scope !== 'trash'"
          v-model="tagId"
          class="list-tag-filter"
          clearable
          :placeholder="$t('workbench.tags.filterPlaceholder')"
          :options="tagOptions"
          @change="reload"
        />
        <t-select
          v-model="sort"
          class="list-sort"
          :aria-label="$t('workbench.list.sortLabel')"
          :options="sortOptions"
          @change="reload"
        />
        <span class="tool-sep" />
        <!-- 导入资料保留在最近页：纸感工具条把原来的头部按钮收了进来 -->
        <t-button v-if="scope === 'recent'" variant="text" size="small" @click="importOpen = true">
          {{ $t('workbench.import.entry') }}
        </t-button>
        <t-button
          v-if="scope === 'trash' && store.items.length > 0"
          variant="text"
          size="small"
          :loading="emptying"
          @click="confirmEmptyTrash"
        >
          {{ $t('workbench.list.emptyTrashAction') }}
        </t-button>
        <t-button
          v-else-if="store.items.length > 0"
          variant="text"
          size="small"
          @click="toggleSelectMode"
        >
          {{ selectMode ? $t('workbench.batchArchive.exitSelect') : $t('workbench.batchArchive.selectMode') }}
        </t-button>
        <span class="spacer" />
        <span class="meta">{{ $t('workbench.list.total', { count: store.items.length }) }}</span>
        <div class="seg" role="group" :aria-label="$t('workbench.list.cards')">
          <button
            type="button"
            :class="{ 'is-on': viewMode === 'cards' }"
            :aria-label="$t('workbench.list.cards')"
            @click="viewMode = 'cards'"
          >
            <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7">
              <rect x="3" y="3" width="7" height="7" /><rect x="14" y="3" width="7" height="7" />
              <rect x="3" y="14" width="7" height="7" /><rect x="14" y="14" width="7" height="7" />
            </svg>
          </button>
          <button
            type="button"
            :class="{ 'is-on': viewMode === 'list' }"
            :aria-label="$t('workbench.list.list')"
            @click="viewMode = 'list'"
          >
            <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7">
              <path d="M4 6h16M4 12h16M4 18h16" />
            </svg>
          </button>
        </div>
      </div>

      <BatchArchiveBar
        v-if="selectMode"
        class="batch-bar-host"
        :selected-count="selectedIds.size"
        :actionable-count="actionableSelection.length"
        :skipped-count="selectedIds.size - actionableSelection.length"
        :trashable-count="selectedIds.size"
        @select-all-actionable="selectAllActionable"
        @archive="openBatchDialog"
        @trash="confirmBatchTrash"
        @cancel="toggleSelectMode"
      />

      <div v-if="store.loading" class="wb-loading">
        <t-loading :loading="true" size="small" />
      </div>

      <div v-else-if="store.items.length === 0" class="paper-empty">
        <div class="empty-title">{{ emptyTitle }}</div>
        <div class="empty-sub">{{ emptyHint }}</div>
        <t-button v-if="keyword" size="small" variant="outline" @click="clearSearch">
          {{ $t('workbench.list.clearSearch') }}
        </t-button>
      </div>

      <div v-else class="columns">
        <div>
          <section v-for="group in groupedItems" :key="group.day" class="group">
            <div v-if="group.label" class="paper-group-head">
              <b>{{ group.label }}</b>
              <span v-if="groupDateText(group.day)">{{ groupDateText(group.day) }}</span>
              <span class="n">{{ $t('workbench.paper.countItems', { count: group.items.length }) }}</span>
            </div>

            <div v-if="viewMode === 'cards'" class="paper-cards">
              <div
                v-for="item in group.items"
                :key="item.id"
                class="card-cell"
                :class="{ 'is-selecting': selectMode, 'is-checked': selectedIds.has(item.id) }"
              >
                <label v-if="selectMode" class="card-check">
                  <input
                    type="checkbox"
                    :checked="selectedIds.has(item.id)"
                    :aria-label="item.title"
                    @change="toggleCandidate(item)"
                  />
                </label>
                <WorkbenchItemCard
                  :item="item"
                  :trashed="scope === 'trash'"
                  @open="selectMode ? toggleCandidate(item) : open(item)"
                  @favorite="toggleFavorite"
                  @menu="onItemMenu"
                />
              </div>
            </div>

            <div v-else class="paper-rows">
              <WorkbenchItemRow
                v-for="item in group.items"
                :key="item.id"
                :item="item"
                :trashed="scope === 'trash'"
                :selectable="selectMode"
                :selected="selectedIds.has(item.id)"
                :busy="archivingIds.has(item.id)"
                @open="selectMode ? toggleCandidate(item) : open(item)"
                @favorite="toggleFavorite"
                @archive="archiveItem"
                @menu="onItemMenu"
              />
            </div>
          </section>
        </div>

        <!-- 侧记：收藏页看分布，其它页看本周动向与最近更新；数据全部来自当前列表 -->
        <aside class="rail">
          <template v-if="scope === 'favorites'">
            <div class="panel">
              <div class="panel-head">
                <span>{{ $t('workbench.paper.byFolder') }}</span>
                <span class="more">{{ favoriteFolders.length }}</span>
              </div>
              <div class="dist">
                <div v-for="row in favoriteFolders" :key="row.id" class="dist-row">
                  <span class="dist-top">{{ row.name }}<span class="n">{{ row.count }}</span></span>
                  <span class="dist-bar"><i :style="{ width: `${row.pct}%` }" /></span>
                </div>
              </div>
            </div>

            <div class="panel">
              <div class="panel-head">
                <span>{{ $t('workbench.paper.byStatus') }}</span>
                <span class="more">{{ store.items.length }}</span>
              </div>
              <div class="dist">
                <div v-for="row in favoriteStatus" :key="row.key" class="dist-row">
                  <span class="dist-top">{{ row.label }}<span class="n">{{ row.count }}</span></span>
                  <span class="dist-bar"><i :style="{ width: `${row.pct}%` }" /></span>
                </div>
              </div>
            </div>

            <div class="panel">
              <div class="panel-head"><span>SCOPE</span></div>
              <p class="rail-note">{{ $t('workbench.paper.favoriteScope') }}</p>
            </div>
          </template>

          <template v-else>
            <div class="panel">
              <div class="panel-head">
                <span>{{ $t('workbench.paper.weekTrend') }}</span>
                <span class="more">{{ $t('workbench.paper.weekRange') }}</span>
              </div>
              <div class="bars">
                <span
                  v-for="bar in weekBars"
                  :key="bar.key"
                  :class="bar.level"
                  :style="{ height: bar.height }"
                  :title="bar.title"
                />
              </div>
              <div class="bars-x">
                <span v-for="bar in weekBars" :key="`${bar.key}-x`">{{ bar.weekday }}</span>
              </div>
            </div>

            <div class="panel">
              <div class="panel-head"><span>{{ $t('workbench.paper.recentUpdated') }}</span></div>
              <div v-for="item in recentMini" :key="item.id" class="mini-row">
                <span class="t">{{ item.title || $t('workbench.item.untitled') }}</span>
                <span class="n">{{ miniTime(item) }}</span>
              </div>
              <div v-if="recentMini.length === 0" class="rail-note">{{ $t('workbench.paper.emptyMini') }}</div>
            </div>

            <p class="rail-note">{{ $t('workbench.paper.railNote') }}</p>
          </template>
        </aside>
      </div>
    </template>

    <!-- ============ 文件夹 / 其它：保留旧版布局 ============ -->
    <template v-else>
    <header class="page-head">
      <div>
        <div class="page-title">{{ title }}</div>
        <div class="page-sub">{{ subtitle }}</div>
      </div>
      <span class="spacer" />
      <!-- 回收站：一键清空（仅在有内容时出现） -->
      <t-button
        v-if="scope === 'trash' && store.items.length > 0"
        theme="danger"
        variant="outline"
        :loading="emptying"
        @click="confirmEmptyTrash"
      >
        <template #icon><t-icon name="delete" /></template>
        {{ $t('workbench.list.emptyTrashAction') }}
      </t-button>
      <!-- 导入资料（P4-1）：列表页只有「加入工作知识库」一条路径；收藏页不提供 -->
      <t-button v-if="scope !== 'trash' && scope !== 'favorites'" variant="outline" @click="importOpen = true">
        <template #icon><t-icon name="upload" /></template>
        {{ $t('workbench.import.entry') }}
      </t-button>
      <!-- 新建（B5）：文档 / 画布 / 数据库 / 文件夹；文件夹视图只允许新建文档 -->
      <CreateMenu
        v-if="scope !== 'trash' && scope !== 'recent' && scope !== 'favorites'"
        class="create-menu-host"
        :folder-id="scope === 'folder' ? folderId ?? null : null"
        :document-only="scope === 'folder'"
        @created="onCreated"
        @create-folder="requestCreateFolder"
      >
        <t-button theme="primary">
          <template #icon><t-icon name="add" /></template>
          {{ $t('workbench.new.label') }}
        </t-button>
      </CreateMenu>
    </header>

    <div class="list-toolbar">
      <t-input
        v-model="keyword"
        class="list-search"
        :placeholder="$t('workbench.list.searchPlaceholder')"
        clearable
        @change="reload"
      >
        <template #prefix-icon><t-icon name="search" /></template>
      </t-input>
      <!-- 按标签筛选（P4-2）：紧跟搜索框，与搜索/排序同高；没标签时不占位置 -->
      <t-select
        v-if="tags.length > 0 && scope !== 'trash'"
        v-model="tagId"
        class="list-tag-filter"
        clearable
        :placeholder="$t('workbench.tags.filterPlaceholder')"
        :options="tagOptions"
        @change="reload"
      />
      <!-- 排序（B5）：切换排序必须重置分页，cursor 与排序键绑定 -->
      <t-select
        v-model="sort"
        class="list-sort"
        :aria-label="$t('workbench.list.sortLabel')"
        :options="sortOptions"
        @change="reload"
      />
      <span class="spacer" />
      <span class="toolbar-meta">{{ $t('workbench.list.total', { count: store.items.length }) }}</span>
      <!-- 批量归档入口只在列表页；编辑器与 Journals 不做多选（§9.8.1） -->
      <t-button
        v-if="scope !== 'trash' && store.items.length > 0"
        variant="text"
        size="small"
        @click="toggleSelectMode"
      >
        {{ selectMode ? $t('workbench.batchArchive.exitSelect') : $t('workbench.batchArchive.selectMode') }}
      </t-button>
      <t-radio-group v-model="viewMode" variant="default-filled" size="small">
        <t-radio-button value="cards">{{ $t('workbench.list.cards') }}</t-radio-button>
        <t-radio-button value="list">{{ $t('workbench.list.list') }}</t-radio-button>
      </t-radio-group>
    </div>

    <BatchArchiveBar
      v-if="selectMode"
      class="batch-bar-host"
      :selected-count="selectedIds.size"
      :actionable-count="actionableSelection.length"
      :skipped-count="selectedIds.size - actionableSelection.length"
      :trashable-count="selectedIds.size"
      @select-all-actionable="selectAllActionable"
      @archive="openBatchDialog"
      @trash="confirmBatchTrash"
      @cancel="toggleSelectMode"
    />

    <div v-if="store.loading" class="wb-loading">
      <t-loading :loading="true" size="small" />
    </div>

    <template v-else-if="store.items.length === 0">
      <div class="wb-empty">
        <div class="empty-title">{{ emptyTitle }}</div>
        <div class="empty-sub">{{ emptyHint }}</div>
        <t-button v-if="keyword" size="small" variant="outline" @click="clearSearch">
          {{ $t('workbench.list.clearSearch') }}
        </t-button>
        <!-- 空态与顶部共用同一套新建菜单（§9.16.2）；收藏页不提供新建入口 -->
        <CreateMenu
          v-else-if="scope !== 'trash' && scope !== 'favorites'"
          :folder-id="scope === 'folder' ? folderId ?? null : null"
          :document-only="scope === 'folder'"
          @created="onCreated"
          @create-folder="requestCreateFolder"
        >
          <t-button size="small" theme="primary">{{ $t('workbench.new.label') }}</t-button>
        </CreateMenu>
      </div>
    </template>

    <div v-else-if="viewMode === 'cards'" class="card-grid">
      <div
        v-for="item in store.items"
        :key="item.id"
        class="card-cell"
        :class="{ 'is-selecting': selectMode, 'is-checked': selectedIds.has(item.id) }"
      >
        <!-- 选择模式下点卡片是勾选而不是打开（§9.8.1） -->
        <label v-if="selectMode" class="card-check">
          <input
            type="checkbox"
            :checked="selectedIds.has(item.id)"
            :aria-label="item.title"
            @change="toggleCandidate(item)"
          />
        </label>
        <WorkbenchItemCard
          :item="item"
          :trashed="scope === 'trash'"
          @open="selectMode ? toggleCandidate(item) : open(item)"
          @favorite="toggleFavorite"
          @menu="onItemMenu"
        />
      </div>
    </div>

    <!-- 列表视图：AFFiNE 风格——按更新时间分组，行内无边框、悬停浅底 -->
    <div v-else class="wb-rows">
      <section v-for="group in groupedItems" :key="group.day" class="rows-group">
        <div v-if="group.label" class="group-head">
          {{ group.label }} · {{ group.items.length }}
        </div>
        <WorkbenchItemRow
          v-for="item in group.items"
          :key="item.id"
          :item="item"
          :trashed="scope === 'trash'"
          :selectable="selectMode"
          :selected="selectedIds.has(item.id)"
          :busy="archivingIds.has(item.id)"
          @open="selectMode ? toggleCandidate(item) : open(item)"
          @favorite="toggleFavorite"
          @archive="archiveItem"
          @menu="onItemMenu"
        />
      </section>
    </div>

    </template>

    <div v-if="store.nextCursor && !store.loading" class="wb-load-more">
      <t-button variant="text" :loading="store.loadingMore" @click="loadMore">
        {{ $t('workbench.list.loadMore') }}
      </t-button>
    </div>

    <BatchArchiveDialog
      v-model="batchDialogOpen"
      :selected="batchSelection"
      :dropped="batchDropped"
      :recognize-items="canRecognize"
      :agent-id="recognizeAgentId"
      @finished="onBatchFinished"
    />

    <!-- 钉到某天：日历选择替代原生 prompt；清空日期确认表示取消钉 -->
    <t-dialog
      v-model:visible="pinDialogOpen"
      :header="$t('workbench.item.pin')"
      width="360px"
      @confirm="confirmPin"
    >
      <div class="pin-body">
        <t-date-picker
          v-model="pinDraft"
          class="pin-date"
          value-type="YYYY-MM-DD"
          format="YYYY-MM-DD"
          clearable
        />
        <p class="pin-hint">{{ $t('workbench.item.pinHint') }}</p>
      </div>
    </t-dialog>

    <!-- 导入资料（P4-1）：列表页不需要 itemId，「作为附件」路径自动隐藏 -->
    <ImportMaterialDialog v-model:visible="importOpen" />

    <!-- 移动到文件夹：从文件夹列表中选择目标，替代原生 prompt 输入名称 -->
    <MoveToFolderDialog
      v-model="moveDialogOpen"
      :item="moveTarget"
      @moved="onMoved"
    />
    </template>
  </section>
</template>

<script setup lang="ts">
/**
 * 工作台列表页。
 *
 * scope 由路由 props 注入；列表数据统一走 store，新建/删除后局部更新，
 * 避免整表重拉造成滚动位置丢失。
 */
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
import WorkbenchItemCard from './components/WorkbenchItemCard.vue'
import WorkbenchItemRow from './components/WorkbenchItemRow.vue'
import BatchArchiveBar from './components/BatchArchiveBar.vue'
import BatchArchiveDialog from './components/BatchArchiveDialog.vue'
import ImportMaterialDialog from './components/ImportMaterialDialog.vue'
import MoveToFolderDialog from './components/MoveToFolderDialog.vue'
import CreateMenu from './components/CreateMenu.vue'
import { listWorkbenchTags } from '@/api/workbench'
import type { WorkbenchItemSort, WorkbenchTag } from '@/types/workbench'
import { useWorkbenchStore } from '@/stores/workbench'
import { canDeleteArchive } from '@/workbench/archive-status'
import { batchOpFor, capBatchSelection, type BatchArchiveCandidate } from '@/workbench/batch-archive'
import { todayISO } from '@/workbench/journals/date-only'
import { groupItemsByDay, formatRelativeTime, todayStart } from '@/workbench/item-display'
import type { WorkbenchItemMenuAction } from '@/workbench/item-menu'
import { deleteArchive, getArchiveState } from '@/api/workbench'
import { runSingleArchive } from '@/workbench/use-batch-archive'
import { useArchiveItemSync } from '@/workbench/use-archive-item-sync'
import { preloadEditorRuntime, preloadWorkbenchItem } from '@/workbench/editor/preload'
import type { WorkbenchItem, WorkbenchScope } from '@/types/workbench'

const props = defineProps<{
  scope: WorkbenchScope
  /** 文件夹视图专用；其他 scope 忽略 */
  folderId?: string
}>()

const router = useRouter()
const { t, locale } = useI18n()
const store = useWorkbenchStore()
const { canRecognize, recognizeAgentId, notifyRecognized } = useArchiveItemSync()

const keyword = ref('')
const viewMode = ref<'cards' | 'list'>('cards')
/** 列表排序（B5）：默认最近更新；切换后由 reload 重置分页 */
const sort = ref<WorkbenchItemSort>('updated')
const sortOptions = computed(() => [
  { label: t('workbench.list.sortRecent'), value: 'updated' },
  { label: t('workbench.list.sortCreated'), value: 'created' },
  { label: t('workbench.list.sortTitle'), value: 'title' },
])
/** 导入资料对话框（P4-1）；列表页只走「加入工作知识库」 */
const importOpen = ref(false)
/** 钉到某天对话框：日历选择当前条目要钉的日期 */
const pinDialogOpen = ref(false)
const pinTarget = ref<WorkbenchItem | null>(null)
const pinDraft = ref('')
/** 移动到文件夹对话框：从文件夹列表中选择目标，替代原生 prompt */
const moveDialogOpen = ref(false)
const moveTarget = ref<WorkbenchItem | null>(null)
/** 一键清空回收站请求中：按钮 loading，避免重复提交 */
const emptying = ref(false)
/** 正在归档的条目 id：行内徽标按钮置灰，避免重复提交 */
const archivingIds = ref(new Set<string>())

/**
 * 列表视图分组：只在「最近更新」排序下按天分组。
 *
 * 创建时间/名称排序时条目不再按 updated_at 连续，分组会碎成很多单条，
 * 因此退化为一个无标题分组，保持行渲染逻辑不变（B5）。
 */
const groupedItems = computed(() => {
  if (sort.value !== 'updated') {
    return [{ day: Number.NaN, items: store.items, label: '' }]
  }
  return groupItemsByDay(store.items).map((group) => ({
    day: group.day,
    items: group.items,
    label: group.day === todayStart() ? t('workbench.list.groupToday') : formatDayLabel(group.day),
  }))
})

/** 日期小标题：跟随界面语言；时间非法时留空，该组不显示标题 */
function formatDayLabel(day: number): string {
  if (!Number.isFinite(day)) return ''
  return new Date(day).toLocaleDateString(locale.value, {
    year: 'numeric',
    month: 'long',
    day: 'numeric',
  })
}

// ---- 纸感布局（最近 / 收藏 / 回收站）----

/** 文件夹与数据库沿用旧版布局，纸感只覆盖这三个 scope。 */
const isPaperScope = computed(() =>
  props.scope === 'recent' || props.scope === 'favorites' || props.scope === 'trash',
)

/** 简报左上角的等宽小标：英文短语，不参与本地化（与设计稿一致）。 */
const PAPER_EYEBROW: Record<string, string> = {
  recent: 'RECENT · LEDGER',
  favorites: 'FAVORITES · SHELF',
  trash: 'TRASH · BIN',
}
const paperEyebrow = computed(() => PAPER_EYEBROW[props.scope] ?? 'RECENT · LEDGER')

const paperHint = computed(() => {
  if (props.scope === 'favorites') return t('workbench.paper.favoritesHint')
  if (props.scope === 'trash') return t('workbench.paper.trashHint')
  return t('workbench.paper.recentHint')
})

const todayLabel = computed(() => {
  const now = new Date()
  const weekday = now.toLocaleDateString(locale.value, { weekday: 'short' })
  const month = String(now.getMonth() + 1).padStart(2, '0')
  const day = String(now.getDate()).padStart(2, '0')
  return `${now.getFullYear()} / ${month} / ${day} · ${weekday}`
})

/** 取「今天往前 offset 天」的零点，统计与柱图共用同一口径。 */
function dayStart(offset: number): Date {
  const date = new Date()
  date.setHours(0, 0, 0, 0)
  date.setDate(date.getDate() - offset)
  return date
}

/**
 * 四格统计。
 *
 * 口径是「当前已加载的条目」：最近页本身就是按更新时间倒序的一屏，
 * 与设计稿「最近七天共更新」的语境一致；不做额外请求，翻页后随 items 一起变。
 */
const statCounts = computed(() => {
  const todayMs = dayStart(0).getTime()
  const weekMs = dayStart(6).getTime()
  const counts = { today: 0, week: 0, pending: 0, favorite: 0 }
  for (const item of store.items) {
    const at = new Date(item.updated_at).getTime()
    if (at >= todayMs) counts.today += 1
    if (at >= weekMs) counts.week += 1
    // 待归档 = 还没归档，或归档已过期（stale）
    if (!item.archive_status || item.archive_status === 'none' || item.archive_status === 'stale') {
      counts.pending += 1
    }
    if (item.is_favorite) counts.favorite += 1
  }
  return counts
})

/** 类型分布：文档 / 画布 / To-do，文档与画布按当前查看模式区分。 */
const kindChips = computed(() => {
  let page = 0
  let canvas = 0
  let table = 0
  for (const item of store.items) {
    if (item.kind === 'database') table += 1
    else if ((item.current_mode ?? 'edgeless') === 'page') page += 1
    else canvas += 1
  }
  return [
    { key: 'page', label: t('workbench.item.document'), count: page },
    { key: 'canvas', label: t('workbench.item.canvas'), count: canvas },
    { key: 'table', label: t('workbench.item.database'), count: table },
  ]
})

/** 分组头的「月 / 日」：今天这组只写「今天」，不重复日期。 */
function groupDateText(day: number): string {
  if (!Number.isFinite(day) || day === todayStart()) return ''
  const date = new Date(day)
  return `${String(date.getMonth() + 1).padStart(2, '0')} / ${String(date.getDate()).padStart(2, '0')}`
}

/** 本周动向：最近七天每天更新的条目数，柱高按峰值归一。 */
const weekBars = computed(() => {
  const days = Array.from({ length: 7 }, (_, index) => dayStart(6 - index))
  const counts = days.map((day) => {
    const from = day.getTime()
    const to = from + 86_400_000
    return store.items.filter((item) => {
      const at = new Date(item.updated_at).getTime()
      return at >= from && at < to
    }).length
  })
  const peak = Math.max(1, ...counts)
  return days.map((day, index) => {
    const count = counts[index]!
    const ratio = count / peak
    return {
      key: String(day.getTime()),
      weekday: day.toLocaleDateString(locale.value, { weekday: 'narrow' }),
      height: `${Math.max(6, Math.round(ratio * 60))}px`,
      level: count === 0 ? '' : ratio >= 0.99 ? 'is-max' : ratio >= 0.5 ? 'is-mid' : '',
      title: `${day.toLocaleDateString(locale.value, { month: 'long', day: 'numeric' })} · ${t(
        'workbench.paper.countItems',
        { count },
      )}`,
    }
  })
})

/** 侧记「最近更新」：取当前列表前三条，不额外请求。 */
const recentMini = computed(() => store.items.slice(0, 3))
const miniTime = (item: WorkbenchItem) => formatRelativeTime(item.updated_at)

/** 收藏页侧记：按文件夹分布，未归入文件夹的单列一档。 */
const favoriteFolders = computed(() => {
  const total = Math.max(1, store.items.length)
  const buckets = new Map<string, { id: string; name: string; count: number }>()
  for (const item of store.items) {
    const id = item.folder_id ?? ''
    const name = item.folder_id
      ? store.folders.find((folder) => folder.id === item.folder_id)?.name ?? t('workbench.paper.unfiled')
      : t('workbench.paper.unfiled')
    const row = buckets.get(id) ?? { id, name, count: 0 }
    row.count += 1
    buckets.set(id, row)
  }
  return [...buckets.values()]
    .sort((a, b) => b.count - a.count)
    .slice(0, 6)
    .map((row) => ({ ...row, pct: Math.round((row.count / total) * 100) }))
})

/** 收藏页侧记：按归档状态分布，其余状态并入「其它」。 */
const favoriteStatus = computed(() => {
  const total = Math.max(1, store.items.length)
  let archived = 0
  let pending = 0
  let other = 0
  for (const item of store.items) {
    const status = item.archive_status ?? 'none'
    if (status === 'active') archived += 1
    else if (status === 'none') pending += 1
    else other += 1
  }
  return [
    { key: 'active', label: t('workbench.archive.status.active'), count: archived },
    { key: 'none', label: t('workbench.paper.pendingArchive'), count: pending },
    { key: 'other', label: t('workbench.paper.otherStatus'), count: other },
  ]
    .filter((row) => row.count > 0)
    .map((row) => ({ ...row, pct: Math.round((row.count / total) * 100) }))
})

/** 「…」菜单只上报动作，卡片与列表行共用这一处派发 */
function onItemMenu(item: WorkbenchItem, action: WorkbenchItemMenuAction) {
  switch (action) {
    case 'open':
      open(item)
      break
    case 'rename':
      void rename(item)
      break
    case 'move':
      void move(item)
      break
    case 'pin':
      void pinToDate(item)
      break
    case 'archive':
      void archiveItem(item)
      break
    case 'deleteArchives':
      deleteArchives(item)
      break
    case 'trash':
      void trash(item)
      break
    case 'restore':
      void restore(item)
      break
    case 'purge':
      purge(item)
      break
  }
}

// ---- 批量归档（§9.8.1） ----
const selectMode = ref(false)
const selectedIds = ref(new Set<string>())
const batchDialogOpen = ref(false)
const batchSelection = ref<BatchArchiveCandidate[]>([])
const batchDropped = ref(0)

/**
 * 选中项里可归档的那些。
 *
 * 不可归档的条目仍允许勾选，但计数里单列「将跳过」，
 * 避免用户以为自己选错了（§9.8.1）。
 */
const actionableSelection = computed(() =>
  store.items.filter((item) => selectedIds.value.has(item.id) && batchOpFor(item.archive_status) !== 'skip'),
)

const title = computed(() => {
  switch (props.scope) {
    case 'database':
      return t('workbench.nav.databases')
    case 'favorites':
      return t('workbench.nav.favorites')
    case 'trash':
      return t('workbench.nav.trash')
    case 'folder':
      return store.folders.find((row) => row.id === props.folderId)?.name
        ?? t('workbench.nav.folders')
    default:
      return t('workbench.nav.recent')
  }
})

const subtitle = computed(() =>
  props.scope === 'trash' ? t('workbench.list.emptyTrashHint') : t('workbench.list.emptyHint'),
)

const emptyTitle = computed(() => {
  if (keyword.value) return t('workbench.list.emptySearchTitle')
  if (props.scope === 'trash') return t('workbench.list.emptyTrashTitle')
  return t('workbench.list.emptyTitle')
})

const emptyHint = computed(() => {
  if (keyword.value) return t('workbench.list.emptySearchHint')
  if (props.scope === 'trash') return t('workbench.list.emptyTrashHint')
  return t('workbench.list.emptyHint')
})

/** 标签筛选（P4-2）：选项来自当前用户的个人标签 */
const tags = ref<WorkbenchTag[]>([])
const tagId = ref('')
const tagOptions = computed(() => tags.value.map((tag) => ({ label: tag.name, value: tag.id })))

async function loadTags() {
  try {
    tags.value = await listWorkbenchTags()
  } catch {
    // 标签加载失败不影响列表本身：当作没有标签即可
    tags.value = []
  }
}

/** 列表排序（B5）：默认最近更新；切换后由 reload 重置分页 */
const query = computed(() => ({
  folderId: props.scope === 'folder' ? props.folderId : undefined,
  q: keyword.value.trim() || undefined,
  tagId: tagId.value || undefined,
  sort: sort.value,
}))

async function reload() {
  try {
    await store.fetchItems(props.scope, query.value)
  } catch {
    MessagePlugin.error(t('workbench.list.loadFailed'))
  }
}

/** 事项是全局单例：进入后直接打开唯一事项，不渲染列表 */
async function openThings() {
  try {
    // 这里只显示一个加载圈等 ensureThingsItem 的往返：趁这段时间先把编辑器模块
    // 下载起来，路由切过去后就不必再等数 MB 的 BlockSuite。
    void preloadEditorRuntime().catch(() => {})
    const item = await store.ensureThingsItem()
    // 条目 id 已知：内容快照也一并预取，事项页挂载时直接复用
    preloadWorkbenchItem(item.id)
    await router.replace({
      name: 'workbenchItem',
      params: { itemId: item.id },
      query: { focus: 'database' },
    })
  } catch {
    MessagePlugin.error(t('workbench.list.loadFailed'))
  }
}

/** 统一入口：事项走单例跳转，其余 scope 走列表加载 */
function load() {
  if (props.scope === 'database') {
    void openThings()
    return
  }
  void reload()
}

function loadMore() {
  void store.loadMore(props.scope, query.value)
}

function clearSearch() {
  keyword.value = ''
  void reload()
}

watch(() => [props.scope, props.folderId], () => {
  // 切换筛选/文件夹时清空选择，防止“看不见的选中项”被一起归档（§9.8.1）。
  resetSelection()
  load()
})

function onItemsChanged() {
  load()
}

onMounted(() => {
  void loadTags()
  load()
  window.addEventListener('workbench:items-changed', onItemsChanged)
  window.addEventListener('keydown', onKeydown)
})

onUnmounted(() => {
  window.removeEventListener('workbench:items-changed', onItemsChanged)
  window.removeEventListener('keydown', onKeydown)
})

// ---- 批量归档操作 ----

function toggleSelectMode() {
  selectMode.value = !selectMode.value
  if (!selectMode.value) resetSelection()
}

function resetSelection() {
  selectedIds.value = new Set()
  selectMode.value = false
  batchSelection.value = []
  batchDropped.value = 0
}

function toggleCandidate(item: WorkbenchItem) {
  const next = new Set(selectedIds.value)
  if (next.has(item.id)) next.delete(item.id)
  else next.add(item.id)
  selectedIds.value = next
}

/** 全选「当前列表里可归档的条目」，不是全选所有（§9.8.1）。 */
function selectAllActionable() {
  const next = new Set(selectedIds.value)
  for (const item of store.items) {
    if (batchOpFor(item.archive_status) !== 'skip') next.add(item.id)
  }
  selectedIds.value = next
}

/** 预检：把选中项转成候选，超过 20 条时记录被丢弃的数量。 */
function openBatchDialog() {
  const candidates: BatchArchiveCandidate[] = store.items
    .filter((item) => selectedIds.value.has(item.id))
    .map((item) => ({
      key: item.id,
      sourceType: 'item' as const,
      sourceId: item.id,
      title: item.title,
      status: item.archive_status ?? 'none',
      baseVersion: item.snapshot_version,
    }))
  const { kept, dropped } = capBatchSelection(candidates, 20)
  batchSelection.value = kept
  batchDropped.value = dropped
  batchDialogOpen.value = true
}

/** 批量结束后只刷新一次列表与 KB 计数（§9.8.1），不逐条刷新。 */
async function onBatchFinished() {
  resetSelection()
  await reload()
  void store.fetchBootstrap()
}

/**
 * 批量移入回收站。
 *
 * 后端只有单条软删除接口，这里逐条串行调用，单条失败不阻塞其余条目；
 * 结束时统一刷新列表与计数，并把成功/失败数量明确告诉用户。
 */
function confirmBatchTrash() {
  const targets = store.items.filter((item) => selectedIds.value.has(item.id))
  if (targets.length === 0) return
  const dialog = DialogPlugin({
    header: t('workbench.batchArchive.trashTitle'),
    body: t('workbench.batchArchive.trashConfirm', { count: targets.length }),
    theme: 'warning',
    confirmBtn: t('workbench.batchArchive.trashSelected'),
    onConfirm: async () => {
      let failed = 0
      for (const item of targets) {
        try {
          await store.trashItem(item.id, {
            deleteArchives: canDeleteArchive(item.archive_status),
          })
        } catch {
          failed += 1
        }
      }
      dialog.hide()
      await onBatchFinished()
      if (failed > 0) {
        MessagePlugin.warning(
          t('workbench.batchArchive.trashPartial', { done: targets.length - failed, failed }),
        )
      } else {
        MessagePlugin.success(t('workbench.batchArchive.trashDone', { count: targets.length }))
      }
    },
  })
}

/** Esc 退出选择模式；Cmd/Ctrl+A 只全选可归档项。 */
function onKeydown(event: KeyboardEvent) {
  if (!selectMode.value) return
  if (event.key === 'Escape') {
    event.preventDefault()
    resetSelection()
    return
  }
  if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'a') {
    // 焦点在输入框里时让浏览器自己全选文本。
    const tag = (event.target as HTMLElement | null)?.tagName
    if (tag === 'INPUT' || tag === 'TEXTAREA') return
    event.preventDefault()
    selectAllActionable()
  }
}

/**
 * 新建完成（CreateMenu 内部已跳转）：只刷新一次列表与计数。
 */
function onCreated() {
  void reload()
  void store.fetchBootstrap()
}

/**
 * 菜单里的「新建文件夹」：交给侧栏文件夹树的行内输入，
 * 列表页不再重复实现一套输入框（§9.5）。
 */
function requestCreateFolder() {
  window.dispatchEvent(new CustomEvent('workbench:create-folder'))
}

function open(item: WorkbenchItem) {
  if (props.scope === 'trash') return
  // 会议条目是一个「录音容器」，正文界面在会议视图里，编辑器没有对应的 UI：
  // 打开编辑页只会得到一篇空文档（用户还会以为自己的会议被清空了）。
  // 所以会议条目一律路由到会议列表，由它按 item 过滤并自动打开唯一的录音。
  if (item.kind === 'meeting') {
    void router.push({ name: 'workbenchMeetings', query: { item: item.id } })
    return
  }
  void router.push({ name: 'workbenchItem', params: { itemId: item.id } })
}

async function toggleFavorite(item: WorkbenchItem) {
  try {
    await store.toggleFavorite(item)
  } catch {
    MessagePlugin.error(t('workbench.item.favoriteFailed'))
  }
}

async function rename(item: WorkbenchItem) {
  const next = window.prompt(t('workbench.item.rename'), item.title)
  if (!next || !next.trim() || next.trim() === item.title) return
  try {
    await store.renameItem(item.id, next.trim())
  } catch {
    MessagePlugin.error(t('workbench.item.renameFailed'))
  }
}

async function move(item: WorkbenchItem) {
  // 「移动到文件夹」改为弹窗选择，替代原生 prompt 输入名称。
  if (store.folders.length === 0) {
    MessagePlugin.info(t('workbench.list.emptyTitle'))
    return
  }
  moveTarget.value = item
  moveDialogOpen.value = true
}

/** 移动完成：条目可能已离开当前文件夹视图，重拉列表保证归属正确。 */
function onMoved() {
  load()
}

/** 钉到某天 / 改期：打开日历对话框；清空日期确认表示取消钉。 */
function pinToDate(item: WorkbenchItem) {
  pinTarget.value = item
  pinDraft.value = item.journal_date ?? todayISO()
  pinDialogOpen.value = true
}

/** 提交钉选日期：空串表示取消钉（服务端三态："" → NULL）。 */
async function confirmPin() {
  const item = pinTarget.value
  if (!item) return
  try {
    await store.pinItemToDate(item.id, pinDraft.value)
    pinDialogOpen.value = false
  } catch {
    MessagePlugin.error(t('workbench.item.renameFailed'))
  }
}

async function trash(item: WorkbenchItem) {
  try {
    await store.trashItem(item.id, { deleteArchives: canDeleteArchive(item.archive_status) })
  } catch {
    MessagePlugin.error(t('workbench.item.deleteFailed'))
  }
}

async function restore(item: WorkbenchItem) {
  try {
    await store.restoreItem(item.id)
    MessagePlugin.success(t('workbench.item.restore'))
    await reload()
  } catch {
    MessagePlugin.error(t('workbench.item.restoreFailed'))
  }
}

function purge(item: WorkbenchItem) {
  const dialog = DialogPlugin({
    header: t('workbench.item.purge'),
    body: t('workbench.item.delete') + ' · ' + item.title,
    theme: 'warning',
    confirmBtn: t('workbench.item.purge'),
    onConfirm: async () => {
      try {
        await store.removeItemPermanently(item.id, {
          deleteArchives: canDeleteArchive(item.archive_status),
        })
        dialog.hide()
      } catch {
        MessagePlugin.error(t('workbench.item.deleteFailed'))
      }
    },
  })
}

/** 一键清空回收站：二次确认后由服务端永久删除全部条目。 */
function confirmEmptyTrash() {
  const dialog = DialogPlugin({
    header: t('workbench.list.emptyTrashAction'),
    body: t('workbench.list.emptyTrashConfirm'),
    theme: 'warning',
    confirmBtn: t('workbench.list.emptyTrashAction'),
    onConfirm: async () => {
      emptying.value = true
      try {
        const purged = await store.emptyTrash()
        MessagePlugin.success(t('workbench.list.emptyTrashDone', { count: purged }))
        dialog.hide()
        void store.fetchBootstrap()
      } catch {
        MessagePlugin.error(t('workbench.list.emptyTrashFailed'))
      } finally {
        emptying.value = false
      }
    },
  })
}

/** 删除归档：先删知识再标映射由后端保证顺序（§7.6）。 */
function deleteArchives(item: WorkbenchItem) {
  const dialog = DialogPlugin({
    header: t('workbench.archive.deleteTitle'),
    body: t('workbench.archive.deleteBody'),
    theme: 'warning',
    confirmBtn: t('workbench.archive.deleteConfirm'),
    onConfirm: async () => {
      try {
        await deleteArchive({
          source_type: 'item',
          source_id: item.id,
          delete_knowledge: true,
        })
        MessagePlugin.success(t('workbench.archive.deleteTitle'))
        dialog.hide()
        await reload()
      } catch {
        MessagePlugin.error(t('workbench.item.deleteFailed'))
      }
    },
  })
}

/**
 * 归档动作：在列表里直接执行，不再跳到详情页。
 *
 * 列表页没有 Y.Doc，正文取服务端已保存的 text_content（编辑器自动保存写下的
 * Markdown 投影），与批量归档共用同一条执行路径；成功后只回写这一行的归档状态，
 * 不整表重拉，避免滚动位置与选择态被打断。
 */
async function archiveItem(item: WorkbenchItem) {
  const status = item.archive_status ?? 'none'
  // 处理中/源已删除没有可执行的动作（与菜单置灰口径一致）
  if (status === 'processing' || status === 'source_deleted') return
  if (archivingIds.value.has(item.id)) return
  archivingIds.value = new Set(archivingIds.value).add(item.id)
  try {
    const result = await runSingleArchive(
      {
        key: item.id,
        sourceType: 'item',
        sourceId: item.id,
        title: item.title,
        status,
        baseVersion: item.snapshot_version,
      },
      {
        recognizeItems: canRecognize.value,
        agentId: recognizeAgentId.value,
      },
    )
    if (result.status === 'skipped') {
      MessagePlugin.warning(t('workbench.batchArchive.reason.up_to_date'))
      return
    }
    if (result.status === 'failed') {
      MessagePlugin.error(
        `${t('workbench.batchArchive.status.failed')} · ${t(`workbench.batchArchive.reason.${result.reason ?? 'network'}`)}`,
      )
      return
    }
    // 首次归档与重新归档都算「归档」；其余是「更新归档」
    const doneKey = status === 'none' || status === 'deleted' ? 'create' : 'update'
    MessagePlugin.success(t(`workbench.archive.action.${doneKey}`))
    // 归档后状态会变成 processing / active，徽标跟着变
    try {
      const state = await getArchiveState('item', item.id)
      store.upsertItem({
        ...item,
        archive_status: state.status,
        archived_version: state.archived_version ?? 0,
      })
    } catch {
      // 状态刷新失败不影响归档结果，下次进入列表会回源
    }
    void store.fetchBootstrap().catch(() => undefined)
    // 识别结果只影响候选池与角标，失败已在识别层静默。
    void notifyRecognized(result.recognized ?? 0)
  } finally {
    const next = new Set(archivingIds.value)
    next.delete(item.id)
    archivingIds.value = next
  }
}
</script>

<style lang="less" scoped>
.wb-page {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  padding: var(--app-space-5) var(--app-space-6) 0;
  overflow: hidden;
}

/**
 * 纸感布局：最近 / 收藏 / 回收站改为整页滚动。
 *
 * 设计稿里简报与工具条随内容一起滚走（不是固定表头），
 * 因此这里放弃 flex 分栏，交回文档流；底边多留一屏份的呼吸位。
 */
.wb-page.is-paper {
  display: block;
  overflow-y: auto;
  background: var(--sop-paper);
  padding: var(--app-space-5) var(--app-space-6) var(--app-space-8);
}

/* 工具条里的 TDesign 控件收到与自绘胶囊同一档圆角 */
.wb-page.is-paper .paper-toolbar :deep(.t-input),
.wb-page.is-paper .paper-toolbar :deep(.t-select__wrap) {
  border-radius: var(--app-radius-md);
}

/* 纸感布局下加载态和大列表同高，避免骨架一闪一闪 */
.wb-page.is-paper .wb-loading {
  min-height: 240px;
}

.page-head {
  display: flex;
  align-items: flex-start;
  gap: var(--app-space-3);
  margin-bottom: var(--app-space-4);
}

.page-title {
  font-size: var(--app-text-3xl);
  font-weight: 600;
  line-height: 1.3;
  color: var(--td-text-color-primary);
}

.page-sub {
  margin-top: 3px;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

.spacer {
  flex: 1;
}

.list-toolbar {
  display: flex;
  align-items: center;
  gap: var(--app-space-3);
  margin-bottom: var(--app-space-4);
}

/**
 * 工具条控件统一高度。
 *
 * 搜索框是默认尺寸（32px），两个下拉原先用 size="small"（24px），
 * 并排时高矮不齐、文字基线也错位；现在下拉都用默认尺寸，
 * 这里再钉一次高度兜住不同主题下的差异。
 */
.list-toolbar :deep(.t-select__wrap),
.list-toolbar :deep(.t-input) {
  height: 32px;
}

.list-search {
  width: 260px;
  flex: none;
}

/* 标签筛选：紧跟搜索框，宽度按「筛选标签」占位文案留余量 */
.list-tag-filter {
  width: 168px;
  flex: none;
}

/* 排序下拉：与搜索框同高，宽度按最长文案留余量，避免中/俄文被截断 */
.list-sort {
  width: 132px;
  flex: none;
}

.toolbar-meta {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
  white-space: nowrap;
}

.card-grid {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding-bottom: var(--app-space-6);
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
  gap: var(--app-space-4);
  align-content: start;
}

/* 列表视图：白底容器 + 圆角，行本身无边框，靠悬停底色分界（对齐 AFFiNE） */
.wb-rows {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: var(--app-space-1) var(--app-space-2) var(--app-space-3);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-container);
}

/* 日期小标题：左缘与行内图标对齐，避免标题比行内容更“缩进” */
.group-head {
  padding: var(--app-space-3) 10px var(--app-space-1);
  font-size: var(--app-text-sm);
  line-height: 18px;
  color: var(--td-text-color-placeholder);
  user-select: none;
}

.card-cell {
  position: relative;
  min-width: 0;
}

/* 选择模式下让卡片接受点击勾选，并给选中项一个明确边框 */
.card-cell.is-checked :deep(.item-card) {
  border-color: var(--td-brand-color);
  box-shadow: 0 0 0 1px var(--td-brand-color);
}

.card-check {
  position: absolute;
  top: var(--app-space-2);
  left: var(--app-space-2);
  z-index: 2;
  display: grid;
  place-items: center;
  width: 20px;
  height: 20px;
  border-radius: var(--app-radius-xs);
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-stroke);

  input {
    width: 14px;
    height: 14px;
    accent-color: var(--td-brand-color);
  }
}

.batch-bar-host {
  margin-bottom: var(--app-space-3);
}

.wb-loading {
  flex: 1;
  display: grid;
  place-items: center;
}

.wb-empty {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-2);
  text-align: center;
}

.empty-title {
  font-size: var(--app-text-xl);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.empty-sub {
  max-width: 420px;
  font-size: var(--app-text-md);
  color: var(--td-text-color-placeholder);
}

.wb-load-more {
  display: grid;
  place-items: center;
  padding: var(--app-space-3) 0 var(--app-space-5);
}

.pin-body {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
}

.pin-date {
  width: 100%;
}

.pin-hint {
  margin: 0;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}
</style>
