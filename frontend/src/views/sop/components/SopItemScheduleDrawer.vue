<template>
  <t-drawer :visible="visible" :header="drawerTitle" :footer="false" size="560px" @close="close">
    <div v-if="item" class="sop-isched">
      <!-- 头部：编号 / 标题 / 最近一轮结果与跑通时间（原型 .dh） -->
      <div class="sop-isched-hd">
        <div class="sop-isched-hd-line">
          <span class="sop-isched-no">{{ item.no }}</span>
          <span class="sop-isched-name">{{ item.title }}</span>
        </div>
        <div class="sop-isched-meta">
          <span v-if="item.last_run_status === 'succeeded'" class="sop-pill sop-pill--green">
            {{ t('sop.items.sched.metaOk') }}
          </span>
          <span v-if="templateName" class="sop-muted">{{ templateName }}</span>
          <span v-if="ranAt" class="sop-muted">{{ t('sop.items.sched.metaRanAt', { at: ranAt }) }}</span>
        </div>
      </div>

      <!-- 加入说明：常显，避免用户以为「加入定时」会把事项搬走 -->
      <div class="sop-isched-note">{{ t('sop.items.sched.note') }}</div>

      <div class="sop-isched-sec">
        <div class="sop-isched-sec-h">{{ t('sop.sched.drawerFreq') }}</div>
        <div class="sop-isched-chips">
          <button
            v-for="chip in FREQ_CHIPS"
            :key="chip.key"
            type="button"
            class="sop-isched-chip"
            :class="{ on: form.kind === chip.key }"
            @click="form.kind = chip.key"
          >
            {{ t(chip.labelKey) }}
          </button>
        </div>

        <!-- 执行时间：与原型 g-c-* 一一对应，工作日固定 09:00 只读 -->
        <div class="sop-isched-ctl">
          <template v-if="form.kind === 'daily'">
            <span class="sop-muted">{{ t('sop.sched.ctlDaily') }}</span>
            <input v-model="form.time" class="sop-isched-time" type="time" />
          </template>
          <template v-else-if="form.kind === 'weekdays'">
            <span class="sop-muted">{{ t('sop.sched.ctlWeekdays') }}</span>
            <span class="sop-isched-time is-readonly">{{ form.time }}</span>
          </template>
          <template v-else-if="form.kind === 'weekly'">
            <button
              v-for="day in DOW_ORDER"
              :key="day"
              type="button"
              class="sop-isched-chip"
              :class="{ on: form.weekday === day }"
              @click="form.weekday = day"
            >
              {{ dowLabel(day) }}
            </button>
            <input v-model="form.time" class="sop-isched-time" type="time" />
          </template>
          <template v-else-if="form.kind === 'monthly'">
            <span class="sop-muted">{{ t('sop.sched.ctlMonthlyPrefix') }}</span>
            <t-select v-model="form.monthDay" :options="monthDayOptions" size="small" class="sop-isched-num" />
            <span class="sop-muted">{{ t('sop.sched.ctlMonthlySuffix') }}</span>
            <input v-model="form.time" class="sop-isched-time" type="time" />
          </template>
          <template v-else-if="form.kind === 'hourly'">
            <span class="sop-muted">{{ t('sop.sched.ctlHourlyPrefix') }}</span>
            <t-input-number v-model="form.minute" :min="0" :max="59" size="small" class="sop-isched-num" />
            <span class="sop-muted">{{ t('sop.sched.ctlHourlySuffix') }}</span>
          </template>
          <template v-else-if="form.kind === 'once'">
            <input v-model="onceLocal" class="sop-isched-time" type="datetime-local" />
          </template>
          <template v-else>
            <input v-model="form.cron" class="sop-isched-cron" type="text" />
            <span class="sop-muted">{{ t('sop.sched.ctlCronHint') }}</span>
          </template>
        </div>
      </div>

      <div class="sop-isched-row">
        <span class="sop-isched-k">{{ t('sop.sched.drawerTimezone') }}</span>
        <t-select v-model="form.timezone" :options="TIMEZONES" size="small" class="sop-isched-tz" />
      </div>
      <div class="sop-isched-row">
        <span class="sop-isched-k">{{ t('sop.sched.drawerRule') }}</span>
        <span class="sop-muted">{{ t('sop.sched.drawerRuleValue') }}</span>
      </div>

      <!-- 底部：join 只有「仅加入 / 加入并配置」，edit 才有保存、立即运行、暂停/恢复、移除 -->
      <div v-if="mode === 'join'" class="sop-isched-foot">
        <span class="sop-muted sop-isched-foot-note">{{ t('sop.items.sched.joinHint') }}</span>
        <div class="sop-isched-btns">
          <t-button variant="text" @click="close">{{ t('sop.sched.cancel') }}</t-button>
          <t-button variant="outline" :loading="busy === 'join'" @click="joinOnly">
            {{ t('sop.items.sched.joinOnly') }}
          </t-button>
          <t-button theme="primary" :loading="busy === 'joinConfig'" @click="joinAndConfig">
            {{ t('sop.items.sched.joinAndConfig') }}
          </t-button>
        </div>
      </div>
      <div v-else class="sop-isched-foot">
        <t-button variant="text" theme="danger" @click="removeVisible = true">
          {{ t('sop.items.sched.actionRemove') }}
        </t-button>
        <div class="sop-isched-btns">
          <t-button variant="outline" :loading="busy === 'state'" @click="toggleState">
            {{ enabled ? t('sop.sched.actionPause') : t('sop.sched.actionResume') }}
          </t-button>
          <!-- 上一轮还在途时置灰：后端会直接拒绝，不该让用户点了才看到报错 -->
          <t-button
            variant="outline"
            :disabled="hasRunInFlight(item)"
            :loading="busy === 'run'"
            :title="hasRunInFlight(item) ? t('sop.sched.runInFlightHint') : ''"
            @click="runItem"
          >
            {{ t('sop.sched.actionRunNow') }}
          </t-button>
          <t-button theme="primary" :loading="busy === 'save'" @click="saveConfig">
            {{ t('sop.items.sched.actionSave') }}
          </t-button>
        </div>
      </div>
    </div>

    <t-dialog
      v-model:visible="removeVisible"
      :header="t('sop.sched.removeTitle')"
      :confirm-btn="t('sop.sched.removeConfirm')"
      :cancel-btn="t('sop.sched.cancel')"
      theme="warning"
      :loading="busy === 'remove'"
      @confirm="removeSchedule"
    >
      <div class="sop-isched-confirm">
        <p>{{ t('sop.sched.removeBody', { name: item?.title || '' }) }}</p>
        <p class="sop-muted">{{ t('sop.sched.removeKeep') }}</p>
      </div>
    </t-dialog>
  </t-drawer>
</template>

<script setup lang="ts">
import { MessagePlugin } from 'tdesign-vue-next';
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import {
  configureItemSchedule,
  createRun,
  joinItemSchedule,
  leaveItemSchedule,
  listRuns,
  setItemScheduleState,
  type ScheduleStatus,
  type SopItemWithDerived,
} from '@/api/sop';
import { hasRunInFlight } from '@/api/sop/helpers';
import { useSopStore } from '@/stores/sop';
import { weekdayName } from '@/utils/automationSchedule';
import {
  applyCron,
  buildScheduleInput,
  createScheduleForm,
  DEFAULT_TZ,
  DOW_ORDER,
  FREQ_CHIPS,
  TIMEZONES,
  type ScheduleForm,
} from './sopScheduleFreq';

const props = defineProps<{
  visible: boolean;
  item: SopItemWithDerived | null;
  mode: 'join' | 'edit';
}>();
const emit = defineEmits<{ 'update:visible': [boolean]; saved: [] }>();

const { t, locale } = useI18n();
const store = useSopStore();

const form = ref<ScheduleForm>(createScheduleForm());
const busy = ref<'' | 'join' | 'joinConfig' | 'save' | 'state' | 'run' | 'remove'>('');
const removeVisible = ref(false);
const ranAt = ref('');
// 暂停/恢复后 item 还没刷新回来，先用本地状态顶着，避免按钮文案抖动
const enabledOverride = ref<ScheduleStatus | null>(null);

const enabled = computed(() => {
  const status = enabledOverride.value ?? props.item?.schedule_status ?? '';
  return status === 'enabled';
});

const drawerTitle = computed(() =>
  props.mode === 'join' ? t('sop.items.sched.joinTitle') : t('sop.items.sched.editTitle'),
);

const templateName = computed(() => {
  const item = props.item;
  if (!item) return '';
  const templateId = item.template_id || store.currentProject?.default_template_id || '';
  return store.templates.find((tpl) => tpl.id === templateId)?.name || '';
});

/** 仅一次用原生 datetime-local：拆成 onceDay/onceTime 两个字段，保持与共用 buildScheduleInput 兼容 */
const onceLocal = computed({
  get: () => (form.value.onceDay && form.value.onceTime ? `${form.value.onceDay}T${form.value.onceTime}` : ''),
  set: (value: string) => {
    const [day, clock] = (value || '').split('T');
    form.value.onceDay = day || '';
    form.value.onceTime = (clock || '').slice(0, 5) || '09:00';
  },
});

const monthDayOptions = Array.from({ length: 31 }, (_, index) => ({
  value: index + 1,
  label: String(index + 1),
}));

const dowLabel = (day: number) => weekdayName(day, locale.value);

/** MM-DD HH:mm（跑通时间只到分钟，避免抽屉头部过长） */
const shortAt = (iso: string) => {
  if (!iso) return '';
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return '';
  const pad = (value: number) => String(value).padStart(2, '0');
  return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
};

/** 打开时用当前事项回填表单：cron 能识别的还原成 chip，识别不了落「自定义 cron」 */
function fillForm(item: SopItemWithDerived) {
  const next = createScheduleForm();
  next.timezone = item.schedule_timezone || DEFAULT_TZ;
  next.owner = item.schedule_owner || item.owner || '';
  if (item.schedule_mode === 'cron') applyCron(next, item.schedule_cron);
  else if (item.schedule_mode === 'once') {
    next.kind = 'once';
    const local = item.schedule_once_at ? new Date(item.schedule_once_at) : null;
    if (local && !Number.isNaN(local.getTime())) {
      next.onceDay = local.toISOString().slice(0, 10);
      next.onceTime = local.toTimeString().slice(0, 5);
    }
  }
  form.value = next;
}

/** 跑通时间取「最近一轮成功」的运行，事项本身没有该字段 */
async function loadRanAt(item: SopItemWithDerived) {
  ranAt.value = '';
  if (!store.currentProjectId) return;
  try {
    const runs = await listRuns({ project_id: store.currentProjectId, item_id: item.id });
    const ok = runs.find((run) => run.status === 'succeeded');
    ranAt.value = ok ? shortAt(ok.finished_at || ok.started_at || ok.created_at) : '';
  } catch {
    ranAt.value = '';
  }
}

watch(
  () => [props.visible, props.item?.id, props.mode] as const,
  ([visible, itemId]) => {
    if (!visible || !itemId) return;
    enabledOverride.value = null;
    removeVisible.value = false;
    const item = props.item;
    if (!item) return;
    fillForm(item);
    void loadRanAt(item);
  },
  { immediate: true },
);

function close() {
  emit('update:visible', false);
}

function done(message: string) {
  MessagePlugin.success(message);
  emit('saved');
}

/** 加入清单（待配置）：不传频率，状态由后端置为 unconfigured */
async function joinOnly() {
  const item = props.item;
  if (!item || busy.value) return;
  busy.value = 'join';
  try {
    await joinItemSchedule(item.id, form.value.owner.trim());
    done(t('sop.items.sched.joined'));
    close();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.items.sched.joinFailed'));
  } finally {
    busy.value = '';
  }
}

/** 加入并配置：先 join 再 configure，两步都成功才算完成 */
async function joinAndConfig() {
  const item = props.item;
  if (!item || busy.value) return;
  const input = buildScheduleInput(form.value);
  if (!input) {
    MessagePlugin.warning(t('sop.sched.invalidFreq'));
    return;
  }
  busy.value = 'joinConfig';
  try {
    await joinItemSchedule(item.id, form.value.owner.trim());
    await configureItemSchedule(item.id, input);
    done(t('sop.sched.saved'));
    close();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.sched.saveFailed'));
  } finally {
    busy.value = '';
  }
}

async function saveConfig() {
  const item = props.item;
  if (!item || busy.value) return;
  const input = buildScheduleInput(form.value);
  if (!input) {
    MessagePlugin.warning(t('sop.sched.invalidFreq'));
    return;
  }
  busy.value = 'save';
  try {
    await configureItemSchedule(item.id, input);
    enabledOverride.value = 'enabled';
    done(t('sop.sched.saved'));
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.sched.saveFailed'));
  } finally {
    busy.value = '';
  }
}

async function toggleState() {
  const item = props.item;
  if (!item || busy.value) return;
  const next = !enabled.value;
  busy.value = 'state';
  try {
    const updated = await setItemScheduleState(item.id, next);
    enabledOverride.value = updated.schedule_status;
    done(next ? t('sop.sched.resumeDone') : t('sop.sched.pauseDone'));
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.sched.stateFailed'));
  } finally {
    busy.value = '';
  }
}

/** 立即运行：与事项页「运行」同一条路径，需要带事项已绑定的模板 */
async function runItem() {
  const item = props.item;
  if (!item || busy.value) return;
  const templateId = item.template_id || store.currentProject?.default_template_id || '';
  if (!templateId) {
    MessagePlugin.warning(t('sop.items.sched.blockNoTemplate'));
    return;
  }
  busy.value = 'run';
  try {
    await createRun({ item_id: item.id, template_id: templateId });
    MessagePlugin.success(t('sop.sched.runTriggered'));
    emit('saved');
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.sched.runFailed'));
  } finally {
    busy.value = '';
  }
}

async function removeSchedule() {
  const item = props.item;
  if (!item || busy.value) return;
  busy.value = 'remove';
  try {
    await leaveItemSchedule(item.id);
    removeVisible.value = false;
    done(t('sop.sched.removed'));
    close();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.sched.removeFailed'));
  } finally {
    busy.value = '';
  }
}
</script>

<style lang="less" scoped src="./sopItemScheduleDrawer.less"></style>
