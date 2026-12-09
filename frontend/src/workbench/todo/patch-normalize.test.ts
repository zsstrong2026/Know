/**
 * 补丁归一化单测（Task 9）。
 *
 * 锁两件事：
 *   1. add_row 的 `cells` key 由列 id 换成列名（否则 resolvePatch 判 column-not-found）；
 *   2. 状态值由归一化小写换成选项文案（否则 ensureOption 会新建一个 "done" 选项）。
 *
 * 都是纯函数，不依赖 BlockSuite。
 */
import { test } from 'node:test'
import assert from 'node:assert/strict'

import { normalizeTodoPatch } from './patch-normalize'
import type { NormalizeColumn } from './patch-normalize'

const columns: NormalizeColumn[] = [
  { id: 'wb-col-title', name: '事项', type: 'title' },
  {
    id: 'wb-col-status',
    name: '状态',
    type: 'select',
    options: [
      { id: 'wb-opt-todo', value: '待开始' },
      { id: 'wb-opt-doing', value: '进行中' },
      { id: 'wb-opt-done', value: '已完成' },
    ],
  },
  { id: 'wb-col-date', name: '截止日', type: 'date' },
  {
    id: 'wb-col-origin',
    name: '来源',
    type: 'select',
    options: [{ id: 'wb-src-ai', value: 'AI 识别' }],
  },
]

test('add_row：cells 的列 id key 换成列名，下拉值按选项 id 反查文案', () => {
  const patch = {
    ops: [{ op: 'add_row', title: '交周报', cells: { 'wb-col-origin': 'wb-src-ai' } }],
  }
  const next = normalizeTodoPatch(patch, columns)
  const op = next.ops[0] as { cells: Record<string, string> }
  assert.deepEqual(op.cells, { 来源: 'AI 识别' })
})

test('add_row：列名 key 也接受（幂等）', () => {
  const patch = { ops: [{ op: 'add_row', title: 'A', cells: { 来源: 'AI 识别' } }] }
  const next = normalizeTodoPatch(patch, columns)
  const op = next.ops[0] as { cells: Record<string, string> }
  assert.deepEqual(op.cells, { 来源: 'AI 识别' })
})

test('set_cell：归一化状态换成选项文案，cancelled 落到已完成', () => {
  const patch = {
    ops: [
      { op: 'set_cell', row_id: 'r1', column_id: 'wb-col-status', value: 'done' },
      { op: 'set_cell', row_id: 'r2', column_id: 'wb-col-status', value: 'cancelled' },
      { op: 'set_cell', row_id: 'r3', column_id: 'wb-col-status', value: 'doing' },
    ],
  }
  const next = normalizeTodoPatch(patch, columns)
  const [done, cancelled, doing] = next.ops as Array<{ column?: string; value?: string; column_id?: string }>
  assert.equal(done?.column, '状态')
  assert.equal(done?.value, '已完成')
  assert.equal(done?.column_id, undefined, '改写后不再带 column_id，避免两处引用打架')
  assert.equal(cancelled?.value, '已完成')
  assert.equal(doing?.value, '进行中')
})

test('set_cell：非状态列与认不出的列原样透传', () => {
  const patch = {
    ops: [
      { op: 'set_cell', row_id: 'r1', column_id: 'wb-col-date', value: '2026-10-30' },
      { op: 'set_cell', row_id: 'r1', column_id: 'wb-col-unknown', value: 'x' },
    ],
  }
  const next = normalizeTodoPatch(patch, columns)
  assert.deepEqual(next.ops, patch.ops)
})

test('状态值已是选项文案时保持不变（重复归一化安全）', () => {
  const patch = { ops: [{ op: 'set_cell', row_id: 'r1', column: '状态', value: '已完成' }] }
  const next = normalizeTodoPatch(patch, columns)
  const op = next.ops[0] as { column: string; value: string }
  assert.equal(op.column, '状态')
  assert.equal(op.value, '已完成')
})

test('不改入参对象（缓存里的补丁可能被重复应用）', () => {
  const patch = { ops: [{ op: 'add_row', title: 'A', cells: { 'wb-col-origin': 'wb-src-ai' } }] }
  const snapshot = JSON.stringify(patch)
  normalizeTodoPatch(patch, columns)
  assert.equal(JSON.stringify(patch), snapshot)
})
