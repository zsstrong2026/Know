<template>
  <aside class="sop-ai">
    <header class="sop-ai-head">
      <b>{{ $t('sop.ai.title') }}</b>
      <button
        v-if="!nodeMode"
        type="button"
        class="sop-ai-example-btn"
        @click="openExamples"
      >
        {{ $t('sop.ai.examplesButton') }}
      </button>
      <span v-if="nodeMode" class="sop-chip on">
        {{ $t('sop.ai.nodeChip', { name: nodeName }) }}
        <button type="button" class="sop-chip-x" @click="exitNodeMode">×</button>
      </span>
    </header>

    <div ref="scrollEl" class="sop-ai-messages">
      <div v-for="(msg, index) in messages" :key="index" class="sop-ai-msg" :class="`is-${msg.role}`">
        <PmMarkdown v-if="msg.role === 'assistant'" :content="msg.text" />
        <p v-else>{{ msg.text }}</p>
      </div>
      <div v-if="!messages.length && !review" class="sop-ai-empty">{{ $t('sop.ai.empty') }}</div>
      <!-- 等待提示：评审/生成请求返回前占位，避免面板看起来没反应 -->
      <div v-if="streaming" class="sop-ai-msg is-assistant is-waiting" role="status" aria-live="polite">
        <span class="sop-ai-typing" aria-hidden="true"><i /><i /><i /></span>
        <span class="sop-ai-waiting-text">{{ waitingText }}</span>
      </div>
      <!-- 流程检查反馈：先反馈问题与待确认项，用户确认后才把草稿生成到画布 -->
      <section v-if="review" class="sop-ai-review" :class="{ 'is-ready': review.ready }" aria-live="polite">
        <div class="sop-ai-review-head">
          <b>{{ $t('sop.ai.review.title') }}</b>
          <span class="sop-ai-review-state">
            {{ review.ready ? $t('sop.ai.review.ready') : $t('sop.ai.review.pending') }}
          </span>
        </div>
        <p v-if="review.summary" class="sop-ai-review-summary">{{ review.summary }}</p>
        <div v-if="review.steps?.length" class="sop-ai-review-block">
          <b>{{ $t('sop.ai.review.steps') }}</b>
          <ol>
            <li v-for="(step, index) in review.steps" :key="index">
              <span class="name">{{ step.name }}</span>
              <span class="step-meta">
                <span class="type">{{ step.type }}</span>
                <span v-if="step.deliverable" class="deliverable">{{ step.deliverable }}</span>
              </span>
            </li>
          </ol>
        </div>
        <div v-if="review.issues?.length" class="sop-ai-review-block is-issues">
          <b>{{ $t('sop.ai.review.issues') }}</b>
          <ul>
            <li v-for="(issue, index) in review.issues" :key="index" :class="`lv-${issue.level || 'warn'}`">
              <span class="tag">
                {{ issue.level === 'block' ? $t('sop.ai.review.block') : $t('sop.ai.review.warn') }}
              </span>
              <span class="title">{{ issue.title }}</span>
              <span v-if="issue.detail" class="detail">{{ issue.detail }}</span>
              <span v-if="issue.suggestion" class="suggestion">
                {{ $t('sop.ai.review.suggestion') }}：{{ issue.suggestion }}
              </span>
            </li>
          </ul>
        </div>
        <div v-if="review.questions?.length" class="sop-ai-review-block is-questions">
          <b>{{ $t('sop.ai.review.questions') }}</b>
          <ul>
            <li v-for="(question, index) in review.questions" :key="index">
              <div>{{ question.question }}</div>
              <div v-if="question.guess" class="guess">
                {{ $t('sop.ai.review.guess') }}：{{ question.guess }}
              </div>
            </li>
          </ul>
        </div>
        <p v-if="!review.ready" class="sop-ai-review-hint">{{ $t('sop.ai.review.hint') }}</p>
        <div class="sop-ai-review-actions">
          <t-button
            v-if="!review.ready && review.questions?.length"
            size="small"
            variant="outline"
            :disabled="streaming"
            @click="adoptGuesses"
          >
            {{ $t('sop.ai.review.adoptGuesses') }}
          </t-button>
          <t-button
            size="small"
            theme="primary"
            :disabled="streaming || !review.ready"
            @click="confirmGenerate"
          >
            {{ $t('sop.ai.review.confirmGenerate') }}
          </t-button>
        </div>
      </section>
    </div>

    <div v-if="cards.length" class="sop-diffs">
      <div class="sop-diffs-head">
        <b>{{ $t('sop.ai.pending', { n: cards.length }) }}</b>
        <button type="button" variant="text" @click="discardDraft">{{ $t('sop.ai.discard') }}</button>
      </div>
      <div v-for="(card, index) in cards" :key="index" class="sop-diff">
        <div class="sop-diff-head">
          <span class="sop-diff-node">{{ card.nodeName }}</span>
          <b>{{ card.field }}</b>
          <button type="button" class="sop-diff-apply" @click="applyOne(card)">
            {{ $t('sop.ai.applyOne') }}
          </button>
        </div>
        <div class="sop-diff-values">
          <span class="from">{{ card.from }}</span>
          <span class="arrow">→</span>
          <span class="to">{{ card.to }}</span>
        </div>
        <div v-if="card.reason" class="sop-diff-reason">{{ card.reason }}</div>
      </div>
      <div class="sop-diffs-actions">
        <t-button size="small" theme="primary" :disabled="readonly" @click="applyAll">
          {{ $t('sop.ai.applyAll') }}
        </t-button>
      </div>
    </div>

    <div v-if="skipped.length" class="sop-skipped">
      <b>{{ $t('sop.ai.skipped', { n: skipped.length }) }}</b>
      <ul>
        <li v-for="(item, index) in skipped" :key="index">{{ item.op }}：{{ item.reason }}</li>
      </ul>
      <div v-if="showsCapabilityLinks" class="sop-skipped-links">
        <router-link to="/platform/toolbox/skills">{{ $t('settings.skills.title') }}</router-link>
        <span>/</span>
        <router-link to="/platform/toolbox/mcp">{{ $t('settings.mcpService') }}</router-link>
      </div>
    </div>

    <div class="sop-ai-footer">
      <t-textarea
        v-model="instruction"
        class="sop-ai-input"
        :disabled="streaming"
        :autosize="{ minRows: 3, maxRows: 8 }"
        :placeholder="inputPlaceholder"
        @keydown="onInputKeydown"
      />
      <div class="sop-ai-actions">
        <t-button
          size="small"
          theme="primary"
          :disabled="streaming || !instruction.trim()"
          :loading="streaming"
          @click="send"
        >
          {{ $t('sop.ai.send') }}
        </t-button>
        <t-button v-if="nodeMode && !instruction.trim()" size="small" variant="outline" :loading="streaming" @click="generateNodeConfig">
          {{ $t('sop.ai.generateConfig') }}
        </t-button>
      </div>
    </div>

    <div v-if="readonly" class="sop-ai-readonly">{{ $t('sop.ai.readonlyHint') }}</div>

    <!-- AI 编排示例：14 个行业示例，单选后同步提示词到下方输入框 -->
    <t-dialog
      :visible="examplesOpen"
      width="720px"
      placement="center"
      :header="$t('sop.ai.examplesTitle')"
      :confirm-btn="{ content: $t('common.confirm'), disabled: !selectedExample }"
      :on-confirm="closeExamples"
      :on-close="closeExamples"
      @close="closeExamples"
    >
      <div class="sop-example-dialog">
        <p class="sop-example-hint">{{ $t('sop.ai.examplesHint') }}</p>
        <div class="sop-example-list" role="radiogroup" :aria-label="$t('sop.ai.examplesTitle')">
          <button
            v-for="item in exampleOptions"
            :key="item.key"
            type="button"
            role="radio"
            :aria-checked="selectedExample === item.key"
            class="sop-example-item"
            :class="{ on: selectedExample === item.key }"
            @click="chooseExample(item.key)"
          >
            <span class="sop-example-radio" aria-hidden="true"><i /></span>
            <span class="sop-example-body">
              <b>{{ item.label }}</b>
              <span class="sop-example-prompt">{{ item.prompt }}</span>
            </span>
          </button>
        </div>
      </div>
    </t-dialog>
  </aside>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { MessagePlugin } from 'tdesign-vue-next';
import {
  orchestrate,
  reviewFlow,
  type SopApplyOpsResult,
  type SopDefinition,
} from '@/api/sop';
import { diffDefinitions } from '@/api/sop/helpers';
import { autoLayout, settleAiPositions, stripCycleEdges } from '../canvas/layout';
import type { DiffCard } from '@/api/sop';
import { useSopAiStore, createSopAiSession, SOP_AI_NEW_KEY } from '@/stores/sopAi';
import PmMarkdown from '@/views/pm/components/PmMarkdown.vue';
import { SOP_AI_PROMPT_EXAMPLES, type SopAiPromptExampleKey } from '../aiPromptExamples';

const props = defineProps<{
  templateId: string;
  def: SopDefinition;
  readonly: boolean;
  nodeId?: string;
  nodeName?: string;
  /**
   * 待自动发送的提示词：新建模板时用户填写的 AI 编排需求。
   * 面板挂载后自动发一次，消费完 emit auto-consumed 清空，避免重挂载重复发送。
   */
  autoInstruction?: string;
}>();

const emit = defineEmits<{
  'apply-definition': [SopDefinition];
  'exit-node-mode': [];
  'auto-consumed': [];
}>();

const { t } = useI18n();

const instruction = ref('');
const streaming = ref(false);
const scrollEl = ref<HTMLElement | null>(null);

// 会话按模板 id 存在 store 里：切到别的画布再切回来，聊天记录与待应用草稿都还在
const aiStore = useSopAiStore();
const sessionKey = computed(() => props.templateId || SOP_AI_NEW_KEY);
const fallbackSession = createSopAiSession();
// 在 watch 里建会话，避免在 computed 求值过程中改状态
watch(sessionKey, (key) => aiStore.ensure(key), { immediate: true });
const session = computed(() => aiStore.sessions[sessionKey.value] || fallbackSession);
const messages = computed(() => session.value.messages);
const pendingDefinition = computed(() => session.value.pendingDefinition);
const skipped = computed(() => session.value.skipped);
/** 流程生成前的评审结果：非空时展示评审卡，先确认再生成。 */
const review = computed(() => session.value.review);
/** 当前进行中的动作：决定等待文案（评审中 / 生成中）。 */
const pendingAction = ref<'review' | 'generate'>('review');
// 出现能力缺口/技能/MCP 相关提示时，给出技能管理与 MCP 配置入口（只引导，不自动安装）
const showsCapabilityLinks = computed(() =>
  skipped.value.some((item) => /能力缺口|技能|MCP/.test(item.reason)),
);

const nodeMode = computed(() => !!props.nodeId);

/** 等待文案：评审与生成阶段分别提示，避免用户以为 AI 在直接改画布。 */
const waitingText = computed(() => {
  if (nodeMode.value) return t('sop.ai.thinking');
  return pendingAction.value === 'generate' ? t('sop.ai.review.generating') : t('sop.ai.review.checking');
});

/** 输入框占位：评审中出现时提示用户回答问题或补充调整。 */
const inputPlaceholder = computed(() =>
  review.value && !nodeMode.value ? t('sop.ai.review.placeholder') : t('sop.ai.placeholder'),
);

const examplesOpen = ref(false);
const selectedExample = ref<SopAiPromptExampleKey | ''>('');
const exampleOptions = computed(() =>
  SOP_AI_PROMPT_EXAMPLES.map((example) => ({
    key: example.key,
    label: t(example.labelKey),
    prompt: t(example.promptKey),
  })),
);

const cards = computed<DiffCard[]>(() =>
  pendingDefinition.value ? diffDefinitions(props.def, pendingDefinition.value) : [],
);

async function scrollToBottom() {
  await nextTick();
  if (scrollEl.value) scrollEl.value.scrollTop = scrollEl.value.scrollHeight;
}

// 切回画布时恢复的历史记录直接滚到最新一条
onMounted(scrollToBottom);

/**
 * 新建模板带入的提示词：面板一挂载就自动发一次编排。
 * 只消费一次——发完立即通知父组件清空，避免切换侧栏导致面板重挂载时重复生成。
 */
watch(
  () => props.autoInstruction,
  (text) => {
    if (!text || !text.trim()) return;
    instruction.value = text;
    emit('auto-consumed');
    // 新建模板的自动编排同样先走评审：先反馈问题，确认后再生成到画布
    if (!nodeMode.value) clearReview();
    void send();
  },
  { immediate: true },
);

/** 打开示例弹窗：当前输入框内容若正好是某个示例提示词，则恢复对应单选高亮。 */
function openExamples() {
  const current = instruction.value.trim();
  selectedExample.value =
    SOP_AI_PROMPT_EXAMPLES.find((example) => t(example.promptKey).trim() === current)?.key || '';
  examplesOpen.value = true;
}

/** 单选行业示例：立即把对应提示词同步到面板下方输入框。 */
function chooseExample(key: SopAiPromptExampleKey) {
  const example = SOP_AI_PROMPT_EXAMPLES.find((item) => item.key === key);
  if (!example) return;
  selectedExample.value = key;
  instruction.value = t(example.promptKey);
}

function closeExamples() {
  examplesOpen.value = false;
}

/**
 * AI 编排一律草稿：apply 只改**画布未保存定义**（由设计器入历史栈），
 * 不自动保存、不自动发布。
 */
function absorbResult(result: SopApplyOpsResult) {
  // 把服务端清理未知技能/MCP 的修正说明一并展示，让用户知道模板被改动过
  const warnings = (result.warnings || []).map((reason) => ({ op: 'inventory', reason }));
  session.value.skipped = [...(result.skipped || []), ...warnings];
  // 新增节点同样要落位，否则会和已有卡片叠在一起
  session.value.pendingDefinition = result.definition
    ? settleAiPositions(result.definition, props.def)
    : null;
}

/** 多行输入：Enter 发送，Shift+Enter 换行（输入法组合中不拦截）。
 *  TDesign 的 keydown 回调签名是 (值, { e })，不是原生事件。 */
function onInputKeydown(_value: unknown, ctx: { e: KeyboardEvent }) {
  const event = ctx?.e;
  if (!event || event.key !== 'Enter' || event.shiftKey || event.isComposing) return;
  event.preventDefault();
  send();
}

/** 发送主入口：node 模式沿用直接编排；flow 模式先评审、再确认生成。 */
async function send() {
  const text = instruction.value.trim();
  if (!text || streaming.value) return;
  instruction.value = '';
  if (nodeMode.value) {
    await sendNodeInstruction(text);
    return;
  }
  // flow 模式：还没有评审结果 → 首轮评审；已有评审结果 → 本轮是用户的回答/调整
  const initial = !session.value.review;
  await startReviewRound(text, initial);
}

/** 一轮评审：首轮带完整需求，后续轮带 session_id 复用会话；不修改画布。 */
async function startReviewRound(text: string, initial: boolean) {
  if (streaming.value) return;
  messages.value.push({ role: 'user', text });
  pendingAction.value = 'review';
  streaming.value = true;
  await scrollToBottom();
  try {
    const result = await reviewFlow({
      instruction: text,
      session_id: initial ? undefined : session.value.review?.session_id || undefined,
      inventory: {},
    });
    session.value.review = result;
    if (initial) {
      session.value.reviewPrompt = text;
      session.value.reviewReplies = [];
      // 一轮新需求开始时清掉上一版生成的遗留提醒，避免与当前评审混淆
      session.value.skipped = [];
    } else {
      session.value.reviewReplies.push(text);
    }
  } catch (error: any) {
    const message = error?.message || t('sop.ai.failed');
    messages.value.push({ role: 'assistant', text: message });
    MessagePlugin.error(message);
  } finally {
    streaming.value = false;
    await scrollToBottom();
  }
}

/** 节点模式：直接产出 ops 与差异卡，确认应用后再改画布（原有行为）。 */
async function sendNodeInstruction(text: string) {
  messages.value.push({ role: 'user', text });
  pendingAction.value = 'review';
  streaming.value = true;
  await scrollToBottom();
  try {
    const result = await orchestrate({
      template_id: props.templateId,
      mode: 'node',
      instruction: text,
      node_id: props.nodeId,
      definition: props.def,
      inventory: {},
    });
    absorbResult(result as SopApplyOpsResult);
    messages.value.push({ role: 'assistant', text: t('sop.ai.nodeReady') });
  } catch (error: any) {
    const message = error?.message || t('sop.ai.failed');
    messages.value.push({ role: 'assistant', text: message });
    MessagePlugin.error(message);
  } finally {
    streaming.value = false;
    await scrollToBottom();
  }
}

/** 把评审阶段确认过的原始需求与补充答复拼成最终生成指令。 */
function buildFlowInstruction(): string {
  const parts = [session.value.reviewPrompt.trim()];
  if (session.value.reviewReplies.length) {
    parts.push(
      `${t('sop.ai.review.confirmedNotes')}\n` +
        session.value.reviewReplies.map((reply, index) => `${index + 1}. ${reply}`).join('\n'),
    );
  }
  parts.push(t('sop.ai.review.confirmedSuffix'));
  return parts.filter(Boolean).join('\n\n');
}

/** 评审问题一键采用建议答案：当作一轮用户答复再让 AI 复核。 */
async function adoptGuesses() {
  const questions = session.value.review?.questions || [];
  if (!questions.length || streaming.value) return;
  const lines = questions.map(
    (question, index) => `${index + 1}. ${question.question}${question.guess ? ` → ${question.guess}` : ''}`,
  );
  const text = `${t('sop.ai.review.adoptPrefix')}\n${lines.join('\n')}`;
  await startReviewRound(text, false);
}

/** 评审通过且用户点击「确认并生成」后才调用 flow 编排并把草稿放到画布。 */
async function confirmGenerate() {
  if (streaming.value || !session.value.review?.ready) return;
  pendingAction.value = 'generate';
  streaming.value = true;
  await scrollToBottom();
  try {
    const result = await orchestrate({
      template_id: props.templateId,
      mode: 'flow',
      instruction: buildFlowInstruction(),
      session_id: session.value.review?.session_id || undefined,
      definition: props.def,
      inventory: {},
    });
    applyFlowDraft(result as { definition: SopDefinition; warnings?: string[]; notes?: string[] });
    // 生成成功后收起评审卡，避免同一版结论被重复生成
    clearReview();
  } catch (error: any) {
    const message = error?.message || t('sop.ai.failed');
    messages.value.push({ role: 'assistant', text: message });
    MessagePlugin.error(message);
  } finally {
    streaming.value = false;
    await scrollToBottom();
  }
}

/** flow 模式草稿落地：清理成环反向边 → 整份自动排版 → 写入画布（不发消息由调用方处理）。 */
function applyFlowDraft(draft: { definition: SopDefinition; warnings?: string[]; notes?: string[] }) {
  // 整份定义草稿（warnings=待修问题，notes=已代做的修正）；
  // 先清理模型多写的成环反向边，再统一整份自动排版，避免重叠与环依赖阻塞
  const { definition: acyclic, removed } = stripCycleEdges(draft.definition);
  const cycleWarning = /循环依赖|环依赖/;
  session.value.skipped = (draft.warnings || [])
    .filter((reason) => !(removed.length && cycleWarning.test(reason)))
    .map((reason) => ({ op: 'flow', reason }));
  emit('apply-definition', autoLayout(acyclic));
  // 代做的修正（如自动串联连线、清理成环回边）写进对话，让用户知道画布为什么变了
  const extraNotes = removed.length ? [t('sop.ai.cycleEdgesRemoved', { n: removed.length })] : [];
  const notes = [...(draft.notes || []), ...extraNotes].map((note) => `· ${note}`).join('\n');
  messages.value.push({
    role: 'assistant',
    text: notes ? `${t('sop.ai.flowApplied')}\n\n${notes}` : t('sop.ai.flowApplied'),
  });
}

/** 清空当前评审状态：开始新一轮需求或生成成功后调用。 */
function clearReview() {
  session.value.review = null;
  session.value.reviewPrompt = '';
  session.value.reviewReplies = [];
}

/** 零输入「生成配置」：node 模式推断该节点的字段。 */
async function generateNodeConfig() {
  instruction.value = t('sop.ai.generateConfigPrompt');
  await send();
}

/** 单独应用一张卡：把草稿里该节点该字段搬进画布，草稿其余项保留。 */
function applyOne(card: DiffCard) {
  if (props.readonly) {
    MessagePlugin.warning(t('sop.ai.readonlyHint'));
    return;
  }
  const draft = pendingDefinition.value;
  if (!draft) return;
  const key = card.fieldKey || '';
  const next = {
    ...props.def,
    nodes: (props.def.nodes || []).map((node) => {
      if (node.id !== card.nodeId) return node;
      const source = (draft.nodes || []).find((item) => item.id === card.nodeId);
      if (!source) return node;
      if (!key) return { ...source };
      return { ...node, [key]: (source as unknown as Record<string, unknown>)[key] };
    }),
  };
  emit('apply-definition', next);
  // 草稿里把这一项回填成目标值，差异卡随之消失；其余字段继续保留
  session.value.pendingDefinition = {
    ...draft,
    nodes: (draft.nodes || []).map((node) =>
      node.id === card.nodeId && key ? { ...node, [key]: (next.nodes.find((item) => item.id === node.id) as any)?.[key] } : node,
    ),
  };
}

function applyAll() {
  if (props.readonly) {
    MessagePlugin.warning(t('sop.ai.readonlyHint'));
    return;
  }
  if (pendingDefinition.value) emit('apply-definition', pendingDefinition.value);
  session.value.pendingDefinition = null;
  session.value.skipped = [];
}

function discardDraft() {
  session.value.pendingDefinition = null;
  session.value.skipped = [];
}

function exitNodeMode() {
  emit('exit-node-mode');
}
</script>

<style lang="less" scoped src="./sopAiPanel.less"></style>
