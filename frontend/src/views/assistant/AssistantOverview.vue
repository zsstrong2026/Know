<template>
  <div class="assistant-overview">
    <!-- 未绑定提示条 -->
    <div v-if="!bound" class="bind-tip">
      {{ $t('assistant.overview.bindTip') }}
      <button class="bind-tip__link" type="button" @click="$emit('bind')">
        {{ $t('assistant.binding.bind') }}
      </button>
    </div>

    <!-- 画像摘要卡 -->
    <section class="card">
      <div class="card__head">
        <h4>{{ $t('assistant.overview.portraitTitle') }}</h4>
        <span class="card__hint">{{ summaryHint }}</span>
        <RouterLink class="card__more" :to="{ name: 'assistantProfile' }">
          {{ $t('assistant.overview.viewFullProfile') }} →
        </RouterLink>
      </div>
      <div class="portrait-grid">
        <div v-for="col in portraitColumns" :key="col.domain" class="portrait-col">
          <div class="portrait-col__label">{{ col.label }}</div>
          <template v-if="col.items.length">
            <div v-for="it in col.items" :key="it.id" class="portrait-line">
              <span class="portrait-line__name">{{ it.name }}</span>
              <span v-if="it.unconfirmed" class="pill pill--warn">{{ $t('assistant.profile.pending') }}</span>
              <span v-else class="portrait-line__value">{{ displayValue(it.value) }}</span>
            </div>
          </template>
          <div v-else class="portrait-col__empty">{{ $t('assistant.overview.empty') }}</div>
        </div>
      </div>
    </section>

    <!-- 统计格 -->
    <div class="stat-row">
      <div class="stat">
        <div class="stat__k">{{ $t('assistant.overview.statPending') }}</div>
        <div class="stat__v">{{ pendingProfiles }}<small>{{ $t('assistant.overview.unit') }}</small></div>
      </div>
      <div class="stat">
        <div class="stat__k">{{ $t('assistant.overview.statCandidates') }}</div>
        <div class="stat__v">{{ candidates.length }}<small>{{ $t('assistant.overview.unit') }}</small></div>
      </div>
      <div class="stat">
        <div class="stat__k">{{ $t('assistant.overview.statReminders') }}</div>
        <div class="stat__v">{{ reminders.length }}<small>{{ $t('assistant.overview.unit') }}</small></div>
      </div>
      <div class="stat stat--alert">
        <div class="stat__k">{{ $t('assistant.overview.statBlocked') }}</div>
        <div class="stat__v">{{ blockedToday }}<small>{{ $t('assistant.overview.unit') }}</small></div>
      </div>
    </div>

    <!-- 待确认的记忆 -->
    <section class="card">
      <div class="card__head">
        <h4>{{ $t('assistant.overview.pendingTitle') }}</h4>
        <span class="card__hint">{{ $t('assistant.overview.pendingHint') }}</span>
        <RouterLink class="card__more" :to="{ name: 'assistantProfile' }">
          {{ $t('assistant.overview.all') }} {{ pendingProfiles }}
        </RouterLink>
      </div>
      <div v-for="it in pendingItems" :key="it.id" class="row">
        <span class="row__dot row__dot--warn" />
        <span class="row__text">{{ it.name }} · {{ displayValue(it.value) }}</span>
        <span class="row__meta">{{ $t('assistant.profile.confidence', { n: it.confidence.toFixed(2) }) }}</span>
        <span class="row__acts">
          <t-button size="small" variant="outline" @click="onReject(it)">{{ $t('assistant.profile.ignore') }}</t-button>
          <t-button size="small" theme="primary" @click="onConfirm(it)">{{ $t('assistant.profile.confirm') }}</t-button>
        </span>
      </div>
      <p v-if="!pendingItems.length" class="card__empty">{{ $t('assistant.overview.empty') }}</p>
    </section>

    <!-- 从聊天里记下的待办 -->
    <section class="card">
      <div class="card__head">
        <h4>{{ $t('assistant.overview.candidatesTitle') }}</h4>
        <span class="card__hint">{{ $t('assistant.overview.candidatesHint') }}</span>
      </div>
      <div v-for="c in candidates" :key="c.id" class="row">
        <span class="row__dot row__dot--ok" />
        <span class="row__text">{{ candidateTitle(c) }}</span>
        <span class="row__meta">{{ $t('assistant.overview.fromChat') }}</span>
      </div>
      <p v-if="!candidates.length" class="card__empty">{{ $t('assistant.overview.empty') }}</p>
    </section>

    <!-- 正在进行的运行 -->
    <section class="card card--last">
      <div class="card__head">
        <h4>{{ $t('assistant.overview.runningTitle') }}</h4>
      </div>
      <p v-if="!runs.length" class="card__empty">{{ $t('assistant.overview.empty') }}</p>
    </section>
  </div>
</template>

<script setup lang="ts">
/**
 * 助手 · 概览：与原型屏幕 ① 1:1 对齐。
 * 数据来源：profile summary（画像摘要/待确认）、workbench todo（候选/提醒）、push log（被拦数）。
 */
import { computed, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import {
  getProfileSummary,
  confirmFacet,
  rejectFacet,
  type ProfileFacet,
  type ProfileDomain,
} from '@/api/user-profile'
import { listCandidates } from '@/api/workbench-todo'
import { useIMAccountBinding } from '@/composables/useIMAccountBinding'

defineEmits<{ (e: 'bind'): void }>()

const { t } = useI18n()
const { bound } = useIMAccountBinding()

const domains = ref<ProfileDomain[]>([])
const candidates = ref<any[]>([])
const reminders = ref<any[]>([])
const blockedToday = ref(0)
const runs = ref<any[]>([])

const summaryHint = computed(() => t('assistant.overview.summaryHint'))

const domainLabel: Record<string, string> = {
  person: t('assistant.domain.person'),
  work: t('assistant.domain.work'),
  resource: t('assistant.domain.resource'),
}

const portraitColumns = computed(() =>
  (['person', 'work', 'resource'] as const).map((d) => {
    const found = domains.value.find((x) => x.domain === d)
    return {
      domain: d,
      label: domainLabel[d],
      items: (found?.items ?? []).slice(0, 3),
    }
  }),
)

const pendingItems = computed<ProfileFacet[]>(() =>
  domains.value.flatMap((d) => d.items.filter((it) => it.unconfirmed)),
)
const pendingProfiles = computed(() => pendingItems.value.length)

function displayValue(v: unknown): string {
  if (v == null) return ''
  if (typeof v === 'string') return v
  if (Array.isArray(v)) return v.join(' · ')
  if (typeof v === 'object') return JSON.stringify(v)
  return String(v)
}

function candidateTitle(c: any): string {
  const ops = c?.patch_json?.ops ?? []
  const add = ops.find((o: any) => o.op === 'add_row' || o.op === 'addRow')
  return add?.title || c?.title || t('assistant.overview.untitled')
}

async function loadAll() {
  try {
    const res = await getProfileSummary()
    domains.value = res.domains
  } catch { /* 画像未就绪时静默 */ }
  try {
    const res: any = await listCandidates()
    candidates.value = res?.items ?? res ?? []
  } catch { /* 未装配时静默 */ }
}

async function onConfirm(it: ProfileFacet) {
  try {
    await confirmFacet(it.id)
    it.unconfirmed = false
    it.status = 'active'
    MessagePlugin.success(t('assistant.profile.confirmed'))
  } catch {
    MessagePlugin.error(t('assistant.profile.opFailed'))
  }
}

async function onReject(it: ProfileFacet) {
  try {
    await rejectFacet(it.id)
    domains.value = domains.value.map((d) => ({ ...d, items: d.items.filter((x) => x.id !== it.id) }))
    MessagePlugin.success(t('assistant.profile.rejected'))
  } catch {
    MessagePlugin.error(t('assistant.profile.opFailed'))
  }
}

onMounted(loadAll)
</script>

<style lang="less" scoped>
.assistant-overview {
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 11px;
}

.bind-tip {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  border: 1px solid var(--td-warning-color-2);
  border-radius: var(--td-radius-medium);
  background: var(--td-warning-color-1);
  font-size: 12px;
  color: var(--td-text-color-primary);

  &__link {
    border: none;
    background: none;
    padding: 0;
    color: var(--td-brand-color);
    cursor: pointer;
  }
}

.card {
  border: 1px solid var(--td-component-border);
  border-radius: var(--td-radius-large);
  background: var(--td-bg-color-container);
  padding: 13px 14px;

  &--last { margin-bottom: 4px; }

  &__head {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-bottom: 10px;

    h4 {
      margin: 0;
      font-size: 13px;
      font-weight: 600;
      color: var(--td-text-color-primary);
    }
  }

  &__hint {
    font-size: 11px;
    color: var(--td-text-color-placeholder);
  }

  &__more {
    margin-left: auto;
    font-size: 11px;
    color: var(--td-brand-color);
    text-decoration: none;
  }

  &__empty {
    margin: 8px 0;
    font-size: 12px;
    color: var(--td-text-color-placeholder);
  }
}

.portrait-grid {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 14px;
}

.portrait-col__label {
  font-size: 11px;
  letter-spacing: 0.08em;
  color: var(--td-text-color-placeholder);
  margin-bottom: 6px;
}

.portrait-col__empty {
  font-size: 11px;
  color: var(--td-text-color-placeholder);
  padding: 6px 0;
}

.portrait-line {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 5px 0;
  font-size: 12px;

  &__name {
    flex: 0 0 auto;
    color: var(--td-text-color-secondary);
  }

  &__value {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--td-text-color-primary);
  }
}

.stat-row {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 8px;
}

.stat {
  border: 1px solid var(--td-component-border);
  border-radius: var(--td-radius-medium);
  background: var(--td-bg-color-container);
  padding: 9px 11px;

  &__k {
    font-size: 11px;
    color: var(--td-text-color-placeholder);
  }

  &__v {
    margin-top: 4px;
    font-size: 19px;
    font-weight: 650;
    color: var(--td-text-color-primary);

    small {
      margin-left: 3px;
      font-size: 11px;
      font-weight: 500;
      color: var(--td-text-color-placeholder);
    }
  }

  &--alert &__v { color: var(--td-warning-color); }
}

.row {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 7px 0;
  border-top: 1px dashed var(--td-component-border);
  font-size: 12px;

  &:first-of-type { border-top: 0; }

  &__dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    flex: 0 0 6px;

    &--warn { background: var(--td-warning-color); }
    &--ok { background: var(--td-success-color); }
  }

  &__text {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--td-text-color-primary);
  }

  &__meta {
    font-size: 11px;
    color: var(--td-text-color-placeholder);
    white-space: nowrap;
  }

  &__acts {
    display: flex;
    gap: 4px;
  }
}

.pill {
  display: inline-flex;
  align-items: center;
  height: 18px;
  padding: 0 7px;
  border-radius: 999px;
  font-size: 10px;
  font-weight: 550;

  &--warn { background: var(--td-warning-color-1); color: var(--td-warning-color); }
}
</style>
