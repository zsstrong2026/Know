import assert from 'node:assert/strict'
import test from 'node:test'

import { defaultEditorMode } from './editor-mode.ts'

test('defaultEditorMode 画布条目兜底成 edgeless', () => {
  assert.equal(defaultEditorMode('canvas', null), 'edgeless')
})

test('defaultEditorMode 会议条目兜底成 page', () => {
  // 回归：以前用 kindOf() 的产物推形态，meeting 被归一到 canvas，于是兜底成
  // edgeless —— 与后端 DefaultModeForKind(meeting)=page 不一致。
  assert.equal(defaultEditorMode('meeting', null), 'page')
})

test('defaultEditorMode 数据库与未知 kind 都兜底成 page', () => {
  assert.equal(defaultEditorMode('database', null), 'page')
  assert.equal(defaultEditorMode(undefined, null), 'page')
})

test('defaultEditorMode 尊重用户显式选择的形态', () => {
  assert.equal(defaultEditorMode('canvas', 'page'), 'page')
  assert.equal(defaultEditorMode('meeting', 'edgeless'), 'edgeless')
})
