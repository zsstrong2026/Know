/**
 * 用户画像 HTTP 客户端。
 *
 * 与 Task 9 的 handler 一一对应（`internal/handler/user_profile.go`）：
 *   - GET    /profile                        本人完整画像（按域分组）
 *   - GET    /profile/summary                概览摘要卡（每域 Top 3）
 *   - PUT    /profile/facets/:id             用户手改一条 value
 *   - POST   /profile/facets/:id/confirm     确认 pending
 *   - POST   /profile/facets/:id/reject      拒绝 pending
 *   - DELETE /profile/facets/:id             遗忘
 *   - POST   /profile/refresh                手动触发刷新（异步）
 *
 * owner 由服务端从 JWT 取，这里绝不传。
 */
import { get, post, put, del } from '@/utils/request'

export interface ProfileEvidence {
  type: 'memory' | 'insight' | 'behavior' | string
  id: string
  topic?: string
  theme?: string
  kind?: string
  ref?: string
  at: string
}

export interface ProfileFacet {
  id: string
  key: string
  name: string
  // value 形态随 facet 不同（text→字符串 / list→数组 / struct→对象）。
  value: unknown
  confidence: number
  status: 'active' | 'pending'
  unconfirmed?: boolean
  evidence: ProfileEvidence[]
  updated_from: string
}

export interface ProfileDomain {
  domain: 'person' | 'work' | 'resource'
  items: ProfileFacet[]
}

export interface ProfileView {
  updated_at: string | null
  domains: ProfileDomain[]
  pending_count: number
}

export const getProfile = () => get<ProfileView>('/api/v1/profile')
export const getProfileSummary = () => get<ProfileView>('/api/v1/profile/summary')
export const editFacetValue = (id: string, value: unknown) =>
  put(`/api/v1/profile/facets/${encodeURIComponent(id)}`, { value: JSON.stringify(value) })
export const confirmFacet = (id: string) =>
  post(`/api/v1/profile/facets/${encodeURIComponent(id)}/confirm`, {})
export const rejectFacet = (id: string) =>
  post(`/api/v1/profile/facets/${encodeURIComponent(id)}/reject`, {})
export const forgetFacet = (id: string) =>
  del(`/api/v1/profile/facets/${encodeURIComponent(id)}`)
export const refreshProfile = () => post<{ queued: boolean }>('/api/v1/profile/refresh', {})
