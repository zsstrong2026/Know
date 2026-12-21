import assert from 'node:assert/strict'
import { test } from 'node:test'

import {
  buildReferenceAttributes,
  insertReferenceAt,
  matchLinkTrigger,
  REFERENCE_NODE_CHAR,
  splitLinkQuery,
} from './link-trigger'

test('matchLinkTrigger detects unclosed [[ in current line', () => {
  assert.deepEqual(matchLinkTrigger('前面文字 [['), { query: '', triggerLength: 2 })
  assert.deepEqual(matchLinkTrigger('[[设备'), { query: '设备', triggerLength: 4 })
  assert.equal(matchLinkTrigger('[[a]] 普通文字'), null, '已闭合不再触发')
  assert.equal(matchLinkTrigger('第一行[[\n第二行'), null, '不跨行')
  assert.equal(matchLinkTrigger('普通文本'), null)
  assert.equal(matchLinkTrigger(''), null)
  assert.equal(matchLinkTrigger('[[' + 'x'.repeat(121)), null, '超长查询不触发')
})

test('splitLinkQuery splits item and heading queries', () => {
  assert.deepEqual(splitLinkQuery('设备'), { itemQuery: '设备', headingQuery: null })
  assert.deepEqual(splitLinkQuery('设备规范#告警'), { itemQuery: '设备规范', headingQuery: '告警' })
  assert.deepEqual(splitLinkQuery('设备规范#'), { itemQuery: '设备规范', headingQuery: '' })
})

test('buildReferenceAttributes encodes item/heading anchors', () => {
  assert.deepEqual(buildReferenceAttributes({ itemId: 'a', title: 'T' }), {
    reference: { type: 'LinkedPage', pageId: 'a', title: 'T', wbAnchorType: 'item' },
  })
  assert.deepEqual(
    buildReferenceAttributes({ itemId: 'a', title: 'T', anchor: { id: 'h1', label: '节' } }),
    {
      reference: {
        type: 'LinkedPage', pageId: 'a', title: 'T', wbAnchorType: 'heading',
        wbAnchorId: 'h1', wbAnchorLabel: '节',
      },
    },
  )
})

test('insertReferenceAt replaces typed trigger and inserts reference node', () => {
  const calls: any[] = []
  let caret = { index: 7, length: 0 }
  const inlineEditor = {
    deleteText(range: any) { calls.push(['delete', range]) },
    insertText(range: any, text: string, attrs: any) { calls.push(['insert', range, text, attrs]) },
    setInlineRange(range: any) { caret = range; calls.push(['range', range]) },
  }
  assert.equal(
    insertReferenceAt(inlineEditor, 7, { itemId: 'a', title: 'T' }, 4),
    true,
  )
  // 先删掉 4 个字符（[[设 之类），再在 index=3 插入 reference
  assert.deepEqual(calls[0], ['delete', { index: 3, length: 4 }])
  assert.equal(calls[1][0], 'insert')
  assert.deepEqual(calls[1][1], { index: 3, length: 0 })
  assert.equal(calls[1][2], REFERENCE_NODE_CHAR)
  assert.equal(calls[1][3].reference.pageId, 'a')
  assert.deepEqual(caret, { index: 4, length: 0 })

  // 位置不足以删除触发文本时保持原 index 插入
  calls.length = 0
  assert.equal(insertReferenceAt(inlineEditor, 2, { itemId: 'b', title: 'B' }, 4), true)
  assert.equal(calls[0][0], 'insert')
  assert.deepEqual(calls[0][1], { index: 2, length: 0 })

  assert.equal(insertReferenceAt(null, 0, { itemId: 'a', title: 'T' }), false)
  assert.equal(insertReferenceAt({}, 0, { itemId: 'a', title: 'T' }), false)
})
