/**
 * 「AI 新建目标」的纯逻辑：方案卡 → 事项候选。
 *
 * 不依赖 Vue / BlockSuite / axios，`tsx --test` 可直接加载。
 * 三件事：
 *   1. 归一方案卡（清空白、裁空标题、日期与优先级合法性）；
 *   2. 生成目标事项与子事项两批 `ItemCandidate`，子事项带 `goal` 指向目标；
 *   3. 拼决策记录 Markdown 的兜底（模型没给 markdown 时按卡片字段生成）。
 */
import type { PlanAICard, PlanAIGoal, PlanAITask } from '@/api/workbench'

/** 目标事项标题上限；与后端 WorkbenchAIPlanGoal 的截断口径一致。 */
export const PLAN_GOAL_TITLE_MAX = 80

/** 单次可落库的子事项上限；超出丢弃，避免误把长列表一次写进表。 */
export const PLAN_TASK_LIMIT = 12

/** 只接受 YYYY-MM-DD；其它写法一律视为空（不写日期列）。 */
export function normalizePlanDate(value: string | undefined): string {
  const text = String(value ?? '').trim()
  if (text.length !== 10 || text[4] !== '-' || text[7] !== '-') return ''
  for (let i = 0; i < text.length; i += 1) {
    if (i === 4 || i === 7) continue
    const code = text.charCodeAt(i)
    if (code < 48 || code > 57) return ''
  }
  // 逐段范围校验：模型偶尔给出 2026-13-45 这类格式正确但非法的时间。
  const year = Number(text.slice(0, 4))
  const month = Number(text.slice(5, 7))
  const day = Number(text.slice(8, 10))
  if (year < 1970 || year > 2200) return ''
  if (month < 1 || month > 12) return ''
  if (day < 1 || day > 31) return ''
  return text
}

/** 只保留 P0 / P1 / P2；其它写法返回空，交给列默认值。 */
export function normalizePlanPriority(value: string | undefined): string {
  const text = String(value ?? '').trim().toUpperCase()
  return text === 'P0' || text === 'P1' || text === 'P2' ? text : ''
}

/** 归一化目标字段：标题缺失时返回 null（没有标题的方案不可落库）。 */
export function normalizeGoal(goal: PlanAIGoal | undefined): PlanAIGoal | null {
  if (!goal) return null
  const title = String(goal.title ?? '').trim().slice(0, PLAN_GOAL_TITLE_MAX)
  if (!title) return null
  return {
    title,
    summary: String(goal.summary ?? '').trim(),
    due: normalizePlanDate(goal.due),
    priority: normalizePlanPriority(goal.priority),
  }
}

/** 归一化子事项：丢空标题、去重、截断到上限。 */
export function normalizeTasks(tasks: PlanAITask[] | undefined): PlanAITask[] {
  const seen = new Set<string>()
  const kept: PlanAITask[] = []
  for (const task of tasks ?? []) {
    const title = String(task?.title ?? '').trim().slice(0, PLAN_GOAL_TITLE_MAX)
    if (!title) continue
    const key = `${title}|${normalizePlanDate(task.due)}`
    if (seen.has(key)) continue
    seen.add(key)
    kept.push({
      title,
      start: normalizePlanDate(task.start),
      due: normalizePlanDate(task.due),
      duration_days: normalizeTaskDuration(task.duration_days),
      priority: normalizePlanPriority(task.priority),
      note: String(task.note ?? '').trim(),
    })
    if (kept.length >= PLAN_TASK_LIMIT) break
  }
  return kept
}

/** 模型没给工期时的默认天数。 */
export const PLAN_TASK_DEFAULT_DAYS = 3

/** 单条工期上限：挡住「三个月」这类排不进每日粒度计划的估算。 */
export const PLAN_TASK_MAX_DAYS = 90

const DAY_MS = 24 * 60 * 60 * 1000

/** 归一工期：取整并夹在 1..上限，非法值回落到默认工期。 */
export function normalizeTaskDuration(value: number | undefined): number {
  const days = Math.round(Number(value))
  if (!Number.isFinite(days) || days < 1) return PLAN_TASK_DEFAULT_DAYS
  return Math.min(days, PLAN_TASK_MAX_DAYS)
}

export interface PlanTaskSchedule {
  start: string
  due: string
}

/** YYYY-MM-DD → UTC 时间戳（按日粒度计算，避开本地时区与夏令时）。 */
function dateStamp(value: string): number {
  const text = normalizePlanDate(value)
  if (!text) return Number.NaN
  return Date.UTC(Number(text.slice(0, 4)), Number(text.slice(5, 7)) - 1, Number(text.slice(8, 10)))
}

function stampDate(stamp: number): string {
  const date = new Date(stamp)
  const month = String(date.getUTCMonth() + 1).padStart(2, '0')
  const day = String(date.getUTCDate()).padStart(2, '0')
  return `${date.getUTCFullYear()}-${month}-${day}`
}

/** 给每条子事项分配实际占用天数：总工期放得下就用原工期，放不下按权重压缩且每条至少 1 天。 */
function allocateDays(span: number, durations: number[]): number[] {
  const weights = durations.map((value) => Math.min(normalizeTaskDuration(value), span))
  const total = weights.reduce((sum, days) => sum + days, 0)
  if (total <= span) return weights
  const raw = weights.map((days) => (days * span) / total)
  const days = raw.map((value) => Math.max(1, Math.floor(value)))
  let left = span - days.reduce((sum, value) => sum + value, 0)
  // 余数优先补给小数部分更大的那几天，保证末条仍能贴齐截止日。
  const order = raw
    .map((value, index) => ({ index, fraction: value - Math.floor(value) }))
    .sort((a, b) => b.fraction - a.fraction || a.index - b.index)
  for (let i = 0; left > 0 && i < order.length; i += 1, left -= 1) days[order[i].index] += 1
  return days
}

/**
 * 按目标截止日倒排子事项的起止日。
 *
 * 末条贴齐目标截止日，前面按工期依次前推，多出来的缓冲留在计划开头；
 * 工期总和超过可用天数时按权重压缩（每条至少 1 天），保证不会晚于目标截止日。
 * 目标截止日缺失或不早于今天时返回空日期，交给界面提示。
 */
export function planTaskSchedule(
  today: string,
  goalDue: string,
  durations: number[],
): PlanTaskSchedule[] {
  const todayStamp = dateStamp(today)
  const dueStamp = dateStamp(goalDue)
  if (Number.isNaN(todayStamp) || Number.isNaN(dueStamp) || durations.length === 0) {
    return durations.map(() => ({ start: '', due: '' }))
  }
  const span = Math.floor((dueStamp - todayStamp) / DAY_MS) + 1
  if (span < 1) return durations.map(() => ({ start: '', due: '' }))

  const days = allocateDays(span, durations)
  const schedule: PlanTaskSchedule[] = []
  let cursor = dueStamp
  for (let i = days.length - 1; i >= 0; i -= 1) {
    const startStamp = Math.max(todayStamp, cursor - (days[i] - 1) * DAY_MS)
    schedule[i] = { start: stampDate(startStamp), due: stampDate(Math.max(startStamp, cursor)) }
    cursor = startStamp - DAY_MS
  }
  return schedule
}

/** 今天 + 总工期 - 1：模型没给目标截止日时的兜底值。 */
export function defaultGoalDue(today: string, durations: number[]): string {
  const todayStamp = dateStamp(today)
  if (Number.isNaN(todayStamp)) return ''
  const total = durations.reduce((sum, days) => sum + normalizeTaskDuration(days), 0)
  return stampDate(todayStamp + Math.max(0, total - 1) * DAY_MS)
}

/** 决策记录 Markdown 兜底：模型漏给 markdown 时按卡片字段拼一份可读文档。 */
export function buildPlanMarkdown(card: PlanAICard, today: string): string {
  const markdown = String(card.markdown ?? '').trim()
  if (markdown) return markdown
  const goal = normalizeGoal(card.goal)
  if (!goal) return ''
  const tasks = normalizeTasks(card.tasks)
  const lines: string[] = [
    `# ${goal.title}`,
    '',
    '## 目标',
    '',
    goal.summary || goal.title,
    '',
  ]
  if (goal.due) lines.push(`- 目标期限：${goal.due}`)
  if (goal.priority) lines.push(`- 优先级：${goal.priority}`)
  lines.push(`- 记录日期：${today}`, '', '## 执行计划', '')
  tasks.forEach((task, index) => {
    const range = task.start && task.due ? `${task.start} → ${task.due}` : task.due ? `截止 ${task.due}` : ''
    const meta = [range, task.priority].filter(Boolean).join(' · ')
    lines.push(`${index + 1}. ${task.title}${meta ? `（${meta}）` : ''}`)
    if (task.note) lines.push(`   - ${task.note}`)
  })
  if (card.acceptance) {
    lines.push('', '## 验收标准', '', String(card.acceptance).trim())
  }
  return lines.join('\n')
}
