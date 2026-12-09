/**
 * 内置模板快照的构建逻辑（§9.16.3）。
 *
 * 模板文本数据已抽到 template-docs.ts：本文件只保留 BlockSuite 依赖，
 * 便于 `scripts/gen-templates.mjs` 单独打包执行。
 */
import { StoreExtensionManager } from '@blocksuite/affine/ext-loader'
import { getInternalStoreExtensions } from '@blocksuite/affine/extensions/store'
import { Text } from '@blocksuite/store'
import { TestWorkspace } from '@blocksuite/store/test'
import * as Y from 'yjs'

export { TEMPLATE_DOCS, type TemplateLine } from './template-docs'
import type { TemplateLine } from './template-docs'

/**
 * store 扩展只注册一次。
 *
 * 不注册的话 workspace 的 schema 是空的，`addBlock('affine:page')` 会静默失败，
 * 最后 encode 出来是 2 字节的空 update —— 这正是第一次跑脚本得到的「成功但全空」。
 */
let storeExtensions: unknown[] | null = null
function ensureStoreExtensions(): unknown[] {
  if (!storeExtensions) {
    storeExtensions = new StoreExtensionManager(getInternalStoreExtensions()).get('store') as unknown[]
  }
  return storeExtensions
}

/**
 * 用 BlockSuite 自己的 Store 建一份最小 Page 文档并导出快照。
 *
 * 与编辑器保存出的字节同构：page > surface + note > (标题/段落/列表/待办)。
 * 正文写入必须走 `getModelById().text`；`getBlock()` 只返回视图，没有 text。
 */
export function buildTemplateYDoc(id: string, lines: TemplateLine[]): Uint8Array {
  const workspace = new TestWorkspace({ id })
  workspace.storeExtensions = ensureStoreExtensions() as never[]
  workspace.meta.initialize()
  const doc = workspace.createDoc(id)
  const store = doc.getStore()

  const writeText = (blockId: string, text: string) => {
    const model = store.getModelById(blockId) as { text?: { insert?: (t: string, i: number) => void } }
    model?.text?.insert?.(text, 0)
  }

  store.load(() => {
    const rootId = store.addBlock('affine:page', { title: new Text() })
    store.addBlock('affine:surface', {}, rootId)
    const noteId = store.addBlock('affine:note', {}, rootId)
    for (const line of lines) {
      if (typeof line === 'string') {
        writeText(store.addBlock('affine:paragraph', {}, noteId), line)
      } else if ('h' in line) {
        writeText(store.addBlock('affine:paragraph', { type: `h${line.h}` }, noteId), line.text)
      } else if ('bullet' in line) {
        writeText(store.addBlock('affine:paragraph', { type: 'bulleted-list' }, noteId), line.bullet)
      } else {
        writeText(store.addBlock('affine:paragraph', { type: 'todo', checked: false }, noteId), line.todo)
      }
    }
  })

  return Y.encodeStateAsUpdate(doc.spaceDoc)
}
