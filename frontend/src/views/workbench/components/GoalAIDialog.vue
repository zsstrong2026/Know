<template>
  <!-- AI 新建目标：困境 → 多轮追问 → 目标 + 子事项 + 决策记录，确认后一次性落库 -->
  <t-dialog
    :visible="visible"
    :header="t('workbench.goalAI.title')"
    width="780px"
    placement="center"
    attach="body"
    :close-btn="!busy"
    @close="close"
  >
    <div class="goalai">
      <!-- 第一步：困境输入 -->
      <template v-if="step === 'ask'">
        <p class="goalai-hint">{{ t('workbench.goalAI.askHint') }}</p>
        <t-textarea
          v-model="goalInput"
          :maxlength="GOAL_MAX"
          :autosize="{ minRows: 4, maxRows: 8 }"
          :placeholder="t('workbench.goalAI.askPlaceholder')"
          :disabled="busy"
        />
      </template>

      <!-- 追问阶段：对话记录 + 本轮问题 + 答复输入 -->
      <template v-else-if="step === 'clarify'">
        <div class="goalai-thread">
          <div v-for="(message, index) in thread" :key="index" class="goalai-message" :class="`is-${message.role}`">
            <span class="goalai-role">{{ message.role === 'user' ? t('workbench.goalAI.you') : t('workbench.goalAI.assistant') }}</span>
            <p class="goalai-text">{{ message.content }}</p>
          </div>
        </div>

        <div v-if="questions.length" class="goalai-questions">
          <p class="goalai-section-title">
            {{ t('workbench.goalAI.round', { current: round, total: MAX_ROUNDS }) }}
          </p>
          <ol>
            <li v-for="(question, index) in questions" :key="index">
              <p class="goalai-question">{{ question.question }}</p>
              <p v-if="question.guess" class="goalai-guess">
                {{ t('workbench.goalAI.guess', { text: question.guess }) }}
              </p>
            </li>
          </ol>
        </div>

        <t-textarea
          v-model="answerInput"
          :maxlength="ANSWER_MAX"
          :autosize="{ minRows: 3, maxRows: 6 }"
          :placeholder="t('workbench.goalAI.answerPlaceholder')"
          :disabled="busy"
        />
      </template>

      <!-- 方案阶段：可编辑预览 -->
      <template v-else>
        <p class="goalai-section-title">{{ t('workbench.goalAI.planTitle') }}</p>

        <div class="goalai-preview">
          <label class="goalai-field">
            <span>{{ t('workbench.goalAI.goalTitle') }}</span>
            <t-input v-model="draftGoal.title" :maxlength="80" />
          </label>
          <label class="goalai-field">
            <span>{{ t('workbench.goalAI.goalSummary') }}</span>
            <t-textarea v-model="draftGoal.summary" :autosize="{ minRows: 2, maxRows: 4 }" />
          </label>
          <div class="goalai-row">
            <label class="goalai-field">
              <span>{{ t('workbench.goalAI.due') }}</span>
              <t-input v-model="draftGoal.due" type="date" />
            </label>
            <label class="goalai-field">
              <span>{{ t('workbench.goalAI.priority') }}</span>
              <t-select v-model="draftGoal.priority" :options="priorityOptions" clearable />
            </label>
          </div>
        </div>

        <div class="goalai-tasks-head">
          <p class="goalai-section-title">
            {{ t('workbench.goalAI.tasksTitle', { count: selectedCount }) }}
          </p>
          <p class="goalai-note">{{ t('workbench.goalAI.scheduleHint') }}</p>
        </div>
        <ul class="goalai-tasks">
          <li v-for="(task, index) in draftTasks" :key="index" :class="{ 'is-off': !task.selected }">
            <t-checkbox v-model="task.selected" />
            <div class="goalai-task-body">
              <t-input v-model="task.title" :maxlength="80" />
              <div class="goalai-task-meta">
                <span class="goalai-task-label">{{ t('workbench.goalAI.taskStart') }}</span>
                <t-input v-model="task.start" type="date" size="small" class="goalai-task-date" />
                <span class="goalai-task-arrow">→</span>
                <span class="goalai-task-label">{{ t('workbench.goalAI.due') }}</span>
                <t-input v-model="task.due" type="date" size="small" class="goalai-task-date" />
                <t-select v-model="task.priority" :options="priorityOptions" size="small" clearable class="goalai-task-priority" />
              </div>
              <p v-if="task.note" class="goalai-task-note">{{ task.note }}</p>
            </div>
          </li>
        </ul>

        <p v-if="acceptance" class="goalai-acceptance">
          <b>{{ t('workbench.goalAI.acceptance') }}</b>{{ acceptance }}
        </p>

        <div v-if="references.length" class="goalai-refs">
          <span class="goalai-refs-label">{{ t('workbench.goalAI.references') }}</span>
          <span v-for="(ref, index) in references" :key="index" class="goalai-ref">{{ ref.knowledge_title }}</span>
        </div>
      </template>
    </div>

    <!-- 底部操作区固定在弹窗底部：只有正文滚动，按钮与错误提示始终可见 -->
    <template #footer>
      <div class="goalai-footer">
        <div v-if="errorText" class="goalai-error">
          <t-icon name="error-circle" size="13px" />
          <span>{{ errorText }}</span>
        </div>
        <p v-if="step === 'clarify' && round >= MAX_ROUNDS" class="goalai-note">
          {{ t('workbench.goalAI.roundLimit') }}
        </p>
        <p v-else-if="step === 'plan' && !goalDueValid" class="goalai-note">
          {{ t('workbench.goalAI.dueRequired') }}
        </p>
        <div class="goalai-actions">
          <template v-if="step === 'ask'">
            <span class="goalai-meta">{{ goalInput.length }} / {{ GOAL_MAX }}</span>
            <t-button theme="primary" :loading="busy" :disabled="!goalInput.trim()" @click="startPlan">
              {{ t('workbench.goalAI.start') }}
            </t-button>
          </template>
          <template v-else-if="step === 'clarify'">
            <t-button variant="outline" :disabled="busy" @click="forcePlan">
              {{ t('workbench.goalAI.forcePlan') }}
            </t-button>
            <t-button theme="primary" :loading="busy" :disabled="!canContinue" @click="continueRound">
              {{ round >= MAX_ROUNDS ? t('workbench.goalAI.lastRound') : t('workbench.goalAI.continue') }}
            </t-button>
          </template>
          <template v-else>
            <t-button variant="outline" :disabled="busy" @click="backToClarify">
              {{ t('workbench.goalAI.back') }}
            </t-button>
            <t-button theme="primary" :loading="busy" :disabled="!canConfirm" @click="onConfirm">
              {{ t('workbench.goalAI.confirm') }}
            </t-button>
          </template>
        </div>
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
 */
import { computed, ref, watch } from 'vue'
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
  if (busy.value) return
  emit('cancel')
}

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
  if (!canConfirm.value) return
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

<style lang="less" scoped>
.goalai {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
  /* 正文独立滚动：弹窗整体居中，头部与底部操作区固定不动 */
  max-height: min(56vh, 520px);
  padding-right: 4px;
  overflow-y: auto;
}

.goalai-footer {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  width: 100%;
}

.goalai-tasks-head {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.goalai-hint {
  margin: 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.goalai-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: var(--app-space-2);
}

.goalai-meta {
  margin-right: auto;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-2xs);
}

.goalai-thread {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  max-height: 220px;
  padding: var(--app-space-2);
  border-radius: var(--app-radius-s);
  background: var(--td-bg-color-secondarycontainer);
  overflow-y: auto;
}

.goalai-message {
  display: flex;
  gap: var(--app-space-2);
  font-size: var(--app-text-sm);
}

.goalai-role {
  flex: none;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-2xs);
  line-height: 1.8;
}

.goalai-text {
  margin: 0;
  white-space: pre-wrap;
  word-break: break-word;
}

.goalai-section-title {
  margin: 0;
  font-size: var(--app-text-sm);
  font-weight: 600;
}

.goalai-questions ol {
  margin: var(--app-space-1) 0 0;
  padding-left: 18px;
  font-size: var(--app-text-sm);
}

.goalai-question {
  margin: 0 0 2px;
}

.goalai-guess {
  margin: 0 0 var(--app-space-2);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-2xs);
}

.goalai-note {
  margin: 0;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-2xs);
}

.goalai-preview {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
}

.goalai-row {
  display: flex;
  gap: var(--app-space-2);
}

.goalai-field {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 4px;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);
}

.goalai-tasks {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  margin: 0;
  padding: 0;
  list-style: none;
}

.goalai-tasks li {
  display: flex;
  align-items: flex-start;
  gap: var(--app-space-2);
}

.goalai-tasks li.is-off {
  opacity: 0.5;
}

.goalai-task-body {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 4px;
}

.goalai-task-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--app-space-1);
}

.goalai-task-label,
.goalai-task-arrow {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-2xs);
  line-height: 24px;
}

.goalai-task-date {
  width: 140px;
}

.goalai-task-priority {
  width: 96px;
}

.goalai-task-note {
  margin: 0;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-2xs);
}

.goalai-acceptance {
  margin: 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.goalai-refs {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--app-space-1);
  font-size: var(--app-text-2xs);
}

.goalai-refs-label {
  color: var(--td-text-color-placeholder);
}

.goalai-ref {
  padding: 1px 6px;
  border-radius: var(--app-radius-xs);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
}

.goalai-error {
  display: flex;
  align-items: center;
  gap: 4px;
  color: var(--td-error-color);
  font-size: var(--app-text-sm);
}
</style>
