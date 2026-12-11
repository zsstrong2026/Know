<template>
  <div class="sync-schedule">
    <!-- 频率类型：每天 / 工作日 / 每周 / 每月 / 每小时 / 自定义 cron / 不自动同步 -->
    <div class="sync-schedule__row sync-schedule__row--vertical">
      <div class="sync-schedule__info">
        <label>{{ t('datasource.syncSchedule.frequency') }}</label>
        <p class="desc">{{ t('datasource.syncSchedule.frequencyDesc') }}</p>
      </div>
      <div class="sync-schedule__control">
        <div class="sync-schedule__kinds" role="group" :aria-label="t('datasource.syncSchedule.frequency')">
          <label v-for="kind in KINDS" :key="kind" class="sync-schedule__kind">
            <input v-model="form.kind" type="radio" name="datasource-frequency" :value="kind" />
            <span>{{ t(`datasource.syncSchedule.kinds.${kind}`) }}</span>
          </label>
        </div>
      </div>
    </div>

    <template v-if="form.kind !== 'none'">
      <div v-if="form.kind === 'weekly'" class="sync-schedule__row">
        <div class="sync-schedule__info">
          <label>{{ t('datasource.syncSchedule.weekdays') }}</label>
        </div>
        <div class="sync-schedule__control">
          <t-checkbox-group v-model="form.days">
            <t-checkbox v-for="day in WEEK" :key="day" :value="day">{{ weekdayName(day, locale) }}</t-checkbox>
          </t-checkbox-group>
        </div>
      </div>

      <div v-else-if="form.kind === 'monthly'" class="sync-schedule__row">
        <div class="sync-schedule__info">
          <label>{{ t('datasource.syncSchedule.dayOfMonth') }}</label>
          <p class="desc">{{ t('datasource.syncSchedule.dayOfMonthDesc') }}</p>
        </div>
        <div class="sync-schedule__control">
          <t-input-number v-model="form.day" :min="1" :max="31" theme="column" />
        </div>
      </div>

      <div v-else-if="form.kind === 'hourly'" class="sync-schedule__row">
        <div class="sync-schedule__info">
          <label>{{ t('datasource.syncSchedule.atMinute') }}</label>
          <p class="desc">{{ t('datasource.syncSchedule.atMinuteDesc') }}</p>
        </div>
        <div class="sync-schedule__control">
          <t-input-number v-model="form.minute" :min="0" :max="59" theme="column" />
        </div>
      </div>

      <div v-else-if="form.kind === 'custom'" class="sync-schedule__row">
        <div class="sync-schedule__info">
          <label>{{ t('datasource.syncSchedule.cron') }}</label>
          <p class="desc">{{ t('datasource.syncSchedule.cronDesc') }}</p>
        </div>
        <div class="sync-schedule__control">
          <t-input v-model="form.expr" class="sync-schedule__mono" placeholder="0 0 9 * * *" />
        </div>
      </div>

      <div v-else class="sync-schedule__row">
        <div class="sync-schedule__info">
          <label>{{ t('datasource.syncSchedule.timeOfDay') }}</label>
        </div>
        <div class="sync-schedule__control">
          <t-time-picker v-model="clock" format="HH:mm" :clearable="false" />
        </div>
      </div>

      <div class="sync-schedule__row">
        <div class="sync-schedule__info">
          <label>{{ t('datasource.syncSchedule.timezone') }}</label>
          <p class="desc">{{ t('datasource.syncSchedule.timezoneDesc') }}</p>
        </div>
        <div class="sync-schedule__control">
          <t-select v-model="form.timezone" filterable>
            <t-option v-for="zone in zones" :key="zone" :value="zone" :label="zone" />
          </t-select>
        </div>
      </div>

      <div class="sync-schedule__row sync-schedule__row--vertical">
        <div class="sync-schedule__info">
          <label>{{ t('datasource.syncSchedule.nextRuns') }}</label>
        </div>
        <div class="sync-schedule__control">
          <div class="sync-schedule__preview" :class="{ 'is-error': !!previewError }" aria-live="polite">
            <template v-if="previewError">
              <t-icon name="error-circle" size="16px" /> {{ previewError }}
            </template>
            <ul v-else-if="previewRuns.length" class="sync-schedule__runs">
              <li v-for="run in previewRuns" :key="run">
                <t-icon name="time" size="14px" /> {{ formatInZone(run, form.timezone, locale) }}
              </li>
            </ul>
            <span v-else-if="previewLoading">{{ t('common.loading') }}</span>
            <span v-else class="sync-schedule__muted">{{ t('datasource.syncSchedule.previewEmpty') }}</span>
          </div>
        </div>
      </div>
    </template>

    <p v-else class="sync-schedule__muted sync-schedule__manual">
      {{ t('datasource.syncSchedule.manualHint') }}
    </p>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { validateAutomationTrigger } from '@/api/automation'
import {
  dataSourceCronFromScheduleForm,
  dataSourceScheduleFormFromCron,
  formatInZone,
  normalizeCronExpr,
  splitDataSourceCron,
  timezoneOptions,
  weekdayName,
  type DataSourceScheduleForm,
  type DataSourceScheduleKind,
} from '@/utils/automationSchedule'

const props = defineProps<{ modelValue: string }>()
const emit = defineEmits<{ 'update:modelValue': [value: string] }>()
const { t, locale } = useI18n()

const KINDS: DataSourceScheduleKind[] = ['none', 'hourly', 'daily', 'weekdays', 'weekly', 'monthly', 'custom']
const WEEK = [1, 2, 3, 4, 5, 6, 0]
const zones = timezoneOptions()

const form = ref<DataSourceScheduleForm>(dataSourceScheduleFormFromCron(props.modelValue))

/** 每天/工作日/每周共用的「时:分」控件，与 form.hour / form.minute 双向绑定。 */
const clock = computed({
  get: () => `${String(form.value.hour).padStart(2, '0')}:${String(form.value.minute).padStart(2, '0')}`,
  set: (value: string) => {
    const [h, m] = (value || '').split(':')
    if (!h || !m) return
    form.value.hour = Number(h)
    form.value.minute = Number(m)
  },
})

const cron = computed(() => dataSourceCronFromScheduleForm(form.value))

// 表单 → 外部：只在值真的变化时回写，避免与下面的外部同步互相触发。
watch(cron, (value) => {
  if (value !== props.modelValue) emit('update:modelValue', value)
}, { immediate: true })

// 外部 → 表单：切换编辑对象（换数据源 / 重新打开弹窗）时重建，避免覆盖用户正在编辑的内容。
watch(() => props.modelValue, (value) => {
  if (value !== cron.value) form.value = dataSourceScheduleFormFromCron(value)
})

const previewRuns = ref<string[]>([])
const previewError = ref('')
const previewLoading = ref(false)
let previewSeq = 0

// 预览复用自动化的无状态接口：把 CRON_TZ 前缀拆出来放进 timezone 字段。
async function refreshPreview() {
  const seq = ++previewSeq
  previewRuns.value = []
  previewError.value = ''
  if (form.value.kind === 'none' || !cron.value) {
    previewLoading.value = false
    return
  }
  const { expr, timezone } = splitDataSourceCron(cron.value)
  previewLoading.value = true
  try {
    const resp = await validateAutomationTrigger({
      type: 'cron',
      expr: normalizeCronExpr(expr),
      timezone: timezone || form.value.timezone,
    })
    if (seq !== previewSeq) return
    previewRuns.value = (resp.data?.next_runs || []).slice(0, 3)
  } catch (err) {
    if (seq !== previewSeq) return
    previewError.value = (err as Error)?.message || t('datasource.syncSchedule.previewFailed')
  } finally {
    if (seq === previewSeq) previewLoading.value = false
  }
}

watch(cron, refreshPreview, { immediate: true })
</script>

<style scoped>
.sync-schedule {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.sync-schedule__row {
  display: flex;
  align-items: flex-start;
  gap: 16px;
}

.sync-schedule__row--vertical {
  flex-direction: column;
  gap: 8px;
}

.sync-schedule__info {
  flex: 0 0 168px;
  font-size: 14px;
  color: var(--td-text-color-primary, #1f2329);
}

.sync-schedule__info .desc {
  margin: 4px 0 0;
  font-size: 12px;
  font-weight: 400;
  color: var(--td-text-color-placeholder, #8a8f99);
}

.sync-schedule__control {
  flex: 1;
  min-width: 0;
}

.sync-schedule__kinds {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.sync-schedule__kind {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 12px;
  border: 1px solid var(--td-component-border, #dcdcdc);
  border-radius: 16px;
  font-size: 13px;
  cursor: pointer;
}

.sync-schedule__kind:has(input:checked) {
  border-color: var(--td-brand-color, #0052d9);
  color: var(--td-brand-color, #0052d9);
  background: var(--td-brand-color-light, #e6efff);
}

.sync-schedule__kind input {
  display: none;
}

.sync-schedule__mono :deep(input) {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}

.sync-schedule__preview {
  min-height: 22px;
  font-size: 13px;
  color: var(--td-text-color-secondary, #5a5f6b);
}

.sync-schedule__preview.is-error {
  color: var(--td-error-color, #d54941);
}

.sync-schedule__runs {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.sync-schedule__runs li {
  display: flex;
  align-items: center;
  gap: 6px;
}

.sync-schedule__muted {
  font-size: 12px;
  color: var(--td-text-color-placeholder, #8a8f99);
}

.sync-schedule__manual {
  margin: 0;
}
</style>
