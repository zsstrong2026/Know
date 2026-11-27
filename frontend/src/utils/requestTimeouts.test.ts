import assert from 'node:assert/strict'
import test from 'node:test'
import {
  DOWNLOAD_TIMEOUT_CAP_MS,
  DOWNLOAD_TIMEOUT_FLOOR_MS,
  UPLOAD_TIMEOUT_FLOOR_MS,
  downloadTimeoutMs,
  isTimeoutError,
  uploadPayloadBytes,
  uploadTimeoutMs,
} from './requestTimeouts'

const formDataWith = (...sizes: number[]) => {
  const form = new FormData()
  form.append('name', 'not-a-blob')
  sizes.forEach((size, i) => form.append(`file${i}`, new Blob([new Uint8Array(size)])))
  return form
}

test('payload size counts blobs and ignores plain fields', () => {
  assert.equal(uploadPayloadBytes(formDataWith()), 0)
  assert.equal(uploadPayloadBytes(formDataWith(1024)), 1024)
  assert.equal(uploadPayloadBytes(formDataWith(1024, 2048)), 3072)
})

test('non-FormData payloads contribute no bytes', () => {
  assert.equal(uploadPayloadBytes({ file: 'x' }), 0)
  assert.equal(uploadPayloadBytes(undefined), 0)
})

test('small uploads still get the floor', () => {
  assert.equal(uploadTimeoutMs(formDataWith(1024)), UPLOAD_TIMEOUT_FLOOR_MS)
})

test('large uploads scale past the floor', () => {
  // 100MB at the budgeted 10MB/min is 10 minutes — comfortably past the 5min
  // floor, and far past the 30s default that silently aborted these uploads.
  const tenMinutes = 10 * 60 * 1000
  assert.equal(uploadTimeoutMs(formDataWith(100 * 1024 * 1024)), tenMinutes)
  assert.ok(uploadTimeoutMs(formDataWith(200 * 1024 * 1024)) > tenMinutes)
})

test('downloads without a known size get the floor, not the 30s default', () => {
  assert.equal(downloadTimeoutMs(0), DOWNLOAD_TIMEOUT_FLOOR_MS)
  assert.equal(downloadTimeoutMs(Number.NaN), DOWNLOAD_TIMEOUT_FLOOR_MS)
  assert.ok(downloadTimeoutMs(0) > 30_000)
})

test('download budgets scale with size and stop at the ceiling', () => {
  // 500MB at the budgeted 60MB/min is ~8.3 minutes: under the 10min ceiling,
  // so raising the backend cap still fits. 500000ms is the exact budget, but
  // 500 / 60 * 60000 does not land on an integer in binary floating point, and
  // the ceil that keeps `>= budget` turns it into 500001 — assert within 1ms.
  const halfGigabyte = 500 * 1024 * 1024
  assert.ok(Math.abs(downloadTimeoutMs(halfGigabyte) - 500_000) <= 1)
  assert.ok(downloadTimeoutMs(halfGigabyte) <= DOWNLOAD_TIMEOUT_CAP_MS)
  // 5GB would ask for ~83 minutes, far beyond the ceiling.
  assert.equal(downloadTimeoutMs(5 * 1024 * 1024 * 1024), DOWNLOAD_TIMEOUT_CAP_MS)
})

test('timeouts are distinguished from unreachable-server failures', () => {
  assert.equal(isTimeoutError({ code: 'ECONNABORTED', message: 'timeout of 30000ms exceeded' }), true)
  assert.equal(isTimeoutError({ code: 'ETIMEDOUT' }), true)
  assert.equal(isTimeoutError({ message: 'timeout exceeded' }), true)
  assert.equal(isTimeoutError({ code: 'ERR_NETWORK', message: 'Network Error' }), false)
  assert.equal(isTimeoutError(null), false)
})
