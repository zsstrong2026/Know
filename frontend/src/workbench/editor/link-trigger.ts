/**
 * [[ 触发识别与 reference 节点插入（纯逻辑，可单测）。
 */
export interface LinkTriggerMatch {
  /** [[ 之后已输入的查询文本（不含 [[） */
  query: string
  /** 从 [[ 起始到光标的总长度（用于插入成功后删除触发文本） */
  triggerLength: number
}

/** 识别行内最近一个未闭合的 [[；不跨块（换行）、已闭合或超长返回 null。 */
export function matchLinkTrigger(beforeCursor: string): LinkTriggerMatch | null {
  if (!beforeCursor) return null
  const line = beforeCursor.slice(beforeCursor.lastIndexOf('\n') + 1)
  const idx = line.lastIndexOf('[[')
  if (idx < 0) return null
  const rest = line.slice(idx + 2)
  if (rest.includes(']]')) return null
  if (rest.length > 120) return null
  return { query: rest, triggerLength: 2 + rest.length }
}

/** 把 [[ 后的查询拆成「条目查询」与可选的「# 标题查询」。 */
export function splitLinkQuery(query: string): {
  itemQuery: string
  headingQuery: string | null
} {
  const idx = query.indexOf('#')
  if (idx < 0) return { itemQuery: query, headingQuery: null }
  return { itemQuery: query.slice(0, idx), headingQuery: query.slice(idx + 1) }
}

export interface LinkInsertTarget {
  itemId: string
  title: string
  anchor?: { id: string; label: string }
}

/** reference 行内节点的 attributes 形状（与 inline-spec / links-format 对齐）。 */
export function buildReferenceAttributes(target: LinkInsertTarget): {
  reference: Record<string, unknown>
} {
  const reference: Record<string, unknown> = {
    type: 'LinkedPage',
    pageId: target.itemId,
    title: target.title,
    wbAnchorType: target.anchor ? 'heading' : 'item',
  }
  if (target.anchor) {
    reference.wbAnchorId = target.anchor.id
    reference.wbAnchorLabel = target.anchor.label
  }
  return { reference }
}

/** 上游 reference 节点的固定占位字符（REFERENCE_NODE 常量值）。 */
export const REFERENCE_NODE_CHAR = ' '

interface InlineEditorLike {
  deleteText?: (range: { index: number; length: number }) => void
  insertText?: (range: { index: number; length: number }, text: string, attributes?: any) => void
  setInlineRange?: (range: { index: number; length: number }) => void
}

/**
 * 在指定 inline 位置插入 reference 节点。
 * removeBeforeLength > 0 时先删掉已输入的 `[[query` 触发文本，实现「选中即替换」。
 */
export function insertReferenceAt(
  inlineEditor: InlineEditorLike | null | undefined,
  index: number,
  target: LinkInsertTarget,
  removeBeforeLength = 0,
): boolean {
  if (!inlineEditor || typeof index !== 'number' || index < 0) return false
  if (typeof inlineEditor.insertText !== 'function') return false
  let caret = index
  if (removeBeforeLength > 0 && caret >= removeBeforeLength) {
    inlineEditor.deleteText?.({ index: caret - removeBeforeLength, length: removeBeforeLength })
    caret -= removeBeforeLength
  }
  inlineEditor.insertText(
    { index: caret, length: 0 },
    REFERENCE_NODE_CHAR,
    buildReferenceAttributes(target),
  )
  inlineEditor.setInlineRange?.({ index: caret + REFERENCE_NODE_CHAR.length, length: 0 })
  return true
}
