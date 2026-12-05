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
      due: normalizePlanDate(task.due),
      priority: normalizePlanPriority(task.priority),
      note: String(task.note ?? '').trim(),
    })
    if (kept.length >= PLAN_TASK_LIMIT) break
  }
  return kept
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
    const meta = [task.due ? `截止 ${task.due}` : '', task.priority].filter(Boolean).join(' · ')
    lines.push(`${index + 1}. ${task.title}${meta ? `（${meta}）` : ''}`)
    if (task.note) lines.push(`   - ${task.note}`)
  })
  if (card.acceptance) {
    lines.push('', '## 验收标准', '', String(card.acceptance).trim())
  }
  return lines.join('\n')
}
