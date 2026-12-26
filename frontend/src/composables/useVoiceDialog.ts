import { encodeWav } from '@/utils/wavEncoder'

/**
 * 语音对话的实时采集：麦克风 → 16k 单声道 PCM → 本地 VAD（静音断句）→
 * 句末上传整句、说话中按固定间隔上传增量片段（用于临时字幕）。
 *
 * 与 useVoiceInput（整段录完再转写）不同：这里持续采集、按停顿切句，
 * 并且在上层需要「打断回答」时通过 onSpeechStart 立刻通知。
 */
export type VoiceDialogCaptureError = 'unsupported' | 'insecure' | 'permission' | 'device'

export interface VoiceDialogHandlers {
  /** 检测到开口（用于打断正在播放/生成的回答）。 */
  onSpeechStart?: () => void
  /** 说话中每 ~1.6s 回调一次「句首到当前」的音频，用于临时字幕。 */
  onInterim?: (wav: Blob, durationMs: number) => void
  /** 停顿断句（或达到单句上限）回调整句音频。 */
  onFinal?: (wav: Blob, durationMs: number) => void
  /** 实时音量（RMS），可用于波形。 */
  onLevel?: (level: number) => void
  onError?: (kind: VoiceDialogCaptureError) => void
}

const TARGET_RATE = 16000
const FRAME_MS = 20
const FRAME_SAMPLES = (TARGET_RATE * FRAME_MS) / 1000 // 320
const SPEECH_MIN_FRAMES = 6 // 连续 120ms 过开口阈值才算开口，过滤呼吸声等短促轻音
const SILENCE_END_MS = 1000 // 停顿 1s 判定一句结束（避免说话中途短暂换气被切成两句）
// 双阈值（滞回）：开口要求更高能量，开口后允许较低能量维持，避免把轻呼吸当说话又把句尾吞掉
const VAD_MIN_START_RMS = 0.028
const VAD_START_NOISE_MULT = 4.5
const VAD_MIN_SUSTAIN_RMS = 0.016
const VAD_SUSTAIN_NOISE_MULT = 3.0
const INTERIM_INTERVAL_MS = 1600 // 临时字幕刷新间隔
const MAX_SEGMENT_MS = 25000 // 单句上限
const PREROLL_MS = 400 // 开口前保留的音频，避免吞字

export function isVoiceDialogSupported(): boolean {
  const w = window as unknown as { AudioContext?: unknown; webkitAudioContext?: unknown }
  const md = (navigator as unknown as { mediaDevices?: { getUserMedia?: unknown } }).mediaDevices
  return !!(md && typeof md.getUserMedia === 'function' && (w.AudioContext || w.webkitAudioContext))
}

export function useVoiceDialog(handlers: VoiceDialogHandlers) {
  let stream: MediaStream | null = null
  let ctx: AudioContext | null = null
  let source: MediaStreamAudioSourceNode | null = null
  let processor: ScriptProcessorNode | null = null
  let running = false
  let paused = false

  // ---- VAD 状态 ----
  let noiseFloor = 0.008
  let speechActive = false
  let speechFrames = 0
  let silenceFrames = 0
  let preroll: Float32Array[] = []
  let prerollSamples = 0
  let seg: Float32Array[] = []
  let segSamples = 0
  let lastInterimSamples = 0
  // 降采样后、还没凑满一帧的余量
  let carry: number[] = []

  // 开口阈值（静音态）：更高，避免轻微呼吸/环境音触发「已开口」与打断回答
  const startThreshold = () => Math.max(VAD_MIN_START_RMS, noiseFloor * VAD_START_NOISE_MULT)
  // 维持阈值（说话中）：较低，保证句尾轻声与辅音不被提前切断
  const sustainThreshold = () => Math.max(VAD_MIN_SUSTAIN_RMS, noiseFloor * VAD_SUSTAIN_NOISE_MULT)

  function resetSegment() {
    seg = []
    segSamples = 0
    lastInterimSamples = 0
    speechFrames = 0
    silenceFrames = 0
  }

  function toWavBlob(chunks: Float32Array[], total: number): Blob {
    const pcm = new Float32Array(total)
    let offset = 0
    for (const c of chunks) {
      pcm.set(c, offset)
      offset += c.length
    }
    return new Blob([encodeWav(pcm, TARGET_RATE)], { type: 'audio/wav' })
  }

  /** 处理一帧 20ms 的 16k 单声道采样。 */
  function pushFrame(frame: Float32Array) {
    if (paused) return
    let sum = 0
    for (let i = 0; i < frame.length; i++) sum += frame[i] * frame[i]
    const rms = Math.sqrt(sum / frame.length)
    handlers.onLevel?.(rms)

    if (!speechActive) {
      // 静音期：维护 pre-roll，并跟踪底噪；只有连续超过开口阈值才判定为开口
      preroll.push(frame)
      prerollSamples += frame.length
      while (prerollSamples > (TARGET_RATE * PREROLL_MS) / 1000 && preroll.length > 1) {
        prerollSamples -= preroll.shift()!.length
      }
      if (rms <= startThreshold()) {
        noiseFloor = noiseFloor * 0.95 + rms * 0.05
        speechFrames = 0
        return
      }
      speechFrames++
      if (speechFrames < SPEECH_MIN_FRAMES) return
      // 开口：把 pre-roll 并入本句
      speechActive = true
      speechFrames = 0
      silenceFrames = 0
      seg = preroll.slice()
      segSamples = seg.reduce((n, c) => n + c.length, 0)
      lastInterimSamples = segSamples
      preroll = []
      prerollSamples = 0
      handlers.onSpeechStart?.()
      return
    }

    // 说话中（使用更低的维持阈值）
    seg.push(frame)
    segSamples += frame.length
    if (rms > sustainThreshold()) silenceFrames = 0
    else silenceFrames++

    const durationMs = (segSamples / TARGET_RATE) * 1000

    // 句末：连续静音达到阈值，或达到单句上限
    if (silenceFrames * FRAME_MS >= SILENCE_END_MS || durationMs >= MAX_SEGMENT_MS) {
      // 去掉尾部静音（保留 200ms 尾巴，避免切字）
      const tailFrames = Math.min(silenceFrames, Math.floor(200 / FRAME_MS))
      const drop = silenceFrames - tailFrames
      let trimmed = seg
      let total = segSamples
      if (drop > 0) {
        trimmed = seg.slice(0, seg.length - drop)
        total = trimmed.reduce((n, c) => n + c.length, 0)
      }
      const wav = toWavBlob(trimmed, total)
      speechActive = false
      resetSegment()
      handlers.onFinal?.(wav, (total / TARGET_RATE) * 1000)
      return
    }

    // 临时字幕：每 1.6s 发一次「句首到当前」的音频
    if (segSamples - lastInterimSamples >= (TARGET_RATE * INTERIM_INTERVAL_MS) / 1000) {
      lastInterimSamples = segSamples
      handlers.onInterim?.(toWavBlob(seg, segSamples), durationMs)
    }
  }

  /** 把设备采样率的 PCM 线性插值降采样到 16k，再切成 20ms 帧。 */
  function handleAudio(e: AudioProcessingEvent) {
    const input = e.inputBuffer.getChannelData(0)
    const inputRate = ctx?.sampleRate || TARGET_RATE
    if (inputRate === TARGET_RATE) {
      for (let i = 0; i < input.length; i++) carry.push(input[i])
    } else {
      const ratio = inputRate / TARGET_RATE
      const outLen = Math.floor(input.length / ratio)
      for (let i = 0; i < outLen; i++) {
        const pos = i * ratio
        const idx = Math.floor(pos)
        const frac = pos - idx
        const a = input[idx]
        const b = input[Math.min(idx + 1, input.length - 1)]
        carry.push(a * (1 - frac) + b * frac)
      }
    }
    while (carry.length >= FRAME_SAMPLES) {
      const frame = new Float32Array(FRAME_SAMPLES)
      for (let i = 0; i < FRAME_SAMPLES; i++) frame[i] = carry[i]
      carry = carry.slice(FRAME_SAMPLES)
      pushFrame(frame)
    }
  }

  /** 申请麦克风并开始采集；失败时返回 false 并通过 onError 说明原因。 */
  async function start(): Promise<boolean> {
    if (running) return true
    if (!window.isSecureContext) {
      handlers.onError?.('insecure')
      return false
    }
    if (!isVoiceDialogSupported()) {
      handlers.onError?.('unsupported')
      return false
    }
    try {
      stream = await navigator.mediaDevices.getUserMedia({
        audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true, autoGainControl: true },
      })
    } catch (err) {
      const name = (err as { name?: string })?.name || ''
      handlers.onError?.(name === 'NotAllowedError' || name === 'SecurityError' ? 'permission' : 'device')
      return false
    }
    const AudioCtor = (window as unknown as {
      AudioContext?: typeof AudioContext
      webkitAudioContext?: typeof AudioContext
    })
    const Ctor = AudioCtor.AudioContext || AudioCtor.webkitAudioContext
    if (!Ctor) {
      handlers.onError?.('unsupported')
      stopTracks()
      return false
    }
    ctx = new Ctor()
    // 自动播放策略可能让新建的 AudioContext 处于 suspended，显式恢复以免收不到音频帧
    try { await ctx.resume() } catch { /* 忽略：用户点麦克风恢复时会再次尝试 */ }
    source = ctx.createMediaStreamSource(stream)
    // ScriptProcessor 已废弃但兼容性最好；不写 outputBuffer 即输出静音，不会回放麦克风。
    processor = ctx.createScriptProcessor(4096, 1, 1)
    processor.onaudioprocess = handleAudio
    source.connect(processor)
    processor.connect(ctx.destination)
    running = true
    paused = false
    noiseFloor = 0.008
    resetSegment()
    preroll = []
    prerollSamples = 0
    carry = []
    return true
  }

  /** 暂停收音：不再做 VAD 判定与上传（音频轨道保留，恢复时无需重新授权）。 */
  function pause() {
    paused = true
    speechActive = false
    resetSegment()
    preroll = []
    prerollSamples = 0
    carry = []
  }

  /** 恢复收音（在 start 成功之后）。 */
  function resume() {
    if (!running) return
    paused = false
    noiseFloor = 0.008
    speechActive = false
    resetSegment()
    if (ctx && ctx.state === 'suspended') void ctx.resume().catch(() => undefined)
  }

  function stopTracks() {
    if (stream) {
      stream.getTracks().forEach((t) => t.stop())
      stream = null
    }
  }

  /** 彻底停止采集并释放麦克风。 */
  function stop() {
    running = false
    paused = true
    if (processor) {
      processor.onaudioprocess = null
      try { source?.disconnect() } catch { /* 忽略 */ }
      try { processor.disconnect() } catch { /* 忽略 */ }
      processor = null
    }
    source = null
    stopTracks()
    if (ctx) {
      void ctx.close().catch(() => undefined)
      ctx = null
    }
    speechActive = false
    resetSegment()
    preroll = []
    prerollSamples = 0
    carry = []
  }

  return {
    start,
    pause,
    resume,
    stop,
    isRunning: () => running,
  }
}
