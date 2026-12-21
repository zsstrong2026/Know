import assert from 'node:assert/strict'
import { test } from 'node:test'

import type { WorkbenchBacklink } from '@/types/workbench'
import { splitBacklinks } from './backlinks'

test('splitBacklinks groups explicit first and falls back to mention', () => {
  const rows: WorkbenchBacklink[] = [
    { id: 'a', title: 'A', kind: 'canvas', updated_at: '2026-12-19T00:00:00Z', link_kind: 'explicit', context_snippet: '上下文' },
    { id: 'b', title: 'B', kind: 'canvas', updated_at: '2026-12-18T00:00:00Z' },
    { id: 'c', title: 'C', kind: 'canvas', updated_at: '2026-12-17T00:00:00Z', link_kind: 'mention' },
  ]
  const { links, mentions } = splitBacklinks(rows)
  assert.deepEqual(links.map((x) => x.id), ['a'])
  assert.deepEqual(mentions.map((x) => x.id), ['b', 'c'])
  assert.deepEqual(splitBacklinks(undefined as any), { links: [], mentions: [] })
})
