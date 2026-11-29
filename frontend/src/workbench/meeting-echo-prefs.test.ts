import assert from 'node:assert/strict'
import { test } from 'node:test'

import {
  DEFAULT_ECHO_PREFS,
  echoPrefsKey,
  loadEchoPrefs,
  parseEchoPrefs,
  sameSkillSet,
  saveEchoPrefs,
} from './meeting-echo-prefs.ts'

/** 内存版 Storage：只实现用到的三个方法。 */
function memStorage(initial: Record<string, string> = {}): Storage {
  const map = new Map(Object.entries(initial))
  return {
    get length() {
      return map.size
    },
    clear: () => map.clear(),
    getItem: (key: string) => map.get(key) ?? null,
    key: (index: number) => [...map.keys()][index] ?? null,
    removeItem: (key: string) => void map.delete(key),
    setItem: (key: string, value: string) => void map.set(key, value),
  } as Storage
}

test('默认未设置智能体，也不启用技能', () => {
  assert.equal(DEFAULT_ECHO_PREFS.agentId, '')
  assert.deepEqual(DEFAULT_ECHO_PREFS.skillNames, [])
})

test('存储键带租户与用户；缺任一项返回空串', () => {
  assert.equal(echoPrefsKey(7, 'u1'), 'know.workbench.echo-prefs.v1:7:u1')
  assert.equal(echoPrefsKey(0, 'u1'), '')
  assert.equal(echoPrefsKey(7, ''), '')
})

test('解析时去空白、去重并丢弃非法项', () => {
  const prefs = parseEchoPrefs({ agentId: ' a1 ', skillNames: ['s1', ' s1', '', 3, 's2'] })
  assert.equal(prefs.agentId, 'a1')
  assert.deepEqual(prefs.skillNames, ['s1', 's2'])
})

test('坏字段逐项回默认，不整体丢弃', () => {
  const prefs = parseEchoPrefs({ agentId: 42, skillNames: 'nope' })
  assert.deepEqual(prefs, { agentId: '', skillNames: [] })
})

test('损坏的 JSON 与空键都回默认', () => {
  assert.deepEqual(loadEchoPrefs(memStorage({ k: '{bad' }), 'k'), { agentId: '', skillNames: [] })
  assert.deepEqual(loadEchoPrefs(memStorage(), ''), { agentId: '', skillNames: [] })
  assert.deepEqual(loadEchoPrefs(null, 'k'), { agentId: '', skillNames: [] })
})

test('读写往返', () => {
  const storage = memStorage()
  const prefs = { agentId: 'a1', skillNames: ['s1', 's2'] }
  saveEchoPrefs(storage, 'k', prefs)
  assert.deepEqual(loadEchoPrefs(storage, 'k'), prefs)
})

test('技能集合比较与顺序无关', () => {
  assert.equal(sameSkillSet(['a', 'b'], ['b', 'a']), true)
  assert.equal(sameSkillSet(['a'], ['a', 'b']), false)
  assert.equal(sameSkillSet([], []), true)
})
