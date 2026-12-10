<template>
  <div class="assistant-profile">
    <!-- 筛选 -->
    <div class="profile-toolbar">
      <button
        v-for="f in filters"
        :key="f.key"
        type="button"
        class="filter-chip"
        :class="{ 'is-active': activeFilter === f.key }"
        @click="activeFilter = f.key"
      >
        {{ f.label }}<span v-if="f.count != null" class="filter-chip__n">{{ f.count }}</span>
      </button>
      <button
        type="button"
        class="filter-chip filter-chip--end"
        :class="{ 'is-active': pendingOnly }"
        @click="pendingOnly = !pendingOnly"
      >
        {{ $t('assistant.profile.onlyPending') }}
      </button>
    </div>

    <!-- 空态：从没生成过 -->
    <div v-if="!loading && totalItems === 0" class="empty empty--new">
      <div class="empty__icon">✦</div>
      <div class="empty__title">{{ $t('assistant.profile.emptyNewTitle') }}</div>
      <div class="empty__desc">{{ $t('assistant.profile.emptyNewDesc') }}</div>
    </div>

    <!-- 记忆关闭：暂停更新（后端会返回空 + memory 关闭，这里用提示位表达） -->
    <div v-else-if="!loading && paused" class="empty empty--paused">
      <div class="empty__icon empty__icon--warn">!</div>
      <div class="empty__title">{{ $t('assistant.profile.emptyPausedTitle') }}</div>
      <div class="empty__desc">{{ $t('assistant.profile.emptyPausedDesc') }}</div>
    </div>

    <!-- 三域折叠 -->
    <template v-else>
      <section v-for="sec in visibleSections" :key="sec.domain" class="domain-card">
        <div class="domain-card__head">
          <h4>{{ sec.label }}</h4>
          <span class="domain-card__hint">{{ sec.hint }}</span>
          <button type="button" class="domain-card__collapse" @click="toggle(sec.domain)">
            {{ collapsed[sec.domain] ? $t('assistant.profile.expand') : $t('assistant.profile.collapse') }}
          </button>
        </div>
        <div v-show="!collapsed[sec.domain]">
          <div
            v-for="it in sec.items"
            :key="it.id"
            class="facet-line"
            :class="{ 'is-pending': it.unconfirmed }"
            @click="openDrawer(it)"
          >
            <span class="facet-line__name">{{ it.name }}</span>
            <span class="facet-line__value">{{ displayValue(it.value) }}</span>
            <span v-if="it.unconfirmed" class="pill pill--warn">
              {{ $t('assistant.profile.pendingWithConf', { n: it.confidence.toFixed(2) }) }}
            </span>
            <span v-else-if="it.evidence?.length" class="facet-line__meta">
              {{ $t('assistant.profile.evidenceCount', { n: it.evidence.length }) }}
            </span>
            <span class="facet-line__menu">⋯</span>
          </div>
          <p v-if="!sec.items.length" class="domain-card__empty">{{ $t('assistant.overview.empty') }}</p>
        </div>
      </section>
    </template>

    <!-- 证据抽屉 -->
    <div v-if="drawer" class="drawer-mask" @click.self="drawer = null">
      <aside class="drawer">
        <div class="drawer__head">
          <h4>{{ drawer.name }}</h4>
          <span class="pill" :class="drawer.unconfirmed ? 'pill--warn' : 'pill--ok'">
            {{ drawer.unconfirmed
              ? $t('assistant.profile.pendingWithConf', { n: drawer.confidence.toFixed(2) })
              : $t('assistant.profile.confidence', { n: drawer.confidence.toFixed(2) }) }}
          </span>
          <button type="button" class="drawer__x" @click="drawer = null">✕</button>
        </div>
        <div class="drawer__value">{{ displayValue(drawer.value) }}</div>
        <div class="drawer__actions">
          <t-button size="small" variant="outline" @click="editOpen = true">
            {{ $t('assistant.profile.edit') }}
          </t-button>
          <t-button size="small" variant="outline" disabled>
            {{ $t('assistant.profile.returnToAssistant') }}
          </t-button>
          <t-button size="small" variant="outline" theme="danger" @click="onForget">
            {{ $t('assistant.profile.forget') }}
          </t-button>
        </div>

        <div class="drawer__evidence">
          <div class="drawer__section-label">
            {{ $t('assistant.profile.evidence') }} · {{ drawer.evidence?.length ?? 0 }}
          </div>
          <div v-for="(ev, i) in drawer.evidence" :key="i" class="evidence-line">
            <span class="evidence-line__type">{{ evidenceTypeLabel(ev.type) }}</span>
            <div class="evidence-line__body">
              <div class="evidence-line__title">{{ evidenceTitle(ev) }}</div>
              <div class="evidence-line__at">{{ formatTime(ev.at) }}</div>
            </div>
            <a class="evidence-line__link" href="#" @click.prevent>{{ $t('assistant.profile.viewSource') }} →</a>
          </div>
          <p v-if="!drawer.evidence?.length" class="domain-card__empty">{{ $t('assistant.overview.empty') }}</p>
        </div>

        <p v-if="drawer.updated_from === 'manual'" class="drawer__note">
          {{ $t('assistant.profile.manualNote') }}
        </p>
      </aside>
    </div>

    <!-- 编辑弹窗 -->
    <t-dialog v-model:visible="editOpen" :header="$t('assistant.profile.edit')" width="420px" :on-confirm="onSaveEdit">
      <t-textarea v-model="editValue" :autosize="{ minRows: 3, maxRows: 8 }" />
    </t-dialog>
  </div>
</template>

<script setup lang="ts">
/**
 * 助手 · 画像：与原型屏幕 ②④⑤ 1:1 对齐。
 * 三域折叠列表 + 待确认标记 + 证据抽屉 + 三种空态。
 */
import { computed, onMounted, reactive, ref } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import {
  getProfile,
  editFacetValue,
  confirmFacet,
  forgetFacet,
  type ProfileFacet,
  type ProfileDomain,
} from '@/api/user-profile'

const { t } = useI18n()
const domains = ref<ProfileDomain[]>([])
const loading = ref(true)
const paused = ref(false)
const activeFilter = ref<'all' | 'person' | 'work' | 'resource'>('all')
const pendingOnly = ref(false)
const collapsed = reactive<Record<string, boolean>>({})
const drawer = ref<(ProfileFacet & { evidence: any[] }) | null>(null)
const editOpen = ref(false)
const editValue = ref('')

const domainLabel: Record<string, string> = {
  person: t('assistant.domain.person'),
  work: t('assistant.domain.work'),
  resource: t('assistant.domain.resource'),
}
const domainHint: Record<string, string> = {
  person: t('assistant.profile.hintPerson'),
  work: t('assistant.profile.hintWork'),
  resource: t('assistant.profile.hintResource'),
}

const totalItems = computed(() => domains.value.reduce((n, d) => n + d.items.length, 0))

const filters = computed(() => [
  { key: 'all' as const, label: t('assistant.profile.filterAll'), count: null },
  { key: 'person' as const, label: domainLabel.person, count: countOf('person') },
  { key: 'work' as const, label: domainLabel.work, count: countOf('work') },
  { key: 'resource' as const, label: domainLabel.resource, count: countOf('resource') },
])

function countOf(d: string) {
  return domains.value.find((x) => x.domain === d)?.items.length ?? 0
}

const visibleSections = computed(() =>
  domains.value
    .filter((d) => activeFilter.value === 'all' || d.domain === activeFilter.value)
    .map((d) => ({
      domain: d.domain,
      label: domainLabel[d.domain],
      hint: domainHint[d.domain],
      items: pendingOnly.value ? d.items.filter((it) => it.unconfirmed) : d.items,
    })),
)

function toggle(d: string) {
  collapsed[d] = !collapsed[d]
}

function displayValue(v: unknown): string {
  if (v == null) return ''
  if (typeof v === 'string') return v
  if (Array.isArray(v)) return v.join(' · ')
  if (typeof v === 'object') return JSON.stringify(v)
  return String(v)
}

function formatTime(iso: string): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  const mm = String(d.getMonth() + 1).padStart(2, '0')
  const dd = String(d.getDate()).padStart(2, '0')
  return `${d.getFullYear()}-${mm}-${dd}`
}

function evidenceTypeLabel(type: string): string {
  if (type === 'memory') return t('assistant.profile.evMemory')
  if (type === 'insight') return t('assistant.profile.evInsight')
  if (type === 'behavior') return t('assistant.profile.evBehavior')
  return type
}

function evidenceTitle(ev: any): string {
  if (ev.type === 'memory') return ev.topic || t('assistant.profile.evMemory')
  if (ev.type === 'insight') return ev.theme ? `${t('assistant.profile.evInsight')}·${ev.theme}` : t('assistant.profile.evInsight')
  if (ev.type === 'behavior') return ev.kind || t('assistant.profile.evBehavior')
  return ''
}

async function load() {
  loading.value = true
  try {
    const res = await getProfile()
    // 兜底：后端/缓存可能返回 null 的 items，统一成数组，避免模板取 length 报错
    domains.value = (res.domains ?? []).map((d) => ({ ...d, items: d.items ?? [] }))
  } catch {
    paused.value = true
  } finally {
    loading.value = false
  }
}

function openDrawer(it: ProfileFacet) {
  drawer.value = { ...it, evidence: it.evidence ?? [] }
  editValue.value = displayValue(it.value)
}

async function onConfirm(it: ProfileFacet) {
  await confirmFacet(it.id)
}

async function onSaveEdit() {
  if (!drawer.value) return
  try {
    await editFacetValue(drawer.value.id, editValue.value)
    drawer.value.value = editValue.value
    MessagePlugin.success(t('assistant.profile.saved'))
    editOpen.value = false
    await load()
  } catch {
    MessagePlugin.error(t('assistant.profile.opFailed'))
  }
}

async function onForget() {
  if (!drawer.value) return
  try {
    await forgetFacet(drawer.value.id)
    domains.value = domains.value.map((d) => ({
      ...d,
      items: d.items.filter((x) => x.id !== drawer.value!.id),
    }))
    drawer.value = null
    MessagePlugin.success(t('assistant.profile.forgotten'))
  } catch {
    MessagePlugin.error(t('assistant.profile.opFailed'))
  }
}

onMounted(load)
</script>

<style lang="less" scoped>
.assistant-profile {
  padding: 16px;
  position: relative;
  min-height: 100%;
}

.profile-toolbar {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  margin-bottom: 12px;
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

.domain-card {
  border: 1px solid var(--td-component-border);
  border-radius: var(--td-radius-large);
  background: var(--td-bg-color-container);
  padding: 13px 14px;
  margin-bottom: 11px;

  &__head {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-bottom: 10px;

    h4 { margin: 0; font-size: 13px; font-weight: 600; color: var(--td-text-color-primary); }
  }

  &__hint { font-size: 11px; color: var(--td-text-color-placeholder); }

  &__collapse {
    margin-left: auto;
    border: none;
    background: none;
    font-size: 11px;
    color: var(--td-brand-color);
    cursor: pointer;
  }

  &__empty { font-size: 12px; color: var(--td-text-color-placeholder); margin: 8px 0; }
}

.facet-line {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 0;
  border-top: 1px dashed var(--td-component-border);
  font-size: 12px;
  cursor: pointer;

  &:first-child { border-top: 0; }
  &:hover { background: var(--td-bg-color-container-hover); }

  &__name {
    flex: 0 0 108px;
    color: var(--td-text-color-placeholder);
    font-size: 11px;
  }

  &__value {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--td-text-color-primary);
  }

  &__meta { font-size: 11px; color: var(--td-text-color-placeholder); white-space: nowrap; }

  &__menu { color: var(--td-text-color-placeholder); }

  &.is-pending { background: var(--td-warning-color-1); }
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
  &--ok { background: var(--td-success-color-1); color: var(--td-success-color); }
}

.empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: 60px 20px;
  text-align: center;

  &__icon {
    width: 36px;
    height: 36px;
    border-radius: 50%;
    display: grid;
    place-items: center;
    background: var(--td-brand-color-1);
    color: var(--td-brand-color);
    font-size: 16px;

    &--warn { background: var(--td-warning-color-1); color: var(--td-warning-color); }
  }

  &__title { font-size: 13px; font-weight: 550; color: var(--td-text-color-primary); }
  &__desc { font-size: 12px; line-height: 1.8; color: var(--td-text-color-placeholder); max-width: 420px; }
}

.drawer-mask {
  position: fixed;
  inset: 0;
  z-index: 20;
  background: rgba(16, 24, 18, 0.34);
  display: flex;
  justify-content: flex-end;
}

.drawer {
  width: 520px;
  max-width: 90vw;
  height: 100%;
  background: var(--td-bg-color-container);
  border-left: 1px solid var(--td-component-border);
  display: flex;
  flex-direction: column;
  padding: 16px 18px;
  overflow-y: auto;

  &__head {
    display: flex;
    align-items: center;
    gap: 8px;
    padding-bottom: 12px;
    border-bottom: 1px solid var(--td-component-border);

    h4 { margin: 0; font-size: 14px; font-weight: 650; color: var(--td-text-color-primary); }
  }

  &__x {
    margin-left: auto;
    border: none;
    background: none;
    color: var(--td-text-color-placeholder);
    cursor: pointer;
    font-size: 14px;
  }

  &__value {
    margin-top: 12px;
    font-size: 13px;
    color: var(--td-text-color-primary);
  }

  &__actions {
    display: flex;
    gap: 6px;
    margin-top: 12px;
  }

  &__evidence { margin-top: 16px; }

  &__section-label {
    font-size: 11px;
    letter-spacing: 0.08em;
    color: var(--td-text-color-placeholder);
    margin-bottom: 10px;
  }

  &__note {
    margin-top: 16px;
    padding: 10px 12px;
    border-radius: var(--td-radius-medium);
    background: var(--td-bg-color-secondarycontainer);
    font-size: 11px;
    line-height: 1.8;
    color: var(--td-text-color-placeholder);
  }
}

.evidence-line {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 8px 0;
  border-top: 1px dashed var(--td-component-border);

  &:first-of-type { border-top: 0; }

  &__type {
    flex: 0 0 auto;
    height: 18px;
    padding: 0 7px;
    display: inline-flex;
    align-items: center;
    border-radius: 999px;
    background: var(--td-bg-color-secondarycontainer);
    font-size: 10px;
    color: var(--td-text-color-secondary);
  }

  &__body { flex: 1; min-width: 0; }
  &__title { font-size: 12px; color: var(--td-text-color-primary); }
  &__at { margin-top: 3px; font-size: 11px; color: var(--td-text-color-placeholder); }

  &__link {
    font-size: 11px;
    color: var(--td-brand-color);
    text-decoration: none;
    white-space: nowrap;
  }
}
</style>
