// Timeout budgets for HTTP requests whose duration is dominated by payload
// transfer rather than server processing.
//
// The axios instance uses a 30s default, which is right for JSON calls but
// unreachable for file uploads: MAX_FILE_SIZE_MB is deployment-configurable
// (200MB is a realistic value) and no ordinary uplink pushes that in 30s.
// Callers used to work around this by passing an explicit timeout, which only
// some of them remembered to do.

/**
 * Lower bound for any upload, regardless of size. Matches the value the skill
 * and model upload call sites already pass explicitly.
 */
export const UPLOAD_TIMEOUT_FLOOR_MS = 5 * 60 * 1000

/**
 * Worst-case sustained uplink we budget for: 10MB per minute (~170KB/s).
 * Deliberately pessimistic — the timeout is a ceiling that only matters when a
 * transfer stalls, so an over-generous budget costs nothing on healthy links.
 */
const UPLOAD_BYTES_PER_MINUTE = 10 * 1024 * 1024

/** Total byte size of every Blob/File carried by a FormData payload. */
export function uploadPayloadBytes(data: unknown): number {
  if (typeof FormData === 'undefined' || !(data instanceof FormData)) return 0
  let total = 0
  data.forEach((value) => {
    if (typeof Blob !== 'undefined' && value instanceof Blob) total += value.size
  })
  return total
}

/**
 * Timeout budget for an upload payload: the floor for small payloads, scaling
 * linearly beyond it.
 */
export function uploadTimeoutMs(data: unknown): number {
  const scaled = Math.ceil((uploadPayloadBytes(data) / UPLOAD_BYTES_PER_MINUTE) * 60_000)
  return Math.max(UPLOAD_TIMEOUT_FLOOR_MS, scaled)
}

/**
 * Lower bound for any download. A download has to be cheaper than the upload
 * budget in absolute terms (downlinks are faster), but JSON-sized responses
 * still deserve more than the 30s default once connection setup is involved.
 */
export const DOWNLOAD_TIMEOUT_FLOOR_MS = 60 * 1000

/**
 * Pessimistic downlink used to scale the budget: 60MB per minute (~1MB/s).
 * Slow enough that a healthy mobile link stays inside it, fast enough that the
 * backend's own 500MB audio cap (~8.3 min) still fits under the ceiling below.
 */
const DOWNLOAD_BYTES_PER_MINUTE = 60 * 1024 * 1024

/**
 * Absolute ceiling for a download: 10 minutes. The timeout only matters when a
 * transfer stalls, so the ceiling exists to free a dead connection, not to size
 * legitimate payloads. It sits above the backend's 500MB audio cap at the
 * pessimistic rate above, so changing the cap does not silently truncate
 * downloads; anything slower than ~1MB/s for 10 minutes is a stalled link.
 */
export const DOWNLOAD_TIMEOUT_CAP_MS = 10 * 60 * 1000

/**
 * Timeout budget for a download of `bytes` bytes: the floor for small payloads,
 * scaling linearly beyond it and clamped to the ceiling.
 *
 * `bytes` may be unknown (0); callers that know the expected size should pass
 * it so a large recording is not cut off by the floor.
 */
export function downloadTimeoutMs(bytes: number): number {
  const size = Number.isFinite(bytes) && bytes > 0 ? bytes : 0
  const scaled = Math.ceil((size / DOWNLOAD_BYTES_PER_MINUTE) * 60_000)
  return Math.min(DOWNLOAD_TIMEOUT_CAP_MS, Math.max(DOWNLOAD_TIMEOUT_FLOOR_MS, scaled))
}

/**
 * Whether a rejected request timed out, as opposed to failing to reach the
 * server at all. Both arrive without `error.response`, but reporting a timeout
 * as "check your network connection" sends people chasing the wrong problem.
 */
export function isTimeoutError(error: unknown): boolean {
  if (!error || typeof error !== 'object') return false
  const { code, message } = error as { code?: unknown; message?: unknown }
  if (code === 'ECONNABORTED' || code === 'ETIMEDOUT') return true
  return typeof message === 'string' && /timeout/i.test(message)
}
