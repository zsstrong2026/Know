import assert from 'node:assert/strict'
import test from 'node:test'

import {
  MEETING_SLICE_LENGTH_MS,
  MEETING_SLICE_OVERLAP_MS,
  formatMeetingTimestamp,
  meetingErrorHintKey,
  meetingSliceRange,
  meetingSliceRanges,
} from './meeting-slice.ts'

test('formatMeetingTimestamp 向下取整到整秒、负数按 0', () => {
  assert.equal(formatMeetingTimestamp(0), '00:00:00')
  assert.equal(formatMeetingTimestamp(999), '00:00:00')
  assert.equal(formatMeetingTimestamp(61_000), '00:01:01')
  assert.equal(formatMeetingTimestamp(3_600_000), '01:00:00')
  assert.equal(formatMeetingTimestamp(-5), '00:00:00')
})

test('meetingSliceRange 没给时长时保留计划区间', () => {
  const range = meetingSliceRange(1)
  assert.equal(range.startMs, MEETING_SLICE_LENGTH_MS)
  assert.equal(range.endMs, 2 * MEETING_SLICE_LENGTH_MS + MEETING_SLICE_OVERLAP_MS)
})

test('meetingSliceRange 按录音时长夹住最后一片', () => {
  // 45 分钟录音：第 3 片（40:00 起）只能到 45:00，而不是 60:01
  const durationMs = 45 * 60 * 1000
  const range = meetingSliceRange(2, durationMs)
  assert.equal(range.startMs, 40 * 60 * 1000)
  assert.equal(range.endMs, durationMs)
  assert.equal(range.label, '00:40:00–00:45:00')
})

test('meetingSliceRange 起点已越过结尾时不出现负区间', () => {
  const durationMs = 10 * 60 * 1000
  const range = meetingSliceRange(2, durationMs)
  assert.equal(range.endMs, range.startMs)
})

test('meetingSliceRanges 丢弃非法片号并透传时长', () => {
  const ranges = meetingSliceRanges({ total: 3, done: 2, failed: [0, -1, 1.5, 2] }, 45 * 60 * 1000)
  assert.deepEqual(
    ranges.map((range) => range.index),
    [0, 2],
  )
  assert.equal(ranges[1].endMs, 45 * 60 * 1000)
})

test('meetingErrorHintKey 覆盖可分支的错误码，其余返回 undefined', () => {
  assert.equal(meetingErrorHintKey('engine_unavailable'), 'workbench.meeting.detail.statebar.failedHint')
  assert.equal(
    meetingErrorHintKey('unsupported_format'),
    'workbench.meeting.detail.statebar.error.unsupportedFormat',
  )
  assert.equal(
    meetingErrorHintKey('audio_too_large'),
    'workbench.meeting.detail.statebar.error.audioTooLarge',
  )
  assert.equal(
    meetingErrorHintKey('summary_failed'),
    'workbench.meeting.detail.statebar.error.summaryFailed',
  )
  assert.equal(
    meetingErrorHintKey('local_file_unreadable'),
    'workbench.meeting.detail.statebar.error.localFileUnreadable',
  )
  assert.equal(
    meetingErrorHintKey('upload_interrupted'),
    'workbench.meeting.detail.statebar.error.uploadInterrupted',
  )
  assert.equal(meetingErrorHintKey(''), undefined)
  assert.equal(meetingErrorHintKey('something_new'), undefined)
})
