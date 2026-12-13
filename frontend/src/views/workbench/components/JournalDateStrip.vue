<template>
  <!-- 七日条：日期选择器，不是周视图（§9.13.2） -->
  <nav class="date-strip" :aria-label="$t('workbench.journals.dateNav')">
    <button class="strip-arrow" type="button" :aria-label="$t('workbench.journals.prevWeek')" @click="emit('step', -7)">
      <t-icon name="chevron-left" size="15px" />
    </button>
    <div class="strip-days">
      <button
        v-for="cell in cells"
        :key="cell.date"
        class="strip-day"
        :class="{ 'is-selected': cell.date === selectedDate, 'is-today': cell.date === today }"
        type="button"
        :aria-pressed="cell.date === selectedDate"
        :aria-current="cell.date === today ? 'date' : undefined"
        :aria-label="cell.ariaLabel"
        :title="cell.ariaLabel"
        @click="emit('select', cell.date)"
      >
        <span class="sd-week">{{ cell.weekLabel }}</span>
        <b class="sd-num">{{ cell.day }}</b>
        <span v-if="cell.dots.length" class="sd-dots" aria-hidden="true">
          <i v-for="(dot, index) in cell.dots" :key="index" :class="`is-${dot}`" />
        </span>
      </button>
    </div>
    <button class="strip-arrow" type="button" :aria-label="$t('workbench.journals.nextWeek')" @click="emit('step', 7)">
      <t-icon name="chevron-right" size="15px" />
    </button>
    <span class="strip-divider" aria-hidden="true" />
    <button class="strip-today" type="button" @click="emit('select', today)">
      {{ $t('workbench.journals.today') }}
    </button>
  </nav>
</template>

<script setup lang="ts">
/**
 * Journals 顶部七日导航。
 *
 * 只消费 YYYY-MM-DD，日期运算全部在 date-only.ts 里完成；
 * 状态点最多 2 个，取当天最严重的两个，其余在 aria/tooltip 汇总。
 */
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { todayISO, weekDays } from '@/workbench/journals/date-only'
import { dotLayout, groupByDate, statusCounts } from '@/workbench/journals/month-cells'
import type { ArchiveStatus, WorkbenchJournalEntry } from '@/types/workbench'

const props = defineProps<{
  selectedDate: string
  entries: WorkbenchJournalEntry[]
}>()

const emit = defineEmits<{
  select: [date: string]
  /** ±7 天；保留星期位置 */
  step: [delta: number]
}>()

const { t, locale } = useI18n()
const today = todayISO()

const WEEK_LABELS = ['sun', 'mon', 'tue', 'wed', 'thu', 'fri', 'sat'] as const

const grouped = computed(() => groupByDate(props.entries))

/** 星期文案按当前语言渲染，避免硬编码中文。 */
function weekdayLabel(date: string): string {
  const index = new Date(`${date}T00:00:00Z`).getUTCDay()
  return t(`workbench.journals.weekday.${WEEK_LABELS[index]}`)
}

/** aria-label 必须同时给出日期、条数与各状态计数，不能只靠颜色（§9.13.2）。 */
function ariaLabel(date: string, rows: WorkbenchJournalEntry[]): string {
  const head = `${t('workbench.journals.dateLabel', {
    month: Number(date.slice(5, 7)),
    day: Number(date.slice(8, 10)),
  })} · ${weekdayLabel(date)}`
  if (rows.length === 0) return head
  const counts = statusCounts(rows)
  const parts = (Object.entries(counts) as Array<[ArchiveStatus, number]>)
    .filter(([status, count]) => count > 0 && status !== 'source_deleted')
    .map(([status, count]) => `${t(`workbench.archive.status.${status}`)} ${count}`)
  return `${head} · ${t('workbench.journals.itemCount', { count: rows.length })}: ${parts.join(', ')}`
}

const cells = computed(() => {
  // 显式读取 locale：t() 不是响应式依赖，切换语言时必须重算星期与 aria 文案
  void locale.value
  return weekDays(props.selectedDate).map((date) => {
    const rows = grouped.value.get(date) ?? []
    const layout = dotLayout(rows, 2)
    return {
      date,
      day: Number(date.slice(8, 10)),
      weekLabel: weekdayLabel(date),
      dots: layout.dots,
      ariaLabel: ariaLabel(date, rows),
    }
  })
})
</script>

<style lang="less" scoped>
/* 七日条：一张细边的纸卡，选中日只用苔绿浅底 + 底部短线，不做整块填充 */
.date-strip {
  flex: none;
  display: flex;
  align-items: stretch;
  gap: var(--app-space-1);
  padding: 6px;
  margin-bottom: var(--app-space-4);
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-card);
}

.strip-days {
  flex: 1;
  min-width: 0;
  display: grid;
  grid-template-columns: repeat(7, minmax(0, 1fr));
  gap: var(--app-space-1);
}

.strip-day {
  position: relative;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 2px;
  padding: 7px 0;
  border: 1px solid transparent;
  border-radius: var(--app-radius-sm);
  color: var(--sop-muted);
  transition:
    background var(--app-motion-fast) ease,
    border-color var(--app-motion-fast) ease;

  &:hover {
    background: var(--sop-surface-soft);
  }

  &.is-today {
    color: var(--sop-moss);

    .sd-num,
    .sd-week {
      color: var(--sop-moss);
    }
  }

  &.is-selected {
    background: var(--sop-moss-tint);
    border-color: color-mix(in srgb, var(--sop-moss) 22%, transparent);
    color: var(--sop-moss);

    .sd-num,
    .sd-week {
      color: var(--sop-moss);
    }

    /* 选中日底部一段 12px 短线，作为不依赖底色的第二重提示 */
    &::after {
      content: '';
      position: absolute;
      left: 50%;
      bottom: 2px;
      width: 12px;
      height: 2px;
      margin-left: -6px;
      border-radius: var(--app-radius-xs);
      background: var(--sop-moss);
    }
  }
}

.sd-week {
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.1em;
  color: var(--sop-muted);
}

.sd-num {
  font-family: var(--sop-mono);
  font-size: var(--app-text-lg);
  font-weight: 500;
  line-height: 1.1;
  font-variant-numeric: tabular-nums;
  color: var(--sop-ink-2);
}

.sd-dots {
  position: absolute;
  bottom: 3px;
  left: 50%;
  display: flex;
  gap: 2px;
  transform: translateX(-50%);

  i {
    width: 3px;
    height: 3px;
    border-radius: var(--app-radius-pill);
  }
}

.sd-dots i.is-active { background: var(--sop-moss); }
.sd-dots i.is-processing { background: var(--sop-blue); }
.sd-dots i.is-stale { background: var(--sop-amber); }
.sd-dots i.is-partial { background: var(--sop-red); }
.sd-dots i.is-none { background: var(--sop-line-2); }
.sd-dots i.is-deleted { background: var(--sop-muted); opacity: 0.55; }

.strip-arrow {
  width: 30px;
  flex: none;
  display: grid;
  place-items: center;
  border-radius: var(--app-radius-sm);
  color: var(--sop-muted);

  &:hover {
    background: var(--sop-surface-soft);
    color: var(--sop-ink);
  }
}

.strip-divider {
  width: 1px;
  margin: 6px 4px;
  background: var(--sop-line);
}

.strip-today {
  flex: none;
  padding: 0 var(--app-space-3);
  border: 1px solid var(--sop-line-2);
  border-radius: var(--app-radius-sm);
  font-size: var(--app-text-xs);
  color: var(--sop-ink-2);
  white-space: nowrap;

  &:hover {
    border-color: color-mix(in srgb, var(--sop-moss) 45%, transparent);
    color: var(--sop-moss);
  }
}
</style>
