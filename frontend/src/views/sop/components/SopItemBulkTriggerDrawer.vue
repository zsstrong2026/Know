<!-- 批量触发规则抽屉：对应原型 #bulkDrawer，只承载「扫描规则 + 一次性漏斗说明 + 触发历史」。 -->
<template>
  <t-drawer
    :visible="visible"
    :header="t('sop.items.bulk.drawerTitle')"
    :footer="false"
    size="560px"
    @close="close"
  >
    <div class="sop-bulk">
      <div class="sop-bulk-hd">
        <span class="sop-bulk-no">{{ t('sop.items.bulk.drawerNo') }}</span>
        <span class="sop-bulk-sub">{{ t('sop.items.bulk.drawerSub') }}</span>
      </div>

      <!-- 扫描规则：四项决定每轮扫哪些事项、扫多少 -->
      <section class="sop-bulk-sec">
        <h4 class="sop-bulk-sec-h">{{ t('sop.items.bulk.secScan') }}</h4>
        <div class="sop-bulk-grid">
          <label class="sop-bulk-field">
            <span class="sop-bulk-k">{{ t('sop.items.bulk.freqLabel') }}</span>
            <t-select v-model="form.freq" :options="freqOptions" size="small" />
          </label>
          <label class="sop-bulk-field">
            <span class="sop-bulk-k">{{ t('sop.items.bulk.sourceLabel') }}</span>
            <t-select v-model="form.source" :options="sourceOptions" size="small" />
          </label>
          <label class="sop-bulk-field">
            <span class="sop-bulk-k">{{ t('sop.items.bulk.statusLabel') }}</span>
            <t-select v-model="form.statusScope" :options="statusOptions" size="small" />
          </label>
          <label class="sop-bulk-field">
            <span class="sop-bulk-k">{{ t('sop.items.bulk.limitLabel') }}</span>
            <t-input-number v-model="form.limit" theme="normal" size="small" :min="1" :max="10" />
          </label>
        </div>
      </section>

      <!-- 一次性漏斗：解释为什么「批量触发」不会和「定时事项」重复派发 -->
      <div class="sop-bulk-funnel">
        <span class="sop-pill sop-pill--draft">{{ t('sop.items.bulk.funnelTitle') }}</span>
        <span class="sop-bulk-funnel-t">{{ t('sop.items.bulk.funnelNote') }}</span>
      </div>

      <section class="sop-bulk-sec">
        <h4 class="sop-bulk-sec-h">
          {{ t('sop.items.bulk.historyTitle') }}
          <span class="sop-muted">{{ t('sop.items.bulk.historySub') }}</span>
        </h4>
        <div v-if="!recentLogs.length" class="sop-muted sop-bulk-empty">
          {{ t('sop.items.bulk.recentNever') }}
        </div>
        <div v-for="log in recentLogs" :key="log.id" class="sop-bulk-log">
          <span class="sop-bulk-log-t">{{ shortAt(log.created_at) }}</span>
          <span class="sop-pill" :class="log.fired > 0 ? 'sop-pill--blue' : 'sop-pill--draft'">
            {{ log.fired > 0 ? t('sop.items.bulk.kindBulk') : t('sop.items.bulk.kindSkipped') }}
          </span>
          <span class="sop-bulk-log-d">{{ logText(log) }}</span>
        </div>
      </section>

      <div class="sop-bulk-foot">
        <t-button theme="primary" size="small" :loading="busy === 'save'" @click="save">
          {{ t('sop.items.bulk.saveRule') }}
        </t-button>
        <t-button variant="outline" size="small" :loading="busy === 'run'" @click="runOnce">
          {{ t('sop.items.bulk.runNowBtn') }}
        </t-button>
        <span class="sop-bulk-eligible">{{ t('sop.items.bulk.eligibleNow', { n: eligible }) }}</span>
      </div>
    </div>
  </t-drawer>
</template>

<script setup lang="ts">
// 批量触发规则的读写都在本抽屉内完成，父组件只关心 saved（刷新策略条与列表）。
import { computed, reactive, ref, watch } from 'vue';
import { MessagePlugin } from 'tdesign-vue-next';
import { useI18n } from 'vue-i18n';
import {
  getTriggerConfig,
  listItems,
  listTriggerLogs,
  runNow,
  saveTriggerConfig,
  type SopItemWithDerived,
  type SopTriggerConfig,
  type SopTriggerLog,
} from '@/api/sop';
import { SOURCE_LABELS } from '@/api/sop/helpers';

const props = defineProps<{ visible: boolean; projectId: string }>();
const emit = defineEmits<{ (e: 'update:visible', v: boolean): void; (e: 'saved'): void }>();

const { t } = useI18n();

/** 后端 interval 档位固定 5 个；cron 档只在既有配置就是 cron 时出现，避免静默覆盖用户表达式 */
const BULK_INTERVAL_KEYS = ['15m', '30m', 'hourly', 'daily9', 'weekly1'] as const;
const BULK_INTERVAL_LABEL_KEYS: Record<string, string> = {
  '15m': 'sop.trig.interval15m',
  '30m': 'sop.trig.interval30m',
  hourly: 'sop.trig.intervalHourly',
  daily9: 'sop.trig.intervalDaily9',
  weekly1: 'sop.trig.intervalWeekly1',
};

const config = ref<SopTriggerConfig | null>(null);
const logs = ref<SopTriggerLog[]>([]);
const pool = ref<SopItemWithDerived[]>([]);
const busy = ref<'' | 'save' | 'run'>('');

const form = reactive({ freq: '30m', source: 'all', statusScope: 'todo', limit: 3 });

const freqOptions = computed<{ label: string; value: string }[]>(() => {
  const options: { label: string; value: string }[] = BULK_INTERVAL_KEYS.map((key) => ({
    label: t(BULK_INTERVAL_LABEL_KEYS[key]),
    value: key,
  }));
  if (config.value?.mode === 'cron') {
    options.unshift({ label: t('sop.sched.freqCustomAt', { cron: config.value.cron || '—' }), value: 'cron' });
  }
  return options;
});

const sourceOptions = computed(() => [
  { label: t('sop.trig.sourceAll'), value: 'all' },
  ...Object.entries(SOURCE_LABELS).map(([value, label]) => ({ label, value })),
]);

const statusOptions = computed(() => [
  { label: t('sop.items.bulk.statusTodoOnly'), value: 'todo' },
  { label: t('sop.items.bulk.statusTodoInProgress'), value: 'todo_in_progress' },
]);

/** 最近 3 轮：后端已按时间倒序返回 */
const recentLogs = computed(() => logs.value.slice(0, 3));

/** 可派发口径：从未产生过任何运行记录（last_run_id 为空）且命中来源/状态规则 */
const eligible = computed(() => pool.value.filter((item) => matches(item)).length);

function matches(item: SopItemWithDerived): boolean {
  if (item.last_run_id || item.is_big) return false;
  const source = form.source;
  if (source && source !== 'all' && item.source !== source) return false;
  const statuses = form.statusScope === 'todo' ? ['todo'] : ['todo', 'in_progress'];
  return statuses.includes(item.status);
}

const pad2 = (n: number) => String(n).padStart(2, '0');

function shortAt(iso: string): string {
  const d = new Date(iso);
  if (!iso || Number.isNaN(d.getTime())) return '—';
  return `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
}

function logText(log: SopTriggerLog): string {
  if (log.fired > 0) return t('sop.items.bulk.logFired', { n: log.fired });
  return t('sop.items.bulk.logSkipped');
}

function close() {
  emit('update:visible', false);
}

/** 把后端配置回填进表单：sources 可能是空串、单值或逗号分隔，这里只取「全部/单值」两态 */
function fillForm(cfg: SopTriggerConfig | null) {
  if (!cfg) return;
  form.freq = cfg.mode === 'cron' ? 'cron' : cfg.interval_key || '30m';
  const sources = (cfg.sources || '').trim();
  form.source = !sources || sources === 'all' || sources.includes(',') ? 'all' : sources;
  form.statusScope = (cfg.statuses || []).includes('in_progress') ? 'todo_in_progress' : 'todo';
  form.limit = cfg.per_run_limit || 3;
}

async function load() {
  if (!props.projectId) return;
  try {
    const [cfg, list, items] = await Promise.all([
      getTriggerConfig(props.projectId),
      listTriggerLogs(props.projectId),
      listItems(props.projectId, {}),
    ]);
    config.value = cfg;
    logs.value = list;
    pool.value = items;
    fillForm(cfg);
  } catch {
    MessagePlugin.error(t('sop.items.bulk.loadFailed'));
  }
}

async function save() {
  if (!props.projectId || busy.value) return;
  busy.value = 'save';
  try {
    const payload: Partial<SopTriggerConfig> = {
      mode: form.freq === 'cron' ? 'cron' : 'interval',
      sources: form.source,
      statuses: form.statusScope === 'todo' ? ['todo'] : ['todo', 'in_progress'],
      per_run_limit: form.limit,
      // 抽屉里没有独立的启用开关，保存即视为启用；否则后端按零值存成 false，调度器永远扫不到
      enabled: true,
    };
    if (form.freq !== 'cron') {
      payload.interval_key = form.freq;
      payload.cron = '';
    }
    const saved = await saveTriggerConfig(props.projectId, payload);
    config.value = saved;
    fillForm(saved);
    MessagePlugin.success(t('sop.items.bulk.saved'));
    emit('saved');
  } catch {
    MessagePlugin.error(t('sop.items.bulk.saveFailed'));
  } finally {
    busy.value = '';
  }
}

async function runOnce() {
  if (!props.projectId || busy.value) return;
  busy.value = 'run';
  try {
    const before = logs.value[0]?.id || '';
    await runNow(props.projectId);
    // runNow 只返回 void，派发条数要回读最新一条日志
    const list = await listTriggerLogs(props.projectId);
    logs.value = list;
    const latest = list[0];
    if (!latest || latest.id === before) {
      MessagePlugin.info(t('sop.items.bulk.runNone'));
    } else {
      MessagePlugin.success(t('sop.items.bulk.runDone', { n: latest.fired }));
    }
    const items = await listItems(props.projectId, {});
    pool.value = items;
    emit('saved');
  } catch {
    MessagePlugin.error(t('sop.items.bulk.runFailed'));
  } finally {
    busy.value = '';
  }
}

watch(
  () => props.visible,
  (v) => {
    if (v) load();
  },
  { immediate: true },
);
</script>

<style scoped src="./sopItemBulkTriggerDrawer.less" lang="less"></style>
