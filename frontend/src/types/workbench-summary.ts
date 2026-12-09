/**
 * 墨匣「总结」类型：与后端 types/workbench_summary.go 一一对应。
 *
 * 方案是可复用配置；记录是不可变快照，列表不返回 content。
 */

export type SummaryTemplateSource = 'builtin' | 'user'
export type SummaryDateField = 'updated_at' | 'created_at'
export type SummaryRange = 'day' | 'week' | 'month'
export type SummaryTagMode = 'any' | 'all'
export type SummaryRunStatus = 'running' | 'done' | 'partial' | 'cancelled' | 'failed'

export interface SummaryPlan {
  id: string
  name: string
  template_source: SummaryTemplateSource
  template_id: string | null
  template_name: string
  template_text: string
  date_field: SummaryDateField
  default_range: SummaryRange
  tag_mode: SummaryTagMode
  tag_ids: string[]
  instruction: string
  output_language: string
  model_id: string
  created_at: string
  updated_at: string
  /** 引用的用户模板已删除或正文为空，需要先修复方案 */
  template_missing: boolean
}

export interface SummaryPlanPayload {
  name: string
  template_source: SummaryTemplateSource
  template_id?: string
  template_name?: string
  template_text?: string
  date_field: SummaryDateField
  default_range: SummaryRange
  tag_mode: SummaryTagMode
  tag_ids: string[]
  instruction: string
  output_language: string
  model_id: string
}

export interface SummaryPreviewItem {
  id: string
  title: string
  chars: number
  updated_at: string
  created_at: string
  tag_names: string[]
}

export interface SummaryPreviewResult {
  items: SummaryPreviewItem[]
  total: number
  usable: number
  skipped: number
  total_chars: number
  truncated: boolean
  excluded_by_tag: number
  date_field: SummaryDateField
  range_start: string
  range_end: string
  timezone: string
}

export interface SummaryPreviewPayload {
  plan_id: string
  date_field: SummaryDateField
  from: string
  to: string
  timezone: string
  /** 本次预览临时覆盖的标签条件；不传则用方案默认 */
  tag_ids?: string[]
  tag_mode?: SummaryTagMode
  /** true 表示把带「总结」标签的产物也纳入 */
  include_summary_tag?: boolean
}

export interface SummaryRunPayload extends SummaryPreviewPayload {
  title?: string
  item_ids: string[]
}

export interface SummaryRunSummary {
  id: string
  plan_id: string | null
  plan_name: string
  title: string
  status: SummaryRunStatus
  message: string
  error: string
  date_field: SummaryDateField
  range_start: string
  range_end: string
  docs_total: number
  docs_used: number
  model_id: string
  created_at: string
  finished_at: string | null
}

export interface SummaryRun extends SummaryRunSummary {
  content: string
}

export interface SummaryProgress {
  stage: 'compress' | 'summarize'
  done: number
  total: number
  docs_total: number
  docs_used?: number
  message: string
}
