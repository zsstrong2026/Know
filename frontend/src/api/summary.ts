/**
 * 墨匣「总结」API 客户端。
 *
 * 生成走同步 SSE（event: progress|delta|done|error），不能用 axios；
 * 复用工作台内联 AI 的鉴权头与帧解析约定。
 */
import { get, post, put, del } from '@/utils/request'
import { getApiBaseUrl } from '@/utils/api-base'
import { buildAuthHeaders } from '@/utils/request'
import type {
  SummaryPlan,
  SummaryPlanPayload,
  SummaryPreviewPayload,
  SummaryPreviewResult,
  SummaryProgress,
  SummaryRun,
  SummaryRunPayload,
  SummaryRunSummary,
} from '@/types/workbench-summary'

const BASE = '/api/v1/workbench/summaries'

export function listSummaryPlans(): Promise<SummaryPlan[]> {
  return get<{ success: boolean; data: { plans: SummaryPlan[] } }>(`${BASE}/plans`).then(
    (r) => r.data.plans ?? [],
  )
}

export function createSummaryPlan(payload: SummaryPlanPayload): Promise<SummaryPlan> {
  return post<{ success: boolean; data: SummaryPlan }>(`${BASE}/plans`, payload).then(
    (r) => r.data,
  )
}

export function updateSummaryPlan(id: string, payload: SummaryPlanPayload): Promise<SummaryPlan> {
  return put<{ success: boolean; data: SummaryPlan }>(
    `${BASE}/plans/${encodeURIComponent(id)}`,
    payload,
  ).then((r) => r.data)
}

export function deleteSummaryPlan(id: string): Promise<void> {
  return del<{ success: boolean }>(`${BASE}/plans/${encodeURIComponent(id)}`).then(
    () => undefined,
  )
}

export function previewSummary(payload: SummaryPreviewPayload): Promise<SummaryPreviewResult> {
  return post<{ success: boolean; data: SummaryPreviewResult }>(`${BASE}/preview`, payload).then(
    (r) => r.data,
  )
}

export function listSummaryRuns(limit = 100): Promise<SummaryRunSummary[]> {
  return get<{ success: boolean; data: { runs: SummaryRunSummary[] } }>(
    `${BASE}/runs?limit=${limit}`,
  ).then((r) => r.data.runs ?? [])
}

export function getSummaryRun(id: string): Promise<SummaryRun> {
  return get<{ success: boolean; data: SummaryRun }>(
    `${BASE}/runs/${encodeURIComponent(id)}`,
  ).then((r) => r.data)
}

/** SSE 错误：带后端错误码，便于视图区分 2408/2410/429。 */
export class SummaryRunError extends Error {
  readonly code: number

  constructor(code: number, message: string) {
    super(message)
    this.name = 'SummaryRunError'
    this.code = code
  }
}

export interface SummaryStreamHandlers {
  onProgress?: (progress: SummaryProgress) => void
  onDelta?: (text: string) => void
}

export interface SummaryStreamResult {
  runId: string
  title: string
  status: string
}

/**
 * 发起一次总结生成，逐帧回调进度与增量文本。
 *
 * 正常结束 resolve；error 帧或开流前的 HTTP 错误 reject SummaryRunError；
 * signal 中止时抛 AbortError，调用方保留已生成文本、按“已取消”处理。
 */
export async function streamSummaryRun(
  payload: SummaryRunPayload,
  handlers: SummaryStreamHandlers,
  signal?: AbortSignal,
): Promise<SummaryStreamResult> {
  const response = await fetch(`${getApiBaseUrl()}${BASE}/runs`, {
    method: 'POST',
    headers: buildAuthHeaders({
      'Content-Type': 'application/json',
      Accept: 'text/event-stream',
    }),
    body: JSON.stringify(payload),
    signal,
  })
  if (!response.ok || !response.body) {
    throw await toSummaryError(response)
  }

  const reader = response.body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''
  let result: SummaryStreamResult = { runId: '', title: '', status: '' }
  try {
    while (true) {
      const { value, done } = await reader.read()
      if (done) break
      buffer += decoder.decode(value, { stream: true })
      const frames = buffer.split('\n\n')
      buffer = frames.pop() ?? ''
      for (const frame of frames) {
        const parsed = parseFrame(frame)
        if (!parsed) continue
        if (parsed.event === 'progress') {
          handlers.onProgress?.(parsed.data as unknown as SummaryProgress)
        } else if (parsed.event === 'delta') {
          const text = String(parsed.data.text ?? '')
          if (text) handlers.onDelta?.(text)
        } else if (parsed.event === 'done') {
          result = {
            runId: String(parsed.data.run_id ?? ''),
            title: String(parsed.data.title ?? ''),
            status: String(parsed.data.status ?? 'done'),
          }
        } else if (parsed.event === 'error') {
          throw new SummaryRunError(
            Number(parsed.data.code ?? 0),
            String(parsed.data.message ?? 'summary run interrupted'),
          )
        }
      }
    }
  } finally {
    reader.releaseLock()
  }
  return result
}

function parseFrame(frame: string): { event: string; data: Record<string, unknown> } | null {
  if (!frame.trim()) return null
  let event = 'message'
  const dataLines: string[] = []
  for (const line of frame.split('\n')) {
    if (line.startsWith('event:')) {
      event = line.slice(6).trim()
    } else if (line.startsWith('data:')) {
      dataLines.push(line.slice(5).trim())
    }
  }
  if (!dataLines.length) return null
  try {
    return { event, data: JSON.parse(dataLines.join('\n')) as Record<string, unknown> }
  } catch {
    return null
  }
}

async function toSummaryError(response: Response): Promise<SummaryRunError> {
  let code = response.status
  let message = `summary request failed (${response.status})`
  try {
    const body = (await response.json()) as {
      code?: number
      message?: string
      error?: { code?: number; message?: string }
    }
    code = Number(body.error?.code ?? body.code ?? code)
    message = String(body.error?.message ?? body.message ?? message)
  } catch {
    // 非 JSON 响应保持状态码文案。
  }
  return new SummaryRunError(code, message)
}
