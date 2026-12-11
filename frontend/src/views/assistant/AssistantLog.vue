<template>
  <div class="assistant-log">
    <!-- 分类 -->
    <div class="profile-toolbar">
      <button
        v-for="c in categories"
        :key="c.key"
        type="button"
        class="filter-chip"
        :class="{ 'is-active': activeCategory === c.key }"
        @click="switchCategory(c.key)"
      >
        {{ c.label }}<span v-if="c.count != null" class="filter-chip__n">{{ c.count }}</span>
      </button>
      <button
        v-if="activeCategory === 'push'"
        type="button"
        class="filter-chip filter-chip--end"
        :class="{ 'is-active': blockedOnly }"
        @click="blockedOnly = !blockedOnly"
      >
        {{ $t('assistant.log.onlyBlocked') }}
      </button>
    </div>

    <!-- 推送 -->
    <section v-if="activeCategory === 'push'" class="card">
      <div class="card__head">
        <h4>{{ $t('assistant.log.today') }}</h4>
        <span class="card__hint">{{ $t('assistant.log.attempts', { n: pushes.length }) }}</span>
      </div>
      <div v-for="r in pushRows" :key="r.id" class="push-row">
        <span class="push-row__dot" :class="`is-${r.outcome}`" />
        <span class="push-row__text">{{ r.text }}</span>
        <span class="pill" :class="pillClass(r.outcome)">{{ outcomeLabel(r.outcome) }}</span>
        <span class="push-row__time">{{ r.time }}</span>
      </div>
      <p v-if="!pushRows.length" class="card__empty">{{ $t('assistant.overview.empty') }}</p>
    </section>

    <!-- 待办候选 -->
    <section v-else-if="activeCategory === 'candidate'" class="card">
      <div class="card__head"><h4>{{ $t('assistant.log.catCandidate') }}</h4></div>
      <div v-for="c in candidates" :key="c.id" class="push-row">
        <span class="push-row__dot is-sent" />
        <span class="push-row__text">{{ c.title || $t('assistant.overview.untitled') }}</span>
        <span class="pill">{{ $t('assistant.profile.confidence', { n: (c.confidence ?? 0).toFixed(2) }) }}</span>
        <span class="push-row__time">{{ fmtTime(c.created_at) }}</span>
      </div>
      <p v-if="!candidates.length" class="card__empty">{{ $t('assistant.overview.empty') }}</p>
    </section>

    <!-- 提醒清单 -->
    <section v-else-if="activeCategory === 'mirror'" class="card">
      <div class="card__head"><h4>{{ $t('assistant.log.catMirror') }}</h4></div>
      <div v-for="m in mirrors" :key="m.id" class="push-row">
        <span class="push-row__dot" :class="mirrorDot(m.status)" />
        <span class="push-row__text">{{ m.title }}</span>
        <span class="push-row__meta">{{ $t('assistant.log.remindersSent', { n: m.reminders_sent }) }}</span>
        <span class="push-row__time">{{ fmtDate(m.remind_at) }}</span>
      </div>
      <p v-if="!mirrors.length" class="card__empty">{{ $t('assistant.overview.empty') }}</p>
    </section>

    <!-- 待应用变更 -->
    <section v-else-if="activeCategory === 'update'" class="card">
      <div class="card__head"><h4>{{ $t('assistant.log.catUpdate') }}</h4></div>
      <div v-for="u in updates" :key="u.id" class="push-row">
        <span class="push-row__dot is-daily_limit" />
        <span class="push-row__text">{{ $t('assistant.log.updateRow', { row: u.row_id }) }}</span>
        <span class="pill">{{ u.status }}</span>
        <span class="push-row__time">{{ fmtTime(u.created_at) }}</span>
      </div>
      <p v-if="!updates.length" class="card__empty">{{ $t('assistant.overview.empty') }}</p>
    </section>

    <!-- 运行 -->
    <section v-else class="card">
      <div class="card__head">
        <h4>{{ $t('assistant.log.catRun') }}</h4>
        <span class="card__hint">{{ $t('assistant.log.runHint') }}</span>
      </div>
      <div
        v-for="r in runs"
        :key="r.id"
        class="push-row push-row--link"
        role="button"
        tabindex="0"
        @click="openRun(r.id)"
        @keydown.enter="openRun(r.id)"
      >
        <span class="push-row__dot" :class="runDot(r.status)" />
        <span class="push-row__text" :title="runTitle(r)">{{ runTitle(r) }}</span>
        <span v-if="runMeta(r)" class="push-row__meta">{{ runMeta(r) }}</span>
        <span class="pill" :class="runPill(r.status)">{{ runStatusLabel(r.status) }}</span>
        <span class="push-row__time">{{ fmtDate(r.created_at) }}</span>
      </div>
      <p v-if="!runs.length" class="card__empty">{{ $t('assistant.overview.empty') }}</p>
    </section>

    <!-- 推送结果说明（仅推送页） -->
    <section v-if="activeCategory === 'push'" class="card card--last">
      <div class="card__head"><h4>{{ $t('assistant.log.legendTitle') }}</h4></div>
      <div class="legend-grid">
        <div><span class="pill pill--ok">{{ $t('assistant.log.outcomeSent') }}</span> {{ $t('assistant.log.legendSent') }}</div>
        <div><span class="pill pill--danger">{{ $t('assistant.log.outcomeQuiet') }}</span> {{ $t('assistant.log.legendQuiet') }}</div>
        <div><span class="pill pill--warn">{{ $t('assistant.log.outcomeLimit') }}</span> {{ $t('assistant.log.legendLimit') }}</div>
        <div><span class="pill">{{ $t('assistant.log.outcomeUnbound') }}</span> {{ $t('assistant.log.legendUnbound') }}</div>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
/**
 * 助手 · 记录：与原型屏幕 ③ 1:1 对齐。
 * 五类（推送/候选/提醒清单/变更/运行），各自按需加载真实数据。
 */
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import {
  listPushes,
  listCandidates,
  listMirrors,
  listAllUpdates,
  listMyRuns,
  type PushLogEntry,
  type TodoCandidate,
  type TodoMirrorView,
  type TodoUpdate,
  type SopRunBrief,
} from '@/api/workbench-todo'

type Category = 'push' | 'candidate' | 'mirror' | 'update' | 'run'

const { t } = useI18n()
const router = useRouter()
const activeCategory = ref<Category>('push')
const blockedOnly = ref(false)

const pushes = ref<PushLogEntry[]>([])
const candidates = ref<TodoCandidate[]>([])
const mirrors = ref<TodoMirrorView[]>([])
const updates = ref<TodoUpdate[]>([])
const runs = ref<SopRunBrief[]>([])

// 已加载完成的分类：未加载时不给数字，避免把「还没请求」误显示成 0
const loadedCategories = ref<Set<Category>>(new Set())

const categories = computed(() => {
  const rows = [
    { key: 'push' as const, label: t('assistant.log.catPush'), count: pushes.value.length },
    { key: 'candidate' as const, label: t('assistant.log.catCandidate'), count: candidates.value.length },
    { key: 'mirror' as const, label: t('assistant.log.catMirror'), count: mirrors.value.length },
    { key: 'update' as const, label: t('assistant.log.catUpdate'), count: updates.value.length },
    { key: 'run' as const, label: t('assistant.log.catRun'), count: runs.value.length },
  ]
  return rows.map((c) => ({ ...c, count: loadedCategories.value.has(c.key) ? c.count : null }))
})

const pushRows = computed(() =>
  blockedOnly.value ? pushes.value.filter((r) => r.outcome !== 'sent') : pushes.value,
)

function fmtTime(iso: string): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

function fmtDate(iso: string): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  const mm = String(d.getMonth() + 1).padStart(2, '0')
  const dd = String(d.getDate()).padStart(2, '0')
  return `${mm}-${dd} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

function mirrorDot(status: string): string {
  const s = (status || '').toLowerCase()
  if (s === 'done' || s === 'cancelled' || s === 'canceled') return 'is-done'
  return 'is-sent'
}

function outcomeLabel(outcome: string): string {
  switch (outcome) {
    case 'sent': return t('assistant.log.outcomeSent')
    case 'quiet_hours': return t('assistant.log.outcomeQuiet')
    case 'daily_limit': return t('assistant.log.outcomeLimit')
    case 'unbound': return t('assistant.log.outcomeUnbound')
    case 'no_channel': return t('assistant.log.outcomeNoChannel')
    case 'token_expired': return t('assistant.log.outcomeExpired')
    default: return outcome
  }
}

function runDot(status: string): string {
  switch ((status || '').toLowerCase()) {
    case 'succeeded': return 'is-sent'
    case 'failed': return 'is-quiet_hours'
    case 'waiting': case 'queued': return 'is-daily_limit'
    default: return ''
  }
}

function runPill(status: string): string {
  switch ((status || '').toLowerCase()) {
    case 'succeeded': return 'pill--ok'
    case 'failed': return 'pill--danger'
    case 'waiting': case 'queued': return 'pill--warn'
    default: return ''
  }
}

/** 运行主标题：优先关联事项标题，其次 SOP 模板名，兜底「未命名运行」。 */
function runTitle(r: SopRunBrief): string {
  // 事项优先（带编号更好辨认），没有关联事项时退回模板名
  if (r.item_title) return r.item_no ? `${r.item_no} ${r.item_title}` : r.item_title
  return r.template_name || t('assistant.log.runUntitled')
}

/** 运行副信息：主标题用事项标题时补模板名，再拼触发来源。 */
function runMeta(r: SopRunBrief): string {
  const parts: string[] = []
  if (r.item_title && r.template_name) parts.push(r.template_name)
  const trigger = triggerLabel(r.trigger_kind)
  if (trigger) parts.push(trigger)
  return parts.join(' · ')
}

function triggerLabel(kind?: string): string {
  switch (kind) {
    case 'manual': return t('assistant.log.runTriggerManual')
    case 'schedule': return t('assistant.log.runTriggerSchedule')
    case 'api': return t('assistant.log.runTriggerApi')
    case 'child_run': return t('assistant.log.runTriggerChildRun')
    default: return kind || ''
  }
}

function runStatusLabel(status: string): string {
  switch ((status || '').toLowerCase()) {
    case 'succeeded': return t('assistant.log.runStatusSucceeded')
    case 'failed': return t('assistant.log.runStatusFailed')
    case 'running': return t('assistant.log.runStatusRunning')
    case 'queued': return t('assistant.log.runStatusQueued')
    case 'waiting': return t('assistant.log.runStatusWaiting')
    case 'paused': return t('assistant.log.runStatusPaused')
    case 'canceled': case 'cancelled': return t('assistant.log.runStatusCanceled')
    default: return status || '—'
  }
}

/** 点击运行行进入 SOP 运行详情，看完整产物与步骤。 */
function openRun(id: string) {
  void router.push({ name: 'sopRunDetail', params: { id } })
}

function pillClass(outcome: string): string {
  if (outcome === 'sent') return 'pill--ok'
  if (outcome === 'quiet_hours') return 'pill--danger'
  if (outcome === 'daily_limit') return 'pill--warn'
  return ''
}

async function loadCategory(cat: Category) {
  // 已加载过（含空结果）直接命中缓存；请求失败不标记，下次点击可重试
  if (loadedCategories.value.has(cat)) return
  try {
    if (cat === 'push') {
      const res = await listPushes(7)
      pushes.value = res.items.map((r) => ({ ...r, time: r.time || fmtTime(r.created_at) }))
    } else if (cat === 'candidate') {
      const res = await listCandidates()
      candidates.value = res.items
    } else if (cat === 'mirror') {
      const res = await listMirrors()
      mirrors.value = res.items
    } else if (cat === 'update') {
      const res = await listAllUpdates()
      updates.value = res.items
    } else if (cat === 'run') {
      const res = await listMyRuns()
      runs.value = res.items
    }
    // 请求成功即视为已加载（空数组也标记，从而显示真实的 0）
    loadedCategories.value.add(cat)
  } catch {
    // 未装配 / 无权限时静默，保留空态。
  }
}

function switchCategory(cat: Category) {
  activeCategory.value = cat
  void loadCategory(cat) // 已加载过的分类直接命中缓存，不再重复请求
}

onMounted(() => {
  // 进入页面即并行拉取五个分类，加载完成后统一展示统计数
  const all: Category[] = ['push', 'candidate', 'mirror', 'update', 'run']
  void Promise.all(all.map((cat) => loadCategory(cat)))
})
</script>

<style lang="less" scoped>
.assistant-log {
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 11px;
}

.profile-toolbar {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  margin-bottom: 2px;
}

.filter-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 26px;
  padding: 0 11px;
  border: 1px solid var(--td-component-border);
  border-radius: 999px;
  background: var(--td-bg-color-container);
  font-size: 12px;
  color: var(--td-text-color-secondary);
  cursor: pointer;

  &.is-active {
    background: var(--td-text-color-primary);
    border-color: var(--td-text-color-primary);
    color: var(--td-bg-color-container);
  }

  &--end { margin-left: auto; }
  &__n { font-weight: 600; }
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

    h4 { margin: 0; font-size: 13px; font-weight: 600; color: var(--td-text-color-primary); }
  }

  &__hint { font-size: 11px; color: var(--td-text-color-placeholder); }
  &__empty { margin: 8px 0; font-size: 12px; color: var(--td-text-color-placeholder); }
}

.push-row {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 7px 0;
  border-top: 1px dashed var(--td-component-border);
  font-size: 12px;

  &:first-of-type { border-top: 0; }

  &__dot {
    width: 6px; height: 6px; border-radius: 50%; flex: 0 0 6px;
    background: var(--td-gray-color-6);

    &.is-sent { background: var(--td-success-color); }
    &.is-quiet_hours { background: var(--td-error-color); }
    &.is-daily_limit { background: var(--td-warning-color); }
    &.is-done { background: var(--td-text-color-placeholder); }
  }

  &__text {
    flex: 1; min-width: 0;
    overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
    color: var(--td-text-color-primary);
  }

  &__meta { font-size: 11px; color: var(--td-text-color-placeholder); white-space: nowrap; }
  &__time { font-size: 11px; color: var(--td-text-color-placeholder); white-space: nowrap; }

  /* 运行行可点进详情 */
  &--link {
    cursor: pointer;
    border-radius: 6px;

    &:hover { background: var(--td-bg-color-secondarycontainer); }
    &:focus-visible { outline: 2px solid var(--td-brand-color); outline-offset: -2px; }

    /* 副信息在窄面板里截断，别把主标题挤没 */
    .push-row__meta {
      max-width: 42%;
      overflow: hidden;
      text-overflow: ellipsis;
    }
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
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);

  &--ok { background: var(--td-success-color-1); color: var(--td-success-color); }
  &--warn { background: var(--td-warning-color-1); color: var(--td-warning-color); }
  &--danger { background: var(--td-error-color-1); color: var(--td-error-color); }
}

.legend-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px 20px;
  font-size: 11px;
  line-height: 1.9;
  color: var(--td-text-color-secondary);

  .pill { margin-right: 6px; }
}
</style>
