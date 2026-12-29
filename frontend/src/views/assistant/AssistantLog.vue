<template>
  <div class="assistant-log">
    <!-- 二级切换：原有记录（推送/候选/提醒/变更/运行） / 语音对话记录（独立列表，不混入） -->
    <div class="rec-tabs">
      <button type="button" class="rec-tab" :class="{ 'is-on': recordTab === 'log' }" @click="switchRecordTab('log')">
        {{ $t('assistant.log.tabLog') }}
      </button>
      <button type="button" class="rec-tab" :class="{ 'is-on': recordTab === 'voice' }" @click="switchRecordTab('voice')">
        {{ $t('assistant.log.tabVoice') }}
        <span v-if="voiceLoaded" class="rec-tab__n">{{ voiceSessions.length }}</span>
      </button>
    </div>

    <template v-if="recordTab === 'log'">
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

    <!-- 推送：按本地自然日分组（今天 / 昨天 / 更早），避免把 7 天记录都算进「今天」 -->
    <template v-if="activeCategory === 'push'">
      <section v-for="g in pushGroups" :key="g.key" class="card">
        <div class="card__head">
          <h4>{{ g.label }}</h4>
          <span class="card__hint">{{ $t('assistant.log.attempts', { n: g.total }) }}</span>
          <button v-if="g.canToggle" type="button" class="card__more" @click="togglePushGroup(g.key)">
            {{ expandedGroups[g.key] ? $t('assistant.log.collapse') : $t('assistant.log.expand') }}
          </button>
        </div>
        <div v-for="r in g.rows" :key="r.id" class="push-row">
          <span class="push-row__dot" :class="`is-${r.outcome}`" />
          <span class="push-row__text">{{ r.text }}</span>
          <span class="pill" :class="pillClass(r.outcome)">{{ outcomeLabel(r.outcome) }}</span>
          <span class="push-row__time">{{ r.time }}</span>
        </div>
        <p v-if="!g.rows.length" class="card__empty">{{ $t('assistant.overview.empty') }}</p>
      </section>
    </template>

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
    </template>

    <!-- 语音对话记录：独立列表（只含 kind=assistant_voice 的会话） -->
    <template v-else>
      <p class="voice-note">{{ $t('assistant.log.voiceNote') }}</p>
      <div
        v-for="s in voiceSessions"
        :key="s.id"
        class="voice-row"
        role="button"
        tabindex="0"
        @click="openVoiceDetail(s)"
        @keydown.enter="openVoiceDetail(s)"
      >
        <span class="voice-row__time">{{ fmtVoiceTime(s.created_at) }}</span>
        <span class="voice-row__main">
          <span class="voice-row__head">
            <span class="voice-row__title">{{ s.title || $t('assistant.log.voiceUntitled') }}</span>
            <span class="voice-row__dur">{{ fmtVoiceDuration(s.duration_seconds) }}</span>
          </span>
          <span class="voice-row__snippet">{{ s.snippet || '—' }}</span>
        </span>
        <!-- 删除按钮：阻止冒泡，避免触发整行打开详情 -->
        <button
          type="button"
          class="voice-row__del"
          :disabled="deletingVoiceIds.includes(s.id)"
          :aria-label="$t('assistant.log.voiceDelete')"
          :title="$t('assistant.log.voiceDelete')"
          @click.stop="confirmDeleteVoice(s)"
          @keydown.enter.stop
        >
          <t-icon name="delete" />
        </button>
      </div>
      <p v-if="voiceLoaded && !voiceSessions.length" class="card__empty voice-empty">{{ $t('assistant.log.voiceEmpty') }}</p>
      <p v-else-if="!voiceLoaded" class="card__empty">{{ $t('assistant.overview.empty') }}</p>
    </template>

    <!-- 语音对话详情：点列表行查看整段对话全文 -->
    <t-dialog
      v-model:visible="voiceDetailVisible"
      :header="voiceDetailTitle"
      width="720px"
      :footer="false"
      :close-on-overlay-click="true"
      attach="body"
    >
      <div class="voice-detail">
        <div class="voice-detail__meta">
          <span>{{ voiceDetailItem ? fmtVoiceTime(voiceDetailItem.created_at) : '' }}</span>
          <template v-if="voiceDetailItem">
            <span class="voice-detail__dot">·</span>
            <span>{{ fmtVoiceDuration(voiceDetailItem.duration_seconds) }}</span>
          </template>
        </div>
        <div v-if="voiceDetailLoading" class="voice-detail__state">{{ $t('assistant.log.voiceDetailLoading') }}</div>
        <div v-else-if="voiceDetailError" class="voice-detail__state">{{ $t('assistant.log.voiceDetailFailed') }}</div>
        <div v-else-if="!voiceDetailMessages.length" class="voice-detail__state">{{ $t('assistant.log.voiceDetailEmpty') }}</div>
        <div v-else class="voice-detail__list">
          <div
            v-for="m in voiceDetailMessages"
            :key="m.id"
            class="voice-detail__msg"
            :class="m.role === 'user' ? 'is-user' : 'is-assistant'"
          >
            <div class="voice-detail__role">
              {{ m.role === 'user' ? $t('assistant.log.voiceDetailYou') : $t('assistant.log.voiceDetailAgent') }}
            </div>
            <div class="voice-detail__text">{{ m.content }}</div>
          </div>
        </div>
      </div>
    </t-dialog>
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
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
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
import { deleteVoiceSession, listVoiceSessions, type VoiceSessionItem } from '@/api/assistant-voice'
import { getMessageList } from '@/api/chat'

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

// 记录页二级切换：原有记录 / 语音对话记录（各自独立列表，互不混入）
const recordTab = ref<'log' | 'voice'>('log')
const voiceSessions = ref<VoiceSessionItem[]>([])
const voiceLoaded = ref(false)

async function loadVoiceSessions() {
  try {
    const res = await listVoiceSessions(1, 50)
    voiceSessions.value = res?.data ?? []
  } catch {
    voiceSessions.value = []
  } finally {
    voiceLoaded.value = true
  }
}

function switchRecordTab(tab: 'log' | 'voice') {
  recordTab.value = tab
  if (tab === 'voice') void loadVoiceSessions()
}

// 正在删除的语音记录 ID：防止同一条记录重复点击触发多次删除请求
const deletingVoiceIds = ref<string[]>([])

/** 删除语音对话记录：先二次确认，再调用会话删除接口并同步列表。 */
function confirmDeleteVoice(s: VoiceSessionItem) {
  if (deletingVoiceIds.value.includes(s.id)) return
  const dialog = DialogPlugin.confirm({
    header: t('assistant.log.voiceDeleteTitle'),
    body: t('assistant.log.voiceDeleteBody', {
      title: s.title || t('assistant.log.voiceUntitled'),
    }),
    theme: 'warning',
    confirmBtn: { content: t('assistant.log.voiceDelete'), theme: 'danger' },
    cancelBtn: t('assistant.log.voiceCancel'),
    onConfirm: async () => {
      dialog.destroy()
      await removeVoiceSession(s)
    },
  })
}

async function removeVoiceSession(s: VoiceSessionItem) {
  if (deletingVoiceIds.value.includes(s.id)) return
  deletingVoiceIds.value = [...deletingVoiceIds.value, s.id]
  try {
    await deleteVoiceSession(s.id)
    // 本地移除，记录数与列表即时更新，不整页刷新
    voiceSessions.value = voiceSessions.value.filter((row) => row.id !== s.id)
    // 正在查看的详情若被删除，一并关闭弹窗，避免停留在已删数据上
    if (voiceDetailVisible.value && voiceDetailItem.value?.id === s.id) {
      voiceDetailVisible.value = false
      voiceDetailItem.value = null
    }
    MessagePlugin.success(t('assistant.log.voiceDeleteDone'))
  } catch {
    MessagePlugin.error(t('assistant.log.voiceDeleteFailed'))
  } finally {
    deletingVoiceIds.value = deletingVoiceIds.value.filter((id) => id !== s.id)
  }
}

/** 时长展示：{m} 分 {ss} 秒 */
function fmtVoiceDuration(seconds: number): string {
  const total = Math.max(0, Math.round(seconds || 0))
  const m = Math.floor(total / 60)
  const s = String(total % 60).padStart(2, '0')
  return t('assistant.log.voiceDuration', { m, s })
}

// ---- 语音对话详情：点列表行加载该会话的消息全文 ----
interface VoiceDetailMessage {
  id: string
  role: 'user' | 'assistant'
  content: string
}

const voiceDetailVisible = ref(false)
const voiceDetailLoading = ref(false)
const voiceDetailError = ref(false)
const voiceDetailItem = ref<VoiceSessionItem | null>(null)
const voiceDetailMessages = ref<VoiceDetailMessage[]>([])
const voiceDetailTitle = computed(
  () => voiceDetailItem.value?.title || t('assistant.log.voiceUntitled'),
)

async function openVoiceDetail(s: VoiceSessionItem) {
  voiceDetailItem.value = s
  voiceDetailVisible.value = true
  voiceDetailLoading.value = true
  voiceDetailError.value = false
  voiceDetailMessages.value = []
  try {
    const res: any = await getMessageList({ session_id: s.id, limit: 200, created_at: '' })
    const rows = Array.isArray(res?.data) ? res.data : []
    voiceDetailMessages.value = rows
      .filter((m: any) =>
        (m?.role === 'user' || m?.role === 'assistant') &&
        typeof m?.content === 'string' &&
        m.content.trim() !== '',
      )
      .map((m: any) => ({ id: String(m.id || ''), role: m.role, content: m.content }))
  } catch {
    voiceDetailError.value = true
  } finally {
    voiceDetailLoading.value = false
  }
}

/** 语音记录时间：今天 HH:MM，其余 MM-DD HH:MM */
function fmtVoiceTime(iso: string): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  const hh = String(d.getHours()).padStart(2, '0')
  const mm = String(d.getMinutes()).padStart(2, '0')
  const now = new Date()
  const sameDay = d.getFullYear() === now.getFullYear() && d.getMonth() === now.getMonth() && d.getDate() === now.getDate()
  if (sameDay) return `${t('assistant.log.today')} ${hh}:${mm}`
  return `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${hh}:${mm}`
}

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

// ---- 推送分组：按浏览器本地自然日拆成 今天 / 昨天 / 更早 ----
type PushGroupKey = 'today' | 'yesterday' | 'earlier'

// 非「今天」分组默认只露出前几条，可展开查看全部（对齐原型：昨天折叠 2 条）
const PUSH_GROUP_PREVIEW = 2
const expandedGroups = ref<Record<PushGroupKey, boolean>>({ today: true, yesterday: false, earlier: false })

function togglePushGroup(key: PushGroupKey) {
  expandedGroups.value = { ...expandedGroups.value, [key]: !expandedGroups.value[key] }
}

/** 本地自然日 00:00 的时间戳（按浏览器时区，而非 UTC） */
function startOfLocalDay(d: Date): number {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
}

const pushGroups = computed(() => {
  const now = new Date()
  const todayStart = startOfLocalDay(now)
  const yesterdayStart = startOfLocalDay(new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1))
  const buckets: Record<PushGroupKey, PushLogEntry[]> = { today: [], yesterday: [], earlier: [] }
  const totals: Record<PushGroupKey, number> = { today: 0, yesterday: 0, earlier: 0 }
  for (const r of pushes.value) {
    const ts = new Date(r.created_at).getTime()
    // 时间无法解析的归入「更早」，绝不误算进今天
    const key: PushGroupKey =
      Number.isNaN(ts) || ts < yesterdayStart ? 'earlier' : ts < todayStart ? 'yesterday' : 'today'
    totals[key] += 1
    if (!blockedOnly.value || r.outcome !== 'sent') buckets[key].push(r)
  }
  const defs: { key: PushGroupKey; label: string }[] = [
    { key: 'today', label: t('assistant.log.today') },
    { key: 'yesterday', label: t('assistant.log.yesterday') },
    { key: 'earlier', label: t('assistant.log.earlier') },
  ]
  return defs
    // 昨天 / 更早为空时不渲染空卡片；今天始终保留，明确展示「今天 0 次尝试」
    .filter((d) => d.key === 'today' || totals[d.key] > 0)
    .map((d) => {
      const all = buckets[d.key].map((r) => ({
        ...r,
        // 更早的记录补上日期，避免只看到时分而误判成今天
        time: d.key === 'earlier' ? fmtDate(r.created_at) : fmtTime(r.created_at),
      }))
      const collapsible = d.key !== 'today'
      const expanded = expandedGroups.value[d.key]
      return {
        ...d,
        total: totals[d.key],
        rows: collapsible && !expanded ? all.slice(0, PUSH_GROUP_PREVIEW) : all,
        canToggle: collapsible && all.length > PUSH_GROUP_PREVIEW,
      }
    })
})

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
    case 'session_expired': return t('assistant.log.outcomeSessionExpired')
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
  if (outcome === 'daily_limit' || outcome === 'session_expired') return 'pill--warn'
  return ''
}

async function loadCategory(cat: Category) {
  // 已加载过（含空结果）直接命中缓存；请求失败不标记，下次点击可重试
  if (loadedCategories.value.has(cat)) return
  try {
    if (cat === 'push') {
      const res = await listPushes(7)
      // 展示时间在分组时按组计算（今天/昨天只显示时分，更早补日期），这里保留原始条目
      pushes.value = res.items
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

  &__more {
    margin-left: auto;
    padding: 0;
    border: none;
    background: transparent;
    font-size: 11px;
    color: var(--td-text-color-placeholder);
    cursor: pointer;

    &:hover { color: var(--td-brand-color); }
  }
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

/* ===== 记录页二级切换 + 语音对话记录（纸感令牌，尺寸走 --app-*） ===== */
.rec-tabs {
  display: flex;
  align-items: center;
  gap: var(--app-space-4);
  border-bottom: 1px solid var(--sop-line);
  margin-bottom: var(--app-space-3);
}

.rec-tab {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-1);
  height: 34px;
  padding: 0 2px;
  border: none;
  background: transparent;
  color: var(--sop-muted);
  font-size: var(--app-text-sm);
  cursor: pointer;
  transition: color var(--app-motion-base);

  &:hover { color: var(--sop-ink); }

  &.is-on {
    color: var(--sop-ink);
    font-weight: 600;

    &::after {
      content: '';
      position: absolute;
      right: 0;
      bottom: 0;
      left: 0;
      height: 1.5px;
      background: var(--sop-moss);
    }
  }
}

.rec-tab__n {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 16px;
  height: 16px;
  padding: 0 5px;
  border-radius: var(--app-radius-pill);
  background: var(--sop-surface-mute);
  color: var(--sop-slate);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
}

.voice-note {
  margin: 0 0 var(--app-space-3);
  font-size: var(--app-text-xs);
  line-height: 1.6;
  color: var(--sop-muted);
}

.voice-row {
  display: flex;
  gap: var(--app-space-3);
  padding: var(--app-space-3);
  margin-bottom: var(--app-space-2);
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-xl);
  background: var(--sop-card);
  cursor: pointer;
  transition: border-color var(--app-motion-base), box-shadow var(--app-motion-base);

  &:hover {
    border-color: var(--sop-line-2);
    box-shadow: var(--sop-shadow-panel);
  }

  &:focus-visible {
    outline: 2px solid var(--sop-moss);
    outline-offset: -2px;
  }
}

/* ===== 语音对话详情弹窗 ===== */
.voice-detail__meta {
  display: flex;
  align-items: center;
  gap: var(--app-space-1);
  margin-bottom: var(--app-space-3);
  font-family: var(--sop-mono);
  font-size: var(--app-text-xs);
  color: var(--sop-muted);
}

.voice-detail__dot {
  color: var(--sop-line-2);
}

.voice-detail__state {
  padding: var(--app-space-10) 0;
  text-align: center;
  font-size: var(--app-text-sm);
  color: var(--sop-muted);
}

.voice-detail__list {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
  max-height: 56vh;
  overflow-y: auto;
  /* 滚动不外溢到弹窗背后的页面 */
  overscroll-behavior: contain;
  padding-right: var(--app-space-2);
  /* 细滚动条：默认隐藏，悬停列表时显现，与纸张风格协调 */
  scrollbar-width: thin;
  scrollbar-color: transparent transparent;

  &:hover {
    scrollbar-color: color-mix(in srgb, var(--sop-muted) 42%, transparent) transparent;
  }

  &::-webkit-scrollbar {
    width: 6px;
  }

  &::-webkit-scrollbar-track {
    background: transparent;
  }

  &::-webkit-scrollbar-thumb {
    border-radius: var(--app-radius-pill);
    background: transparent;
  }

  &:hover::-webkit-scrollbar-thumb {
    background: color-mix(in srgb, var(--sop-muted) 42%, transparent);
  }

  &::-webkit-scrollbar-thumb:hover {
    background: var(--sop-muted);
  }
}

.voice-detail__msg {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-1);
  max-width: 88%;

  &.is-user {
    align-self: flex-end;
    align-items: flex-end;

    .voice-detail__text {
      border-radius: var(--app-radius-xl) var(--app-radius-xl) var(--app-radius-xs) var(--app-radius-xl);
      background: var(--sop-moss-tint);
      border-color: var(--sop-moss-tint);
    }
  }

  &.is-assistant {
    align-self: flex-start;

    .voice-detail__text {
      border-radius: var(--app-radius-xl) var(--app-radius-xl) var(--app-radius-xl) var(--app-radius-xs);
      background: var(--sop-surface-soft);
      border-color: var(--sop-line);
    }
  }
}

.voice-detail__role {
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

.voice-detail__text {
  padding: var(--app-space-2) var(--app-space-3);
  border: 1px solid var(--sop-line);
  font-size: var(--app-text-base);
  line-height: 1.7;
  color: var(--sop-ink);
  white-space: pre-wrap;
  word-break: break-word;
}

.voice-row__time {
  flex: 0 0 auto;
  width: 92px;
  padding-top: 2px;
  font-family: var(--sop-mono);
  font-size: var(--app-text-xs);
  color: var(--sop-muted);
}

.voice-row__main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: var(--app-space-1);
}

.voice-row__head {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

.voice-row__title {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: var(--app-text-md);
  font-weight: 500;
  color: var(--sop-ink);
}

.voice-row__dur {
  flex: 0 0 auto;
  font-family: var(--sop-mono);
  font-size: var(--app-text-xs);
  color: var(--sop-muted);
}

.voice-row__del {
  flex: 0 0 auto;
  align-self: center;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  padding: 0;
  border: none;
  border-radius: var(--app-radius-pill);
  background: transparent;
  color: var(--sop-muted);
  cursor: pointer;
  transition: color var(--app-motion-base), background var(--app-motion-base);

  &:hover {
    background: var(--td-error-color-1);
    color: var(--td-error-color);
  }

  &:focus-visible {
    outline: 2px solid var(--sop-moss);
    outline-offset: -2px;
  }

  &:disabled {
    opacity: 0.5;
    cursor: default;
  }
}

.voice-row__snippet {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: var(--app-text-sm);
  color: var(--sop-ink-2);
}

.voice-empty {
  padding: var(--app-space-10) 0;
  text-align: center;
}
</style>
