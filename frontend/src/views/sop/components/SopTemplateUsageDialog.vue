<template>
  <t-dialog
    v-if="visible"
    :visible="true"
    width="560px"
    placement="center"
    :header="$t('sop.templates.usage.title', { name: templateName })"
    :confirm-btn="null"
    :cancel-btn="null"
    class="sop-usage-dialog"
    @close="close"
  >
    <div class="sop-usage">
      <!-- 说明：先讲清「为什么删不掉」，再列占用清单 -->
      <p class="sop-usage-desc">
        <b>{{ $t('sop.templates.usage.descOpen', { n: rows.length }) }}</b>
        {{ $t('sop.templates.usage.descStates') }}
      </p>

      <div class="sop-usage-table">
        <table>
          <thead>
            <tr>
              <th class="col-no">{{ $t('sop.templates.usage.colNo') }}</th>
              <th>{{ $t('sop.templates.usage.colTitle') }}</th>
              <th class="col-status">{{ $t('sop.templates.usage.colStatus') }}</th>
              <th class="col-sched">{{ $t('sop.templates.usage.colSchedule') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="loading">
              <td colspan="4" class="sop-usage-empty">{{ $t('sop.templates.usage.loading') }}</td>
            </tr>
            <tr v-else-if="loadFailed">
              <td colspan="4" class="sop-usage-empty">{{ $t('sop.templates.usage.loadFailed') }}</td>
            </tr>
            <tr v-for="row in rows" :key="row.item.id">
              <td class="col-no">{{ row.item.no || '—' }}</td>
              <td>{{ row.item.title }}</td>
              <td class="col-status">
                <span class="sop-usage-pill" :class="statusTone(row.item.status)">
                  <i :style="{ background: ITEM_STATUS_COLORS[row.item.status] || '#c3c8cf' }" />
                  {{ ITEM_STATUS_LABELS[row.item.status] || row.item.status }}
                </span>
              </td>
              <td class="col-sched">
                <span v-if="row.sched" class="sop-usage-pill" :class="row.sched.tone">
                  <i />{{ row.sched.label }}
                </span>
                <span v-else class="sop-usage-muted">—</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div class="sop-usage-keep">{{ $t('sop.templates.usage.keep') }}</div>
      <p class="sop-usage-tip">{{ $t('sop.templates.usage.noBulkClose') }}</p>

      <!-- 删除按钮保持置灰：弹窗只解释原因，不提供「一键腾空」的出口 -->
      <div class="sop-usage-foot">
        <t-button variant="outline" @click="close">{{ $t('sop.templates.usage.gotIt') }}</t-button>
        <t-button
          theme="primary"
          disabled
          :title="$t('sop.templates.usage.deleteBlocked', { n: rows.length })"
        >
          {{ $t('sop.templates.usage.deleteTemplate') }}
        </t-button>
      </div>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { listItems, type SopItemWithDerived } from '@/api/sop';
import { ITEM_STATUS_COLORS, ITEM_STATUS_LABELS, isTerminalItemStatus } from '@/api/sop/helpers';
import { useSopStore } from '@/stores/sop';

const props = defineProps<{
  visible: boolean;
  /** 待删除的模板 id：占用清单按它过滤 */
  templateId: string;
  templateName: string;
}>();

const emit = defineEmits<{ (e: 'update:visible', value: boolean): void }>();

const { t } = useI18n();
const store = useSopStore();

const items = ref<SopItemWithDerived[]>([]);
const loading = ref(false);
const loadFailed = ref(false);

/**
 * 占用判定口径：只把「未进入终态」的事项算作占用。
 * isTerminalItemStatus 覆盖 done/closed；cancelled 后端同样视为终态，
 * 这里一并对齐，否则已取消的事项会被误报成占用、把模板永久锁死。
 */
const isSettled = (status: string) => isTerminalItemStatus(status) || status === 'cancelled';

/** 状态胶囊底色：进行中偏蓝、受阻偏红、已完成偏绿，其余中性灰 */
const STATUS_TONES: Record<string, string> = {
  in_progress: 'is-blue',
  blocked: 'is-red',
  done: 'is-green',
};
const statusTone = (status: string) => STATUS_TONES[status] || 'is-gray';

interface UsageRow {
  item: SopItemWithDerived;
  sched: { label: string; tone: string } | null;
}

/** 定时列：原型只给了「定时中」示例，其余状态沿用事项列表的 pill 口径 */
function schedPill(item: SopItemWithDerived): { label: string; tone: string } | null {
  if (item.schedule_status === 'enabled') {
    return { label: t('sop.templates.usage.pillScheduled'), tone: 'is-blue' };
  }
  if (item.schedule_status === 'paused') {
    return { label: t('sop.items.sched.pillPaused'), tone: 'is-amber' };
  }
  if (item.schedule_status === 'unconfigured') {
    return { label: t('sop.items.sched.pillUnconfigured'), tone: 'is-gray' };
  }
  return null;
}

const rows = computed<UsageRow[]>(() =>
  items.value
    .filter((item) => item.template_id === props.templateId && !isSettled(item.status))
    .map((item) => ({ item, sched: schedPill(item) })),
);

/** 拉全量事项后本地过滤：后端没有按模板列事项的端点，占用数量级很小 */
async function loadUsage() {
  loading.value = true;
  loadFailed.value = false;
  try {
    const all = await listItems(store.currentProjectId, {});
    items.value = all.filter((item) => item.template_id === props.templateId);
  } catch {
    items.value = [];
    loadFailed.value = true;
  } finally {
    loading.value = false;
  }
}

function close() {
  emit('update:visible', false);
}

watch(
  () => [props.visible, props.templateId],
  () => {
    if (props.visible && props.templateId) void loadUsage();
  },
  { immediate: true },
);
</script>

<style lang="less" scoped src="./sopTemplateUsageDialog.less"></style>
