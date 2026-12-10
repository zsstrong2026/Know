<template>
  <div class="assistant-overview">
    <!-- 未绑定提示条 -->
    <div v-if="!bound" class="bind-tip">
      {{ $t('assistant.overview.bindTip') }}
      <button class="bind-tip__link" type="button" @click="$emit('bind')">
        {{ $t('assistant.binding.bind') }}
      </button>
    </div>

    <!-- 今日简报：一句话结论 + 四项指标 -->
    <section class="brief rise">
      <div class="brief__main">
        <div class="brief__eyebrow"><span class="brief__pulse" />{{ $t('assistant.overview.briefEyebrow') }}</div>
        <h2 class="brief__title">
          {{ pendingProfiles
            ? $t('assistant.overview.briefHeadline', { n: pendingProfiles })
            : $t('assistant.overview.briefEmpty') }}
        </h2>
        <p class="brief__sub">{{ $t('assistant.overview.summaryHint') }}</p>
      </div>
      <div class="brief__stats">
        <div class="stat stat--warn">
          <span class="stat__k">{{ $t('assistant.overview.statPending') }}</span>
          <span class="stat__v">{{ pendingProfiles }}<small>{{ $t('assistant.overview.unit') }}</small></span>
        </div>
        <div class="stat">
          <span class="stat__k">{{ $t('assistant.overview.statCandidates') }}</span>
          <span class="stat__v">{{ candidates.length }}<small>{{ $t('assistant.overview.unit') }}</small></span>
        </div>
        <div class="stat">
          <span class="stat__k">{{ $t('assistant.overview.statReminders') }}</span>
          <span class="stat__v">{{ reminders.length }}<small>{{ $t('assistant.overview.unit') }}</small></span>
        </div>
        <div class="stat stat--danger">
          <span class="stat__k">{{ $t('assistant.overview.statBlocked') }}</span>
          <span class="stat__v">{{ blockedToday }}<small>{{ $t('assistant.overview.unit') }}</small></span>
        </div>
      </div>
    </section>

    <!-- 画像摘要：人 / 事 / 物 三栏 -->
    <section class="panel rise">
      <div class="panel__head">
        <h2>{{ $t('assistant.overview.portraitTitle') }}</h2>
        <span class="panel__meta">{{ $t('assistant.overview.summaryHint') }}</span>
        <RouterLink class="panel__more" :to="{ name: 'assistantProfile' }">
          {{ $t('assistant.overview.viewFullProfile') }} →
        </RouterLink>
      </div>
      <div class="triptych">
        <article v-for="(col, i) in portraitColumns" :key="col.domain" class="domain">
          <div class="domain__head">
            <span class="domain__idx">{{ String(i + 1).padStart(2, '0') }}</span>
            <h3>{{ col.label }}</h3>
            <span class="domain__n">{{ col.items.length }}</span>
          </div>
          <ul v-if="col.items.length">
            <li v-for="it in col.items" :key="it.id" class="facet">
              <div class="facet__k">{{ it.name }}</div>
              <div class="facet__v">{{ displayValue(it.value) }}</div>
              <div class="facet__meta">
                <span v-if="it.unconfirmed" class="tag">
                  {{ $t('assistant.profile.pendingWithConf', { n: it.confidence.toFixed(2) }) }}
                </span>
                <span v-else-if="it.evidence?.length">
                  {{ $t('assistant.profile.evidenceCount', { n: it.evidence.length }) }}
                </span>
              </div>
            </li>
          </ul>
          <p v-else class="domain__empty">{{ $t('assistant.overview.empty') }}</p>
        </article>
      </div>
    </section>

    <!-- 待确认（墨色焦点区） -->
    <section class="decide rise">
        <div class="panel__head">
          <h2>{{ $t('assistant.overview.pendingTitle') }}</h2>
          <span class="panel__meta">{{ $t('assistant.overview.pendingHint') }}</span>
          <span v-if="pendingProfiles" class="decide__count">
            {{ $t('assistant.profile.pendingWithConf', { n: pendingProfiles }) }}
          </span>
        </div>

        <div v-for="it in pendingItems" :key="it.id" class="ask">
          <div class="ask__body">
            <div class="ask__k">{{ domainLabel[it.domain] }} · {{ it.name }}</div>
            <div class="ask__v">{{ displayValue(it.value) }}</div>
            <div class="ask__why">
              <span class="conf">{{ $t('assistant.profile.confidence', { n: it.confidence.toFixed(2) }) }}</span>
              <template v-if="it.evidence?.length"> · {{ $t('assistant.profile.evidenceCount', { n: it.evidence.length }) }}</template>
            </div>
          </div>
          <div class="ask__acts">
            <button type="button" class="ask__btn" @click="onReject(it)">{{ $t('assistant.profile.ignore') }}</button>
            <button type="button" class="ask__btn ask__btn--yes" @click="onConfirm(it)">{{ $t('assistant.profile.confirm') }}</button>
          </div>
        </div>

        <div v-if="!pendingItems.length" class="decide__empty">{{ $t('assistant.overview.empty') }}</div>
      </section>

    <!-- 从聊天里记下的待办 -->
        <section class="panel rise">
          <div class="panel__head">
            <h2>{{ $t('assistant.overview.candidatesTitle') }}</h2>
            <span class="panel__meta">{{ $t('assistant.overview.candidatesHint') }}</span>
          </div>
          <div v-for="c in candidates" :key="c.id" class="row">
            <span class="row__dot" />
            <div class="row__main">
              <div class="row__t">{{ candidateTitle(c) }}</div>
              <div class="row__m">{{ $t('assistant.overview.fromChat') }}</div>
            </div>
          </div>
          <p v-if="!candidates.length" class="panel__empty">{{ $t('assistant.overview.empty') }}</p>
        </section>

        <!-- 正在进行的运行 -->
        <section class="panel rise">
          <div class="panel__head">
            <h2>{{ $t('assistant.overview.runningTitle') }}</h2>
          </div>
          <div v-for="r in runs" :key="r.id" class="row">
            <span class="row__dot row__dot--wait" />
            <div class="row__main">
              <div class="row__t">{{ r.id }}</div>
              <div class="row__m">{{ r.status }}</div>
            </div>
          </div>
          <p v-if="!runs.length" class="panel__empty">{{ $t('assistant.overview.empty') }}</p>
        </section>

    <p class="foot"><span class="foot__dot" />{{ $t('assistant.overview.footHint') }}</p>
  </div>
</template>

<script setup lang="ts">
/**
 * 助手 · 概览：今日简报 + 画像摘要 + 待确认 / 候选 / 运行。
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

// 待确认条目带上所属域，用于在焦点区展示「人 · 作息与节奏」
const pendingItems = computed<Array<ProfileFacet & { domain: string }>>(() =>
  domains.value.flatMap((d) =>
    (d.items ?? [])
      .filter((it) => it.unconfirmed)
      .map((it) => ({ ...it, domain: d.domain })),
  ),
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
    // 兜底：空域可能返回 null 的 items，统一成数组
    domains.value = (res.domains ?? []).map((d) => ({ ...d, items: d.items ?? [] }))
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
/* 局部设计变量：纸感编辑风；暗色模式下回落到 TDesign 主题变量 */
.assistant-overview {
  --ov-paper: #ffffff;
  --ov-card: #ffffff;
  --ov-ink: #161d18;
  --ov-ink-2: #3b453d;
  --ov-muted: #8b9088;
  --ov-line: #e3ded2;
  --ov-line-2: #d5cfc1;
  --ov-moss: #0b6b44;
  --ov-moss-bright: #17b86f;
  --ov-amber: #a56a1c;
  --ov-amber-bg: #f6ebd6;
  --ov-red: #b0452f;
  --ov-serif: "Noto Serif SC", "Source Han Serif SC", "Songti SC", STSong, SimSun, Georgia, serif;
  --ov-mono: "JetBrains Mono", "SF Mono", Consolas, "Courier New", monospace;

  min-height: 100%;
  background: var(--ov-paper);
  padding: 22px 24px 40px;
  color: var(--ov-ink);
}

:root[theme-mode="dark"] .assistant-overview {
  --ov-paper: var(--td-bg-color-page);
  --ov-card: var(--td-bg-color-container);
  --ov-ink: var(--td-text-color-primary);
  --ov-ink-2: var(--td-text-color-secondary);
  --ov-muted: var(--td-text-color-placeholder);
  --ov-line: var(--td-component-border);
  --ov-line-2: var(--td-component-stroke);
  --ov-moss: var(--td-brand-color);
  --ov-amber: var(--td-warning-color);
  --ov-amber-bg: var(--td-warning-color-1);
  --ov-red: var(--td-error-color);
}

.assistant-overview > * { max-width: 1080px; margin-left: auto; margin-right: auto; }
.assistant-overview > * + * { margin-top: 16px; }

/* 入场：错落淡入 */
.rise { animation: ov-rise 0.55s cubic-bezier(0.22, 0.7, 0.2, 1) both; }
.rise:nth-of-type(2) { animation-delay: 0.06s; }
.rise:nth-of-type(3) { animation-delay: 0.12s; }
.rise:nth-of-type(4) { animation-delay: 0.18s; }
.rise:nth-of-type(5) { animation-delay: 0.24s; }
@keyframes ov-rise {
  from { opacity: 0; transform: translateY(12px); }
  to { opacity: 1; transform: none; }
}

/* ===== 未绑定提示条 ===== */
.bind-tip {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 9px 12px;
  border: 1px solid var(--ov-amber);
  border-radius: 10px;
  background: var(--ov-amber-bg);
  font-size: 12px;

  &__link {
    border: none;
    background: none;
    padding: 0;
    color: var(--ov-moss);
    cursor: pointer;
  }
}

/* ===== 今日简报 ===== */
.brief {
  position: relative;
  overflow: hidden;
  display: grid;
  grid-template-columns: 1.16fr 0.84fr;
  gap: 18px;
  padding: 24px 26px;
  border: 1px solid var(--ov-line);
  border-radius: 16px;
  background:
    radial-gradient(120% 150% at 100% 0%, rgba(23, 184, 111, 0.1), transparent 52%),
    radial-gradient(90% 120% at 0% 120%, rgba(165, 106, 28, 0.07), transparent 55%),
    var(--ov-card);

  /* 右上角同心圆装饰，压在内容下层 */
  &::after {
    content: "";
    position: absolute;
    right: -90px;
    top: -120px;
    width: 300px;
    height: 300px;
    border-radius: 50%;
    border: 1px solid rgba(11, 107, 68, 0.14);
    box-shadow: 0 0 0 26px rgba(11, 107, 68, 0.035), 0 0 0 52px rgba(11, 107, 68, 0.02);
    pointer-events: none;
    z-index: 0;
  }

  > * { position: relative; z-index: 1; }

  &__main { min-width: 0; }

  &__eyebrow {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    font-family: var(--ov-mono);
    font-size: 10.5px;
    letter-spacing: 0.16em;
    color: var(--ov-moss);
  }

  &__pulse {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--ov-moss-bright);
    animation: ov-pulse 2.4s ease-in-out infinite;
  }

  &__title {
    margin: 12px 0 0;
    font-family: var(--ov-serif);
    font-size: 27px;
    font-weight: 600;
    line-height: 1.35;
    color: var(--ov-ink);
  }

  &__sub {
    margin: 8px 0 0;
    font-size: 12px;
    color: var(--ov-muted);
  }

  &__stats {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 1px;
    background: var(--ov-line);
    border: 1px solid var(--ov-line);
    border-radius: 12px;
    overflow: hidden;
    align-self: stretch;
  }
}

@keyframes ov-pulse {
  0%, 100% { box-shadow: 0 0 0 0 rgba(23, 184, 111, 0.35); }
  50% { box-shadow: 0 0 0 6px rgba(23, 184, 111, 0); }
}

.stat {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 11px 14px;
  background: var(--ov-card);

  &__k {
    font-size: 10.5px;
    letter-spacing: 0.08em;
    color: var(--ov-muted);
  }

  &__v {
    font-family: var(--ov-serif);
    font-size: 27px;
    line-height: 1.15;
    font-variant-numeric: tabular-nums;
    color: var(--ov-ink);

    small {
      margin-left: 2px;
      font-family: inherit;
      font-size: 10px;
      color: var(--ov-muted);
    }
  }

  &--warn &__v { color: var(--ov-amber); }
  &--danger &__v { color: var(--ov-red); }
}

/* ===== 面板 ===== */
.panel {
  border: 1px solid var(--ov-line);
  border-radius: 16px;
  background: var(--ov-card);
  padding: 18px 20px 6px;
  box-shadow: 0 1px 0 rgba(22, 29, 24, 0.02), 0 18px 40px -36px rgba(22, 29, 24, 0.35);

  &__head {
    display: flex;
    align-items: baseline;
    gap: 10px;
    padding-bottom: 10px;

    h2 {
      margin: 0;
      font-family: var(--ov-serif);
      font-size: 15.5px;
      font-weight: 600;
      letter-spacing: 0.02em;
      color: var(--ov-ink);
    }
  }

  &__meta {
    font-size: 10.5px;
    letter-spacing: 0.05em;
    color: var(--ov-muted);
  }

  &__more {
    margin-left: auto;
    font-size: 11px;
    color: var(--ov-moss);
    text-decoration: none;
    white-space: nowrap;
  }

  &__empty {
    margin: 6px 0 10px;
    font-size: 12px;
    color: var(--ov-muted);
  }
}

/* ===== 画像三栏 ===== */
.triptych {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  margin: 0 -20px;
  border-top: 1px solid var(--ov-line);
}

.domain {
  min-width: 0;
  padding: 14px 20px 6px;
  border-left: 1px solid var(--ov-line);

  &:first-child { border-left: 0; }

  ul { list-style: none; margin: 0; padding: 0; }

  &__head {
    display: flex;
    align-items: baseline;
    gap: 8px;
    margin-bottom: 2px;
  }

  &__idx {
    font-family: var(--ov-serif);
    font-style: italic;
    font-size: 11px;
    color: var(--ov-moss);
  }

  h3 {
    margin: 0;
    font-size: 12.5px;
    font-weight: 600;
    letter-spacing: 0.12em;
    color: var(--ov-ink);
  }

  &__n {
    margin-left: auto;
    font-size: 11px;
    font-variant-numeric: tabular-nums;
    color: var(--ov-muted);
  }

  &__empty {
    margin: 10px 0;
    font-size: 12px;
    color: var(--ov-muted);
  }
}

.facet {
  display: grid;
  gap: 2px;
  padding: 8px 0;
  border-top: 1px dashed var(--ov-line);

  &:first-child { border-top: 0; }

  &__k {
    font-family: var(--ov-mono);
    font-size: 9.5px;
    letter-spacing: 0.08em;
    color: var(--ov-muted);
  }

  &__v {
    font-size: 12px;
    line-height: 1.5;
    color: var(--ov-ink-2);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  &__meta {
    margin-top: 1px;
    font-size: 10.5px;
    color: var(--ov-muted);
  }
}

.tag {
  display: inline-flex;
  align-items: center;
  height: 17px;
  padding: 0 7px;
  border-radius: 999px;
  background: var(--ov-amber-bg);
  color: var(--ov-amber);
  font-size: 9.5px;
  font-weight: 600;
}

/* ===== 待确认（与其它卡片同底色） ===== */
.decide {
  padding: 18px 20px 6px;
  border: 1px solid var(--ov-line);
  border-radius: 16px;
  background: var(--ov-card);
  box-shadow: 0 1px 0 rgba(22, 29, 24, 0.02), 0 18px 40px -36px rgba(22, 29, 24, 0.35);

  .panel__head {
    display: flex;
    align-items: baseline;
    gap: 10px;
    padding-bottom: 10px;

    h2 {
      margin: 0;
      font-family: var(--ov-serif);
      font-size: 15.5px;
      font-weight: 600;
      letter-spacing: 0.02em;
      color: var(--ov-ink);
    }
  }

  .panel__meta {
    font-size: 10.5px;
    letter-spacing: 0.05em;
    color: var(--ov-muted);
  }

  &__count {
    margin-left: auto;
    padding: 1px 8px;
    border-radius: 999px;
    background: var(--ov-amber-bg);
    color: var(--ov-amber);
    font-size: 10.5px;
    font-weight: 600;
    white-space: nowrap;
  }

  &__empty {
    padding: 16px 0;
    border-top: 1px dashed var(--ov-line);
    font-size: 12px;
    color: var(--ov-muted);
  }
}

.ask {
  display: grid;
  grid-template-columns: 1fr auto;
  gap: 8px 14px;
  align-items: center;
  padding: 12px 0;
  border-top: 1px dashed var(--ov-line);

  &:first-of-type { border-top: 0; }

  &__body { min-width: 0; }

  &__k {
    font-family: var(--ov-mono);
    font-size: 9.5px;
    letter-spacing: 0.1em;
    color: var(--ov-muted);
  }

  &__v {
    margin-top: 3px;
    font-size: 12.5px;
    line-height: 1.5;
    color: var(--ov-ink);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  &__why {
    margin-top: 4px;
    font-size: 10.5px;
    color: var(--ov-muted);
  }

  &__acts {
    display: flex;
    gap: 6px;
    opacity: 0.8;
    transition: opacity 0.18s;
  }

  &:hover &__acts { opacity: 1; }

  &__btn {
    height: 26px;
    padding: 0 11px;
    border: 1px solid var(--ov-line-2);
    border-radius: 999px;
    background: transparent;
    color: var(--ov-ink-2);
    font-size: 11px;
    cursor: pointer;
    transition: 0.16s;

    &:hover { border-color: var(--ov-ink); color: var(--ov-ink); }

    &--yes {
      border-color: var(--ov-moss);
      background: var(--ov-moss);
      color: #fff;
      font-weight: 600;

      &:hover { background: #0a5a3a; }
    }
  }
}

.conf {
  font-family: var(--ov-serif);
  color: var(--ov-amber);
  font-size: 11px;
}

/* ===== 右列列表 ===== */
.row {
  display: grid;
  grid-template-columns: 7px 1fr;
  gap: 10px;
  align-items: start;
  padding: 9px 0;
  border-top: 1px dashed var(--ov-line);

  &:first-of-type { border-top: 0; }

  &__dot {
    width: 6px;
    height: 6px;
    margin-top: 5px;
    border-radius: 50%;
    background: var(--ov-moss-bright);

    &--wait { background: var(--ov-amber); }
  }

  &__main { min-width: 0; }

  &__t {
    font-size: 12px;
    line-height: 1.5;
    color: var(--ov-ink);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  &__m {
    margin-top: 2px;
    font-size: 10.5px;
    color: var(--ov-muted);
  }
}

/* ===== 页脚 ===== */
.foot {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 18px auto 0;
  font-size: 10.5px;
  letter-spacing: 0.03em;
  color: var(--ov-muted);

  &__dot {
    width: 5px;
    height: 5px;
    border-radius: 50%;
    background: var(--ov-line-2);
  }
}

/* ===== 窄屏 ===== */
@media (max-width: 980px) {
  .assistant-overview { padding: 16px 14px 32px; }

  .brief {
    grid-template-columns: 1fr;
    gap: 14px;
  }

  .brief__stats { min-height: 132px; }

  .triptych { grid-template-columns: 1fr; }

  .domain {
    border-left: 0;
    border-top: 1px solid var(--ov-line);
    padding: 12px 20px 6px;

    &:first-child { border-top: 0; }
  }
}
</style>
