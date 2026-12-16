<template>
  <div class="sop-sched">
    <div class="sop-sched-page">
      <!-- 开篇：清单身份 + 状态统计（点格即筛，末格与其它项交叉计数） -->
      <section class="sop-brief sop-rise">
        <div class="sop-brief-main">
          <div class="sop-eyebrow">
            <i class="sop-pulse" />
            {{ $t('sop.sched.title') }}
            <span class="sop-eyebrow-date">{{ todayLabel }}</span>
          </div>
          <h2 class="sop-brief-title">{{ $t('sop.sched.count', { n: items.length }) }}</h2>
          <p class="sop-brief-sub">{{ $t('sop.sched.desc') }}</p>
        </div>

        <div class="sop-stats">
          <button
            v-for="cell in statCells"
            :key="cell.key"
            type="button"
            class="sop-stat"
            :class="[cell.cls, { 'is-on': statKey === cell.key }]"
            :title="cell.key === 'attention' ? undefined : cell.hint"
            @click="pickStat(cell.key)"
          >
            <span class="sop-stat-k">
              <i />
              {{ cell.label }}
            </span>
            <!-- 「需处理」是交叉计数：口径挂在气泡里。原生 title 会被按钮上的空 title 吞掉，改用组件 tooltip -->
            <t-tooltip v-if="cell.key === 'attention'" :content="cell.hint" placement="top">
              <span class="sop-stat-info">i</span>
            </t-tooltip>
            <span class="sop-stat-v">{{ cell.count }}</span>
          </button>
        </div>
      </section>

      <!-- 筛选行：客户端过滤（统计带计的是全量，服务端分页无法给出稳定计数） -->
      <section class="sop-toolbar sop-rise">
        <t-input v-model="keyword" class="sop-search" :placeholder="$t('sop.sched.searchPlaceholder')" clearable />
        <t-select
          v-model="freqFilter"
          class="sop-flt"
          :class="{ 'is-active': !!freqFilter }"
          :options="freqOptions"
          :placeholder="$t('sop.sched.filterFreqAll')"
        />
        <t-select
          v-model="ownerFilter"
          class="sop-flt"
          :class="{ 'is-active': !!ownerFilter }"
          :options="ownerOptions"
          :placeholder="$t('sop.sched.filterOwnerAll')"
        />
        <t-select
          v-model="resultFilter"
          class="sop-flt"
          :class="{ 'is-active': !!resultFilter }"
          :options="resultOptions"
          :placeholder="$t('sop.sched.filterResultAll')"
        />
        <span class="sop-toolbar-note">{{ $t('sop.sched.filterHint') }}</span>
        <span class="sop-toolbar-spacer" />
        <!-- 本页不提供「新建」：加入清单固定回事项页完成 -->
        <t-button class="sop-btn" size="small" variant="outline" @click="goItems">
          {{ $t('sop.sched.actionJoin') }}
        </t-button>
      </section>

      <!-- 台账：一行一条定时事项，状态轨在行首 -->
      <section class="sop-ledger sop-rise">
        <div class="sop-table-wrap">
          <table class="sop-table">
            <thead>
              <tr>
                <th class="col-no">{{ $t('sop.sched.colNo') }}</th>
                <th class="col-name">{{ $t('sop.sched.colName') }}</th>
                <th class="col-freq">{{ $t('sop.sched.colFreq') }}</th>
                <th class="col-next">{{ $t('sop.sched.colNext') }}</th>
                <th class="col-last">{{ $t('sop.sched.colLastRound') }}</th>
                <th class="col-num">
                  <t-tooltip :content="$t('sop.sched.colSuccessHint')">
                    <span>{{ $t('sop.sched.colSuccess') }}</span>
                  </t-tooltip>
                </th>
                <th class="col-fails">
                  <!-- 只记「连续」失败：成功一次即清零，达到 3 次后端自动暂停 -->
                  <t-tooltip :content="$t('sop.sched.colFailsHint')">
                    <span>{{ $t('sop.sched.colFails') }}</span>
                  </t-tooltip>
                </th>
                <th class="col-owner">{{ $t('sop.sched.colOwner') }}</th>
                <th class="col-actions">{{ $t('sop.sched.colActions') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in rows" :key="row.id" class="sop-row" :class="rowCls(row)">
                <td class="col-no">{{ row.no || '—' }}</td>
                <td class="col-name">
                  <button type="button" class="sop-sched-name" @click="openConfig(row)">{{ row.title }}</button>
                  <span class="sop-sched-sub">
                    <span>{{ subTemplate(row) }}</span>
                    <template v-if="row.schedule_status === 'unconfigured'">
                      <span> · {{ draftSub(row) }}</span>
                    </template>
                    <template v-else>
                      <span> · </span>
                      <button type="button" class="sop-sched-link" @click.stop="openArtifacts(row)">
                        {{ $t('sop.sched.subArtifacts', { n: row.scheduled_artifact_count || 0 }) }}
                      </button>
                    </template>
                  </span>
                </td>
                <td class="col-freq">
                  <span v-if="row.schedule_status === 'unconfigured'" class="sop-pill sop-pill--gray">
                    {{ $t('sop.sched.statusUnconfigured') }}
                  </span>
                  <span v-else class="sop-sched-freq">{{ freqText(row) }}</span>
                </td>
                <td class="col-next">
                  <span class="sop-cell">
                    <template v-if="row.schedule_status === 'unconfigured'">
                      <span class="sop-cell-t is-muted">—</span>
                      <span class="sop-sched-sub">{{ $t('sop.sched.nextPending') }}</span>
                    </template>
                    <template v-else-if="row.schedule_status === 'paused'">
                      <span class="sop-cell-t is-amber">{{ $t('sop.sched.statusPaused') }}</span>
                      <!-- 暂停原因直接写在行内：这是本页唯一需要展示的「为什么没在跑」 -->
                      <span class="sop-sched-sub">{{ pauseReasonLabel(row) }}</span>
                    </template>
                    <template v-else>
                      <span class="sop-cell-t">{{ shortTime(row.schedule_next_run_at) }}</span>
                      <span class="sop-sched-sub">{{ approxNext(row.schedule_next_run_at) }}</span>
                    </template>
                  </span>
                </td>
                <td class="col-last">
                  <!-- 「最近一轮」只看定时轮次：事项主线轮次属于事项页的账 -->
                  <span class="sop-cell">
                    <span class="sop-run" :class="runDotClass(row.scheduled_last_run_status)">
                      <i />{{ runStatusLabel(row.scheduled_last_run_status) }}
                    </span>
                    <span class="sop-sched-sub">{{ shortTime(row.schedule_last_run_at) }}</span>
                  </span>
                </td>
                <td class="col-num">
                  <template v-if="row.schedule_status === 'unconfigured'">
                    <span class="sop-muted">—</span>
                    <span class="sop-sched-sub">{{ $t('sop.sched.successNever') }}</span>
                  </template>
                  <span v-else>{{ row.schedule_success_count || 0 }}</span>
                </td>
                <td class="col-fails">
                  <span class="sop-fails" :class="{ 'is-bad': (row.schedule_consecutive_fails || 0) > 0 }">
                    {{ $t('sop.sched.failRatio', { n: row.schedule_consecutive_fails || 0, max: FAIL_LIMIT }) }}
                  </span>
                </td>
                <td class="col-owner">
                  <span v-if="ownerName(row)" class="sop-owner">
                    <span class="sop-avatar">{{ ownerName(row).slice(0, 1) }}</span>
                    {{ ownerName(row) }}
                  </span>
                  <span v-else class="sop-muted">—</span>
                </td>
                <td class="col-actions">
                  <div class="sop-acts">
                    <!-- 按钮按状态准入：待配置只能先配时间；暂停态失败时给「查看失败」 -->
                    <template v-if="row.schedule_status === 'unconfigured'">
                      <t-button class="sop-act sop-act--pri" size="small" theme="primary" @click="openConfig(row)">
                        {{ $t('sop.sched.actionConfigure') }}
                      </t-button>
                      <t-button
                        class="sop-act sop-act--del"
                        size="small"
                        variant="text"
                        theme="danger"
                        @click="askRemove(row)"
                      >
                        {{ $t('sop.sched.actionRemove') }}
                      </t-button>
                    </template>
                    <template v-else-if="row.schedule_status === 'paused'">
                      <t-button
                        v-if="row.scheduled_last_run_status === 'failed'"
                        class="sop-act sop-act--ghost"
                        size="small"
                        variant="outline"
                        @click="openFailure(row)"
                      >
                        {{ $t('sop.sched.actionViewFailure') }}
                      </t-button>
                      <t-button class="sop-act sop-act--pri" size="small" theme="primary" @click="toggleState(row, true)">
                        {{ $t('sop.sched.actionResume') }}
                      </t-button>
                      <t-button
                        class="sop-act sop-act--del"
                        size="small"
                        variant="text"
                        theme="danger"
                        @click="askRemove(row)"
                      >
                        {{ $t('sop.sched.actionRemove') }}
                      </t-button>
                    </template>
                    <template v-else>
                      <!-- 上一轮还在途时置灰：后端会直接拒绝，不该让用户点了才看到报错 -->
                      <t-button
                        class="sop-act sop-act--pri"
                        size="small"
                        theme="primary"
                        :disabled="hasRunInFlight(row)"
                        :loading="runningId === row.id"
                        :title="hasRunInFlight(row) ? $t('sop.sched.runInFlightHint') : ''"
                        @click="runNow(row)"
                      >
                        {{ $t('sop.sched.actionRunNow') }}
                      </t-button>
                      <t-button class="sop-act sop-act--ghost" size="small" variant="outline" @click="toggleState(row, false)">
                        {{ $t('sop.sched.actionPause') }}
                      </t-button>
                      <t-button
                        v-if="row.scheduled_last_run_status === 'failed'"
                        class="sop-act sop-act--ghost"
                        size="small"
                        variant="outline"
                        @click="openFailure(row)"
                      >
                        {{ $t('sop.sched.actionViewFailure') }}
                      </t-button>
                      <t-button
                        class="sop-act sop-act--del"
                        size="small"
                        variant="text"
                        theme="danger"
                        @click="askRemove(row)"
                      >
                        {{ $t('sop.sched.actionRemove') }}
                      </t-button>
                    </template>
                  </div>
                </td>
              </tr>
              <tr v-if="!rows.length">
                <td colspan="9" class="sop-sched-empty">
                  <div class="sop-sched-empty-title">
                    {{ items.length ? $t('sop.sched.emptyFiltered') : $t('sop.sched.empty') }}
                  </div>
                  <div v-if="!items.length" class="sop-sched-empty-hint">{{ $t('sop.sched.emptyHint') }}</div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div class="sop-sched-count">{{ $t('sop.sched.count', { n: rows.length }) }}</div>
      </section>

    <!-- 定时配置抽屉：待配置（创建草稿）与已配置（改频率）共用 -->
    <t-drawer
      v-model:visible="configVisible"
      size="480px"
      :footer="false"
      :header="false"
      @close="closeConfig"
    >
      <div v-if="editing" class="sop-sched-drawer">
        <header class="sop-sched-dh">
          <div class="sop-sched-dh-title">{{ $t('sop.sched.drawerTitle') }}</div>
          <div class="sop-sched-dh-item">{{ editing.no }} · {{ editing.title }}</div>
          <div class="sop-sched-dh-meta">
            <span class="sop-pill" :class="statusPillClass(editing.schedule_status)">
              {{ statusLabel(editing.schedule_status) }}
            </span>
            <span>{{ subTemplate(editing) }}</span>
          </div>
        </header>

        <section class="sop-sched-sec">
          <div class="sop-sched-sec-label">{{ $t('sop.sched.drawerFreq') }}</div>
          <div class="sop-sched-chips">
            <button
              v-for="chip in FREQ_CHIPS"
              :key="chip.key"
              type="button"
              class="sop-sched-chip"
              :class="{ 'sop-sched-chip--on': form.kind === chip.key }"
              @click="form.kind = chip.key"
            >
              {{ $t(chip.labelKey) }}
            </button>
          </div>
        </section>

        <section class="sop-sched-sec">
          <div class="sop-sched-sec-label">{{ $t('sop.sched.drawerTime') }}</div>
          <!-- 每一档只放出该频率需要的控件，避免同时摆一堆用不上的输入框 -->
          <div class="sop-sched-ctl">
            <template v-if="form.kind === 'daily'">
              <t-time-picker v-model="form.time" format="HH:mm" :clearable="false" />
              <span>{{ $t('sop.sched.ctlDaily') }}</span>
            </template>
            <template v-else-if="form.kind === 'weekdays'">
              <t-time-picker v-model="form.time" format="HH:mm" :clearable="false" />
              <span>{{ $t('sop.sched.ctlWeekdays') }}</span>
            </template>
            <template v-else-if="form.kind === 'weekly'">
              <div class="sop-sched-dow">
                <button
                  v-for="dow in DOW_ORDER"
                  :key="dow"
                  type="button"
                  class="sop-sched-dow-btn"
                  :class="{ 'sop-sched-dow-btn--on': form.weekday === dow }"
                  @click="form.weekday = dow"
                >
                  {{ dowLabel(dow) }}
                </button>
              </div>
              <t-time-picker v-model="form.time" format="HH:mm" :clearable="false" />
            </template>
            <template v-else-if="form.kind === 'monthly'">
              <span>{{ $t('sop.sched.ctlMonthlyPrefix') }}</span>
              <t-input-number v-model="form.monthDay" :min="1" :max="31" theme="column" />
              <span>{{ $t('sop.sched.ctlMonthlySuffix') }}</span>
              <t-time-picker v-model="form.time" format="HH:mm" :clearable="false" />
            </template>
            <template v-else-if="form.kind === 'hourly'">
              <span>{{ $t('sop.sched.ctlHourlyPrefix') }}</span>
              <t-input-number v-model="form.minute" :min="0" :max="59" theme="column" />
              <span>{{ $t('sop.sched.ctlHourlySuffix') }}</span>
            </template>
            <template v-else-if="form.kind === 'once'">
              <t-date-picker v-model="form.onceDay" format="YYYY-MM-DD" value-type="YYYY-MM-DD" :clearable="false" />
              <t-time-picker v-model="form.onceTime" format="HH:mm" :clearable="false" />
            </template>
            <template v-else>
              <t-input v-model="form.cron" class="sop-sched-cron" placeholder="0 9 * * *" />
              <span class="sop-sched-ctl-hint">{{ $t('sop.sched.ctlCronHint') }}</span>
            </template>
          </div>
        </section>

        <section class="sop-sched-sec">
          <div class="sop-sched-sec-label">{{ $t('sop.sched.drawerTimezone') }}</div>
          <t-select v-model="form.timezone" :options="TIMEZONES" />
        </section>

        <section class="sop-sched-sec">
          <div class="sop-sched-sec-label">{{ $t('sop.sched.drawerOwner') }}</div>
          <t-input v-model="form.owner" :placeholder="$t('sop.sched.drawerOwnerPlaceholder')" />
        </section>

        <section class="sop-sched-sec">
          <div class="sop-sched-sec-label">{{ $t('sop.sched.drawerRule') }}</div>
          <div class="sop-sched-rule">{{ $t('sop.sched.drawerRuleValue') }}</div>
          <div class="sop-sched-kv">
            <span>{{ $t('sop.sched.drawerNext') }}</span>
            <span>{{ editing.schedule_next_run_at ? longTime(editing.schedule_next_run_at) : '—' }}</span>
          </div>
          <div class="sop-sched-kv">
            <span>{{ $t('sop.sched.drawerFails') }}</span>
            <span>{{ editing.schedule_consecutive_fails || 0 }} / {{ FAIL_LIMIT }}</span>
          </div>
        </section>

        <footer class="sop-sched-drawer-foot">
          <t-button class="sop-btn sop-btn--del" size="small" variant="text" theme="danger" @click="askRemove(editing)">
            {{ $t('sop.sched.drawerRemove') }}
          </t-button>
          <span class="sop-sched-spacer" />
          <t-button class="sop-btn" size="small" variant="outline" @click="closeConfig">
            {{ $t('sop.sched.cancel') }}
          </t-button>
          <t-button class="sop-btn sop-btn--pri" size="small" theme="primary" :loading="saving" @click="saveConfig">
            {{ $t('sop.sched.drawerSave') }}
          </t-button>
        </footer>
      </div>
    </t-drawer>

    <!-- 移除确认：只清定时，事项与历史都留着 -->
    <t-dialog
      v-model:visible="removeVisible"
      :header="$t('sop.sched.removeTitle')"
      :confirm-btn="{ content: $t('sop.sched.removeConfirm'), theme: 'danger', loading: removing }"
      :cancel-btn="{ content: $t('sop.sched.cancel') }"
      @confirm="confirmRemove"
    >
      <div class="sop-sched-confirm">
        <p>{{ $t('sop.sched.removeBody', { name: removeTarget?.title || '' }) }}</p>
        <p class="sop-sched-confirm-keep">{{ $t('sop.sched.removeKeep') }}</p>
      </div>
    </t-dialog>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import { storeToRefs } from 'pinia';
import { MessagePlugin } from 'tdesign-vue-next';
import {
  configureItemSchedule,
  createRun,
  leaveItemSchedule,
  listItems,
  listRuns,
  setItemScheduleState,
  type RunStatus,
  type ScheduleStatus,
  type SopItemWithDerived,
} from '@/api/sop';
import { hasRunInFlight, RUN_STATUS_LABELS } from '@/api/sop/helpers';
import { useSopStore } from '@/stores/sop';
import { weekdayName, zonedWallClock } from '@/utils/automationSchedule';
import {
  applyCron,
  buildScheduleInput,
  createScheduleForm,
  DEFAULT_TZ,
  DOW_ORDER,
  FREQ_CHIPS,
  freqText as freqTextOf,
  freqKindOf,
  pad2,
  TIMEZONES,
  type FreqFilter,
  type ScheduleForm,
} from './components/sopScheduleFreq';

/** 连续失败达到该值后端会自动暂停（与后端一致，仅用于展示 N / 3） */
const FAIL_LIMIT = 3;
const PAGE_SIZE = 200;

type StatKey = 'all' | 'enabled' | 'unconfigured' | 'paused' | 'attention';

const { t, locale } = useI18n();
const router = useRouter();
const store = useSopStore();
const { templates } = storeToRefs(store);

const items = ref<SopItemWithDerived[]>([]);
const loading = ref(false);
const keyword = ref('');
const statKey = ref<StatKey>('all');
const freqFilter = ref<FreqFilter>('');
const ownerFilter = ref('');
const resultFilter = ref('');

const runningId = ref('');
const saving = ref(false);
const removing = ref(false);

const configVisible = ref(false);
const editing = ref<SopItemWithDerived | null>(null);
const removeVisible = ref(false);
const removeTarget = ref<SopItemWithDerived | null>(null);

const form = ref<ScheduleForm>(createScheduleForm());

// ---- 频率 ↔ cron 转换、频率文案：纯函数统一放在 components/sopScheduleFreq.ts ----

const dowLabel = (day: number) => weekdayName(day, locale.value);

/** 频率文案需要注入 i18n 与星期文案，这里包一层，模板调用方式保持不变 */
const freqText = (row: SopItemWithDerived) => freqTextOf(row, t, dowLabel);

// ---- 列表与筛选 ----

const templateMap = computed(() => new Map((templates.value || []).map((tpl) => [tpl.id, tpl])));

function templateOf(row: SopItemWithDerived) {
  return templateMap.value.get(row.template_id);
}

function subTemplate(row: SopItemWithDerived): string {
  const tpl = templateOf(row);
  return t('sop.sched.subTpl', {
    name: tpl?.name || t('sop.sched.subTemplateUnbound'),
    n: tpl?.definition?.nodes?.length || 0,
  });
}

/** 待配置行显示「加入于 X（已 N 天未配置）」，天数按加入时间算 */
function draftSub(row: SopItemWithDerived): string {
  if (!row.schedule_added_at) return t('sop.sched.subDraftNoDate');
  const added = new Date(row.schedule_added_at);
  const days = Math.max(0, Math.floor((Date.now() - added.getTime()) / 86400000));
  return t('sop.sched.subDraftAdded', { at: shortTime(row.schedule_added_at), n: days });
}

/** 「需处理」与其它项交叉计数：最近一轮失败或已暂停 */
const needsAttention = (row: SopItemWithDerived) =>
  row.schedule_status === 'paused' ||
  (row.schedule_consecutive_fails || 0) > 0 ||
  row.scheduled_last_run_status === 'failed';

/** 暂停原因文案：与后端 schedule_pause_reason 一一对应 */
const PAUSE_REASON_KEYS: Record<string, string> = {
  manual: 'sop.sched.pauseManual',
  fails: 'sop.sched.pauseFails',
  reopen: 'sop.sched.pauseReopen',
  dispatch: 'sop.sched.pauseDispatch',
  once: 'sop.sched.pauseOnce',
};

/** 行内展示的暂停原因（缺省按手动暂停解释，避免出现空白副行） */
const pauseReasonLabel = (row: SopItemWithDerived) =>
  t(PAUSE_REASON_KEYS[row.schedule_pause_reason] || 'sop.sched.pauseManual');

const statCells = computed(() => {
  const all = items.value;
  return [
    {
      key: 'all' as StatKey,
      label: t('sop.sched.statAll'),
      hint: t('sop.sched.statAllHint'),
      cls: 's-all',
      count: all.length,
    },
    {
      key: 'enabled' as StatKey,
      label: t('sop.sched.statEnabled'),
      hint: t('sop.sched.statEnabledHint'),
      cls: 's-enabled',
      count: all.filter((row) => row.schedule_status === 'enabled').length,
    },
    {
      key: 'unconfigured' as StatKey,
      label: t('sop.sched.statUnconfigured'),
      hint: t('sop.sched.statUnconfiguredHint'),
      cls: 's-draft',
      count: all.filter((row) => row.schedule_status === 'unconfigured').length,
    },
    {
      key: 'paused' as StatKey,
      label: t('sop.sched.statPaused'),
      hint: t('sop.sched.statPausedHint'),
      cls: 's-paused',
      count: all.filter((row) => row.schedule_status === 'paused').length,
    },
    {
      key: 'attention' as StatKey,
      label: t('sop.sched.statAttention'),
      hint: t('sop.sched.statAttentionHint'),
      cls: 's-fail',
      count: all.filter(needsAttention).length,
    },
  ];
});

const freqOptions = computed(() => [
  { value: '', label: t('sop.sched.filterFreqAll') },
  { value: 'daily', label: t('sop.sched.chipDaily') },
  { value: 'weekdays', label: t('sop.sched.chipWeekdays') },
  { value: 'weekly', label: t('sop.sched.chipWeekly') },
  { value: 'monthly', label: t('sop.sched.chipMonthly') },
  { value: 'hourly', label: t('sop.sched.chipHourly') },
  { value: 'once', label: t('sop.sched.chipOnce') },
  { value: 'interval', label: t('sop.sched.chipInterval') },
  { value: 'custom', label: t('sop.sched.chipCustom') },
]);

const ownerOptions = computed(() => {
  const owners = Array.from(
    new Set(items.value.map((row) => row.schedule_owner || row.owner).filter((value) => !!value)),
  ).sort();
  return [{ value: '', label: t('sop.sched.filterOwnerAll') }, ...owners.map((owner) => ({ value: owner, label: owner }))];
});

const resultOptions = computed(() => [
  { value: '', label: t('sop.sched.filterResultAll') },
  { value: 'succeeded', label: t('sop.sched.resultSuccess') },
  { value: 'failed', label: t('sop.sched.resultFailed') },
  { value: 'waiting', label: t('sop.sched.resultWaiting') },
]);

function pickStat(key: StatKey) {
  // 再点一次同一个状态即取消过滤，回到「全部」
  statKey.value = statKey.value === key ? 'all' : key;
}

const rows = computed(() => {
  const text = keyword.value.trim().toLowerCase();
  const list = items.value.filter((row) => {
    if (statKey.value === 'enabled' && row.schedule_status !== 'enabled') return false;
    if (statKey.value === 'unconfigured' && row.schedule_status !== 'unconfigured') return false;
    if (statKey.value === 'paused' && row.schedule_status !== 'paused') return false;
    if (statKey.value === 'attention' && !needsAttention(row)) return false;
    if (freqFilter.value && freqKindOf(row) !== freqFilter.value) return false;
    if (ownerFilter.value && (row.schedule_owner || row.owner) !== ownerFilter.value) return false;
    // 「最近结果」筛选只看定时轮次，与列口径保持一致
    if (resultFilter.value && row.scheduled_last_run_status !== resultFilter.value) return false;
    if (text) {
      const haystack = [row.no, row.title, row.schedule_owner, row.owner].join(' ').toLowerCase();
      if (!haystack.includes(text)) return false;
    }
    return true;
  });
  // 默认待配置排最前，其余按下次运行时间升序
  return list.slice().sort((a, b) => {
    const draftA = a.schedule_status === 'unconfigured' ? 0 : 1;
    const draftB = b.schedule_status === 'unconfigured' ? 0 : 1;
    if (draftA !== draftB) return draftA - draftB;
    const nextA = a.schedule_next_run_at ? Date.parse(a.schedule_next_run_at) : Number.MAX_SAFE_INTEGER;
    const nextB = b.schedule_next_run_at ? Date.parse(b.schedule_next_run_at) : Number.MAX_SAFE_INTEGER;
    return nextA - nextB;
  });
});

// ---- 展示辅助 ----

function shortTime(value?: string | null): string {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return `${pad2(date.getMonth() + 1)}-${pad2(date.getDate())} ${pad2(date.getHours())}:${pad2(date.getMinutes())}`;
}

function longTime(value?: string | null): string {
  if (!value) return '—';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

/** 下次运行的粗略距离，只做「约 N 小时后」这类提示 */
function approxNext(value?: string | null): string {
  if (!value) return '';
  const diff = Date.parse(value) - Date.now();
  if (Number.isNaN(diff)) return '';
  const minutes = Math.round(diff / 60000);
  if (minutes < 60) return t('sop.sched.nextInMinutes', { n: Math.max(1, minutes) });
  const hours = Math.round(minutes / 60);
  if (hours < 48) return t('sop.sched.nextInHours', { n: hours });
  return t('sop.sched.nextInDays', { n: Math.round(hours / 24) });
}

const runStatusLabel = (status: RunStatus | '') => (status ? RUN_STATUS_LABELS[status] : '—');

const statusLabel = (status: ScheduleStatus) =>
  status === 'enabled'
    ? t('sop.sched.statusEnabled')
    : status === 'paused'
      ? t('sop.sched.statusPaused')
      : t('sop.sched.statusUnconfigured');

function statusPillClass(status: ScheduleStatus) {
  if (status === 'enabled') return 'sop-pill--green';
  if (status === 'paused') return 'sop-pill--amber';
  return 'sop-pill--gray';
}

/** 开篇右上角的当天日期：纯呈现，取浏览器本地时区 */
const todayLabel = computed(() =>
  new Date().toLocaleDateString(locale.value, { year: 'numeric', month: '2-digit', day: '2-digit' }),
);

/** 负责人展示名：定时配置里填的优先，其次事项负责人 */
const ownerName = (row: SopItemWithDerived) => row.schedule_owner || row.owner || '';

/** 最近一轮状态 → 圆点配色类名（颜色只写在 less 令牌里） */
function runDotClass(status: RunStatus | ''): string {
  if (status === 'succeeded') return 'is-ok';
  if (status === 'failed') return 'is-fail';
  if (status === 'waiting' || status === 'paused') return 'is-wait';
  if (status === 'queued' || status === 'running') return 'is-run';
  return 'is-mute';
}

/** 行首状态轨：启用/待配置/暂停，连续失败达上限后由琥珀转红 */
function rowCls(row: SopItemWithDerived) {
  return [`is-${row.schedule_status}`, { 'is-bad-fails': (row.schedule_consecutive_fails || 0) >= FAIL_LIMIT }];
}

// ---- 数据加载 ----

async function load() {
  const projectId = store.currentProjectId;
  if (!projectId) {
    items.value = [];
    return;
  }
  loading.value = true;
  try {
    items.value = await listItems(projectId, { scheduled: true, page: 1, page_size: PAGE_SIZE });
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.sched.loadFailed'));
  } finally {
    loading.value = false;
  }
}

// ---- 行操作 ----

async function runNow(row: SopItemWithDerived) {
  const templateId = row.template_id || store.currentProject?.default_template_id || '';
  if (!templateId) {
    MessagePlugin.warning(t('sop.items.noTemplate'));
    return;
  }
  runningId.value = row.id;
  try {
    // trigger_kind 由后端置为 manual：立即运行不改下次运行时间，但计入成功次数
    // （加入定时之后的所有轮次都是这套节奏的产出）。
    // from_schedule=true 让后端豁免「终态事项不可触发」——闭环正是定时的前提。
    await createRun({ item_id: row.id, template_id: templateId, from_schedule: true });
    MessagePlugin.success(t('sop.sched.runTriggered'));
    await load();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.sched.runFailed'));
  } finally {
    runningId.value = '';
  }
}

async function toggleState(row: SopItemWithDerived, enabled: boolean) {
  try {
    await setItemScheduleState(row.id, enabled);
    MessagePlugin.success(enabled ? t('sop.sched.resumeDone') : t('sop.sched.pauseDone'));
    await load();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.sched.stateFailed'));
  }
}

/** 查看失败：取该事项最近一次失败运行，直接进运行详情 */
async function openFailure(row: SopItemWithDerived) {
  try {
    const runs = await listRuns({ item_id: row.id, status: 'failed', page: 1, page_size: 1 });
    if (!runs.length) {
      MessagePlugin.info(t('sop.sched.noFailedRun'));
      return;
    }
    await router.push({ name: 'sopRunDetail', params: { id: runs[0].id } });
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.sched.loadFailed'));
  }
}

function openArtifacts(row: SopItemWithDerived) {
  router.push({
    name: 'sopItemArtifacts',
    params: { projectId: store.currentProjectId, itemId: row.id },
  });
}

function askRemove(row: SopItemWithDerived) {
  removeTarget.value = row;
  removeVisible.value = true;
}

async function confirmRemove() {
  const target = removeTarget.value;
  if (!target) return;
  removing.value = true;
  try {
    await leaveItemSchedule(target.id);
    MessagePlugin.success(t('sop.sched.removed'));
    removeVisible.value = false;
    removeTarget.value = null;
    if (editing.value?.id === target.id) configVisible.value = false;
    await load();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.sched.removeFailed'));
  } finally {
    removing.value = false;
  }
}

// ---- 配置抽屉 ----

function openConfig(row: SopItemWithDerived) {
  editing.value = row;
  form.value = createScheduleForm();
  form.value.timezone = row.schedule_timezone || DEFAULT_TZ;
  form.value.owner = row.schedule_owner || row.owner || '';
  if (row.schedule_mode === 'cron') applyCron(form.value, row.schedule_cron);
  else if (row.schedule_mode === 'once' && row.schedule_once_at) {
    // 已有的「仅一次」回填成该时区下的墙上时间
    const local = zonedWallClock(row.schedule_once_at, form.value.timezone);
    if (local) {
      form.value.kind = 'once';
      form.value.onceDay = local.slice(0, 10);
      form.value.onceTime = local.slice(11, 16);
    }
  } else if (row.schedule_mode === 'interval') {
    // 后端固定档位里只有 hourly / daily9 / weekly1 能用 chip 表达，其余落自定义 cron
    const key = row.schedule_interval_key;
    if (key === 'hourly') {
      form.value.kind = 'hourly';
      form.value.minute = 0;
    } else if (key === 'daily9') {
      form.value.kind = 'daily';
      form.value.time = '09:00';
    } else if (key === 'weekly1') {
      form.value.kind = 'weekly';
      form.value.weekday = 1;
      form.value.time = '09:00';
    } else {
      form.value.kind = 'custom';
      form.value.cron = key === '30m' ? '*/30 * * * *' : '*/15 * * * *';
    }
  }
  configVisible.value = true;
}

function closeConfig() {
  configVisible.value = false;
  editing.value = null;
}

async function saveConfig() {
  const target = editing.value;
  if (!target) return;
  const input = buildScheduleInput(form.value);
  if (!input) {
    MessagePlugin.warning(t('sop.sched.invalidFreq'));
    return;
  }
  saving.value = true;
  try {
    // configureItemSchedule 本身就是「保存并启用」语义：改频率会清零连续失败计数
    await configureItemSchedule(target.id, input);
    MessagePlugin.success(t('sop.sched.saved'));
    closeConfig();
    await load();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.sched.saveFailed'));
  } finally {
    saving.value = false;
  }
}

function goItems() {
  router.push({ name: 'sopItems' });
}

onMounted(async () => {
  await load();
  if (!templates.value?.length) {
    await store.loadTemplates();
  }
});

watch(
  () => store.currentProjectId,
  async () => {
    await load();
    if (!templates.value?.length) await store.loadTemplates();
  },
);
</script>

<style scoped lang="less">
@import './sopScheduleTab.less';
</style>
