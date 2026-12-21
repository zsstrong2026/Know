/**
 * 墨匣条目拖拽到正文插入链接：拖拽载荷的编码/解析（纯函数，可单测）。
 */
export const WB_ITEM_DRAG_MIME = 'application/x-wb-item'

const LINKABLE_KINDS = new Set(['canvas', 'database', 'meeting'])

export interface WorkbenchItemDragPayload {
  id: string
  title: string
  kind: string
}

export function encodeWorkbenchItemDrag(payload: WorkbenchItemDragPayload): string {
  return JSON.stringify({ id: payload.id, title: payload.title, kind: payload.kind })
}

export interface DragTransferLike {
  getData(type: string): string
}

/** 解析拖拽载荷：MIME、JSON 结构、kind 白名单任一不合法返回 null。 */
export function parseWorkbenchItemDrag(
  dataTransfer: DragTransferLike | null | undefined,
): WorkbenchItemDragPayload | null {
  if (!dataTransfer) return null
  let raw = ''
  try {
    raw = dataTransfer.getData(WB_ITEM_DRAG_MIME) ?? ''
  } catch {
    return null
  }
  if (!raw) return null
  try {
    const parsed = JSON.parse(raw) as Partial<WorkbenchItemDragPayload>
    const id = typeof parsed.id === 'string' ? parsed.id.trim() : ''
    const title = typeof parsed.title === 'string' ? parsed.title.trim() : ''
    const kind = typeof parsed.kind === 'string' ? parsed.kind : ''
    if (!id || !LINKABLE_KINDS.has(kind)) return null
    return { id, title, kind }
  } catch {
    return null
  }
}

export function hasWorkbenchItemDrag(dataTransfer: { types?: readonly string[] } | null | undefined): boolean {
  return Boolean(dataTransfer?.types && Array.from(dataTransfer.types).includes(WB_ITEM_DRAG_MIME))
}
