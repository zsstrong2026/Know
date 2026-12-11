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
  // custom 为用户自建条目：可改名 / 改内容 / 删除，且不参与 AI 刷新覆盖。
  custom?: boolean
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

// 后端统一返回 { data, success }，这里统一取出 data，
// 否则调用方拿到的 res.domains 恒为 undefined（画像页会误显示“从没生成过”）。
function unwrap<T>(res: any): T {
  return (res?.data ?? res) as T
}

export const getProfile = async () => unwrap<ProfileView>(await get('/api/v1/profile'))
export const getProfileSummary = async () => unwrap<ProfileView>(await get('/api/v1/profile/summary'))

// 证据指向的原文：记忆正文 / 洞察报告摘要 / 待办信息；null 表示来源已不可用。
export interface EvidenceSource {
  title: string
  body: string
  kind?: string
  link?: string
}

export const getEvidenceSource = async (type: string, id: string) =>
  unwrap<EvidenceSource | null>(
    await get(
      `/api/v1/profile/evidence/source?type=${encodeURIComponent(type)}&id=${encodeURIComponent(id)}`,
    ),
  )
export const editFacetValue = (id: string, value: unknown, name?: string) =>
  put(`/api/v1/profile/facets/${encodeURIComponent(id)}`, {
    value: JSON.stringify(value),
    ...(name === undefined ? {} : { name }),
  })

// 新增自定义画像：名称/内容字数由服务端按字符数校验（20 / 200）。
export const createFacet = async (domain: string, name: string, value: string) =>
  unwrap<ProfileFacet>(await post('/api/v1/profile/facets', { domain, name, value }))

// 自定义条目的字数上限，与后端 types.ProfileCustom* 保持一致。
export const CUSTOM_NAME_MAX = 20
export const CUSTOM_VALUE_MAX = 200
export const confirmFacet = (id: string) =>
  post(`/api/v1/profile/facets/${encodeURIComponent(id)}/confirm`, {})
export const rejectFacet = (id: string) =>
  post(`/api/v1/profile/facets/${encodeURIComponent(id)}/reject`, {})
export const forgetFacet = (id: string) =>
  del(`/api/v1/profile/facets/${encodeURIComponent(id)}`)
export const refreshProfile = () => post<{ queued: boolean }>('/api/v1/profile/refresh', {})
