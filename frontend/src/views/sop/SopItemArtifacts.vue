<template>
  <div class="sop-art">
    <!-- 面包屑：产物页是事项的子页，返回一律回到定时事项清单 -->
    <div class="sop-art-crumb">
      <button type="button" class="crumb-link" @click="goBack">
        {{ $t('sop.artifacts.crumbRoot') }}
      </button>
      <i>/</i>
      <span class="crumb-no">{{ item?.no || '—' }}</span>
      <i>/</i>
      <span class="crumb-cur">{{ item?.title || itemId }}</span>
    </div>

    <header class="sop-art-head">
      <div class="head-main">
        <h1 class="sop-art-title">
          {{ $t('sop.artifacts.title', { title: item?.title || itemId }) }}
        </h1>
        <p class="sop-art-desc">{{ $t('sop.artifacts.desc') }}</p>
      </div>
      <div class="head-actions">
        <t-button
          size="small"
          theme="primary"
          variant="outline"
          :loading="archivingAll"
          @click="downloadAll"
        >
          {{ $t('sop.artifacts.exportAll') }}
        </t-button>
        <t-button size="small" variant="outline" @click="goBack">
          {{ $t('sop.artifacts.back') }}
        </t-button>
      </div>
    </header>

    <!-- KPI 四格：成功轮次/文件数/占用/最近产出都用「成功轮次」口径，与 scope=ok 的列表对应 -->
    <section class="sop-art-kpis">
      <div class="kpi">
        <b>{{ overview?.ok_runs || 0 }}</b>
        <span>{{ $t('sop.artifacts.kpiOkRuns') }}</span>
      </div>
      <div class="kpi">
        <b>{{ overview?.file_count || 0 }}</b>
        <span>{{ $t('sop.artifacts.kpiFiles') }}</span>
      </div>
      <div class="kpi">
        <b>{{ formatBytes(overview?.total_size || 0) }}</b>
        <span>{{ $t('sop.artifacts.kpiSize') }}</span>
      </div>
      <div class="kpi">
        <b>{{ shortTime(overview?.latest_at || null) }}</b>
        <span>{{ $t('sop.artifacts.kpiLatest') }}</span>
      </div>
    </section>

    <div class="sop-art-filters">
      <!-- scope 切「轮次口径」：默认只看成功轮次（不分触发方式），切 all 才会出现失败轮次 -->
      <div class="chips">
        <button
          type="button"
          class="chip"
          :class="{ 'is-on': scope === 'ok' }"
          @click="scope = 'ok'"
        >
          {{ $t('sop.artifacts.scopeOk') }}
          <em>{{ $t('sop.artifacts.runsUnit', { n: overview?.ok_runs || 0 }) }}</em>
        </button>
        <button
          type="button"
          class="chip"
          :class="{ 'is-on': scope === 'all' }"
          @click="scope = 'all'"
        >
          {{ $t('sop.artifacts.scopeAll') }}
          <em>{{ $t('sop.artifacts.runsUnit', { n: overview?.all_runs || 0 }) }}</em>
        </button>
      </div>
      <t-select
        v-model="nodeId"
        class="flt"
        :options="nodeOptions"
        :placeholder="$t('sop.artifacts.filterNodeAll')"
        clearable
      />
      <t-select
        v-model="ext"
        class="flt"
        :options="extOptions"
        :placeholder="$t('sop.artifacts.filterExtAll')"
        clearable
      />
      <t-input
        v-model="keyword"
        class="search"
        :placeholder="$t('sop.artifacts.searchPlaceholder')"
        clearable
      />
    </div>

    <p v-if="loading && !runs.length" class="sop-art-empty">{{ $t('sop.artifacts.loading') }}</p>
    <p v-else-if="!runs.length" class="sop-art-empty">{{ $t('sop.artifacts.empty') }}</p>

    <section v-for="run in runs" :key="run.run_id" class="sop-art-group">
      <div class="ghead">
        <b class="idx">{{ $t('sop.artifacts.roundN', { n: run.seq }) }}</b>
        <span class="sop-art-pill" :class="statusTone(run.status)">
          <i class="dot" />{{ statusText(run.status) }}
        </span>
        <span class="sop-art-pill is-trigger"><i class="dot" />{{ triggerText(run.trigger_kind) }}</span>
        <span class="gmeta">{{ runMeta(run) }}</span>
        <span class="spacer" />
        <t-button
          size="small"
          variant="outline"
          :loading="archivingRun === run.run_id"
          @click="downloadRun(run)"
        >
          {{ $t('sop.artifacts.packRun') }}
        </t-button>
        <t-button size="small" variant="text" @click="openRun(run)">
          {{ $t('sop.artifacts.viewRun') }}
        </t-button>
      </div>
      <table class="sop-art-table">
        <thead>
          <tr>
            <th class="col-node">{{ $t('sop.artifacts.colNode') }}</th>
            <th class="col-name">{{ $t('sop.artifacts.colName') }}</th>
            <th class="col-type">{{ $t('sop.artifacts.colType') }}</th>
            <th class="col-size">{{ $t('sop.artifacts.colSize') }}</th>
            <th class="col-time">{{ $t('sop.artifacts.colCreated') }}</th>
            <th class="col-actions">{{ $t('sop.artifacts.colActions') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="art in run.artifacts" :key="art.id">
            <td class="col-node">
              <span v-if="art.node_no > 0" class="t-no">{{ art.node_no }}.</span>
              {{ art.node_name || '—' }}
            </td>
            <td class="col-name">
              <button type="button" class="name" :title="art.path" @click="openPreview(run, art)">
                {{ art.name }}
              </button>
            </td>
            <td class="col-type">
              <span class="ftype" :class="extTone(art.ext)">{{ extText(art) }}</span>
            </td>
            <td class="col-size num">{{ formatBytes(art.size) }}</td>
            <td class="col-time">{{ clockTime(art.created_at) }}</td>
            <td class="col-actions nowrap">
              <t-button size="small" variant="text" @click="openPreview(run, art)">
                {{ $t('sop.artifacts.preview') }}
              </t-button>
              <t-button size="small" variant="text" @click="downloadOne(run, art)">
                {{ $t('sop.artifacts.download') }}
              </t-button>
            </td>
          </tr>
          <tr v-if="!run.artifacts.length">
            <td class="sop-art-none" colspan="6">{{ $t('sop.artifacts.runEmpty') }}</td>
          </tr>
        </tbody>
      </table>
    </section>

    <!-- 分页是「按轮次追加」：后端一次给几轮就渲染几轮，缺的产物跟着下一轮补 -->
    <div v-if="hasMore" class="sop-art-more">
      <t-button :loading="loadingMore" @click="load(true)">
        {{ $t('sop.artifacts.loadMore', { loaded: runs.length, total: totalRuns }) }}
      </t-button>
    </div>

    <SopDocPreview
      v-model:visible="previewVisible"
      :artifact="previewArtifact"
      :run-id="previewRunId"
      :knowledge-allowed="canIngest"
      @ingested="onIngested"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRoute, useRouter } from 'vue-router';
import { MessagePlugin } from 'tdesign-vue-next';
import {
  artifactFileURL,
  getItem,
  getItemArtifacts,
  itemArtifactArchiveURL,
  runArtifactArchiveURL,
  type ItemArtifact,
  type ItemArtifactOverview,
  type ItemArtifactRun,
  type RunStatus,
  type SopArtifact,
  type SopItem,
} from '@/api/sop';
import { formatBytes } from '@/api/sop/helpers';
import { getDown } from '@/utils/request';
import { downloadBlob } from '@/utils/downloadFile';
import { useSopStore } from '@/stores/sop';
import SopDocPreview from './components/SopDocPreview.vue';

// 一页拉几轮：一屏能看完，又不会因为轮次多一次把产物全捞回来
const PAGE_SIZE = 8;

const route = useRoute();
const router = useRouter();
const { t } = useI18n();
const store = useSopStore();

const itemId = computed(() => String(route.params.itemId || ''));

const item = ref<SopItem | null>(null);
const overview = ref<ItemArtifactOverview | null>(null);
const runs = ref<ItemArtifactRun[]>([]);
const loading = ref(false);
const loadingMore = ref(false);
const hasMore = ref(false);

const scope = ref<'ok' | 'all'>('ok');
const nodeId = ref('');
const ext = ref('');
const keyword = ref('');

// 下拉选项只增不减：按节点/类型筛选后返回的是子集，若用子集重建选项，下拉会自己塌缩掉
const nodeOptions = ref<{ label: string; value: string }[]>([]);
const extOptions = ref<{ label: string; value: string }[]>([]);

const archivingAll = ref(false);
const archivingRun = ref('');

const previewVisible = ref(false);
const previewRunId = ref('');
const previewArtifact = ref<SopArtifact | null>(null);

// 请求序号：连续切 scope / 节点时会有多个请求在飞，只认最后一次发起的结果
let loadSeq = 0;

const canIngest = computed(() => !!store.currentProject?.kb_id);
const totalRuns = computed(() => (scope.value === 'all' ? overview.value?.all_runs : overview.value?.ok_runs) || 0);

const STATUS_KEYS: Record<RunStatus, string> = {
  succeeded: 'sop.runs.statusSucceeded',
  failed: 'sop.runs.statusFailed',
  running: 'sop.runs.statusRunning',
  queued: 'sop.runs.statusQueued',
  waiting: 'sop.runs.statusWaiting',
  cancelled: 'sop.artifacts.statusCancelled',
  paused: 'sop.artifacts.statusPaused',
};

const TRIGGER_KEYS: Record<string, string> = {
  item_schedule: 'sop.runs.triggerScheduled',
  schedule: 'sop.runs.triggerBatch',
  manual: 'sop.runs.triggerManual',
  api: 'sop.runs.triggerApi',
  child_run: 'sop.runs.triggerChild',
};

function statusText(status: RunStatus): string {
  return STATUS_KEYS[status] ? t(STATUS_KEYS[status]) : status;
}

function statusTone(status: RunStatus): string {
  if (status === 'succeeded') return 'is-ok';
  if (status === 'failed' || status === 'cancelled') return 'is-fail';
  return 'is-wait';
}

function triggerText(kind: string): string {
  return TRIGGER_KEYS[kind] ? t(TRIGGER_KEYS[kind]) : kind || '—';
}

function pad(n: number): string {
  return String(n).padStart(2, '0');
}

function shortTime(value: string | null): string {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

function clockTime(value: string | null): string {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return `${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

function durationText(ms: number): string {
  const total = Math.max(0, Math.round((ms || 0) / 1000));
  if (total >= 3600) {
    return t('sop.artifacts.durHm', { h: Math.floor(total / 3600), m: Math.floor((total % 3600) / 60) });
  }
  if (total >= 60) return t('sop.artifacts.durMs', { m: Math.floor(total / 60), s: total % 60 });
  return t('sop.artifacts.durS', { s: total });
}

// 轮次摘要：成功的报「起止 + 用时」，其余报状态，失败的把原因塞进括号里
function runMeta(run: ItemArtifactRun): string {
  const start = shortTime(run.started_at);
  const n = run.artifacts.length;
  if (run.status === 'succeeded') {
    return t('sop.artifacts.runMetaOk', {
      start,
      end: clockTime(run.finished_at),
      duration: durationText(run.duration_ms),
      n,
    });
  }
  if (run.status === 'failed' && run.error) {
    return t('sop.artifacts.runMetaFail', { start, status: statusText(run.status), error: run.error, n });
  }
  return t('sop.artifacts.runMetaOther', { start, status: statusText(run.status), n });
}

function extText(art: ItemArtifact): string {
  return (art.ext || art.name.slice(art.name.lastIndexOf('.') + 1) || 'file').toUpperCase();
}

function extTone(value: string): string {
  const key = (value || '').toLowerCase();
  if (['md', 'markdown', 'txt'].includes(key)) return 'is-doc';
  if (['html', 'htm'].includes(key)) return 'is-web';
  if (['xlsx', 'xls', 'csv'].includes(key)) return 'is-sheet';
  if (['png', 'jpg', 'jpeg', 'svg', 'webp'].includes(key)) return 'is-img';
  if (['json', 'yaml', 'yml'].includes(key)) return 'is-data';
  return 'is-other';
}

function mergeOptions(run: ItemArtifactRun): void {
  for (const art of run.artifacts) {
    if (art.node_id && !nodeOptions.value.some((o) => o.value === art.node_id)) {
      nodeOptions.value.push({ value: art.node_id, label: art.node_name || art.node_id });
    }
    const key = (art.ext || '').toLowerCase();
    if (key && !extOptions.value.some((o) => o.value === key)) {
      extOptions.value.push({ value: key, label: key.toUpperCase() });
    }
  }
}

async function load(more = false): Promise<void> {
  if (!itemId.value) return;
  const seq = ++loadSeq;
  if (more) loadingMore.value = true;
  else loading.value = true;
  try {
    const res = await getItemArtifacts(itemId.value, {
      scope: scope.value,
      limit: PAGE_SIZE,
      // 分页按「已加载轮次数」做偏移：后端以轮次为单位分页，不是按产物条数
      offset: more ? runs.value.length : 0,
      node_id: nodeId.value || undefined,
      ext: ext.value || undefined,
      keyword: keyword.value.trim() || undefined,
    });
    if (seq !== loadSeq) return; // 已有更新的请求发出，丢弃这次结果
    overview.value = res;
    runs.value = more ? [...runs.value, ...res.runs] : res.runs;
    hasMore.value = res.has_more;
    res.runs.forEach(mergeOptions);
  } catch (error: any) {
    if (seq !== loadSeq) return;
    MessagePlugin.error(error?.message || t('sop.artifacts.loadFailed'));
  } finally {
    if (seq === loadSeq) {
      loading.value = false;
      loadingMore.value = false;
    }
  }
}

function toSopArtifact(runId: string, art: ItemArtifact): SopArtifact {
  return {
    id: art.id,
    run_id: runId,
    node_id: art.node_id,
    attempt: 0,
    name: art.name,
    path: art.path,
    media_type: art.media_type,
    size: art.size,
    sha256: '',
    kb_id: art.kb_id,
    knowledge_id: art.knowledge_id,
    ingested_at: art.knowledge_id ? art.created_at : null,
    created_at: art.created_at,
  };
}

function openPreview(run: ItemArtifactRun, art: ItemArtifact): void {
  previewRunId.value = run.run_id;
  previewArtifact.value = toSopArtifact(run.run_id, art);
  previewVisible.value = true;
}

// 入库成功后回写当前行，避免标签与按钮状态滞后于服务端
function onIngested(updated: SopArtifact): void {
  for (const run of runs.value) {
    const hit = run.artifacts.find((a) => a.id === updated.id);
    if (hit) {
      hit.knowledge_id = updated.knowledge_id;
      break;
    }
  }
}

async function downloadOne(run: ItemArtifactRun, art: ItemArtifact): Promise<void> {
  try {
    // 产物接口要鉴权头：走 getDown 拿 Blob 再落盘，直接 window.open 会 401
    const blob = await getDown(artifactFileURL(run.run_id, art.id, true));
    downloadBlob(blob, art.name);
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.artifacts.downloadFailed'));
  }
}

async function downloadRun(run: ItemArtifactRun): Promise<void> {
  archivingRun.value = run.run_id;
  try {
    const blob = await getDown(runArtifactArchiveURL(run.run_id));
    downloadBlob(blob, `${item.value?.no || itemId.value}-run${run.seq}.zip`);
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.artifacts.packFailed'));
  } finally {
    archivingRun.value = '';
  }
}

async function downloadAll(): Promise<void> {
  archivingAll.value = true;
  try {
    // 整包按当前 scope 打，避免「只看成功」时把失败轮次的半成品也带出去
    const blob = await getDown(itemArtifactArchiveURL(itemId.value, scope.value));
    downloadBlob(blob, `${item.value?.no || itemId.value}-artifacts.zip`);
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.artifacts.packFailed'));
  } finally {
    archivingAll.value = false;
  }
}

function openRun(run: ItemArtifactRun): void {
  router.push({ name: 'sopRunDetail', params: { id: run.run_id } });
}

function goBack(): void {
  router.push({ name: 'sopTasks' });
}

// scope / 下拉变化立刻重拉第一页（offset 归零）；关键词单独防抖，避免每敲一个字打一次接口
watch([scope, nodeId, ext], () => {
  void load();
});

let keywordTimer: number | undefined;
watch(keyword, () => {
  window.clearTimeout(keywordTimer);
  keywordTimer = window.setTimeout(() => {
    void load();
  }, 350);
});

onMounted(async () => {
  void load();
  try {
    item.value = await getItem(itemId.value);
  } catch {
    // 事项信息只用于标题/编号展示，取不到就用路由参数兜底，不阻塞产物列表
  }
});
</script>

<style scoped lang="less">
@import './sopItemArtifacts.less';
</style>
