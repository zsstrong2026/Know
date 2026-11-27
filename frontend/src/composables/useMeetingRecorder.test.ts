import assert from 'node:assert/strict'
import test from 'node:test'

import { MAX_PENDING_CHUNKS, useMeetingRecorder } from './useMeetingRecorder'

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

interface Track { stop(): void; readyState: string }

/** 造一条可观测的假麦克风流：stop() 的调用次数用于查「麦克风是否泄漏」。 */
function makeStream() {
  const track: Track = {
    readyState: 'live',
    stops: 0,
    stop() { this.stops += 1; this.readyState = 'ended' },
  } as Track & { stops: number }
  const stream = { getTracks: () => [track], getAudioTracks: () => [track] }
  return { stream, track: track as Track & { stops: number } }
}

// Node 24 的 globalThis.navigator 只有 getter（直接赋值在严格模式下抛异常），
// 所以照 useVoiceInput.test.ts 的做法用 defineProperty 覆盖。
function installGlobals(getUserMedia?: () => Promise<unknown>) {
  // instances 是跨用例的静态数组，每个用例都要从干净状态开始。
  FakeRecorder.instances = []
  Object.defineProperty(globalThis, 'MediaRecorder', { value: FakeRecorder, configurable: true, writable: true })
  Object.defineProperty(globalThis, 'navigator', {
    value: {
      mediaDevices: {
        getUserMedia: getUserMedia ?? (async () => makeStream().stream),
      },
    },
    configurable: true,
  })
}

const flush = () => new Promise(r => setTimeout(r, 10))

test('每片按时上传，序号严格递增', async () => {
  const uploaded: Array<{ seq: number; startMs: number }> = []
  const rec = useMeetingRecorder({
    recordingId: () => 'r1',
    chunkMs: 1000,
    upload: async (_id, seq, _blob, startMs) => { uploaded.push({ seq, startMs }) },
    finalize: async () => {},
  })

  const { state, uploadedChunks, start, stop } = rec
  installGlobals()

  await start()
  const inst = FakeRecorder.instances.at(-1)!
  assert.equal(inst.timeslice, 1000, '切片交给 MediaRecorder 的 timeslice，不自己数')
  inst.emit(0)
  inst.emit(1)
  inst.emit(2)
  await flush()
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
  installGlobals()

  await rec.start()
  FakeRecorder.instances.at(-1)!.emit(0)
  await flush()
  await rec.stop()

  assert.equal(rec.state.value, 'failed')
})

test('C1: 分片失败后重入 start() 先拆旧录音，麦克风只停一次', async () => {
  const streams: Array<{ track: Track & { stops: number } }> = []
  let calls = 0
  installGlobals(async () => {
    calls += 1
    const made = makeStream()
    streams.push(made)
    return made.stream
  })

  const rec = useMeetingRecorder({
    recordingId: () => 'r1',
    chunkMs: 1000,
    upload: async () => { throw new Error('network') },
    finalize: async () => {},
  })

  await rec.start()
  const first = FakeRecorder.instances.at(-1)!
  first.emit(0)
  await flush()
  assert.equal(rec.state.value, 'failed', '失败态下录音仍在进行')
  assert.equal(calls, 1)

  // 契约：start() 在 failed 下允许重入，但必须先 teardown 旧录音再要新流。
  await rec.start()

  assert.equal(streams.length, 2, '第二次 getUserMedia 确实发生了')
  assert.equal(streams[0].track.stops, 1, '第一路麦克风被停掉，且只停一次')
  assert.equal(streams[0].track.readyState, 'ended')
  assert.equal(rec.state.value, 'recording', '新会话正常开录')
  assert.equal(FakeRecorder.instances.length, 2)

  await rec.stop()
})

test('I1: 权限提示期间点停止，不开录也不留热麦', async () => {
  let release!: (v: unknown) => void
  const gate = new Promise(r => { release = r })
  const made = makeStream()
  installGlobals(() => gate.then(() => made.stream))

  const rec = useMeetingRecorder({
    recordingId: () => 'r1',
    chunkMs: 1000,
    upload: async () => {},
    finalize: async () => {},
  })

  const started = rec.start()
  // 让 start() 走到 await getUserMedia。
  await Promise.resolve()
  assert.equal(rec.state.value, 'preparing')

  await rec.stop()
  assert.equal(rec.state.value, 'preparing', '停止只是记下意图，还没拿到流')

  release(null)
  await started

  assert.equal(rec.state.value, 'idle', '不进入 recording')
  assert.equal(FakeRecorder.instances.length, 0, '没有创建 recorder')
  assert.equal(made.track.stops, 1, '刚打开的麦克风被立刻关闭')
})

test('I2: 上一代的在飞上传不给新一代计数、不误报失败', async () => {
  // take 1 的上传永远挂着；用 backpressure 把它打成 failed，才能合法开 take 2。
  const hangs: Array<(err: Error) => void> = []
  let currentId = 'r1'
  installGlobals()

  const rec = useMeetingRecorder({
    recordingId: () => currentId,
    chunkMs: 1000,
    upload: async (id) => {
      if (id === 'r1') await new Promise<void>((_resolve, reject) => { hangs.push(reject) })
    },
    finalize: async () => {},
  })

  await rec.start()
  const first = FakeRecorder.instances.at(-1)!
  for (let i = 0; i <= MAX_PENDING_CHUNKS; i += 1) first.emit(i)
  assert.equal(rec.failureReason.value, 'backpressure')

  currentId = 'r2'
  await rec.start()
  const second = FakeRecorder.instances.at(-1)!
  second.emit(0)
  await flush()

  // take 1 的那片这时才失败返回：不该把 take 2 打成 failed，也不该计入上传数。
  hangs[0](new Error('stale failure'))
  await flush()
  assert.equal(rec.state.value, 'recording', '旧一代的失败被忽略')
  assert.equal(rec.uploadedChunks.value, 1, '只有新一代的那一片计入')

  await rec.stop()
  assert.equal(rec.state.value, 'done')
})

test('I3: 队列积压到上限即停麦并进入 failed(backpressure)', async () => {
  installGlobals()

  const rec = useMeetingRecorder({
    recordingId: () => 'r1',
    chunkMs: 1000,
    // 上传是异步的，但 6 片是在同一个同步 tick 里 emit 的，
    // 承诺链还没来得及跑，pendingChunks 必然同步涨到上限。
    upload: async () => { await flush() },
    finalize: async () => {},
  })

  await rec.start()
  const inst = FakeRecorder.instances.at(-1)!
  for (let i = 0; i <= MAX_PENDING_CHUNKS; i += 1) inst.emit(i)

  assert.equal(rec.state.value, 'failed')
  assert.equal(rec.failureReason.value, 'backpressure')
  assert.equal(inst.state, 'inactive', '积压到上限后录音被停掉，不再继续产片')
  assert.equal(rec.pendingChunks.value, MAX_PENDING_CHUNKS)
  assert.equal(rec.uploadedChunks.value + rec.pendingChunks.value, MAX_PENDING_CHUNKS)

  await flush()
  await rec.stop()
})

test('串行：上传不重叠，finalize 严格在最后一片之后', async () => {
  const events: string[] = []
  let inflight = 0
  let maxInflight = 0
  installGlobals()

  const rec = useMeetingRecorder({
    recordingId: () => 'r1',
    chunkMs: 1000,
    upload: async (_id, seq) => {
      inflight += 1
      maxInflight = Math.max(maxInflight, inflight)
      events.push(`upload-${seq}`)
      await flush()
      inflight -= 1
      events.push(`uploaded-${seq}`)
    },
    finalize: async () => { events.push('finalize') },
  })

  await rec.start()
  const inst = FakeRecorder.instances.at(-1)!
  inst.emit(0)
  inst.emit(1)
  inst.emit(2)
  await rec.stop()

  assert.equal(maxInflight, 1, '上传从不并发')
  assert.deepEqual(events, [
    'upload-0', 'uploaded-0',
    'upload-1', 'uploaded-1',
    'upload-2', 'uploaded-2',
    'finalize',
  ])
  assert.equal(rec.state.value, 'done')
})
