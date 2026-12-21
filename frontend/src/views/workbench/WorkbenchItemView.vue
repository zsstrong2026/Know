<template>
  <!-- 条目编辑页：顶栏（标题 / 保存状态 / 归档）+ BlockSuite 宿主 -->
  <section class="item-page">
    <!--
      事项（kind='database'）不渲染顶栏：它是全局单例，把各文档里抽取的事项
      全量汇总在一处，也可以直接在列表里手动加行。因此「标题 / 重命名 / 归档 /
      版本历史」这套条目级元数据在事项上没有意义，页面直接从视图工具条开始。
      原来「…」菜单里的导入资料 / CSV / AI 生成迁到工具条右侧（dbMenuActions）。
    -->
    <header v-if="showItemHead" class="item-head">
      <t-button variant="text" shape="square" :aria-label="$t('workbench.editor.back')" @click="goBack">
        <t-icon name="chevron-left" size="18px" />
      </t-button>
      <!-- 图标入口：无图标且偏好开启时显示「添加」，已有图标时点击可更换；点击只开面板不写数据（§9.14.2） -->
      <t-popup
        v-if="editorPrefs.showAddIcon || item?.icon"
        v-model="iconPickerOpen"
        trigger="click"
        placement="bottom-left"
      >
        <button
          v-if="editorPrefs.showAddIcon && !item?.icon"
          class="add-icon-btn"
          type="button"
          :aria-label="$t('workbench.editor.addIcon')"
        >
          <t-icon name="image" size="14px" />
        </button>
        <button
          v-else-if="item?.icon"
          class="item-icon"
          type="button"
          :aria-label="$t('workbench.editor.addIcon')"
        >
          {{ item.icon }}
        </button>
        <template #content>
          <div class="icon-picker" @click.stop>
            <p class="icon-picker-title">{{ $t('workbench.editor.addIconHint') }}</p>
            <div class="icon-picker-grid">
              <button
                v-for="emoji in ICON_EMOJI_OPTIONS"
                :key="emoji"
                type="button"
                class="icon-picker-option"
                :class="{ 'is-selected': item?.icon === emoji }"
                @click="saveItemIcon(emoji)"
              >
                {{ emoji }}
              </button>
            </div>
            <button v-if="item?.icon" type="button" class="icon-picker-clear" @click="saveItemIcon('')">
              {{ $t('workbench.editor.iconClear') }}
            </button>
          </div>
        </template>
      </t-popup>
      <input
        class="title-input"
        :value="title"
        :placeholder="$t('workbench.editor.untitled')"
        :aria-label="$t('workbench.item.rename')"
        @change="onTitleChange"
        @blur="onTitleChange"
      />
      <span class="save-state" :class="`is-${saveState}`">{{ saveLabel }}</span>
      <span class="spacer" />
      <!-- 智能关联：发现结果只显示角标，绝不自动改画布（§P3） -->
      <t-button
        v-if="canShowRelations"
        variant="text"
        size="small"
        class="relation-entry"
        @click="relationsOpen = true"
      >
        <t-icon name="link" size="14px" />
        <span>{{ $t('workbench.relation.entry') }}</span>
        <span v-if="relationBadge > 0" class="relation-badge">{{ relationBadge }}</span>
      </t-button>
      <!-- 收集事项：抽取正文待办，预览确认后同步到「事项」库（AI 非必需） -->
      <t-button v-if="!isDatabase && ready && !loadError" variant="text" size="small" @click="openCollect">
        {{ $t('workbench.collect.entry') }}
      </t-button>
      <!-- 一键排版：AI 按语义分段 + 标题层级 / 首行缩进 / 行距；排版前的快照写在文档里，可一键回退 -->
      <t-button
        v-if="!isDatabase && ready && !loadError"
        variant="text"
        size="small"
        :disabled="formatting"
        @click="onFormatDoc"
      >
        {{ formatting ? $t('workbench.editor.formatDoc.running') : $t('workbench.editor.formatDoc.apply') }}
      </t-button>
      <t-button
        v-if="!isDatabase && ready && !loadError && formatActive"
        variant="text"
        size="small"
        :disabled="formatting"
        @click="onRevertFormat"
      >
        {{ $t('workbench.editor.formatDoc.revert') }}
      </t-button>
      <!-- 形态切换：只有画布条目出现，数据库条目的“页面”就是数据视图（§10.14.5） -->
      <ModeSwitch
        v-if="canSwitchMode"
        :mode="session.mode.value"
        :disabled="pickerOpen || !ready"
        @change="onModeChange"
      />
      <!-- 打字机滚动开关：放在编辑页随手可切，不必进入设置页；数据库条目没有正文 -->
      <t-tooltip
        v-if="!isDatabase && !loadError"
        :content="$t('workbench.editor.typewriterHint')"
        placement="bottom"
      >
        <span class="typewriter-toggle">
          <span class="typewriter-toggle-label">{{ $t('workbench.editor.typewriter') }}</span>
          <t-switch
            size="small"
            :value="editorPrefs.typewriterMode"
            @change="(value: string | number | boolean) => updateEditorPrefs({ typewriterMode: Boolean(value) })"
          />
        </span>
      </t-tooltip>
      <!-- 空文档才可套模板；已编辑/已保存后消失，避免覆盖用户内容（§9.16.2） -->
      <t-button v-if="canUseTemplate" variant="text" size="small" @click="openTemplatePicker">
        {{ $t('workbench.templates.useTemplate') }}
      </t-button>
      <t-dropdown :options="moreOptions" trigger="click" placement="bottom-right" @click="onMore">
        <t-button variant="text" shape="square" :aria-label="$t('workbench.item.more')">
          <t-icon name="ellipsis" size="16px" />
        </t-button>
      </t-dropdown>
      <t-button variant="text" size="small" @click="openVersions">
        {{ $t('workbench.version.title') }}
      </t-button>
      <ArchiveBadge
        :status="archiveStatus"
        :archived-version="archivedVersion"
        @action="onArchiveAction"
      />
    </header>

    <!-- CSV 导入的隐藏文件选择器：菜单项只负责触发 click，读文件在 change 回调里完成 -->
    <input
      ref="importInputRef"
      type="file"
      accept=".csv,text/csv"
      style="display: none"
      @change="onImportFileChange"
    />

    <div v-if="loadError" class="item-error">
      <t-icon name="error-circle" size="20px" />
      <span>{{ loadError === 'notFound' ? $t('workbench.editor.notFound') : $t('workbench.editor.loadFailed') }}</span>
      <t-button size="small" variant="outline" @click="goBack">
        {{ $t('workbench.editor.back') }}
      </t-button>
    </div>

    <!-- 文档信息：更新时间 / 字数 / 可见性；数据全部来自已加载内容，不额外请求。
         数据库条目的“页面”就是数据视图（§10.7.2），没有正文，因此不显示这行文档信息。 -->
    <div v-if="!loadError && !isDatabase && editorPrefs.showDocInfo" class="doc-info">
      <span>{{ $t('workbench.editor.docInfo.updated', { time: updatedLabel }) }}</span>
      <span class="doc-dot">·</span>
      <span>{{ $t('workbench.editor.docInfo.words', { count: wordCount }) }}</span>
      <span class="doc-dot">·</span>
      <span class="doc-visibility">
        <t-icon name="lock-on" size="11px" />
        {{ $t('workbench.editor.docInfo.private') }}
      </span>
    </div>

    <!-- 数据库工具条（P3-1）：视图 / 筛选 / 排序 / 搜索 / CSV / 新建行。
         只在数据库条目出现，且所有动作都转调上游 data-view，不复制数据库状态。 -->
    <DatabaseToolbar
      v-if="isDatabase && !loadError && ready && !showTodoBoard"
      :controller="dbController"
      :state="dbState"
      :actions="dbMenuActions"
      :save-label="saveLabel"
      :save-tone="saveState"
      :saved-at-label="savedAtLabel"
      :archive-status="archiveStatus"
      :archived-version="archivedVersion"
      :archive-busy="archiving"
      @action="onToolbarAction"
      @archive="onArchiveAction"
      @new-row="onNewRow"
      :goal-entry-visible="isDatabase && canUseAI && !dbState.readonly"
      :goal-entry-disabled="aiDisabled || !dbState.ready"
      :gantt-open="ganttOpen"
      :pending-candidate-count="workbenchStore.pendingCandidateCount"
      :todo-entry-visible="isDatabase && canUseAI && !dbState.readonly"
      :todo-candidate-count="todoCounts.candidates"
      :todo-update-count="todoCounts.updates"
      @goal-ai="goalAIOpen = true"
      @toggle-gantt="toggleGantt"
      @open-candidates="openCandidateDialog"
      @todo-candidates="runTodoLane('todo-candidates')"
      @todo-updates="runTodoLane('todo-updates')"
      @todo-sync="runTodoLane('todo-sync')"
    />

    <!--
      To-do 页面动作：设计稿把它们放在顶栏右侧。
      工作台顶栏在布局层，因此用 Teleport 挂到 [data-workbench-topbar-acts]。
    -->
    <Teleport v-if="todoActionsVisible" to="[data-workbench-topbar-acts]">
      <div class="todo-acts">
        <t-button
          variant="text"
          size="small"
          class="todo-acts-goal"
          :disabled="!canUseAI || dbState.readonly"
          @click="goalAIOpen = true"
        >
          <t-icon name="star" size="13px" />
          {{ $t('workbench.goalAI.entry') }}
        </t-button>
        <t-button theme="primary" size="small" @click="onNewRow">
          <t-icon name="add" size="13px" />
          {{ $t('workbench.database.toolbar.newRow') }}
        </t-button>
      </div>
    </Teleport>

    <!-- 画布文档卡片详情：点击卡片标题栏打开，只读预览全文 -->
    <NoteDetailDrawer
      v-if="!isDatabase"
      :open="noteDrawerOpen"
      :title="noteDetailTitle"
      :markdown="noteDetailMarkdown"
      :word-count="wordCount"
      :updated-label="updatedLabel"
      @close="noteDrawerOpen = false"
    />

    <div
      v-if="!loadError"
      class="editor-host"
      :class="{
        'is-ready': ready,
        'is-ai-open': aiPanelOpen,
        'is-db-focus': dbFocused || isDatabase,
        'is-typeset': formatActive,
        'is-todo-board': showTodoBoard,
        'is-db-page': isDatabase,
      }"
    >
      <!-- BlockSuite 挂载点：由 editor-session 注入宿主元素 -->
      <div ref="hostRef" class="editor-mount" />
      <!--
        关联卡片文字层：画布上只有空 frame，文字在这里画。
        必须放在 .editor-host 内并被 .editor-mount 覆盖：定位基准与画布视口一致。
      -->
      <RelationCardLayer
        v-if="showRelationLayer"
        :cards="relationState?.cards ?? []"
        :rects="relationRects"
        :view="relationView"
        @open="openRelatedItem"
      />
      <!-- 甘特图覆盖层：从工具条下沿开始铺满编辑区，入口按钮始终可点（文案变「返回视图」） -->
      <GanttView
        v-if="isDatabase && ganttOpen"
        :style="{ top: `${ganttTop}px` }"
        :rows="ganttRows"
        :readonly="dbState.readonly"
        @open="onOpenRowDetail"
        @resize-range="applyGanttRange"
      />
      <!-- To-do 日期分组视图：按设计稿覆盖在上游表格/看板上，行内编辑交给行详情抽屉 -->
      <TodoDateBoard
        v-if="showTodoBoard"
        class="todo-board-layer"
        :style="{ top: `${ganttTop}px` }"
        :rows="todoRows"
        :view="todoView"
        :readonly="dbState.readonly"
        :candidates="todoRailCandidates"
        @toggle="onToggleTodoDone"
        @open="onOpenTodoRow"
        @view="onTodoViewSelect"
        @add-row="onNewRow"
        @move-range="onTodoRange"
        @confirm-candidate="onTodoRailConfirm"
        @dismiss-candidate="onTodoRailDismiss"
      />
      <!-- 事项表格分页：默认每页 20 条；非当前页的行在视图层隐藏 -->
      <div
        v-if="isDatabase && ready && dbState.currentViewMode === 'table' && dbRowTotal > DB_PAGE_SIZE && !ganttOpen && !showTodoBoard"
        class="db-pager"
      >
        <t-pagination
          v-model="dbPage"
          :total="dbRowTotal"
          :page-size="DB_PAGE_SIZE"
          size="small"
          :show-page-size="false"
          @change="onPageChange"
        />
      </div>
      <div v-if="!ready && !pickerOpen" class="editor-loading">{{ $t('workbench.editor.loading') }}</div>
      <!-- 独立数据库视图的返回入口：只改 query，不重新加载文档（§10.7.2）。
           只有画布内数据库块的“全屏”才需要返回画布；数据库条目本身没有画布。 -->
      <button
        v-if="dbFocused && !isDatabase"
        class="db-focus-back"
        type="button"
        @click="leaveDatabaseFocus"
      >
        <t-icon name="chevron-left" size="13px" />
        {{ $t('workbench.database.focus.backToCanvas') }}
      </button>
      <!-- 模板选择器：打开期间不挂载编辑器（§9.16.2 规则 1） -->
      <TemplatePicker
        v-if="pickerOpen"
        @apply="onTemplateApply"
        @blank="onTemplateBlank"
        @cancel="onTemplateCancel"
        @ai-done="onTemplateAiDone"
      />
      <!-- Page AI：工具条/菜单/预览/侧栏；只读与回收站不出现（§9.15.1）。
           数据库条目的“页面”是数据视图，没有正文，不挂文档级 AI（数据库有自己的 AI 入口）。 -->
      <PageAILayer
        v-if="ready && canUseAI && !pickerOpen && !isDatabase"
        ref="aiLayer"
        :adapter="aiAdapter"
        :item-id="itemId"
        :editable="true"
        :agent-id="aiPrefs.defaultAgentId"
        :confirm-insert="aiPrefs.confirmInsert"
        @panel-change="(open: boolean) => (aiPanelOpen = open)"
      />
    </div>

    <div v-if="aiDisabled && ready && !isDatabase" class="ai-off-hint">
      <span>{{ $t('workbench.pageAi.state.disabled') }}</span>
      <t-button size="small" variant="outline" @click="goAISettings">
        {{ $t('workbench.pageAi.state.goSettings') }}
      </t-button>
    </div>

    <VersionHistoryDialog
      ref="versionDialog"
      :item-id="itemId"
      :current-version="baseVersion"
      @restore="restoreVersion"
    />

    <SaveTemplateDialog
      v-model:visible="saveDialogOpen"
      :existing-count="templateCount"
      :default-name="title || $t('workbench.editor.untitled')"
      :saving="savingTemplate"
      @submit="onSaveTemplate"
    />

    <!-- 数据库 AI（P3-5）：生成列/行补丁，预览确认后一次性写入 -->
    <DatabaseAIDialog
      v-if="isDatabase && canUseAI"
      v-model:visible="databaseAIOpen"
      :item-id="itemId"
      :controller="dbController"
      :agent-id="aiPrefs.defaultAgentId"
    />

    <!-- 标签（P4-2）：勾选即生效，标签只对本人可见 -->
    <ItemTagDialog v-model:visible="tagsOpen" :item-id="itemId" />

    <!-- 反向链接（P4-2）：页内提及 -->
    <BacklinksDialog v-model:visible="backlinksOpen" :item-id="itemId" />

    <!-- 画布 AI（P2-6）：自然语言 → 分组/平移补丁，预览确认后一次性写入 -->
    <CanvasAIDialog
      v-if="canUseAI && !isDatabase"
      v-model:visible="canvasAIOpen"
      :item-id="itemId"
      :agent-id="aiPrefs.defaultAgentId"
      :snapshot="readCanvasSnapshotForAI"
      :apply="applyCanvasPlanFromAI"
      @applied="onCanvasAIApplied"
    />

    <!-- 智能关联（P3）：召回结果预览勾选 → 写入锚点 / 引用卡片 / 连线 -->
    <CanvasRelationsDialog
      v-if="!isDatabase"
      v-model:visible="relationsOpen"
      :item-id="itemId"
      :agent-id="aiPrefs.defaultAgentId"
      :applied-item-ids="appliedRelationIds"
      :ignored-item-ids="relationState?.ignoredItemIds ?? []"
      :apply="applyRelationsFromAI"
      @applied="onRelationsApplied"
      @ignored="onRelationsIgnored"
    />

    <!-- 导入资料（P4-1）：加入工作知识库或作为本条目附件。
         数据库条目的“页面”是数据视图，没有正文可插附件，因此只提供加入知识库 -->
    <ImportMaterialDialog
      v-model:visible="importOpen"
      :item-id="isDatabase ? '' : itemId"
      :upload-asset="onUploadAssetForImport"
      @attach="onImportedAttachments"
    />

    <!-- AI 新建目标：困境 → 多轮追问 → 方案预览 → 落库（文档 + 目标 + 子事项） -->
    <GoalAIDialog
      v-if="isDatabase && canUseAI"
      :visible="goalAIOpen"
      :agent-id="aiPrefs.defaultAgentId"
      :applying="goalAIApplying"
      @cancel="goalAIOpen = false"
      @confirm="onGoalAIConfirm"
    />

    <!-- 识别事项：AI 识别（不可用时降级为正文待办规则路径）→ 预览勾选 → 确认后同步到「事项」库 -->
    <CollectDialog
      v-model:visible="collectOpen"
      :candidates="collectCandidates"
      :loading="collectLoading"
      :origin="collectOrigin"
      @confirm="onCollectConfirm"
    />

    <!-- 新建事项弹窗：按设计稿 .sheet-mask；勾选「继续新建下一个」可连续录入 -->
    <TodoCreateModal
      :open="todoCreateOpen"
      :default-due="todoCreateDue"
      :create="onTodoCreate"
      @close="todoCreateOpen = false"
    />

    <!-- 归档候选：识别结果先落后端候选池，这里按来源文档分组做人工确认 -->
    <CollectDialog
      v-model:visible="candidateOpen"
      :candidates="candidateRows"
      :origin="'archive'"
      :loading="candidateApplying"
      grouped
      editable-due
      allow-ignore
      @confirm="onCandidateConfirm"
      @ignore="onCandidateIgnore"
      @ignore-all="onCandidateIgnoreAll"
    />

    <!-- IM 待办候选：先列出具体待办再决定是否入表；取消勾选 / 忽略都不会写库 -->
    <CollectDialog
      v-model:visible="todoCandidatesOpen"
      :title="$t('workbench.database.toolbar.todoCandidatesConfirmTitle')"
      :hint="$t('workbench.database.toolbar.todoCandidatesDialogHint')"
      :candidates="todoCandidateRows"
      :origin="'todo'"
      :loading="todoCandidatesApplying"
      readonly-title
      allow-ignore
      @confirm="onTodoCandidateConfirm"
      @ignore="onTodoCandidateIgnore"
      @ignore-all="onTodoCandidateIgnoreAll"
    />
  </section>
</template>

<script setup lang="ts">
/**
 * 条目编辑页（唯一加载 BlockSuite 的路由）。
 *
 * 关键约束：
 *   - Y.Doc 只由 useEditorSession 读写，store 不持有编辑器实例；
 *   - 保存走 save-queue，冲突时弹三选项，绝不静默覆盖；
 *   - 归档需要 Markdown，本页从投影结果生成并提交。
 */
import { computed, h, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { DialogPlugin, MessagePlugin, NotifyPlugin } from 'tdesign-vue-next'
import ArchiveBadge from './components/ArchiveBadge.vue'
import VersionHistoryDialog from './components/VersionHistoryDialog.vue'
import PageAILayer from './components/PageAILayer.vue'
import TemplatePicker from './components/TemplatePicker.vue'
import SaveTemplateDialog from './components/SaveTemplateDialog.vue'
import ModeSwitch from './components/ModeSwitch.vue'
import DatabaseToolbar from './components/DatabaseToolbar.vue'
import GanttView from './components/GanttView.vue'
import TodoDateBoard from './components/TodoDateBoard.vue'
import TodoCreateModal from './components/TodoCreateModal.vue'
import NoteDetailDrawer from './components/NoteDetailDrawer.vue'
import DatabaseAIDialog from './components/DatabaseAIDialog.vue'
import { installTodoAssistant } from '@/workbench/todo/install'
import CanvasAIDialog from './components/CanvasAIDialog.vue'
import CanvasRelationsDialog from './components/CanvasRelationsDialog.vue'
import RelationCardLayer from './components/RelationCardLayer.vue'
import ItemTagDialog from './components/ItemTagDialog.vue'
import BacklinksDialog from './components/BacklinksDialog.vue'
import ImportMaterialDialog from './components/ImportMaterialDialog.vue'
import CollectDialog from './components/CollectDialog.vue'
import GoalAIDialog from './components/GoalAIDialog.vue'
import {
  consumeArchiveItemCandidates,
  createArchive,
  createWorkbenchTemplate,
  dismissArchiveItemCandidates,
  getArchiveState,
  getWorkbenchItem,
  listArchiveItemCandidates,
  listWorkbenchTemplates,
  refreshArchive,
  reopenArchiveItemCandidates,
  requestItemCandidates,
  requestWorkbenchRelations,
  restoreWorkbenchVersion,
  saveWorkbenchThumbnail,
  updateWorkbenchItem,
  workbenchErrorCode,
  WORKBENCH_ERROR,
} from '@/api/workbench'
import { applyDocFormat, collectAiSegmentTargets, readDocFormatState, revertDocFormat, type DocFormatState } from '@/workbench/editor/doc-format'
import { requestAISegments } from '@/workbench/ai/format-doc-ai'
import { useEditorSession } from '@/workbench/editor/use-editor-session'
import { preloadWorkbenchItem } from '@/workbench/editor/preload'
import { captureWorkbenchThumbnail } from '@/workbench/thumbnail'
import { WB_NOTE_DETAIL_EVENT, noteCardTitle } from '@/workbench/editor/note-events'
import { createPageAIAdapter, type PageAIAdapterOptions } from '@/workbench/ai/editor-adapter'
import { useWorkbenchPrefs } from '@/workbench/use-workbench-prefs'
import { useArchiveItemSync } from '@/workbench/use-archive-item-sync'
import { useWorkbenchStore } from '@/stores/workbench'
import { type ArchiveBadgeAction } from '@/workbench/archive-status'
import { resolveWorkbenchBack } from '@/workbench/back-target'
import { shouldAdoptTemplateTitle, type PreparedTemplateSnapshot } from '@/workbench/templates/apply'
import { saveMarkdownAsWorkbenchDoc } from '@/workbench/insight-export'
import type { TemplateCardItem } from '@/workbench/templates/picker'
import type { ArchiveStatus, WorkbenchItem } from '@/types/workbench'
import type { ItemCandidate, ItemCandidateOrigin } from '@/workbench/ai/item-candidates'
import { buildItemPatch, dedupeCandidates } from '@/workbench/ai/item-candidates'
import { attachRelationLinks, resolveWorkbenchDocId, workbenchDocIdFromHref } from '@/workbench/doc-link'
import { applyGoalPlan } from '@/workbench/ai/goal-apply'
import type { DatabaseToolbarController } from '@/workbench/editor/database-session'
import type { GanttRowInput } from '@/workbench/editor/database-gantt'
import type { TodoRow } from '@/workbench/editor/database-session'
import type { DatabaseToolbarState } from '@/workbench/editor/database-state'
import { EMPTY_DATABASE_STATE } from '@/workbench/editor/database-state'
import { installCalendarEdgeFlip } from '@/workbench/editor/database-calendar'
import { installDatabaseTextLocale } from '@/workbench/editor/database-text-locale'
import { installDatabaseCellDecorator } from '@/workbench/editor/database-cell-decorator'
import { WORKBENCH_DB_COLUMNS } from '@/workbench/editor/database-columns'
import { applyCanvasPlan, readCanvasSnapshot } from '@/workbench/editor/canvas-ai'
import {
  type RelationCardState,
  type RelationRect,
  type RelationsState,
} from '@/workbench/editor/canvas-relations'
import type { CanvasViewState } from '@/workbench/editor/blocksuite'
import type { CanvasPlan } from '@/workbench/ai/canvas-patch'
import type { WorkbenchRelation } from '@/api/workbench'
import type { DocExportFormat } from '@/workbench/export/export-doc'

const route = useRoute()
const router = useRouter()
const { t } = useI18n()

const itemId = computed(() => String(route.params.itemId ?? ''))
const item = shallowRef<WorkbenchItem | null>(null)
const title = ref('')
const loadError = ref<'' | 'notFound' | 'failed'>('')
const archiveStatus = ref<ArchiveStatus>('none')
const archivedVersion = ref(0)
/** 归档请求在飞：自动同步与手动点击共用一把锁，避免同一份正文提交两次。 */
const archiving = ref(false)

const hostRef = ref<HTMLElement | null>(null)
const versionDialog = ref<{ open: () => void; setRestoring: (version: number) => void } | null>(null)

// ---- 数据库工具条（P3-1） ----
// 控制器由动态 import 创建：静态引入会把整个 BlockSuite 模块图拉进条目路由的
// 首屏 chunk，违背「只在真正打开内容时才加载编辑器」的约定。
const dbController = shallowRef<DatabaseToolbarController | null>(null)
const dbState = shallowRef<DatabaseToolbarState>(EMPTY_DATABASE_STATE)

// ---- 甘特图（工作台自绘视图） ----
// 打开时覆盖数据视图区域；行数据从控制器按当前视图顺序取，不复制数据库状态。
const ganttOpen = ref(false)
const ganttRows = ref<GanttRowInput[]>([])

// ---- To-do 日期分组视图（设计稿口径：今天 / 明天 / 本周内 / 以后 / 已完成） ----
// 四种视图都由自绘板渲染，不再切换上游视图，避免样式与体验割裂。
const todoRows = ref<TodoRow[]>([])
/** 当前 To-do 视图：表格 / 看板 / 日历 / 甘特，由顶栏分段控件切换 */
const todoView = ref<'table' | 'board' | 'calendar' | 'gantt'>('table')
const showTodoBoard = computed(() => isDatabase.value && ready.value)

/** 从控制器重取行：勾选或上游筛选变化后都要重算，避免视图停在旧快照。 */
function refreshTodoRows() {
  todoRows.value = dbController.value?.todoRows() ?? []
}

function onToggleTodoDone(row: TodoRow) {
  dbController.value?.setTodoDone(row.rowId, !row.done)
  refreshTodoRows()
}

/** 打开事项详情：走上游可编辑抽屉（center-peek），字段修改与表格共用同一份数据源。 */
function onOpenTodoRow(row: TodoRow) {
  onOpenRowDetail(row.rowId)
}

/** 行详情入口：按行 id 打开上游可编辑抽屉（to-do 卡片、甘特条、表格「查看详情」共用）。 */
function onOpenRowDetail(rowId: string) {
  if (!rowId) return
  dbController.value?.openRow(rowId)
}

/** 顶栏动作可见性：数据库就绪即显示；甘特打开时也保留，方便一键切回 */
const todoActionsVisible = computed(() => isDatabase.value && ready.value)

/** 右栏「待确认」卡片的数据：标题 + 截止日，确认/忽略都走同一个待办助手 */
const todoRailCandidates = ref<{ id: string; title: string; due: string }[]>([])

/** 新建事项弹窗：打开状态与从日历格带过来的默认截止日 */
const todoCreateOpen = ref(false)
const todoCreateDue = ref('')

async function loadTodoRailCandidates() {
  const helper = currentTodoAssistant()
  if (!helper) return
  try {
    await helper.refresh()
  } catch {
    // 队列拉取失败时保持上一次快照，不阻塞页面
  }
  todoRailCandidates.value = helper.pending().candidates.map((candidate) => ({
    id: candidate.id,
    title: candidate.title,
    due: todoCandidateDue(candidate.patch_json),
  }))
}

/** 视图切换：只改自绘板的内部视图，不动上游数据库视图，避免页面跳变 */
function onTodoViewSelect(mode: string) {
  if (mode === 'table' || mode === 'board' || mode === 'calendar' || mode === 'gantt') {
    todoView.value = mode
    // 老甘特覆盖层若还开着，先收起，避免与新甘特视图叠加
    if (ganttOpen.value) ganttOpen.value = false
  }
}

async function onTodoRailConfirm(id: string) {
  const helper = currentTodoAssistant()
  if (!helper) return
  try {
    const outcome = await helper.applyCandidates([id])
    if (outcome.applied > 0) {
      MessagePlugin.success(t('workbench.candidates.appliedContent', { count: outcome.applied }))
    }
    refreshTodoRows()
    await Promise.all([loadTodoRailCandidates(), refreshTodoCounts()])
  } catch {
    MessagePlugin.error(t('workbench.candidates.applyFailed'))
  }
}

async function onTodoRailDismiss(id: string) {
  const helper = currentTodoAssistant()
  if (!helper) return
  try {
    await helper.dismissCandidate(id)
    await Promise.all([loadTodoRailCandidates(), refreshTodoCounts()])
  } catch {
    MessagePlugin.error(t('workbench.candidates.dismissFailed'))
  }
}
/**
 * 甘特图覆盖层的顶边（px）。
 *
 * 数据库工具条被 Teleport 进上游视图头部，必须保持可见（入口按钮就是「返回视图」），
 * 因此覆盖层从工具条下沿开始；高度随筛选 chip 换行变化，用实测值而不是常量。
 */
const ganttTop = ref(0)
/** 工具条在宿主内的下边界；量不到时退回 0（铺满整个编辑区）。 */
function measureGanttTop() {
  const host = hostRef.value
  if (!host) return
  const bar = host.querySelector<HTMLElement>('.db-toolbar')
  if (!bar) return
  const hostRect = host.getBoundingClientRect()
  const barRect = bar.getBoundingClientRect()
  ganttTop.value = Math.max(0, Math.round(barRect.bottom - hostRect.top))
}

/** 打开/关闭甘特图：打开前先量工具条下沿，再按当前视图（含筛选/排序）取行数据。 */
function toggleGantt() {
  if (ganttOpen.value) {
    ganttOpen.value = false
    return
  }
  measureGanttTop()
  refreshGanttRows()
  ganttOpen.value = true
  // 入口按钮文案从「甘特图」变成「返回视图」，工具条可能换行改变高度：挂载后再量一次。
  requestAnimationFrame(measureGanttTop)
}

function refreshGanttRows() {
  ganttRows.value = dbController.value?.ganttRows() ?? []
}

/** 甘特拖拽松手：写回数据库后立刻刷新行数据，避免依赖下次视图信号。 */
function applyGanttRange(payload: { rowId: string; startIso: string; dueIso: string }) {
  const controller = dbController.value
  if (!controller) return
  const ok = controller.updateRowRange(payload.rowId, {
    startIso: payload.startIso,
    dueIso: payload.dueIso,
  })
  if (!ok) return
  refreshGanttRows()
}

// 行数据随视图（筛选 / 排序 / 编辑）变化：只在甘特图打开时同步，避免无谓计算。
// 工具条高度也会因筛选 chip 换行而变，一并重新量顶边。
watch(dbState, () => {
  if (!ganttOpen.value) return
  refreshGanttRows()
  measureGanttTop()
})

// 数据库就绪后拉一次待办角标；只读/失败不打扰用户（按 0 显示）。
watch(
  () => dbState.value.ready,
  (isReady) => {
    if (isReady) {
      void refreshTodoCounts()
      void loadTodoRailCandidates()
    }
  },
)

// 行数变化（新建、候选入库、删除）时同步自绘视图，避免停在旧快照
watch(
  () => dbState.value.rowCount,
  () => refreshTodoRows(),
)

// 切到表格 / 看板 / 日历就退出甘特：否则视图 Tab 点了没反应（被覆盖层挡住）。
watch(
  () => dbState.value.currentViewMode,
  () => {
    if (ganttOpen.value) ganttOpen.value = false
  },
)

// 切换条目时收起甘特图：覆盖层属于上一个条目的视图，不能带到新条目上。
watch(itemId, () => {
  ganttOpen.value = false
  ganttRows.value = []
})

// ---- 事项表格分页 ----
// Blocksuite 表格没有分页能力，这里只在视图层切页：按视图行顺序（已排序/筛选）
// 给非当前页的行加 `wb-page-hidden`，不改数据、不改上游视图配置。
const DB_PAGE_SIZE = 20
const dbPage = ref(1)
const dbRowTotal = ref(0)

function applyRowPagination() {
  const host = hostRef.value
  const controller = dbController.value
  if (!host || !controller) return
  const rows = Array.from(host.querySelectorAll('.affine-database-block-row'))
  if (!rows.length) return
  // 看板 / 日历不分页：把可能残留的隐藏标记清掉。
  if (dbState.value.currentViewMode !== 'table') {
    rows.forEach((row) => row.classList.remove('wb-page-hidden'))
    return
  }
  const ids = controller.viewRowIds()
  dbRowTotal.value = ids.length
  const pageCount = Math.max(1, Math.ceil(ids.length / DB_PAGE_SIZE))
  if (dbPage.value > pageCount) dbPage.value = pageCount
  const start = (dbPage.value - 1) * DB_PAGE_SIZE
  const visible = new Set(ids.slice(start, start + DB_PAGE_SIZE))
  rows.forEach((row) => {
    const id = row.querySelector('[data-row-id]')?.getAttribute('data-row-id') ?? ''
    row.classList.toggle('wb-page-hidden', !visible.has(id))
  })
}

/** 表格行会随数据 / 筛选 / 排序反复重建，用一帧节流避免每次都全量遍历。 */
let pageApplyScheduled = false
function scheduleApplyRowPagination() {
  if (pageApplyScheduled) return
  pageApplyScheduled = true
  requestAnimationFrame(() => {
    pageApplyScheduled = false
    applyRowPagination()
  })
}

/** 翻页后只保证视图 Tab 栏仍在视口内 —— 直接滚到首行会把顶部 Tab 顶出屏幕。 */
function onPageChange() {
  applyRowPagination()
  hostRef.value
    ?.querySelector('data-view-header-views')
    ?.scrollIntoView({ block: 'nearest' })
}

/**
 * 新建行：打开新建事项弹窗（设计稿口径），由弹窗一次写齐标题 / 备注 / 起止日 / 优先级。
 * 日历格里新建会带上该格日期作为默认截止日。
 */
function onNewRow(dueIso?: string) {
  if (!dbController.value || dbState.value.readonly) return
  todoCreateDue.value = typeof dueIso === 'string' ? dueIso : ''
  todoCreateOpen.value = true
}

/** 弹窗提交：写进同一个 dataSource，返回是否成功（决定弹窗关闭还是继续新建） */
function onTodoCreate(input: {
  title: string
  note?: string
  startIso?: string
  dueIso?: string
  priority?: string
}): boolean {
  const controller = dbController.value
  if (!controller) return false
  const rowId = controller.createTodo(input)
  if (!rowId) return false
  refreshTodoRows()
  return true
}

/** 甘特拖拽松手：把新的起止日期写回数据源，再刷新自绘列表。 */
function onTodoRange(payload: { rowId: string; startIso: string; dueIso: string }) {
  const ok = dbController.value?.updateRowRange(payload.rowId, payload) ?? false
  if (!ok) return
  refreshTodoRows()
}

watch(dbState, () => scheduleApplyRowPagination(), { flush: 'post' })
watch(dbPage, () => applyRowPagination())

// 行节点由 BlockSuite 自己重建，watch 不到：用 MutationObserver 兜住每一次渲染。
let pageObserver: MutationObserver | null = null
watch(
  hostRef,
  (host) => {
    pageObserver?.disconnect()
    pageObserver = null
    if (!host) return
    pageObserver = new MutationObserver(() => scheduleApplyRowPagination())
    pageObserver.observe(host, { childList: true, subtree: true })
    applyRowPagination()
  },
  { immediate: true },
)

/** CSV 导入的隐藏文件输入；菜单触发 click 后由 change 事件消费 */
const importInputRef = ref<HTMLInputElement | null>(null)
/** 画布导出包（P2-4）在飞：菜单项置灰，避免重复打包 */
const exporting = ref(false)
/** 数据库 AI 对话框（P3-5）：只在数据库条目 + AI 开关打开时可用 */
const databaseAIOpen = ref(false)
/** 导入资料对话框（P4-1） */
const importOpen = ref(false)
/** 识别事项：预览弹窗、候选列表与加载态 */
const collectOpen = ref(false)
const collectCandidates = ref<ItemCandidate[]>([])

/**
 * 归档候选确认弹窗：归档时识别结果先落后端候选池，进入事项页后在这里人工确认。
 * 与「识别事项」弹窗共用组件，但来源、分组和忽略能力不同。
 */
const candidateOpen = ref(false)
const candidateRows = ref<ItemCandidate[]>([])
const candidateApplying = ref(false)
/** 本次页面生命周期是否已做过自动弹窗判断，避免 onUpdate 高频重复触发 */
let candidatePromptChecked = false
/** 同一标签页会话只自动弹一次；关掉后靠角标 / 工具条入口再次打开 */
const CANDIDATE_PROMPT_SESSION_KEY = 'workbench:candidates-prompted'
const collectLoading = ref(false)
const collectOrigin = ref<ItemCandidateOrigin>('ai')
/** AI 新建目标：弹窗开关（落库由 applyGoalPlan 统一执行） */
const goalAIOpen = ref(false)
const goalAIApplying = ref(false)
const isDatabase = computed(() => item.value?.kind === 'database')
/** 跨月拖拽的清理函数：挂在编辑器宿主上，销毁时解除。 */
let stopEdgeFlip: (() => void) | null = null
/** 上游英文文案本地化的清理函数（P3-1）。 */
let stopTextLocale: (() => void) | null = null
/** 单元格装饰层（状态色 / 优先级圆点 / 头像 / 逾期 / 空值）的清理函数。 */
let stopCellDecorator: (() => void) | null = null
/** 上游行详情抽屉（center-peek）删除入口的清理函数。 */
let stopPeekDelete: (() => void) | null = null
/** 行详情抽屉「所属目标」只读下拉的清理函数。 */
let stopPeekGoalSelect: (() => void) | null = null
/** 文档内容变更订阅：上游抽屉里改了单元格，自绘 to-do / 甘特要跟着刷新。 */
let stopDbContentWatch: (() => void) | null = null
/** 内容变更按帧合并，避免一次输入触发多次全量取行。 */
let dbContentFrame = 0

/** 代际计数：动态 import 期间若编辑器被重建，用它丢弃过期的一次初始化。 */
let dbGeneration = 0

// ---- 画布文档卡片详情（右侧抽屉） ----
const noteDrawerOpen = ref(false)
/** 打开时快照一次正文投影，避免抽屉开着时内容变化导致预览跳动 */
const noteDetailMarkdown = ref('')
const noteDetailTitle = computed(() => title.value || item.value?.title || '')

/** 画布卡片标题栏点击 → 打开只读详情抽屉（由 blocksuite 的卡片配置派发事件）。 */
function openNoteDetail() {
  if (isDatabase.value) return
  noteDetailMarkdown.value = session.markdown()
  noteDrawerOpen.value = true
}

/** 画布卡片标题栏与条目页标题保持一致（两份数据源，改标题后立即同步）。 */
watch(title, (value) => {
  noteCardTitle.value = value
}, { immediate: true })

// ---- 模板（§9.16） ----
/**
 * 发布门禁状态来自 bootstrap（§9.1）：bootstrap 未返回时模板视为关闭，
 * 避免开关关闭的部署先闪一下入口再消失。
 * 不解构 store：Pinia 解构会 unwrap computed，之后不能再取 .value。
 */
const workbenchStore = useWorkbenchStore()
const { stageAfterArchive, notifyRecognized } = useArchiveItemSync()
const templateEnabled = computed(() => workbenchStore.features.templates)
const aiFeatureEnabled = computed(() => workbenchStore.features.ai)

/** 选择器是否打开；打开期间不挂载编辑器 */
const pickerOpen = ref(false)
/** AI 侧栏是否展开：由 PageAILayer 上报，用于收窄编辑区而不是覆盖它 */
const aiPanelOpen = ref(false)
/** 服务端快照版本；>0 表示文档已有内容，模板入口全部关闭 */
const snapshotVersion = ref(0)
const saveDialogOpen = ref(false)
const savingTemplate = ref(false)
const templateCount = ref(0)

/** 只有空文档才允许套模板；已保存过内容的不显示任何模板入口。数据库条目没有正文，不参与。 */
const canUseTemplate = computed(
  () =>
    // 模板入口同时服务人工模板与 AI 创作：任一能力开启即可用。
    (templateEnabled.value || aiFeatureEnabled.value) &&
    !loadError.value &&
    item.value?.kind === 'canvas' &&
    snapshotVersion.value === 0 &&
    !pickerOpen.value,
)

/** v1 只做 Page 模板：无限画布与数据库条目不提供「另存为模板」（§9.16.3）。 */
const canSaveAsTemplate = computed(
  () =>
    templateEnabled.value &&
    item.value?.kind === 'canvas' &&
    (item.value?.current_mode ?? 'page') === 'page',
)

/**
 * 双形态开关（§10.14.5）：需要同时满足三个条件。
 *
 *   - 条目是画布：数据库条目的“页面”就是数据视图，章节文档不走这个编辑器；
 *   - 发布门禁 dual_mode 打开：关闭时顶栏不出现切换（F6 降级路径）；
 *   - 文档已就绪且没在选模板：避免“在无限画布里选文档模板”的歧义。
 */
const dualModeEnabled = computed(() => workbenchStore.features.dual_mode)
const canSwitchMode = computed(
  () => dualModeEnabled.value && item.value?.kind === 'canvas' && !loadError.value,
)

/**
 * 切换形态：视觉先响应，再防抖写回 current_mode。
 *
 * 写回失败不回滚视觉形态（形态是本地偏好，下次进入按服务端值兜底），
 * 只轻提示“偏好未同步”，避免用户以为编辑器坏了（§10.14.5）。
 */
function onModeChange(next: 'page' | 'edgeless') {
  if (!session.setMode(next)) return
  void updateWorkbenchItem(itemId.value, { current_mode: next })
    .then((updated) => {
      item.value = updated
    })
    .catch(() => {
      MessagePlugin.warning(t('workbench.modeSwitch.syncFailed'))
    })
}

/**
 * 独立数据库视图（§10.7.2）。
 *
 * 只改 `?focus=database`：复用同一个 CanvasHandle 与同一份 Y.Doc，
 * 不做第二份 store、不走第二条保存链路。返回画布也只改 query，不重新加载文档。
 */
const dbFocused = computed(() => route.query.focus === 'database')

/**
 * 顶栏是否渲染。
 *
 * 事项页不渲染顶栏（见模板顶部注释）。`?focus=database` 是进入事项的固定入口，
 * 条目还在加载、拿不到 kind 时先按它把顶栏收起，避免「先闪一行标题再塌掉」。
 * 画布内数据库块的全屏也是这个 query，但它加载完是 kind='canvas'，顶栏会正常出现。
 */
const showItemHead = computed(() => !!item.value && !isDatabase.value)

function leaveDatabaseFocus() {
  const query = { ...route.query }
  delete query.focus
  void router.replace({ query })
}

/**
 * 识别事项：优先走 AI，AI 不可用或失败时降级到正文待办的规则路径。
 *
 * 两条路径都产出 `ItemCandidate`，确认后的写入链路完全一致；
 * AI 只是「理解得更好」，不是完成这件事的前提。
 */
async function openCollect() {
  collectOrigin.value = canUseAI.value ? 'ai' : 'todo'
  collectCandidates.value = []
  collectOpen.value = true
  const markdown = session.markdown()
  if (canUseAI.value && markdown.trim()) {
    collectLoading.value = true
    try {
      const result = await requestItemCandidates({
        item_id: itemId.value,
        markdown,
        agent_id: aiPrefs.value.defaultAgentId || undefined,
        source_title: title.value,
        limit: 30,
      })
      const { kept } = dedupeCandidates(result.items ?? [])
      collectCandidates.value = kept
      collectOrigin.value = 'ai'
      if (!kept.length) MessagePlugin.info(t('workbench.collect.aiNotFound'))
      return
    } catch {
      // AI 失败不阻断：继续走规则路径，用户仍能把正文待办收集进事项。
      MessagePlugin.warning(t('workbench.collect.aiFailed'))
    } finally {
      collectLoading.value = false
    }
  }
  collectOrigin.value = 'todo'
  const { collectTodos: extractTodos } = await import('@/workbench/editor/collect-todos')
  collectCandidates.value = extractTodos(session.editor.value?.store).map((todo) => ({
    title: todo.title,
    done: todo.done,
  }))
}

/**
 * 确认识别结果：先落盘当前文档，再把候选暂存后跳到唯一的「事项」条目应用。
 *
 * 只暂存候选本身：状态与来源文案随建库语言变化，由事项页按真实列配置解析。
 */
async function onCollectConfirm(picked: ItemCandidate[]) {
  if (picked.length === 0) return
  collectOpen.value = false
  try {
    await session.flush()
    const things = await workbenchStore.ensureThingsItem()
    workbenchStore.setPendingCollect({
      itemId: things.id,
      candidates: picked,
      origin: collectOrigin.value,
      sourceTitle: title.value,
    })
    await router.push({
      name: 'workbenchItem',
      params: { itemId: things.id },
      query: { focus: 'database' },
    })
  } catch {
    MessagePlugin.error(t('workbench.collect.failed'))
  }
}

/**
 * 顶栏「…」菜单。
 *
 * 顶栏只在非数据库条目出现，因此这里不再有数据库分支：CSV / AI / 导入资料
 * 对事项来说都在工具条右侧的「⋯」里（见 dbMenuActions）。
 */
const moreOptions = computed(() => [
  // 导入资料（P4-1）：加入工作知识库 / 作为本条目附件两条路径
  { content: t('workbench.import.entry'), value: 'import-material' },
  // 标签（P4-2）：canvas 与事项共用同一个对话框
  { content: t('workbench.tags.title'), value: 'tags' },
  // 反向链接（P4-2）：谁在正文里提到过本条目
  { content: t('workbench.backlinks.title'), value: 'backlinks' },
  // 画布 AI（P2-6）：只在无限画布形态出现——Page 形态没有 surface 可整理
  {
    content: t('workbench.canvasAi.entry'),
    value: 'canvas-ai',
    disabled: !canUseAI.value || session.mode.value !== 'edgeless' || !ready.value,
  },
  // 画布导出包（P2-4）：快照 + 资产 + manifest；导出中置灰并换文案
  {
    content: exporting.value ? t('workbench.export.running') : t('workbench.export.entry'),
    value: 'export-package',
    disabled: exporting.value || !ready.value || Boolean(loadError.value),
  },
  // 文档导出：正文投影出 Markdown / HTML / Word，只带走可读内容（不含画布快照与资产）
  {
    content: t('workbench.export.docEntry'),
    value: 'export-doc',
    disabled: exporting.value || !ready.value || Boolean(loadError.value),
    children: (['markdown', 'html', 'docx'] as const).map((format) => ({
      content: t(`workbench.export.format.${format}`),
      value: `export-doc-${format}`,
    })),
  },
  {
    content: t('workbench.templates.save.entry'),
    value: 'save-template',
    disabled: snapshotVersion.value === 0 || !canSaveAsTemplate.value,
  },
])

/**
 * 事项页没有顶栏，原「…」菜单的三类入口迁到工具条右侧。
 *
 * 只列数据库条目真正用得上的动作：导入资料（进工作知识库）、CSV 双向、
 * 用 AI 生成列/行。归档与版本历史属于条目级元数据，事项不提供（见模板注释）。
 */
const dbMenuActions = computed<Array<{ value: string; label: string; disabled?: boolean }>>(() => [
  { value: 'tags', label: t('workbench.tags.title') },
  { value: 'backlinks', label: t('workbench.backlinks.title') },
  { value: 'import-material', label: t('workbench.import.entry') },
  { value: 'export-csv', label: t('workbench.database.toolbar.exportCsv') },
  { value: 'import-csv', label: t('workbench.database.toolbar.importCsv') },
  {
    value: 'database-ai',
    label: t('workbench.database.ai.entry'),
    disabled: aiDisabled.value || !dbState.value.ready,
  },
])

/** 工具条菜单的动作复用同一个分派函数，避免两处行为漂移。 */
function onToolbarAction(value: string) {
  onMore({ value })
}

/**
 * IM 待办助手：候选分值 + 三条车道。计数只是按钮文案的角标，来源是「点按钮时
 * 才拉取的远程队列」，所以在数据库就绪后静默刷新一次，失败按 0 处理。
 */
const todoCounts = ref<{ candidates: number; updates: number }>({ candidates: 0, updates: 0 })
function currentTodoAssistant() {
  const deps = dbController.value?.todoDeps()
  if (!deps) return null
  return installTodoAssistant({ itemID: itemId.value, ...deps })
}
async function refreshTodoCounts() {
  const helper = currentTodoAssistant()
  if (!helper) return
  const counts = await helper.refresh()
  todoCounts.value = { candidates: counts.candidates, updates: counts.updates }
}
/**
 * 应用变更 / 同步提醒前的确认弹窗。
 *
 * 这两条车道会覆盖库内已有值或对外同步提醒，不能点一下就直接生效；
 * 用 DialogPlugin 保持与项目内其它危险操作一致的交互。
 */
function confirmTodoLane(value: string): Promise<boolean> {
  const isUpdates = value === 'todo-updates'
  const header = isUpdates
    ? t('workbench.database.toolbar.todoUpdatesConfirmTitle')
    : t('workbench.database.toolbar.todoSyncConfirmTitle')
  const body = isUpdates
    ? t('workbench.database.toolbar.todoUpdatesConfirmBody', {
        count: todoCounts.value.updates,
      })
    : t('workbench.database.toolbar.todoSyncConfirmBody')
  const confirmText = isUpdates
    ? t('workbench.database.toolbar.todoUpdatesConfirmAction')
    : t('workbench.database.toolbar.todoSyncConfirmAction')

  return new Promise((resolve) => {
    let settled = false
    const finish = (confirmed: boolean) => {
      if (settled) return
      settled = true
      resolve(confirmed)
    }
    const dialog = DialogPlugin.confirm({
      header,
      body,
      confirmBtn: confirmText,
      cancelBtn: t('workbench.database.toolbar.todoCancel'),
      onConfirm: () => {
        dialog.hide()
        finish(true)
      },
      onCancel: () => {
        dialog.hide()
        finish(false)
      },
      onClose: () => finish(false),
    })
  })
}

async function runTodoLane(value: string) {
  // 候选先列出具体待办：用户在预览里勾选 / 忽略后才知道哪些会入表。
  if (value === 'todo-candidates') {
    await openTodoCandidatesDialog()
    return
  }
  const helper = currentTodoAssistant()
  if (!helper) {
    MessagePlugin.warning(t('workbench.database.toolbar.todoFailed'))
    return
  }
  // 先确认再执行：取消时不能触达任何写库 / 同步接口。
  if (!(await confirmTodoLane(value))) return
  try {
    if (value === 'todo-updates') {
      const outcome = await helper.applyUpdates()
      if (outcome.applied > 0) {
        MessagePlugin.success(t('workbench.database.toolbar.todoUpdatesDone', { count: outcome.applied }))
      } else {
        MessagePlugin.info(t('workbench.database.toolbar.todoNone'))
      }
    } else if (value === 'todo-sync') {
      const outcome = await helper.syncToReminders()
      MessagePlugin.success(t('workbench.database.toolbar.todoSyncDone', { count: outcome.synced }))
    }
    await refreshTodoCounts()
  } catch (err) {
    MessagePlugin.error(t('workbench.database.toolbar.todoFailed'))
    void err
  }
}

/** IM 待办候选预览：先看到具体待办，再决定哪些入表、哪些忽略。 */
const todoCandidatesOpen = ref(false)
const todoCandidateRows = ref<ItemCandidate[]>([])
const todoCandidatesApplying = ref(false)

/** 从候选补丁的 add_row 里取截止日；cells 以列 id 为 key，解析失败按空处理。 */
function todoCandidateDue(patch: unknown): string {
  let root = patch
  if (typeof root === 'string') {
    try {
      root = JSON.parse(root)
    } catch {
      return ''
    }
  }
  const ops = (root as { ops?: Array<{ op?: string; cells?: Record<string, unknown> }> } | null)?.ops
  const addRow = ops?.find((op) => op?.op === 'add_row')
  const value = addRow?.cells?.['wb-col-date']
  return typeof value === 'string' ? value : ''
}

/** 打开前拉一次最新队列：角标可能已过期（IM 侧刚识别出新待办）。 */
async function openTodoCandidatesDialog() {
  const helper = currentTodoAssistant()
  if (!helper) {
    MessagePlugin.warning(t('workbench.database.toolbar.todoFailed'))
    return
  }
  const counts = await helper.refresh()
  if (counts.error) MessagePlugin.warning(t('workbench.database.toolbar.todoFailed'))
  todoCandidateRows.value = helper.pending().candidates.map((candidate) => ({
    title: candidate.title,
    due: todoCandidateDue(candidate.patch_json),
    confidence: candidate.confidence,
    candidateId: candidate.id,
  }))
  if (!todoCandidateRows.value.length) {
    MessagePlugin.info(t('workbench.database.toolbar.todoNone'))
    return
  }
  todoCandidatesOpen.value = true
}

/** 写入勾选的候选；未勾选的保留在队列里，下次仍可确认。 */
async function onTodoCandidateConfirm(picked: ItemCandidate[]) {
  const helper = currentTodoAssistant()
  if (!helper || todoCandidatesApplying.value) return
  const ids = picked
    .map((row) => row.candidateId)
    .filter((id): id is string => Boolean(id))
  if (!ids.length) return
  todoCandidatesApplying.value = true
  try {
    const outcome = await helper.applyCandidates(ids)
    if (outcome.applied > 0) {
      MessagePlugin.success(t('workbench.database.toolbar.todoCandidatesDone', { count: outcome.applied }))
      // 写入后自动同步一次提醒；失败不阻塞行写入，仍可手动点「同步到提醒」。
      try {
        await helper.syncToReminders()
      } catch (err) {
        void err
      }
    } else {
      MessagePlugin.info(t('workbench.database.toolbar.todoNone'))
    }
    const appliedIds = new Set(ids)
    todoCandidateRows.value = todoCandidateRows.value.filter(
      (row) => !appliedIds.has(row.candidateId ?? ''),
    )
    if (!todoCandidateRows.value.length) todoCandidatesOpen.value = false
    await refreshTodoCounts()
  } catch (err) {
    MessagePlugin.error(t('workbench.database.toolbar.todoFailed'))
    void err
  } finally {
    todoCandidatesApplying.value = false
  }
}

/** 忽略单条候选：标记 dismissed，后续不再出现。 */
async function onTodoCandidateIgnore(candidate: ItemCandidate) {
  const helper = currentTodoAssistant()
  if (!helper || !candidate.candidateId) return
  try {
    await helper.dismissCandidate(candidate.candidateId)
    todoCandidateRows.value = todoCandidateRows.value.filter(
      (row) => row.candidateId !== candidate.candidateId,
    )
    if (!todoCandidateRows.value.length) todoCandidatesOpen.value = false
    await refreshTodoCounts()
  } catch {
    MessagePlugin.error(t('workbench.candidates.dismissFailed'))
  }
}

/** 全部忽略：这批候选都不入表。 */
async function onTodoCandidateIgnoreAll() {
  const helper = currentTodoAssistant()
  if (!helper) return
  const ids = todoCandidateRows.value
    .map((row) => row.candidateId)
    .filter((id): id is string => Boolean(id))
  if (!ids.length) return
  try {
    await helper.dismissCandidates(ids)
    todoCandidateRows.value = []
    todoCandidatesOpen.value = false
    await refreshTodoCounts()
    MessagePlugin.success(t('workbench.candidates.dismissedAll', { count: ids.length }))
  } catch {
    MessagePlugin.error(t('workbench.candidates.dismissFailed'))
  }
}

const session = useEditorSession({
  itemId,
  host: hostRef,
  item,
  onConflict: () => openConflictDialog(),
})
const { saveState, baseVersion, savedAt } = session
// setup 里直接解构 ref 后，模板中的 ready 需要单独暴露（模板不会自动 unwrap 嵌套对象字段）。
const ready = session.ready

// ---- 一键排版 / 回退 ----
// 状态存在 Y.Doc 里（随文档同步），视图只负责读出来决定按钮与字号样式。
const formatState = shallowRef<DocFormatState | null>(null)
const formatActive = computed(() => formatState.value?.active === true)
/** 排版在飞（可能包含 AI 语义分段），按钮据此显示进度并防重复点击 */
const formatting = ref(false)

function refreshFormatState() {
  const handle = session.editor.value
  formatState.value = handle?.doc ? readDocFormatState(handle.doc.spaceDoc) : null
}

/** 编辑器重建（首次挂载、冲突重载）后重新读一次排版状态。 */
watch(ready, (value) => {
  if (value) refreshFormatState()
})

/**
 * 先用 AI 按语义分段，再把结果交给排版。
 *
 * 任何失败（AI 关闭、超时、回复对不上原文）都返回 undefined，
 * 由 applyDocFormat 回落到规则分段——排版本身不能被 AI 卡住。
 */
async function requestSegmentOverrides(store: any): Promise<Record<string, string[]> | undefined> {
  if (!canUseAI.value) return undefined
  const targets = collectAiSegmentTargets(store?.root)
  if (targets.length === 0) return undefined

  const controller = new AbortController()
  const timer = window.setTimeout(() => controller.abort(), 30000)
  try {
    const segments = await requestAISegments(
      targets.map((target) => target.text),
      {
        itemId: itemId.value,
        agentId: aiPrefs.value.defaultAgentId || undefined,
        signal: controller.signal,
      },
    )
    if (!segments) return undefined
    const overrides: Record<string, string[]> = {}
    segments.forEach((chunks, index) => {
      if (chunks?.length) overrides[targets[index].id] = chunks
    })
    return Object.keys(overrides).length > 0 ? overrides : undefined
  } catch {
    // 超时/网络/模型错误：静默回落规则分段，只在结果里体现
    return undefined
  } finally {
    window.clearTimeout(timer)
  }
}

async function onFormatDoc() {
  const handle = session.editor.value
  if (!handle?.store || formatting.value) return
  formatting.value = true
  try {
    const segments = await requestSegmentOverrides(handle.store)
    // AI 等待期间可能切换了条目/重建了编辑器：旧实例上不能再写
    if (!ready.value || session.editor.value !== handle) return
    const outcome = applyDocFormat(
      handle.store,
      handle.doc?.spaceDoc,
      segments ? { segments } : undefined,
    )
    refreshFormatState()
    if (outcome.reason === 'readonly') {
      MessagePlugin.warning(t('workbench.editor.formatDoc.readonly'))
      return
    }
    if (outcome.changed === 0) {
      MessagePlugin.info(t('workbench.editor.formatDoc.nothing'))
      return
    }
    MessagePlugin.success(t('workbench.editor.formatDoc.applied', { count: outcome.changed }))
  } finally {
    formatting.value = false
  }
}

function onRevertFormat() {
  const handle = session.editor.value
  if (!handle?.store) return
  const outcome = revertDocFormat(handle.store, handle.doc?.spaceDoc)
  refreshFormatState()
  if (outcome.reason === 'readonly') {
    MessagePlugin.warning(t('workbench.editor.formatDoc.readonly'))
    return
  }
  if (outcome.reason === 'no-state') return
  MessagePlugin.success(t('workbench.editor.formatDoc.reverted'))
}

// ---- Page AI 偏好与适配器（§9.14.5） ----
// 偏好来自共享单例：设置页改完立即生效，不用刷新（§9.14.6）。
const { aiPrefs, editorPrefs, updateEditorPrefs } = useWorkbenchPrefs()

// ---- 文档信息（§9.14.2）：数据来自已加载正文，不额外请求 ----
const updatedLabel = computed(() => {
  const raw = item.value?.updated_at ?? ''
  if (!raw) return ''
  const at = new Date(raw)
  if (Number.isNaN(at.getTime())) return ''
  return `${at.getMonth() + 1}月${at.getDate()}日 ${String(at.getHours()).padStart(2, '0')}:${String(
    at.getMinutes(),
  ).padStart(2, '0')}`
})

/** 字数：按非空白字符计，与归档正文同源（投影后的 Markdown）。 */
const wordCount = computed(() => {
  // 投影整篇文档不便宜，只在「就绪」与「真正落盘」时重算。
  // 不要依赖 saveState：它每轮保存要变三次（pending → saving → saved），
  // 同一份内容会被完整投影三遍，正好压在用户继续打字的时刻。
  void ready.value
  void savedAt.value
  return session.markdownCount()
})

// ---- 列表封面缩略图：只在用户真正停手后截，避免截图阻塞输入 ----
/**
 * html2canvas 会同步克隆整棵 DOM 并逐个元素求样式，长文档一次要几百毫秒到数秒。
 * 原先它挂在「保存成功 + 1.5 秒」上：用户停手 2 秒触发暂存、再过 1.5 秒开始截，
 * 此时只要重新输入，光标就会卡住。现在加三道闸：
 *   1. 只在「已保存且此后持续空闲 10 秒」才截，一有编辑立即取消；
 *   2. 两次截取至少间隔 2 分钟，长文档不会被反复截；
 *   3. 封面版本确实落后于内容版本才截（原有逻辑）。
 */
const THUMB_IDLE_MS = 10_000
const THUMB_MIN_INTERVAL_MS = 120_000
let thumbnailTimer: number | null = null
let thumbnailBusy = false
/** 上次真正开始截图的时间；冷却期用它计算下一次可用时间 */
let lastThumbnailAt = 0
/** 排期期间点过「切换形态」：下一次截取忽略版本比较 */
let thumbnailForce = false

function cancelScheduledThumbnail() {
  if (thumbnailTimer !== null) window.clearTimeout(thumbnailTimer)
  thumbnailTimer = null
  thumbnailForce = false
}

function scheduleThumbnail(force = false) {
  thumbnailForce = thumbnailForce || force
  if (thumbnailTimer !== null) window.clearTimeout(thumbnailTimer)
  // 冷却期未过就继续等，别把「停手 10 秒」排在刚结束的那次截图后面。
  const cooldownLeft = lastThumbnailAt + THUMB_MIN_INTERVAL_MS - Date.now()
  thumbnailTimer = window.setTimeout(
    () => {
      thumbnailTimer = null
      const forceNow = thumbnailForce
      thumbnailForce = false
      // 排期期间又开始编辑了：交给下一次保存重新排。
      if (saveState.value !== 'saved') return
      void captureAndSaveThumbnail(forceNow)
    },
    Math.max(THUMB_IDLE_MS, cooldownLeft),
  )
}

/** 一有编辑就撤销待截的封面：截图必须落在用户确实停手的窗口里。 */
watch(saveState, (state) => {
  if (state === 'pending') cancelScheduledThumbnail()
})

async function captureAndSaveThumbnail(force: boolean) {
  const current = item.value
  if (!current || current.kind === 'database' || !ready.value || loadError.value || thumbnailBusy) {
    return
  }
  if (document.visibilityState !== 'visible') return
  const version = baseVersion.value
  if (version <= 0) return
  // 内容没变且已有同版本封面就不重拍；切换形态时 force 覆盖同一版本。
  if (!force && (current.thumbnail_version ?? 0) >= version) return
  // 空白文档截图只有底色，没有信息量，继续用骨架封面。
  if (wordCount.value === 0) return

  // 记录真正开始截图的时间，供冷却期计算（跳过的情况不算一次截图）。
  lastThumbnailAt = Date.now()
  thumbnailBusy = true
  try {
    const blob = await captureWorkbenchThumbnail(hostRef.value, session.mode.value)
    if (!blob) return
    const saved = await saveWorkbenchThumbnail(current.id, blob, version)
    if (item.value?.id === current.id) {
      item.value.thumbnail_version = saved.thumbnail_version
    }
  } catch {
    // 封面是展示增强，失败不打扰用户，卡片自动保留骨架封面。
  } finally {
    thumbnailBusy = false
  }
}

// ready 覆盖“打开旧文档补拍”；savedAt 覆盖“编辑后内容变化”。
// 两者都只负责「排期」，真正的截图要等空闲窗口（见 scheduleThumbnail）。
watch([ready, savedAt], ([isReady]) => {
  if (isReady) scheduleThumbnail()
})

// 形态切换不改内容版本，但画面完全不同，需要强制重拍。
watch(
  () => session.mode.value,
  () => {
    if (ready.value) scheduleThumbnail(true)
  },
)
/**
 * AI 关闭时只隐藏入口，不影响编辑、归档与保存（§9.14.6）。
 * 同时受发布门禁约束：`workbench.ai.enabled` 关闭时整个 Page AI 入口不出现（§9.1）。
 */
const aiDisabled = computed(() => !aiPrefs.value.enabled || !aiFeatureEnabled.value)
const canUseAI = computed(() => aiPrefs.value.enabled && aiFeatureEnabled.value)

const aiAdapterOptions: PageAIAdapterOptions = {
  handle: () => session.editor.value,
  itemId: () => itemId.value,
  host: () => hostRef.value,
}
const aiAdapter = () => (aiDisabled.value ? null : createPageAIAdapter(aiAdapterOptions))

/** 「去设置」跳到工作台设置的工作台 AI 标签页（§9.14.1）。 */
function goAISettings() {
  void router.push({ name: 'workbenchSettings', query: { tab: 'ai' } })
}

/**
 * 保存状态文案（§9.7）：自动保存只写回源条目，属于「草稿暂存」，
 * 与「已归档」是两条链路。因此这里统一用「草稿已暂存」系列文案，
 * 不出现「已保存 / 已归档」，避免用户以为内容已经进了知识库。
 */
const saveLabel = computed(() => {
  switch (saveState.value) {
    case 'pending':
      return t('workbench.editor.saveDraftPending')
    case 'saving':
      return t('workbench.editor.saveDraftSaving')
    case 'error':
      return t('workbench.editor.saveDraftError')
    case 'conflict':
      return t('workbench.editor.saveDraftConflict')
    default:
      return t('workbench.editor.saveDraftSaved')
  }
})

/**
 * 最近一次保存的时间（工具条右侧显示「草稿已暂存 · 16:03」）。
 *
 * 优先用队列里真正落盘的时间；页面刚打开还没保存过时退回条目的 updated_at，
 * 否则会显示成「草稿已暂存」却没有时间。跨天时补上日期，避免昨天的 16:03 被当今天。
 */
const savedAtLabel = computed(() => {
  const stamp = savedAt.value ?? (item.value?.updated_at ? Date.parse(item.value.updated_at) : Number.NaN)
  if (!Number.isFinite(stamp)) return ''
  const at = new Date(stamp)
  if (Number.isNaN(at.getTime())) return ''
  const hh = String(at.getHours()).padStart(2, '0')
  const mm = String(at.getMinutes()).padStart(2, '0')
  const now = new Date()
  const sameDay =
    at.getFullYear() === now.getFullYear() &&
    at.getMonth() === now.getMonth() &&
    at.getDate() === now.getDate()
  return sameDay ? `${hh}:${mm}` : `${at.getMonth() + 1}-${at.getDate()} ${hh}:${mm}`
})

/**
 * 冲突三选项：用我的版本覆盖 / 重载服务端版本 / 稍后处理。
 *
 * 关闭按钮（✕、遮罩、Esc）走 onClose，只收起弹窗、保留本地改动，
 * **不能**复用 onCancel —— 那等于用户什么都没选就丢掉了自己的编辑。
 */
function openConflictDialog() {
  const dialog = DialogPlugin({
    header: t('workbench.editor.conflictTitle'),
    body: t('workbench.editor.conflictBody'),
    confirmBtn: t('workbench.editor.conflictOverwrite'),
    cancelBtn: t('workbench.editor.conflictReload'),
    onConfirm: async () => {
      await session.forceSave()
      dialog.hide()
    },
    onCancel: async () => {
      dialog.hide()
      await session.reload()
    },
    onClose: () => dialog.hide(),
  })
}

async function onTitleChange(event: Event) {
  const next = (event.target as HTMLInputElement).value.trim()
  if (!next || next === item.value?.title) return
  try {
    const updated = await updateWorkbenchItem(itemId.value, { title: next })
    item.value = updated
    title.value = updated.title
  } catch {
    MessagePlugin.error(t('workbench.item.renameFailed'))
  }
}

/**
 * 「图标」入口。
 *
 * 用 emoji 面板选择并写入条目的 icon 字段（空串即清除）；
 * 偏好只决定入口显隐，本身不写任何图标数据（§9.14.2）。
 */
const ICON_EMOJI_OPTIONS = [
  '📄', '📝', '📌', '📚', '💡', '🎯', '🚀', '⭐',
  '✅', '🔥', '📊', '📈', '🗂️', '📁', '🔖', '🧠',
  '💼', '🛠️', '🎨', '🌱', '🔍', '🧩', '🌍', '❤️',
]
const iconPickerOpen = ref(false)

async function saveItemIcon(icon: string) {
  if (icon === (item.value?.icon ?? '')) {
    iconPickerOpen.value = false
    return
  }
  try {
    const updated = await updateWorkbenchItem(itemId.value, { icon })
    item.value = updated
    iconPickerOpen.value = false
  } catch {
    MessagePlugin.error(t('workbench.item.renameFailed'))
  }
}

// ---- 模板流程（§9.16.2） ----

function openTemplatePicker() {
  if (!canUseTemplate.value) return
  pickerOpen.value = true
}

/**
 * 套用模板。
 *
 * 顺序固定：替换资产块 → 用快照建 session（base_version=0）→ 改标题 → 移除 ?template。
 * 若目标文档在这期间被别人写入了内容，mountFromTemplate 会抛错：重载并提示，
 * **不 force**，绝不覆盖用户内容。
 */
async function onTemplateApply(snapshot: PreparedTemplateSnapshot, card: TemplateCardItem) {
  // 动态 import：静态 import blocksuite 会让整个 BlockSuite 模块图在组件解析阶段
  // 就必须加载完，把「打开文档」的首屏时间拖到十几秒。只有真正套用模板时才需要它。
  const { replaceAssetBlocks } = await import('@/workbench/editor/blocksuite')
  const { bytes } = replaceAssetBlocks(snapshot.bytes)
  try {
    await session.mountFromTemplate({
      snapshot: bytes,
      editorSchemaVersion: snapshot.schemaVersion,
    })
  } catch (error) {
    pickerOpen.value = false
    if (String(error).includes('template-target-not-empty')) {
      MessagePlugin.warning(t('workbench.templates.targetNotEmpty'))
      await session.reload()
      return
    }
    MessagePlugin.error(t('workbench.templates.applyFailed'))
    return
  }

  pickerOpen.value = false
  snapshotVersion.value = Math.max(snapshotVersion.value, 1)
  stripTemplateQuery()
  // 模板套用完成即视为新文档创建完成：首行直接可输入，不用先点一下编辑区
  void session.focusFirstLine()

  // 标题只在占位值时采用模板名；用户已改过名就保留。
  // 占位标题是后端建条目时写入的默认值，各语言都要视为占位（§9.16.5）。
  const placeholders = [
    t('workbench.editor.untitled'),
    t('workbench.item.untitledDocument'),
    t('workbench.item.untitledDatabase'),
  ]
  const templateTitle = card.nameKey ? t(card.nameKey) : card.name
  if (shouldAdoptTemplateTitle(title.value, placeholders) && snapshot.name) {
    await applyTemplateTitle(card.nameKey ? templateTitle : snapshot.name)
  }
  MessagePlugin.success(t('workbench.templates.applied', { name: templateTitle }))
}

/** 标题写入失败不回滚内容，只给非阻断提示（§9.16.5）。 */
async function applyTemplateTitle(nextTitle: string) {
  try {
    const updated = await updateWorkbenchItem(itemId.value, { title: nextTitle })
    item.value = updated
    title.value = updated.title
  } catch {
    MessagePlugin.warning(t('workbench.item.renameFailed'))
  }
}

/** 关闭选择器 = 从空白文档开始；延迟首次保存，保留「使用模板」（§9.16.2）。 */
/**
 * AI 生成完成：把 Markdown 另存为墨匣文档，并跳到新文档。
 *
 * 现有文档在这一刻仍是空的（模板入口只对空文档开放）：若它是本次「新建」
 * 留下的空壳，删除后再跳转，避免列表里多一条空文档。
 */
async function onTemplateAiDone(payload: { title: string; markdown: string }) {
  const createdByEntry = router.options.history.state.wbCreated === true
  const isNewEntry = route.query.template === '1' && createdByEntry && snapshotVersion.value === 0
  const previousId = itemId.value
  pickerOpen.value = false
  try {
    const { itemId: newId } = await saveMarkdownAsWorkbenchDoc({
      title: payload.title,
      markdown: payload.markdown,
    })
    if (isNewEntry) {
      await workbenchStore.trashItem(previousId).catch(() => undefined)
      await workbenchStore.removeItemPermanently(previousId)
    }
    await router.replace({ name: 'workbenchItem', params: { itemId: newId } })
  } catch {
    MessagePlugin.error(t('workbench.templates.ai.saveFailed'))
  }
}

async function onTemplateBlank() {
  pickerOpen.value = false
  stripTemplateQuery()
  try {
    await session.mount({ deferBlankSave: true })
    // 空白文档刚开始编辑：光标直接落在首行
    void session.focusFirstLine()
  } catch {
    loadError.value = 'failed'
  }
}

/**
 * 关闭（×/遮罩/Esc）= 取消新建。
 *
 * 只有「新建入口 + ?template=1」这一跳才撤销刚建的条目，避免在列表或回收站
 * 留下一条空文档；工具栏手动打开的浮层只收起，不动已有条目，也不重挂编辑器。
 */
async function onTemplateCancel() {
  const createdByEntry = router.options.history.state.wbCreated === true
  const isNewEntry = route.query.template === '1' && createdByEntry && snapshotVersion.value === 0
  if (!isNewEntry) {
    pickerOpen.value = false
    // 直接带 ?template=1 打开链接时会话还没挂载，收起后按空白文档挂载
    if (!ready.value) await onTemplateBlank()
    return
  }

  pickerOpen.value = false
  const createdId = itemId.value
  try {
    // 该条目尚未写入任何内容，直接硬删，避免在回收站留下空壳。
    // purge 接口只受理回收站内的条目（后端借此防止误删正在编辑的画布），
    // 因此必须先软删再硬删；软删失败（例如已在别处进回收站）不阻断后续硬删。
    await workbenchStore.trashItem(createdId).catch(() => undefined)
    await workbenchStore.removeItemPermanently(createdId)
    // 新建时加过的文件夹计数要减回去，否则侧栏会多算一条
    void workbenchStore.fetchFolders().catch(() => undefined)
  } catch {
    MessagePlugin.warning(t('workbench.item.deleteFailed'))
  }
  // 回到来源列表；直接打开链接进来时没有上一条站内历史，兜底回「最近」
  const back = router.options.history.state.back
  if (typeof back === 'string' && back.startsWith('/platform/')) router.back()
  else void router.push({ name: 'workbenchRecent' })
}

/** 移除 ?template=1，之后刷新按普通文档打开。 */
function stripTemplateQuery() {
  if (!('template' in route.query)) return
  const query = { ...route.query }
  delete query.template
  void router.replace({ query })
}

/** 打开「另存为模板」：先 flush 成功才允许保存，避免存下半截内容。 */
async function openSaveTemplateDialog() {
  if (!canSaveAsTemplate.value || snapshotVersion.value === 0) return
  try {
    await session.flush()
  } catch {
    MessagePlugin.error(t('workbench.templates.save.flushFailed'))
    return
  }
  try {
    const list = await listWorkbenchTemplates()
    templateCount.value = list.length
  } catch {
    templateCount.value = 0
  }
  saveDialogOpen.value = true
}

async function onSaveTemplate(payload: { name: string; description: string }) {
  savingTemplate.value = true
  try {
    await createWorkbenchTemplate({
      source_item_id: itemId.value,
      name: payload.name,
      description: payload.description,
    })
    saveDialogOpen.value = false
    templateCount.value += 1
    MessagePlugin.success(t('workbench.templates.save.saved'))
  } catch {
    MessagePlugin.error(t('workbench.templates.save.failed'))
  } finally {
    savingTemplate.value = false
  }
}

function onMore(data: { value?: string | number }) {
  const value = String(data.value ?? '')
  if (value === 'import-material') {
    importOpen.value = true
    return
  }
  if (value === 'save-template') {
    void openSaveTemplateDialog()
    return
  }
  if (value === 'export-csv') exportDatabaseCsv()
  else if (value === 'import-csv') importInputRef.value?.click()
  else if (value === 'database-ai') databaseAIOpen.value = true
  else if (value.startsWith('todo-')) void runTodoLane(value)
  else if (value === 'export-package') void exportCanvasPackage()
  else if (value.startsWith('export-doc-')) void exportDocument(value.slice('export-doc-'.length) as DocExportFormat)
  else if (value === 'canvas-ai') canvasAIOpen.value = true
  else if (value === 'tags') tagsOpen.value = true
  else if (value === 'backlinks') backlinksOpen.value = true
}

/** 画布 AI 对话框（P2-6） */
const canvasAIOpen = ref(false)
/** 标签对话框（P4-2） */
const tagsOpen = ref(false)
/** 反向链接对话框（P4-2） */
const backlinksOpen = ref(false)

/**
 * 画布 AI 的两个回调：读快照、应用计划。
 *
 * 放在视图里而不是对话框里，是为了让写入始终经过 session 持有的同一个 store，
 * 走同一条脏标记与保存链路（对话框只负责问模型与预览）。
 */
function readCanvasSnapshotForAI() {
  const handle = session.editor.value
  if (!handle) return null
  return readCanvasSnapshot(handle.store)
}

function applyCanvasPlanFromAI(plan: CanvasPlan, surfaceId: string) {
  const handle = session.editor.value
  if (!handle) return { frames: 0, moved: 0, failed: plan.ops.length }
  return applyCanvasPlan(handle.store, plan, surfaceId)
}

async function onCanvasAIApplied(outcome: { frames: number; moved: number; failed: number }) {
  MessagePlugin.success(t('workbench.canvasAi.done', { frames: outcome.frames, moves: outcome.moved }))
  if (outcome.failed > 0) {
    MessagePlugin.warning(t('workbench.canvasAi.skipped', { count: outcome.failed }))
  }
}

// ---- 智能关联（P3） ----
// 三份状态各自独立：
//   relationState —— 落盘的卡片与忽略历史（存 Y.Doc，跟文档一起同步）；
//   relationRects —— 画布上 frame 的实时位置（每次内容变更重读）；
//   relationView  —— 视图矩阵（每次平移/缩放重读）。
// 分开是因为触发源不同：拖动卡片只改第一份，平移画布只改第三份。
const relationsOpen = ref(false)
const relationState = shallowRef<RelationsState | null>(null)
const relationRects = shallowRef<Map<string, RelationRect>>(new Map())
const relationView = shallowRef<CanvasViewState | null>(null)
/** 自动扫描到的待处理条数：只做角标提示，绝不自动写画布 */
const relationBadge = ref(0)
/** 当前编辑器的内容/视口订阅取消函数；编辑器重建时重绑 */
let stopRelationWatch: (() => void) | null = null

/** 只在无限画布、非数据库、有 AI 时出现入口。 */
const canShowRelations = computed(
  () => !isDatabase.value && session.mode.value === 'edgeless' && canUseAI.value && ready.value,
)

/** 覆盖层只在画布形态渲染：Page 形态没有坐标可用。 */
const showRelationLayer = computed(
  () => session.mode.value === 'edgeless' && (relationState.value?.cards.length ?? 0) > 0,
)

/** 已落盘卡片对应的条目 id：召回时排除，避免推荐重复。 */
const appliedRelationIds = computed(
  () => relationState.value?.cards.map((card: RelationCardState) => card.itemId) ?? [],
)

/**
 * 重读落盘状态与 frame 位置。
 *
 * 顺手做一次失效清理：用户直接删掉卡片 frame 后，状态里那条记录要跟着消失，
 * 否则它既不会被渲染，又会一直被算进「已应用」里、挡住之后的召回。
 * 只在真的少了卡片时才写回，避免每次内容变更都触发一次保存。
 */
function refreshRelationState() {
  const handle = session.editor.value
  if (!handle) return
  const state = handle.readRelations()
  const rects = handle.readRelationRects(state?.cards ?? [])
  // 只在确实少了卡片时写回：否则每次内容变更都会触发一次不必要的保存
  if (state && rects.size < state.cards.length) {
    const next = { ...state, cards: state.cards.filter((card) => rects.has(card.frameId)) }
    handle.saveRelations(next)
    relationState.value = next
    relationRects.value = rects
    return
  }
  relationState.value = state
  relationRects.value = rects
}

/**
 * 一次性修复老布局：早期版本用「占位 frame」当锚点，卡片按视口定位，
 * 结果框和卡片压在文档卡片上。打开文档时自动重建一次，用户不需要重新勾选。
 *
 * 只在锚点 id 与当前文档卡片不一致时触发，且每个编辑器实例最多跑一次；
 * 重建用的是状态里已存的全部关联字段，不丢信息。
 */
let relationsMigrated = false

function migrateLegacyRelations() {
  const handle = session.editor.value
  const state = relationState.value
  if (!handle || !state || relationsMigrated) return
  if (!state.anchorFrameId || !state.cards.length) return
  relationsMigrated = true
  const outcome = handle.applyRelations({ prevAnchorId: state.anchorFrameId, existing: state.cards, relations: [] })
  // 锚点 id 没变说明本来就是新布局，不用写回
  if (!outcome.anchorId || outcome.anchorId === state.anchorFrameId) return
  if (outcome.created !== state.cards.length) return
  handle.saveRelations({
    version: 1,
    anchorFrameId: outcome.anchorId,
    anchor: outcome.anchor,
    cards: outcome.cards,
    ignoredItemIds: state.ignoredItemIds,
    computedAt: Date.now(),
  })
  refreshRelationState()
}

/** 写入勾选的关联，并同步落盘状态。 */
function applyRelationsFromAI(relations: WorkbenchRelation[]): number {
  const handle = session.editor.value
  if (!handle) return 0
  const previous = relationState.value
  const outcome = handle.applyRelations({
    // 老状态里的锚点可能指向已废弃的占位 frame：交给写入层识别并迁移
    prevAnchorId: previous?.anchorFrameId,
    existing: previous?.cards ?? [],
    relations: relations.map((relation) => ({
      itemId: relation.item_id,
      title: relation.title,
      reason: relation.reason,
      strength: relation.strength === 'strong' ? 'strong' : 'weak',
      quote: relation.quote,
      targetQuote: relation.target_quote,
      label: relation.label,
      source: relation.source,
    })),
  })
  // 迁移场景可能一张新卡片都没建（只是把线改到文档卡片上），因此不能只看 created
  if (outcome.anchorId) {
    handle.saveRelations({
      version: 1,
      anchorFrameId: outcome.anchorId,
      anchor: outcome.anchor,
      cards: outcome.cards,
      ignoredItemIds: previous?.ignoredItemIds ?? [],
      computedAt: Date.now(),
    })
    refreshRelationState()
  }
  return outcome.created
}

function onRelationsApplied(count: number) {
  relationBadge.value = 0
  if (count > 0) MessagePlugin.success(t('workbench.relation.done', { count }))
  else MessagePlugin.warning(t('workbench.relation.failed'))
}

/** 忽略：只记进状态，不动画布——用户随时可以再点进来重新发现。 */
function onRelationsIgnored(itemIds: string[]) {
  const handle = session.editor.value
  const previous = relationState.value
  if (!handle || !previous || itemIds.length === 0) return
  const merged = [...new Set([...previous.ignoredItemIds, ...itemIds])]
  handle.saveRelations({ ...previous, ignoredItemIds: merged, computedAt: Date.now() })
  refreshRelationState()
}

/**
 * 点开关联卡片：跳到目标条目，并把「要定位的那句原文」带在 query 上。
 *
 * 用 `locate` 而不是新建一条跳转通道：目标页本来就会读 query，
 * 而且刷新后仍能复现定位，不需要任何全局状态。
 */
function openRelatedItem(card: RelationCardState) {
  if (!card.itemId) return
  const query = card.targetQuote ? { locate: card.targetQuote } : {}
  void router.push({ name: 'workbenchItem', params: { itemId: card.itemId }, query })
}

/**
 * 打开后延迟自动发现一次（5s 空闲）。
 *
 * 只计算角标、不落盘：用户没点确认前画布不该被动过。
 * 已有卡片或已忽略过全部候选时不再打扰。
 */
const RELATION_AUTO_DELAY_MS = 5_000
let relationTimer: ReturnType<typeof setTimeout> | null = null

function scheduleRelationScan() {
  if (relationTimer) clearTimeout(relationTimer)
  if (!canShowRelations.value || relationsOpen.value) return
  relationTimer = setTimeout(() => {
    relationTimer = null
    void scanRelationsSilently()
  }, RELATION_AUTO_DELAY_MS)
}

async function scanRelationsSilently() {
  if (!canShowRelations.value) return
  const handle = session.editor.value
  if (!handle) return
  const state = handle.readRelations()
  const exclude = [...(state?.cards.map((card) => card.itemId) ?? []), ...(state?.ignoredItemIds ?? [])]
  try {
    const result = await requestWorkbenchRelations({
      item_id: itemId.value,
      agent_id: aiPrefs.value.defaultAgentId || undefined,
      exclude_item_ids: exclude,
    })
    // 只在有待处理结果时亮角标；已经全部忽略 / 已应用完就保持安静
    relationBadge.value = result.relations.filter((relation) => relation.strength === 'strong').length
  } catch {
    relationBadge.value = 0
  }
}

/**
 * 导出画布包（P2-4）。
 *
 * 包里是 `content.ydoc`（快照字节）+ `content.md`（投影正文）+ `assets/`（图片与附件）
 * + `manifest.json`（条目、块数、资产清单、schema 版本）。
 * 全程只读：不 flush、不产生版本，资产取不到只记 missing 不让整包失败。
 */
async function exportCanvasPackage() {
  if (exporting.value) return
  const handle = session.editor.value
  const current = item.value
  if (!handle || !current) return
  exporting.value = true
  try {
    // 动态 import：导出逻辑与 jszip 不该进首屏 chunk
    const { buildCanvasPackage, downloadBlob } = await import('@/workbench/export/export-canvas')
    const result = await buildCanvasPackage(
      {
        id: current.id,
        title: current.title || t('workbench.item.untitled'),
        kind: current.kind,
        mode: current.current_mode ?? session.mode.value,
        snapshotVersion: baseVersion.value,
      },
      {
        root: handle.store?.root,
        snapshot: handle.getSnapshot(),
        markdown: session.markdown(),
        resolveAsset: (assetId: string) => session.resolveAsset(assetId),
        schemaVersion: session.schemaVersion.value,
      },
    )
    downloadBlob(result.blob, result.fileName)
    MessagePlugin.success(t('workbench.export.done', { blocks: result.blocks, assets: result.assetCount }))
    if (result.missingCount > 0) {
      MessagePlugin.warning(t('workbench.export.missing', { count: result.missingCount }))
    }
  } catch {
    MessagePlugin.error(t('workbench.export.failed'))
  } finally {
    exporting.value = false
  }
}

/**
 * 文档导出：正文投影 → Markdown / HTML / Word。
 *
 * 与「导出画布包」互补：那边带走快照与资产用于还原画布，这里只带走可读正文，
 * 便于把文档交给外部阅读、打印或继续在 Word 里编辑。全程只读、不 flush。
 */
async function exportDocument(format: DocExportFormat) {
  if (exporting.value) return
  const current = item.value
  if (!current) return
  exporting.value = true
  try {
    // 动态 import：三种格式的构建逻辑与 jszip 不进首屏 chunk
    const { buildDocumentExport } = await import('@/workbench/export/export-doc')
    const { downloadBlob } = await import('@/utils/downloadFile')
    const result = await buildDocumentExport(format, {
      title: title.value || current.title || t('workbench.item.untitled'),
      // Word 才需要图片位置与字节；Markdown / HTML 由构建层统一降级成说明文字
      markdown: format === 'docx' ? session.markdownWithImages() : session.markdown(),
      resolveImage: format === 'docx' ? (assetId: string) => session.resolveAsset(assetId) : undefined,
    })
    downloadBlob(result.blob, result.fileName)
    MessagePlugin.success(t('workbench.export.docDone', { format: t(`workbench.export.format.${format}`) }))
  } catch {
    MessagePlugin.error(t('workbench.export.docFailed'))
  } finally {
    exporting.value = false
  }
}

/** 导入资料 → 作为附件：复用会话的资产上传（与粘贴/拖拽同一条链路）。 */
async function onUploadAssetForImport(file: File): Promise<string> {
  return session.uploadAsset(file)
}

/**
 * 附件上传完成：插入 attachment 块。
 *
 * 编辑器可能因刷新/切形态被重建，因此这里重新取当前实例的插入入口，
 * 而不是在打开对话框时缓存；失败时只提示，附件本身已落库可重新导入。
 */
function onImportedAttachments(files: Array<{ assetId: string; name: string; size: number; type: string }>) {
  const inserted = session.editor.value?.insertAttachments(files) ?? 0
  if (inserted === 0) {
    MessagePlugin.warning(t('workbench.import.insertFailed'))
    return
  }
  // 插入是本地 Y.Doc 变更，保存队列由 onChange 自动接管，不需要手动 flush。
}

/** CSV 导出：与工具条按钮同源，都走控制器的 columns/rows 读取。 */
function exportDatabaseCsv() {
  const result = dbController.value?.exportCsv()
  if (!result) return
  const blob = new Blob([result.content], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = result.filename
  anchor.click()
  setTimeout(() => URL.revokeObjectURL(url), 0)
}

/** CSV 导入：读文件文本交给控制器逐行写回，结果用消息提示。 */
async function onImportFileChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || !dbController.value) return
  try {
    const written = dbController.value.importCsv(await file.text())
    if (written > 0) MessagePlugin.success(t('workbench.database.toolbar.importDone', { count: written }))
    else MessagePlugin.warning(t('workbench.database.toolbar.importEmpty'))
  } catch {
    MessagePlugin.error(t('workbench.database.toolbar.importFailed'))
  }
}

/**
 * 内容落盘后，已归档的快照立即过期。
 *
 * 与服务端口径一致（归档行的 source_version < 条目的 snapshot_version 即 stale），
 * 本地先切徽标可以让「事项 → 知识库」的关系一眼可见：改完这片表格，
 * 徽标就从「已归档」变成「归档已过期」，点一下就是重新同步。
 * 事项还会在此基础上排一次自动同步（见 scheduleAutoSync）。
 */
watch(saveState, (state) => {
  if (state !== 'saved') return
  if (archiveStatus.value === 'active') archiveStatus.value = 'stale'
  scheduleAutoSync()
})

async function refreshArchiveState() {
  try {
    const state = await getArchiveState('item', itemId.value)
    archiveStatus.value = state.status
    archivedVersion.value = state.archived_version ?? 0
  } catch (error) {
    // 2400 表示条目不存在/越权，不是“归档状态未知”：直接按未归档展示，
    // 不再提示，避免新建条目首次打开就弹一个“画布加载失败”。
    if (workbenchErrorCode(error) === WORKBENCH_ERROR.notFound) {
      archiveStatus.value = 'none'
      archivedVersion.value = 0
    }
    // 其他错误不影响编辑，保持上一次的徽标。
  }
}

/**
 * 归档动作。
 *
 * 正文由 projection 从当前 Y.Doc 投影成 Markdown 后提交；
 * 不使用服务端已存的 text_content，避免把上一次自动保存的旧正文归档进去。
 */
async function onArchiveAction(action: ArchiveBadgeAction) {
  await submitArchive(action)
}

/**
 * 提交归档 / 更新归档。
 *
 * @param options.silent 自动同步用：成功不弹提示（徽标从「过期」回到「已归档」就是反馈），
 *                       失败仍然提示，不能让用户以为已经同步成功了。
 */
async function submitArchive(action: ArchiveBadgeAction, options: { silent?: boolean } = {}) {
  if (action === 'none' || action === 'progress') return
  if (archiving.value) return
  // 事项的归档正文就是当前表格的投影（Markdown 表格，§6.3「数据库按当前视图生成」）。
  const markdown = session.markdown()
  if (!markdown.trim()) {
    if (!options.silent) MessagePlugin.warning(t('workbench.archive.status.none'))
    return
  }
  archiving.value = true
  try {
    const payload = {
      source_type: 'item' as const,
      source_id: itemId.value,
      base_version: baseVersion.value,
      markdown,
    }
    if (action === 'create' || action === 'recreate') {
      await createArchive(payload)
    } else {
      await refreshArchive(payload)
    }
    await refreshArchiveState()
    // 工作库文档数随归档变化：回源 bootstrap，让侧栏「工作知识库」计数保持当下值。
    void workbenchStore.fetchBootstrap().catch(() => undefined)
    if (!options.silent) {
      MessagePlugin.success(
        t(action === 'update' || action === 'retry' ? 'workbench.archive.action.update' : 'workbench.archive.action.create'),
      )
    }
    // 归档成功后异步把正文里的安排同步到事项表：不阻塞归档结果，失败只记日志。
    scheduleItemSync(markdown)
  } catch (error) {
    if (workbenchErrorCode(error) === WORKBENCH_ERROR.archiveStale) {
      MessagePlugin.warning(t('workbench.archive.status.stale'))
      return
    }
    MessagePlugin.error(t('workbench.editor.saveError'))
  } finally {
    archiving.value = false
  }
}

/**
 * 归档后把正文里的安排识别为「待确认候选」。
 *
 * 三条边界：
 *   - 事项表自身归档不触发（否则会把自己的行再识别一遍）；
 *   - AI 关闭时不做（识别依赖模型，规则路径只认正文待办，归档场景收益低）；
 *   - 全程异步：归档已经成功，任何失败都只影响这次识别，不回滚归档、不弹错误。
 * 成功后只提示「有新事项待确认」，真正的落表由用户在事项模块确认。
 */
function scheduleItemSync(markdown: string) {
  if (isDatabase.value) return
  void (async () => {
    const recognized = await stageAfterArchive({
      sourceId: itemId.value,
      sourceTitle: title.value,
      sourceVersion: Math.max(0, archivedVersion.value ?? 0),
      markdown,
    })
    await notifyRecognized(recognized)
  })()
}

/**
 * 自动同步（仅事项）。
 *
 * 事项是一张会被反复微调的表，手动点「更新归档」在真实使用里必然忘记，
 * 于是「知识库里那份」很快就不是最新的。这里在**每次落盘之后**排一个
 * `AUTO_SYNC_DELAY_MS` 的静默定时器：
 *   - 期间又有新保存 → 重置计时，只在真正停下来之后同步一次；
 *   - 只有「已经同步过」的表才自动跟随（status 从 active 被本地切成 stale），
 *     首次归档仍是显式动作 —— 不替用户决定往知识库写东西。
 * 不按每次保存立即同步，是因为一次 refresh 会触发解析 + 切分 + 重建索引。
 */
const AUTO_SYNC_DELAY_MS = 30_000
let autoSyncTimer: ReturnType<typeof setTimeout> | null = null

function scheduleAutoSync() {
  if (!isDatabase.value) return
  if (autoSyncTimer) clearTimeout(autoSyncTimer)
  autoSyncTimer = setTimeout(() => {
    autoSyncTimer = null
    void runAutoSync()
  }, AUTO_SYNC_DELAY_MS)
}

async function runAutoSync() {
  // 定时器等的这段时间里可能又开始编辑了：只有「已保存 + 确实过期」才同步，
  // 否则会把半截内容写进知识库。
  if (saveState.value !== 'saved') return
  if (archiveStatus.value !== 'stale') return
  await submitArchive('update', { silent: true })
}

/**
 * 返回墨匣：优先回退浏览历史（保留来源列表的文件夹与筛选），
 * 没有可回退的列表页时按条目所属文件夹兜底，最后才回「最近」。
 */
function goBack() {
  const target = resolveWorkbenchBack({
    previous: router.options.history.state.back,
    folderId: item.value?.folder_id ?? null,
  })
  if (target.kind === 'history') {
    router.back()
    return
  }
  if (target.kind === 'folder') {
    void router.push({ name: 'workbenchFolder', params: { folderId: target.folderId } })
    return
  }
  void router.push({ name: 'workbenchRecent' })
}

function openVersions() {
  versionDialog.value?.open()
}

/**
 * 恢复到历史版本。
 *
 * 服务端会先把当前状态写成一条检查点，再以新版本号写回历史快照，
 * 因此“恢复”本身也可再恢复回来；这里只需要重建编辑器并推进 base_version。
 */
async function restoreVersion(version: number) {
  versionDialog.value?.setRestoring(version)
  try {
    const result = await restoreWorkbenchVersion(itemId.value, version, baseVersion.value)
    // 丢弃内存里的旧快照：重建编辑器一定重新拉 content，保证与刚写入的版本一致。
    await session.reload()
    if (item.value) item.value = { ...item.value, snapshot_version: result.snapshot_version }
    MessagePlugin.success(t('workbench.version.restored'))
  } catch (error) {
    if (workbenchErrorCode(error) === WORKBENCH_ERROR.versionConflict) {
      MessagePlugin.warning(t('workbench.version.conflict'))
      return
    }
    MessagePlugin.error(t('workbench.version.restoreFailed'))
  }
}

onMounted(async () => {
  window.addEventListener(WB_NOTE_DETAIL_EVENT, openNoteDetail)
  // 角标点击可能发生在事项页自身：监听事件直接打开候选弹窗。
  window.addEventListener('workbench:open-candidates', onOpenCandidatesEvent)
  // 归档状态与条目元数据互不依赖：并行发起，避免把它夹在两次 await 之间
  // 白等一个往返。refreshArchiveState 自己吞掉错误，也不会抛，这里直接丢弃句柄。
  void refreshArchiveState()
  await loadItem()
})

/**
 * 加载当前 itemId 指向的条目并挂载编辑器。
 *
 * 抽成函数是为了支持「在同一路由记录内切换条目」：关联卡片与反向链接都是
 * 跳到另一个 itemId，Vue Router 会复用组件实例，onMounted 不会再执行。
 */
async function loadItem() {
  loadError.value = ''
  // 条目元数据与编辑器内容互不依赖：先把编辑器模块与内容快照发出去，
  // 等 getWorkbenchItem 回来时 mount 只需等待已经就绪的预热结果。
  preloadWorkbenchItem(itemId.value)
  try {
    const loaded = await getWorkbenchItem(itemId.value)
    item.value = loaded
    title.value = loaded.title
    snapshotVersion.value = loaded.snapshot_version
  } catch (error) {
    loadError.value = workbenchErrorCode(error) === WORKBENCH_ERROR.notFound ? 'notFound' : 'failed'
    return
  }

  // 模板入口：只有 ?template=1 且文档仍为空时才显示选择器（§9.16.2）。
  // 开关关闭时直接当作普通文档打开，不查也不弹。
  // 数据库条目没有正文可套模板，带 template 参数也按普通数据库打开。
  if (templateEnabled.value && route.query.template === '1' && item.value?.kind !== 'database') {
    if (snapshotVersion.value > 0) {
      // 另一个标签页已经写入内容：关闭入口，按普通文档打开。
      stripTemplateQuery()
      MessagePlugin.info(t('workbench.templates.entryClosed'))
    } else {
      pickerOpen.value = true
      return
    }
  }

  try {
    await session.mount()
    // 新建的空白文档（快照版本仍为 0）打开后自动聚焦首行，光标默认可见
    if (snapshotVersion.value === 0) void session.focusFirstLine()
  } catch {
    loadError.value = 'failed'
    return
  }
  // 数据库条目的默认打开方式就是聚焦视图（它的“页面”本来就只有数据视图）。
  // 放在挂载之后：编辑器已经按同一份 Y.Doc 渲染完，改 query 不会触发重挂载。
  if (item.value?.kind === 'database' && route.query.focus !== 'database') {
    void router.replace({ query: { ...route.query, focus: 'database' } })
  }
  await applyLocateQuery()
}

/**
 * 切换条目：先落盘旧内容，再按新 itemId 重建编辑器。
 *
 * 不 flush 会丢未保存改动；不重建编辑器会继续显示上一条的内容。
 * 关联状态是「每个文档各一份」，因此一并清空，等新文档挂载后重读。
 */
watch(itemId, async (next, previous) => {
  if (!next || !previous || next === previous) return
  // 回滚场景：路由被改回原条目时 item 已经是它，不必再重建一次编辑器
  if (item.value?.id === next) return
  if (!session.canLeave()) {
    // 冲突或保存失败时不允许静默丢弃：停在原条目，提示用户先处理
    MessagePlugin.warning(t('workbench.editor.leaveBlocked'))
    void router.replace({ name: 'workbenchItem', params: { itemId: previous } })
    return
  }
  stopRelationWatch?.()
  stopRelationWatch = null
  relationState.value = null
  relationRects.value = new Map()
  relationBadge.value = 0
  await session.flush()
  await loadItem()
})

/**
 * 消费 `?locate=` 参数：打开关联文档时高亮被引用的那句原文（P4）。
 *
 * 高亮只是阅读辅助，定位不到（原文已改写）就静默跳过，不打扰用户。
 * 处理完立刻把参数去掉，否则用户再刷新会重复定位。
 */
async function applyLocateQuery() {
  const raw = route.query.locate
  const quote = typeof raw === 'string' ? raw : ''
  if (!quote) return
  const handle = session.editor.value
  if (handle) {
    // 等一帧：刚 mount 完时序上 DOM 还没排好，定位器自身也会重试几帧
    await new Promise((resolve) => requestAnimationFrame(resolve))
    handle.locateQuote(quote)
  }
  const query = { ...route.query }
  delete query.locate
  void router.replace({ query })
}

/**
 * 编辑器实例变化时重建数据库工具条（P3-1）。
 *
 * 必须跟着 `session.editor` 走而不是只在 onMounted 里建一次：
 * 版本恢复、冲突重载、模板套用都会销毁并重建编辑器，旧控制器指向的 handle
 * 已经失效（写回去的单元格不会进入保存链路）。
 */
watch(
  () => session.editor.value,
  (handle) => {
    teardownDatabaseTools()
    if (!handle || !hostRef.value || !isDatabase.value) return
    void setupDatabaseTools(handle)
  },
  { flush: 'post' },
)

/**
 * 关联覆盖层的三路订阅（P3）。
 *
 * 与数据库工具条同一个生命周期：编辑器重建（版本恢复/冲突重载/切模板）后
 * 旧 handle 已失效，必须重新绑定，否则覆盖层停在旧视图上。
 * 三路分别对应三种「位置会变」的原因：内容拖动、视口平移缩放、文档重载。
 */
watch(
  () => session.editor.value,
  (handle) => {
    stopRelationWatch?.()
    stopRelationWatch = null
    relationState.value = null
    relationRects.value = new Map()
    relationView.value = null
    relationBadge.value = 0
    // 换条目后允许对新文档再迁一次
    relationsMigrated = false
    if (!handle) return
    if (isDatabase.value) return

    refreshRelationState()
    // 老布局（锚点是占位框）在这里顺手迁到「连线从文档边框引出」
    migrateLegacyRelations()
    relationView.value = handle.getViewState()
    const stopView = handle.onViewChange((state) => {
      relationView.value = state
    })
    // 拖动 frame 改的是 xywh，不会触发视口信号，必须单独订阅内容变更
    const stopContent = handle.onContentChange(() => {
      refreshRelationState()
    })
    stopRelationWatch = () => {
      stopView()
      stopContent()
    }
    scheduleRelationScan()
  },
  { flush: 'post' },
)

/**
 * 切回无限画布时补一次刷新。
 *
 * Page 形态没有坐标，覆盖层被隐藏；切回来时 frame 位置可能在别处被改过，
 * 因此重读一次而不是沿用切走前的快照。
 */
watch(
  () => session.mode.value,
  (mode) => {
    if (mode !== 'edgeless') {
      relationRects.value = new Map()
      return
    }
    refreshRelationState()
    scheduleRelationScan()
  },
  { flush: 'post' },
)

/**
 * 建数据库工具条控制器。
 *
 * 依赖编辑器已经挂载完成：控制器要从宿主 DOM 里反查上游的 DataViewRootUILogic。
 * 同时绑一次日历跨月拖拽（P3-3）——只对数据库条目生效，画布条目不受影响。
 */
async function setupDatabaseTools(handle: NonNullable<typeof session.editor.value>) {
  const host = hostRef.value
  if (!host) return
  const generation = ++dbGeneration
  const { DatabaseToolbarController } = await import('@/workbench/editor/database-session')
  // 动态 import 期间可能又切换了编辑器：直接放弃这一次，避免写回过期实例。
  if (generation !== dbGeneration) return
  try {
    const controller = new DatabaseToolbarController(handle, host)
    // 老条目里是上游默认的英文视图名（Table View…）：按当前语言就地改名，
    // 用户自己改过的名字不在表里，保持原样。
    // 另外把上一版写入的本地化名（表格 / 看板 / 日历）也一并升级成新文案，
    // 否则日历 Tab 会停在旧名字上。
    controller.localizeViewNames({
      'Table View': t('workbench.database.views.table'),
      'Kanban View': t('workbench.database.views.kanban'),
      'Calendar View': t('workbench.database.views.calendar'),
      表格: t('workbench.database.views.table'),
      看板: t('workbench.database.views.kanban'),
      日历: t('workbench.database.views.calendar'),
      // 上一版误用了「Calendar 视图」这种中英混排名，一并纠正为新文案。
      'Calendar 视图': t('workbench.database.views.calendar'),
      'Calendar 視圖': t('workbench.database.views.calendar'),
    })
    controller.onUpdate(() => {
      // 每次重算都换一个新对象，shallowRef 才会触发 Vue 更新。
      dbState.value = { ...controller.state }
      // 自绘的日期分组视图跟着刷新，保持与上游筛选/排序同一批行。
      todoRows.value = controller.todoRows()
      // 数据视图晚于控制器就绪：状态一变就尝试消费「收集事项」暂存。
      void applyPendingCollect(controller)
      // 首次就绪时判断是否需要自动弹出归档候选确认框。
      void maybePromptCandidates(controller)
    })
    dbState.value = { ...controller.state }
    dbController.value = controller
    // 首次 derive 可能早于 onUpdate 注册：补一次，避免错过已经就绪的时机。
    void applyPendingCollect(controller)
    void maybePromptCandidates(controller)
  } catch {
    // 数据库块缺失（历史条目/模板异常）时不显示工具条，不影响编辑与保存。
    dbController.value = null
  }
  stopEdgeFlip = installCalendarEdgeFlip(host)
  // 上游硬编码英文文案（New Record / Search... / 日历空态）在这里就地本地化。
  // 与工具条同生命周期：编辑器重建（版本恢复/冲突重载）后重新安装。
  stopTextLocale = installDatabaseTextLocale(host)
  // 单元格装饰：状态文字色、优先级圆点、负责人头像、逾期标红、空值占位。
  // 关联文档的站内链接在捕获阶段接管，避免上游默认「新标签页打开」，走同一个 SPA 路由。
  stopCellDecorator = installDatabaseCellDecorator(host, {
    onOpenRelation: ({ title, href }) => {
      const internalId = workbenchDocIdFromHref(href)
      // 非站内链接（用户自己贴的外链）交回浏览器默认行为
      if (href && !internalId) return false
      void openRelationDoc(internalId, title)
    },
  })
  // 行详情统一走上游可编辑抽屉；上游没有删除入口，这里注入。
  stopPeekDelete = installPeekDetailDelete()
  // 「所属目标」改为只读下拉，只能选择没有所属目标的 to-do。
  stopPeekGoalSelect = installPeekGoalSelect()
  // 抽屉里改单元格不会触发工具条状态信号，自绘的 to-do / 甘特是快照，
  // 因此订阅文档变更，按帧合并后再取一次行数据。
  stopDbContentWatch = handle.onContentChange(() => {
    if (!dbController.value || dbContentFrame) return
    dbContentFrame = requestAnimationFrame(() => {
      dbContentFrame = 0
      const controller = dbController.value
      if (!controller) return
      todoRows.value = controller.todoRows()
      if (ganttOpen.value) {
        ganttRows.value = controller.ganttRows()
      }
    })
  })
}

/**
 * 确认「AI 新建目标」：先建决策文档并归档，再把目标与子事项写进事项表。
 *
 * 文档是这次决策的正本，失败即整体中止（此时事项也还没写，不会有孤儿行）；
 * 归档失败不回滚，只提示用户到文档页手动补归档。
 */
async function onGoalAIConfirm(payload: {
  goal: ItemCandidate
  tasks: ItemCandidate[]
  title: string
  markdown: string
}) {
  const controller = dbController.value
  if (!controller || goalAIApplying.value) return
  goalAIApplying.value = true
  try {
    const result = await applyGoalPlan(controller, payload)
    goalAIOpen.value = false
    MessagePlugin.success(t('workbench.goalAI.applied', { count: result.rows }))
    if (result.archiveFailed) {
      MessagePlugin.warning(t('workbench.goalAI.archiveFailed'))
    }
  } catch {
    MessagePlugin.error(t('workbench.goalAI.applyFailed'))
  } finally {
    goalAIApplying.value = false
  }
}

/**
 * 消费「识别事项」暂存（AI 路径与正文待办路径共用）。
 *
 * 列 id、列名与选项文案全部从控制器读真实配置：建库语言不同，
 * 「进行中 / 文档归档」的文案也不同，硬编码会写错值。任一步不成立就把暂存放回，
 * 等下一次状态更新（`onUpdate`）再试，不丢弃用户已确认的事项。
 */
async function applyPendingCollect(controller: DatabaseToolbarController) {
  // 数据视图还没渲染出来时先不动暂存：此时写入必然失败。
  if (!controller.state.ready) return
  const pending = workbenchStore.takePendingCollect()
  if (!pending) return
  // 暂存目标不是当前条目（例如用户先打开了别的文档）：放回，留给事项页消费。
  if (pending.itemId !== itemId.value) {
    workbenchStore.setPendingCollect(pending)
    return
  }
  const schema = controller.itemWriteSchema(pending.sourceTitle)
  if (!schema) {
    workbenchStore.setPendingCollect(pending)
    return
  }
  // 来源列：手动识别 / 归档自动抽取 / 正文待办，分别落到对应选项。
  schema.sourceLabel =
    pending.origin === 'todo'
      ? controller.sourceLabel('manual')
      : pending.origin === 'archive'
        ? controller.sourceLabel('archive')
        : controller.sourceLabel('ai')

  // 与表里已有行去重：同标题 + 同截止日视为同一件事，避免重复点一次就多一份。
  const { kept } = dedupeCandidates(pending.candidates, controller.existingFingerprints())
  if (!kept.length) {
    MessagePlugin.info(t('workbench.collect.aiNotFound'))
    return
  }
  // 关联文档只解析一次：命中现有文档就写成可点击引用，命中不了保持纯文本。
  const patch = buildItemPatch(await attachRelationLinks(kept, itemId.value), schema)
  const outcome = controller.applyAiPatch(patch, false)
  if (!outcome) {
    // 未绑定 / 只读 / 写入被拒：放回，避免静默丢掉这批事项。
    workbenchStore.setPendingCollect(pending)
    return
  }
  MessagePlugin.success(t('workbench.collect.applied', { count: outcome.rows }))
}

/** 后端候选行 → 弹窗可编辑的候选结构：保留 candidateId 供确认/忽略回写状态。 */
function mapArchiveCandidate(row: {
  id: string
  source_id: string
  source_title: string
  title: string
  due_date: string
  owner_name: string
  priority: string
  relation: string
  relation_href: string
  evidence: string
  confidence: number
}): ItemCandidate {
  return {
    title: row.title,
    due: row.due_date,
    owner: row.owner_name,
    priority: row.priority,
    relation: row.relation,
    relationHref: row.relation_href,
    evidence: row.evidence,
    confidence: row.confidence,
    candidateId: row.id,
    sourceId: row.source_id,
    sourceTitle: row.source_title,
  }
}

/** 手动打开候选弹窗（工具条入口 / 角标点击 / Toast 跳转）。 */
async function openCandidateDialog() {
  const controller = dbController.value
  if (!isDatabase.value || !controller?.state.ready) return
  try {
    const rows = await listArchiveItemCandidates('pending')
    candidateRows.value = rows.map(mapArchiveCandidate)
    if (!candidateRows.value.length) {
      candidateOpen.value = false
      await workbenchStore.fetchPendingCandidateCount()
      return
    }
    candidateOpen.value = true
  } catch {
    // 拉取失败不打扰用户；角标保留，下次进入事项页会重试。
  }
}

/**
 * 进入事项页时的自动提示：有未处理候选才弹，同一标签页会话只自动弹一次。
 * 关闭弹窗不改变角标：只有候选全部处理完才消失。
 */
async function maybePromptCandidates(controller: DatabaseToolbarController) {
  if (!isDatabase.value || !controller.state.ready) return
  if (workbenchStore.takeOpenCandidatesRequest()) {
    await openCandidateDialog()
    return
  }
  if (candidatePromptChecked) return
  candidatePromptChecked = true
  await workbenchStore.fetchPendingCandidateCount()
  if (!workbenchStore.pendingCandidateCount) return
  if (sessionStorage.getItem(CANDIDATE_PROMPT_SESSION_KEY) === '1') return
  sessionStorage.setItem(CANDIDATE_PROMPT_SESSION_KEY, '1')
  await openCandidateDialog()
}

/**
 * 确认归档候选：按来源文档分组写事项表，再回写候选状态。
 *
 * 写入与状态回写不是原子操作：中途失败时保留 pending 候选，
 * 下次确认会被事项表指纹去重拦住，不会产生重复行。
 */
async function onCandidateConfirm(picked: ItemCandidate[]) {
  const controller = dbController.value
  if (!controller || candidateApplying.value) return
  candidateApplying.value = true
  try {
    const { kept } = dedupeCandidates(picked, controller.existingFingerprints())
    const keptIds = new Set(kept.map((row) => row.candidateId).filter(Boolean))
    // 表内已存在的事项不再写入，并把对应候选标为忽略，避免每次进事项页都重复提示。
    const duplicateIds = picked
      .map((row) => row.candidateId)
      .filter((id): id is string => Boolean(id) && !keptIds.has(id))
    if (!kept.length) {
      try {
        if (duplicateIds.length) {
          await dismissArchiveItemCandidates(duplicateIds)
          await workbenchStore.fetchPendingCandidateCount()
        }
      } catch {
        // 去重记录失败不影响弹窗关闭，下次仍会被表内指纹拦住。
      }
      candidateRows.value = []
      candidateOpen.value = false
      MessagePlugin.info(t('workbench.candidates.allExisted'))
      return
    }

    // 按来源文档分组：来源列要写真实文档标题，不能把多篇文档混成一行。
    const groups = new Map<string, ItemCandidate[]>()
    for (const row of kept) {
      const key = row.sourceId || row.sourceTitle || 'unknown'
      const bucket = groups.get(key) ?? []
      bucket.push(row)
      groups.set(key, bucket)
    }

    const consumedIds: string[] = []
    const writtenRowIds: string[] = []
    // candidateId → 新行 id：applyAiPatch 的 rowIds 与本次写入顺序一致。
    const rowIdByCandidate = new Map<string, string>()
    for (const rows of groups.values()) {
      const schema = controller.itemWriteSchema(rows[0]?.sourceTitle)
      if (!schema) {
        MessagePlugin.warning(t('workbench.candidates.notReady'))
        return
      }
      schema.sourceLabel = controller.sourceLabel('archive')
      const patch = buildItemPatch(await attachRelationLinks(rows, itemId.value), schema)
      const outcome = controller.applyAiPatch(patch, false)
      if (!outcome) {
        MessagePlugin.warning(t('workbench.candidates.notReady'))
        return
      }
      outcome.rowIds.forEach((rowId, index) => {
        const candidateId = rows[index]?.candidateId
        if (!candidateId) return
        rowIdByCandidate.set(candidateId, rowId)
        consumedIds.push(candidateId)
        writtenRowIds.push(rowId)
      })
    }

    await consumeArchiveItemCandidates(
      kept
        .filter((row) => row.candidateId && rowIdByCandidate.has(row.candidateId))
        .map((row) => ({
          id: row.candidateId as string,
          row_id: rowIdByCandidate.get(row.candidateId as string) as string,
          title: row.title,
          due: row.due,
        })),
    )
    await workbenchStore.fetchPendingCandidateCount()
    candidateOpen.value = false
    candidateRows.value = []
    if (duplicateIds.length) {
      // 与写入解耦：即使去重记录失败，也不能影响已经落表的事项。
      try {
        await dismissArchiveItemCandidates(duplicateIds)
        await workbenchStore.fetchPendingCandidateCount()
        MessagePlugin.info(t('workbench.candidates.skipped', { count: duplicateIds.length }))
      } catch {
        // 忽略失败只影响下一次提示，不影响本次同步结果。
      }
    }
    // 撤销：删刚写入的行 + 候选退回 pending，与手动识别的反悔体验保持一致。
    NotifyPlugin.info({
      title: t('workbench.candidates.appliedTitle'),
      content: t('workbench.candidates.appliedContent', { count: writtenRowIds.length }),
      duration: 8000,
      closeBtn: true,
      footer: () =>
        h(
          't-button',
          {
            size: 'small',
            variant: 'text',
            onClick: async () => {
              const removed = controller.deleteRows(writtenRowIds)
              if (removed <= 0) return
              await reopenArchiveItemCandidates(consumedIds)
              await workbenchStore.fetchPendingCandidateCount()
              MessagePlugin.success(t('workbench.candidates.undone', { count: removed }))
            },
          },
          () => t('workbench.candidates.undo'),
        ),
    })
  } catch {
    MessagePlugin.error(t('workbench.candidates.applyFailed'))
  } finally {
    candidateApplying.value = false
  }
}

/** 忽略单条候选：记录 dismissed，后续重新归档不再提示同一件事。 */
async function onCandidateIgnore(candidate: ItemCandidate) {
  if (!candidate.candidateId) return
  try {
    const dismissed = await dismissArchiveItemCandidates([candidate.candidateId])
    if (dismissed > 0) {
      candidateRows.value = candidateRows.value.filter(
        (row) => row.candidateId !== candidate.candidateId,
      )
      await workbenchStore.fetchPendingCandidateCount()
    }
    if (!candidateRows.value.length) candidateOpen.value = false
  } catch {
    MessagePlugin.error(t('workbench.candidates.dismissFailed'))
  }
}

/** 全部忽略：用户明确表示这批候选都不需要。 */
async function onCandidateIgnoreAll() {
  const ids = candidateRows.value
    .map((row) => row.candidateId)
    .filter((id): id is string => Boolean(id))
  if (!ids.length) return
  try {
    await dismissArchiveItemCandidates(ids)
    await workbenchStore.fetchPendingCandidateCount()
    candidateRows.value = []
    candidateOpen.value = false
    MessagePlugin.success(t('workbench.candidates.dismissedAll', { count: ids.length }))
  } catch {
    MessagePlugin.error(t('workbench.candidates.dismissFailed'))
  }
}

/** 角标点击（跨组件事件）：事项页已就绪时直接打开弹窗。 */
function onOpenCandidatesEvent() {
  void openCandidateDialog()
}

/**
 * 打开事项表里的关联文档。
 *
 * 单元格带站内链接时直接按 id 跳转；只有纯文本（历史数据）时按标题精确匹配一次，
 * 匹配不到就提示，不做模糊跳转，避免把用户带到错误文档。
 */
async function openRelationDoc(inlineId: string, title: string) {
  const targetId = inlineId || (await resolveWorkbenchDocId(title, { excludeId: itemId.value }))
  if (!targetId) {
    MessagePlugin.warning(t('workbench.database.relationOpenFailed', { title }))
    return
  }
  // 指向自己时不跳转：这里本来就是目标文档，跳一次只会多一次保存与重载
  if (targetId === itemId.value) return
  void router.push({ name: 'workbenchItem', params: { itemId: targetId } })
}

/**
 * 删除事项的二次确认（上游行详情抽屉使用）。
 *
 * 删除不可逆，因此不直接执行；成功后调用 `onDeleted`，由各入口关闭自己的面板。
 */
function confirmDeleteRow(rowId: string, onDeleted: () => void) {
  const controller = dbController.value
  if (!controller) return
  const title = controller.rowDetail(rowId)?.title || t('workbench.item.untitled')
  const dialog = DialogPlugin({
    header: t('workbench.database.toolbar.deleteRow'),
    body: t('workbench.database.toolbar.deleteBody', { title }),
    theme: 'warning',
    confirmBtn: t('workbench.database.toolbar.deleteRow'),
    cancelBtn: t('workbench.database.toolbar.close'),
    onConfirm: () => {
      dialog.hide()
      const removed = controller.deleteRows([rowId])
      if (!removed) {
        MessagePlugin.warning(t('workbench.database.toolbar.deleteFailed'))
        return
      }
      onDeleted()
      MessagePlugin.success(t('workbench.database.toolbar.deleteDone'))
    },
    onClose: () => dialog.hide(),
  })
}

/**
 * 给上游行详情抽屉补删除入口。
 *
 * to-do 卡片、甘特条、表格「查看详情」、行菜单「展开行」、新建行都走上游
 * 自己的详情抽屉（center-peek，由 editor-popover.css 改造成右侧 352px 面板），
 * 上游没有删除入口，这里统一注入，避免只能编辑不能删。
 */
function installPeekDetailDelete(): () => void {
  const scan = () => {
    document.body.querySelectorAll('center-peek').forEach((peek) => {
      // 已注入（或上游重渲染后 footer 仍在）就跳过
      if (peek.querySelector(':scope > .wb-peek-footer')) return
      // 详情内容是 lit 渲染的，可能晚一两帧才挂上，短暂重试
      let frames = 0
      const tryInject = () => {
        if (!peek.isConnected) return
        const record = peek.querySelector('affine-data-view-record-detail') as
          | (HTMLElement & { rowId?: string; view?: { readonly$?: { value?: boolean } } })
          | null
        if (!record) {
          if (frames++ < 12) requestAnimationFrame(tryInject)
          return
        }
        // 只读时不提供删除入口
        if (record.view?.readonly$?.value) return
        const footer = document.createElement('div')
        footer.className = 'wb-peek-footer'
        const button = document.createElement('button')
        button.type = 'button'
        button.className = 'wb-peek-delete'
        button.textContent = t('workbench.database.toolbar.deleteRow')
        button.addEventListener('click', () => {
          // 面板内可上下切换行，点击时再读当前行，避免绑到已切换走的行
          const rowId = String(record.rowId ?? '')
          if (!rowId) return
          confirmDeleteRow(rowId, () => {
            // 上游没有关闭详情抽屉的公开 API，点它自己的关闭按钮等同用户关闭
            peek.querySelector<HTMLElement>('.close-modal')?.click()
          })
        })
        footer.appendChild(button)
        peek.appendChild(footer)
      }
      tryInject()
    })
  }
  // 抽屉挂在 body 上：只在新增节点是 center-peek（或其容器）时重扫，
  // 避免编辑器内部的频繁 DOM 变更也触发深查询。
  const observer = new MutationObserver((mutations) => {
    for (const mutation of mutations) {
      for (const node of mutation.addedNodes) {
        if (node.nodeType !== 1) continue
        const element = node as Element
        if (element.matches('center-peek') || element.firstElementChild?.matches('center-peek')) {
          scan()
          return
        }
      }
    }
  })
  observer.observe(document.body, { childList: true, subtree: true })
  scan()
  return () => observer.disconnect()
}

/**
 * 行详情抽屉里的「所属目标」改为只读下拉。
 *
 * 上游把富文本列渲染成可自由输入的编辑器，但所属目标必须来自现有事项，
 * 且只能选「没有所属目标的 to-do」。这里接管控件：阻止原生编辑，换成
 * <select>，「未设置」= 清空，其余选项由控制器实时计算；写入仍走同一个
 * dataSource，AI 新建目标与自绘表格的口径保持不变。
 */
function installPeekGoalSelect(): () => void {
  let frame = 0

  function decorate() {
    frame = 0
    const controller = dbController.value
    if (!controller) return
    document.body
      .querySelectorAll('center-peek affine-data-view-record-detail')
      .forEach((node) => {
        const record = node as HTMLElement & { rowId?: string }
        const rowId = String(record.rowId ?? '')
        if (!rowId) return
        const field = node.querySelector<HTMLElement>(
          `affine-data-view-record-field[data-column-id="${WORKBENCH_DB_COLUMNS.goal}"]`,
        )
        const content = field?.querySelector<HTMLElement>('.field-content')
        if (!field || !content) return

        const current = controller.todoGoalValue(rowId)
        const candidates = controller.todoGoalOptions(rowId)
        const signature = `${rowId}\u0000${current}\u0000${candidates.join('\u0001')}`
        const onlySelect =
          content.children.length === 1 &&
          content.firstElementChild?.classList.contains('wb-goal-select') === true
        if (content.dataset.wbGoalSig === signature && onlySelect) {
          // 上游重渲染可能把 classMap 写回原始类名，补齐标记（幂等，不产生循环）。
          content.classList.add('wb-goal-cell')
          content.classList.remove('empty')
          return
        }
        content.dataset.wbGoalSig = signature
        content.classList.add('wb-goal-cell')
        content.classList.remove('empty')

        const select = document.createElement('select')
        select.className = 'wb-goal-select'
        select.setAttribute('aria-label', field.querySelector('.filed-name')?.textContent?.trim() ?? '')
        const addOption = (value: string, label: string) => {
          const option = document.createElement('option')
          option.value = value
          option.textContent = label
          select.appendChild(option)
        }
        addOption('', t('workbench.database.goalUnset'))
        // 当前值不在候选里（历史数据/手动写入）时保留展示，避免错显成「未设置」。
        if (current && !candidates.includes(current)) addOption(current, current)
        for (const title of candidates) addOption(title, title)
        select.value = current
        // 阻止冒泡到上游 .field-content 的 click，否则会切进原生文本编辑态。
        select.addEventListener('click', (event) => event.stopPropagation())
        select.addEventListener('mousedown', (event) => event.stopPropagation())
        select.addEventListener('change', () => {
          const ok = dbController.value?.setTodoGoal(rowId, select.value) ?? false
          if (!ok) {
            select.value = current
            return
          }
          schedule()
        })
        content.replaceChildren(select)
      })
  }

  function schedule() {
    if (frame) return
    frame = requestAnimationFrame(decorate)
  }

  const observer = new MutationObserver(() => {
    if (document.body.querySelector('center-peek')) schedule()
  })
  observer.observe(document.body, {
    childList: true,
    subtree: true,
    attributes: true,
    attributeFilter: ['class'],
  })
  schedule()
  return () => {
    observer.disconnect()
    if (frame) cancelAnimationFrame(frame)
  }
}

function teardownDatabaseTools() {
  dbGeneration += 1
  stopEdgeFlip?.()
  stopEdgeFlip = null
  stopTextLocale?.()
  stopTextLocale = null
  stopCellDecorator?.()
  stopCellDecorator = null
  stopDbContentWatch?.()
  stopDbContentWatch = null
  if (dbContentFrame) {
    cancelAnimationFrame(dbContentFrame)
    dbContentFrame = 0
  }
  stopPeekDelete?.()
  stopPeekDelete = null
  stopPeekGoalSelect?.()
  stopPeekGoalSelect = null
  dbController.value?.destroy()
  dbController.value = null
  dbState.value = EMPTY_DATABASE_STATE
}

onBeforeUnmount(() => {
  window.removeEventListener(WB_NOTE_DETAIL_EVENT, openNoteDetail)
  window.removeEventListener('workbench:open-candidates', onOpenCandidatesEvent)
  // 待触发的自动同步直接丢弃：离开页面时 flush 与归档提交会互相抢 base_version，
  // 一旦 409 就变成「离开时报错」。下次进来徽标仍是「归档已过期」，手动点一下即可。
  if (autoSyncTimer) {
    clearTimeout(autoSyncTimer)
    autoSyncTimer = null
  }
  pageObserver?.disconnect()
  pageObserver = null
  if (relationTimer) {
    clearTimeout(relationTimer)
    relationTimer = null
  }
  // 未触发的封面截图直接丢弃：组件卸载后 host 已销毁，截图没有意义。
  cancelScheduledThumbnail()
  stopRelationWatch?.()
  stopRelationWatch = null
  teardownDatabaseTools()
  void session.flush()
  session.destroy()
})
</script>

<style lang="less" scoped>
.item-page {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--td-bg-color-container);
}

.item-head {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: var(--app-space-2) var(--app-space-4);
  border-bottom: 1px solid var(--td-component-stroke);
}

/* 顶栏打字机滚动开关：紧凑标签 + 小号开关，不抢标题与动作按钮空间 */
.typewriter-toggle {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex: none;
  padding: 0 var(--app-space-1);
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
  white-space: nowrap;
  cursor: pointer;
  user-select: none;
}

.title-input {
  min-width: 0;
  width: 320px;
  border: 1px solid transparent;
  border-radius: var(--app-radius-xs);
  padding: var(--app-space-1) var(--app-space-2);
  font-size: var(--app-text-lg);
  font-weight: 600;
  color: var(--td-text-color-primary);
  background: transparent;

  &:hover {
    border-color: var(--td-component-stroke);
  }

  &:focus {
    outline: none;
    border-color: var(--td-brand-color);
  }
}

.add-icon-btn {
  display: grid;
  place-items: center;
  width: 24px;
  height: 24px;
  flex: none;
  border-radius: var(--app-radius-xs);
  color: var(--td-text-color-placeholder);

  &:hover {
    background: var(--td-bg-color-container-hover);
    color: var(--td-text-color-primary);
  }
}

.item-icon {
  width: 24px;
  height: 24px;
  flex: none;
  display: grid;
  place-items: center;
  padding: 0;
  border: none;
  border-radius: var(--app-radius-xs);
  background: transparent;
  font-size: var(--app-text-lg);
  line-height: 1;
  cursor: pointer;

  &:hover {
    background: var(--td-bg-color-container-hover);
  }
}

/* emoji 选择面板：8 列固定格，选中有品牌色描边 */
.icon-picker {
  width: 264px;
  padding: var(--app-space-3);

  &-title {
    margin: 0 0 var(--app-space-2);
    font-size: var(--app-text-xs);
    color: var(--td-text-color-secondary);
  }

  &-grid {
    display: grid;
    grid-template-columns: repeat(8, 1fr);
    gap: var(--app-space-1);
  }

  &-option {
    display: grid;
    place-items: center;
    width: 28px;
    height: 28px;
    padding: 0;
    border: none;
    border-radius: var(--app-radius-xs);
    background: transparent;
    font-size: var(--app-text-lg);
    line-height: 1;
    cursor: pointer;

    &:hover {
      background: var(--td-bg-color-container-hover);
    }

    &.is-selected {
      background: var(--td-brand-color-light);
      box-shadow: inset 0 0 0 1px var(--td-brand-color);
    }
  }

  &-clear {
    width: 100%;
    margin-top: var(--app-space-2);
    padding: var(--app-space-1);
    border: none;
    border-radius: var(--app-radius-xs);
    background: transparent;
    font-size: var(--app-text-xs);
    color: var(--td-text-color-secondary);
    cursor: pointer;

    &:hover {
      background: var(--td-bg-color-container-hover);
      color: var(--td-text-color-primary);
    }
  }
}

.doc-info {
  display: flex;
  align-items: center;
  gap: var(--app-space-1);
  padding: 0 var(--app-space-4) var(--app-space-2);
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.doc-dot {
  color: var(--td-component-stroke);
}

.doc-visibility {
  display: inline-flex;
  align-items: center;
  gap: 3px;
}

.save-state {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);

  &.is-error,
  &.is-conflict {
    color: var(--td-error-color);
  }
}

.spacer {
  flex: 1;
}

/* 关联入口：有角标时带一个圆点数字，没有则只是一枚普通文字按钮 */
.relation-entry {
  display: inline-flex;
  align-items: center;
  gap: 4px;

  :deep(.t-button__text) {
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
}

.relation-badge {
  min-width: 16px;
  height: 16px;
  padding: 0 4px;
  border-radius: var(--app-radius-pill);
  background: #0052d9;
  color: #fff;
  font-size: 10px;
  line-height: 16px;
  text-align: center;
}

.item-error {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-3);
  font-size: var(--app-text-md);
  color: var(--td-text-color-placeholder);
}

.editor-host {
  position: relative;
  flex: 1;
  min-height: 0;
  overflow: hidden;
}

/**
 * To-do 数据库：从进入页面起就隐藏上游数据视图。
 * 不能等自绘板出现再隐藏（ready 之前会露出一帧旧表格，用户看到的就是闪一下旧样式）。
 */
.editor-host.is-db-page :deep(affine-data-view-renderer) {
  visibility: hidden;
}

.todo-board-layer {
  position: absolute;
  right: 0;
  bottom: 0;
  left: 0;
  z-index: 7;
  overflow-y: auto;
  padding: var(--app-space-5) var(--app-space-6) var(--app-space-8);
  background: var(--sop-paper);
}

/* To-do 顶栏动作（Teleport 进工作台顶栏）：AI 新建目标 + 新建 to-do */
.todo-acts {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  margin-left: auto;
}

/**
 * AI 侧栏展开时：编辑区让出右侧面板宽度，而不是被侧栏覆盖。
 * 宽度由 --workbench-ai-panel-width 统一控制，与 .pai-panel 保持同值。
 */
.editor-host {
  --workbench-ai-panel-width: 340px;
}

/**
 * 一键排版后的阅读版式（workbuddy-docx 版式规范的屏幕映射）。
 *
 * 只调 CSS 变量：标题字号按正文字号等比放大（em），行距 1.75；
 * 「回退排版」移除这个类即可复原，不写任何块属性。
 */
.editor-host.is-typeset {
  --affine-font-h-1: 1.6em;
  --affine-font-h-2: 1.35em;
  --affine-font-h-3: 1.15em;
  --affine-font-h-4: 1.05em;
  --affine-font-h-5: 1em;
  --affine-font-h-6: 0.95em;
  --affine-line-height: 1.75;
}

/**
 * 无限画布里的文档卡片边框（方案 B · 卡片浮层）。
 *
 * 只命中页面级 note（blocksuite.ts 打的 wb-doc-note 标记），画布上新建的
 * 便签继续沿用各自的笔记样式。edgeless-note-background 的 box-shadow 由
 * note 块属性内联写入，这里用 !important 覆盖成统一的 1px 描边 + 轻投影；
 * 描边颜色取文字主色做低透明度混合，深色主题自动翻成白色描边。
 * 编辑态交还上游（背景外扩 + activeShadow），避免丢掉编辑反馈。
 */
.editor-host :deep(affine-edgeless-note.wb-doc-note:not(:has(.edgeless-note-container[data-editing='true'])) edgeless-note-background) {
  box-shadow:
    0 0 0 1px color-mix(in srgb, var(--td-text-color-primary) 11%, transparent),
    0 1px 2px rgba(16, 24, 40, 0.05),
    0 16px 36px -20px rgba(16, 24, 40, 0.3) !important;
  transition: box-shadow 0.18s ease;
}

/* 悬停：描边加深一级，投影略微抬起 */
.editor-host :deep(affine-edgeless-note.wb-doc-note:hover:not(:has(.edgeless-note-container[data-editing='true'])) edgeless-note-background) {
  box-shadow:
    0 0 0 1px color-mix(in srgb, var(--td-text-color-primary) 22%, transparent),
    0 2px 4px rgba(16, 24, 40, 0.07),
    0 22px 44px -22px rgba(16, 24, 40, 0.38) !important;
}

/**
 * 画布文档卡片标题栏：图标 + 标题 + 详情入口（参考卡片式笔记版式）。
 *
 * 标题栏必须抬到 note 遮罩之上，否则点击会被遮罩拦截，
 * 既进不了详情，也拦不住画布的选择/编辑链路。
 */
.editor-host :deep(affine-edgeless-note.wb-doc-note edgeless-page-block-title) {
  position: relative;
  z-index: 2;
  display: block;
  margin: 0 0 12px;
  padding: 0 0 10px;
  border-bottom: 1px solid var(--td-component-stroke);
}

.editor-host :deep(affine-edgeless-note.wb-doc-note .wb-note-head) {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  color: var(--td-text-color-secondary);
  cursor: pointer;
  user-select: none;
}

.editor-host :deep(affine-edgeless-note.wb-doc-note .wb-note-head-icon) {
  display: inline-flex;
  flex: none;
  color: var(--td-text-color-placeholder);
}

.editor-host :deep(affine-edgeless-note.wb-doc-note .wb-note-head-title) {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.editor-host :deep(affine-edgeless-note.wb-doc-note .wb-note-head-detail) {
  display: inline-flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  border-radius: var(--app-radius-xs);
  color: var(--td-text-color-placeholder);
  cursor: pointer;

  &:hover {
    background: var(--td-bg-color-container-hover);
    color: var(--td-brand-color);
  }
}

.editor-host.is-ai-open .editor-mount {
  right: var(--workbench-ai-panel-width);
}

/* 覆盖层与挂载点共用同一套边界，坐标基准才对得上 */
.editor-host.is-ai-open .wrel-layer {
  right: var(--workbench-ai-panel-width);
}

.editor-mount {
  position: absolute;
  /* 格式工具条改为跟随选区的浮条后不再占位，正文直接用满整个编辑区 */
  inset: 0;
  overflow: hidden;
  transition: right var(--app-motion-base) ease;
}

/**
 * 文档页面模式才由挂载点承担纵向滚动。
 *
 * 挂载点同时是 BlockSuite 的 .affine-page-viewport / .affine-edgeless-viewport：
 * 页面模式需要滚动条，无限画布模式必须保持 hidden（画布自己处理平移缩放），
 * 所以这里按上游加的类名区分，不能把 overflow 全局改成 auto。
 */
.editor-mount.affine-page-viewport {
  overflow-x: hidden;
  overflow-y: auto;
}

/* 事项表格分页：浮在表格底部居中，不往 BlockSuite 内部插节点（会被 lit 重渲染清掉）。 */
.db-pager {
  position: absolute;
  left: 50%;
  bottom: 12px;
  transform: translateX(-50%);
  z-index: 6;
  padding: 4px 10px;
  border-radius: 10px;
  background: var(--td-bg-color-container);
  box-shadow: 0 4px 16px rgba(0, 0, 0, 0.08);
}

/* 深色主题：浅投影在暗底上几乎不可见，加深一档 */
:global(:root[theme-mode='dark']) .db-pager {
  box-shadow: 0 4px 16px rgba(0, 0, 0, 0.4);
}

/**
 * 独立数据库视图（§10.7.2）：只做视图层聚焦，不改 store、不换保存链路。
 *
 * 数据库条目的“页面”就是数据视图，默认就按聚焦视图渲染（见模板上的 is-db-focus），
 * 因此这里要把上游「文档页」的痕迹全部收掉，否则会看起来像“文档里嵌了一个表格”：
 *   - page 根容器默认 720px 居中 + 左右 24px 留白 → 表格只有半屏宽，列一多就横向滚动；
 *   - 数据库块自带 8px 内边距、圆角与白色卡片底、负外边距 → 呈现为文档内联块；
 *   - note 容器是流式块，需要保持块级铺满。
 * 读的是 CSS 变量 --affine-editor-width（page-root-block 与 doc-title 都消费它）。
 */
.editor-host.is-db-focus .editor-mount {
  --affine-editor-width: 100%;
  /* 页面级左右留白交给工作台统一给，避免表格比顶栏/工具条再右移 24px */
  --affine-editor-side-padding: 0;

  :deep(.affine-page-root),
  :deep(.affine-page-root-block-container) {
    max-width: none;
    padding-bottom: 0;
  }

  /* 视图边距由工作台统一给（与顶栏 / 工具条 16px 对齐），页面自身不再叠加留白 */
  :deep(.affine-page-viewport) {
    padding-inline: var(--app-space-4);
  }

  /* 去掉数据库块的卡片外观：变回铺满的视图容器，与原型「标题 → 视图 Tab → 表格」一致 */
  :deep(affine-database) {
    display: block;
    width: 100%;
    margin: 0;
    padding: 0;
    border-radius: 0;
    background: transparent;
  }

  /* 给底部悬浮的分页条留出空间，避免遮住最后一行 */
  :deep(.affine-database-table-container) {
    padding-bottom: 52px;
  }

  /**
   * 隐藏 note 里与数据库同级的空段落。
   *
   * 空白文档默认带一个空段落，数据库块之后上游也会补一个可输入的空行；
   * 数据库条目的“页面”只有数据视图，这两行空白会让页面看起来仍是文档。
   * 只作用于 note 的直接子块，数据库内部的行（在 affine-database 里）不受影响。
   */
  :deep(.affine-note-block-container > .affine-block-children-container > affine-paragraph) {
    display: none;
  }
}

.db-focus-back {
  position: absolute;
  top: var(--app-space-2);
  left: var(--app-space-2);
  z-index: 5;
  display: inline-flex;
  align-items: center;
  gap: 2px;
  height: 24px;
  padding: 0 var(--app-space-2);
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container);
  box-shadow: var(--td-shadow-1);
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
  cursor: pointer;

  &:hover {
    color: var(--td-text-color-primary);
  }
}

.editor-loading {
  position: absolute;
  inset: 0;
  display: grid;
  place-items: center;
  font-size: var(--app-text-md);
  color: var(--td-text-color-placeholder);
  background: var(--td-bg-color-container);
}

.ai-off-hint {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: var(--app-space-2) var(--app-space-4);
  border-top: 1px solid var(--td-component-stroke);
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}
</style>
