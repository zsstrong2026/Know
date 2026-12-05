<template>
  <!-- 事项 AI 分析对话：在详情内完成首轮分析 + 多轮追问，不再跳转平台通用对话页 -->
  <t-dialog
    :visible="visible"
    :header="`✦ ${$t('sop.analysis.title')}`"
    :footer="false"
    width="720px"
    :close-on-overlay-click="false"
    @close="close"
  >
    <div class="sop-an">
      <div class="sop-an-sub">{{ subtitle }}</div>
      <div ref="scrollEl" class="sop-an-body">
        <p v-if="!messages.length && !sending" class="sop-an-empty">{{ $t('sop.analysis.empty') }}</p>
        <div v-for="(msg, index) in messages" :key="index" class="sop-an-msg" :class="`is-${msg.role}`">
          <PmMarkdown v-if="msg.role === 'assistant'" :content="msg.text" />
          <p v-else>{{ msg.text }}</p>
        </div>
        <p v-if="sending && !streamText" class="sop-an-thinking">{{ $t('sop.analysis.thinking') }}</p>
        <div v-if="!messages.length && !sending" class="sop-an-start">
          <t-button size="small" theme="primary" :loading="sending" @click="runFirstAnalysis">
            {{ $t('sop.analysis.start') }}
          </t-button>
        </div>
      </div>
      <div class="sop-an-foot">
        <t-input
          v-model="draft"
          :disabled="sending"
          :placeholder="$t('sop.analysis.placeholder')"
          @enter="send"
        />
        <!-- 分析进行中：把「发送」换成「停止」，用户可随时结束并保留已生成内容 -->
        <t-button
          v-if="sending"
          size="small"
          theme="default"
          variant="outline"
          @click="stopAnalysis"
        >
          {{ $t('sop.analysis.stop') }}
        </t-button>
        <t-button
          v-else
          size="small"
          theme="primary"
          :disabled="!draft.trim()"
          @click="send"
        >
          {{ $t('sop.analysis.send') }}
        </t-button>
      </div>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { MessagePlugin } from 'tdesign-vue-next';
import {
  streamAnalyzeItem,
  streamFollowUpItemAnalysis,
  type SopItemAnalysis,
} from '@/api/sop';
import PmMarkdown from '@/views/pm/components/PmMarkdown.vue';

interface ChatEntry {
  role: 'user' | 'assistant';
  text: string;
}

const props = defineProps<{
  visible: boolean;
  itemId: string;
  itemLabel: string;
  /** 已落库的分析结论：打开弹窗即作为首条助手消息。 */
  initialContent?: string;
  initialSessionId?: string;
  /** 从「AI 分析」入口打开时直接跑首轮分析。 */
  autoStart?: boolean;
}>();

const emit = defineEmits<{
  'update:visible': [value: boolean];
  /** 首轮分析已回写事项，父级据此刷新详情。 */
  updated: [content: string];
}>();

const { t } = useI18n();
const messages = ref<ChatEntry[]>([]);
const draft = ref('');
const sending = ref(false);
/** 流式过程中已生成的正文；非空时替代「正在思考」提示。 */
const streamText = ref('');
const sessionId = ref('');
const scrollEl = ref<HTMLElement | null>(null);
/** 当前流式请求的中止句柄：点「停止」或关闭弹窗都要 abort。 */
let controller: AbortController | null = null;

const subtitle = computed(() => props.itemLabel || '');

/** 滚动到底部：新消息与思考提示都要始终可见。 */
async function scrollToEnd() {
  await nextTick();
  const el = scrollEl.value;
  if (el) el.scrollTop = el.scrollHeight;
}

function reset() {
  abortStream();
  messages.value = [];
  draft.value = '';
  streamText.value = '';
  sessionId.value = props.initialSessionId || '';
  // 主动点「AI 分析」= 重新分析：不重复挂上一次结论，避免看到两份相似回答。
  if (!props.autoStart && props.initialContent) {
    messages.value.push({ role: 'assistant', text: props.initialContent });
  }
}

watch(
  () => props.visible,
  (visible) => {
    if (!visible) return;
    reset();
    if (props.autoStart || !messages.value.length) void runFirstAnalysis();
  },
);

/** 中止进行中的流式请求（幂等）。 */
function abortStream() {
  controller?.abort();
  controller = null;
}

/**
 * 流式跑一轮问答并渲染到一个新气泡里（首轮分析与追问共用）。
 *
 * 用户点「停止」时 abort 请求，服务端 ctx 取消并把已生成内容保留；
 * 前端保留已显示内容，不再报错。返回最终正文（空串表示被停止且无内容）。
 */
async function streamIntoBubble(
  run: (onDelta: (chunk: string) => void, signal: AbortSignal) => Promise<SopItemAnalysis>,
): Promise<string> {
  // 占位气泡：流式增量直接写进这一条，避免每块都新建消息。
  const bubble: ChatEntry = { role: 'assistant', text: '' };
  messages.value.push(bubble);
  controller = new AbortController();
  const signal = controller.signal;
  try {
    const result = await run((chunk) => {
      bubble.text += chunk;
      streamText.value = bubble.text;
      void scrollToEnd();
    }, signal);
    sessionId.value = result.session_id || sessionId.value;
    // 以 done 帧的完整正文为准（增量可能因截断略有出入）。
    bubble.text = result.content || bubble.text;
    return bubble.text.trim();
  } catch (error: any) {
    if (signal.aborted) {
      // 停止：保留已生成内容；空内容则移除占位气泡。
      if (!bubble.text.trim()) messages.value = messages.value.filter((m) => m !== bubble);
      return bubble.text.trim();
    }
    messages.value = messages.value.filter((m) => m !== bubble);
    MessagePlugin.error(error?.message || t('sop.analysis.failed'));
    return '';
  }
}

/** 首轮分析：流式生成，结束后后端已回写事项（父级据此刷新详情）。 */
async function runFirstAnalysis() {
  if (sending.value) return;
  sending.value = true;
  streamText.value = '';
  try {
    const content = await streamIntoBubble((onDelta, signal) =>
      streamAnalyzeItem(props.itemId, onDelta, signal),
    );
    if (content) emit('updated', content);
  } finally {
    sending.value = false;
    controller = null;
    streamText.value = '';
    await scrollToEnd();
  }
}

/** 停止分析：中断请求，已生成内容由后端落库、前端保留。 */
function stopAnalysis() {
  if (!sending.value) return;
  abortStream();
}

/** 追问：复用会话继续提问，回答流式追加到消息列表（不覆盖已落库结论）。 */
async function send() {
  const text = draft.value.trim();
  if (!text || sending.value) return;
  messages.value.push({ role: 'user', text });
  draft.value = '';
  sending.value = true;
  streamText.value = '';
  await scrollToEnd();
  try {
    await streamIntoBubble((onDelta, signal) =>
      streamFollowUpItemAnalysis(props.itemId, sessionId.value, text, onDelta, signal),
    );
  } finally {
    sending.value = false;
    controller = null;
    streamText.value = '';
    await scrollToEnd();
  }
}

function close() {
  abortStream();
  emit('update:visible', false);
}

// 弹窗被销毁（如切走事项）时也要断开流，避免悬挂请求。
onUnmounted(abortStream);
</script>

<style lang="less" scoped>
.sop-an {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.sop-an-sub {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-xs);
}

.sop-an-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-height: 240px;
  max-height: 52vh;
  padding: 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-secondarycontainer);
  overflow-y: auto;
}

.sop-an-empty {
  margin: 0;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm);
}

.sop-an-start {
  display: flex;
  justify-content: center;
  padding: 8px 0;
}

.sop-an-msg {
  max-width: 88%;
  padding: 8px 11px;
  border-radius: var(--app-radius-md);
  font-size: var(--app-text-sm);
  line-height: 1.7;
  overflow-wrap: anywhere;

  &.is-assistant {
    align-self: flex-start;
    background: var(--td-bg-color-container);
    border: 1px solid var(--td-component-stroke);
  }

  &.is-user {
    align-self: flex-end;
    background: var(--td-brand-color-1);
    color: var(--td-text-color-primary);

    p {
      margin: 0;
    }
  }
}

.sop-an-thinking {
  margin: 0;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm);
}

.sop-an-foot {
  display: flex;
  align-items: center;
  gap: 8px;
}
</style>
