<template>
  <!-- Journals：主区编辑器 + 右侧月历面板（§9.13） -->
  <section class="journals">
    <div class="journals-main">
      <!-- 七日条在上、标题在下：与设计稿的阅读顺序一致（先选日期，再看当天手记） -->
      <JournalDateStrip
        :selected-date="selectedDate"
        :entries="store.journals"
        @select="selectDate"
        @step="stepWeek"
      />

      <!--
        手记动作统一收进工作台顶栏（设计稿 .top-acts）：
        顶栏在各模块之间复用，正文区因此不需要再压一条操作条。
      -->
      <Teleport to="[data-workbench-topbar-acts]">
        <div class="j-acts">
          <!-- 智能关联：与条目页画布同一套入口，发现结果只显示角标，绝不自动改画布 -->
          <t-button
            v-if="canShowRelations"
            variant="text"
            size="small"
            class="relation-entry"
            @click="relationsOpen = true"
          >
            <t-icon name="link" size="13px" />
            <span>{{ $t('workbench.relation.entry') }}</span>
            <span v-if="relationBadge > 0" class="j-act-n">{{ relationBadge }}</span>
          </t-button>
          <!-- 识别事项：抽取正文待办，预览确认后同步到「事项」库（AI 非必需） -->
          <t-button v-if="currentEntry && ready" variant="text" size="small" @click="openCollect">
            {{ $t('workbench.collect.entry') }}
          </t-button>
          <!-- 一键排版：AI 按语义分段 + 标题层级 / 首行缩进 / 行距；排版前的快照写在文档里，可一键回退 -->
          <t-button
            v-if="currentEntry && ready"
            variant="text"
            size="small"
            :disabled="formatting"
            @click="onFormatDoc"
          >
            {{ formatting ? $t('workbench.editor.formatDoc.running') : $t('workbench.editor.formatDoc.apply') }}
          </t-button>
          <t-button
            v-if="currentEntry && ready && formatActive"
            variant="text"
            size="small"
            :disabled="formatting"
            @click="onRevertFormat"
          >
            {{ $t('workbench.editor.formatDoc.revert') }}
          </t-button>
          <span class="j-acts-spacer" />
          <!-- 日历 / AI 开关：默认开启右侧面板，取消选中即收起并恢复整宽编辑区 -->
          <t-button
            variant="text"
            size="small"
            class="side-drawer-entry"
            :class="{ 'is-open': sideOpen }"
            :aria-pressed="sideOpen"
            :aria-label="$t('workbench.journals.panelSwitch')"
            @click="toggleSideDrawer"
          >
            <template #icon><t-icon name="calendar" size="13px" /></template>
            {{ $t('workbench.journals.panelEntry') }}
          </t-button>
          <div class="mode-switch" role="group" :aria-label="$t('workbench.journals.modeSwitch')">
            <button
              v-for="option in modeOptions"
              :key="option.value"
              type="button"
              :class="{ 'is-active': mode === option.value }"
              :aria-pressed="mode === option.value"
              :disabled="!currentEntry"
              @click="switchMode(option.value)"
            >
              <t-icon :name="option.icon" size="12px" />
              {{ $t(option.labelKey) }}
            </button>
          </div>
          <ArchiveBadge
            v-if="currentEntry"
            :status="currentEntry.archive_status"
            :archived-version="currentEntry.archived_version"
            @action="onArchiveAction"
          />
        </div>
      </Teleport>

      <!-- 标题区：标题可直接改，下面一行只放状态与标签，与设计稿 .j-head 一致 -->
      <header v-if="currentEntry" class="j-head">
        <div class="j-title">
          <input
            v-if="mode === 'page'"
            class="j-title-input"
            :value="titleDraft"
            :placeholder="defaultTitle"
            :aria-label="t('workbench.journals.doc.titleLabel')"
            spellcheck="false"
            @input="onTitleInput"
            @blur="commitTitle"
            @keydown.enter.prevent="onTitleEnter"
            @keydown.esc="onTitleEscape"
          />
          <span v-if="mode === 'page'" class="j-title-hint">
            {{ t('workbench.journals.doc.titleHint') }}
          </span>
        </div>
        <div class="j-chips">
          <span class="j-chip j-chip-state">
            <i />
            {{ saveLabel }}<template v-if="updatedLabel"> · {{ updatedLabel }}</template>
          </span>
          <span class="j-chip">{{ t('workbench.journals.doc.words', { count: wordCount }) }}</span>
          <span class="j-chip">
            <t-icon name="lock-on" size="10px" />
            {{ visibilityLabel }}
          </span>
          <!-- 系统标签：点击即切换当前手记的标签，选中态用苔绿点提示 -->
          <button
            v-for="tag in systemTags"
            :key="tag.id"
            class="j-chip j-chip-toggle"
            :class="{ 'is-on': hasItemTag(tag) }"
            type="button"
            :aria-pressed="hasItemTag(tag)"
            @click="toggleSystemTag(tag)"
          >
            <i v-if="hasItemTag(tag)" />
            {{ tag.name }}
          </button>
          <!-- 非系统标签：已挂在当前手记上，选中态与系统标签一致（苔绿浅底 + 圆点） -->
          <span v-for="tag in extraTags" :key="tag.id" class="j-chip j-chip-tag">
            <i />
            {{ tag.name }}
          </span>
          <!-- 添加按钮：打开标签弹窗，勾选已有标签或新建后与当前手记关联 -->
          <button
            class="j-chip j-chip-add"
            type="button"
            :title="t('workbench.tags.title')"
            :aria-label="t('workbench.tags.title')"
            @click="tagsOpen = true"
          >
            <t-icon name="add" size="12px" />
          </button>
        </div>
      </header>

      <div v-if="loadError" class="j-error">
        <t-icon name="error-circle" size="18px" />
        <span>{{ $t('workbench.editor.loadFailed') }}</span>
        <t-button size="small" variant="outline" @click="reloadDay">{{ $t('workbench.journals.retry') }}</t-button>
      </div>

      <div v-else-if="!currentEntry" class="j-empty">
        <div class="je-icon"><t-icon name="calendar" size="24px" /></div>
        <p class="je-date">{{ dateLabel(selectedDate) }}</p>
        <h2>{{ dayEntries.length ? $t('workbench.journals.pickOne', { count: dayEntries.length }) : $t('workbench.journals.emptyTitle') }}</h2>
        <p class="je-hint">{{ dayEntries.length ? $t('workbench.journals.pickHint') : $t('workbench.journals.emptyHint') }}</p>
        <t-button
          v-for="entry in dayEntries"
          :key="entry.id"
          class="je-choice"
          variant="outline"
          block
          @click="openEntry(entry.id)"
        >
          <template #icon><t-icon name="file" size="14px" /></template>
          {{ entry.title }}
        </t-button>
        <t-button v-if="dayEntries.length === 0" theme="primary" @click="createJournal">
          <template #icon><t-icon name="add" /></template>
          {{ $t('workbench.journals.new') }}
        </t-button>
      </div>

      <div v-else class="j-doc">
        <!-- 纸面顶栏：保存态 + 更新时间/字数，与设计稿 .sheet__bar 同规格 -->
        <div class="j-sheet-bar">
          <span class="j-sheet-state">
            <t-icon name="check" size="11px" />
            {{ saveLabel }}
          </span>
          <span v-if="updatedLabel" class="j-sheet-meta">
            {{ t('workbench.journals.doc.updated', { time: updatedLabel }) }}
          </span>
        </div>
        <div class="j-editor" :class="{ 'is-typeset': formatActive }">
          <div
            ref="hostRef"
            class="j-mount"
            :class="[
              { 'is-hidden': !ready, 'is-scrolling': editorScrolling },
              mode === 'page' ? 'affine-page-viewport' : 'affine-edgeless-viewport',
            ]"
            @scroll.passive="onEditorScroll"
          />
          <div v-if="!ready" class="j-loading">{{ $t('workbench.editor.loading') }}</div>

          <!--
            关联卡片文字层：画布上只建了空 frame，文字在这里画。
            定位基准与画布视口一致，必须放在 .j-editor 内、盖住 .j-mount。
          -->
          <RelationCardLayer
            v-if="showRelationLayer"
            :cards="relationState?.cards ?? []"
            :rects="relationRects"
            :view="relationView"
            @open="openRelatedItem"
          />

          <!--
            空白页起始区（参考 AFFiNE 空白文档）：开始（以 AI / 模板 / 无界）→ 双向链接，贴在编辑区底部。
            信息块已移到文档标题下方，这里不再重复；用户开始输入或套用模板后整块消失。
          -->
          <div v-if="showBlankStart" class="j-blank">
            <div class="jb-inner jb-body">
              <div class="jb-start">
                <span class="jb-start-label">{{ t('workbench.journals.blank.start') }}</span>
                <button v-if="canUseAI" class="jb-chip" type="button" @click="openAiPanel">
                  {{ t('workbench.journals.blank.withAi') }}
                  <t-icon name="star" size="12px" />
                </button>
                <button v-if="templateEnabled" class="jb-chip" type="button" @click="openTemplatePicker">
                  {{ t('workbench.journals.blank.template') }}
                  <t-icon name="bulb" size="12px" />
                </button>
                <button class="jb-chip" type="button" @click="switchMode('edgeless')">
                  {{ t('workbench.journals.blank.edgeless') }}
                  <t-icon name="artboard" size="12px" />
                </button>
              </div>

              <div class="jb-links">
                <span>{{ t('workbench.journals.blank.backlinks') }}</span>
                <button class="jb-show" type="button" @click="backlinksOpen = true">
                  {{ t('workbench.journals.blank.show') }}
                </button>
              </div>
            </div>
          </div>

          <!-- Page AI：与条目页共用同一条流式管线，开合由右侧面板的标签控制 -->
          <PageAILayer
            v-if="ready && canUseAI && currentEntry"
            ref="aiLayer"
            :adapter="aiAdapter"
            :item-id="currentItemId"
            :editable="true"
            :agent-id="aiPrefs.defaultAgentId"
            :confirm-insert="aiPrefs.confirmInsert"
            :initial-open="false"
            :show-launcher="false"
            :panel-target="aiHostRef"
            @panel-change="onAiPanelChange"
          />

          <!-- 模板选择器：只在空白页由「模板」模块打开；关闭只是取消套用，不动当天条目 -->
          <TemplatePicker
            v-if="pickerOpen"
            @apply="onTemplateApply"
            @blank="closeTemplatePicker"
            @cancel="closeTemplatePicker"
          />
        </div>

        <!-- 纸面底栏：字数与阅读时长，和设计稿 .sheet__foot 对齐 -->
        <div class="j-sheet-foot">
          <span>
            {{ t('workbench.journals.doc.words', { count: wordCount }) }} ·
            {{ t('workbench.journals.doc.reading', { minutes: readingMinutes }) }}
          </span>
        </div>
      </div>
    </div>

    <!--
      右侧抽屉：日历 / AI 共用一个可收起的面板。
      展开时作为正常栏位参与布局，顶栏与星期条随之压缩，不遮挡正文与底部信息；
      收起时宽度归零、移出布局（保留 DOM，AI 面板挂载点不会丢）。
    -->
    <aside class="j-side" :class="{ 'is-open': sideOpen }" :aria-hidden="!sideOpen">
      <div class="j-side-head">
        <div class="j-side-tabs" role="tablist" :aria-label="t('workbench.journals.panelSwitch')">
          <button
            class="j-side-tab"
            type="button"
            role="tab"
            :aria-selected="sideTab === 'calendar'"
            :class="{ 'is-active': sideTab === 'calendar' }"
            @click="selectSide('calendar')"
          >
            <t-icon name="calendar" size="14px" />
            {{ t('workbench.journals.tabCalendar') }}
          </button>
          <button
            class="j-side-tab"
            type="button"
            role="tab"
            :aria-selected="sideTab === 'ai'"
            :class="{ 'is-active': sideTab === 'ai' }"
            :disabled="!canUseAI || !currentEntry"
            @click="selectSide('ai')"
          >
            <t-icon name="star" size="14px" />
            {{ t('workbench.journals.tabAi') }}
          </button>
        </div>
        <button
          class="j-side-close"
          type="button"
          :aria-label="t('workbench.journals.closePanel')"
          :title="t('workbench.journals.closePanel')"
          @click="closeSideDrawer"
        >
          <t-icon name="close" size="15px" />
        </button>
      </div>
      <div class="j-side-body">
        <JournalMonthPanel
          v-if="sideTab === 'calendar'"
          :month="store.journalsMonth"
          :selected-date="selectedDate"
          :selected-item-id="currentItemId"
          :entries="store.journals"
          :truncated="store.journalsTruncated"
          @select="selectDate"
          @month-step="stepMonth"
          @open="openEntry"
          @create="createJournal"
          @move="onMoveEntry"
          @delete="onDeleteEntry"
        />
        <!-- AI 面板的 Teleport 容器：始终在 DOM 中，切换时只控制显隐 -->
        <div v-show="sideTab === 'ai'" ref="aiHostRef" class="j-ai-host" />
      </div>
    </aside>

    <!-- 反向链接：空白页「展示」入口 -->
    <BacklinksDialog v-model:visible="backlinksOpen" :item-id="currentItemId" />

    <!-- 标签弹窗：与事项详情共用同一组件，勾选即生效 -->
    <ItemTagDialog v-model:visible="tagsOpen" :item-id="currentItemId" @changed="onTagsChanged" />

    <!-- 画布文档卡片详情：点击卡片标题栏打开，只读预览全文（与条目页一致） -->
    <NoteDetailDrawer
      v-if="currentEntry"
      :open="noteDrawerOpen"
      :title="noteDetailTitle"
      :markdown="noteDetailMarkdown"
      :word-count="wordCount"
      :updated-label="updatedLabel"
      @close="noteDrawerOpen = false"
    />

    <!-- 智能关联（P3）：召回结果预览勾选 → 写入锚点 / 引用卡片 / 连线 -->
    <CanvasRelationsDialog
      v-if="currentEntry"
      v-model:visible="relationsOpen"
      :item-id="currentItemId"
      :agent-id="aiPrefs.defaultAgentId"
      :applied-item-ids="appliedRelationIds"
      :ignored-item-ids="relationState?.ignoredItemIds ?? []"
      :apply="applyRelationsFromAI"
      @applied="onRelationsApplied"
      @ignored="onRelationsIgnored"
    />

    <!-- 识别事项：AI 识别（不可用时降级为正文待办规则路径）→ 预览勾选 → 确认后同步到「事项」库 -->
    <CollectDialog
      v-model:visible="collectOpen"
      :candidates="collectCandidates"
      :loading="collectLoading"
      :origin="collectOrigin"
      @confirm="onCollectConfirm"
    />
  </section>
</template>

<script setup lang="ts">
/**
 * Journals 页面（路线 1）。
 *
 * 三段状态：selectedDate（日期选择）、currentItemId（同日多篇区分）、
 * journalsMonth（月历浏览月，单独翻页不切正文）。
 * 日期与月份只传 YYYY-MM-DD / YYYY-MM 字符串，不做时区换算。
 */
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
import ArchiveBadge from './components/ArchiveBadge.vue'
import JournalDateStrip from './components/JournalDateStrip.vue'
import JournalMonthPanel from './components/JournalMonthPanel.vue'
import PageAILayer from './components/PageAILayer.vue'
import TemplatePicker from './components/TemplatePicker.vue'
import BacklinksDialog from './components/BacklinksDialog.vue'
import ItemTagDialog from './components/ItemTagDialog.vue'
import NoteDetailDrawer from './components/NoteDetailDrawer.vue'
import CanvasRelationsDialog from './components/CanvasRelationsDialog.vue'
import RelationCardLayer from './components/RelationCardLayer.vue'
import CollectDialog from './components/CollectDialog.vue'
import {
  createArchive,
  getWorkbenchItem,
  listWorkbenchItemTags,
  refreshArchive,
  requestItemCandidates,
  requestWorkbenchRelations,
  setWorkbenchItemTags,
  updateWorkbenchItem,
  workbenchErrorCode,
  WORKBENCH_ERROR,
  type WorkbenchRelation,
} from '@/api/workbench'
import { ensureSystemTags, isSystemTag } from '@/workbench/system-tags'
import { useWorkbenchStore } from '@/stores/workbench'
import { applyDocFormat, collectAiSegmentTargets, readDocFormatState, revertDocFormat, type DocFormatState } from '@/workbench/editor/doc-format'
import { requestAISegments } from '@/workbench/ai/format-doc-ai'
import { useEditorSession } from '@/workbench/editor/use-editor-session'
import { useAutoHideScroll } from '@/composables/useAutoHideScroll'
import { WB_NOTE_DETAIL_EVENT, noteCardTitle } from '@/workbench/editor/note-events'
import { createPageAIAdapter, type PageAIAdapterOptions } from '@/workbench/ai/editor-adapter'
import { useWorkbenchPrefs } from '@/workbench/use-workbench-prefs'
import { useArchiveItemSync } from '@/workbench/use-archive-item-sync'
import { type ArchiveBadgeAction } from '@/workbench/archive-status'
import { groupByDate } from '@/workbench/journals/month-cells'
import { addDays, currentMonth, formatJournalTitle, shiftMonth, todayISO } from '@/workbench/journals/date-only'
import { dedupeCandidates, type ItemCandidate, type ItemCandidateOrigin } from '@/workbench/ai/item-candidates'
import type { RelationCardState, RelationRect, RelationsState } from '@/workbench/editor/canvas-relations'
import type { CanvasViewState, EditorMode } from '@/workbench/editor/blocksuite'
import type { PreparedTemplateSnapshot } from '@/workbench/templates/apply'
import type { TemplateCardItem } from '@/workbench/templates/picker'
import type { WorkbenchItem, WorkbenchTag } from '@/types/workbench'

const props = defineProps<{ date?: string }>()

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const store = useWorkbenchStore()
const { stageAfterArchive, notifyRecognized } = useArchiveItemSync()

const selectedDate = ref(props.date || todayISO())
const currentItemId = ref(String(route.query.itemId ?? ''))
const currentEntry = ref<WorkbenchItem | null>(null)
const mode = ref<EditorMode>('page')
const loadError = ref(false)
const hostRef = ref<HTMLElement | null>(null)
/** 正文滚动状态：驱动编辑区滚动条自动显隐 */
const { scrolling: editorScrolling, onScroll: onEditorScroll } = useAutoHideScroll()

const session = useEditorSession({
  itemId: currentItemId,
  host: hostRef,
  item: currentEntry,
  mode,
  onConflict: () => openConflictDialog(),
})
const { ready, baseVersion, saveState } = session

// ---- 一键排版 / 回退 ----
// 与条目页同一套实现：状态存在 Y.Doc 里，视图只负责决定按钮与阅读版式。
const formatState = shallowRef<DocFormatState | null>(null)
const formatActive = computed(() => formatState.value?.active === true)
/** 排版在飞（可能包含 AI 语义分段），按钮据此显示进度并防重复点击 */
const formatting = ref(false)

function refreshFormatState() {
  const handle = session.editor.value
  formatState.value = handle?.doc ? readDocFormatState(handle.doc.spaceDoc) : null
}

/** 切换 Journal / 重载都会重建编辑器，就绪后重新读一次排版状态。 */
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
        itemId: currentItemId.value,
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
    // AI 等待期间可能切换了 Journal/重建了编辑器：旧实例上不能再写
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

// ---- 空白页起始区与右侧面板（参考 AFFiNE 空白文档） ----
const { aiPrefs } = useWorkbenchPrefs()
const templateEnabled = computed(() => store.features.templates)
/** AI 同时受个人偏好与发布门禁控制 */
const canUseAI = computed(() => aiPrefs.value.enabled && store.features.ai)

/** 右侧面板当前标签：日历 / AI */
const sideTab = ref<'calendar' | 'ai'>('calendar')
/** 右侧抽屉是否展开：默认展开日历，收起后把宽度还给编辑区 */
const sideOpen = ref(true)
const aiLayer = ref<InstanceType<typeof PageAILayer> | null>(null)
/** AI 面板的 Teleport 容器：始终在 DOM 中，保证切换时不会丢挂载点 */
const aiHostRef = ref<HTMLElement | null>(null)

const pickerOpen = ref(false)
const backlinksOpen = ref(false)

// ---- 文档标题 + 信息栏 ----
/** 新建 Journal 的默认标题：当天日期，清空标题时也回落到它 */
const defaultTitle = computed(() => formatJournalTitle(selectedDate.value))
/** 标题输入草稿：只有在提交时才写回服务端，避免逐字触发保存 */
const titleDraft = ref('')

/** 标题与条目不同步时（切 Journal / 外部改名）用服务端值覆盖草稿。 */
watch(
  () => currentEntry.value?.title,
  (value) => {
    titleDraft.value = value ?? ''
  },
  { immediate: true },
)

function onTitleInput(event: Event) {
  titleDraft.value = (event.target as HTMLInputElement).value
}

function onTitleEnter(event: KeyboardEvent) {
  ;(event.target as HTMLInputElement).blur()
}

/** Esc 放弃本次输入，恢复为条目当前标题。 */
function onTitleEscape() {
  titleDraft.value = currentEntry.value?.title ?? ''
}

/**
 * 提交标题。
 *
 * 空值回落到当天日期而不是空串：后端只校验非空，留空会得到一篇无标题文档。
 * 与条目页共用 updateWorkbenchItem({ title })，成功后同步月历条目与画布卡片标题。
 */
async function commitTitle() {
  const entry = currentEntry.value
  if (!entry) return
  const id = entry.id
  const next = titleDraft.value.trim() || defaultTitle.value
  titleDraft.value = next
  if (next === entry.title) return
  try {
    const updated = await updateWorkbenchItem(id, { title: next })
    // 请求期间可能已切到别的 Journal：只更新月历行，不回写当前正文的条目
    const row = store.journals.find((item) => item.id === id)
    if (row) row.title = updated.title
    if (currentItemId.value === id) currentEntry.value = { ...entry, ...updated }
  } catch {
    if (currentItemId.value === id) titleDraft.value = entry.title
    MessagePlugin.error(t('workbench.item.renameFailed'))
  }
}

/** 条目标签：详情接口不带 tags，切条目后单独拉一次 */
const itemTags = ref<WorkbenchTag[]>([])
/** 标签弹窗开关 */
const tagsOpen = ref(false)

/** 弹窗内增删标签后重新拉取当前条目标签，让标题下方胶囊同步 */
function onTagsChanged() {
  void loadItemTags(currentItemId.value)
}
/** 系统标签（工作 / 生活）：标题下方以胶囊呈现，点击即切换。 */
const systemTags = ref<WorkbenchTag[]>([])
/** 非系统标签：只做展示，不参与切换 */
const extraTags = computed(() => {
  const systemIds = new Set(systemTags.value.map((tag) => tag.id))
  return itemTags.value.filter((tag) => !systemIds.has(tag.id))
})

/** 可见性徽标：条目当前只有 private / workspace 两种 */
const visibilityLabel = computed(() =>
  currentEntry.value?.visibility === 'workspace'
    ? t('workbench.journals.doc.workspaceVisible')
    : t('workbench.journals.doc.private'),
)

// ---- 画布文档卡片详情（右侧抽屉） ----
const noteDrawerOpen = ref(false)
/** 打开时快照一次正文投影，避免抽屉开着时内容变化导致预览跳动 */
const noteDetailMarkdown = ref('')
const noteDetailTitle = computed(() => currentEntry.value?.title ?? '')

/** 画布卡片标题栏点击 → 打开只读详情抽屉（由 blocksuite 的卡片配置派发事件）。 */
function openNoteDetail() {
  noteDetailMarkdown.value = session.markdown()
  noteDrawerOpen.value = true
}

/** 画布卡片标题栏与日记标题保持一致（两份数据源，改标题后立即同步）。 */
watch(
  noteDetailTitle,
  (value) => {
    noteCardTitle.value = value
  },
  { immediate: true },
)

// ---- 智能关联（P3）：与条目页画布完全同一套逻辑 ----
// 三份状态各自独立：落盘卡片与忽略历史（Y.Doc）、frame 实时位置、视图矩阵。
const relationsOpen = ref(false)
const relationState = shallowRef<RelationsState | null>(null)
const relationRects = shallowRef<Map<string, RelationRect>>(new Map())
const relationView = shallowRef<CanvasViewState | null>(null)
/** 自动扫描到的待处理条数：只做角标提示，绝不自动写画布 */
const relationBadge = ref(0)
/** 当前编辑器的内容/视口订阅取消函数；编辑器重建时重绑 */
let stopRelationWatch: (() => void) | null = null

/** 只在无限画布、有 AI 时出现入口（日记条目不会是数据库） */
const canShowRelations = computed(
  () => mode.value === 'edgeless' && canUseAI.value && ready.value,
)

/** 覆盖层只在画布形态渲染：Page 形态没有坐标可用。 */
const showRelationLayer = computed(
  () => mode.value === 'edgeless' && (relationState.value?.cards.length ?? 0) > 0,
)

/** 已落盘卡片对应的条目 id：召回时排除，避免推荐重复。 */
const appliedRelationIds = computed(
  () => relationState.value?.cards.map((card: RelationCardState) => card.itemId) ?? [],
)

/** 重读落盘状态与 frame 位置，并清理已被用户删掉 frame 的失效记录。 */
function refreshRelationState() {
  const handle = session.editor.value
  if (!handle) return
  const state = handle.readRelations()
  const rects = handle.readRelationRects(state?.cards ?? [])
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

/** 一次性修复早期占位锚点布局：每个编辑器实例最多跑一次。 */
let relationsMigrated = false

function migrateLegacyRelations() {
  const handle = session.editor.value
  const state = relationState.value
  if (!handle || !state || relationsMigrated) return
  if (!state.anchorFrameId || !state.cards.length) return
  relationsMigrated = true
  const outcome = handle.applyRelations({ prevAnchorId: state.anchorFrameId, existing: state.cards, relations: [] })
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

/** 点开关联卡片：跳到目标条目，并把「要定位的那句原文」带在 query 上。 */
function openRelatedItem(card: RelationCardState) {
  if (!card.itemId) return
  const query = card.targetQuote ? { locate: card.targetQuote } : {}
  void router.push({ name: 'workbenchItem', params: { itemId: card.itemId }, query })
}

/** 打开画布后延迟自动发现一次（5s），只亮角标、不落盘。 */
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
      item_id: currentItemId.value,
      agent_id: aiPrefs.value.defaultAgentId || undefined,
      exclude_item_ids: exclude,
    })
    relationBadge.value = result.relations.filter((relation) => relation.strength === 'strong').length
  } catch {
    relationBadge.value = 0
  }
}

// ---- 识别事项：AI 识别（不可用时降级为正文待办规则路径） ----
const collectOpen = ref(false)
const collectCandidates = ref<ItemCandidate[]>([])
const collectLoading = ref(false)
const collectOrigin = ref<ItemCandidateOrigin>('ai')

async function openCollect() {
  collectOrigin.value = canUseAI.value ? 'ai' : 'todo'
  collectCandidates.value = []
  collectOpen.value = true
  const markdown = session.markdown()
  if (canUseAI.value && markdown.trim()) {
    collectLoading.value = true
    try {
      const result = await requestItemCandidates({
        item_id: currentItemId.value,
        markdown,
        agent_id: aiPrefs.value.defaultAgentId || undefined,
        source_title: noteDetailTitle.value,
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

async function onCollectConfirm(picked: ItemCandidate[]) {
  if (picked.length === 0) return
  collectOpen.value = false
  try {
    await session.flush()
    const things = await store.ensureThingsItem()
    store.setPendingCollect({
      itemId: things.id,
      candidates: picked,
      origin: collectOrigin.value,
      sourceTitle: noteDetailTitle.value,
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
 * 当前编辑区是否真的为空。
 *
 * 不能只看 snapshot_version：空白文档只要保存过一次版本号就 > 0，
 * 但正文和标题仍然是空的，此时仍应显示起始区。
 */
function isEditorBlank(): boolean {
  const editorStore = session.editor.value?.store
  if (!editorStore) return false
  const title = editorStore.root?.props?.title?.toString?.() ?? ''
  if (title.trim()) return false
  return session.markdown().trim() === ''
}

/** saveState / ready / 切换条目都会带来内容变化，作为空白判定的重算信号 */
const blankDoc = computed(() => {
  void saveState.value
  void ready.value
  void currentItemId.value
  void mode.value
  return ready.value && Boolean(currentEntry.value) && isEditorBlank()
})

/** 只有「空白 + 文档形态 + 未在选模板」才显示起始区 */
const showBlankStart = computed(() => blankDoc.value && mode.value === 'page' && !pickerOpen.value)

/** 信息区的更新时间：优先本次落盘时间，其次条目 updated_at */
const updatedLabel = computed(() => {
  const stamp =
    session.savedAt.value ??
    (currentEntry.value?.updated_at ? Date.parse(currentEntry.value.updated_at) : Number.NaN)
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
  const day = sameDay
    ? ''
    : `${t('workbench.journals.dateLabel', { month: at.getMonth() + 1, day: at.getDate() })} `
  return `${day}${hh}:${mm}`
})

const wordCount = computed(() => {
  // 正文变化只通过保存状态体现：显式读取作为依赖，避免首次渲染后不再刷新。
  // 用 savedAt（真正落盘的那一刻）而不是 saveState：后者每轮保存要变三次，
  // 同一篇正文会被完整投影三遍，正好压在用户继续打字的时刻。
  void session.savedAt.value
  void ready.value
  return session.markdownCount()
})

/** 阅读时长：按每分钟 300 字估算，最少 1 分钟。 */
const readingMinutes = computed(() => Math.max(1, Math.round(wordCount.value / 300)))

const aiAdapterOptions: PageAIAdapterOptions = {
  handle: () => session.editor.value,
  itemId: () => currentItemId.value,
  host: () => hostRef.value,
}
const aiAdapter = () => (canUseAI.value ? createPageAIAdapter(aiAdapterOptions) : null)

/** 右侧标签切换：AI 面板停靠到抽屉，切换时同步开合 */
function selectSide(tab: 'calendar' | 'ai') {
  if (tab === 'ai' && (!canUseAI.value || !currentEntry.value)) return
  sideOpen.value = true
  if (sideTab.value === tab) {
    if (tab === 'ai') void nextTick(() => aiLayer.value?.openPanel())
    return
  }
  sideTab.value = tab
  if (tab === 'ai') {
    void nextTick(() => aiLayer.value?.openPanel())
    return
  }
  aiLayer.value?.closePanel()
}

/** 顶栏按钮：开合右侧抽屉；打开时沿用上次标签 */
function toggleSideDrawer() {
  if (sideOpen.value) {
    closeSideDrawer()
    return
  }
  sideOpen.value = true
  if (sideTab.value === 'ai' && canUseAI.value && currentEntry.value) {
    void nextTick(() => aiLayer.value?.openPanel())
    return
  }
  sideTab.value = 'calendar'
  aiLayer.value?.closePanel()
}

/** 收起抽屉：同时关掉 AI 面板，避免下次打开时状态残留 */
function closeSideDrawer() {
  sideOpen.value = false
  if (sideTab.value === 'ai') sideTab.value = 'calendar'
  aiLayer.value?.closePanel()
}

/** 空白页「以 AI」：直接打开右侧抽屉的 AI 标签 */
function openAiPanel() {
  if (!canUseAI.value || !currentEntry.value) return
  sideOpen.value = true
  sideTab.value = 'ai'
  void nextTick(() => aiLayer.value?.openPanel())
}

/**
 * AI 面板开合与右侧标签同步。
 *
 * 面板也可能被编辑区内的浮动工具条 / 问答命令打开，此时标签要跟着切到 AI，
 * 否则日历和 AI 会同时占住右侧；关闭时再回到日历。
 */
function onAiPanelChange(open: boolean) {
  if (open) {
    // 浮动工具条 / 问答命令打开 AI 时，抽屉也要跟着展开
    sideOpen.value = true
    sideTab.value = 'ai'
    return
  }
  if (sideTab.value === 'ai') sideTab.value = 'calendar'
}

/**
 * 标签先于编辑器就绪时（点击「AI」时还在挂载），
 * 等 PageAILayer 真正渲染出来再打开侧栏，避免标签亮着但面板没开。
 * 抽屉收起时不主动打开 AI，关闭动作由 closeSideDrawer 统一处理。
 */
watch(
  [sideTab, sideOpen, ready, currentItemId],
  () => {
    if (!sideOpen.value || sideTab.value !== 'ai') return
    void nextTick(() => aiLayer.value?.openPanel())
  },
  { flush: 'post' },
)

/** 空白页「模板」：只对仍为空的文档开放 */
function openTemplatePicker() {
  if (!templateEnabled.value || !showBlankStart.value) return
  pickerOpen.value = true
}

function closeTemplatePicker() {
  pickerOpen.value = false
}

/**
 * 套用模板：与条目页同一条路径（替换资产块 → 用快照建 session）。
 * 模板套用后文档不再为空，起始区立即收起。
 */
async function onTemplateApply(snapshot: PreparedTemplateSnapshot, card: TemplateCardItem) {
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
  if (currentEntry.value) {
    currentEntry.value = {
      ...currentEntry.value,
      snapshot_version: Math.max(1, currentEntry.value.snapshot_version),
    }
  }
  const name = card.nameKey ? t(card.nameKey) : card.name
  MessagePlugin.success(t('workbench.templates.applied', { name }))
}

/** 保存状态文案与条目页保持同一套（§9.7）：草稿暂存不等于归档。 */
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

const modeOptions = [
  { value: 'page' as const, icon: 'file', labelKey: 'workbench.journals.mode.page' },
  { value: 'edgeless' as const, icon: 'artboard', labelKey: 'workbench.journals.mode.edgeless' },
] as const

const grouped = computed(() => groupByDate(store.journals))
const dayEntries = computed(() => grouped.value.get(selectedDate.value) ?? [])

function dateLabel(date: string): string {
  return t('workbench.journals.dateLabel', {
    month: Number(date.slice(5, 7)),
    day: Number(date.slice(8, 10)),
  })
}

/** 拉当月月历；失败只提示一次，面板保持上一次数据。 */
async function loadMonth(month: string) {
  try {
    await store.fetchJournals(month)
  } catch {
    MessagePlugin.error(t('workbench.list.loadFailed'))
  }
}

/**
 * 切换选中日（§9.13.1）。
 *
 * 先收敛草稿：保存失败或冲突就留在原日期，避免把未落盘的改动带丢。
 * 再用 replace 更新路由，避免在浏览器历史里堆出一串日期。
 */
async function selectDate(date: string) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date)) return
  if (date === selectedDate.value && currentItemId.value) return
  if (!(await convergeDraft())) return
  selectedDate.value = date
  if (!date.startsWith(store.journalsMonth)) {
    await loadMonth(date.slice(0, 7))
  }
  await resolveDay(date)
}

/**
 * 收敛当前草稿：flush 后仍处于冲突/失败则中止导航。
 *
 * 只有可靠落盘的改动才允许切换日期或条目（§9.7、§9.13.1）。
 */
async function convergeDraft(): Promise<boolean> {
  if (!currentItemId.value) return true
  try {
    await session.flush()
  } catch {
    MessagePlugin.warning(t('workbench.journals.flushFailed'))
    return false
  }
  if (!session.canLeave()) {
    MessagePlugin.warning(t('workbench.journals.flushFailed'))
    return false
  }
  return true
}

/** 选中日确定后决定打开哪一篇：0 条空态、1 条直开、多条不擅自选（§9.13.4）。 */
async function resolveDay(date: string) {
  const rows = groupByDate(store.journals).get(date) ?? []
  const keep = rows.find((row) => row.id === currentItemId.value)
  // ?itemId= 恢复时正文可能还没挂载：命中条目但无 currentEntry 仍需加载一次。
  if (keep && currentEntry.value) return
  if (keep) {
    await openEntry(keep.id)
    return
  }
  if (rows.length === 1) {
    await openEntry(rows[0].id)
    return
  }
  currentItemId.value = ''
  currentEntry.value = null
  session.destroy()
  if (sideTab.value === 'ai') sideTab.value = 'calendar'
  await syncQuery()
}

async function openEntry(id: string) {
  if (id === currentItemId.value && currentEntry.value) return
  if (!(await convergeDraft())) return
  const entry = store.journals.find((row) => row.id === id)
  if (entry) selectedDate.value = entry.journal_date
  currentItemId.value = id
  loadError.value = false
  try {
    const item = await getWorkbenchItem(id)
    // 详情接口不填归档状态：月历批量字段才是权威口径（§8.3），这里合并进来，
    // 避免已归档的 Journal 顶栏误显示“未归档”。
    currentEntry.value = entry
      ? {
          ...item,
          archive_status: entry.archive_status,
          archived_version: entry.archived_version,
        }
      : item
    mode.value = ((entry?.current_mode ?? item.current_mode) ?? 'page') as EditorMode
    session.destroy()
    await nextTick()
    await session.mount()
    // 新建的空白 Journal（快照版本仍为 0）打开后自动聚焦首行，光标默认可见（与条目页一致）
    if (item.snapshot_version === 0) void session.focusFirstLine()
    void loadItemTags(id)
  } catch (error) {
    loadError.value = workbenchErrorCode(error) !== WORKBENCH_ERROR.notFound
    currentEntry.value = null
  }
  await syncQuery()
}

/**
 * 拉条目标签。
 *
 * 详情接口不带 tags，信息栏收起态要展示标签就得单独请求一次；
 * 失败只静默降级为空列表，不影响正文与信息栏其它字段。
 */
async function loadItemTags(id: string) {
  if (!id) {
    itemTags.value = []
    return
  }
  // 条目标签与系统标签并行获取，互不阻塞；系统标签首次使用会自动补建
  const [mine, systems] = await Promise.allSettled([listWorkbenchItemTags(id), ensureSystemTags()])
  // 请求期间可能已切到别的 Journal：只接受当前条目的结果
  if (currentItemId.value !== id) return
  itemTags.value = mine.status === 'fulfilled' ? mine.value : []
  if (systems.status === 'fulfilled') {
    systemTags.value = systems.value.filter(isSystemTag)
  }
}

function hasItemTag(tag: WorkbenchTag): boolean {
  return itemTags.value.some((row) => row.id === tag.id)
}

/**
 * 切换系统标签：乐观更新，失败回滚。
 * 保留条目已有的其他标签，只增删目标标签。
 */
async function toggleSystemTag(tag: WorkbenchTag) {
  if (!currentEntry.value) return
  const previous = itemTags.value
  const selected = hasItemTag(tag)
  const nextIds = selected
    ? previous.filter((row) => row.id !== tag.id).map((row) => row.id)
    : [...previous.map((row) => row.id), tag.id]
  itemTags.value = selected
    ? previous.filter((row) => row.id !== tag.id)
    : [...previous, tag]
  try {
    itemTags.value = await setWorkbenchItemTags(currentItemId.value, nextIds)
  } catch {
    itemTags.value = previous
    MessagePlugin.error(t('workbench.tags.failed'))
  }
}

/** 形态切换只重建视图层，不动 Y.Doc，也不产生新版本（§7.10）。 */
async function switchMode(next: EditorMode) {
  if (mode.value === next || !currentEntry.value) return
  mode.value = next
  session.editor.value?.setMode(next)
  try {
    const updated = await updateWorkbenchItem(currentItemId.value, { current_mode: next })
    currentEntry.value = updated
    const entry = store.journals.find((row) => row.id === updated.id)
    if (entry) entry.current_mode = next
  } catch {
    // 形态写回失败只影响下次打开的默认形态，不阻断当前编辑。
  }
}

async function createJournal() {
  try {
    const item = await store.createJournal(selectedDate.value)
    await loadMonth(selectedDate.value.slice(0, 7))
    await openEntry(item.id)
  } catch {
    MessagePlugin.error(t('workbench.journals.createFailed'))
  }
}

async function stepWeek(delta: number) {
  await selectDate(addDays(selectedDate.value, delta))
}

async function stepMonth(delta: number) {
  // 只翻月历，不切选中日与正文
  await loadMonth(shiftMonth(store.journalsMonth, delta))
}

/**
 * 拖拽改期：乐观更新 → 失败真回滚并 toast（§9.13.5）。
 * 只写 workbench_items.journal_date，不碰 Y.Doc 与归档。
 */
async function onMoveEntry(payload: { id: string; date: string }) {
  const entry = store.journals.find((row) => row.id === payload.id)
  if (!entry || entry.journal_date === payload.date) return
  const previous = entry.journal_date
  entry.journal_date = payload.date
  try {
    await store.setJournalDate(payload.id, payload.date)
    if (payload.id === currentItemId.value) selectedDate.value = payload.date
    // 拖到别的月份时当前月数据已过期，重拉一次保持月格与列表一致
    if (payload.date.slice(0, 7) !== store.journalsMonth) {
      await loadMonth(store.journalsMonth)
    }
  } catch {
    entry.journal_date = previous
    MessagePlugin.error(t('workbench.journals.moveFailed'))
  }
}

/**
 * 日历列表删除：移入回收站（不删已归档知识）。
 *
 * 删除当前打开的 Journal 前先 flush，避免保存队列在删除后又把内容写回；
 * 删除后从本地月历移除并重拉当月，若删的是当前条目则按当天剩余条目重新收敛。
 */
function onDeleteEntry(id: string) {
  const entry = store.journals.find((row) => row.id === id)
  if (!entry) return
  const dialog = DialogPlugin.confirm({
    header: t('workbench.journals.deleteTitle'),
    body: t('workbench.journals.deleteBody', { title: entry.title }),
    theme: 'warning',
    confirmBtn: t('workbench.journals.deleteConfirm'),
    onConfirm: async () => {
      const isCurrent = currentItemId.value === id
      if (isCurrent) {
        // 删除前尽量把草稿落盘；失败也不阻塞删除（条目即将进入回收站）
        try {
          await session.flush()
        } catch {
          // 忽略：删除后正文不再需要保存
        }
      }
      try {
        await store.trashItem(id)
        // 月历与当天列表都读 store.journals，先本地移除避免闪一下旧数据
        store.journals = store.journals.filter((row) => row.id !== id)
        if (isCurrent) {
          currentItemId.value = ''
          currentEntry.value = null
          session.destroy()
          await resolveDay(selectedDate.value)
        }
        void loadMonth(store.journalsMonth).catch(() => undefined)
        MessagePlugin.success(t('workbench.journals.deleted'))
        dialog.hide()
      } catch {
        MessagePlugin.error(t('workbench.journals.deleteFailed'))
      }
    },
  })
}

async function onArchiveAction(action: ArchiveBadgeAction) {
  if (!currentEntry.value || action === 'none' || action === 'progress') return
  const markdown = session.markdown()
  if (!markdown.trim()) {
    MessagePlugin.warning(t('workbench.archive.status.none'))
    return
  }
  const payload = {
    source_type: 'item' as const,
    source_id: currentItemId.value,
    base_version: baseVersion.value,
    markdown,
  }
  try {
    if (action === 'create' || action === 'recreate') await createArchive(payload)
    else await refreshArchive(payload)
    // 归档后乐观刷新当天条目，再重拉当前月一次（§9.13.2）
    await loadMonth(store.journalsMonth)
    const rows = groupByDate(store.journals).get(selectedDate.value) ?? []
    const refreshed = rows.find((row) => row.id === currentItemId.value)
    if (refreshed && currentEntry.value) {
      currentEntry.value = {
        ...currentEntry.value,
        archive_status: refreshed.archive_status,
        archived_version: refreshed.archived_version,
      }
    }
    MessagePlugin.success(t('workbench.archive.action.create'))
    // 归档成功后异步识别正文里的待办：与条目页保持一致，失败不影响归档。
    scheduleItemSync(markdown, refreshed?.archived_version ?? 0)
  } catch (error) {
    if (workbenchErrorCode(error) === WORKBENCH_ERROR.archiveStale) {
      MessagePlugin.warning(t('workbench.archive.status.stale'))
      return
    }
    MessagePlugin.error(t('workbench.editor.saveError'))
  }
}

/**
 * 归档后把正文里的安排识别为「待确认候选」。
 *
 * 只在 AI 可用时执行；识别与写候选池都在后台进行，
 * 失败只影响本次识别，不回滚归档，也不向用户弹错误。
 */
function scheduleItemSync(markdown: string, sourceVersion: number) {
  void (async () => {
    const recognized = await stageAfterArchive({
      sourceId: currentItemId.value,
      sourceTitle: noteDetailTitle.value,
      sourceVersion: Math.max(0, sourceVersion),
      markdown,
    })
    await notifyRecognized(recognized)
  })()
}

function openConflictDialog() {
  const dialog = DialogPlugin({
    header: t('workbench.editor.saveDraftConflict'),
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
  })
}

async function reloadDay() {
  loadError.value = false
  await loadMonth(store.journalsMonth)
  if (currentItemId.value) await openEntry(currentItemId.value)
}

/** 路由同步：稳定 ID 写进 ?itemId=，刷新后能恢复同一条（§9.13.1）。 */
async function syncQuery() {
  const query: Record<string, string> = {}
  if (currentItemId.value) query.itemId = currentItemId.value
  await router.replace({
    name: 'workbenchJournalDay',
    params: { date: selectedDate.value },
    query,
  })
}

watch(
  () => props.date,
  (next) => {
    if (!next || next === selectedDate.value) return
    void selectDate(next)
  },
)

/** 切到空态（同日多条不擅自选）时把标签一并清掉，避免信息栏残留上一篇的标签 */
watch(currentItemId, (id) => {
  if (!id) itemTags.value = []
})

/**
 * 关联覆盖层的三路订阅（与条目页一致）。
 *
 * 编辑器重建（切换条目/版本恢复/冲突重载/切模板）后旧 handle 已失效，
 * 必须重新绑定，否则覆盖层停在旧视图上。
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

    refreshRelationState()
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

/** 切回无限画布时补一次刷新：Page 形态下 frame 位置可能已被改过。 */
watch(
  () => mode.value,
  (next) => {
    if (next !== 'edgeless') {
      relationRects.value = new Map()
      return
    }
    refreshRelationState()
    scheduleRelationScan()
  },
  { flush: 'post' },
)

onMounted(() => {
  window.addEventListener(WB_NOTE_DETAIL_EVENT, openNoteDetail)
})

onBeforeUnmount(() => {
  window.removeEventListener(WB_NOTE_DETAIL_EVENT, openNoteDetail)
  if (relationTimer) {
    clearTimeout(relationTimer)
    relationTimer = null
  }
  stopRelationWatch?.()
  stopRelationWatch = null
  noteCardTitle.value = ''
  void session.flush()
  session.destroy()
})

// 首屏：先拉当前月，再按路由选中的日期收敛（月与日各一次请求）。
void (async () => {
  const month = selectedDate.value.slice(0, 7) || currentMonth()
  await loadMonth(month)
  await resolveDay(selectedDate.value)
})()
</script>

<style lang="less" scoped>
@import '@/components/css/auto-hide-scrollbar.less';

.journals {
  flex: 1;
  min-height: 0;
  display: flex;
  gap: var(--app-space-4);
  /* 页面级留白：七日条 / 标题 / 纸面 / 右侧栏共用同一圈内边距（设计稿 .page） */
  padding: var(--app-space-3) var(--app-space-5) var(--app-space-4);
  position: relative;
  background: var(--sop-paper);
}

.journals-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  background: var(--sop-paper);
}

/* 标题区：衬线大标题 + 一行状态胶囊（设计稿 .j-head） */
.j-head {
  flex: none;
  padding: 2px 0 6px;
  margin-bottom: var(--app-space-3);
}

.j-title {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

/* 标题可直接改：悬停出现虚线下划线，聚焦时换成苔绿细线 */
.j-title-input {
  flex: 0 1 auto;
  width: 14em;
  min-width: 8em;
  padding-bottom: 2px;
  border: 0;
  border-bottom: 1px dashed transparent;
  background: transparent;
  font-family: var(--sop-serif);
  font-size: var(--app-text-4xl);
  font-weight: 600;
  letter-spacing: 0.02em;
  color: var(--sop-ink);
  outline: 0;
  transition: border-color var(--app-motion-fast) ease;

  &:hover { border-bottom-color: var(--sop-line-2); }
  &:focus { border-bottom-color: color-mix(in srgb, var(--sop-moss) 45%, transparent); }
}

.j-title-hint {
  font-size: var(--app-text-2xs);
  letter-spacing: 0.02em;
  color: var(--sop-line-2);
}

/* 状态与标签胶囊：与设计稿 .chip 同规格 */
.j-chips {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--app-space-2);
  margin-top: var(--app-space-3);
}

.j-chip {
  flex: none;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 22px;
  padding: 0 9px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-pill);
  background: var(--sop-card);
  font-size: var(--app-text-2xs);
  color: var(--sop-ink-2);
  white-space: nowrap;
}

.j-chip i {
  width: 5px;
  height: 5px;
  border-radius: var(--app-radius-pill);
  background: var(--sop-moss);
}

.j-chip-state { color: var(--sop-moss); }

/* 系统标签：未选中只有描边，选中后苔绿浅底 + 圆点 */
.j-chip-toggle {
  cursor: pointer;
  color: var(--sop-muted);
  transition:
    border-color var(--app-motion-fast) ease,
    color var(--app-motion-fast) ease;

  &:hover {
    border-color: var(--sop-line-2);
    color: var(--sop-ink-2);
  }

  &.is-on {
    border-color: color-mix(in srgb, var(--sop-moss) 25%, transparent);
    background: var(--sop-moss-tint);
    color: var(--sop-moss);
  }
}

/* 自定义标签的选中态：与系统标签选中态（苔绿浅底 + 苔绿文字 + 圆点）同规格 */
.j-chip-tag {
  border-color: color-mix(in srgb, var(--sop-moss) 25%, transparent);
  background: var(--sop-moss-tint);
  color: var(--sop-moss);
}

/* 标签添加按钮：与胶囊等高，悬停用品牌苔绿提示可点 */
.j-chip-add {
  padding: 0 6px;
  cursor: pointer;
  color: var(--sop-muted);
  transition:
    border-color var(--app-motion-fast) ease,
    color var(--app-motion-fast) ease,
    background var(--app-motion-fast) ease;

  &:hover {
    border-color: var(--sop-moss);
    background: var(--sop-moss-tint);
    color: var(--sop-moss);
  }
}

/* 手记动作：Teleport 到工作台顶栏，左组动作 + 右侧视图/归档 */
.j-acts {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 2px;
}

.j-acts-spacer { flex: 1; }

.j-act-n {
  min-width: 15px;
  height: 15px;
  padding: 0 4px;
  border-radius: var(--app-radius-pill);
  background: var(--sop-moss-tint);
  color: var(--sop-moss);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  line-height: 15px;
  text-align: center;
}

.spacer {
  flex: 1;
}

.mode-switch {
  display: flex;
  align-items: center;
  gap: 2px;
  padding: 2px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-sm);
  background: var(--sop-card);

  button {
    display: flex;
    align-items: center;
    gap: 4px;
    height: 23px;
    padding: 0 var(--app-space-2);
    border-radius: var(--app-radius-xs);
    font-size: var(--app-text-2xs);
    color: var(--sop-muted);

    &.is-active {
      background: var(--sop-moss-tint);
      color: var(--sop-moss);
    }

    &:disabled {
      opacity: 0.5;
    }
  }
}

/* ===== 文档标题 + 信息栏 + 编辑区（自上而下：标题 → 信息栏 → 正文） ===== */
.j-doc {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  /*
   * 不再有常驻格式工具条带子：格式条改为跟随选区的浮动条（见 toolbar.ts）。
   * 这里仍把条目页沿用的占位变量归零，避免 AI 条、关联卡片层等按 52px 偏移。
   */
  --workbench-format-bar-height: 0px;
  /* 纸面：独立的会话卡片，与设计稿 .sheet 一致（不做 overflow 裁切，避免浮层被切） */
  margin: 0;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-card);
  box-shadow: var(--sop-shadow-panel);
}

/* 纸面顶栏：保存态在左，更新时间与字数在右 */
.j-sheet-bar {
  flex: none;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: 8px 14px;
  border-bottom: 1px solid var(--sop-line);
}

.j-sheet-state {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.06em;
  color: var(--sop-moss);
}

.j-sheet-meta {
  margin-left: auto;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.04em;
  color: var(--sop-muted);
}

/* 纸面底栏：字数与阅读时长 */
.j-sheet-foot {
  flex: none;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 16px;
  border-top: 1px solid var(--sop-line);
  background: var(--sop-card);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.04em;
  color: var(--sop-muted);
}

.j-editor {
  position: relative;
  flex: 1;
  min-height: 0;
  overflow: hidden;
}

/* 一键排版后的阅读版式：与条目页同一组变量，回退时移除类名即复原 */
.j-editor.is-typeset {
  --affine-font-h-1: 1.6em;
  --affine-font-h-2: 1.35em;
  --affine-font-h-3: 1.15em;
  --affine-font-h-4: 1.05em;
  --affine-font-h-5: 1em;
  --affine-font-h-6: 0.95em;
  --affine-line-height: 1.75;
}

.j-mount {
  position: absolute;
  inset: 0;
  overflow: hidden;

  &.is-hidden {
    visibility: hidden;
  }
}

/* 与条目页一致：只有文档页面模式由挂载点滚动，无限画布保持 hidden */
.j-mount.affine-page-viewport {
  overflow-x: hidden;
  overflow-y: auto;
  /* 滚动条静止时完全透明，滚动中才显形（见 auto-hide-scrollbar.less） */
  .auto-hide-scrollbar();
}

/* 顶栏「日历 / AI」开关：默认选中（浅绿底 + 品牌色），取消选中恢复普通文字按钮 */
.side-drawer-entry {
  border-radius: var(--app-radius-xs);

  &.is-open {
    background: var(--sop-moss-tint);
    color: var(--sop-moss);
  }
}

/* ===== 右侧栏：顶部切换标签 + 关闭按钮 + 日历 / AI 面板 ===== */
.j-side {
  flex: none;
  width: 296px;
  max-width: 92vw;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
  overflow: hidden;
  background: transparent;
  transition: width var(--app-motion-base) ease;

  /* 收起：宽度归零并移出布局，编辑区 / 顶栏 / 星期条重新铺满（保留 DOM 以免丢 AI 挂载点） */
  &:not(.is-open) {
    width: 0;
    visibility: hidden;
    transition: width var(--app-motion-base) ease, visibility 0s linear var(--app-motion-base);
  }
}

/* 日历 / AI 切换：独立小纸卡，与下方月历卡之间留 12px（设计稿 .rail-tabs） */
.j-side-head {
  flex: none;
  box-sizing: border-box;
  min-width: 296px;
  display: flex;
  align-items: center;
  padding: 3px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-md);
  background: var(--sop-card);
}

.j-side-tabs {
  flex: 1;
  min-width: 0;
  display: flex;
  gap: 2px;
}

.j-side-close {
  flex: none;
  width: 28px;
  height: 28px;
  margin-right: var(--app-space-2);
  display: grid;
  place-items: center;
  border-radius: var(--app-radius-sm);
  color: var(--sop-muted);

  &:hover {
    background: var(--sop-surface-soft);
    color: var(--sop-ink);
  }
}

.j-side-tab {
  flex: 1;
  height: 27px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  border-radius: var(--app-radius-sm);
  font-size: var(--app-text-xs);
  color: var(--sop-muted);
  cursor: pointer;

  &:hover:not(:disabled) {
    background: var(--sop-surface-soft);
    color: var(--sop-ink);
  }

  &.is-active {
    background: var(--sop-moss-tint);
    color: var(--sop-moss);
  }

  &:disabled {
    cursor: default;
    opacity: 0.45;
  }
}

.j-side-body {
  flex: 1;
  min-width: 296px;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
}

/* AI 面板由 PageAILayer Teleport 进来，铺满右侧栏剩余高度 */
.j-ai-host {
  flex: 1;
  min-height: 0;
  display: flex;
}

/* ===== 空白页起始区（开始 / 双向链接，贴在编辑区底部；信息块已上移） ===== */
.j-blank {
  position: absolute;
  /* 工具条带子已移到标题之上，编辑区内不再需要让位 */
  inset: 0;
  z-index: 4;
  display: flex;
  flex-direction: column;
  pointer-events: none;
}

.jb-inner {
  width: min(var(--affine-editor-width, 720px), calc(100% - 48px));
  margin: 0 auto;
  padding: 0 24px;
  pointer-events: none;
}

.jb-body {
  /* 开始 / 双向链接整体贴底，顶部留给正文书写 */
  margin-top: auto;
  margin-bottom: 24px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.jb-start {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 0;
  border-bottom: 1px solid var(--sop-line);
}

.jb-start-label {
  margin-right: 4px;
  font-size: var(--app-text-sm);
  color: var(--sop-ink);
}

.jb-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 26px;
  padding: 0 10px;
  border-radius: var(--app-radius-pill, 999px);
  background: var(--sop-surface-soft);
  font-size: var(--app-text-xs);
  color: var(--sop-ink);
  cursor: pointer;
  pointer-events: auto;

  :deep(.t-icon) {
    color: var(--sop-moss);
  }

  &:hover {
    background: var(--sop-surface-soft-hover);
  }
}

.jb-links {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 0;
  border-bottom: 1px solid var(--sop-line);
  font-size: var(--app-text-sm);
  color: var(--sop-ink);
}

.jb-show {
  height: 24px;
  padding: 0 10px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-pill, 999px);
  font-size: var(--app-text-2xs);
  color: var(--sop-ink-2);
  cursor: pointer;
  pointer-events: auto;

  &:hover {
    border-color: var(--sop-moss);
    color: var(--sop-moss);
  }
}

.j-loading {
  position: absolute;
  inset: 0;
  display: grid;
  place-items: center;
  font-size: var(--app-text-md);
  color: var(--sop-muted);
}

.j-empty {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-3);
  padding: var(--app-space-6);
  text-align: center;
}

.je-icon {
  width: 54px;
  height: 54px;
  display: grid;
  place-items: center;
  border-radius: var(--app-radius-lg);
  background: var(--sop-moss-tint);
  color: var(--sop-moss);
}

.je-date {
  margin: 0;
  font-size: var(--app-text-sm);
  color: var(--sop-muted);
}

.j-empty h2 {
  margin: 0;
  font-size: var(--app-text-xl);
  font-weight: 600;
  color: var(--sop-ink);
}

.je-hint {
  margin: 0 0 var(--app-space-2);
  font-size: var(--app-text-sm);
  color: var(--sop-ink-2);
}

.je-choice {
  max-width: 320px;
}

.j-error {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-3);
  font-size: var(--app-text-md);
  color: var(--sop-muted);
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

/**
 * 无限画布里的文档卡片样式（与条目页画布保持一致）。
 *
 * 只命中页面级 note（blocksuite.ts 打的 wb-doc-note 标记），
 * 画布上新建的便签继续沿用各自的笔记样式。
 */
.j-editor :deep(affine-edgeless-note.wb-doc-note:not(:has(.edgeless-note-container[data-editing='true'])) edgeless-note-background) {
  box-shadow:
    0 0 0 1px color-mix(in srgb, var(--sop-ink) 11%, transparent),
    0 1px 2px rgba(16, 24, 40, 0.05),
    0 16px 36px -20px rgba(16, 24, 40, 0.3) !important;
  transition: box-shadow 0.18s ease;
}

.j-editor :deep(affine-edgeless-note.wb-doc-note:hover:not(:has(.edgeless-note-container[data-editing='true'])) edgeless-note-background) {
  box-shadow:
    0 0 0 1px color-mix(in srgb, var(--sop-ink) 22%, transparent),
    0 2px 4px rgba(16, 24, 40, 0.07),
    0 22px 44px -22px rgba(16, 24, 40, 0.38) !important;
}

/* 卡片标题栏：图标 + 标题 + 详情入口；必须抬到 note 遮罩之上才可点击 */
.j-editor :deep(affine-edgeless-note.wb-doc-note edgeless-page-block-title) {
  position: relative;
  z-index: 2;
  display: block;
  margin: 0 0 12px;
  padding: 0 0 10px;
  border-bottom: 1px solid var(--sop-line);
}

.j-editor :deep(affine-edgeless-note.wb-doc-note .wb-note-head) {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  color: var(--sop-ink-2);
  cursor: pointer;
  user-select: none;
}

.j-editor :deep(affine-edgeless-note.wb-doc-note .wb-note-head-icon) {
  display: inline-flex;
  flex: none;
  color: var(--sop-muted);
}

.j-editor :deep(affine-edgeless-note.wb-doc-note .wb-note-head-title) {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--sop-ink);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.j-editor :deep(affine-edgeless-note.wb-doc-note .wb-note-head-detail) {
  display: inline-flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  border-radius: var(--app-radius-xs);
  color: var(--sop-muted);
  cursor: pointer;

  &:hover {
    background: var(--sop-surface-soft);
    color: var(--sop-moss);
  }
}
</style>
