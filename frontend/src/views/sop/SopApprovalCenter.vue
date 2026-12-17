<template>
  <!-- 审批中心：顶部三维汇总（执行 / 产出 / 进度）+ 方案 A 列表式待办 -->
  <div class="sop-approvals">
    <!-- ① 三维汇总：待审批不再只是一个数字 -->
    <section class="sop-summary">
      <!-- 执行情况 -->
      <article class="sum-card">
        <div class="sc-head">
          <i class="sc-dot is-exec" />
          {{ $t('sop.appr.sumExec') }}
          <span class="hint">{{ $t('sop.appr.sumExecHint') }}</span>
        </div>
        <div class="sc-main">
          <span class="big">{{ stat.pending_total }}</span>
          <span class="unit">{{ $t('sop.appr.sumPendingUnit') }}</span>
          <span v-if="oldestWait" class="sc-pill" :class="oldestWait.tone">
            {{ oldestWait.text }}
          </span>
        </div>
        <div class="sc-stack">
          <i
            v-for="seg in kindSegments"
            :key="seg.key"
            class="seg"
            :class="`is-${seg.key}`"
            :style="{ width: seg.width }"
            :title="`${seg.label} ${seg.count}`"
          />
        </div>
        <div class="sc-legend">
          <span v-for="seg in kindSegments" :key="seg.key">
            <em :class="`is-${seg.key}`" />{{ seg.label }} <b>{{ seg.count }}</b>
          </span>
        </div>
        <div class="sc-foot">
          <span>{{ $t('sop.appr.sumRuns', { n: stat.run_count }) }}</span>
          <span>{{ $t('sop.appr.sumItems', { n: stat.item_count }) }}</span>
          <span>{{ $t('sop.appr.sumProjects', { n: stat.project_count }) }}</span>
        </div>
      </article>

      <!-- 产出情况 -->
      <article class="sum-card">
        <div class="sc-head">
          <i class="sc-dot is-artifact" />
          {{ $t('sop.appr.sumArtifact') }}
          <span class="hint">{{ $t('sop.appr.sumArtifactHint') }}</span>
        </div>
        <div class="sc-main">
          <span class="big">{{ stat.artifact_total }}</span>
          <span class="unit">{{ $t('sop.appr.sumArtifactUnit') }}</span>
          <span v-if="stat.pending_ingest" class="sc-pill is-warn">
            {{ $t('sop.appr.sumPendingIngest', { n: stat.pending_ingest }) }}
          </span>
        </div>
        <div class="sc-sub">
          <span>{{ $t('sop.appr.sumIngested', { n: ingestedCount }) }}</span>
          <span>{{ $t('sop.appr.sumPendingIngest', { n: stat.pending_ingest }) }}</span>
        </div>
        <div class="sc-foot">
          <span v-if="stat.missing_artifact" class="is-warn">
            {{ $t('sop.appr.sumMissing', { n: stat.missing_artifact }) }}
          </span>
          <span v-else class="is-ok">{{ $t('sop.appr.sumNoMissing') }}</span>
        </div>
      </article>

      <!-- 进度情况 -->
      <article class="sum-card">
        <div class="sc-head">
          <i class="sc-dot is-progress" />
          {{ $t('sop.appr.sumProgress') }}
          <span class="hint">{{ $t('sop.appr.sumProgressHint') }}</span>
        </div>
        <div class="sc-main">
          <span class="big">{{ Math.round(stat.progress_percent) }}%</span>
          <span class="unit">{{ $t('sop.appr.sumProgressUnit') }}</span>
          <span v-if="stat.waiting_node_count" class="sc-pill">
            {{ $t('sop.appr.sumWaitingNodes', { n: stat.waiting_node_count }) }}
          </span>
        </div>
        <div class="sc-progress">
          <div class="lab">
            <span>{{ $t('sop.appr.sumNodes', { done: stat.progress_done, total: stat.progress_total }) }}</span>
            <b>{{ $t('sop.appr.sumAvgRun', { n: stat.avg_run_minutes }) }}</b>
          </div>
          <div class="bar"><i :style="{ width: `${clampPercent(stat.progress_percent)}%` }" /></div>
        </div>
      </article>
    </section>

    <!-- 类型筛选：左侧胶囊，右侧排序与刷新（原页头已并入上方三维汇总，不再重复报一次待办数） -->
    <div class="sop-chips">
      <button
        v-for="chip in kindChips"
        :key="chip.key"
        type="button"
        class="sop-fchip"
        :class="{ on: kindFilter === chip.key }"
        @click="kindFilter = chip.key"
      >
        {{ chip.label }}<b>{{ chip.count }}</b>
      </button>
      <div class="head-tools">
        <t-select
          v-model="sortKey"
          class="sop-sort"
          size="small"
          :options="sortOptions"
        />
        <t-button size="small" variant="outline" shape="square" :loading="refreshing" @click="refresh">
          <template #icon><t-icon name="refresh" /></template>
        </t-button>
      </div>
    </div>

    <div v-if="loading && !entries.length" class="sop-approvals-empty">{{ $t('sop.appr.loading') }}</div>
    <div v-else-if="!visibleEntries.length" class="sop-approvals-empty">{{ $t('sop.appr.empty') }}</div>

    <!-- ② 方案 A：列表式卡片 -->
    <ul v-else class="sop-approvals-list">
      <li
        v-for="entry in visibleEntries"
        :key="entryKey(entry)"
        class="sop-approval"
        :data-urgency="urgencyOf(entry)"
      >
        <span class="ap-rail" />
        <div class="ap-body">
          <!-- 身份行：类型 / 标题 / 项目·事项 / 等待时长 -->
          <div class="ap-r1">
            <!-- 事项级定时运行产生的审批打「定时」标，其余来源不打，便于值班时一眼挑出无人值守卡住的流程 -->
            <span v-if="entry.trigger_kind === 'item_schedule'" class="ap-trigger">
              <i class="dot" />{{ $t('sop.appr.triggerScheduled') }}
            </span>
            <span class="sop-kind" :class="`is-${entry.kind}`">{{ kindLabel(entry.kind) }}</span>
            <b class="ap-title" :title="entry.title">{{ entry.title }}</b>
            <span v-if="entry.title && (entry.project_name || entry.item_title)" class="ap-sep" aria-hidden="true">·</span>
            <span class="ap-where">
              <template v-if="entry.project_name">{{ entry.project_name }}</template>
              <template v-if="entry.project_name && entry.item_title"> · </template>
              <template v-if="entry.item_title">{{ entry.item_title }}</template>
            </span>
            <span class="ap-wait" :class="waitTone(entry.waiting_since)">
              {{ waitingText(entry.waiting_since) }}
            </span>
          </div>

          <!-- 原因行 -->
          <div v-if="entry.reason" class="ap-r2" :class="{ 'is-warn': entry.missing_artifact > 0 }">
            <span class="ico">{{ entry.missing_artifact > 0 ? '⚠' : 'ⓘ' }}</span>
            <span class="txt">{{ entry.reason }}</span>
            <button v-if="entry.run_id" type="button" class="ap-rid" @click="openRun(entry)">
              #{{ shortId(entry.run_id) }} →
            </button>
          </div>

          <!-- 指标行：进度 / 产出 / 运行（非 SOP 行不展示空指标） -->
          <div v-if="entry.kind === 'sop'" class="ap-metrics">
            <div class="metric">
              <span class="k">{{ $t('sop.appr.metricProgress', { node: entry.current_node || '—' }) }}</span>
              <div class="v">
                <div class="bar">
                  <i
                    :style="{ width: `${percentOf(entry)}%`, background: entry.missing_artifact ? 'var(--td-warning-color)' : 'var(--td-brand-color)' }"
                  />
                </div>
                <b>{{ entry.progress_done }}/{{ entry.progress_total }}</b>
                <span class="sub">{{ $t('sop.appr.metricNodeUnit') }}</span>
              </div>
            </div>
            <div class="metric">
              <span class="k">{{ $t('sop.appr.metricArtifact') }}</span>
              <div class="v">
                <b>{{ entry.artifact_count }}</b>
                <span class="sub">{{ $t('sop.appr.metricArtifactUnit') }}</span>
                <span v-if="entry.pending_ingest" class="mini-pill is-warn">
                  {{ $t('sop.appr.metricPendingIngest', { n: entry.pending_ingest }) }}
                </span>
                <span v-if="entry.missing_artifact" class="mini-pill is-danger">
                  {{ $t('sop.appr.metricMissing', { n: entry.missing_artifact }) }}
                </span>
              </div>
            </div>
            <div class="metric">
              <span class="k">{{ $t('sop.appr.metricRun') }}</span>
              <div class="v">
                <span class="mini-pill is-waiting">{{ runStateLabel(entry) }}</span>
                <span class="sub">{{ $t('sop.appr.metricRunFor', { n: entry.run_duration_minutes }) }}</span>
              </div>
            </div>
          </div>

          <!-- 操作行：左侧意见与次要动作、右侧主操作分组，宽屏不拉散、窄屏可整齐换行 -->
          <div class="ap-actions">
            <template v-if="entry.kind === 'sop'">
              <template v-if="entry.actions.includes('approve')">
                <div class="ap-actions-main">
                  <t-input
                    v-model="comments[entry.ref_id]"
                    class="sop-comment"
                    :placeholder="$t('sop.appr.commentPlaceholder')"
                  />
                  <t-button
                    v-if="entry.actions.includes('rework')"
                    size="small"
                    variant="outline"
                    :loading="busy === entryKey(entry)"
                    @click="rework(entry)"
                  >
                    {{ $t('sop.appr.rework') }}
                  </t-button>
                  <div v-if="entry.actions.includes('reject')" class="sop-reject-wrap">
                    <t-select
                      v-model="rejectTargets[entry.ref_id]"
                      class="sop-reject"
                      :class="{ 'is-set': !!rejectTargets[entry.ref_id] }"
                      size="small"
                      :options="rejectOptions(entry)"
                      :placeholder="$t('sop.appr.rejectTo')"
                    />
                    <t-button
                      size="small"
                      theme="danger"
                      variant="outline"
                      :loading="busy === entryKey(entry)"
                      :disabled="!rejectTargets[entry.ref_id]"
                      @click="reject(entry)"
                    >
                      {{ $t('sop.appr.reject') }}
                    </t-button>
                  </div>
                </div>
                <div class="ap-actions-end">
                  <t-button
                    size="small"
                    theme="primary"
                    :loading="busy === entryKey(entry)"
                    @click="approve(entry)"
                  >
                    {{ $t('sop.appr.approve') }}
                  </t-button>
                  <t-dropdown
                    :options="moreOptions(entry)"
                    trigger="click"
                    placement="bottom-right"
                    @click="(data: any) => onMore(entry, String(data.value))"
                  >
                    <t-button size="small" variant="text" shape="square" title="更多">
                      <template #icon><t-icon name="more" /></template>
                    </t-button>
                  </t-dropdown>
                </div>
              </template>
              <template v-else>
                <!-- 补充信息节点：只回答，不该出现「通过」 -->
                <div class="ap-actions-main">
                  <t-input
                    v-model="answers[entry.ref_id]"
                    class="sop-comment"
                    :placeholder="$t('sop.appr.answerPlaceholder')"
                  />
                </div>
                <div class="ap-actions-end">
                  <t-button
                    size="small"
                    theme="primary"
                    :loading="busy === entryKey(entry)"
                    :disabled="!answers[entry.ref_id]"
                    @click="answerPrompt(entry)"
                  >
                    {{ $t('sop.appr.submitAndContinue') }}
                  </t-button>
                  <t-button size="small" variant="text" @click="openRun(entry)">
                    {{ $t('sop.appr.openRun') }}
                  </t-button>
                </div>
              </template>
            </template>

            <template v-else-if="entry.kind === 'agent_prompt'">
              <div class="ap-actions-main">
                <t-input
                  v-model="answers[entry.ref_id]"
                  class="sop-comment"
                  :placeholder="$t('sop.appr.answerPlaceholder')"
                />
              </div>
              <div class="ap-actions-end">
                <t-button
                  size="small"
                  theme="primary"
                  :loading="busy === entryKey(entry)"
                  :disabled="!answers[entry.ref_id]"
                  @click="answerPrompt(entry)"
                >
                  {{ $t('sop.appr.answer') }}
                </t-button>
                <t-button size="small" variant="text" @click="openSession(entry)">
                  {{ $t('sop.appr.openSession') }}
                </t-button>
              </div>
            </template>

            <!-- 自动化审批：复用现有自动化页，不改动该模块 -->
            <template v-else>
              <div class="ap-actions-end">
                <t-button size="small" variant="outline" @click="openAutomation">
                  {{ $t('sop.appr.openAutomation') }}
                </t-button>
              </div>
            </template>
          </div>
        </div>
      </li>
    </ul>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import { storeToRefs } from 'pinia';
import { MessagePlugin } from 'tdesign-vue-next';
import {
  answerNode,
  approveNode,
  rejectNode,
  reworkNode,
  terminateNode,
  type ApprovalEntry,
} from '@/api/sop';
import { useSopStore } from '@/stores/sop';

const router = useRouter();
const { t } = useI18n();
const store = useSopStore();
const { approvals: entries, approvalStat: stat } = storeToRefs(store);

const loading = ref(false);
const refreshing = ref(false);
const busy = ref('');
const kindFilter = ref<'all' | ApprovalEntry['kind']>('all');
const sortKey = ref<'wait' | 'recent' | 'artifact'>('wait');
const comments = reactive<Record<string, string>>({});
const rejectTargets = reactive<Record<string, string>>({});
const answers = reactive<Record<string, string>>({});
let stopPolling: (() => void) | null = null;

const sortOptions = computed(() => [
  { label: t('sop.appr.sortWait'), value: 'wait' },
  { label: t('sop.appr.sortRecent'), value: 'recent' },
  { label: t('sop.appr.sortArtifact'), value: 'artifact' },
]);

/** 排序：默认等最久的在前；其余两种给「先处理新活 / 先处理有产出的」用。 */
const sortedEntries = computed(() => {
  const list = [...entries.value];
  if (sortKey.value === 'recent') {
    return list.sort((a, b) => new Date(b.waiting_since).getTime() - new Date(a.waiting_since).getTime());
  }
  if (sortKey.value === 'artifact') {
    return list.sort((a, b) => b.artifact_count - a.artifact_count);
  }
  return list.sort((a, b) => new Date(a.waiting_since).getTime() - new Date(b.waiting_since).getTime());
});

const visibleEntries = computed(() =>
  kindFilter.value === 'all'
    ? sortedEntries.value
    : sortedEntries.value.filter((entry) => entry.kind === kindFilter.value),
);

/** 类型胶囊：计数与顶部汇总同源。 */
const kindChips = computed(() => {
  const counts = stat.value.kind_counts || {};
  return [
    { key: 'all' as const, label: t('sop.appr.filterAll'), count: stat.value.pending_total || 0 },
    { key: 'sop' as const, label: t('sop.appr.kindSop'), count: counts.sop || 0 },
    { key: 'agent_prompt' as const, label: t('sop.appr.kindAgent'), count: counts.agent_prompt || 0 },
    { key: 'automation' as const, label: t('sop.appr.kindAutomation'), count: counts.automation || 0 },
  ];
});

/** 执行情况里的构成条：四类来源占比（含 0 时不渲染）。 */
const kindSegments = computed(() => {
  const counts = stat.value.kind_counts || {};
  const total = stat.value.pending_total || 0;
  const defs = [
    { key: 'sop', label: t('sop.appr.kindSop'), color: 'var(--td-brand-color)' },
    { key: 'agent_prompt', label: t('sop.appr.kindAgent'), color: 'var(--td-warning-color)' },
    { key: 'automation', label: t('sop.appr.kindAutomation'), color: 'var(--td-text-color-disabled)' },
  ];
  return defs
    .map((def) => ({
      ...def,
      count: counts[def.key] || 0,
      width: total ? `${((counts[def.key] || 0) / total) * 100}%` : '0%',
    }))
    .filter((seg) => seg.count > 0);
});

const ingestedCount = computed(() =>
  Math.max(stat.value.artifact_total - stat.value.pending_ingest, 0),
);

/** 等待最久的一条：超 1 小时琥珀、超 24 小时红色。 */
const oldestWait = computed(() => {
  const since = stat.value.oldest_waiting_since;
  if (!since) return null;
  const ms = Date.now() - new Date(since).getTime();
  if (!Number.isFinite(ms) || ms < 0) return null;
  return { text: waitingText(since), tone: waitTone(since) };
});

function clampPercent(value: number): number {
  if (!Number.isFinite(value)) return 0;
  return Math.min(Math.max(value, 0), 100);
}

function percentOf(entry: ApprovalEntry): number {
  if (!entry.progress_total) return 0;
  return clampPercent((entry.progress_done / entry.progress_total) * 100);
}

function kindLabel(kind: string): string {
  if (kind === 'agent_prompt') return t('sop.appr.kindAgent');
  if (kind === 'automation') return t('sop.appr.kindAutomation');
  return t('sop.appr.kindSop');
}

function waitingText(since: string): string {
  const ms = Date.now() - new Date(since).getTime();
  if (!Number.isFinite(ms) || ms < 0) return '—';
  const minutes = Math.floor(ms / 60000);
  if (minutes < 60) return t('sop.appr.waitMinutes', { n: minutes });
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return t('sop.appr.waitHours', { n: hours });
  return t('sop.appr.waitDays', { n: Math.floor(hours / 24) });
}

/** 等待时长分级：>24h 红色、>1h 琥珀，其余中性。 */
function waitTone(since: string): string {
  const ms = Date.now() - new Date(since).getTime();
  if (!Number.isFinite(ms) || ms < 0) return '';
  if (ms >= 24 * 3600 * 1000) return 'is-danger';
  if (ms >= 3600 * 1000) return 'is-warn';
  return '';
}

/** 左侧色条与等待时长同一口径分级。 */
function urgencyOf(entry: ApprovalEntry): 'red' | 'amber' | 'none' {
  if (!entry.actions.includes('approve') && entry.kind !== 'sop') return 'none';
  if (waitTone(entry.waiting_since) === 'is-danger') return 'red';
  if (waitTone(entry.waiting_since) === 'is-warn') return 'amber';
  return 'none';
}

function runStateLabel(entry: ApprovalEntry): string {
  if (entry.actions.includes('approve')) return t('sop.appr.runWaitingApproval');
  return t('sop.appr.runWaitingInput');
}

function shortId(id: string): string {
  return id ? id.slice(0, 8) : '—';
}

function entryKey(entry: ApprovalEntry): string {
  return `${entry.kind}:${entry.ref_id}`;
}

/** 打回目标由运行详情里的上游节点决定：这里先给「按节点模板默认」提示，不伪造候选。 */
function rejectOptions(entry: ApprovalEntry): { label: string; value: string }[] {
  return [{ label: t('sop.appr.rejectDefault'), value: entry.node_id || 'default' }];
}

/** 「更多」只保留破坏性/次要操作，避免主区域按钮过多。 */
function moreOptions(entry: ApprovalEntry) {
  // TDesign Dropdown 的选项字段是 content（不是 label），写错会渲染出空白菜单
  const options: { content: string; value: string }[] = [];
  if (entry.actions.includes('terminate')) {
    options.push({ content: t('sop.appr.terminate'), value: 'terminate' });
  }
  options.push({ content: t('sop.appr.openRun'), value: 'openRun' });
  return options;
}

function onMore(entry: ApprovalEntry, value: string) {
  if (value === 'terminate') return void terminate(entry);
  if (value === 'openRun') return openRun(entry);
}

async function refresh() {
  refreshing.value = true;
  try {
    await store.refreshApprovals();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.appr.loadFailed'));
  } finally {
    refreshing.value = false;
  }
}

async function runAction(
  entry: ApprovalEntry,
  action: () => Promise<void>,
  successKey: string,
) {
  busy.value = entryKey(entry);
  try {
    await action();
    MessagePlugin.success(t(successKey));
    await store.refreshApprovals();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.appr.actionFailed'));
  } finally {
    busy.value = '';
  }
}

function approve(entry: ApprovalEntry) {
  if (!entry.run_id || !entry.node_id) return;
  return runAction(
    entry,
    () => approveNode(entry.run_id!, entry.node_id!, comments[entry.ref_id] || ''),
    'sop.appr.approved',
  );
}

function rework(entry: ApprovalEntry) {
  if (!entry.run_id || !entry.node_id) return;
  return runAction(
    entry,
    () => reworkNode(entry.run_id!, entry.node_id!, comments[entry.ref_id] || ''),
    'sop.appr.reworked',
  );
}

function reject(entry: ApprovalEntry) {
  if (!entry.run_id || !entry.node_id) return;
  const target = rejectTargets[entry.ref_id];
  // 选择「按节点默认」时传空串，由后端按 node.reject_to 处理
  const rejectTo = target === 'default' ? '' : target;
  return runAction(
    entry,
    () => rejectNode(entry.run_id!, entry.node_id!, comments[entry.ref_id] || '', rejectTo),
    'sop.appr.rejected',
  );
}

function terminate(entry: ApprovalEntry) {
  if (!entry.run_id || !entry.node_id) return;
  return runAction(
    entry,
    () => terminateNode(entry.run_id!, entry.node_id!, comments[entry.ref_id] || ''),
    'sop.appr.terminated',
  );
}

async function answerPrompt(entry: ApprovalEntry) {
  if (!entry.run_id || !entry.node_id) return;
  const text = answers[entry.ref_id];
  if (!text) return;
  await runAction(
    entry,
    () => answerNode(entry.run_id!, entry.node_id!, text),
    'sop.appr.answered',
  );
  answers[entry.ref_id] = '';
}

function openRun(entry: ApprovalEntry) {
  if (!entry.run_id) return;
  void router.push({ name: 'sopRunDetail', params: { id: entry.run_id } });
}

function openSession(entry: ApprovalEntry) {
  if (!entry.session_id) return;
  void router.push({ name: 'chat', params: { chatid: entry.session_id } });
}

/** 自动化审批复用现有自动化模块，本工作台不改动其页面。 */
function openAutomation() {
  void router.push({ name: 'automationList' });
}

onMounted(async () => {
  loading.value = true;
  await refresh();
  loading.value = false;
  // 10s 轮询：列表与汇总一起刷，避免顶部数字和列表条数对不上
  stopPolling = store.startPolling(() => void store.refreshApprovals().catch(() => undefined), 10_000);
});

onUnmounted(() => stopPolling?.());
</script>

<style lang="less" scoped src="./sopApprovalCenter.less"></style>
