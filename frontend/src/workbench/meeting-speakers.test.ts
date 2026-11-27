import assert from 'node:assert/strict'
import test from 'node:test'

import { buildMeetingSpeakerRows, speakerLabelOrder } from './meeting-speakers.ts'
import type { MeetingRecording } from '@/types/workbench'

type SpeakerInput = Pick<MeetingRecording, 'segments' | 'speaker_map'>

function input(patch: Partial<SpeakerInput>): SpeakerInput {
  return { segments: [], speaker_map: {}, ...patch }
}

test('speakerLabelOrder 先按 spk 数字，其余按字典序', () => {
  assert.equal(speakerLabelOrder('spk2', 'spk10') < 0, true)
  assert.equal(speakerLabelOrder('spk0', '张三') < 0, true)
  assert.equal(speakerLabelOrder('spk1', 'spk1'), 0)
  // 非 spk 标签之间退回 localeCompare：具体顺序随语言环境，但必须稳定且反对称
  const forward = speakerLabelOrder('alice', 'bob')
  const backward = speakerLabelOrder('bob', 'alice')
  assert.equal(Math.sign(forward), -Math.sign(backward))
})

test('重算后句子已被改写成姓名，不会再为同一个人生成第二行', () => {
  // applySpeakerMap 落库后：spk0 的句子全部变成「张三」，speaker_map 仍是键
  const rows = buildMeetingSpeakerRows(
    input({
      speaker_map: { spk0: '张三' },
      segments: [
        { startMs: 0, endMs: 1000, text: '先说第一件。', speaker: '张三' },
        { startMs: 2000, endMs: 3000, text: '再说第二件。', speaker: '张三' },
      ],
    }),
  )
  assert.equal(rows.length, 1)
  assert.equal(rows[0].label, 'spk0')
  assert.equal(rows[0].name, '张三')
  assert.equal(rows[0].count, 2)
  assert.equal(rows[0].firstMs, 0)
})

test('映射缺一条时，未映射的裸标签仍单独成行', () => {
  const rows = buildMeetingSpeakerRows(
    input({
      speaker_map: { spk0: '张三' },
      segments: [
        { startMs: 0, endMs: 1000, text: '我是张三。', speaker: '张三' },
        { startMs: 5000, endMs: 6000, text: '我是谁？', speaker: 'spk1' },
      ],
    }),
  )
  assert.deepEqual(
    rows.map((row) => [row.label, row.name, row.count]),
    [
      ['spk0', '张三', 1],
      ['spk1', 'spk1', 1],
    ],
  )
})

test('没有 speaker_map 时按 segments 里的标签建行，空标签不建行', () => {
  const rows = buildMeetingSpeakerRows(
    input({
      segments: [
        { startMs: 3000, endMs: 4000, text: '甲。', speaker: 'spk0' },
        { startMs: 1000, endMs: 2000, text: '乙。', speaker: 'spk1' },
        { startMs: 5000, endMs: 6000, text: '无名。', speaker: '' },
        { startMs: 7000, endMs: 8000, text: '   ', speaker: 'spk1' },
      ],
    }),
  )
  assert.deepEqual(
    rows.map((row) => [row.label, row.count, row.firstMs]),
    [
      ['spk0', 1, 3000],
      ['spk1', 1, 1000],
    ],
  )
})

test('空白略过的句不计数，映射值为空时回退到标签', () => {
  const rows = buildMeetingSpeakerRows(
    input({
      speaker_map: { spk0: '' },
      segments: [
        { startMs: 0, endMs: 1000, text: '有内容。', speaker: 'spk0' },
        { startMs: 1000, endMs: 2000, text: '  ', speaker: 'spk0' },
      ],
    }),
  )
  assert.equal(rows.length, 1)
  assert.equal(rows[0].name, 'spk0')
  assert.equal(rows[0].count, 1)
})

test('record 为空时返回空列表', () => {
  assert.deepEqual(buildMeetingSpeakerRows(null), [])
  assert.deepEqual(buildMeetingSpeakerRows(undefined), [])
})
