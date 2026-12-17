<template>
  <!-- 实时输出：SSE 追帧 + 历史回放共用一份行数据，按节点筛选 -->
  <section class="sop-stream">
    <header class="sop-stream-head">
      <b>{{ $t('sop.runDetailPage.live') }}</b>
      <span class="sop-live" :class="{ on: streaming }">
        <i /> {{ streaming ? $t('sop.runDetailPage.streaming') : $t('sop.runDetailPage.streamIdle') }}
      </span>
      <span v-if="backfilled > 0" class="sop-backfill">
        {{ $t('sop.runDetailPage.backfilled', { n: backfilled }) }}
      </span>

      <div class="sop-stream-tools">
        <button
          v-for="chip in filters"
          :key="chip.value"
          type="button"
          class="sop-chip"
          :class="{ on: nodeFilter === chip.value }"
          @click="nodeFilter = chip.value"
        >
          {{ chip.label }}<span class="c">{{ chip.count }}</span>
        </button>
        <!-- 整块都可点、可键盘操作：命中区域不止 24px 的滑块，点文字同样能切换 -->
        <button
          type="button"
          class="sop-auto"
          role="switch"
          :aria-checked="autoScroll"
          :aria-label="$t('sop.runDetailPage.autoScroll')"
          @click="autoScroll = !autoScroll"
        >
          <span class="sop-switch" :class="{ on: autoScroll }" aria-hidden="true" />
          {{ $t('sop.runDetailPage.autoScroll') }}
        </button>
        <button type="button" class="sop-link" @click="reconnect">
          {{ $t('sop.runDetailPage.reconnect') }}
        </button>
      </div>
    </header>

    <div ref="scrollEl" class="sop-stream-body">
      <div v-for="line in visibleLines" :key="line.id" class="sop-line" :class="`is-${line.kind}`">
        <span v-if="line.at" class="sop-line-time">{{ shortTime(line.at) }}</span>
        <div class="sop-line-body">
          <span v-if="line.nodeId" class="sop-line-node">{{ nodeName(line.nodeId) }}</span>
          <template v-if="line.kind === 'tool'">
            <span class="sop-tool-name">→ {{ line.toolName }}</span>
            <!-- 连续同工具调用已折叠：直接标明次数，避免几百条同类记录淹没有效信息 -->
            <span v-if="(line.repeat || 1) > 1" class="sop-tool-repeat">×{{ line.repeat }}</span>
            <button
              v-if="line.payload"
              type="button"
              class="sop-tool-payload"
              :class="{ open: expanded.has(line.id) }"
              :title="line.payload"
              @click="toggleExpand(line.id)"
            >
              {{ line.payload }}
            </button>
          </template>
          <template v-else-if="line.kind === 'tool_result'">
            <span class="sop-tool-name">← {{ line.toolName }}</span>
            <span>{{ line.text }}</span>
          </template>
          <!-- 正文按 Markdown 渲染：模型输出里的标题、列表、强调直接成型，不是裸源码 -->
          <SopMarkdown
            v-else-if="line.kind === 'text' || line.kind === 'result'"
            class="sop-line-md"
            :content="line.text"
          />
          <template v-else>{{ line.text }}</template>
        </div>
      </div>

      <div v-if="!visibleLines.length" class="sop-stream-empty">
        {{ $t('sop.runDetailPage.noEvents') }}
        <span class="hint">{{ $t('sop.runDetailPage.noEventsHint') }}</span>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { StreamLine } from '@/api/sop/streamLines';
import SopMarkdown from './SopMarkdown.vue';

const props = defineProps<{
  lines: StreamLine[];
  /** 节点 id → 显示名（筛选 chip 与行内前缀共用）。 */
  nodeNames: Record<string, string>;
  streaming: boolean;
  /** 已回放的历史行数（>0 时提示用户看到的不是全实时）。 */
  backfilled: number;
}>();

const emit = defineEmits<{ reconnect: [] }>();

const { t } = useI18n();
const nodeFilter = ref('all');
const autoScroll = ref(true);
const expanded = ref(new Set<number>());
const scrollEl = ref<HTMLElement | null>(null);

const filters = computed(() => {
  const counts = new Map<string, number>();
  for (const line of props.lines) {
    if (!line.nodeId) continue;
    counts.set(line.nodeId, (counts.get(line.nodeId) || 0) + 1);
  }
  return [
    { value: 'all', label: t('sop.runDetailPage.filterAll'), count: props.lines.length },
    ...[...counts.entries()].map(([id, count]) => ({
      value: id,
      label: props.nodeNames[id] || id,
      count,
    })),
  ];
});

// 倒序展示：最新一条固定在顶部，历史记录向下排列（props.lines 仍按时间正序存放）。
const visibleLines = computed(() => {
  const filtered =
    nodeFilter.value === 'all'
      ? props.lines
      : props.lines.filter((line) => line.nodeId === nodeFilter.value);
  return [...filtered].reverse();
});

// 选中的节点被清空（切换运行）时退回「全部」，避免筛选出空列表
watch(
  () => props.nodeNames,
  (names) => {
    if (nodeFilter.value !== 'all' && !names[nodeFilter.value]) nodeFilter.value = 'all';
  },
);

function toggleExpand(id: number) {
  const next = new Set(expanded.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  expanded.value = next;
}

function nodeName(id: string): string {
  return props.nodeNames[id] || id;
}

function shortTime(value: string): string {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '';
  return date.toLocaleTimeString('zh-CN', { hour12: false });
}

function reconnect() {
  emit('reconnect');
}

/** 自动滚到最新（倒序展示下最新在顶部）：由「自动滚动」开关控制，关掉后用户可自由回看历史。 */
async function stickToBottom(force = false) {
  await nextTick();
  const el = scrollEl.value;
  if (!el) return;
  if (force || autoScroll.value) el.scrollTop = 0;
}

/** 行数与正文总长的组合指纹：正文合并后会继续变长（行数不变），只盯长度会漏跟。 */
const scrollKey = computed(() => {
  let total = 0;
  for (const line of props.lines) total += line.text.length;
  return `${props.lines.length}:${total}:${nodeFilter.value}`;
});

watch(scrollKey, () => void stickToBottom());

// 重新打开开关时立刻回顶部（最新记录），否则要等下一批事件才跟上
watch(autoScroll, (on) => {
  if (on) void stickToBottom(true);
});

// 首次渲染（历史回放已就绪）直接定位到顶部，让用户看到最新进展
onMounted(() => void stickToBottom(true));

defineExpose({ stickToBottom });
</script>

<style lang="less" scoped src="./sopStreamPanel.less"></style>
