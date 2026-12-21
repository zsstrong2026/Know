<template>
  <!-- AI 新建目标：困境 → 多轮追问 → 目标 + 子事项 + 决策记录，确认后一次性落库 -->
  <t-dialog
    :visible="visible"
    width="760px"
    placement="center"
    attach="body"
    :dialog-class-name="dialogClass"
    :close-btn="false"
    :close-on-overlay-click="false"
    @close="close"
  >
    <!-- 头部：AI 身份（光点 + 等宽 eyebrow + 衬线标题）+ 当前步骤胶囊 + 自绘关闭 -->
    <template #header>
      <div class="ga-head">
        <span class="ga-orb" aria-hidden="true">
          <svg viewBox="0 0 24 24" width="19" height="19" fill="none">
            <path d="M12 2.5l1.9 5.6 5.6 1.9-5.6 1.9L12 17.5l-1.9-5.6L4.5 10l5.6-1.9L12 2.5Z" fill="currentColor" />
            <path
              d="M18.6 15.2l.8 2.4 2.4.8-2.4.8-.8 2.4-.8-2.4-2.4-.8 2.4-.8.8-2.4Z"
              fill="currentColor"
              opacity=".55"
            />
          </svg>
        </span>
        <div class="ga-head-main">
          <span class="ga-eyebrow">{{ t('workbench.goalAI.eyebrow') }}</span>
          <h2 class="ga-title">{{ t('workbench.goalAI.title') }}</h2>
        </div>
        <span class="ga-chip">{{ stepChip }}</span>
        <button
          class="ga-close"
          type="button"
          :disabled="busy"
          :aria-label="t('workbench.database.toolbar.close')"
          @click="close"
        >
          <t-icon name="close" size="15px" />
        </button>
      </div>

      <!-- 三步进度：描述 → 追问 → 方案，固定在头部，不随正文滚动 -->
      <ol class="ga-steps">
        <li v-for="(item, index) in stepItems" :key="item.key" :class="{ 'is-on': item.on, 'is-done': item.done }">
          <span class="ga-step-no">{{ String(index + 1).padStart(2, '0') }}</span>
          <span class="ga-step-label">{{ item.label }}</span>
        </li>
      </ol>
    </template>

    <div class="ga-body">
      <div ref="scrollRef" class="ga-scroll" :class="{ 'is-ask': step === 'ask' }">
        <!-- 第一步：困境输入，AI 先开口 -->
        <template v-if="step === 'ask'">
          <div class="ga-bubble is-ai">
            <span class="ga-avatar" aria-hidden="true">
              <svg viewBox="0 0 24 24" width="14" height="14" fill="none">
                <path d="M12 3l1.7 5 5 1.7-5 1.7L12 16.4l-1.7-5-5-1.7 5-1.7L12 3Z" fill="currentColor" />
              </svg>
            </span>
            <div class="ga-bubble-main">
              <span class="ga-bubble-role">{{ t('workbench.goalAI.assistant') }}</span>
              <p class="ga-bubble-text">{{ t('workbench.goalAI.greeting') }}</p>
            </div>
          </div>
        </template>

        <!-- 追问阶段：对话记录 + 本轮问题 + 答复输入 -->
        <template v-else-if="step === 'clarify'">
          <div class="ga-thread">
            <div
              v-for="(message, index) in thread"
              :key="index"
              class="ga-bubble"
              :class="message.role === 'user' ? 'is-user' : 'is-ai'"
            >
              <span v-if="message.role === 'user'" class="ga-avatar is-user">{{ t('workbench.goalAI.you') }}</span>
              <span v-else class="ga-avatar" aria-hidden="true">
                <svg viewBox="0 0 24 24" width="14" height="14" fill="none">
                  <path d="M12 3l1.7 5 5 1.7-5 1.7L12 16.4l-1.7-5-5-1.7 5-1.7L12 3Z" fill="currentColor" />
                </svg>
              </span>
              <div class="ga-bubble-main">
                <span class="ga-bubble-role">
                  {{ message.role === 'user' ? t('workbench.goalAI.you') : t('workbench.goalAI.assistant') }}
                </span>
                <p class="ga-bubble-text">{{ message.content }}</p>
              </div>
            </div>

            <!-- 等待模型：三点呼吸，明确「AI 在想」 -->
            <div v-if="busy" class="ga-bubble is-ai">
              <span class="ga-avatar" aria-hidden="true">
                <svg viewBox="0 0 24 24" width="14" height="14" fill="none">
                  <path d="M12 3l1.7 5 5 1.7-5 1.7L12 16.4l-1.7-5-5-1.7 5-1.7L12 3Z" fill="currentColor" />
                </svg>
              </span>
              <div class="ga-bubble-main">
                <span class="ga-bubble-role">{{ t('workbench.goalAI.assistant') }}</span>
                <span class="ga-typing"><i /><i /><i /></span>
              </div>
            </div>
          </div>

          <div v-if="questions.length" class="ga-questions">
            <p class="ga-questions-head">{{ t('workbench.goalAI.round', { current: round, total: MAX_ROUNDS }) }}</p>
            <ol>
              <li v-for="(question, index) in questions" :key="index">
                <p class="ga-question">{{ question.question }}</p>
                <p v-if="question.guess" class="ga-guess">
                  {{ t('workbench.goalAI.guess', { text: question.guess }) }}
                </p>
              </li>
            </ol>
          </div>
        </template>

        <!-- 方案阶段：可编辑预览 -->
        <template v-else>
          <p class="ga-section">{{ t('workbench.goalAI.planTitle') }}</p>

          <div class="ga-plan-card">
            <label class="ga-field">
              <span>{{ t('workbench.goalAI.goalTitle') }}</span>
              <t-input v-model="draftGoal.title" :maxlength="80" />
            </label>
            <label class="ga-field">
              <span>{{ t('workbench.goalAI.goalSummary') }}</span>
              <t-textarea v-model="draftGoal.summary" :autosize="{ minRows: 2, maxRows: 4 }" />
            </label>
            <div class="ga-field-row">
              <label class="ga-field">
                <span>{{ t('workbench.goalAI.due') }}</span>
                <t-input v-model="draftGoal.due" type="date" />
              </label>
              <label class="ga-field">
                <span>{{ t('workbench.goalAI.priority') }}</span>
                <t-select v-model="draftGoal.priority" :options="priorityOptions" clearable />
              </label>
            </div>
          </div>

          <div class="ga-tasks-head">
            <p class="ga-section">{{ t('workbench.goalAI.tasksTitle', { count: selectedCount }) }}</p>
            <p class="ga-note">{{ t('workbench.goalAI.scheduleHint') }}</p>
          </div>
          <ul class="ga-tasks">
            <li v-for="(task, index) in draftTasks" :key="index" :class="{ 'is-off': !task.selected }">
              <t-checkbox v-model="task.selected" />
              <div class="ga-task-body">
                <t-input v-model="task.title" :maxlength="80" />
                <div class="ga-task-meta">
                  <span class="ga-task-label">{{ t('workbench.goalAI.taskStart') }}</span>
                  <t-input v-model="task.start" type="date" size="small" class="ga-task-date" />
                  <span class="ga-task-arrow">→</span>
                  <span class="ga-task-label">{{ t('workbench.goalAI.due') }}</span>
                  <t-input v-model="task.due" type="date" size="small" class="ga-task-date" />
                  <t-select v-model="task.priority" :options="priorityOptions" size="small" clearable class="ga-task-priority" />
                </div>
                <p v-if="task.note" class="ga-task-note">{{ task.note }}</p>
              </div>
            </li>
          </ul>

          <p v-if="acceptance" class="ga-acceptance">
            <b>{{ t('workbench.goalAI.acceptance') }}</b>{{ acceptance }}
          </p>

          <div v-if="references.length" class="ga-refs">
            <span class="ga-refs-label">{{ t('workbench.goalAI.references') }}</span>
            <span v-for="(ref, index) in references" :key="index" class="ga-ref">{{ ref.knowledge_title }}</span>
          </div>
        </template>
      </div>

      <!-- 底部输入区：像对话输入框，动作收进输入框右下角 -->
      <div class="ga-dock">
        <p v-if="errorText" class="ga-error">
          <t-icon name="error-circle" size="13px" />
          <span>{{ errorText }}</span>
        </p>
        <p v-if="step === 'clarify' && round >= MAX_ROUNDS" class="ga-note">
          {{ t('workbench.goalAI.roundLimit') }}
        </p>
        <p v-else-if="step === 'plan' && !goalDueValid" class="ga-note">
          {{ t('workbench.goalAI.dueRequired') }}
        </p>

        <div v-if="step === 'ask'" class="ga-composer">
          <t-textarea
            v-model="goalInput"
            :maxlength="GOAL_MAX"
            :autosize="{ minRows: 3, maxRows: 6 }"
            :placeholder="t('workbench.goalAI.askPlaceholder')"
            :disabled="busy"
          />
          <div class="ga-composer-bar">
            <span class="ga-meta">{{ goalInput.length }} / {{ GOAL_MAX }}</span>
            <t-button theme="primary" :loading="busy" :disabled="!goalInput.trim()" @click="startPlan">
              <template #icon><t-icon name="star" size="14px" /></template>
              {{ t('workbench.goalAI.start') }}
            </t-button>
          </div>
        </div>

        <div v-else-if="step === 'clarify'" class="ga-composer">
          <t-textarea
            v-model="answerInput"
            :maxlength="ANSWER_MAX"
            :autosize="{ minRows: 3, maxRows: 6 }"
            :placeholder="t('workbench.goalAI.answerPlaceholder')"
            :disabled="busy"
          />
          <div class="ga-composer-bar is-clarify">
            <t-button variant="text" :disabled="busy" @click="forcePlan">
              {{ t('workbench.goalAI.forcePlan') }}
            </t-button>
            <span class="ga-meta">{{ answerInput.length }} / {{ ANSWER_MAX }}</span>
            <t-button theme="primary" :loading="busy" :disabled="!canContinue" @click="continueRound">
              {{ continueLabel }}
            </t-button>
          </div>
        </div>
      </div>
    </div>

    <!-- 底部操作区固定在弹窗底部：只有方案阶段需要确认动作 -->
    <template #footer>
      <div class="ga-footer">
        <t-button variant="outline" :disabled="busy || applying" @click="backToClarify">
          {{ t('workbench.goalAI.back') }}
        </t-button>
        <t-button
          theme="primary"
          :loading="busy || applying"
          :disabled="!canConfirm || applying"
          @click="onConfirm"
        >
          {{ t('workbench.goalAI.confirm') }}
        </t-button>
      </div>
    </template>
  </t-dialog>
</template>

<script setup lang="ts">
/**
 * AI 新建目标弹窗。
 *
 * 责任边界：只负责「对话 + 预览编辑 + 发出确认」，不建文档、不写事项表
 * （落库由所属页面统一执行，失败提示也在那里）。这与识别事项弹窗的分工一致。
 *
 * 多轮无状态：历史整段随请求带回，服务端不落会话；因此关闭弹窗即丢弃上下文，
 * 重开从零开始（避免残留半截对话让用户误以为还在原来的决策里）。
 *
 * 样式口径：固定尺寸的对话框（头部 / 三步进度 / 输入区固定，只有中段滚动），
 * 用 AI 光点、对话气泡、输入 composer 让「这是 AI 在追问」一眼可见。
 */
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { requestPlanAI, type PlanAICard, type PlanAIReference } from '@/api/workbench'
import {
  buildPlanMarkdown,
  defaultGoalDue,
  normalizeGoal,
  normalizePlanDate,
  normalizePlanPriority,
  normalizeTaskDuration,
  normalizeTasks,
  planTaskSchedule,
} from '@/workbench/ai/goal-plan'
import type { ItemCandidate } from '@/workbench/ai/item-candidates'

const props = defineProps<{
  visible: boolean
  agentId?: string
  /** 落库进行中：按钮转 loading 并禁点，避免重复提交生成多份文档 */
  applying?: boolean
}>()

const emit = defineEmits<{
  /** 用户取消 / 关闭弹窗 */
  cancel: []
  /** 用户确认：目标 + 子事项候选 + 决策记录正文 */
  confirm: [payload: {
    goal: ItemCandidate
    tasks: ItemCandidate[]
    title: string
    markdown: string
  }]
}>()

const { t } = useI18n()

const GOAL_MAX = 2000
const ANSWER_MAX = 2000
/** 与后端 WorkbenchAIPlanMaxRounds 保持一致。 */
const MAX_ROUNDS = 3

type Step = 'ask' | 'clarify' | 'plan'

const step = ref<Step>('ask')
const busy = ref(false)
const errorText = ref('')
const goalInput = ref('')
const answerInput = ref('')
const round = ref(0)
const questions = ref<Array<{ question: string; guess?: string }>>([])
const acceptance = ref('')
const references = ref<PlanAIReference[]>([])
/** 已完成的对话（不含本轮待答的问题）。 */
const thread = ref<Array<{ role: 'user' | 'assistant'; content: string }>>([])
/** 对话滚动容器：新消息 / 思考态出现时贴底，符合聊天习惯。 */
const scrollRef = ref<HTMLElement | null>(null)

interface DraftTask {
  title: string
  start: string
  due: string
  /** 模型估算的工期；目标截止日变化时据此重排起止日。 */
  durationDays: number
  priority: string
  note: string
  selected: boolean
}

const draftGoal = ref({ title: '', summary: '', due: '', priority: '' })
const draftTasks = ref<DraftTask[]>([])
/** 模型给过的 markdown：用户没改太多时优先用它存档。 */
const modelMarkdown = ref('')

const priorityOptions = [
  { label: 'P0', value: 'P0' },
  { label: 'P1', value: 'P1' },
  { label: 'P2', value: 'P2' },
]

const selectedCount = computed(() => draftTasks.value.filter((task) => task.selected).length)

/** 三步进度：当前步高亮，已走过的步降级显示。 */
const stepItems = computed(() => {
  const labels = [
    t('workbench.goalAI.stepAsk'),
    t('workbench.goalAI.stepClarify'),
    t('workbench.goalAI.stepPlan'),
  ]
  const keys: Step[] = ['ask', 'clarify', 'plan']
  const current = keys.indexOf(step.value)
  return labels.map((label, index) => ({
    key: keys[index],
    label,
    on: index === current,
    done: index < current,
  }))
})

const currentStepLabel = computed(() => stepItems.value.find((item) => item.on)?.label ?? '')

/** 顶部胶囊：追问阶段显示轮次，其余显示步骤名，一眼知道 AI 走到哪一步。 */
const stepChip = computed(() => {
  if (step.value === 'clarify' && round.value > 0) {
    return t('workbench.goalAI.round', { current: round.value, total: MAX_ROUNDS })
  }
  return currentStepLabel.value
})

/** 轮次用满后主按钮语义变成「生成方案」，与后端强制出方案一致。 */
const continueLabel = computed(() =>
  round.value >= MAX_ROUNDS ? t('workbench.goalAI.lastRound') : t('workbench.goalAI.continue'),
)

/** 方案阶段才有底部确认条；前两步的动作都在输入框里，避免两条按钮带打架。 */
const dialogClass = computed(() => `goalai-dialog${step.value === 'plan' ? ' has-footer' : ''}`)

const canContinue = computed(() => {
  if (busy.value) return false
  // 轮次用满后不再需要答复：点按钮直接出方案（服务端也会强制进入方案阶段）。
  if (round.value >= MAX_ROUNDS) return true
  return answerInput.value.trim().length > 0
})

/** 目标截止日必须有效且不早于今天：子 To-do 的起止日全靠它倒排。 */
const goalDueValid = computed(() => {
  const due = normalizePlanDate(draftGoal.value.due)
  return !!due && due >= todayISO()
})

const canConfirm = computed(
  () =>
    !busy.value &&
    !props.applying &&
    draftGoal.value.title.trim().length > 0 &&
    selectedCount.value > 0 &&
    goalDueValid.value,
)

/** 关闭即重置：多轮上下文不跨弹窗保留，避免残留状态误导用户。 */
function reset() {
  step.value = 'ask'
  busy.value = false
  errorText.value = ''
  goalInput.value = ''
  answerInput.value = ''
  round.value = 0
  questions.value = []
  thread.value = []
  acceptance.value = ''
  references.value = []
  draftGoal.value = { title: '', summary: '', due: '', priority: '' }
  draftTasks.value = []
  modelMarkdown.value = ''
}

watch(
  () => props.visible,
  (visible) => {
    if (visible) reset()
  },
)

function close() {
  if (busy.value || props.applying) return
  emit('cancel')
}

/** 新消息、切步骤、出现思考态时把对话滚到底部。 */
watch([() => thread.value.length, step, busy], () => {
  void nextTick(() => {
    const el = scrollRef.value
    if (el) el.scrollTop = el.scrollHeight
  })
})

/** 发起一轮请求：force 为真时要求模型直接出方案。 */
async function request(force: boolean) {
  if (busy.value) return
  busy.value = true
  errorText.value = ''
  try {
    const card: PlanAICard = await requestPlanAI({
      goal: goalInput.value.trim(),
      history: thread.value,
      round: round.value,
      force_plan: force,
      agent_id: props.agentId || undefined,
    })
    references.value = card.references ?? []
    if (card.phase === 'clarify' && !force) {
      round.value = card.round ?? round.value + 1
      questions.value = card.questions ?? []
      // 追问以纯文本进对话：用户要能回看模型问过什么，而不是只看本轮。
      thread.value = [
        ...thread.value,
        {
          role: 'assistant',
          content: questions.value.map((item, index) => `${index + 1}. ${item.question}`).join('\n'),
        },
      ]
      step.value = 'clarify'
      return
    }
    if (!card.goal) {
      // 强制出方案但模型仍没给目标：按失败处理，让用户重试或补答。
      errorText.value = t('workbench.goalAI.failed')
      return
    }
    applyPlan(card)
    step.value = 'plan'
  } catch (error) {
    errorText.value = errorTextOf(error)
  } finally {
    busy.value = false
  }
}

function applyPlan(card: PlanAICard) {
  const goal = normalizeGoal(card.goal)
  if (!goal) {
    errorText.value = t('workbench.goalAI.failed')
    return
  }
  const tasks = normalizeTasks(card.tasks)
  const durations = tasks.map((task) => normalizeTaskDuration(task.duration_days))
  draftGoal.value = {
    title: goal.title,
    summary: goal.summary ?? '',
    // 模型没给截止日、或给的早于今天时按总工期顺延：没有有效锚点就无法倒排子 To-do。
    due:
      !goal.due || goal.due < todayISO()
        ? defaultGoalDue(todayISO(), durations)
        : goal.due,
    priority: goal.priority ?? '',
  }
  // 直接用归一后的任务：与弹窗里展示的顺序一一对应，备注不会串行。
  draftTasks.value = tasks.map((task, index) => ({
    title: task.title,
    start: '',
    due: '',
    durationDays: durations[index],
    priority: task.priority ?? '',
    note: task.note ?? '',
    selected: true,
  }))
  rescheduleTasks()
  acceptance.value = String(card.acceptance ?? '').trim()
  modelMarkdown.value = String(card.markdown ?? '').trim()
}

/** 以目标截止日为终点倒排子 To-do 的起止日（缓冲留在计划开头）。 */
function rescheduleTasks() {
  const schedule = planTaskSchedule(
    todayISO(),
    draftGoal.value.due,
    draftTasks.value.map((task) => task.durationDays),
  )
  draftTasks.value = draftTasks.value.map((task, index) => ({
    ...task,
    start: schedule[index]?.start ?? '',
    due: schedule[index]?.due ?? '',
  }))
}

// 改目标截止日即重排：日期始终成对出现，不会留下半套起止日。
watch(
  () => draftGoal.value.due,
  () => {
    if (step.value === 'plan' && draftTasks.value.length) rescheduleTasks()
  },
)

function startPlan() {
  if (!goalInput.value.trim()) return
  step.value = 'clarify'
  thread.value = []
  round.value = 0
  questions.value = []
  void request(false)
}

function continueRound() {
  const answer = answerInput.value.trim()
  // 轮次用满：把剩余答复一并带上，交给服务端强制出方案。
  if (answer) {
    thread.value = [...thread.value, { role: 'user', content: answer }]
    answerInput.value = ''
  }
  questions.value = []
  void request(round.value >= MAX_ROUNDS)
}

function forcePlan() {
  // 带着用户已经写过的答复一起出方案：空答复也可以强制出方案。
  const answer = answerInput.value.trim()
  if (answer) {
    thread.value = [...thread.value, { role: 'user', content: answer }]
    answerInput.value = ''
  }
  questions.value = []
  void request(true)
}

/** 从方案退回答辩：保留对话与轮次，用户可继续补充再出方案。 */
function backToClarify() {
  step.value = 'clarify'
  errorText.value = ''
}

function onConfirm() {
  if (!canConfirm.value || props.applying) return
  const goalTitle = draftGoal.value.title.trim()
  const selected = draftTasks.value.filter((task) => task.selected && task.title.trim())
  if (!selected.length) {
    MessagePlugin.warning(t('workbench.goalAI.noTasks'))
    return
  }
  // 子事项指向目标事项标题：写入「所属目标」列，便于按目标筛选。
  const tasks = selected.map<ItemCandidate>((task) => ({
    title: task.title.trim(),
    start: normalizePlanDate(task.start) || undefined,
    due: normalizePlanDate(task.due) || undefined,
    priority: normalizePlanPriority(task.priority) || undefined,
    goal: goalTitle,
  }))
  const goal: ItemCandidate = {
    title: goalTitle,
    // 目标从今天起算，子 To-do 的起点不会早于它。
    start: todayISO(),
    due: normalizePlanDate(draftGoal.value.due) || undefined,
    priority: normalizePlanPriority(draftGoal.value.priority) || undefined,
  }
  const markdown = buildPlanMarkdown(
    {
      phase: 'plan',
      round: round.value,
      goal: {
        title: goal.title,
        summary: draftGoal.value.summary,
        due: goal.due,
        priority: goal.priority,
      },
      // 备注只进决策记录、不写事项表：保留在文档里，事项保持简洁。
      tasks: selected.map((task) => ({
        title: task.title.trim(),
        start: normalizePlanDate(task.start) || undefined,
        due: normalizePlanDate(task.due) || undefined,
        priority: normalizePlanPriority(task.priority) || undefined,
        note: task.note,
      })),
      acceptance: acceptance.value,
      markdown: modelMarkdown.value,
    },
    todayISO(),
  )
  emit('confirm', { goal, tasks, title: goal.title, markdown })
}

function todayISO(): string {
  const now = new Date()
  const pad = (value: number) => String(value).padStart(2, '0')
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`
}

/** 错误文案：模型没有可用配置时给可执行的指引，其余按通用失败处理。 */
function errorTextOf(error: unknown): string {
  const code = (error as { code?: number })?.code
  if (code === 2408) return t('workbench.goalAI.noModel')
  return t('workbench.goalAI.failed')
}

defineExpose({ reset })
</script>

<style lang="less">
/* 固定尺寸对话框：头部 / 进度 / 输入区固定，只有中段滚动
   高度取 760px（原 600px 太矮，追问阶段两三条气泡就要滚动），仍受视口上限约束 */
.t-dialog.goalai-dialog {
  display: flex;
  flex-direction: column;
  width: 760px;
  max-width: calc(100vw - 48px);
  height: min(760px, calc(100dvh - 64px));
  padding: 0;
  overflow: hidden;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-xl);
  background: var(--sop-paper);
  box-shadow: var(--sop-shadow-pop);

  /* TDesign 的 header 默认是横向 flex，且插槽外面还包了一层 __header-content，
     两层都要改成纵向，否则进度条会与标题挤在同一行 */
  .t-dialog__header {
    flex: none;
    display: flex;
    flex-direction: column;
    align-items: stretch;
    padding: 0;
  }

  .t-dialog__header-content {
    flex-direction: column;
    align-items: stretch;
    width: 100%;
  }

  .t-dialog__body {
    flex: 1;
    min-height: 0;
    display: flex;
    padding: 0;
    overflow: hidden;
  }

  .t-dialog__footer {
    flex: none;
    padding: var(--app-space-3) var(--app-space-6);
    border-top: 1px solid var(--sop-line);
    background: var(--sop-surface-soft);
  }
}

/* 前两步的确认动作在输入框内，底部不再占一条 */
.t-dialog.goalai-dialog:not(.has-footer) .t-dialog__footer {
  display: none;
}
</style>

<style lang="less" scoped>
/* ===== 头部：AI 身份 ===== */
.ga-head {
  position: relative;
  display: flex;
  align-items: flex-start;
  gap: var(--app-space-3);
  padding: var(--app-space-4) var(--app-space-6) var(--app-space-2);
}

.ga-orb {
  flex: none;
  display: grid;
  place-items: center;
  width: 36px;
  height: 36px;
  border-radius: var(--app-radius-lg);
  background: linear-gradient(135deg, var(--sop-moss), var(--sop-moss-bright));
  color: #fff;
  box-shadow: 0 10px 22px -12px color-mix(in srgb, var(--sop-moss) 70%, transparent);
  animation: ga-orb 3.6s ease-in-out infinite;
}

/* 光点缓慢呼吸：唯一的持续动效，提示「AI 在线」 */
@keyframes ga-orb {
  0%,
  100% {
    box-shadow: 0 10px 22px -12px color-mix(in srgb, var(--sop-moss) 60%, transparent);
  }

  50% {
    box-shadow: 0 12px 28px -10px color-mix(in srgb, var(--sop-moss) 85%, transparent);
  }
}

@media (prefers-reduced-motion: reduce) {
  .ga-orb {
    animation: none;
  }

  .ga-typing i {
    animation: none;
    opacity: 0.6;
  }
}

.ga-head-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.ga-eyebrow {
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.18em;
  color: var(--sop-moss);
}

.ga-title {
  margin: 0;
  font-family: var(--sop-serif);
  font-size: var(--app-text-2xl);
  font-weight: 600;
  line-height: 1.35;
  letter-spacing: 0.02em;
  color: var(--sop-ink);
}

.ga-chip {
  flex: none;
  margin-top: 2px;
  padding: 3px 9px;
  border: 1px solid color-mix(in srgb, var(--sop-moss) 28%, transparent);
  border-radius: var(--app-radius-pill);
  background: var(--sop-moss-tint);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.06em;
  color: var(--sop-moss);
}

.ga-close {
  flex: none;
  display: grid;
  place-items: center;
  width: 26px;
  height: 26px;
  padding: 0;
  border: 0;
  border-radius: var(--app-radius-sm);
  background: none;
  color: var(--sop-muted);
  cursor: pointer;
  transition: background var(--app-motion-fast) ease, color var(--app-motion-fast) ease;

  &:hover {
    background: var(--sop-surface-soft);
    color: var(--sop-ink);
  }

  &:disabled {
    cursor: default;
    opacity: 0.4;
  }
}

/* ===== 三步进度 ===== */
.ga-steps {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  margin: 0;
  padding: 0 var(--app-space-6) var(--app-space-2);
  border-bottom: 1px solid var(--sop-line);
  list-style: none;

  li {
    display: flex;
    align-items: center;
    gap: 6px;
    color: var(--sop-line-2);
  }

  li + li::before {
    content: '';
    width: 18px;
    height: 1px;
    margin-right: 2px;
    background: var(--sop-line);
  }

  li.is-on {
    color: var(--sop-ink);
  }

  li.is-on .ga-step-no {
    color: var(--sop-moss);
  }

  li.is-done {
    color: var(--sop-muted);
  }
}

.ga-step-no {
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.08em;
}

.ga-step-label {
  font-size: var(--app-text-xs);
  letter-spacing: 0.02em;
}

/* ===== 正文：对话画布 + 底部输入 ===== */
.ga-body {
  display: flex;
  flex-direction: column;
  width: 100%;
  min-height: 0;
}

.ga-scroll {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
  padding: var(--app-space-4) var(--app-space-6) var(--app-space-2);
  overflow-y: auto;
}

/* 第一步只有一条开场白：垂直居中，避免上半屏留一大块空白 */
.ga-scroll.is-ask {
  justify-content: center;
  padding-bottom: var(--app-space-4);
}

.ga-dock {
  flex: none;
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  padding: var(--app-space-2) var(--app-space-6) var(--app-space-4);
}

/* 对话气泡：AI 左、用户右，纸感气泡 + 发丝线 */
.ga-thread {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
}

.ga-bubble {
  display: flex;
  align-items: flex-start;
  gap: var(--app-space-2);
}

.ga-bubble.is-user {
  flex-direction: row-reverse;
}

.ga-avatar {
  flex: none;
  display: grid;
  place-items: center;
  width: 28px;
  height: 28px;
  border-radius: var(--app-radius-md);
  background: linear-gradient(135deg, var(--sop-moss), var(--sop-moss-bright));
  color: #fff;
}

.ga-avatar.is-user {
  border: 1px solid var(--sop-line);
  background: var(--sop-surface-mute);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-ink-2);
}

.ga-bubble-main {
  max-width: min(72%, 460px);
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: 9px 12px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg) var(--app-radius-lg) var(--app-radius-lg) var(--app-radius-xs);
  background: var(--sop-card);
}

.ga-bubble.is-user .ga-bubble-main {
  border-color: transparent;
  border-radius: var(--app-radius-lg) var(--app-radius-lg) var(--app-radius-xs) var(--app-radius-lg);
  background: var(--sop-moss-tint);
}

.ga-bubble-role {
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.08em;
  color: var(--sop-muted);
}

.ga-bubble-text {
  margin: 0;
  font-size: var(--app-text-sm);
  line-height: 1.7;
  color: var(--sop-ink);
  white-space: pre-wrap;
  word-break: break-word;
}

/* 思考态：三点呼吸 */
.ga-typing {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 5px 0 3px;

  i {
    width: 5px;
    height: 5px;
    border-radius: var(--app-radius-pill);
    background: var(--sop-moss);
    opacity: 0.3;
    animation: ga-typing 1.2s infinite;
  }

  i:nth-child(2) {
    animation-delay: 0.15s;
  }

  i:nth-child(3) {
    animation-delay: 0.3s;
  }
}

@keyframes ga-typing {
  0%,
  60%,
  100% {
    opacity: 0.25;
    transform: translateY(0);
  }

  30% {
    opacity: 1;
    transform: translateY(-2px);
  }
}

/* 本轮问题：浅底纸卡，问题本体比推测更重 */
.ga-questions {
  padding: var(--app-space-3);
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-surface-soft);
}

.ga-questions-head {
  margin: 0 0 var(--app-space-2);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.1em;
  color: var(--sop-muted);
}

.ga-questions ol {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  margin: 0;
  padding-left: 18px;
  font-size: var(--app-text-sm);
  color: var(--sop-ink);
}

.ga-question {
  margin: 0;
  line-height: 1.65;
}

.ga-guess {
  margin: 3px 0 0;
  font-size: var(--app-text-2xs);
  line-height: 1.6;
  color: var(--sop-muted);
}

/* ===== 输入 composer：像聊天输入框，动作在框内 ===== */
.ga-composer {
  padding: 10px 12px 8px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-card);
  box-shadow: var(--sop-shadow-panel);
  transition:
    border-color var(--app-motion-fast) ease,
    box-shadow var(--app-motion-fast) ease;

  &:focus-within {
    border-color: color-mix(in srgb, var(--sop-moss) 45%, transparent);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--sop-moss) 8%, transparent);
  }

  :deep(.t-textarea__inner) {
    padding: 0;
    border: 0;
    background: transparent;
    box-shadow: none;
    font-size: var(--app-text-sm);
    line-height: 1.7;
    color: var(--sop-ink);
    resize: none;
  }

  /* 字数统一放在下方工具条，隐藏组件自带的第二份计数 */
  :deep(.t-textarea__info_wrapper) {
    display: none;
  }
}

.ga-composer-bar {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  margin-top: 6px;
}

.ga-meta {
  margin-right: auto;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

/* 追问阶段的工具条：左侧「直接出方案」，右侧字数 + 主按钮 */
.ga-composer-bar.is-clarify .ga-meta {
  margin-right: 0;
}

.ga-composer-bar.is-clarify .t-button:first-child {
  margin-right: auto;
}

/* ===== 方案预览：纸卡 + 字段 ===== */
.ga-section {
  margin: 0;
  font-family: var(--sop-serif);
  font-size: var(--app-text-base);
  font-weight: 600;
  letter-spacing: 0.02em;
  color: var(--sop-ink);
}

.ga-plan-card {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
  padding: var(--app-space-4);
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-surface-soft);
}

.ga-field {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 5px;
  font-size: var(--app-text-2xs);
  letter-spacing: 0.04em;
  color: var(--sop-muted);
}

.ga-field-row {
  display: flex;
  gap: var(--app-space-3);
}

.ga-tasks-head {
  display: flex;
  flex-direction: column;
  gap: 2px;
  margin-top: var(--app-space-1);
}

.ga-tasks {
  display: flex;
  flex-direction: column;
  margin: 0;
  padding: 0;
  list-style: none;

  li {
    display: flex;
    align-items: flex-start;
    gap: var(--app-space-2);
    padding: var(--app-space-3) 0;
    border-top: 1px solid color-mix(in srgb, var(--sop-line) 60%, transparent);
  }

  li:first-child {
    border-top: 0;
    padding-top: 2px;
  }

  li.is-off {
    opacity: 0.5;
  }
}

.ga-task-body {
  display: flex;
  flex: 1;
  min-width: 0;
  flex-direction: column;
  gap: var(--app-space-1);
}

.ga-task-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--app-space-1);
}

.ga-task-label,
.ga-task-arrow {
  font-size: var(--app-text-2xs);
  line-height: 24px;
  color: var(--sop-muted);
}

.ga-task-date {
  width: 140px;
}

.ga-task-priority {
  width: 96px;
}

.ga-task-note {
  margin: 0;
  font-size: var(--app-text-2xs);
  line-height: 1.6;
  color: var(--sop-muted);
}

.ga-acceptance {
  margin: 0;
  font-size: var(--app-text-sm);
  line-height: 1.7;
  color: var(--sop-ink-2);

  b {
    margin-right: 4px;
    color: var(--sop-ink);
  }
}

.ga-refs {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--app-space-1);
  font-size: var(--app-text-2xs);
}

.ga-refs-label {
  color: var(--sop-muted);
}

.ga-ref {
  padding: 1px 6px;
  border-radius: var(--app-radius-xs);
  background: var(--sop-surface-mute);
  color: var(--sop-ink-2);
}

/* ===== 提示与错误 ===== */
.ga-note {
  margin: 0;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

.ga-error {
  display: flex;
  align-items: center;
  gap: 4px;
  margin: 0;
  font-size: var(--app-text-sm);
  color: var(--sop-red);
}

/* ===== 方案阶段底部确认条 ===== */
.ga-footer {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: var(--app-space-2);
}
</style>
