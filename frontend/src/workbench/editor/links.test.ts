import assert from 'node:assert/strict'
import { test } from 'node:test'

import {
  collectResolveRefs,
  createEmptyResolveState,
  EXPLICIT_LINKS_MAX,
  extractExplicitLinks,
  extractHeadings,
  fallbackReferenceLabel,
  HEADING_INDEX_MAX,
  inlineText,
  isLinkSource,
  LINK_CONTEXT_MAX_RUNES,
  mergeResolveResult,
  referenceLabelForMarkdown,
  resolveReferenceLabel,
  runeSlice,
  type WorkbenchReferenceInfo,
} from './links-format'
import { createLinkRuntime } from './link-runtime'

function ref(attrs: Partial<WorkbenchReferenceInfo>) {
  return { type: 'LinkedPage', ...attrs }
}

function paragraph(id: string, deltas: any[], type = 'text') {
  return {
    id,
    flavour: 'affine:paragraph',
    props: { type },
    text: { toDelta: () => deltas },
  }
}

function storeOf(children: any[]) {
  return {
    root: {
      id: 'root',
      flavour: 'affine:page',
      children: [{ id: 'note-1', flavour: 'affine:note', children }],
    },
  }
}

test('projection inlineText renders references as [[title]] / [[title#anchor]]', () => {
  const block = paragraph('b1', [
    { insert: '详见 ' },
    {
      insert: ' ',
      attributes: { reference: ref({ pageId: 'item-a', title: '设备规范' }) },
    },
    { insert: ' 和 ' },
    {
      insert: ' ',
      attributes: {
        reference: ref({
          pageId: 'item-b',
          title: '拓扑图',
          wbAnchorType: 'heading',
          wbAnchorId: 'h-1',
          wbAnchorLabel: '告警阈值',
        }),
      },
    },
  ])
  assert.equal(inlineText(block as any, 'markdown'), '详见 [[设备规范]] 和 [[拓扑图#告警阈值]]')
  assert.equal(inlineText(block as any, 'plain'), '详见 设备规范 和 拓扑图')
  assert.equal(
    referenceLabelForMarkdown(ref({ wbAnchorType: 'heading', wbAnchorLabel: '小节' })),
    '未命名#小节',
  )
  assert.equal(fallbackReferenceLabel(ref({ title: 'A', wbAnchorType: 'heading', wbAnchorLabel: 'B' })), 'A › B')
})

test('extractExplicitLinks dedupes by block/target/anchor and truncates context', () => {
  const long = '上下文'.repeat(100)
  const store = storeOf([
    paragraph('b1', [
      { insert: '前缀 ' },
      { insert: ' ', attributes: { reference: ref({ pageId: 't1', title: 'T1', wbAnchorType: 'item' }) } },
      { insert: ' ' },
      { insert: ' ', attributes: { reference: ref({ pageId: 't2', title: 'T2', wbAnchorType: 'heading', wbAnchorId: 'h1', wbAnchorLabel: '节' }) } },
      { insert: long },
    ]),
    // 同块同目标同锚点重复 → 合并
    paragraph('b1', [{ insert: ' ', attributes: { reference: ref({ pageId: 't1', title: 'T1', wbAnchorType: 'item' }) } }]),
    // 缺锚点 id 的标题链接 → 丢弃
    paragraph('b2', [{ insert: ' ', attributes: { reference: ref({ pageId: 't3', title: 'T3', wbAnchorType: 'heading' }) } }]),
    // 不同块链接同一目标 → 保留两条
    paragraph('b3', [{ insert: ' ', attributes: { reference: ref({ pageId: 't1', title: 'T1', wbAnchorType: 'item' }) } }]),
  ])
  const links = extractExplicitLinks(store)
  assert.equal(links.length, 3)
  assert.deepEqual(links[0], {
    source_block_id: 'b1',
    target_item_id: 't1',
    anchor_type: 'item',
    context: runeSlice(links[0].context ?? '', LINK_CONTEXT_MAX_RUNES),
  })
  assert.equal(Array.from(links[0].context ?? '').length, LINK_CONTEXT_MAX_RUNES)
  assert.equal(links[1].anchor_type, 'heading')
  assert.equal(links[1].anchor_id, 'h1')
  assert.equal(links[2].source_block_id, 'b3')

  // 上限 200
  const many = Array.from({ length: EXPLICIT_LINKS_MAX + 5 }, (_, i) =>
    paragraph(`blk-${i}`, [{ insert: ' ', attributes: { reference: ref({ pageId: `t-${i}`, title: `T${i}` }) } }]),
  )
  assert.equal(extractExplicitLinks(storeOf(many)).length, EXPLICIT_LINKS_MAX)
})

test('extractHeadings collects heading blocks in document order', () => {
  const store = storeOf([
    paragraph('h1', [{ insert: '总则' }], 'h1'),
    paragraph('p1', [{ insert: '正文' }], 'text'),
    paragraph('h2', [{ insert: '链接到 ' }, { insert: ' ', attributes: { reference: ref({ pageId: 't', title: '目标' }) } }], 'h2'),
  ])
  assert.deepEqual(extractHeadings(store), [
    { id: 'h1', text: '总则' },
    { id: 'h2', text: '链接到 目标' },
  ])
  const huge = storeOf(
    Array.from({ length: HEADING_INDEX_MAX + 3 }, (_, i) => paragraph(`h-${i}`, [{ insert: 'x' }], 'h1')),
  )
  assert.equal(extractHeadings(huge).length, HEADING_INDEX_MAX)
})

test('resolve labels: ok / heading / missing heading / deleted / unresolved', () => {
  const state = mergeResolveResult(createEmptyResolveState(), {
    items: [
      { id: 'a', title: '设备规范', kind: 'canvas', exists: true },
      { id: 'b', title: '拓扑图', kind: 'canvas', exists: true },
      { id: 'dead', title: '', kind: '', exists: false },
    ],
    anchors: [{ item_id: 'a', anchor_id: 'h1', exists: true, title: '告警阈值' }],
  })
  assert.deepEqual(
    resolveReferenceLabel(ref({ pageId: 'a', title: '旧标题', wbAnchorType: 'item' }), state),
    { text: '设备规范', deleted: false, anchorMissing: false },
  )
  assert.deepEqual(
    resolveReferenceLabel(
      ref({ pageId: 'a', title: '旧', wbAnchorType: 'heading', wbAnchorId: 'h1' }),
      state,
    ),
    { text: '设备规范 › 告警阈值', deleted: false, anchorMissing: false },
  )
  assert.deepEqual(
    resolveReferenceLabel(
      ref({ pageId: 'b', title: '旧', wbAnchorType: 'heading', wbAnchorId: 'gone' }),
      state,
    ),
    { text: '拓扑图', deleted: false, anchorMissing: true },
  )
  assert.deepEqual(
    resolveReferenceLabel(ref({ pageId: 'dead', title: '旧标题', wbAnchorType: 'item' }), state),
    { text: '旧标题', deleted: true, anchorMissing: false },
  )
  // 状态里根本没有该条目：按未解析处理，不误报已删除
  assert.deepEqual(
    resolveReferenceLabel(ref({ pageId: 'unknown', title: '旧标题' }), state),
    { text: '旧标题', deleted: true, anchorMissing: false },
  )
})

test('collectResolveRefs dedupes items and anchors', () => {
  const store = storeOf([
    paragraph('b1', [
      { insert: ' ', attributes: { reference: ref({ pageId: 'a', wbAnchorType: 'heading', wbAnchorId: 'h1' }) } },
      { insert: ' ', attributes: { reference: ref({ pageId: 'a', wbAnchorType: 'heading', wbAnchorId: 'h1' }) } },
      { insert: ' ', attributes: { reference: ref({ pageId: 'b', wbAnchorType: 'item' }) } },
    ]),
  ])
  assert.deepEqual(collectResolveRefs(store), {
    itemIds: ['a', 'b'],
    anchors: [{ item_id: 'a', anchor_id: 'h1' }],
  })
})

test('isLinkSource only enables canvas page mode', () => {
  assert.equal(isLinkSource('canvas', 'page'), true)
  assert.equal(isLinkSource('canvas', 'edgeless'), false)
  assert.equal(isLinkSource('database', 'page'), false)
  assert.equal(isLinkSource('meeting', 'page'), false)
})

test('runtime: before resolve uses fallback label; disabled blocks navigation', async () => {
  const opened: Array<{ id: string; anchor?: string }> = []
  const runtime = createLinkRuntime({
    enabled: true,
    resolver: async (payload) => {
      assert.deepEqual(payload.include_headings_for, undefined)
      return {
        items: [
          { id: 'a', title: '设备规范', kind: 'canvas', exists: true },
          { id: 'dead', title: '', kind: '', exists: false },
        ],
        anchors: [],
      }
    },
    navigate: (id, anchor) => opened.push({ id, anchor }),
  })
  const store = storeOf([
    paragraph('b1', [
      { insert: ' ', attributes: { reference: ref({ pageId: 'a', title: '旧标题', wbAnchorType: 'item' }) } },
      { insert: ' ', attributes: { reference: ref({ pageId: 'dead', title: '已删目标', wbAnchorType: 'item' }) } },
    ]),
  ])

  // 未解析前：兜底标签且不标红
  const before = runtime.config.resolveLabel(ref({ pageId: 'a', title: '旧标题' }))
  assert.deepEqual(before, { text: '旧标题', deleted: false, anchorMissing: false })

  await runtime.refresh(store)
  const after = runtime.config.resolveLabel(ref({ pageId: 'a', title: '旧标题' }))
  assert.equal(after?.text, '设备规范')
  runtime.config.onOpen(ref({ pageId: 'a' }))
  runtime.config.onOpen(ref({ pageId: 'dead', title: '已删目标' }))
  assert.deepEqual(opened, [{ id: 'a', anchor: undefined }])

  const disabled = createLinkRuntime({
    enabled: false,
    resolver: async () => ({ items: [], anchors: [] }),
  })
  assert.equal(disabled.config.onOpen(ref({ pageId: 'a' })), true)
  assert.equal((await disabled.headingsFor('a')).length, 0)
})
