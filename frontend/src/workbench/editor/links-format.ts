/**
 * 墨匣显式双链的纯逻辑层（可在 node 单测直接运行，不依赖 Vue / DOM / 请求层）。
 *
 * 负责：
 *   - reference 行内节点的属性读取与 Markdown 投影（[[标题]] / [[标题#小节]]）；
 *   - 从编辑器 store 提取显式链接与标题索引（随保存上报服务端）；
 *   - 把 resolve 接口结果映射成节点展示文案（含失效/锚点降级）。
 */
import type {
  ResolvedWorkbenchAnchor,
  ResolvedWorkbenchLinkItem,
  ResolveWorkbenchLinksResult,
  WorkbenchExplicitLink,
  WorkbenchHeadingRef,
} from '@/types/workbench'

/** reference 节点 attributes.reference 的业务字段子集（上游 ReferenceInfo + 墨匣扩展）。 */
export interface WorkbenchReferenceInfo {
  type?: string
  pageId?: string
  title?: string
  wbAnchorType?: 'item' | 'heading'
  wbAnchorId?: string
  wbAnchorLabel?: string
}

interface DeltaLike {
  insert?: unknown
  attributes?: { reference?: WorkbenchReferenceInfo } | undefined
}

interface InlineBlockLike {
  id?: string
  flavour?: string
  props?: Record<string, any>
  text?: { toDelta?: () => DeltaLike[]; toString?: () => string }
  children?: InlineBlockLike[]
}

export const LINK_CONTEXT_MAX_RUNES = 120
export const EXPLICIT_LINKS_MAX = 200
export const HEADING_INDEX_MAX = 500
export const HEADING_TITLE_MAX_RUNES = 200
export const RESOLVE_IDS_MAX = 100
export const RESOLVE_INCLUDE_HEADINGS_MAX = 10

/** 按 Unicode 码点截断，避免把中文/emoji 截成半个字符。 */
export function runeSlice(text: string, max: number): string {
  const chars = Array.from(text)
  if (chars.length <= max) return text
  return chars.slice(0, max).join('')
}

/** 仅普通文档（kind=canvas 且 page 形态）允许作为链接来源。 */
export function isLinkSource(kind: string, mode: string): boolean {
  return kind === 'canvas' && mode === 'page'
}

function deltasOf(block: InlineBlockLike): DeltaLike[] {
  const text = block?.text
  if (text && typeof text.toDelta === 'function') {
    try {
      const list = text.toDelta()
      return Array.isArray(list) ? list : []
    } catch {
      return []
    }
  }
  const plain = typeof text?.toString === 'function' ? text.toString() : ''
  return plain ? [{ insert: plain }] : []
}

function referenceTitle(reference: WorkbenchReferenceInfo): string {
  const title = (reference.title ?? '').trim()
  return title || '未命名'
}

/** 未解析/解析失败时的兜底显示文案（用创建时写入的快照标签）。 */
export function fallbackReferenceLabel(reference: WorkbenchReferenceInfo | undefined): string {
  if (!reference) return '未命名'
  const title = referenceTitle(reference)
  if (reference.wbAnchorType === 'heading' && reference.wbAnchorLabel) {
    return `${title} › ${reference.wbAnchorLabel}`
  }
  return title
}

/** Markdown 投影用：整篇 [[标题]]；标题锚点 [[标题#小节标签]]。 */
export function referenceLabelForMarkdown(reference: WorkbenchReferenceInfo): string {
  const title = referenceTitle(reference)
  if (reference.wbAnchorType === 'heading') {
    const anchor = (reference.wbAnchorLabel ?? '').trim()
    if (anchor) return `${title}#${anchor}`
  }
  return title
}

/** 读取块的行内文本：reference 节点按 markdown/plain 两种口径展开。 */
export function inlineText(
  block: InlineBlockLike | null | undefined,
  mode: 'markdown' | 'plain' = 'plain',
): string {
  if (!block) return ''
  const parts: string[] = []
  for (const delta of deltasOf(block)) {
    const reference = delta.attributes?.reference
    if (reference && reference.pageId) {
      const label = referenceTitle(reference)
      parts.push(mode === 'markdown' ? `[[${referenceLabelForMarkdown(reference)}]]` : label)
      continue
    }
    if (typeof delta.insert === 'string') parts.push(delta.insert)
  }
  return parts.join('')
}

/** 遍历正文块（跳过数据库子树，提取不出意外内容）。 */
function* walkTextBlocks(blocks: InlineBlockLike[] | undefined): Generator<InlineBlockLike> {
  for (const block of blocks ?? []) {
    if (!block) continue
    if (block.flavour === 'affine:database') continue
    yield block
    if (block.children?.length) yield* walkTextBlocks(block.children)
  }
}

function pageTextBlocks(store: any): InlineBlockLike[] {
  const root = store?.root as InlineBlockLike | undefined
  if (!root) return []
  const out: InlineBlockLike[] = []
  for (const child of root.children ?? []) {
    if (child.flavour === 'affine:note') out.push(...walkTextBlocks(child.children))
  }
  return out
}

/** 从正文提取显式链接清单（去重、按出现顺序、上限 200 条）。 */
export function extractExplicitLinks(store: any): WorkbenchExplicitLink[] {
  const out: WorkbenchExplicitLink[] = []
  const seen = new Set<string>()
  for (const block of pageTextBlocks(store)) {
    const blockId = block.id ?? ''
    if (!blockId) continue
    const flavour = block.flavour ?? ''
    if (flavour !== 'affine:paragraph' && flavour !== 'affine:list') continue
    const deltas = deltasOf(block)
    let context: string | null = null
    for (const delta of deltas) {
      const reference = delta.attributes?.reference
      if (!reference?.pageId) continue
      const anchorType: 'item' | 'heading' =
        reference.wbAnchorType === 'heading' ? 'heading' : 'item'
      const anchorId = anchorType === 'heading' ? (reference.wbAnchorId ?? '').trim() : ''
      if (anchorType === 'heading' && !anchorId) continue
      const key = `${blockId}|${reference.pageId}|${anchorType}|${anchorId}`
      if (seen.has(key)) continue
      seen.add(key)
      if (context === null) {
        context = runeSlice(inlineText(block, 'plain').replace(/\s+/g, ' ').trim(), LINK_CONTEXT_MAX_RUNES)
      }
      out.push({
        source_block_id: blockId,
        target_item_id: reference.pageId,
        anchor_type: anchorType,
        ...(anchorId ? { anchor_id: anchorId } : {}),
        context,
      })
      if (out.length >= EXPLICIT_LINKS_MAX) return out
    }
  }
  return out
}

const HEADING_TYPES = new Set(['h1', 'h2', 'h3', 'h4', 'h5', 'h6'])

/** 提取正文标题索引（供标题锚点实时解析），上限 500 条。 */
export function extractHeadings(store: any): WorkbenchHeadingRef[] {
  const out: WorkbenchHeadingRef[] = []
  for (const block of pageTextBlocks(store)) {
    if (block.flavour !== 'affine:paragraph') continue
    if (!HEADING_TYPES.has(String(block.props?.type ?? ''))) continue
    const id = (block.id ?? '').trim()
    if (!id) continue
    const text = runeSlice(inlineText(block, 'plain').trim(), HEADING_TITLE_MAX_RUNES)
    out.push({ id, text })
    if (out.length >= HEADING_INDEX_MAX) break
  }
  return out
}

/** 收集 EDITOR 中所有 reference 节点的目标与锚点（供 resolve 请求）。 */
export function collectResolveRefs(store: any): {
  itemIds: string[]
  anchors: Array<{ item_id: string; anchor_id: string }>
} {
  const itemIds: string[] = []
  const anchors: Array<{ item_id: string; anchor_id: string }> = []
  const seenItems = new Set<string>()
  const seenAnchors = new Set<string>()
  const addItem = (id: string) => {
    if (!id || seenItems.has(id) || seenItems.size >= RESOLVE_IDS_MAX) return
    seenItems.add(id)
    itemIds.push(id)
  }
  for (const block of pageTextBlocks(store)) {
    for (const delta of deltasOf(block)) {
      const reference = delta.attributes?.reference
      if (!reference?.pageId) continue
      addItem(reference.pageId)
      if (reference.wbAnchorType === 'heading' && reference.wbAnchorId) {
        const key = `${reference.pageId}|${reference.wbAnchorId}`
        if (!seenAnchors.has(key)) {
          seenAnchors.add(key)
          anchors.push({ item_id: reference.pageId, anchor_id: reference.wbAnchorId })
        }
      }
    }
  }
  return { itemIds, anchors }
}

export interface LinkResolveState {
  items: Map<string, ResolvedWorkbenchLinkItem>
  anchors: Map<string, ResolvedWorkbenchAnchor>
}

export function createEmptyResolveState(): LinkResolveState {
  return { items: new Map(), anchors: new Map() }
}

export function mergeResolveResult(
  state: LinkResolveState,
  result: ResolveWorkbenchLinksResult,
): LinkResolveState {
  for (const item of result.items ?? []) state.items.set(item.id, item)
  for (const anchor of result.anchors ?? []) {
    state.anchors.set(`${anchor.item_id}|${anchor.anchor_id}`, anchor)
  }
  return state
}

export interface ReferenceDisplayLabel {
  text: string
  deleted: boolean
  anchorMissing: boolean
}

/** 根据解析结果计算节点展示文案与状态。 */
export function resolveReferenceLabel(
  reference: WorkbenchReferenceInfo | undefined,
  state: LinkResolveState,
): ReferenceDisplayLabel {
  const fallback = referenceTitle(reference ?? {})
  const itemId = reference?.pageId ?? ''
  const item = itemId ? state.items.get(itemId) : undefined
  if (!item || !item.exists) {
    return { text: fallback, deleted: true, anchorMissing: false }
  }
  if (reference?.wbAnchorType === 'heading' && reference.wbAnchorId) {
    const anchor = state.anchors.get(`${itemId}|${reference.wbAnchorId}`)
    if (anchor?.exists) {
      return {
        text: `${item.title} › ${anchor.title}`,
        deleted: false,
        anchorMissing: false,
      }
    }
    return { text: item.title, deleted: false, anchorMissing: true }
  }
  return { text: item.title, deleted: false, anchorMissing: false }
}
