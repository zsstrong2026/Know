<template>
  <div class="sop-runs">
    <div class="sop-runs-page">
      <!-- 开篇：运行态势。数字只读，筛选交给下面一行状态 chips -->
      <section class="sop-brief sop-rise">
        <div class="sop-brief-main">
          <div class="sop-eyebrow">
            <i class="sop-pulse" />SOP · {{ $t('sop.runs.title') }}
          </div>
          <h1 class="sop-brief-title">
            {{ activeCount > 0 ? $t('sop.runsList.active', { n: activeCount }) : $t('sop.runsList.idle') }}
          </h1>
          <p class="sop-brief-sub">{{ $t('sop.runs.desc', { days: DEFAULT_DAYS, size: PAGE_SIZE }) }}</p>
          <div class="sop-chips">
            <span class="sop-chip">{{ displayFrom }} → {{ displayTo }}</span>
            <span class="sop-chip sop-chip--ghost">{{ $t('sop.runs.perPage', { n: PAGE_SIZE }) }}</span>
          </div>
        </div>

        <div class="sop-stats" :aria-label="$t('sop.runsList.title')">
          <div class="sop-stat sop-stat--key">
            <span class="sop-stat-k"><i class="k-total" />{{ $t('sop.runsList.total') }}</span>
            <span class="sop-stat-v">{{ stats.total_count || 0 }}</span>
          </div>
          <div class="sop-stat">
            <span class="sop-stat-k"><i class="k-rate" />{{ $t('sop.runsList.successRate') }}</span>
            <span class="sop-stat-v">{{ successRate(stats) }}</span>
          </div>
          <div class="sop-stat">
            <span class="sop-stat-k"><i class="k-done" />{{ $t('sop.runsList.finished') }}</span>
            <span class="sop-stat-v">{{ stats.finished_count || 0 }}</span>
          </div>
          <div class="sop-stat">
            <span class="sop-stat-k"><i class="k-run" />{{ $t('sop.runs.statusRunning') }}</span>
            <span class="sop-stat-v">{{ stats.status_counts?.running || 0 }}</span>
          </div>
          <div class="sop-stat">
            <span class="sop-stat-k"><i class="k-wait" />{{ $t('sop.runs.statusWaiting') }}</span>
            <span class="sop-stat-v">{{ stats.status_counts?.waiting || 0 }}</span>
          </div>
          <div class="sop-stat">
            <span class="sop-stat-k"><i class="k-token" />{{ $t('sop.runsList.tokens') }}</span>
            <span class="sop-stat-v">{{ tokenText }}</span>
          </div>
        </div>
      </section>

      <!-- 跳过提示条：跳过不落运行记录，所以单独给入口列出原因；无记录时整条不渲染 -->
      <div v-if="skips.length" class="sop-skip-bar sop-rise">
        <span class="sop-skip-text">{{ $t('sop.runs.skipBar', { n: skips.length, reason: skipTopReason }) }}</span>
        <t-button class="sop-skip-btn" size="small" variant="outline" @click="skipVisible = true">
          {{ $t('sop.runs.skipView') }}
        </t-button>
      </div>

      <!-- 状态筛选：胶囊分组，当前项白底浮起 -->
      <div class="sop-chips-row sop-rise">
        <div class="sop-schips" role="group" :aria-label="$t('sop.runs.colStatus')">
          <button
            v-for="chip in statusChips"
            :key="chip.value"
            type="button"
            class="sop-schip"
            :class="{ on: status === chip.value }"
            :data-status="chip.value"
            :aria-pressed="status === chip.value"
            @click="pickStatus(chip.value)"
          >
            <i v-if="chip.value" />
            {{ chip.label }}
            <span class="n">{{ chip.value ? (stats.status_counts?.[chip.value] || 0) : (stats.total_count || 0) }}</span>
          </button>
        </div>
      </div>

      <!-- 检索条件收成一行：关键词 + 触发来源 + 时间范围 + 重置 + 刷新 -->
      <div class="sop-run-filter sop-rise">
        <t-input
          v-model="keywordInput"
          class="sop-filter-search"
          clearable
          :title="$t('sop.runs.searchHint')"
          :placeholder="$t('sop.runs.searchPlaceholder')"
          @enter="applyKeyword"
          @clear="clearKeyword"
        >
          <template #prefix-icon><t-icon name="search" size="16px" /></template>
        </t-input>
        <t-select
          :model-value="triggerKind"
          class="sop-flt"
          :class="{ 'is-active': !!triggerKind }"
          :options="triggerOptions"
          :placeholder="$t('sop.runs.triggerAll')"
          @update:model-value="onTriggerChange"
        />
        <div class="sop-daterange">
          <t-select
            :model-value="preset"
            class="sop-range-preset"
            :options="rangeOptions"
            @update:model-value="onPresetChange"
          />
          <input
            class="sop-date"
            type="date"
            :value="displayFrom"
            :disabled="preset !== 'custom'"
            @change="onDateChange('from', $event)"
          />
          <span class="sop-range-sep">{{ $t('sop.runs.rangeSep') }}</span>
          <input
            class="sop-date"
            type="date"
            :value="displayTo"
            :disabled="preset !== 'custom'"
            @change="onDateChange('to', $event)"
          />
        </div>
        <t-button class="sop-filter-reset" size="small" variant="text" @click="resetFilters">
          {{ $t('sop.runs.reset') }}
        </t-button>
        <span class="sop-filter-spacer" />
        <t-button class="sop-refresh" size="small" variant="outline" :loading="refreshing" @click="refreshAll">
          <t-icon name="refresh" size="14px" />
        </t-button>
      </div>

      <!-- 运行台账：状态在首列并带左侧色轨，扫视时不必读文字 -->
      <div class="sop-table-wrap sop-rise">
        <table class="sop-table">
          <thead>
            <tr>
              <th class="col-status">{{ $t('sop.runs.colStatus') }}</th>
              <th class="col-id">{{ $t('sop.runs.colRun') }}</th>
              <th class="col-item">{{ $t('sop.runs.colItem') }}</th>
              <th class="col-tpl">{{ $t('sop.runs.colTemplate') }}</th>
              <th class="col-src">{{ $t('sop.runs.colTrigger') }}</th>
              <th class="col-time">{{ $t('sop.runs.colStarted') }}</th>
              <th class="col-usage">{{ $t('sop.runs.colUsage') }}</th>
              <th class="col-actions">{{ $t('sop.runs.colActions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="run in rows"
              :key="run.id"
              class="sop-run-row"
              :class="`is-${run.status}`"
              @click="openRun(run)"
            >
              <td class="col-status">
                <span class="sop-run-status" :class="`is-${run.status}`">
                  <i />{{ runStatusLabel(run.status) }}
                </span>
              </td>
              <td class="col-id">{{ shortId(run.id) }}</td>
              <td class="col-item">
                <template v-if="itemOf(run.item_id)">
                  <span class="sop-run-item-title">{{ itemOf(run.item_id)?.title }}</span>
                  <span class="sop-run-item-no">{{ itemOf(run.item_id)?.no }}</span>
                </template>
                <span v-else class="sop-muted">—</span>
              </td>
              <td class="col-tpl">
                {{ templateLabel(run.template_id) }}
                <span v-if="templateVersion(run.template_id)" class="sop-tpl-ver">
                  v{{ templateVersion(run.template_id) }}
                </span>
              </td>
              <td class="col-src">
                <span class="sop-pill" :class="run.trigger_kind === 'item_schedule' ? 'sop-pill--blue' : 'sop-pill--gray'">
                  {{ triggerSourceLabel(run.trigger_kind) }}
                </span>
              </td>
              <td class="col-time">
                <span class="t">{{ formatTime(run.started_at || run.created_at) }}</span>
                <span v-if="durationText(run)" class="d">{{ durationText(run) }}</span>
              </td>
              <td class="col-usage">{{ usageText(run) }}</td>
              <td class="col-actions" @click.stop>
                <div class="sop-acts">
                  <t-button
                    v-if="run.status === 'waiting'"
                    class="sop-act sop-act--approve"
                    size="small"
                    variant="outline"
                    @click="goApprovals"
                  >
                    {{ $t('sop.runs.goApprove') }}
                  </t-button>
                  <t-button
                    v-if="run.status === 'failed' || run.status === 'cancelled'"
                    class="sop-act sop-act--retry"
                    size="small"
                    theme="danger"
                    variant="outline"
                    :loading="retrying === run.id"
                    @click="retry(run)"
                  >
                    {{ $t('sop.runsList.retry') }}
                  </t-button>
                  <t-button class="sop-act sop-act--detail" size="small" variant="outline" @click="openRun(run)">
                    {{ $t('sop.runsList.detail') }}
                  </t-button>
                </div>
              </td>
            </tr>
            <tr v-if="!rows.length">
              <td colspan="8" class="sop-empty-row">{{ loading ? '…' : $t('sop.runs.emptyRow') }}</td>
            </tr>
          </tbody>
        </table>

        <div class="sop-pager">
          <span class="sop-pager-total">{{ totalText }}</span>
          <button type="button" class="sop-pg" :disabled="page <= 1" @click="goPage(page - 1)">
            {{ $t('sop.runs.prev') }}
          </button>
          <button
            v-for="cell in pageWindow"
            :key="cell.key"
            type="button"
            class="sop-pg"
            :class="{ on: cell.value === page, gap: cell.value === null }"
            :disabled="cell.value === null"
            @click="cell.value !== null && goPage(cell.value)"
          >
            {{ cell.label }}
          </button>
          <button type="button" class="sop-pg" :disabled="page >= lastPage" @click="goPage(page + 1)">
            {{ $t('sop.runs.next') }}
          </button>
          <span class="sop-pager-per">{{ $t('sop.runs.perPage', { n: PAGE_SIZE }) }}</span>
        </div>
      </div>

      <t-dialog v-model:visible="skipVisible" :header="$t('sop.runs.skipDialogTitle')" :footer="false" width="560px">
        <ul class="sop-skip-list">
          <li v-for="(skip, index) in skips" :key="`${skip.item_id}-${skip.at}-${index}`">
            <span class="sop-skip-no">{{ skip.no || shortId(skip.item_id) }}</span>
            <span class="sop-skip-at">{{ formatTime(skip.at) }}</span>
            <span class="sop-skip-why">{{ skipReasonLabel(skip.reason) }}</span>
          </li>
        </ul>
        <div class="sop-skip-foot">
          <t-button size="small" variant="outline" @click="skipVisible = false">
            {{ $t('sop.runs.skipClose') }}
          </t-button>
        </div>
      </t-dialog>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import { storeToRefs } from 'pinia';
import { MessagePlugin } from 'tdesign-vue-next';
import {
  listItems,
  listRunsPaged,
  listScheduleSkips,
  retryRun,
  runStats,
  type SopItem,
  type SopRun,
  type SopRunStats,
  type SopScheduleSkip,
} from '@/api/sop';
import { RUN_STATUS_LABELS, successRate, triggerSourceLabel } from '@/api/sop/helpers';
import { useSopStore } from '@/stores/sop';

const router = useRouter();
const { t } = useI18n();
const store = useSopStore();
const { currentProjectId, templates } = storeToRefs(store);

/** 原型口径：默认最近 7 天、每页 50 条（走服务端分页） */
const DEFAULT_DAYS = 7;
const PAGE_SIZE = 50;
/** 快捷区间的天数；all / custom 不在表内，走单独分支 */
const RANGE_DAYS: Record<string, number> = { '7': 7, '30': 30, '90': 90 };

type RangePreset = '7' | '30' | '90' | 'all' | 'custom';
interface PageCell {
  key: string;
  label: string;
  /** null 表示省略号占位，不可点 */
  value: number | null;
}

const stats = ref<SopRunStats>({ success_rate: 0, finished_count: 0, total_count: 0, total_tokens: 0, status_counts: {} });
const refreshing = ref(false);
const loading = ref(false);
const retrying = ref('');
const rows = ref<SopRun[]>([]);
const total = ref(0);
const page = ref(1);
const skips = ref<SopScheduleSkip[]>([]);
const skipVisible = ref(false);
const itemsMap = ref<Record<string, SopItem>>({});

// 筛选状态：status/keyword/trigger_kind 直接下发给后端，时间范围换算后下发
const status = ref('');
const keywordInput = ref('');
const keyword = ref('');
const triggerKind = ref('');
const preset = ref<RangePreset>('7');
const customFrom = ref('');
const customTo = ref('');

let stopPolling: (() => void) | null = null;

/** 本地日期 → 原生 date 控件的 YYYY-MM-DD */
function toDateValue(date: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

function daysAgo(days: number): string {
  const date = new Date();
  date.setDate(date.getDate() - days);
  return toDateValue(date);
}

/** 预设天数；all / custom 返回 0，调用方据此走不同分支 */
function presetDays(): number {
  return RANGE_DAYS[preset.value] || 0;
}

/**
 * 起止日期 → RFC3339。
 * 按浏览器本地时区取 00:00:00 / 23:59:59.999 再 toISOString，
 * 避免把日期字符串直接交给服务端后按 UTC 解释，导致首尾各少算一天的开头/结尾。
 */
function localBoundary(dateValue: string, endOfDay: boolean): string | undefined {
  if (!dateValue) return undefined;
  const [year, month, day] = dateValue.split('-').map(Number);
  const date = endOfDay
    ? new Date(year, month - 1, day, 23, 59, 59, 999)
    : new Date(year, month - 1, day, 0, 0, 0, 0);
  return Number.isNaN(date.getTime()) ? undefined : date.toISOString();
}

/** 当前筛选对应的时间范围；「全部」不下发时间参数 */
function rangeQuery(): { started_from?: string; started_to?: string } {
  if (preset.value === 'all') return {};
  const days = presetDays();
  const fromValue = days ? daysAgo(days - 1) : customFrom.value;
  const toValue = days ? daysAgo(0) : customTo.value;
  return { started_from: localBoundary(fromValue, false), started_to: localBoundary(toValue, true) };
}

// 非「自定义」时起止日期按预设算出来展示（与原型一致：只读但可见）
const displayFrom = computed(() => {
  if (preset.value === 'custom') return customFrom.value;
  const days = presetDays();
  return days ? daysAgo(days - 1) : '';
});
const displayTo = computed(() => {
  if (preset.value === 'custom') return customTo.value;
  const days = presetDays();
  return days ? daysAgo(0) : '';
});

const statusChips = computed(() => [
  { value: '', label: t('sop.runs.statusAll') },
  { value: 'running', label: t('sop.runs.statusRunning') },
  { value: 'queued', label: t('sop.runs.statusQueued') },
  { value: 'waiting', label: t('sop.runs.statusWaiting') },
  { value: 'succeeded', label: t('sop.runs.statusSucceeded') },
  { value: 'failed', label: t('sop.runs.statusFailed') },
]);

// 取值与后端 trigger_kind 一致：manual / item_schedule / schedule / api / child_run
const triggerOptions = computed(() => [
  { value: '', label: t('sop.runs.triggerAll') },
  { value: 'manual', label: t('sop.runs.triggerManual') },
  { value: 'item_schedule', label: t('sop.runs.triggerScheduled') },
  { value: 'schedule', label: t('sop.runs.triggerBatch') },
  { value: 'api', label: t('sop.runs.triggerApi') },
  { value: 'child_run', label: t('sop.runs.triggerChild') },
]);

const rangeOptions = computed(() => [
  { value: '7', label: t('sop.runs.range7') },
  { value: '30', label: t('sop.runs.range30') },
  { value: '90', label: t('sop.runs.range90') },
  { value: 'all', label: t('sop.runs.rangeAll') },
  { value: 'custom', label: t('sop.runs.rangeCustom') },
]);

const activeCount = computed(
  () =>
    (stats.value.status_counts?.running || 0) +
    (stats.value.status_counts?.queued || 0) +
    (stats.value.status_counts?.waiting || 0) +
    (stats.value.status_counts?.paused || 0),
);

const tokenText = computed(() => {
  const tokens = stats.value.total_tokens || 0;
  return tokens >= 1000 ? `${(tokens / 1000).toFixed(1)}k` : String(tokens);
});

const lastPage = computed(() => Math.max(1, Math.ceil(total.value / PAGE_SIZE)));

/**
 * 页码窗口：始终带首末页，当前页左右各留一页，不连续处插省略号。
 * 页数很多时也只渲染 3~5 个数字按钮，形态与原型「1 … 26」一致。
 */
function buildPageWindow(current: number, last: number): PageCell[] {
  if (last <= 7) {
    return Array.from({ length: last }, (_, index) => ({
      key: `p${index + 1}`,
      label: String(index + 1),
      value: index + 1,
    }));
  }
  const picks = Array.from(new Set([1, current - 1, current, current + 1, last]))
    .filter((value) => value >= 1 && value <= last)
    .sort((a, b) => a - b);
  const cells: PageCell[] = [];
  picks.forEach((value, index) => {
    if (index > 0 && value - picks[index - 1] > 1) {
      cells.push({ key: `gap${value}`, label: '···', value: null });
    }
    cells.push({ key: `p${value}`, label: String(value), value });
  });
  return cells;
}

const pageWindow = computed(() => buildPageWindow(page.value, lastPage.value));

const totalText = computed(() => {
  const n = total.value.toLocaleString();
  const days = presetDays();
  // 「全部」「自定义」没有单一跨度可写，只报总条数
  return days ? t('sop.runs.totalRecent', { n, days }) : t('sop.runs.totalAll', { n });
});

/** 跳过原因：优先 i18n（后端 reason 键），未知原因退回后端给的中文标签 */
function skipReasonLabel(reason: string): string {
  if (reason === 'overlap') return t('sop.runs.skipReasonOverlap');
  if (reason === 'terminal') return t('sop.runs.skipReasonTerminal');
  return skips.value.find((item) => item.reason === reason)?.reason_label || reason || '—';
}

/** 取 24h 窗口内出现次数最多的原因做提示条摘要，避免写死单一原因 */
const skipTopReason = computed(() => {
  const counts = new Map<string, number>();
  skips.value.forEach((skip) => counts.set(skip.reason, (counts.get(skip.reason) || 0) + 1));
  let topReason = '';
  let topCount = 0;
  counts.forEach((count, reason) => {
    if (count > topCount) {
      topCount = count;
      topReason = reason;
    }
  });
  return topReason ? skipReasonLabel(topReason) : '';
});

function runStatusLabel(value: string): string {
  return (RUN_STATUS_LABELS as Record<string, string>)[value] || value;
}

function shortId(id: string): string {
  return id ? id.slice(0, 8) : '—';
}

function formatTime(value: string | null): string {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

/** 表格「耗时」小字：只展示后端回传的执行时长，进行中不臆造已跑时间 */
function durationText(run: SopRun): string {
  const ms = run.execution_duration_ms || 0;
  if (ms <= 0) return '';
  const totalSeconds = Math.round(ms / 1000);
  const minutes = Math.floor(totalSeconds / 60);
  const seconds = totalSeconds % 60;
  return minutes ? `${minutes}m${String(seconds).padStart(2, '0')}s` : `${seconds}s`;
}

function itemOf(itemId: string): SopItem | undefined {
  return itemId ? itemsMap.value[itemId] : undefined;
}

function templateLabel(templateId: string): string {
  return (templates.value || []).find((tpl) => tpl.id === templateId)?.name || templateId || '—';
}

function templateVersion(templateId: string): number {
  return (templates.value || []).find((tpl) => tpl.id === templateId)?.version || 0;
}

/** 用量：总 token（k 缩写）+ 成本；两者都为空给「—」 */
function usageText(run: SopRun): string {
  const tokens = (run.usage?.input_tokens || 0) + (run.usage?.output_tokens || 0);
  const cost = run.usage?.cost_usd || 0;
  if (!tokens && !cost) return '—';
  const tokenPart = tokens >= 1000 ? `${(tokens / 1000).toFixed(1)}k tokens` : `${tokens} tokens`;
  return cost ? `${tokenPart} · $${cost.toFixed(2)}` : tokenPart;
}

async function loadRuns() {
  const projectId = currentProjectId.value;
  if (!projectId) {
    rows.value = [];
    total.value = 0;
    return;
  }
  loading.value = true;
  try {
    const result = await listRunsPaged({
      project_id: projectId,
      status: status.value || undefined,
      keyword: keyword.value || undefined,
      trigger_kind: triggerKind.value || undefined,
      page: page.value,
      page_size: PAGE_SIZE,
      ...rangeQuery(),
    });
    rows.value = result.data;
    total.value = result.total;
    const last = Math.max(1, Math.ceil(result.total / PAGE_SIZE));
    // 换筛选或数据被删后当前页可能越界：退到最后一页重拉，避免停在空白页
    if (!result.data.length && page.value > last) {
      page.value = last;
      await loadRuns();
    }
  } catch {
    rows.value = [];
    total.value = 0;
  } finally {
    loading.value = false;
  }
}

/** 筛选一变就回第 1 页，否则会停在旧页码上看到空白 */
async function reloadFromFirstPage() {
  page.value = 1;
  await loadRuns();
}

async function loadStats() {
  try {
    stats.value = await runStats(currentProjectId.value || undefined);
  } catch {
    stats.value = { success_rate: 0, finished_count: 0, total_count: 0, total_tokens: 0, status_counts: {} };
  }
}

/** 运行表只存 item_id：取一次事项列表做本地映射，用于展示标题与编号 */
async function loadItemsMap() {
  const projectId = currentProjectId.value;
  if (!projectId) {
    itemsMap.value = {};
    return;
  }
  try {
    const list = await listItems(projectId);
    itemsMap.value = Object.fromEntries(list.map((item) => [item.id, item]));
  } catch {
    itemsMap.value = {};
  }
}

async function loadSkips() {
  try {
    skips.value = await listScheduleSkips();
  } catch {
    skips.value = [];
  }
}

function pickStatus(value: string) {
  if (status.value === value) return;
  status.value = value;
  void reloadFromFirstPage();
}

function onTriggerChange(value: unknown) {
  triggerKind.value = String(value ?? '');
  void reloadFromFirstPage();
}

function onPresetChange(value: unknown) {
  const next = String(value ?? '7') as RangePreset;
  if (next === preset.value) return;
  // 切到「自定义」时用上一个预设算出的区间做初值，用户在此基础上微调
  if (next === 'custom') {
    customFrom.value = displayFrom.value || daysAgo(DEFAULT_DAYS - 1);
    customTo.value = displayTo.value || daysAgo(0);
  }
  preset.value = next;
  void reloadFromFirstPage();
}

function onDateChange(edge: 'from' | 'to', event: Event) {
  const value = (event.target as HTMLInputElement).value;
  if (!value) return;
  if (edge === 'from') customFrom.value = value;
  else customTo.value = value;
  void reloadFromFirstPage();
}

function applyKeyword() {
  keyword.value = keywordInput.value.trim();
  void reloadFromFirstPage();
}

/** 清空按钮：直接回到不带关键词的列表 */
function clearKeyword() {
  if (!keywordInput.value && !keyword.value) return;
  keywordInput.value = '';
  keyword.value = '';
  void reloadFromFirstPage();
}

function resetFiltersToDefault() {
  status.value = '';
  keywordInput.value = '';
  keyword.value = '';
  triggerKind.value = '';
  preset.value = '7';
  customFrom.value = daysAgo(DEFAULT_DAYS - 1);
  customTo.value = daysAgo(0);
  page.value = 1;
}

function resetFilters() {
  resetFiltersToDefault();
  void loadRuns();
}

function goPage(value: number) {
  if (value < 1 || value > lastPage.value || value === page.value) return;
  page.value = value;
  void loadRuns();
}

async function refreshAll() {
  refreshing.value = true;
  try {
    await Promise.all([loadRuns(), loadStats(), store.loadTemplates(), loadItemsMap(), loadSkips()]);
  } finally {
    refreshing.value = false;
  }
}

async function retry(run: SopRun) {
  retrying.value = run.id;
  try {
    await retryRun(run.id);
    MessagePlugin.success(t('sop.runsList.retried'));
    await refreshAll();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.runsList.retryFailed'));
  } finally {
    retrying.value = '';
  }
}

function openRun(run: SopRun) {
  void router.push({ name: 'sopRunDetail', params: { id: run.id } });
}

function goApprovals() {
  void router.push({ name: 'sopApprovals' });
}

watch(
  () => currentProjectId.value,
  async () => {
    resetFiltersToDefault();
    store.runFilter = {};
    await refreshAll();
  },
);

onMounted(async () => {
  resetFiltersToDefault();
  await refreshAll();
  // 5s 轮询只刷当前页与统计；跳过提示条在手动刷新 / 切项目时更新
  stopPolling = store.startPolling(() => {
    void loadRuns();
    void loadStats();
  }, 5000);
});

onUnmounted(() => {
  stopPolling?.();
});
</script>

<style lang="less" scoped src="./sopRunList.less"></style>
