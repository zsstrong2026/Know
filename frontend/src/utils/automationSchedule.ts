import type { Automation, AutomationTrigger } from '@/api/automation'

// The editor offers a few schedule shapes and falls back to a raw cron
// expression for anything else. Cron here is the server's five-field form,
// minute first, evaluated in the trigger's timezone.

/** An elapsed one-shot schedule has no future occurrence to resume. */
export function hasEndedOnceSchedule(automation: Pick<Automation, 'enabled' | 'trigger'>, now = Date.now()): boolean {
  return !automation.enabled && automation.trigger.type === 'once'
    && Date.parse(automation.trigger.at || '') <= now
}

export type ScheduleKind = 'hourly' | 'daily' | 'weekdays' | 'weekly' | 'monthly' | 'once' | 'custom'

export interface ScheduleForm {
  kind: ScheduleKind
  minute: number
  hour: number
  /** Days of the week for weekly, 0 = Sunday. */
  days: number[]
  /** Day of the month for monthly. */
  day: number
  /** Wall-clock time of a once trigger in the timezone, "YYYY-MM-DD HH:mm". */
  at: string
  /** Retain seconds and the original occurrence of a repeated local time when editing. */
  originalOnce?: { at: string; timezone: string } | null
  /** Expression of a custom trigger. */
  expr: string
}

export function defaultScheduleForm(): ScheduleForm {
  return { kind: 'daily', minute: 0, hour: 9, days: [1], day: 1, at: '', originalOnce: null, expr: '' }
}

export function browserTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
  } catch {
    return 'UTC'
  }
}

export function timezoneOptions(current?: string): string[] {
  let zones: string[] = []
  try {
    zones = (Intl as unknown as { supportedValuesOf?: (key: string) => string[] }).supportedValuesOf?.('timeZone') ?? []
  } catch {
    zones = []
  }
  const set = new Set(zones.length ? zones : ['UTC', 'Asia/Shanghai', 'America/New_York', 'Europe/London'])
  set.add('UTC')
  if (current) set.add(current)
  return [...set]
}

const NUM = /^\d{1,2}$/

function num(field: string, min: number, max: number): number | null {
  if (!NUM.test(field)) return null
  const n = Number(field)
  return n >= min && n <= max ? n : null
}

/** Read a trigger back into the editor; anything the presets cannot express is custom. */
export function scheduleFormFromTrigger(trigger: AutomationTrigger | undefined): ScheduleForm {
  const form = defaultScheduleForm()
  if (!trigger) return form
  if (trigger.type === 'once') {
    form.kind = 'once'
    form.at = trigger.at ? zonedWallClock(trigger.at, trigger.timezone) : ''
    if (trigger.at && form.at) {
      form.originalOnce = { at: trigger.at, timezone: trigger.timezone || 'UTC' }
    }
    return form
  }
  const expr = (trigger.expr || '').trim()
  form.expr = expr
  form.kind = 'custom'
  const f = expr.split(/\s+/)
  if (f.length !== 5) return form
  const [mi, h, dom, mon, dow] = f
  const minute = num(mi, 0, 59)
  if (minute === null || mon !== '*') return form
  if (h === '*' && dom === '*' && dow === '*') {
    return { ...form, kind: 'hourly', minute }
  }
  const hour = num(h, 0, 23)
  if (hour === null) return form
  if (dom === '*' && dow === '*') return { ...form, kind: 'daily', minute, hour }
  if (dom === '*' && dow === '1-5') return { ...form, kind: 'weekdays', minute, hour }
  if (dom === '*' && /^[0-6](,[0-6])*$/.test(dow)) {
    const days = [...new Set(dow.split(',').map(Number))].sort((a, b) => a - b)
    return { ...form, kind: 'weekly', minute, hour, days }
  }
  const day = num(dom, 1, 31)
  if (day !== null && dow === '*') return { ...form, kind: 'monthly', minute, hour, day }
  return form
}

/** The trigger the editor describes, or null while it is incomplete. */
export function triggerFromScheduleForm(form: ScheduleForm, timezone: string): AutomationTrigger | null {
  const tz = timezone || 'UTC'
  const m = form.minute
  const h = form.hour
  let expr = ''
  switch (form.kind) {
    case 'hourly':
      expr = `${m} * * * *`
      break
    case 'daily':
      expr = `${m} ${h} * * *`
      break
    case 'weekdays':
      expr = `${m} ${h} * * 1-5`
      break
    case 'weekly':
      if (!form.days.length) return null
      expr = `${m} ${h} * * ${[...new Set(form.days)].sort((a, b) => a - b).join(',')}`
      break
    case 'monthly':
      expr = `${m} ${h} ${form.day} * *`
      break
    case 'custom':
      expr = form.expr.trim()
      if (!expr) return null
      break
    case 'once': {
      const original = form.originalOnce
      if (original && original.timezone === tz && form.at
        && zonedWallClock(original.at, tz) === form.at) {
        return { type: 'once', at: original.at, timezone: tz }
      }
      const at = wallClockToISO(form.at, tz)
      return at ? { type: 'once', at, timezone: tz } : null
    }
  }
  return { type: 'cron', expr, timezone: tz }
}

function zoneParts(date: Date, timeZone: string) {
  const parts = new Intl.DateTimeFormat('en-US', {
    timeZone,
    hourCycle: 'h23',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  }).formatToParts(date)
  const get = (type: string) => Number(parts.find((p) => p.type === type)?.value ?? 0)
  return { y: get('year'), mo: get('month'), d: get('day'), h: get('hour') % 24, mi: get('minute'), s: get('second') }
}

function offsetMs(date: Date, timeZone: string): number {
  const p = zoneParts(date, timeZone)
  return Date.UTC(p.y, p.mo - 1, p.d, p.h, p.mi, p.s) - Math.floor(date.getTime() / 1000) * 1000
}

const WALL = /^(\d{4})-(\d{2})-(\d{2})[ T](\d{2}):(\d{2})$/

/** RFC 3339 instant of wall-clock time local in timeZone, or '' if local is malformed. */
export function wallClockToISO(local: string, timeZone: string): string {
  const match = WALL.exec(local || '')
  if (!match) return ''
  const [, y, mo, d, h, mi] = match.map(Number)
  const guess = Date.UTC(y, mo - 1, d, h, mi)
  try {
    let t = guess - offsetMs(new Date(guess), timeZone)
    // A second pass settles instants near a daylight-saving change.
    t = guess - offsetMs(new Date(t), timeZone)
    const date = new Date(t)
    const p = zoneParts(date, timeZone)
    // Date.UTC normalizes invalid fields, and offset iteration can land on a
    // different local time inside a DST gap. Never schedule that other time.
    if (p.y !== y || p.mo !== mo || p.d !== d || p.h !== h || p.mi !== mi || p.s !== 0) return ''
    return date.toISOString()
  } catch {
    return ''
  }
}

/** Wall-clock "YYYY-MM-DD HH:mm" of iso in timeZone. */
export function zonedWallClock(iso: string, timeZone?: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  let p: ReturnType<typeof zoneParts>
  try {
    p = zoneParts(date, timeZone || 'UTC')
  } catch (error) {
    if (error instanceof RangeError) return ''
    throw error
  }
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${p.y}-${pad(p.mo)}-${pad(p.d)} ${pad(p.h)}:${pad(p.mi)}`
}

/** iso as a medium date and short time in timeZone. */
export function formatInZone(iso: string | null | undefined, timeZone: string | undefined, locale: string): string {
  if (!iso) return ''
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  try {
    return new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short', timeZone: timeZone || 'UTC' })
      .format(date)
  } catch {
    return date.toLocaleString(locale)
  }
}

export function weekdayName(day: number, locale: string): string {
  // 2023-01-01 was a Sunday.
  return new Intl.DateTimeFormat(locale, { weekday: 'short', timeZone: 'UTC' }).format(new Date(Date.UTC(2023, 0, 1 + day)))
}

// --- 数据源同步频率 ---
// 数据源的调度表达式固定为 6 段（秒在最前），时区以 "CRON_TZ=<zone> " 前缀编码，
// 空串表示「不自动同步（仅手动）」。与自动化的 5 段 + 独立 timezone 字段不同，
// 所以这里单独一套 form；预览时把表达式与时区拆开再复用自动化的无状态预览接口。

export type DataSourceScheduleKind = 'none' | 'hourly' | 'daily' | 'weekdays' | 'weekly' | 'monthly' | 'custom'

export interface DataSourceScheduleForm {
  kind: DataSourceScheduleKind
  minute: number
  hour: number
  /** 每周选中的星期几，0 = 周日。 */
  days: number[]
  /** 每月选中的日期。 */
  day: number
  /** 自定义表达式的原文（可能是 5 段，也可能是 6 段）。 */
  expr: string
  /** 浏览器时区，保存时编码进 CRON_TZ 前缀。 */
  timezone: string
}

export function defaultDataSourceScheduleForm(timezone = browserTimezone()): DataSourceScheduleForm {
  return { kind: 'daily', minute: 0, hour: 9, days: [1], day: 1, expr: '', timezone }
}

const CRON_TZ_PREFIX = /^CRON_TZ=(\S+)\s+([\s\S]+)$/

/** 拆出 CRON_TZ 前缀；未带前缀时 timezone 为空串（后端按服务器时区执行）。 */
export function splitDataSourceCron(cron: string): { expr: string; timezone: string } {
  const raw = (cron || '').trim()
  const match = CRON_TZ_PREFIX.exec(raw)
  if (!match) return { expr: raw, timezone: '' }
  return { expr: match[2].trim(), timezone: match[1] }
}

/** 5 段自动补秒 0；其它段数原样返回，交给后端校验报错。 */
export function normalizeCronExpr(expr: string): string {
  const fields = (expr || '').trim().split(/\s+/).filter(Boolean)
  if (fields.length === 5) return ['0', ...fields].join(' ')
  return fields.join(' ')
}

/** 读回数据源 cron；预置形状无法表达的一律落到 custom。 */
export function dataSourceScheduleFormFromCron(cron: string): DataSourceScheduleForm {
  const { expr, timezone } = splitDataSourceCron(cron)
  const form = defaultDataSourceScheduleForm(timezone || browserTimezone())
  form.expr = expr
  if (!expr) return { ...form, kind: 'none', expr: '' }
  form.kind = 'custom'
  const fields = normalizeCronExpr(expr).split(' ')
  if (fields.length !== 6) return form
  const [sec, mi, h, dom, mon, dow] = fields
  // 预置形状都按「整分钟」触发，秒非 0 或月份受限时只能保留为自定义。
  if (sec !== '0' || mon !== '*') return form
  const minute = num(mi, 0, 59)
  if (minute === null) return form
  if (h === '*' && dom === '*' && dow === '*') return { ...form, kind: 'hourly', minute }
  const hour = num(h, 0, 23)
  if (hour === null) return form
  if (dom === '*' && dow === '*') return { ...form, kind: 'daily', minute, hour }
  if (dom === '*' && dow === '1-5') return { ...form, kind: 'weekdays', minute, hour }
  if (dom === '*' && /^[0-6](,[0-6])*$/.test(dow)) {
    const days = [...new Set(dow.split(',').map(Number))].sort((a, b) => a - b)
    return { ...form, kind: 'weekly', minute, hour, days }
  }
  const day = num(dom, 1, 31)
  if (day !== null && dow === '*') return { ...form, kind: 'monthly', minute, hour, day }
  return form
}

/** 把编辑器表单写成数据源 cron（6 段 + 可选 CRON_TZ 前缀）；空串表示仅手动同步。 */
export function dataSourceCronFromScheduleForm(form: DataSourceScheduleForm): string {
  if (form.kind === 'none') return ''
  const m = form.minute
  const h = form.hour
  let expr = ''
  switch (form.kind) {
    case 'hourly':
      expr = `0 ${m} * * * *`
      break
    case 'daily':
      expr = `0 ${m} ${h} * * *`
      break
    case 'weekdays':
      expr = `0 ${m} ${h} * * 1-5`
      break
    case 'weekly':
      // 未选星期几时先返回空串，等用户补齐再落库（避免生成非法表达式）。
      if (!form.days.length) return ''
      expr = `0 ${m} ${h} * * ${[...new Set(form.days)].sort((a, b) => a - b).join(',')}`
      break
    case 'monthly':
      expr = `0 ${m} ${h} ${form.day} * *`
      break
    case 'custom':
      expr = normalizeCronExpr(form.expr)
      if (!expr) return ''
      break
  }
  return form.timezone ? `CRON_TZ=${form.timezone} ${expr}` : expr
}

type Translate = (key: string, params?: Record<string, unknown>) => string

/** A short sentence for when trigger runs, such as "Every day at 09:00". */
export function describeTrigger(trigger: AutomationTrigger, t: Translate, locale: string): string {
  const form = scheduleFormFromTrigger(trigger)
  const time = `${String(form.hour).padStart(2, '0')}:${String(form.minute).padStart(2, '0')}`
  switch (form.kind) {
    case 'hourly':
      return t('automation.schedule.describe.hourly', { minute: String(form.minute).padStart(2, '0') })
    case 'daily':
      return t('automation.schedule.describe.daily', { time })
    case 'weekdays':
      return t('automation.schedule.describe.weekdays', { time })
    case 'weekly':
      return t('automation.schedule.describe.weekly', {
        days: form.days.map((d) => weekdayName(d, locale)).join(', '),
        time,
      })
    case 'monthly':
      return t('automation.schedule.describe.monthly', { day: form.day, time })
    case 'once':
      return t('automation.schedule.describe.once', { at: formatInZone(trigger.at, trigger.timezone, locale) })
    default: {
      const every = /^\*\/(\d+) \* \* \* \*$/.exec(form.expr.trim())
      if (every) return t('automation.schedule.describe.everyMinutes', { n: Number(every[1]) })
      const hours = /^0 \*\/(\d+) \* \* \*$/.exec(form.expr.trim())
      if (hours) return t('automation.schedule.describe.everyHours', { n: Number(hours[1]) })
      return t('automation.schedule.describe.custom', { expr: form.expr })
    }
  }
}
