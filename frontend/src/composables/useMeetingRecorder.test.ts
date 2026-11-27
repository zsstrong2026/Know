import assert from 'node:assert/strict'
import test from 'node:test'

import { useMeetingRecorder } from './useMeetingRecorder'

class FakeRecorder {
  static instances: FakeRecorder[] = []
  state = 'inactive'
  mimeType = 'audio/webm'
  ondataavailable: ((e: { data: Blob }) => void) | null = null
  onstop: (() => void) | null = null
  onstart: (() => void) | null = null
  timeslice: number | undefined
  constructor(public stream: unknown) { FakeRecorder.instances.push(this) }
  start(timeslice?: number) {
    this.timeslice = timeslice
    this.state = 'recording'
    this.onstart?.()
  }
  stop() {
    this.state = 'inactive'
    this.onstop?.()
  }
  emit(n: number) { this.ondataavailable?.({ data: new Blob([`chunk-${n}`]) }) }
}

// Node 24 的 globalThis.navigator 只有 getter（直接赋值在严格模式下抛异常），
// 所以照 useVoiceInput.test.ts 的做法用 defineProperty 覆盖。
function installGlobals(recorder: typeof FakeRecorder) {
  Object.defineProperty(globalThis, 'MediaRecorder', { value: recorder, configurable: true, writable: true })
  Object.defineProperty(globalThis, 'navigator', {
    value: {
      mediaDevices: {
        getUserMedia: async () => ({ getTracks: () => [{ stop() {} }], getAudioTracks: () => [] }),
      },
    },
    configurable: true,
  })
}

test('每片按时上传，序号严格递增', async () => {
  const uploaded: Array<{ seq: number; startMs: number }> = []
  const rec = useMeetingRecorder({
    recordingId: () => 'r1',
    chunkMs: 1000,
    upload: async (_id, seq, _blob, startMs) => { uploaded.push({ seq, startMs }) },
    finalize: async () => {},
  })

  const { state, uploadedChunks, start, stop } = rec
  installGlobals(FakeRecorder)

  await start()
  const inst = FakeRecorder.instances.at(-1)!
  assert.equal(inst.timeslice, 1000, '切片交给 MediaRecorder 的 timeslice，不自己数')
  inst.emit(0)
  inst.emit(1)
  inst.emit(2)
  await new Promise(r => setTimeout(r, 10))
  await stop()

  assert.equal(state.value, 'done')
  assert.equal(uploadedChunks.value, 3)
  assert.deepEqual(uploaded.map(u => u.seq), [0, 1, 2])
  assert.deepEqual(uploaded.map(u => u.startMs), [0, 1000, 2000])
})

test('上传失败进入 failed，不静默丢弃', async () => {
  const rec = useMeetingRecorder({
    recordingId: () => 'r1',
    chunkMs: 1000,
    upload: async () => { throw new Error('network') },
    finalize: async () => {},
  })
  installGlobals(FakeRecorder)

  await rec.start()
  FakeRecorder.instances.at(-1)!.emit(0)
  await new Promise(r => setTimeout(r, 10))
  await rec.stop()

  assert.equal(rec.state.value, 'failed')
})
