import { del, get, post, postUpload, buildAuthHeaders } from '@/utils/request'
import { getApiBaseUrl } from '@/utils/api-base'

/** 语音对话的转写后端选择：auto 厂商优先并自动回退本地。 */
export type VoiceASRMode = 'auto' | 'vendor' | 'local'
/** 一次转写实际使用的后端。 */
export type VoiceASRBackend = 'vendor' | 'local'

export interface VoiceDialogTranscription {
  text: string
  backend: VoiceASRBackend
  model?: string
  duration?: number
}

export interface VoiceASRStatus {
  local_enabled: boolean
  local_ready: boolean
  local_detail?: string
}

/** 本地 TTS 服务（GPT-SoVITS）的启停状态。 */
export interface LocalTTSStatus {
  // 宿主机引擎控制器（tools/engine_supervisor.py）是否可达
  supervisor_available: boolean
  running: boolean
  starting: boolean
  // GPT-SoVITS 目录是否存在（未安装时为 false）
  installed?: boolean
}

export interface VoiceSessionItem {
  id: string
  title: string
  created_at: string
  updated_at: string
  duration_seconds: number
  snippet: string
}

export interface VoiceTranscribeParams {
  /** 语音对讲专用 ASR 模型（Myra 侧绑定，与智能体附件 ASR 无关）；为空表示未配置。 */
  asrModelId?: string
  mode: VoiceASRMode
  locale?: string
}

/**
 * 语音对话分片转写：mode=auto 时优先用 Myra 绑定的语音对讲 ASR 模型，
 * 未配置或失败回退本地 sidecar。
 */
export async function transcribeVoiceDialog(
  audio: Blob,
  params: VoiceTranscribeParams,
): Promise<{ success: boolean; data: VoiceDialogTranscription }> {
  const form = new FormData()
  form.append('file', audio, 'voice.wav')
  if (params.asrModelId) form.append('asr_model_id', params.asrModelId)
  form.append('mode', params.mode)
  // 后端把界面语言转成 ASR 语言提示（zh-CN -> zh）。
  if (params.locale) form.append('locale', params.locale)
  return postUpload('/api/v1/assistant/voice/transcribe', form, undefined, { timeout: 60000 })
}

/** 本地转写服务（asr-sidecar）是否就绪；未就绪时页面给出提示并可一键切回厂商。 */
export async function getVoiceASRStatus(): Promise<{ success: boolean; data: VoiceASRStatus }> {
  return get('/api/v1/assistant/voice/asr-status')
}

/**
 * 进入语音对话页时的轻量预热（记忆召回检索链路、对话模型连接、TTS 模型配置）。
 * 尽力而为：失败静默，不影响后续正常对话。
 */
export async function warmupVoiceDialog(params: {
  agentId?: string
  agentSourceTenantId?: number
  ttsModelId?: string
}): Promise<void> {
  try {
    await post(
      '/api/v1/assistant/voice/warmup',
      {
        agent_id: params.agentId || '',
        agent_source_tenant_id: params.agentSourceTenantId || 0,
        tts_model_id: params.ttsModelId || '',
      },
      { timeout: 15000 },
    )
  } catch {
    // 预热失败静默忽略
  }
}

/** 删除会话（用于清理预创建但从未发言的空语音会话）。 */
export async function deleteVoiceSession(sessionId: string): Promise<void> {
  await del(`/api/v1/sessions/${encodeURIComponent(sessionId)}`)
}

/** 查询本地 TTS 服务（GPT-SoVITS + 转换网关）的运行状态。 */
export async function getLocalTTSStatus(): Promise<{ success: boolean; data: LocalTTSStatus }> {
  return get('/api/v1/assistant/voice/local-tts/status')
}

/** 手动启动本地 TTS 服务（异步，需轮询状态等待模型加载完成）。 */
export async function startLocalTTS(): Promise<{ success: boolean; message?: string }> {
  return post('/api/v1/assistant/voice/local-tts/start', {})
}

/** 手动停止本地 TTS 服务（结束 GPT-SoVITS 与网关进程，释放显存）。 */
export async function stopLocalTTS(): Promise<{ success: boolean; message?: string }> {
  return post('/api/v1/assistant/voice/local-tts/stop', {})
}

/** 语音对话记录列表（只含 kind=assistant_voice 的会话）。 */
export async function listVoiceSessions(
  page = 1,
  pageSize = 20,
): Promise<{ success: boolean; data: VoiceSessionItem[]; total?: number }> {
  return get(`/api/v1/assistant/voice/sessions?page=${page}&page_size=${pageSize}`)
}

// 单句合成请求超时：略大于后端 15s 的厂商超时，后端超时返回失败后由朗读队列重试
const SYNTH_TIMEOUT_MS = 20000
// 长尾竞速：首次请求超过该时长仍未返回，就再并发发起一次相同请求，取先成功的结果
const SYNTH_RACE_DELAY_MS = 5000

/** 发起一次合成请求（单路，无重试）；成功返回音频 Blob。 */
async function requestSynthesis(
  text: string,
  ttsModelId: string,
  timeoutMs: number,
  parentSignal: AbortSignal,
): Promise<Blob> {
  const controller = new AbortController()
  const onAbort = () => controller.abort()
  if (parentSignal.aborted) controller.abort()
  else parentSignal.addEventListener('abort', onAbort, { once: true })
  // 单路超时不超过整句共享的截止时间（timeoutMs 由调用方按剩余时间传入）
  const timer = window.setTimeout(() => controller.abort(), timeoutMs)
  try {
    const response = await fetch(`${getApiBaseUrl()}/api/v1/assistant/voice/synthesize`, {
      method: 'POST',
      headers: buildAuthHeaders({ 'Content-Type': 'application/json' }),
      body: JSON.stringify({ text, tts_model_id: ttsModelId }),
      signal: controller.signal,
    })
    if (!response.ok) {
      let message = `HTTP ${response.status}`
      try {
        const payload = await response.json()
        message = payload?.message || payload?.error?.message || message
      } catch {
        // 非 JSON 错误体：保留状态码文案
      }
      throw new Error(message)
    }
    return await response.blob()
  } finally {
    window.clearTimeout(timer)
    parentSignal.removeEventListener('abort', onAbort)
  }
}

/**
 * 语音对话朗读合成（带长尾竞速）：调用后端 TTS 模型（OpenAI 兼容 /audio/speech），
 * 成功返回音频 Blob（通常是 audio/mpeg）。
 * 厂商偶发单次响应拖到 8~15s 时，5s 后并行重发一次，两路谁先成功用谁、另一路立即取消，
 * 压缩长尾等待；两路都失败才整体失败（由朗读队列重试）。
 */
export function synthesizeVoice(
  text: string,
  ttsModelId: string,
  signal?: AbortSignal,
): Promise<Blob> {
  return new Promise<Blob>((resolve, reject) => {
    // 本轮合成共享的取消信号：外部打断、竞速决出结果时触发，通知所有在途请求取消
    const shared = new AbortController()
    const deadline = Date.now() + SYNTH_TIMEOUT_MS
    let settled = false
    let secondStarted = false
    let failedCount = 0
    let raceTimer: number | null = null

    const settle = (finish: () => void) => {
      if (settled) return
      settled = true
      if (raceTimer !== null) {
        window.clearTimeout(raceTimer)
        raceTimer = null
      }
      signal?.removeEventListener('abort', onAbort)
      // 取消另一路仍在途的请求（成功一路的响应体已读完，不受影响）
      shared.abort()
      finish()
    }
    const onAbort = () => settle(() => reject(new Error('aborted')))
    if (signal) {
      // 已提前取消（打断/切轮次）：直接失败，不再发起请求
      if (signal.aborted) return onAbort()
      signal.addEventListener('abort', onAbort, { once: true })
    }

    // 发起一路请求：成功即胜出；失败时若另一路仍在途则继续等，两路都失败才整体失败
    const launch = () => {
      const remaining = Math.max(1000, deadline - Date.now())
      requestSynthesis(text, ttsModelId, remaining, shared.signal)
        .then((blob) => settle(() => resolve(blob)))
        .catch((err) => {
          failedCount++
          if (failedCount >= 2 || !secondStarted) {
            settle(() => reject(err))
          }
        })
    }

    launch()
    // 超过竞速等待时长仍未决出结果：并行补发一路
    raceTimer = window.setTimeout(() => {
      raceTimer = null
      if (settled || secondStarted) return
      secondStarted = true
      launch()
    }, SYNTH_RACE_DELAY_MS)
  })
}
