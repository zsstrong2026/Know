/**
 * 待办同步的纯逻辑单测（Task 9）。
 *
 * 只覆盖不接触 DOM / BlockSuite 的部分：状态归一化与截止日格式化。
 * 这两处是 Task-7 的验收条件（选项 id → 小写状态）与提醒调度的输入契约，
 * 出错会表现为「已完成的行依旧提醒」或「提醒早/晚一天」，因此值得锁死。
 */
import { test } from 'node:test'
import assert from 'node:assert/strict'

import { buildMirrorRows, dueDateOf, normalizeStatus, remindAtOf } from './reminder-sync'
import type { MirrorSource } from './reminder-sync'

test('状态选项 id → 归一化小写状态', () => {
  assert.equal(normalizeStatus('wb-opt-todo'), 'todo')
  assert.equal(normalizeStatus('wb-opt-doing'), 'doing')
  assert.equal(normalizeStatus('wb-opt-done'), 'done')
  // 反馈车道的两个归一化值不经选项 id，直接小写透传
  assert.equal(normalizeStatus('cancelled'), 'cancelled')
  assert.equal(normalizeStatus('  DONE  '), 'done')
})

test('未知状态：优先用选项文案，其次退回 id 本身', () => {
  // 用户自建选项（没有稳定 id）：按文案小写
  assert.equal(normalizeStatus('user-opt-1', '已交'), '已交')
  assert.equal(normalizeStatus('opt-custom', 'Blocked'), 'blocked')
  // 没有文案时退回 id，至少不丢信息
  assert.equal(normalizeStatus('weird-id'), 'weird-id')
})

test('空 / 非字符串状态不产生语义', () => {
  assert.equal(normalizeStatus(''), '')
  assert.equal(normalizeStatus('   '), '')
  assert.equal(normalizeStatus(null), '')
  assert.equal(normalizeStatus(undefined), '')
  assert.equal(normalizeStatus(42), '')
})

test('截止日：毫秒时间戳 → 本地 YYYY-MM-DD', () => {
  // 用本地构造器造时间戳，避免测试机时区让断言飘
  const stamp = new Date(2026, 9, 30).getTime()
  assert.equal(dueDateOf(stamp), '2026-10-30')
  // 当天深夜也不该退到前一天（不用 toISOString）
  assert.equal(dueDateOf(new Date(2026, 9, 30, 23, 30).getTime()), '2026-10-30')
})

test('截止日：已是 YYYY-MM-DD 的字符串原样返回，非法值返回空串', () => {
  assert.equal(dueDateOf('2026-10-30'), '2026-10-30')
  assert.equal(dueDateOf(''), '')
  assert.equal(dueDateOf(null), '')
  assert.equal(dueDateOf('not-a-date'), '')
  assert.equal(dueDateOf(undefined), '')
})

test('提醒时间：截止日当天 09:00 本地时间，RFC3339 带偏移', () => {
  const at = remindAtOf('2026-10-30')
  assert.match(at, /^2026-10-30T09:00:00[+-]\d{2}:\d{2}$/)
  // 与本地 9 点完全一致
  assert.equal(new Date(at).getTime(), new Date(2026, 9, 30, 9, 0, 0, 0).getTime())
})

test('提醒时间：没有合法截止日时不设提醒', () => {
  assert.equal(remindAtOf(''), '')
  assert.equal(remindAtOf('2026/10/30'), '')
})

test('组装镜像行：空标题跳过，无截止日不带 remind_at', () => {
  const sources: MirrorSource[] = [
    {
      rowId: 'r1',
      title: '交周报',
      statusId: 'wb-opt-doing',
      statusLabel: '进行中',
      priorityLabel: 'P1',
      dueDate: '2026-10-30',
    },
    {
      rowId: 'r2',
      title: '   ',
      statusId: 'wb-opt-todo',
      statusLabel: '待开始',
      priorityLabel: '',
      dueDate: '',
    },
    {
      rowId: 'r3',
      title: '无截止日',
      statusId: 'wb-opt-done',
      statusLabel: '已完成',
      priorityLabel: 'P2',
      dueDate: '',
    },
  ]
  const rows = buildMirrorRows(sources)
  assert.equal(rows.length, 2, '空标题的行必须跳过')
  assert.deepEqual(
    { ...rows[0], remind_at: typeof rows[0]?.remind_at },
    {
      row_id: 'r1',
      title: '交周报',
      status: 'doing',
      priority: 'P1',
      due_date: '2026-10-30',
      remind_at: 'string',
    },
  )
  assert.equal(rows[1]?.row_id, 'r3')
  assert.equal(rows[1]?.status, 'done')
  assert.equal('remind_at' in (rows[1] ?? {}), false, '没有截止日不能带 remind_at')
})
