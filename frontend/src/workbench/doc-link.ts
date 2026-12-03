/**
 * 事项「关联文档」的链接解析层。
 *
 * 关联文档单元格保存的是条目名快照（富文本）：
 *   - 写入时能精确匹配到现有文档的，给文本打上 `link` 属性，点击直接按条目 id 打开；
 *   - 历史数据 / 手动录入只有纯文本，点击时按标题精确匹配一次，命中后跳转。
 *
 * 只认「完全相等」的标题：关联文档是给人看的快照，模糊匹配容易把
 * 「季度计划」错配到「季度计划（草稿）」，宁可不可点，也不给出错误引用。
 */
import { listWorkbenchItems } from '@/api/workbench'
import type { ItemCandidate } from '@/workbench/ai/item-candidates'

/** 工作台文档详情页路径；带上 BASE_URL，`<a href>` 才能与路由 base 保持一致。 */
export function workbenchDocHref(itemId: string): string {
  const base = import.meta.env.BASE_URL.replace(/\/$/, '')
  return `${base}/platform/workbench/items/${encodeURIComponent(itemId)}`
}

/** 从站内文档链接里取出条目 id；不是工作台文档链接时返回空串。 */
export function workbenchDocIdFromHref(href: string): string {
  const path = href.split(/[?#]/)[0] ?? ''
  const match = /\/workbench\/items\/([^/]+)\/?$/.exec(path)
  return match ? decodeURIComponent(match[1]) : ''
}

/** 标题 → 条目 id 的会话内缓存：同一批候选经常重复指向同一篇文档。 */
const docIdCache = new Map<string, string>()

/**
 * 按标题精确匹配一篇工作台文档，返回条目 id。
 *
 * 匹配失败返回 undefined：调用方保持纯文本，不臆造引用。
 * 网络异常同样按未命中处理，不能因为跳转解析失败影响事项写入。
 */
export async function resolveWorkbenchDocId(
  title: string,
  options: { excludeId?: string } = {},
): Promise<string | undefined> {
  const text = title.trim()
  if (!text) return undefined
  const key = text.toLowerCase()
  const cached = docIdCache.get(key)
  if (cached && cached !== options.excludeId) return cached
  try {
    const page = await listWorkbenchItems({ q: text, exclude_kind: 'database,meeting', limit: 20 })
    const hit = (page.items ?? []).find(
      (item) => item.id !== options.excludeId && item.title.trim().toLowerCase() === key,
    )
    if (!hit) return undefined
    docIdCache.set(key, hit.id)
    return hit.id
  } catch {
    return undefined
  }
}

/**
 * 给一批事项候选补上「关联文档」链接。
 *
 * 解析失败只影响可点击性，不影响候选本身：原样返回纯文本。
 */
export async function attachRelationLinks(
  candidates: ItemCandidate[],
  excludeId: string,
): Promise<ItemCandidate[]> {
  const titles = Array.from(
    new Set(candidates.map((candidate) => candidate.relation?.trim() ?? '').filter(Boolean)),
  )
  if (!titles.length) return candidates
  const hrefs = new Map<string, string>()
  await Promise.all(
    titles.map(async (title) => {
      const id = await resolveWorkbenchDocId(title, { excludeId })
      if (id) hrefs.set(title, workbenchDocHref(id))
    }),
  )
  return candidates.map((candidate) => {
    const title = candidate.relation?.trim() ?? ''
    const href = hrefs.get(title)
    return href ? { ...candidate, relationHref: href } : candidate
  })
}
