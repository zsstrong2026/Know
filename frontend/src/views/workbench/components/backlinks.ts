import type { WorkbenchBacklink } from '@/types/workbench'

/** 按 link_kind 分组：显式链接 / 自动提及；缺省（旧后端）归入提及。 */
export function splitBacklinks(list: WorkbenchBacklink[]): {
  links: WorkbenchBacklink[]
  mentions: WorkbenchBacklink[]
} {
  const links: WorkbenchBacklink[] = []
  const mentions: WorkbenchBacklink[] = []
  for (const item of list ?? []) {
    if (item?.link_kind === 'explicit') links.push(item)
    else mentions.push(item)
  }
  return { links, mentions }
}
