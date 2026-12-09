/**
 * 归档后把文档里的安排识别为「待确认候选」。
 *
 * 与旧实现的关键差异：不再用离屏编辑器直接写事项表，而是把识别结果交给后端候选池；
 * 用户在事项模块确认后才真正落表。归档页没有事项表编辑器实例，也不应该替用户做决定。
 *
 * 约束：
 *   - 归档不能因为事项识别失败而失败：所有异常在这里吞掉，只返回统计；
 *   - 候选按来源 + 指纹幂等：同一文档重复归档只更新内容，不会堆重复条目；
 *   - 关联文档先解析成站内链接，解析不到保持纯文本。
 */
import { requestItemCandidates, saveArchiveItemCandidates } from '@/api/workbench'
import { dedupeCandidates } from '@/workbench/ai/item-candidates'
import { attachRelationLinks } from '@/workbench/doc-link'

/** 识别并暂存结果：pendingCount 用于刷新导航角标。 */
export interface ItemCandidateStageOutcome {
  inserted: number
  updated: number
  skipped: number
  pendingCount: number
  /** 失败原因（仅用于日志/调试，不对用户展示细节） */
  error?: string
}

/** 归档来源：墨匣条目 / 章节文档任务。 */
export type ItemCandidateSourceType = 'item' | 'doc'

/**
 * 识别正文里的安排并写入候选池。
 *
 * 条目来源的 `markdown` 用归档时提交的同一份正文，避免「归档了一份、识别了另一份」；
 * 章节文档不传 markdown，由服务端按最新版本渲染，保证与归档内容一致。
 */
export async function stageItemsAfterArchive(options: {
  sourceType?: ItemCandidateSourceType
  /** 条目 id 或章节文档任务 id */
  sourceId: string
  sourceTitle: string
  sourceVersion: number
  markdown?: string
  agentId?: string
}): Promise<ItemCandidateStageOutcome> {
  const empty: ItemCandidateStageOutcome = {
    inserted: 0,
    updated: 0,
    skipped: 0,
    pendingCount: 0,
  }
  const sourceType = options.sourceType ?? 'item'
  try {
    const response = await requestItemCandidates({
      item_id: options.sourceId,
      source_type: sourceType,
      markdown: options.markdown ?? '',
      agent_id: options.agentId,
      source_title: options.sourceTitle,
      limit: 20,
    })
    const { kept, skipped } = dedupeCandidates(response.items ?? [])
    if (!kept.length) return { ...empty, skipped }
    // 关联文档先解析成站内链接：命中则写成可点击引用，未命中保持纯文本。
    // 章节文档没有墨匣条目身份，无需排除自引用。
    const withLinks = await attachRelationLinks(kept, sourceType === 'item' ? options.sourceId : '')

    const result = await saveArchiveItemCandidates({
      source_type: sourceType,
      source_id: options.sourceId,
      source_version: options.sourceVersion,
      source_title: options.sourceTitle,
      items: withLinks.map((candidate) => ({
        title: candidate.title,
        due: candidate.due,
        owner: candidate.owner,
        priority: candidate.priority,
        relation: candidate.relation,
        relation_href: candidate.relationHref,
        evidence: candidate.evidence,
        confidence: candidate.confidence,
      })),
    })
    return {
      inserted: result.inserted,
      updated: result.updated,
      skipped: result.skipped + skipped,
      pendingCount: result.pending_count,
    }
  } catch (error) {
    return { ...empty, error: String(error) }
  }
}
