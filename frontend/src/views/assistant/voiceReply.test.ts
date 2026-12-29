import assert from 'node:assert/strict'
import { test } from 'node:test'
import { cleanVoiceReply, findLeadingClauseEnd, splitReplySentences } from './voiceReply'

test('cleanVoiceReply strips tool-result fragments, literal \\n and markdown', () => {
  const raw =
    '能搜到，不过 shell 里的 curl 用不了，所以我是通过网页搜索查到的。**济南今天（12月25日）：晴，-9℃到0℃** \\n\\n' +
    'url="https://weather.com.cn/html/weather/101120101.shtml" title="【济南天气】济南天气预报一周" \\n\\n' +
    '这两天正好是年末寒潮最冷的时候。'
  const cleaned = cleanVoiceReply(raw)
  assert.ok(!cleaned.includes('url='), cleaned)
  assert.ok(!cleaned.includes('title='), cleaned)
  assert.ok(!cleaned.includes('http'), cleaned)
  assert.ok(!cleaned.includes('\\n'), cleaned)
  assert.ok(!cleaned.includes('**'), cleaned)
  assert.ok(cleaned.includes('济南今天（12月25日）：晴，-9℃到0℃'))
  assert.ok(cleaned.includes('这两天正好是年末寒潮最冷的时候。'))
})

test('splitReplySentences emits complete sentences while streaming and the tail on final', () => {
  const text = '可以。当前合同第 8.2 条\n要不要改？'
  // 非 final 时，未以句末标点结束的残句不出；已带标点/换行的完整句照常输出
  assert.deepEqual(splitReplySentences(text, false), ['可以。', '当前合同第 8.2 条', '要不要改？'])
  assert.deepEqual(splitReplySentences('先说一半', false), [])
  assert.deepEqual(splitReplySentences('先说一半', true), ['先说一半'])
})

test('cleanVoiceReply drops dangling punctuation after removing a link', () => {
  const cleaned = cleanVoiceReply('详见：https://example.com/a。今天晴。')
  assert.ok(!cleaned.includes('http'))
  assert.ok(!cleaned.includes('：。'))
})

test('findLeadingClauseEnd picks the first natural pause before any sentence end', () => {
  // 首个逗号：切点包含逗号
  assert.equal(findLeadingClauseEnd('济南今天晴，-9℃到0℃'), '济南今天晴，'.length)
  // 逗号前片段太短（如「嗯，」）跳过，继续找下一个停顿
  assert.equal(findLeadingClauseEnd('嗯，好的，我来看看'), '嗯，好的，'.length)
  // 分号/冒号同样可作为停顿
  assert.equal(findLeadingClauseEnd('有两个原因：一是天气'), '有两个原因：'.length)
  // 先遇到句末标点：不提前切分
  assert.equal(findLeadingClauseEnd('可以。今天晴，'), 0)
  // 没有任何停顿：返回 0
  assert.equal(findLeadingClauseEnd('我先看一下情况'), 0)
  // 前面还有太短的停顿且后面没有更长片段：返回 0
  assert.equal(findLeadingClauseEnd('嗯，好'), 0)
})
