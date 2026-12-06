import { post, del } from '@/utils/request'

// Web-side IM account binding entry points. Both endpoints act on the
// caller's own identity; the server derives (tenant, user) from the auth
// context, so no identifiers are sent.

export interface BindingCodeResponse {
  /** One-time plaintext code — returned once, only the hash is persisted. */
  code: string
  /** RFC 3339 expiry timestamp (default TTL: 10 minutes). */
  expires_at: string
}

export interface RevokeBindingResponse {
  /** How many active bindings were closed by the call. */
  revoked: number
}

export const requestIMBindingCode = () =>
  post<BindingCodeResponse>('/api/v1/user/im-binding/code', {})

export const revokeIMBinding = () =>
  del<RevokeBindingResponse>('/api/v1/user/im-binding')
