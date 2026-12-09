/**
 * 系统标签（工作 / 生活）。
 *
 * 墨匣要求这两个标签固定存在且不可删除：标签弹窗始终展示它们，
 * Journals 标题右侧也固定渲染两个开关。标签本身仍是用户个人标签，
 * 首次使用时若不存在则自动补建一次，保证勾选后能被检索与筛选。
 */
import { createWorkbenchTag, listWorkbenchTags } from '@/api/workbench'
import type { WorkbenchTag } from '@/types/workbench'

export interface SystemTagDef {
  name: string
  color: string
}

/** 固定系统标签定义；名称即唯一标识，数组顺序即展示顺序。 */
export const SYSTEM_TAGS: SystemTagDef[] = [
  { name: '工作', color: 'gray' },
  { name: '生活', color: 'gray' },
]

const SYSTEM_TAG_NAMES = new Set(SYSTEM_TAGS.map((item) => item.name))

/** 是否系统标签（按名称判断，用户自建的同名标签同样视为系统标签）。 */
export function isSystemTag(tag: Pick<WorkbenchTag, 'name'>): boolean {
  return SYSTEM_TAG_NAMES.has(tag.name)
}

/** 系统标签置顶，其余按名称排序；用于标签弹窗与筛选下拉的稳定顺序。 */
export function sortTagsWithSystemFirst(tags: WorkbenchTag[]): WorkbenchTag[] {
  const rank = (tag: WorkbenchTag) => {
    const index = SYSTEM_TAGS.findIndex((item) => item.name === tag.name)
    return index === -1 ? SYSTEM_TAGS.length : index
  }
  return [...tags].sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name))
}

/**
 * 读取用户标签并保证两个系统标签存在。
 * 补建失败（例如并发下已被创建）时回源一次列表，不向上抛错。
 */
export async function ensureSystemTags(): Promise<WorkbenchTag[]> {
  const all = await listWorkbenchTags()
  const missing = SYSTEM_TAGS.filter((def) => !all.some((tag) => tag.name === def.name))
  if (missing.length === 0) return sortTagsWithSystemFirst(all)

  const created: WorkbenchTag[] = []
  for (const def of missing) {
    try {
      created.push(await createWorkbenchTag({ name: def.name, color: def.color }))
    } catch {
      // 已存在或并发创建失败时忽略，最后统一回源权威列表
    }
  }
  const latest =
    created.length === missing.length ? [...all, ...created] : await listWorkbenchTags()
  return sortTagsWithSystemFirst(latest)
}
