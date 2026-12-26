import { get, postUpload, buildAuthHeaders } from '@/utils/request'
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

/** 语音对话记录列表（只含 kind=assistant_voice 的会话）。 */
export async function listVoiceSessions(
  page = 1,
  pageSize = 20,
): Promise<{ success: boolean; data: VoiceSessionItem[]; total?: number }> {
  return get(`/api/v1/assistant/voice/sessions?page=${page}&page_size=${pageSize}`)
}

// 单句合成请求超时：略大于后端 15s 的厂商超时，避免异常时前端无限等待
const SYNTH_TIMEOUT_MS = 20000

/**
 * 语音对话朗读合成：调用后端 TTS 模型（OpenAI 兼容 /audio/speech），
 * 成功返回音频 Blob（通常是 audio/mpeg）。
 */
export async function synthesizeVoice(
  text: string,
  ttsModelId: string,
  signal?: AbortSignal,
): Promise<Blob> {
  const controller = new AbortController()
  const timer = window.setTimeout(() => controller.abort(), SYNTH_TIMEOUT_MS)
  // 外部取消（打断/切换轮次）与超时共用同一个 abort 信号
  const onExternalAbort = () => controller.abort()
  if (signal) {
    if (signal.aborted) controller.abort()
    else signal.addEventListener('abort', onExternalAbort, { once: true })
  }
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
    signal?.removeEventListener('abort', onExternalAbort)
  }
}
