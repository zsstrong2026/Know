import assert from 'node:assert/strict'
import { test } from 'node:test'

import {
  buildPlanMarkdown,
  normalizePlanDate,
  normalizePlanPriority,
  normalizeTasks,
} from './goal-plan.ts'

test('日期只接受合法的 YYYY-MM-DD', () => {
  assert.equal(normalizePlanDate('2026-12-31'), '2026-12-31')
  assert.equal(normalizePlanDate('2026-13-01'), '')
  assert.equal(normalizePlanDate('2026-02-32'), '')
  assert.equal(normalizePlanDate('2026/12/31'), '')
  assert.equal(normalizePlanDate('  '), '')
  assert.equal(normalizePlanDate(undefined), '')
})

test('优先级只保留 P0 / P1 / P2', () => {
  assert.equal(normalizePlanPriority('p1'), 'P1')
  assert.equal(normalizePlanPriority('P3'), '')
  assert.equal(normalizePlanPriority(undefined), '')
})

test('子事项丢空标题、按标题+截止日去重', () => {
  const tasks = normalizeTasks([
    { title: '做 A', due: '2026-12-01' },
    { title: '  ', due: '2026-12-02' },
    { title: '做 A', due: '2026-12-01' },
    { title: '做 A', due: '2026-12-05' },
  ])
  assert.deepEqual(
    tasks.map((task) => `${task.title}|${task.due}`),
    ['做 A|2026-12-01', '做 A|2026-12-05'],
  )
})

test('子事项归一：非法日期清空，保留有效日期与优先级', () => {
  const tasks = normalizeTasks([
    { title: ' 拿下认证 ', due: '2026-12-30', priority: 'p0' },
    { title: '预约审核', due: 'bad-date', priority: 'P9' },
  ])
  assert.deepEqual(tasks, [
    { title: '拿下认证', due: '2026-12-30', priority: 'P0', note: '' },
    { title: '预约审核', due: '', priority: '', note: '' },
  ])
})

test('模型给了 markdown 就原样使用，缺省时按卡片字段兜底', () => {
  const withMarkdown = buildPlanMarkdown(
    {
      phase: 'plan',
      round: 0,
      goal: { title: '目标' },
      tasks: [{ title: '步骤' }],
      markdown: '# 已有内容',
    },
    '2026-12-04',
  )
  assert.equal(withMarkdown, '# 已有内容')

  const fallback = buildPlanMarkdown(
    {
      phase: 'plan',
      round: 0,
      goal: { title: '目标', due: '2026-12-30' },
      tasks: [{ title: '步骤', due: '2026-12-10', priority: 'P1' }],
      acceptance: '验收通过',
    },
    '2026-12-04',
  )
  assert.match(fallback, /## 目标/)
  assert.match(fallback, /## 执行计划/)
  assert.match(fallback, /## 验收标准/)
  assert.match(fallback, /记录日期：2026-12-04/)
})
