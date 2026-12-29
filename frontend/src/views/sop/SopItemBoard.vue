<template>
  <div class="sop-items">
    <div class="sop-items-page">
      <!-- 开篇：事项态势。KPI 数字只读，点击即按该档执行进展筛选（再点一次取消） -->
      <section class="sop-brief sop-rise">
        <div class="sop-brief-main">
          <div class="sop-eyebrow">
            <i class="sop-pulse" />SOP · {{ $t('sop.shell.tabItems') }}
          </div>
          <h1 class="sop-brief-title"><em>{{ stats.total }}</em> {{ $t('sop.items.statTotal') }}</h1>
          <!-- 副句只报当前批量派发口径，内容取项目配置，不写死 -->
          <p class="sop-brief-sub">{{ bulkFreqText }} · {{ bulkRecentText }}</p>
          <div class="sop-chips">
            <span class="sop-chip" :title="store.currentProject?.description || $t('sop.settings.noDesc')">
              {{ store.currentProject?.code || '··' }} · {{ store.currentProject?.name || $t('sop.project.none') }}
            </span>
            <!-- 知识库 chip 可点：已删除时给出明确提示，点一下直接去项目配置重新绑定 -->
            <button
              type="button"
              class="sop-chip sop-chip--act"
              :class="{ 'is-warn': kbMissing }"
              :title="kbMissing ? $t('sop.settings.kbDeleted') : $t('sop.settings.statKb')"
              @click="openProjectKbSettings"
            >
              {{ $t('sop.settings.statKb') }} · {{ kbName }}
            </button>
            <!-- 默认 SOP chip 可点：未配置（含模板已失效）时提示并直达项目配置选择 -->
            <button
              type="button"
              class="sop-chip sop-chip--act sop-chip--ghost"
              :class="{ 'is-warn': !defaultTemplateReady }"
              :title="
                defaultTemplateReady
                  ? $t('sop.items.defaultSop', { name: defaultTemplateName })
                  : $t('sop.items.defaultSopUnsetHint')
              "
              @click="openProjectDefaultSopSettings"
            >
              {{
                defaultTemplateReady
                  ? $t('sop.items.defaultSop', { name: defaultTemplateName })
                  : $t('sop.items.defaultSopUnset')
              }}
            </button>
          </div>
        </div>

        <!-- 六格马赛克：总量 + 五档执行进展，与统计同一份 stats -->
        <div class="sop-stats">
          <button
            type="button"
            class="sop-stat"
            :class="{ on: !filter.exec }"
            :title="$t('sop.items.statAllHint')"
            @click="pickExec('')"
          >
            <span class="sop-stat-k"><i class="k-total" />{{ $t('sop.items.statTotal') }}</span>
            <span class="sop-stat-v">{{ stats.total }}</span>
          </button>
          <button
            v-for="state in EXEC_STATES"
            :key="state"
            type="button"
            class="sop-stat"
            :class="[`is-${state}`, { on: filter.exec === state }]"
            :title="$t('sop.items.statCellHint', { label: EXEC_STATE_LABELS[state] })"
            @click="pickExec(state)"
          >
            <span class="sop-stat-k"><i :class="`k-${state}`" />{{ EXEC_STATE_LABELS[state] }}</span>
            <span class="sop-stat-v">{{ stats[state] }}</span>
          </button>
        </div>
      </section>

      <!-- 批量触发策略条：批量派发规则从「定时事项」页迁回事项页，这里常显摘要 + 唯一配置入口 -->
      <div class="sop-policy sop-rise">
        <b class="sop-policy-title">{{ $t('sop.items.bulk.title') }}</b>
        <span class="sop-policy-sep" />
        <span class="sop-policy-freq">{{ bulkFreqText }}</span>
        <span class="sop-policy-sep" />
        <span>{{ $t('sop.items.bulk.onceOnly') }}</span>
        <span class="sop-policy-sep" />
        <span>
          {{ $t('sop.items.bulk.eligiblePre') }}
          <b class="sop-policy-num">{{ bulkEligible }}</b>
          {{ $t('sop.items.bulk.eligiblePost') }}
        </span>
        <span class="sop-policy-sep" />
        <span class="sop-policy-last">{{ bulkRecentText }}</span>
        <t-button size="small" variant="outline" class="sop-policy-btn" @click="bulkDrawerVisible = true">
          {{ $t('sop.items.bulk.configure') }}
        </t-button>
      </div>

      <!-- 检索区：条件写入 store.itemFilter，轮询刷新不会重挂载这些控件 -->
      <div class="sop-toolbar sop-rise">
        <t-input
          :model-value="search"
          class="sop-search"
          clearable
          :placeholder="$t('sop.items.searchPlaceholder')"
          @update:model-value="onSearchInput"
          @clear="onSearchClear"
        >
          <template #prefix-icon><t-icon name="search" size="16px" /></template>
        </t-input>
        <t-select
          :model-value="filter.status || ''"
          class="sop-flt"
          :class="{ 'is-active': !!filter.status }"
          :options="statusOptions"
          @update:model-value="(v: any) => setFilter('status', v)"
        />
        <t-select
          :model-value="filter.owner || ''"
          class="sop-flt"
          :class="{ 'is-active': !!filter.owner }"
          :options="ownerOptions"
          @update:model-value="(v: any) => setFilter('owner', v)"
        />
        <SopExecFilter
          :model-value="(filter.exec as ExecState) || ''"
          :counts="stats"
          :total="stats.total"
          @update:model-value="pickExec"
        />
        <t-select
          :model-value="filter.source || ''"
          class="sop-flt"
          :class="{ 'is-active': !!filter.source }"
          :options="sourceOptions"
          @update:model-value="(v: any) => setFilter('source', v)"
        />
        <t-select
          :model-value="filter.kind || ''"
          class="sop-flt"
          :class="{ 'is-active': !!filter.kind }"
          :options="kindOptions"
          @update:model-value="(v: any) => setFilter('kind', v)"
        />
        <t-select
          :model-value="filter.template_mode || ''"
          class="sop-flt"
          :class="{ 'is-active': !!filter.template_mode }"
          :options="templateModeOptions"
          @update:model-value="(v: any) => setFilter('template_mode', v)"
        />
        <div class="sop-seg">
          <button type="button" :class="{ on: viewMode === 'list' }" @click="viewMode = 'list'">
            {{ $t('sop.items.viewList') }}
          </button>
          <button type="button" :class="{ on: viewMode === 'kanban' }" @click="viewMode = 'kanban'">
            {{ $t('sop.items.viewKanban') }}
          </button>
        </div>
        <!-- 右端：项目简报 + 新建，与设计稿 toolbar 的两个按钮同位 -->
        <div class="sop-toolbar-right">
          <t-tooltip :content="$t('sop.split.panel')">
            <t-button class="sop-icon-btn" size="small" variant="outline" shape="square" @click="briefPanelVisible = true">
              <template #icon><t-icon name="book" /></template>
            </t-button>
          </t-tooltip>
          <t-button class="sop-new" size="small" theme="primary" @click="createVisible = true">
            <template #icon><t-icon name="add" /></template>
            {{ $t('sop.items.newItem') }}
          </t-button>
        </div>
      </div>

      <!-- 批量操作浮条：固定在视口底部居中，不挤压列表高度 -->
      <div v-if="selected.size" class="sop-bulkbar sop-rise">
        <b class="sop-bulkbar-n">{{ $t('sop.items.selected', { n: selected.size }) }}</b>
        <t-button class="sop-bulkbar-go" size="small" theme="primary" :loading="bulkBusy" @click="bulkLaunch">
          {{ $t('sop.items.bulkLaunch') }}
        </t-button>
        <t-button class="sop-bulkbar-btn" size="small" :loading="bulkBusy" @click="bulkCloseItems">
          {{ $t('sop.items.bulkClose') }}
        </t-button>
        <t-button class="sop-bulkbar-cancel" size="small" variant="text" @click="clearSelection">
          {{ $t('sop.items.bulkCancel') }}
        </t-button>
      </div>

      <!-- 看板视图：与列表共享 store.items（同一筛选项），拖拽改状态 -->
      <div v-if="viewMode === 'kanban'" class="sop-kanban sop-rise">
        <div
          v-for="column in KANBAN_COLUMNS"
          :key="column"
          class="sop-kcol"
          :class="{ 'is-over': dragOver === column }"
          @dragover.prevent="onDragOver(column)"
          @dragleave="onDragLeave(column)"
          @drop.prevent="onDrop(column)"
        >
          <div class="sop-kcol-head">
            <i :class="`is-${column}`" />
            {{ ITEM_STATUS_LABELS[column] }}
            <span class="n">{{ columnItems(column).length }}</span>
          </div>
          <div class="sop-kcol-body">
            <div
              v-for="item in columnItems(column)"
              :key="item.id"
              class="sop-kcard"
              :class="{ dragging: draggingId === item.id }"
              draggable="true"
              @dragstart="onDragStart(item)"
              @dragend="onDragEnd"
              @click="openItem(item)"
            >
              <div class="sop-kcard-title">{{ item.title }}</div>
              <div class="sop-kcard-meta">
                <span class="sop-mono">{{ item.no || '' }}</span>
                <span class="sop-prio" :class="`is-${item.priority || 'P2'}`">{{ item.priority || 'P2' }}</span>
                <span class="sop-kind">{{ KIND_LABELS[item.kind] || item.kind }}</span>
                <span class="sop-src">{{ templateLabel(item) }}</span>
                <span class="sop-src">{{ SOURCE_LABELS[item.source] || item.source }}</span>
              </div>
              <div class="sop-kcard-foot">
                <span>{{ item.is_big ? EXEC_STATE_LABELS[item.child_exec || 'none'] : item.current_node || '—' }}</span>
                <span class="sop-mono">
                  {{ item.is_big ? childProgressText(item.child_done || 0, item.child_total || 0) : progressText(item.progress_done, item.progress_total) }}
                </span>
              </div>
            </div>
            <div v-if="!columnItems(column).length" class="sop-kcol-empty">
              {{ $t('sop.items.kanbanDropHere') }}
            </div>
          </div>
        </div>
      </div>

      <div v-else class="sop-ledger sop-rise">
      <table class="sop-table">
        <thead>
          <tr>
            <th class="col-check">
              <input type="checkbox" :checked="allSelected" @change="toggleAll" />
            </th>
            <th class="col-no">{{ $t('sop.items.colNo') }}</th>
            <th class="col-item">{{ $t('sop.items.colTitle') }}</th>
            <th class="col-status">{{ $t('sop.items.colStatus') }}</th>
            <th class="col-exec">
              <!-- 与「状态」并列展示，悬停说明这是另一套口径，避免把运行结果读成事项状态 -->
              <t-tooltip :content="$t('sop.items.colExecHint')">
                <span>{{ $t('sop.items.colExec') }}</span>
              </t-tooltip>
            </th>
            <th class="col-stage">{{ $t('sop.items.colStage') }}</th>
            <th class="col-progress">{{ $t('sop.items.colProgress') }}</th>
            <th class="col-prio">{{ $t('sop.items.colPriority') }}</th>
            <th class="col-actions">{{ $t('sop.items.colActions') }}</th>
          </tr>
        </thead>
        <tbody>
          <template v-for="row in visibleRows" :key="row.item.id + (row.child ? ':child' : '')">
          <tr
            class="sop-row"
            :class="{ 'sop-row--child': row.child }"
            @click="openItem(row.item)"
          >
            <td class="col-check" @click.stop>
              <input
                type="checkbox"
                :checked="selected.has(row.item.id)"
                @change="toggleSelect(row.item.id, ($event.target as HTMLInputElement).checked)"
              />
            </td>
            <td class="col-no">{{ row.item.no || '—' }}</td>
            <td class="col-item">
              <button
                v-if="row.item.is_big && !row.child"
                type="button"
                class="sop-expander"
                :title="expandedParents.has(row.item.id) ? $t('sop.split.collapse') : $t('sop.split.expand')"
                @click.stop="toggleParent(row.item.id)"
              >
                {{ expandedParents.has(row.item.id) ? '▾' : '▸' }}
              </button>
              <span class="sop-title">{{ row.item.title }}</span>
              <span v-if="row.child" class="sop-badge">{{ $t('sop.split.childBadge') }}</span>
              <span
                v-if="row.item.context_isolated"
                class="sop-badge"
                :title="$t('sop.isolated.hint')"
              >
                {{ $t('sop.isolated.tag') }}
              </span>
              <span class="sop-kind">{{ KIND_LABELS[row.item.kind] || row.item.kind }}</span>
              <!-- 来源 / 关联模板 / 负责人收进标题下的副行，主行只保留判断依据 -->
              <div class="sop-item-meta">
                <span class="sop-src">{{ SOURCE_LABELS[row.item.source] || row.item.source }}</span>
                <span class="sop-meta-sep">·</span>
                <span v-if="row.item.is_big" class="sop-muted">—</span>
                <span
                  v-else
                  class="sop-tpl-mode"
                  :class="{
                    'is-manual': templateModeOf(row.item) === 'none',
                    'is-default': templateModeOf(row.item) === 'default',
                  }"
                >
                  {{ templateLabel(row.item) }}
                </span>
                <span class="sop-meta-sep">·</span>
                <span>{{ row.item.owner || '—' }}</span>
              </div>
              <!-- 原模板被删：事项里只剩 template_id 残值，副行说明「模板列为什么是空的」 -->
              <span v-if="isTemplateGone(row.item)" class="sop-row-note">
                {{
                  $t('sop.items.reopen.rowGone', {
                    date: shortDate(row.item.updated_at),
                    status: ITEM_STATUS_LABELS[row.item.status] || row.item.status,
                  })
                }}
              </span>
            </td>
            <td class="col-status">
              <!-- 悬停说明「当前状态下一站能去哪」，把两套状态的口径讲清楚 -->
              <t-tooltip :content="ITEM_STATUS_HINTS[row.item.status] || ''">
                <span class="sop-status">
                  <i :class="`is-${row.item.status}`" />
                  {{ ITEM_STATUS_LABELS[row.item.status] || row.item.status }}
                </span>
              </t-tooltip>
            </td>
            <td class="col-exec">
              <span class="sop-exec">
                <i :class="`is-${(row.item.is_big ? row.item.child_exec : row.item.exec_state) || 'none'}`" />
                {{
                  row.item.is_big
                    ? row.item.child_total
                      ? EXEC_STATE_LABELS[row.item.child_exec || 'none']
                      : $t('sop.split.emptyBig')
                    : EXEC_STATE_LABELS[row.item.exec_state || 'none']
                }}
              </span>
            </td>
            <td class="col-stage">
              <span v-if="row.item.is_big" class="sop-muted">—</span>
              <span v-else>{{ row.item.current_node || '—' }}</span>
            </td>
            <td class="col-progress">
              <!-- 进度做「数字 + 微条」，微条宽度只是视觉比例，数值口径仍来自 progressText -->
              <span class="sop-prog" :class="{ 'is-warn': row.item.exec_state === 'intervene' }">
                <b v-if="row.item.is_big">{{ childProgressText(row.item.child_done || 0, row.item.child_total || 0) }}</b>
                <b v-else>{{ progressText(row.item.progress_done, row.item.progress_total) }}</b>
                <span class="sop-prog-bar">
                  <span
                    class="sop-prog-fill"
                    :style="{
                      width: row.item.is_big
                        ? progressPct(row.item.child_done || 0, row.item.child_total || 0)
                        : progressPct(row.item.progress_done, row.item.progress_total),
                    }"
                  />
                </span>
              </span>
            </td>
            <td class="col-prio">
              <span class="sop-prio" :class="`is-${row.item.priority || 'P2'}`">{{ row.item.priority || 'P2' }}</span>
            </td>
            <td class="col-actions" @click.stop>
              <t-tooltip v-if="row.item.is_big" :content="$t('sop.split.bigParentCannotLaunch')">
                <t-button size="small" variant="outline" class="sop-act" @click="openItem(row.item)">
                  {{ $t('sop.split.addChild') }}
                </t-button>
              </t-tooltip>
              <!-- 已完成/已关闭是终态，排在运行态之前：先重新打开（closed → todo）才能再触发 -->
              <t-button
                v-else-if="isTerminal(row.item)"
                size="small"
                variant="outline"
                class="sop-act"
                :loading="reopeningId === row.item.id"
                @click="reopenItem(row.item)"
              >
                {{ $t('sop.items.actionReopen') }}
              </t-button>
              <!-- 手动事项（不挂模板）：不提供触发入口，主操作是绑定模板 -->
              <t-button
                v-else-if="templateModeOf(row.item) === 'none'"
                size="small"
                variant="outline"
                class="sop-act"
                @click="openItem(row.item)"
              >
                {{ $t('sop.create.tpl.bindTemplate') }}
              </t-button>
              <!-- 需要介入分两种：运行失败才叫「处理失败」；等待审批/补充输入只是待人工确认，按原型显示「查看运行」 -->
              <t-button
                v-else-if="row.item.exec_state === 'intervene' && row.item.last_run_status === 'failed'"
                size="small"
                variant="outline"
                class="sop-act sop-act--danger"
                @click="openLatestRun(row.item)"
              >
                {{ $t('sop.items.actionHandleFailure') }}
              </t-button>
              <t-button
                v-else-if="row.item.exec_state === 'intervene' || row.item.exec_state === 'running' || row.item.exec_state === 'pr'"
                size="small"
                variant="outline"
                class="sop-act"
                @click="openLatestRun(row.item)"
              >
                {{ $t('sop.items.actionViewRun') }}
              </t-button>
              <t-button
                v-else
                size="small"
                class="sop-act sop-act--go"
                :loading="launchingId === row.item.id"
                @click="launchItem(row.item)"
              >
                {{ $t('sop.items.actionLaunch') }}
              </t-button>
              <!-- 定时入口：操作列末尾的时钟图标，三态用颜色区分（未定时/已定时/已暂停），
                   加入情况只在 hover 时说明，不再往行里塞 pill 或改行底色 -->
              <t-tooltip v-if="!row.item.is_big" :content="schedTipText(row.item)">
                <t-button
                  size="small"
                  variant="outline"
                  shape="square"
                  class="sop-act sop-act--icon sop-sched-btn"
                  :class="schedIconClass(row.item)"
                  :disabled="!!schedBlockKey(row.item)"
                  @click="openSchedule(row.item)"
                >
                  <template #icon><t-icon name="time" /></template>
                </t-button>
              </t-tooltip>
            </td>
          </tr>
          </template>
          <tr v-if="!store.items.length">
            <td colspan="9" class="sop-empty-row">
              <div>{{ $t('sop.items.emptyRow') }}</div>
            </td>
          </tr>
        </tbody>
        </table>
      </div>

      <!-- 页脚注记：与设计稿 foot 同位，只报当前条数 -->
      <div class="sop-foot">
        <span>{{ $t('sop.shell.title') }} · {{ $t('sop.shell.tabItems') }}</span>
        <span class="sop-foot-count">{{ $t('sop.items.count', { n: store.items.length }) }}</span>
      </div>
    </div>

    <SopItemDrawer
      :item-id="drawerItemId"
      @close="drawerItemId = null"
      @changed="onDrawerChanged"
      @open="(id: string) => (drawerItemId = id)"
    />

    <SopItemCreateModal
      v-model:visible="createVisible"
      :project-id="store.currentProjectId"
      @created="onItemCreated"
    />

    <!-- 加入 / 设置定时：加入成功后回到本列表刷新，事项不会离开列表 -->
    <SopItemScheduleDrawer
      v-model:visible="schedVisible"
      :item="schedItem"
      :mode="schedMode"
      @saved="onSchedChanged"
    />

    <!-- 批量触发规则：从策略条右侧「配置」进入 -->
    <SopItemBulkTriggerDrawer
      v-model:visible="bulkDrawerVisible"
      :project-id="store.currentProjectId"
      @saved="onBulkChanged"
    />

    <!-- 终态重开且原模板已删除：先挑一个新模板，否则重开后没有流程可跑 -->
    <SopReopenWithTemplateDialog
      v-model:visible="reopenSwapVisible"
      :item-title="reopenTarget?.title || ''"
      :old-template-name="reopenOldTemplateName"
      :rounds="reopenRounds"
      :templates="store.templates"
      @confirm="reopenWithTemplate"
    />

    <SopProjectBriefPanel
      v-if="store.currentProjectId"
      :visible="briefPanelVisible"
      :project-id="store.currentProjectId"
      @close="briefPanelVisible = false"
      @changed="refreshAll"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import { storeToRefs } from 'pinia';
import { MessagePlugin } from 'tdesign-vue-next';
import {
  bulkClose,
  bulkLaunchItems,
  createRun,
  getTriggerConfig,
  listItems,
  listRuns,
  listRunsPaged,
  listTriggerLogs,
  setItemStatus,
  updateItem,
  type ItemStatus,
  type SopItemWithDerived,
  type SopTriggerConfig,
  type SopTriggerLog,
} from '@/api/sop';
import {
  EXEC_STATES,
  EXEC_STATE_LABELS,
  ITEM_STATUS_HINTS,
  ITEM_STATUS_LABELS,
  KANBAN_COLUMNS,
  KIND_LABELS,
  SOURCE_LABELS,
  canTransitItem,
  childProgressText,
  isTerminalItemStatus,
  progressText,
  reopenItemPath,
} from '@/api/sop/helpers';
import type { ExecState } from '@/api/sop';
import { listKnowledgeBases } from '@/api/knowledge-base';
import { useSopStore } from '@/stores/sop';
import SopExecFilter from './components/SopExecFilter.vue';
import SopItemDrawer from './SopItemDrawer.vue';
import SopItemCreateModal from './SopItemCreateModal.vue';
import SopItemScheduleDrawer from './components/SopItemScheduleDrawer.vue';
import SopItemBulkTriggerDrawer from './components/SopItemBulkTriggerDrawer.vue';
import SopReopenWithTemplateDialog from './components/SopReopenWithTemplateDialog.vue';
import SopProjectBriefPanel from './components/SopProjectBriefPanel.vue';
import { freqText } from './components/sopScheduleFreq';
import { weekdayName } from '@/utils/automationSchedule';

const router = useRouter();
const { t, locale } = useI18n();
const store = useSopStore();
const { itemStats: stats } = storeToRefs(store);

const search = ref(String(store.itemFilter.q || ''));
const selected = ref(new Set<string>());
// 每条事项最近一次运行的 id（用于「查看运行」按钮）
const latestRuns = ref<Record<string, string>>({});
const viewMode = ref<'list' | 'kanban'>('list');
const drawerItemId = ref<string | null>(null);
const createVisible = ref(false);
const draggingId = ref('');
const dragOver = ref<ItemStatus | ''>('');
const launchingId = ref('');
/** 正在重新打开的事项 id：按钮 loading，避免重复提交 */
const reopeningId = ref('');
// 重开前换模板弹窗：原模板已被删除时先补齐模板，再走原有重开流程
const reopenSwapVisible = ref(false);
const reopenTarget = ref<SopItemWithDerived | null>(null);
const reopenRounds = ref<number | undefined>(undefined);
const bulkBusy = ref(false);
const briefPanelVisible = ref(false);
// 展开的大项（折叠状态只影响列表展示，不影响筛选与统计）
const expandedParents = ref(new Set<string>());
let stopPolling: (() => void) | null = null;
let latestRunsTick: (() => void) | null = null;
let searchTimer: ReturnType<typeof setTimeout> | null = null;

const filter = computed(() => store.itemFilter);

const statusOptions = computed(() => [
  { label: t('sop.items.allStatus'), value: '' },
  ...(Object.keys(ITEM_STATUS_LABELS) as (keyof typeof ITEM_STATUS_LABELS)[]).map((status) => ({
    label: ITEM_STATUS_LABELS[status],
    value: status,
  })),
]);

const uniqueOwners = computed(() => {
  const owners = new Set<string>();
  for (const item of store.items) if (item.owner) owners.add(item.owner);
  return [...owners];
});

const ownerOptions = computed(() => [
  { label: t('sop.items.allOwner'), value: '' },
  ...uniqueOwners.value.map((owner) => ({ label: owner, value: owner })),
]);

const sourceOptions = computed(() => [
  { label: t('sop.items.allSource'), value: '' },
  ...Object.entries(SOURCE_LABELS).map(([value, label]) => ({ label, value })),
]);

const kindOptions = computed(() => [
  { label: t('sop.items.allKind'), value: '' },
  ...Object.entries(KIND_LABELS).map(([value, label]) => ({ label, value })),
]);

const templateModeOptions = computed(() => [
  { label: t('sop.items.allTemplateMode'), value: '' },
  { label: t('sop.items.templateCustom'), value: 'custom' },
  { label: t('sop.items.templateDefault'), value: 'default' },
  { label: t('sop.items.templateManual'), value: 'none' },
]);

/** 事项模板方式：存量缺 mode 时按 template_id 是否为空兼容。 */
function templateModeOf(item: SopItemWithDerived): 'custom' | 'default' | 'none' {
  if (item.template_mode) return item.template_mode;
  return item.template_id ? 'custom' : 'default';
}

/** 列表/看板模板列文案：指定模板名 / 跟随默认 / 手动事项。 */
function templateLabel(item: SopItemWithDerived): string {
  if (item.is_big) return '—';
  const mode = templateModeOf(item);
  if (mode === 'none') return t('sop.items.templateManual');
  if (mode === 'default') return t('sop.items.templateDefault');
  return templateName(item.template_id) || t('sop.items.templateUnbound');
}

/** 项目绑定的知识库列表：项目只存 kb_id，名称需要按 id 反查。 */
const kbList = ref<{ id: string; name: string }[]>([]);
/** 列表是否成功拉到过：没拉到不能断定「库被删了」，否则会把加载失败误报成已删除。 */
const kbListLoaded = ref(false);

async function loadKbList() {
  try {
    const res = await listKnowledgeBases();
    const data = (res as { data?: { id: string; name: string }[] })?.data || [];
    kbList.value = data.map((kb) => ({ id: String(kb.id), name: kb.name }));
    kbListLoaded.value = true;
  } catch {
    // 名称是附属信息，拉取失败就退化为显示 id
    kbList.value = [];
  }
}

/** 项目记着 kb_id，但库里已经找不到它：说明知识库被单独删除了（后端不会自动清绑定）。 */
const kbMissing = computed(() => {
  const id = store.currentProject?.kb_id;
  if (!id || !kbListLoaded.value) return false;
  return !kbList.value.some((kb) => kb.id === id);
});

const kbName = computed(() => {
  const project = store.currentProject;
  if (!project?.kb_id) return t('sop.settings.kbUnbound');
  if (kbMissing.value) return t('sop.settings.kbDeleted');
  return kbList.value.find((kb) => kb.id === project.kb_id)?.name || project.kb_id;
});

/** 点「知识库已删除」直接跳到项目配置的知识库页签重新创建或改绑。 */
function openProjectKbSettings() {
  void router.push({ name: 'sopProjectSettings', query: { tab: 'kb' } });
}

/** 默认 SOP 模板：项目配置里选了且能匹配到模板才算已配置，匹配不到不再把 id 当名称展示。 */
const defaultTemplate = computed(() => {
  const id = store.currentProject?.default_template_id;
  return id ? store.templates.find((tpl) => tpl.id === id) || null : null;
});

const defaultTemplateReady = computed(() => !!defaultTemplate.value);

const defaultTemplateName = computed(() => defaultTemplate.value?.name || '');

/** 点「默认 SOP 未配置」直达项目配置的基础信息页签选择默认模板。 */
function openProjectDefaultSopSettings() {
  void router.push({ name: 'sopProjectSettings', query: { tab: 'basic' } });
}

const allSelected = computed(
  () => store.items.length > 0 && store.items.every((item) => selected.value.has(item.id)),
);

type BoardRow = { item: SopItemWithDerived; child: boolean };

/**
 * 列表行：大项与其（展开的）子项。
 *
 * 子项可能被当前筛选条件挡在外面（例如 exec=intervene 时只命中某些子项），
 * 这里只用 store.items（已是筛选后的结果）配对 parent_id，不额外请求。
 */
const visibleRows = computed<BoardRow[]>(() => {
  const rows: BoardRow[] = [];
  const byParent = new Map<string, SopItemWithDerived[]>();
  for (const item of store.items) {
    if (!item.parent_id) continue;
    const list = byParent.get(item.parent_id) || [];
    list.push(item);
    byParent.set(item.parent_id, list);
  }
  for (const item of store.items) {
    if (item.parent_id) {
      // 父项不在当前结果里（被筛选掉）时，子项按顶层行展示，否则会出现「孤儿缩进」
      if (!store.items.some((p) => p.id === item.parent_id)) rows.push({ item, child: false });
      continue;
    }
    rows.push({ item, child: false });
    if (item.is_big && expandedParents.value.has(item.id)) {
      for (const kid of byParent.get(item.id) || []) rows.push({ item: kid, child: true });
    }
  }
  return rows;
});

function toggleParent(id: string) {
  const next = new Set(expandedParents.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  expandedParents.value = next;
}

function columnItems(column: ItemStatus): SopItemWithDerived[] {
  return store.items.filter((item) => item.status === column);
}

function onDragStart(item: SopItemWithDerived) {
  draggingId.value = item.id;
}

function onDragEnd() {
  draggingId.value = '';
  dragOver.value = '';
}

function onDragOver(column: ItemStatus) {
  if (draggingId.value) dragOver.value = column;
}

function onDragLeave(column: ItemStatus) {
  if (dragOver.value === column) dragOver.value = '';
}

/**
 * 拖拽改状态：先本地判定状态机（非法直接提示，不动数据），
 * 合法则乐观更新 → setItemStatus → 失败回滚并透出后端错误。
 */
async function onDrop(column: ItemStatus) {
  const id = draggingId.value;
  onDragEnd();
  if (!id) return;
  const item = store.items.find((it) => it.id === id);
  if (!item || item.status === column) return;

  if (!canTransitItem(item.status, column)) {
    MessagePlugin.warning(t('sop.items.kanbanIllegal', {
      from: ITEM_STATUS_LABELS[item.status] || item.status,
      to: ITEM_STATUS_LABELS[column],
    }));
    return;
  }

  const previous = item.status;
  item.status = column;
  try {
    await setItemStatus(item.id, column);
    MessagePlugin.success(t('sop.items.kanbanMoved', {
      title: item.title,
      to: ITEM_STATUS_LABELS[column],
    }));
    await Promise.all([store.loadItems(), store.loadStats()]);
  } catch (error: any) {
    item.status = previous;
    MessagePlugin.error(error?.message || t('sop.items.kanbanMoveFailed'));
  }
}

function templateName(id: string): string {
  if (!id) return '';
  return store.templates.find((tpl) => tpl.id === id)?.name || '';
}

/** 原模板已删除：事项里还留着 template_id，但当前可见模板中已经找不到它 */
function isTemplateGone(item: SopItemWithDerived): boolean {
  return !!item.template_id && !store.templates.some((tpl) => tpl.id === item.template_id);
}

/** 换模板弹窗里的「原模板名」：模板被删后取不到名字，退化成「原模板」 */
const reopenOldTemplateName = computed(() => {
  const id = reopenTarget.value?.template_id || '';
  return templateName(id) || t('sop.items.reopen.originalTemplate');
});

/** 历史运行轮次：拿不到就不提轮次，避免出现「历史 0 轮」这种怪话 */
async function loadReopenRounds(itemId: string) {
  reopenRounds.value = undefined;
  try {
    const page = await listRunsPaged({ item_id: itemId, page: 1, page_size: 1 });
    if (page.total > 0) reopenRounds.value = page.total;
  } catch {
    // 轮次只是文案润色，取不到不影响重开
  }
}

/** 统计格与下拉共用：选中即筛选，再次点同一值取消（原型口径）。 */
function pickExec(value: ExecState | '') {
  const next = value && value !== store.itemFilter.exec ? value : undefined;
  store.itemFilter.exec = next;
  void reloadItems();
}

function setFilter(key: 'status' | 'owner' | 'source' | 'kind' | 'template_mode', value: unknown) {
  const next = String(value ?? '');
  if (key === 'template_mode') {
    store.itemFilter.template_mode = (next || undefined) as 'custom' | 'default' | 'none' | undefined;
  } else {
    store.itemFilter[key] = next || undefined;
  }
  void reloadItems();
}

function onSearchInput(value: unknown) {
  search.value = String(value ?? '');
  // 300ms 防抖：输入过程中不请求，避免每次按键打断表格
  if (searchTimer) clearTimeout(searchTimer);
  searchTimer = setTimeout(() => {
    store.itemFilter.q = search.value.trim() || undefined;
    void reloadItems();
  }, 300);
}

/** 清空按钮：跳过防抖立即回到全量列表。 */
function onSearchClear() {
  if (searchTimer) clearTimeout(searchTimer);
  search.value = '';
  store.itemFilter.q = undefined;
  void reloadItems();
}

async function loadLatestRuns() {
  try {
    const runs = await listRuns({ project_id: store.currentProjectId });
    const map: Record<string, string> = {};
    // listRuns 已按时间倒序：每个事项第一次出现即最近一次
    for (const run of runs) {
      if (run.item_id && !map[run.item_id]) map[run.item_id] = run.id;
    }
    latestRuns.value = map;
  } catch {
    latestRuns.value = {};
  }
}

async function reloadItems() {
  await store.loadItems().catch(() => undefined);
}

async function refreshAll() {
  await Promise.all([
    store.loadItems(),
    store.loadStats(),
    store.loadTemplates(),
    loadLatestRuns(),
    loadBulkData(),
  ]);
}

function toggleSelect(id: string, checked: boolean) {
  if (checked) selected.value.add(id);
  else selected.value.delete(id);
  // Set 的变更不触发响应式，需要换一个实例
  selected.value = new Set(selected.value);
}

/** 全选：大项自动展开成其子项（大项本身不能触发，勾了也没用）。 */
function toggleAll(event: Event) {
  const checked = (event.target as HTMLInputElement).checked;
  if (!checked) {
    selected.value = new Set<string>();
    return;
  }
  const next = new Set<string>();
  let expanded = 0;
  for (const item of store.items) {
    if (item.is_big) {
      expanded += 1;
      continue;
    }
    next.add(item.id);
  }
  selected.value = next;
  if (expanded) MessagePlugin.info(t('sop.split.expandedParents', { n: expanded }));
}

function clearSelection() {
  selected.value = new Set<string>();
}

function resolveTemplateId(item: SopItemWithDerived): string {
  const mode = templateModeOf(item);
  if (mode === 'none') return '';
  if (mode === 'default') return store.currentProject?.default_template_id || '';
  return item.template_id || '';
}

/**
 * 终态事项（已完成/已关闭）不能再直接触发：引擎不会把它们联动到进行中，
 * 放行只会让「事项仍显示已闭环、运行却在跑」的状态同时存在。
 */
const isTerminal = (item: SopItemWithDerived) => isTerminalItemStatus(item.status);

/** 重新打开：终态事项回到 todo（状态机 done/closed → todo 唯一合法出口）后可再触发。 */
async function reopenItem(item: SopItemWithDerived) {
  if (reopeningId.value) return;
  // 原模板已被删除：重开后要按模板发起运行，必须先把事项指到一个还存在的模板上
  if (isTemplateGone(item)) {
    reopenTarget.value = item;
    void loadReopenRounds(item.id);
    reopenSwapVisible.value = true;
    return;
  }
  await runReopen(item);
}

async function runReopen(item: SopItemWithDerived) {
  reopeningId.value = item.id;
  try {
    for (const step of reopenItemPath(item.status)) {
      await setItemStatus(item.id, step);
    }
    MessagePlugin.success(t('sop.items.reopenStarted', { no: item.no || item.title }));
    await refreshAll();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.items.reopenFailed'));
  } finally {
    reopeningId.value = '';
  }
}

/** 换模板并重开：先改 template_id，成功后再走原有的逐级状态回退 */
async function reopenWithTemplate(templateId: string) {
  const item = reopenTarget.value;
  if (!item) return;
  reopenSwapVisible.value = false;
  reopeningId.value = item.id;
  try {
    await updateItem(item.id, { template_id: templateId });
    for (const step of reopenItemPath(item.status)) {
      await setItemStatus(item.id, step);
    }
    MessagePlugin.success(t('sop.items.reopen.templateChanged', { no: item.no || item.title }));
    await refreshAll();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.items.reopen.templateChangeFailed'));
  } finally {
    reopeningId.value = '';
    reopenTarget.value = null;
  }
}

async function launchItem(item: SopItemWithDerived) {
  if (templateModeOf(item) === 'none') {
    MessagePlugin.warning(t('sop.items.manualCannotLaunch'));
    return;
  }
  const templateId = resolveTemplateId(item);
  if (!templateId) {
    MessagePlugin.warning(t('sop.items.noTemplate'));
    return;
  }
  launchingId.value = item.id;
  try {
    await createRun({ item_id: item.id, template_id: templateId });
    MessagePlugin.success(t('sop.items.launchStarted', { no: item.no || item.title }));
    await refreshAll();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.items.launchFailed'));
  } finally {
    launchingId.value = '';
  }
}

/**
 * 批量触发：走后端 bulk-launch 一次请求完成。
 * 父项由后端展开为子项，运行中/待介入、已完成/已关闭与无模板的事项进 skipped，
 * 前端只负责按结果给出三组提示并刷新。
 */
async function bulkLaunch() {
  const ids = [...selected.value];
  if (!ids.length) return;
  // 终态事项不参与批量触发（要重跑必须先重新打开），提前提示避免误解为失败
  const terminalIds = store.items.filter(
    (item) => selected.value.has(item.id) && isTerminal(item),
  ).map((item) => item.id);
  const launchIds = ids.filter((id) => !terminalIds.includes(id));
  if (terminalIds.length) {
    MessagePlugin.info(t('sop.items.bulkSkippedTerminal', { n: terminalIds.length }));
  }
  if (!launchIds.length) return;
  bulkBusy.value = true;
  try {
    const result = await bulkLaunchItems(launchIds);
    if (result.started.length) {
      MessagePlugin.success(t('sop.items.bulkStarted', { n: result.started.length }));
    }
    if (result.skipped.length) {
      MessagePlugin.info(t('sop.items.bulkSkipped', { n: result.skipped.length }));
    }
    if (result.failed.length) {
      MessagePlugin.warning(t('sop.items.bulkFailed', { n: result.failed.length }));
    }
    clearSelection();
    await refreshAll();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.items.launchFailed'));
  } finally {
    bulkBusy.value = false;
  }
}

async function bulkCloseItems() {
  const ids = [...selected.value];
  if (!ids.length) return;
  bulkBusy.value = true;
  try {
    const result = await bulkClose(ids);
    if (result.skipped.length) {
      MessagePlugin.info(t('sop.items.bulkSkipped', { n: result.skipped.length }));
    }
    if (result.updated.length) {
      MessagePlugin.success(t('sop.items.bulkClosed', { n: result.updated.length }));
    }
    clearSelection();
    await refreshAll();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.items.bulkCloseFailed'));
  } finally {
    bulkBusy.value = false;
  }
}

async function openLatestRun(item: SopItemWithDerived) {
  // 抽屉在 T42；先跳到最近一次运行详情，信息量最大且不改数据
  const runId = latestRuns.value[item.id] || item.last_run_id;
  if (runId) {
    await router.push({ name: 'sopRunDetail', params: { id: runId } });
    return;
  }
  MessagePlugin.info(t('sop.items.noRunYet'));
}

function openItem(item: SopItemWithDerived) {
  drawerItemId.value = item.id;
}

// ---- 定时事项入口（列表行内方形按钮 + 加入/设置抽屉） ----

const schedVisible = ref(false);
const schedItem = ref<SopItemWithDerived | null>(null);
const schedMode = ref<'join' | 'edit'>('join');
/** 视为「一轮还在路上」的运行状态：此刻改定时会和引擎抢同一事项 */
const RUN_BUSY_STATUSES: string[] = ['queued', 'running', 'waiting', 'paused'];

const isScheduled = (item: SopItemWithDerived) => !!item.schedule_status;

/** 定时样板只接受闭环事项：已完成/已关闭才是验收通过的成果 */
const isSchedReadyStatus = (status: string) => status === 'done' || status === 'closed';

/**
 * 加入定时的准入判定，按 a→b→c→d 短路，返回 i18n 键（空串=可加入）。
 * 已在定时清单的事项一律放行：否则运行中/暂停时连「暂停」「移除定时」都点不进去。
 */
function schedBlockKey(item: SopItemWithDerived): string {
  if (isScheduled(item)) return '';
  if (item.status === 'cancelled') return 'sop.items.sched.blockCancelled';
  if (!isSchedReadyStatus(item.status)) return 'sop.items.sched.blockNotClosed';
  if (RUN_BUSY_STATUSES.includes(item.last_run_status)) return 'sop.items.sched.blockRunning';
  if (!resolveTemplateId(item)) return 'sop.items.sched.blockNoTemplate';
  if (item.last_run_status !== 'succeeded') return 'sop.items.sched.blockNoSuccess';
  return '';
}

/** 时钟图标三态：未定时（默认）/ 已定时（品牌色）/ 已暂停（警示色） */
function schedIconClass(item: SopItemWithDerived) {
  return {
    'is-on': item.schedule_status === 'enabled' || item.schedule_status === 'unconfigured',
    'is-paused': item.schedule_status === 'paused',
  };
}

/** 暂停原因的白话：与后端 schedule_pause_reason 一一对应（文案与定时页共用） */
const PAUSE_REASON_KEYS: Record<string, string> = {
  manual: 'sop.sched.pauseManual',
  fails: 'sop.sched.pauseFails',
  reopen: 'sop.sched.pauseReopen',
  dispatch: 'sop.sched.pauseDispatch',
  once: 'sop.sched.pauseOnce',
};

/** 按钮 tooltip：不可加入时给原因；已定时说明当前节奏或暂停原因 */
function schedTipText(item: SopItemWithDerived): string {
  const key = schedBlockKey(item);
  if (key) return t(key);
  if (item.schedule_status === 'paused') {
    const reason = PAUSE_REASON_KEYS[item.schedule_pause_reason] || 'sop.sched.pauseManual';
    return t('sop.items.sched.tipPaused', { reason: t(reason) });
  }
  if (item.schedule_status === 'unconfigured') return t('sop.items.sched.tipUnconfigured');
  if (item.schedule_status === 'enabled') {
    return t('sop.items.sched.tipEnabled', { freq: rowFreqText(item) });
  }
  return t('sop.items.sched.btnJoin');
}

/** 频率文案：与「定时事项」页同一套纯函数，避免两处口径漂移 */
const rowFreqText = (item: SopItemWithDerived) =>
  freqText(item, t, (day: number) => weekdayName(day, locale.value));

function openSchedule(item: SopItemWithDerived) {
  if (schedBlockKey(item)) return;
  schedItem.value = item;
  schedMode.value = isScheduled(item) ? 'edit' : 'join';
  schedVisible.value = true;
}

async function onSchedChanged() {
  schedVisible.value = false;
  await refreshAll();
}

// ---- 批量触发策略条（配置与历史都在批量抽屉里，条上只显示摘要） ----

const bulkDrawerVisible = ref(false);
const bulkConfig = ref<SopTriggerConfig | null>(null);
const bulkLogs = ref<SopTriggerLog[]>([]);
/** 全量事项：store.items 受页面筛选影响，不能用来算「可派发」条数 */
const bulkPool = ref<SopItemWithDerived[]>([]);

/** MM-DD HH:mm：策略条与历史里的时间都按这个粒度展示 */
const pad2 = (n: number) => String(n).padStart(2, '0');
function shortAt(iso: string): string {
  const d = new Date(iso);
  if (!iso || Number.isNaN(d.getTime())) return '—';
  return `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
}

/** MM-DD：列表副行只关心「哪天完成」的粒度 */
function shortDate(iso: string): string {
  const d = new Date(iso);
  if (!iso || Number.isNaN(d.getTime())) return '—';
  return `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`;
}

/** 进度微条宽度：纯视觉比例，缺 total 时按 0 处理。 */
function progressPct(done: number, total: number): string {
  if (!total) return '0%';
  return `${Math.min(100, Math.round((done / total) * 100))}%`;
}

/** 批量触发的「从未跑过」口径：last_run_id 为空即候选，跑过一轮（无论成败）就永久退出漏斗 */
function bulkMatch(item: SopItemWithDerived, cfg: SopTriggerConfig | null): boolean {
  if (item.last_run_id || item.is_big) return false;
  const sources = (cfg?.sources || '').trim();
  if (sources && sources !== 'all') {
    const picked = sources.split(',').map((s) => s.trim()).filter(Boolean);
    if (picked.length && !picked.includes(item.source)) return false;
  }
  const statuses = cfg?.statuses?.length ? cfg.statuses : ['todo'];
  return statuses.includes(item.status);
}

const bulkEligible = computed(() => bulkPool.value.filter((item) => bulkMatch(item, bulkConfig.value)).length);

const BULK_INTERVAL_LABEL_KEYS: Record<string, string> = {
  '15m': 'sop.trig.interval15m',
  '30m': 'sop.trig.interval30m',
  hourly: 'sop.trig.intervalHourly',
  daily9: 'sop.trig.intervalDaily9',
  weekly1: 'sop.trig.intervalWeekly1',
};

const bulkFreqText = computed(() => {
  const cfg = bulkConfig.value;
  if (!cfg) return '—';
  if (cfg.mode === 'cron') return t('sop.sched.freqCustomAt', { cron: cfg.cron || '—' });
  return t(BULK_INTERVAL_LABEL_KEYS[cfg.interval_key || ''] || 'sop.trig.interval30m');
});

const bulkRecentText = computed(() => {
  const log = bulkLogs.value[0];
  if (!log) return t('sop.items.bulk.recentNever');
  return t('sop.items.bulk.recent', { at: shortAt(log.created_at), n: log.fired });
});

async function loadBulkData() {
  const projectId = store.currentProjectId;
  if (!projectId) {
    bulkConfig.value = null;
    bulkLogs.value = [];
    bulkPool.value = [];
    return;
  }
  try {
    const [cfg, logs, pool] = await Promise.all([
      getTriggerConfig(projectId),
      listTriggerLogs(projectId),
      listItems(projectId, {}),
    ]);
    bulkConfig.value = cfg;
    bulkLogs.value = logs;
    bulkPool.value = pool;
  } catch {
    // 策略条是附属信息：失败时保留上一次结果，不打断列表
  }
}

async function onBulkChanged() {
  await refreshAll();
}

async function onDrawerChanged() {
  await refreshAll();
}

async function onItemCreated() {
  // 关窗由父级负责：子组件在过渡动画中改 visible 会让 TDesign 卡在 enter/leave 类
  createVisible.value = false;
  await refreshAll();
}

watch(
  () => store.currentProjectId,
  async () => {
    clearSelection();
    search.value = '';
    store.itemFilter = {};
    await refreshAll();
  },
);

onMounted(async () => {
  await refreshAll();
  void loadKbList();
  // 自动刷新只替换表格行与统计；过滤控件在 store 里，不会重挂载，焦点得以保留
  stopPolling = store.startPolling(() => {
    void store.loadItems().catch(() => undefined);
    void store.loadStats().catch(() => undefined);
  }, 5000);
  latestRunsTick = store.startPolling(() => void loadLatestRuns(), 15000);
});

onUnmounted(() => {
  stopPolling?.();
  latestRunsTick?.();
  if (searchTimer) clearTimeout(searchTimer);
});
</script>

<style lang="less" scoped src="./sopItemBoard.less"></style>
