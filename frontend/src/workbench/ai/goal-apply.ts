/**
 * 「AI 新建目标」的落库编排：决策文档 → 归档 → 目标事项 + 子事项。
 *
 * 顺序不可换：目标事项的「关联文档」要指向这篇决策文档，文档没建出来就没有可指向的引用。
 * 归档失败不回滚：文档与事项已经可用，用户在文档页点归档徽标即可补。
 */
import { createArchive, getWorkbenchContent } from '@/api/workbench'
import { saveMarkdownAsWorkbenchDoc } from '@/workbench/insight-export'
import { workbenchDocHref } from '@/workbench/doc-link'
import { buildItemPatch, type ItemCandidate } from '@/workbench/ai/item-candidates'
import type { DatabaseToolbarController } from '@/workbench/editor/database-session'

export interface GoalApplyPayload {
  goal: ItemCandidate
  tasks: ItemCandidate[]
  title: string
  markdown: string
}

export interface GoalApplyResult {
  docId: string
  docTitle: string
  rows: number
  /** 归档没成功（文档与事项仍然已创建） */
  archiveFailed: boolean
}

/** 决策文档标题前缀：让它在文档列表里一眼可辨，且不与普通笔记混淆。 */
export const GOAL_DOC_PREFIX = '决策 · '

/**
 * 执行落库。
 *
 * `controller` 必须是当前事项页已绑定的控制器：写入走与识别事项相同的
 * `applyAiPatch`，因此冲突检测、只读保护与撤销能力完全一致。
 */
export async function applyGoalPlan(
  controller: DatabaseToolbarController,
  payload: GoalApplyPayload,
): Promise<GoalApplyResult> {
  // 先确认表可写：文档一旦建出来就会留在用户列表里，不该因为表不可写而变成孤儿。
  if (!controller.itemWriteSchema()) {
    throw new Error('workbench things table is not writable')
  }

  // 1. 决策文档：先落文档，后面的关联引用才有目标。
  const doc = await saveMarkdownAsWorkbenchDoc({
    title: `${GOAL_DOC_PREFIX}${payload.title}`,
    markdown: payload.markdown,
  })

  // 2. 归档进工作知识库；失败只记结果，不阻断后续写入。
  let archiveFailed = false
  try {
    const content = await getWorkbenchContent(doc.itemId)
    await createArchive({
      source_type: 'item',
      source_id: doc.itemId,
      base_version: content.snapshot_version,
      markdown: payload.markdown,
    })
  } catch {
    archiveFailed = true
  }

  // 3. 目标事项带「关联文档」，子事项带「所属目标」，来源统一标 AI 生成。
  // 来源文档列填这篇决策文档，让每一行都能追回上下文。
  const schema = controller.itemWriteSchema(doc.title)
  if (!schema) throw new Error('workbench things table is not writable')
  schema.sourceLabel = controller.sourceLabel('ai')

  const goalCandidate: ItemCandidate = {
    ...payload.goal,
    relation: doc.title,
    relationHref: workbenchDocHref(doc.itemId),
  }
  const patch = buildItemPatch([goalCandidate, ...payload.tasks], schema)
  const outcome = controller.applyAiPatch(patch, false)
  if (!outcome) throw new Error('workbench things table rejected the write')

  return { docId: doc.itemId, docTitle: doc.title, rows: outcome.rows, archiveFailed }
}
