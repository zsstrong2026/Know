/**
 * 说话人行的唯一口径：详情页头部的「N 位说话人」与右侧栏的说话人列表共用。
 *
 * 单独成模块的原因：两处各算一遍必然分叉。头部只数 `speaker_map` 的键，
 * 侧栏还要兜住「没跑过说话人分离 / 映射缺一条」的裸标签；数字与行数对不上时
 * 用户会怀疑其中一处是错的。
 */
import type { MeetingRecording } from '@/types/workbench'

export interface MeetingSpeakerRow {
  /** 规范身份：映射的键，或只存在于 segments 里的原始标签 */
  label: string
  /** 展示名：映射值优先，没名字时回退到标签 */
  name: string
  /** 该说话人的有效句数（空文本不计） */
  count: number
  firstMs: number
  /** 配色下标：与时间轴的 spk-0..3 同一套，按标签序稳定分配 */
  tone: number
}

/** 说话人标签排序：spk0、spk1… 按数字，其余按字典序，避免列表顺序随机跳。 */
export function speakerLabelOrder(a: string, b: string): number {
  const na = /^spk(\d+)$/i.exec(a)
  const nb = /^spk(\d+)$/i.exec(b)
  if (na && nb) return Number(na[1]) - Number(nb[1])
  if (na) return -1
  if (nb) return 1
  return a.localeCompare(b)
}

/**
 * 构造说话人行。
 *
 * 行以 `speaker_map` 的键为准（那是规范身份）：键在、即使还没取名也是一行，
 * 名字回退到标签。随后只补「映射覆盖不到」的标签为新增行——
 *   - 句子的 speaker 已经被改写成某个映射值（`pipeline.applySpeakerMap` 落库
 *     时就会就地改），它属于那个键对应的行，绝不能再建第二行，否则 spk0 与
 *     张三各占一行、句数各算一遍；
 *   - 句子的 speaker 是映射里已有的键（裸 spk\d+），已由键那一行代表；
 *   - 其余未映射的原始标签、以及名字被清空（映射值为空）的行，各自成行；
 *   - 完全没有标签的空 speaker 不建行：它没有可改名的身份，时间轴里显示为
 *     「未知说话人」。
 */
export function buildMeetingSpeakerRows(
  record: Pick<MeetingRecording, 'segments' | 'speaker_map'> | null | undefined,
): MeetingSpeakerRow[] {
  if (!record) return []
  const map = record.speaker_map ?? {}
  const segments = record.segments ?? []

  const labels: string[] = Object.keys(map)
  const mappedNames = new Set<string>()
  for (const label of labels) {
    const name = (map[label] ?? '').trim()
    if (name) mappedNames.add(name)
  }

  const seen = new Set(labels)
  for (const segment of segments) {
    const speaker = (segment.speaker ?? '').trim()
    if (!speaker || seen.has(speaker) || mappedNames.has(speaker)) continue
    seen.add(speaker)
    labels.push(speaker)
  }

  const rows: MeetingSpeakerRow[] = []
  const sorted = [...labels].sort(speakerLabelOrder)
  sorted.forEach((label, index) => {
    // 历史数据里句子可能仍是原始标签、也可能已被改写成姓名，两种都算一次。
    const mapped = (map[label] ?? '').trim()
    let count = 0
    let firstMs = Number.POSITIVE_INFINITY
    for (const segment of segments) {
      const speaker = (segment.speaker ?? '').trim()
      if (speaker !== label && (!mapped || speaker !== mapped)) continue
      if (!(segment.text ?? '').trim()) continue
      count += 1
      if (segment.startMs < firstMs) firstMs = segment.startMs
    }
    rows.push({
      label,
      name: mapped || label,
      count,
      firstMs: Number.isFinite(firstMs) ? firstMs : 0,
      tone: index % 4,
    })
  })
  return rows
}
