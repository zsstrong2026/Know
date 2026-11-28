/**
 * 会议详情 → Markdown / 事项候选的纯函数。
 *
 * 单独成模块而不是写进组件：导出文档与「同步事项」都不依赖 Vue 或
 * BlockSuite，纯函数才能单测；也让「导出里带哪几段」这一份口径只有一处，
 * 不会出现文档里有决定、同步弹窗里没有的错位。
 *
 * 文案不写死中文：导出文档跟界面语言走，`t` 由调用方（组件里的 useI18n）
 * 注入，单测传一个恒等 stub。键只用完整字面量，i18n 审计才能把引用数住。
 */
import { formatMeetingTimestamp } from './meeting-slice'
import type { ItemCandidate } from './ai/item-candidates'
import type { MeetingActionItem, MeetingRecording, MeetingSummary } from '@/types/workbench'

/** 导出文案的翻译函数：与 vue-i18n 的 `t` 同签名（参数表可选）。 */
export type MeetingExportTranslate = (key: string, params?: Record<string, unknown>) => string

export interface MeetingExportOptions {
  includeSummary: boolean
  includeTranscript: boolean
  includeActions: boolean
}

/**
 * 纪要里的一个条目。
 *
 * 点选时间点跳播的判定与时间轴同源（都读 `atMs`），所以导出时也直接用
 * `HH:MM:SS` 前缀：粘到文档里仍能对着录音找位置，这是本方案的核心价值。
 */
function pointLine(text: string, atMs: number): string {
  return `- ${formatMeetingTimestamp(atMs)} ${text}`
}

function actionLine(item: MeetingActionItem, t: MeetingExportTranslate): string {
  const owner = item.owner?.trim() || t('workbench.meeting.detail.actions.ownerMissing')
  const due = item.due?.trim()
    ? ` · ${t('workbench.meeting.detail.actions.due', { date: item.due.trim() })}`
    : ''
  return `- [ ] ${item.description}（${owner}${due} · ${formatMeetingTimestamp(item.atMs)}）`
}

/**
 * 拼导出用的 Markdown。
 *
 * 转写行与后端 `BuildTranscript`、时间轴的「复制全文」同格式
 * （`HH:MM:SS 说话人: 文本`），三处保持一致，用户不会拿两份口径对不上。
 */
export function buildMeetingMarkdown(input: {
  record: MeetingRecording
  summary: MeetingSummary | null
  options: MeetingExportOptions
  /** 翻译函数；缺省时用键本身，宁可露出键名也不要猜一种语言的文案 */
  t?: MeetingExportTranslate
}): string {
  const { record, summary, options } = input
  const t: MeetingExportTranslate = input.t ?? ((key) => key)
  const lines: string[] = [
    `# ${record.title || t('workbench.meeting.detail.export.titleSuffix')}`,
    '',
  ]

  const facts = [
    `${t('workbench.meeting.detail.side.duration')} ${formatMeetingTimestamp(record.duration_ms)}`,
  ]
  if (summary?.attendees?.length) {
    facts.push(t('workbench.meeting.detail.export.attendees', { count: summary.attendees.length }))
  }
  if (summary?.actionItems?.length) {
    facts.push(
      t('workbench.meeting.summary.actionCount', { count: summary.actionItems.length }),
    )
  }
  facts.push(
    `${t('workbench.meeting.detail.side.mode')} ${t(`workbench.meeting.source.${record.source}`)}`,
  )
  lines.push(facts.join(' · '), '')

  if (options.includeSummary && summary) {
    lines.push(`## ${t('workbench.meeting.detail.tabs.summary')}`, '')
    const sections: Array<[string, Array<{ text: string; atMs: number }>]> = [
      [t('workbench.meeting.summary.points'), summary.keyPoints ?? []],
      [t('workbench.meeting.summary.decisions'), summary.decisions ?? []],
      [t('workbench.meeting.summary.questions'), summary.openQuestions ?? []],
      [t('workbench.meeting.summary.blockers'), summary.blockers ?? []],
    ]
    for (const [title, points] of sections) {
      if (!points.length) continue
      lines.push(`### ${title}`, '')
      for (const point of points) lines.push(pointLine(point.text, point.atMs))
      lines.push('')
    }
  }

  if (options.includeActions && summary?.actionItems?.length) {
    lines.push(`## ${t('workbench.meeting.detail.tabs.actions')}`, '')
    for (const item of summary.actionItems) lines.push(actionLine(item, t))
    lines.push('')
  }

  if (options.includeTranscript) {
    lines.push(`## ${t('workbench.meeting.detail.export.transcriptHeading')}`, '')
    const speakerMap = record.speaker_map ?? {}
    for (const segment of record.segments ?? []) {
      const text = (segment.text ?? '').trim()
      if (!text) continue
      // segments 在落库前已经就地套过映射（见 pipeline.applySpeakerMap），
      // 但历史数据可能只有原始标签，这里再兜一次，导出不会出现 spk0。
      const mapped = speakerMap[segment.speaker]?.trim()
      const speaker =
        mapped || segment.speaker || t('workbench.meeting.detail.timeline.speakerUnknown')
      lines.push(`${formatMeetingTimestamp(segment.startMs)} ${speaker}: ${text}`)
    }
    lines.push('')
  }

  return lines.join('\n').trimEnd()
}

/**
 * 事项 → CollectDialog 的候选格式。
 *
 * 只映射有值的字段：`buildItemPatch` 不会为空字段建单元格，负责人留空就是
 * 真的留空，交给用户在事项表里补，而不是替模型编一个名字。
 */
export function meetingActionCandidates(items: MeetingActionItem[]): ItemCandidate[] {
  return items.map((item) => ({
    title: item.description,
    owner: item.owner?.trim() || undefined,
    due: item.due?.trim() || undefined,
    evidence: item.evidence,
  }))
}
