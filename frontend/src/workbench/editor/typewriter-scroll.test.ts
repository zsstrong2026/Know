import assert from 'node:assert/strict'
import { test } from 'node:test'

import { typewriterScrollTop } from './typewriter-scroll.ts'

// 容器视口：顶部 100，高 600 → 垂直中线 400
const base = { scrollTop: 200, scrollHeight: 2000, clientHeight: 600, containerTop: 100, caretHeight: 20 }

test('光标在中线下方：按差值向下滚动，使光标回到中线', () => {
  // 光标中心 510，距中线 110
  const next = typewriterScrollTop({ ...base, caretTop: 500 })
  assert.equal(next, 310)
})

test('光标在中线上方：按差值向上滚动', () => {
  // 光标中心 210，距中线 -190
  const next = typewriterScrollTop({ ...base, caretTop: 200 })
  assert.equal(next, 10)
})

test('顶部钳制：文档开头不会滚出空白', () => {
  const next = typewriterScrollTop({ ...base, scrollTop: 50, caretTop: 200 })
  assert.equal(next, 0)
})

test('底部钳制：不超过最大可滚动距离', () => {
  // maxScroll = 2000 - 600 = 1400
  const next = typewriterScrollTop({ ...base, scrollTop: 1350, caretTop: 500 })
  assert.equal(next, 1400)
})

test('内容不足一屏时不滚动', () => {
  const next = typewriterScrollTop({
    ...base,
    scrollHeight: 500,
    scrollTop: 0,
    caretTop: 300,
  })
  assert.equal(next, 0)
})

test('光标正好在中线：滚动位置保持不变', () => {
  // 光标中心 400，与中线重合
  const next = typewriterScrollTop({ ...base, caretTop: 390 })
  assert.equal(next, 200)
})
