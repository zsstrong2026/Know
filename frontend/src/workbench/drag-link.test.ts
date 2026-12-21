import assert from 'node:assert/strict'
import { test } from 'node:test'

import {
  encodeWorkbenchItemDrag,
  hasWorkbenchItemDrag,
  parseWorkbenchItemDrag,
  WB_ITEM_DRAG_MIME,
} from './drag-link'

function transfer(raw: string | null) {
  return {
    getData(type: string) {
      return type === WB_ITEM_DRAG_MIME && raw !== null ? raw : ''
    },
  }
}

test('encode/parse round trip and kind whitelist', () => {
  const payload = { id: 'item-1', title: '设备规范', kind: 'canvas' }
  assert.deepEqual(parseWorkbenchItemDrag(transfer(encodeWorkbenchItemDrag(payload))), payload)

  // 非法 kind、缺 id、非 JSON 均拒绝
  assert.equal(parseWorkbenchItemDrag(transfer(JSON.stringify({ id: 'x', title: 't', kind: 'todo' }))), null)
  assert.equal(parseWorkbenchItemDrag(transfer(JSON.stringify({ id: ' ', title: 't', kind: 'canvas' }))), null)
  assert.equal(parseWorkbenchItemDrag(transfer('{bad')), null)
  assert.equal(parseWorkbenchItemDrag(transfer('')), null)
  assert.equal(parseWorkbenchItemDrag(null), null)

  assert.equal(hasWorkbenchItemDrag({ types: [WB_ITEM_DRAG_MIME] }), true)
  assert.equal(hasWorkbenchItemDrag({ types: ['text/plain'] }), false)
  assert.equal(hasWorkbenchItemDrag(null), false)
})
