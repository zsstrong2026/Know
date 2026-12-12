import type { SopItemScheduleInput } from '@/api/sop';
import { wallClockToISO, zonedWallClock } from '@/utils/automationSchedule';

/**
 * 定时频率的共用纯函数：定时事项页（SopScheduleTab）与事项页的「加入定时」抽屉共用。
 * 这里只保留纯计算，i18n 的 t 与星期文案由调用方显式注入，避免依赖任何组件内状态。
 */

export const DEFAULT_TZ = 'Asia/Shanghai';

/** 抽屉里的频率形态：7 个 chip，最终都映射成后端的 cron / once 两种 mode */
export type FreqKind = 'daily' | 'weekdays' | 'weekly' | 'monthly' | 'hourly' | 'once' | 'custom';
export type FreqFilter = '' | FreqKind | 'interval';

export const FREQ_CHIPS: Array<{ key: FreqKind; labelKey: string }> = [
  { key: 'daily', labelKey: 'sop.sched.chipDaily' },
  { key: 'weekdays', labelKey: 'sop.sched.chipWeekdays' },
  { key: 'weekly', labelKey: 'sop.sched.chipWeekly' },
  { key: 'monthly', labelKey: 'sop.sched.chipMonthly' },
  { key: 'hourly', labelKey: 'sop.sched.chipHourly' },
  { key: 'once', labelKey: 'sop.sched.chipOnce' },
  { key: 'custom', labelKey: 'sop.sched.chipCustom' },
];

/** 后端固定档位 → 展示文案（固定档位只有这 5 个） */
export const INTERVAL_LABEL_KEYS: Record<string, string> = {
  '15m': 'sop.sched.freqInterval15m',
  '30m': 'sop.sched.freqInterval30m',
  hourly: 'sop.sched.freqIntervalHourly',
  daily9: 'sop.sched.freqIntervalDaily9',
  weekly1: 'sop.sched.freqIntervalWeekly1',
};

/** 周日=0（后端 cron 的 D 位），按原型顺序「一…日」排列 */
export const DOW_ORDER = [1, 2, 3, 4, 5, 6, 0];

export const TIMEZONES = [
  { value: 'Asia/Shanghai', label: 'Asia/Shanghai (UTC+8)' },
  { value: 'UTC', label: 'UTC' },
];

export interface ScheduleForm {
  kind: FreqKind;
  time: string;
  weekday: number;
  monthDay: number;
  minute: number;
  onceDay: string;
  onceTime: string;
  cron: string;
  timezone: string;
  owner: string;
}

/** 定时属性行的最小形状：定时事项行与批量触发配置都能套用同一套频率文案 */
export interface ScheduleLike {
  schedule_mode: string;
  schedule_interval_key: string;
  schedule_cron: string;
  schedule_timezone: string;
  schedule_once_at: string | null;
}

/** vue-i18n 的 t 的最小子集，避免把 Composer 类型耦合进纯函数 */
export type ScheduleTranslator = (key: string, named?: Record<string, any>) => string;

export function createScheduleForm(): ScheduleForm {
  return {
    kind: 'daily',
    time: '09:00',
    weekday: 1,
    monthDay: 1,
    minute: 0,
    onceDay: '',
    onceTime: '09:00',
    cron: '0 9 * * *',
    timezone: DEFAULT_TZ,
    owner: '',
  };
}

// ---- 频率 ↔ cron 转换 ----

export const pad2 = (value: number) => String(value).padStart(2, '0');

/** 取 HH:mm 的时、分；非法返回 null */
export function splitClock(value: string): [number, number] | null {
  const match = /^(\d{1,2}):(\d{2})$/.exec(value || '');
  if (!match) return null;
  const hour = Number(match[1]);
  const minute = Number(match[2]);
  if (hour > 23 || minute > 59) return null;
  return [hour, minute];
}

/**
 * 抽屉表单 → 后端入参。
 * 后端只认 interval / cron / once 三种 mode：常见频率统一落成 5 段 cron，仅一次落 once。
 */
export function buildScheduleInput(source: ScheduleForm): SopItemScheduleInput | null {
  if (source.kind === 'once') {
    const clock = splitClock(source.onceTime);
    if (!/^\d{4}-\d{2}-\d{2}$/.test(source.onceDay || '') || !clock) return null;
    const onceAt = onceAtRFC3339(source.onceDay, source.onceTime, source.timezone);
    if (!onceAt) return null;
    return { mode: 'once', once_at: onceAt, timezone: source.timezone, owner: source.owner.trim() };
  }
  if (source.kind === 'hourly') {
    if (source.minute < 0 || source.minute > 59) return null;
    return { mode: 'cron', cron: `${source.minute} * * * *`, timezone: source.timezone, owner: source.owner.trim() };
  }
  if (source.kind === 'custom') {
    // 自定义 cron 只做 5 段的基础校验，真正合法性由后端校验
    const fields = (source.cron || '').trim().split(/\s+/);
    if (fields.length !== 5) return null;
    return { mode: 'cron', cron: fields.join(' '), timezone: source.timezone, owner: source.owner.trim() };
  }
  const clock = splitClock(source.time);
  if (!clock) return null;
  const [hour, minute] = clock;
  let cron = '';
  if (source.kind === 'daily') cron = `${minute} ${hour} * * *`;
  else if (source.kind === 'weekdays') cron = `${minute} ${hour} * * 1-5`;
  else if (source.kind === 'weekly') cron = `${minute} ${hour} * * ${source.weekday}`;
  else cron = `${minute} ${hour} ${source.monthDay} * *`;
  return { mode: 'cron', cron, timezone: source.timezone, owner: source.owner.trim() };
}

/** 仅一次的墙上时间 → RFC3339（带该时区偏移，例如 2026-12-20T09:00:00+08:00） */
export function onceAtRFC3339(day: string, time: string, timeZone: string): string {
  const utc = wallClockToISO(`${day} ${time}`, timeZone);
  if (!utc) return '';
  return `${day}T${time}:00${zoneOffsetLabel(new Date(utc), timeZone)}`;
}

/** 偏移标签：'GMT+08:00' → '+08:00'，UTC 不带偏移时补 '+00:00' */
export function zoneOffsetLabel(date: Date, timeZone: string): string {
  const parts = new Intl.DateTimeFormat('en-US', { timeZone, timeZoneName: 'longOffset' }).formatToParts(date);
  const name = parts.find((part) => part.type === 'timeZoneName')?.value || 'GMT';
  const offset = name.replace('GMT', '');
  return offset || '+00:00';
}

/**
 * cron → 抽屉表单（编辑时回填）。
 * 只识别本页能产出的五种常见形态，识别不了就落到「自定义 cron」，保证内容不丢。
 * 入参改为显式传入 form，调用方传 ref 的 .value 即可保持原有语义。
 */
export function applyCron(form: ScheduleForm, cron: string): void {
  const fields = (cron || '').trim().split(/\s+/);
  if (fields.length !== 5) {
    form.kind = 'custom';
    form.cron = cron || '';
    return;
  }
  const [min, hour, dom, mon, dow] = fields;
  const isNum = (v: string) => /^\d{1,2}$/.test(v);
  if (min === '*' || hour === '*') {
    form.kind = 'custom';
    form.cron = fields.join(' ');
    return;
  }
  if (!isNum(min) || !isNum(hour) || mon !== '*') {
    form.kind = 'custom';
    form.cron = fields.join(' ');
    return;
  }
  const time = `${pad2(Number(hour))}:${pad2(Number(min))}`;
  if (dom === '*' && dow === '1-5') {
    form.kind = 'weekdays';
    form.time = time;
  } else if (dom === '*' && isNum(dow)) {
    form.kind = 'weekly';
    form.weekday = Number(dow) % 7;
    form.time = time;
  } else if (dom === '*' && dow === '*') {
    form.kind = 'daily';
    form.time = time;
  } else if (isNum(dom) && dow === '*') {
    form.kind = 'monthly';
    form.monthDay = Math.min(31, Math.max(1, Number(dom)));
    form.time = time;
  } else {
    form.kind = 'custom';
    form.cron = fields.join(' ');
  }
}

/** 频率列的反向展示：mode=once 走 once，interval 走固定档位文案，cron 能识别就翻译成中文说法 */
export function freqText(row: ScheduleLike, t: ScheduleTranslator, dowLabel: (day: number) => string): string {
  if (row.schedule_mode === 'once') {
    const local = row.schedule_once_at ? zonedWallClock(row.schedule_once_at, row.schedule_timezone || DEFAULT_TZ) : '';
    return t('sop.sched.freqOnceAt', { at: local ? local.slice(5, 16).replace('T', ' ') : '—' });
  }
  if (row.schedule_mode === 'interval') {
    const labelKey = INTERVAL_LABEL_KEYS[row.schedule_interval_key || ''];
    return labelKey ? t(labelKey) : t('sop.sched.freqCustomAt', { cron: row.schedule_interval_key || '—' });
  }
  if (row.schedule_mode === 'cron') {
    const fields = (row.schedule_cron || '').trim().split(/\s+/);
    if (fields.length === 5) {
      const [min, hour, dom, mon, dow] = fields;
      const isNum = (v: string) => /^\d{1,2}$/.test(v);
      if (min !== '*' && hour === '*') return t('sop.sched.freqHourlyAt', { minute: min });
      if (isNum(min) && isNum(hour) && mon === '*') {
        const time = `${pad2(Number(hour))}:${pad2(Number(min))}`;
        if (dom === '*' && dow === '1-5') return t('sop.sched.freqWeekdaysAt', { time });
        if (dom === '*' && isNum(dow)) return t('sop.sched.freqWeeklyAt', { day: dowLabel(Number(dow) % 7), time });
        if (dom === '*' && dow === '*') return t('sop.sched.freqDailyAt', { time });
        if (isNum(dom) && dow === '*') return t('sop.sched.freqMonthlyAt', { day: Number(dom), time });
      }
    }
    return t('sop.sched.freqCustomAt', { cron: row.schedule_cron || '—' });
  }
  return '—';
}

/** 频率形态归类（筛选用）：识别不了的 cron 一律归到 custom */
export function freqKindOf(row: ScheduleLike): FreqFilter {
  if (row.schedule_mode === 'interval') return 'interval';
  if (row.schedule_mode === 'once') return 'once';
  const fields = (row.schedule_cron || '').trim().split(/\s+/);
  if (fields.length !== 5) return 'custom';
  const [min, hour, dom, mon, dow] = fields;
  const isNum = (v: string) => /^\d{1,2}$/.test(v);
  if (min !== '*' && hour === '*') return 'hourly';
  if (isNum(min) && isNum(hour) && mon === '*') {
    if (dom === '*' && dow === '1-5') return 'weekdays';
    if (dom === '*' && isNum(dow)) return 'weekly';
    if (dom === '*' && dow === '*') return 'daily';
    if (isNum(dom) && dow === '*') return 'monthly';
  }
  return 'custom';
}
