import assert from 'node:assert/strict'
import { test } from 'node:test'

import { buildMeetingMarkdown, meetingActionCandidates, type MeetingExportTranslate } from './meeting-export.ts'
import type { MeetingActionItem, MeetingRecording } from '@/types/workbench'

/**
 * 翻译 stub：与 zh-CN 文案同义。
 *
 * 导出模块不再自带中文常量，单测必须显式喂一份「标签表」，否则断言的是 stub
 * 的行为而不是真实文案。未登记的键直接回显键名，漏配会立刻在断言里暴露。
 */
const LABELS: Record<string, string> = {
  'workbench.meeting.detail.export.titleSuffix': '会议纪要',
  'workbench.meeting.detail.export.attendees': '{count} 位参会人',
  'workbench.meeting.detail.export.transcriptHeading': '转写全文',
  'workbench.meeting.detail.side.duration': '时长',
  'workbench.meeting.detail.side.mode': '采集方式',
  'workbench.meeting.detail.tabs.summary': '纪要',
  'workbench.meeting.detail.tabs.actions': '事项',
  'workbench.meeting.detail.timeline.speakerUnknown': '未知说话人',
  'workbench.meeting.detail.actions.ownerMissing': '负责人待补',
  'workbench.meeting.detail.actions.due': '截止 {date}',
  'workbench.meeting.summary.actionCount': '{count} 条事项',
  'workbench.meeting.summary.points': '要点',
  'workbench.meeting.summary.decisions': '决定',
  'workbench.meeting.summary.questions': '待确认',
  'workbench.meeting.summary.blockers': '阻塞',
  'workbench.meeting.source.mic': '麦克风录音',
  'workbench.meeting.source.upload': '上传文件',
}

const t: MeetingExportTranslate = (key, params) => {
  const template = LABELS[key] ?? key
  if (!params) return template
  return template.replace(/\{(\w+)\}/g, (_, name: string) => String(params[name] ?? ''))
}

function recordOf(patch: Partial<MeetingRecording> = {}): MeetingRecording {
  return {
    id: 'rec-1',
    item_id: 'item-1',
    source: 'mic',
    status: 'ready',
    title: 'Q4 产品规划周会',
    audio_mime: 'audio/webm',
    audio_bytes: 1024,
    duration_ms: 47 * 60 * 1000 + 12000,
    audio_expires_at: null,
    language: 'zh',
    segments: [
      { startMs: 2000, endMs: 4000, text: '开始吧。', speaker: 'spk0' },
      { startMs: 8000, endMs: 9000, text: '   ', speaker: 'spk1' },
      { startMs: 612000, endMs: 615000, text: '先停掉重构。', speaker: 'spk1' },
    ],
    speaker_map: { spk0: '张三' },
    summary: {
      title: 'Q4 优先级对齐',
      durationMinutes: 47,
      attendees: ['张三', '李四'],
      keyPoints: [{ text: '移动端优先', atMs: 521000 }],
      decisions: [{ text: '暂缓 Web 重构', atMs: 1205000 }],
      openQuestions: [],
      blockers: [],
      actionItems: [
        { description: '出技术方案', owner: '李四', due: '2026-12-05', evidence: '我出方案', atMs: 2490000 },
        { description: '确认预算', owner: '', evidence: '我去问财务', atMs: 1570000 },
      ],
    },
    slice_state: null,
    error_code: '',
    error_message: '',
    created_at: '2026-11-26T10:00:00Z',
    updated_at: '2026-11-26T11:00:00Z',
    ...patch,
  }
}

test('markdown includes summary sections with HH:MM:SS prefixes', () => {
  const md = buildMeetingMarkdown({
    record: recordOf(),
    summary: recordOf().summary ?? null,
    options: { includeSummary: true, includeTranscript: false, includeActions: false },
    t,
  })
  assert.ok(md.includes('## 纪要'))
  assert.ok(md.includes('### 要点'))
  assert.ok(md.includes('- 00:08:41 移动端优先'))
  assert.ok(md.includes('- 00:20:05 暂缓 Web 重构'))
  // 空分区不输出
  assert.ok(!md.includes('### 待确认'))
  assert.ok(!md.includes('### 阻塞'))
})

test('transcript lines use HH:MM:SS speaker: text and skip blank segments', () => {
  const md = buildMeetingMarkdown({
    record: recordOf(),
    summary: null,
    options: { includeSummary: false, includeTranscript: true, includeActions: false },
    t,
  })
  assert.ok(md.includes('## 转写全文'))
  assert.ok(md.includes('00:00:02 张三: 开始吧。'))
  // speaker_map 里没有 spk1，退回原始标签而不是丢掉这一句
  assert.ok(md.includes('00:10:12 spk1: 先停掉重构。'))
  // 空白句不输出
  assert.equal(md.split('\n').filter((line) => line.startsWith('00:00:08')).length, 0)
})

test('action items render as unchecked markdown list with owner fallback', () => {
  const md = buildMeetingMarkdown({
    record: recordOf(),
    summary: recordOf().summary ?? null,
    options: { includeSummary: false, includeTranscript: false, includeActions: true },
    t,
  })
  assert.ok(md.includes('## 事项'))
  assert.ok(md.includes('- [ ] 出技术方案（李四 · 截止 2026-12-05 · 00:41:30）'))
  assert.ok(md.includes('- [ ] 确认预算（负责人待补 · 00:26:10）'))
})

test('labels follow the injected translator instead of hardcoded Chinese', () => {
  const en: MeetingExportTranslate = (key, params) => {
    const table: Record<string, string> = {
      'workbench.meeting.detail.export.titleSuffix': 'Meeting notes',
      'workbench.meeting.detail.export.attendees': '{count} attendees',
      'workbench.meeting.detail.export.transcriptHeading': 'Full transcript',
      'workbench.meeting.detail.side.duration': 'Duration',
      'workbench.meeting.detail.side.mode': 'Captured via',
      'workbench.meeting.detail.tabs.summary': 'Summary',
      'workbench.meeting.detail.tabs.actions': 'Action items',
      'workbench.meeting.detail.timeline.speakerUnknown': 'Unknown speaker',
      'workbench.meeting.detail.actions.ownerMissing': 'Owner to fill in',
      'workbench.meeting.detail.actions.due': 'Due {date}',
      'workbench.meeting.summary.actionCount': '{count} action items',
      'workbench.meeting.summary.points': 'Key points',
      'workbench.meeting.summary.decisions': 'Decisions',
      'workbench.meeting.summary.questions': 'Open questions',
      'workbench.meeting.summary.blockers': 'Blockers',
      'workbench.meeting.source.mic': 'Microphone',
    }
    const template = table[key] ?? key
    if (!params) return template
    return template.replace(/\{(\w+)\}/g, (_, name: string) => String(params[name] ?? ''))
  }

  const md = buildMeetingMarkdown({
    record: recordOf(),
    summary: recordOf().summary ?? null,
    options: { includeSummary: true, includeTranscript: true, includeActions: true },
    t: en,
  })
  assert.ok(md.includes('## Summary'))
  assert.ok(md.includes('### Key points'))
  assert.ok(md.includes('## Action items'))
  assert.ok(md.includes('- [ ] 确认预算（Owner to fill in · 00:26:10）'))
  assert.ok(md.includes('## Full transcript'))
  // 结构不变：时间点与说话人仍是同一份口径
  assert.ok(md.includes('- 00:08:41 移动端优先'))
  assert.ok(!md.includes('要点'))
  assert.ok(!md.includes('负责人待补'))
})

test('action candidates drop empty owner/due instead of inventing values', () => {
  const items: MeetingActionItem[] = [
    { description: '出技术方案', owner: ' 李四 ', due: '2026-12-05', evidence: '我出方案', atMs: 0 },
    { description: '确认预算', owner: '', due: '', evidence: '我去问财务', atMs: 0 },
  ]
  const candidates = meetingActionCandidates(items)
  assert.equal(candidates[0].owner, '李四')
  assert.equal(candidates[1].owner, undefined)
  assert.equal(candidates[1].due, undefined)
  assert.equal(candidates[1].title, '确认预算')
})
