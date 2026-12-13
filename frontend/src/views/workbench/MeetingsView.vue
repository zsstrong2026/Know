<template>
  <!--
    会议记录：列表与详情共用同一个视图组件（路由 props 分流）。

    详情页本体在 MeetingDetail；这里只把 recordingId 传下去并接住返回事件，
    列表侧的轮询与数据在这个分支下必须停掉（见下方 watch）。
  -->
  <!-- 详情页套一层白底卡片壳（原型 .surface）：圆角 + 描边 + 投影 -->
  <section v-if="recordingId" class="wb-surface">
    <MeetingDetail :recording-id="recordingId" @back="backToList" />
  </section>

  <section v-else class="wb-page wb-paper">
    <!-- 开篇简报：回声做什么 + 四格状态统计（点击即筛选） -->
    <section class="brief">
      <div>
        <div class="eyebrow">
          <span class="pulse" />
          <span>ECHO · RECORDINGS</span>
          <span class="eyebrow-date">{{ todayText }}</span>
        </div>
        <h1>{{ $t('workbench.meeting.title') }} · <em>{{ records.length }}</em> {{ $t('workbench.paper.unit') }}</h1>
        <p class="brief-sub">{{ $t('workbench.meeting.subtitle') }}</p>
        <div class="chips">
          <span class="chip"><i />{{ $t('workbench.paper.echoPipe') }}</span>
          <span class="chip chip--ghost">{{ asrLabel }}</span>
        </div>
      </div>
      <div class="stats">
        <button
          type="button"
          class="stat stat--all"
          :class="{ 'is-on': filter === 'all' }"
          @click="filter = 'all'"
        >
          <span class="stat-k s-today"><i />{{ $t('workbench.paper.echoAll') }}</span>
          <span class="stat-v">{{ records.length }}<small>{{ $t('workbench.paper.unit') }}</small></span>
        </button>
        <button
          type="button"
          class="stat"
          :class="{ 'is-on': filter === 'ready' }"
          @click="filter = 'ready'"
        >
          <span class="stat-k s-week"><i />{{ $t('workbench.paper.echoReady') }}</span>
          <span class="stat-v">{{ echoCounts.ready }}<small>{{ $t('workbench.paper.unit') }}</small></span>
        </button>
        <button
          type="button"
          class="stat"
          :class="{ 'is-on': filter === 'busy' }"
          @click="filter = 'busy'"
        >
          <span class="stat-k s-pending"><i />{{ $t('workbench.paper.echoBusy') }}</span>
          <span class="stat-v">{{ echoCounts.busy }}<small>{{ $t('workbench.paper.unit') }}</small></span>
        </button>
        <button
          type="button"
          class="stat"
          :class="{ 'is-on': filter === 'issue' }"
          @click="filter = 'issue'"
        >
          <span class="stat-k s-star"><i />{{ $t('workbench.paper.echoIssue') }}</span>
          <span class="stat-v">{{ echoCounts.issue }}<small>{{ $t('workbench.paper.unit') }}</small></span>
        </button>
      </div>
    </section>

    <div class="paper-toolbar">
      <!-- 状态筛选：胶囊带计数，与简报的四格同口径 -->
      <button
        v-for="option in filterOptions"
        :key="option.value"
        type="button"
        class="pill"
        :class="{ 'is-on': filter === option.value }"
        @click="filter = option.value"
      >
        {{ option.label }} <span class="caret">{{ option.count }}</span>
      </button>
      <span class="tool-sep" />
      <!-- 名称关键词：与状态筛选叠加生效，输入即过滤（数据已在前端） -->
      <t-input
        v-model="keyword"
        class="list-search"
        :placeholder="$t('workbench.meeting.search.placeholder')"
        clearable
      >
        <template #prefix-icon><t-icon name="search" /></template>
      </t-input>
      <!-- 创建日期区间：按本地日期比较，起止都包含当天 -->
      <t-date-range-picker
        v-model="dateRange"
        class="list-date"
        value-type="YYYY-MM-DD"
        clearable
        :placeholder="[
          $t('workbench.meeting.search.dateStart'),
          $t('workbench.meeting.search.dateEnd'),
        ]"
      />
      <span class="spacer" />
      <span class="meta">{{ $t('workbench.meeting.total', { count: visible.length }) }}</span>
      <!-- 语音转写状态：默认不启动 ASR sidecar，未就绪时点这里看启动指引 -->
      <button
        type="button"
        class="asr-chip"
        :class="asrChipClass"
        :title="asrLabel"
        @click="openAsrHelp"
      >
        <i class="asr-dot" />
        <span>{{ asrLabel }}</span>
      </button>
      <t-button theme="primary" @click="openCreate">
        <template #icon><t-icon name="add" /></template>
        {{ $t('workbench.meeting.new') }}
      </t-button>
    </div>

    <div v-if="loading && records.length === 0" class="wb-loading">
      <t-loading :loading="true" size="small" />
    </div>

    <div v-else-if="records.length === 0" class="wb-empty">
      <div class="empty-glyph"><t-icon name="microphone" size="26px" /></div>
      <div class="empty-title">{{ $t('workbench.meeting.empty.title') }}</div>
      <div class="empty-sub">{{ $t('workbench.meeting.empty.hint') }}</div>
      <t-button size="small" theme="primary" @click="openCreate">
        {{ $t('workbench.meeting.empty.action') }}
      </t-button>
    </div>

    <div v-else-if="visible.length === 0" class="wb-empty">
      <div class="empty-title">{{ $t('workbench.meeting.filterEmpty.title') }}</div>
      <div class="empty-sub">{{ $t('workbench.meeting.filterEmpty.hint') }}</div>
      <t-button size="small" variant="outline" @click="resetFilters">
        {{ $t('workbench.meeting.resetFilters') }}
      </t-button>
    </div>

    <div v-else class="columns">
      <div class="list-scroll">
      <div class="paper-group-head">
        <b>{{ $t('workbench.paper.echoAll') }}</b>
        <span class="n">{{ visible.length }}</span>
      </div>
      <article
        v-for="row in visible"
        :key="row.id"
        class="mcard"
        role="button"
        tabindex="0"
        @click="openRecord(row)"
        @keydown.enter.prevent="openRecord(row)"
        @keydown.space.prevent="openRecord(row)"
      >
        <div class="mcard-glyph" :class="glyphTone(row)">
          <t-icon :name="glyphIcon(row)" size="20px" />
        </div>

        <div class="mcard-main">
          <div class="mcard-title">{{ row.title || $t('workbench.meeting.untitled') }}</div>
          <div class="mcard-meta">
            <span class="mcard-src">
              <t-icon :name="row.source === 'mic' ? 'microphone' : 'upload'" size="12px" />
              {{ $t(`workbench.meeting.source.${row.source}`) }}
            </span>
            <template v-if="failureNote(row)">
              <span class="sep" />
              <span class="mcard-note">{{ failureNote(row) }}</span>
            </template>
            <!-- 草稿补一段「已有几段」：用户靠它判断上次录到哪了 -->
            <template v-else-if="row.status === 'draft'">
              <span class="sep" />
              <span class="mcard-note">
                {{ $t('workbench.meeting.draft.partCount', { count: row.parts?.length ?? 0 }) }}
              </span>
            </template>
          </div>
        </div>

        <div class="mcard-prog">
          <div v-if="progressOf(row) !== null" class="bar">
            <i :style="{ width: `${progressOf(row)}%` }" />
          </div>
          <span class="tag" :class="tagTone(row)">{{ statusLabel(row) }}</span>
        </div>

        <div class="mcard-right">
          <span class="mcard-date">{{ formatDate(row.created_at) }}</span>
          <span class="mcard-dur">{{ formatDuration(row.duration_ms) }}</span>
          <!-- 删除放在卡片右上：列表是清理失败记录的唯一入口，没有它坏记录会永远堆在这里 -->
          <button
            class="mcard-del"
            :title="$t('workbench.meeting.delete.action')"
            :aria-label="$t('workbench.meeting.delete.action')"
            @click.stop="confirmDelete(row)"
            @keydown.enter.stop.prevent="confirmDelete(row)"
          >
            <t-icon name="delete" size="14px" />
          </button>
        </div>
      </article>
      </div>

      <!-- 侧记：本页统计全部来自当前列表，不额外请求 -->
      <aside class="rail">
        <div class="panel">
          <div class="panel-head">
            <span>{{ $t('workbench.paper.echoSnapshot') }}</span>
            <span class="more">SNAPSHOT</span>
          </div>
          <div class="mini-row">
            <span class="t">{{ $t('workbench.paper.echoWeekRecs') }}</span>
            <span class="n">{{ echoStats.week }}</span>
          </div>
          <div class="mini-row">
            <span class="t">{{ $t('workbench.paper.echoTotalDuration') }}</span>
            <span class="n">{{ echoStats.duration }}</span>
          </div>
          <div class="mini-row">
            <span class="t">{{ $t('workbench.paper.echoSynced') }}</span>
            <span class="n">{{ echoStats.synced }}</span>
          </div>
          <div class="mini-row">
            <span class="t">{{ $t('workbench.paper.echoBusy') }}</span>
            <span class="n">{{ echoCounts.busy }}</span>
          </div>
        </div>
        <p class="rail-note">{{ $t('workbench.paper.echoRailNote') }}</p>
      </aside>
    </div>

    <MeetingNewDrawer v-model:visible="drawerOpen" :draft="draftForDrawer" @created="onCreated" />

    <!-- 语音转写服务：未就绪时给一键安装/命令，就绪时管理员可关闭以释放资源 -->
    <t-dialog
      v-model:visible="asrDialogOpen"
      :header="t('workbench.meeting.asr.dialogTitle')"
      :footer="false"
      width="540px"
      :close-on-overlay-click="!asrInstalling && !asrStopping"
    >
      <!-- 服务已就绪：说明如何关闭（仅管理员有开关，普通成员只能看状态） -->
      <template v-if="asrReady">
        <p class="asr-dialog-body">{{ t('workbench.meeting.asr.runningBody') }}</p>
        <p class="asr-dialog-note">{{ t('workbench.meeting.asr.runningNote') }}</p>
      </template>

      <!-- 未就绪：区分「从未安装」与「已安装但已关闭」 -->
      <template v-else>
        <p class="asr-dialog-body">
          {{ asrInstalled ? t('workbench.meeting.asr.stoppedBody') : t('workbench.meeting.asr.dialogBody') }}
        </p>
        <div v-if="!asrInstalled" class="asr-command">
          <code>{{ ASR_START_COMMAND }}</code>
          <t-button size="small" variant="outline" @click="copyAsrCommand">
            {{ t('workbench.meeting.asr.copy') }}
          </t-button>
        </div>

        <!-- 分阶段进度：每个阶段一行，完成后打勾，失败时标红并展示原因 -->
        <ol v-if="showInstallProgress" class="asr-steps">
          <li
            v-for="step in installSteps"
            :key="step.key"
            class="asr-step"
            :class="`is-${step.status}`"
          >
            <i class="asr-step-dot">
              <t-icon v-if="step.status === 'done'" name="check" size="12px" />
              <t-icon v-else-if="step.status === 'failed'" name="close" size="12px" />
            </i>
            <span class="asr-step-label">{{ step.label }}</span>
          </li>
        </ol>
        <p v-if="installError" class="asr-install-error">{{ installError }}</p>
        <p class="asr-dialog-note">{{ asrDialogNote }}</p>
      </template>

      <div class="asr-dialog-actions">
        <!-- 就绪状态：管理员可关闭服务释放内存与 CPU；普通成员看到提示 -->
        <template v-if="asrReady">
          <t-button
            v-if="canManageASR"
            theme="danger"
            variant="outline"
            :loading="asrStopping"
            :disabled="asrChecking || asrStopping"
            @click="stopASR"
          >
            {{ asrStopping ? t('workbench.meeting.asr.stopping') : t('workbench.meeting.asr.stop') }}
          </t-button>
          <span v-else class="asr-admin-hint">{{ t('workbench.meeting.asr.adminOnly') }}</span>
        </template>

        <!-- 未就绪：管理员可一键安装或启动已安装的服务；普通成员只看到重试提示 -->
        <template v-else>
          <t-button
            v-if="canManageASR"
            theme="primary"
            :loading="asrInstalling"
            :disabled="asrChecking || asrInstalling || asrStatus?.enabled === false"
            @click="installASR"
          >
            {{ asrButtonLabel }}
          </t-button>
          <span v-else class="asr-admin-hint">{{ t('workbench.meeting.asr.adminOnly') }}</span>
        </template>

        <t-button
          variant="outline"
          :loading="asrChecking"
          :disabled="asrInstalling || asrStopping"
          @click="recheckASR"
        >
          {{ t('workbench.meeting.asr.recheck') }}
        </t-button>
        <t-button variant="text" :disabled="asrInstalling || asrStopping" @click="asrDialogOpen = false">
          {{ t('workbench.meeting.asr.close') }}
        </t-button>
      </div>
    </t-dialog>
  </section>
</template>

<script setup lang="ts">
/**
 * 会议记录列表。
 *
 * 轮询策略：只有存在非终态记录时才每 2 秒回源一次。终态（ready / partial /
 * failed / cancelled）不会自行变化，继续轮询只会白白打接口；全部终态后
 * 立刻清掉定时器，用户下次进来或新建记录时再启动。
 *
 * 列表与详情共用本组件，而 `WorkbenchLayout` 的 `<RouterView />` 不带 key，
 * 路由切换时 Vue 会复用同一个实例：`onMounted` 只跑一次，所以必须监听
 * `recordingId` 自己收拾轮询与列表数据（见下面的 watch）。
 *
 * 列表接口一次最多 200 条且不含 segments/summary（体积大），筛选与检索
 * 都在前端做，不再引入分页状态。
 */
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
import MeetingNewDrawer from './components/MeetingNewDrawer.vue'
import MeetingDetail from './components/MeetingDetail.vue'
import { deleteMeetingRecording, getMeetingASRStatus, listMeetingRecordings, meetingStatusLabel, startMeetingASRSidecar, stopMeetingASRSidecar } from '@/api/workbench'
import type { MeetingASRInstallStage, MeetingASRStatus } from '@/api/workbench'
import type { MeetingRecording, MeetingStatus } from '@/types/workbench'
import { useAuthStore } from '@/stores/auth'

const props = defineProps<{
  /** 详情路由注入；列表路由为空串 */
  recordingId?: string
}>()

const POLL_MS = 2000

/**
 * 「上传中」多久没动静就算废弃（毫秒）。
 *
 * 录音器每 30 秒上传一片，每片落库都会刷新服务端的 updated_at。这个阈值衡量
 * 的是「本客户端观测到该行多久没有变化」——只做本地时间相减，不拿本地时钟去
 * 比较服务端的 updated_at，因为两者的时钟偏差无法控制：
 *   - 客户端快 30 分钟以上，所有真正在录音的行都会被判定为废弃（灰标签、
 *     轮询被停掉，活跃录音再也刷新不出来）；
 *   - 客户端慢，阈值永远不触发，原来那个「无限轮询」的 bug 原样保留。
 * 所以只用客户端自己的前后两次 Date.now() 之差，时区与时钟偏差都不影响判定。
 * 30 分钟 = 60 个分片周期，足够容忍后台标签页被节流或一次长时间断网。
 */
const STALE_UPLOADING_MS = 30 * 60 * 1000

/** 终态：这些状态下服务端不会再推进，轮询可以停。 */
const TERMINAL: ReadonlySet<MeetingStatus> = new Set<MeetingStatus>([
  'ready',
  'partial',
  'failed',
  'cancelled',
])

const router = useRouter()
const route = useRoute()
const { t, locale } = useI18n()
// 启停 ASR 服务等同操作宿主机 Docker，只有管理员能点；普通成员只能看状态。
const authStore = useAuthStore()
const canManageASR = computed(() => authStore.hasRole('admin'))

/**
 * 从工作台列表点进来的会议条目 id（`?item=`）。
 *
 * 会议条目本身是个容器，列表页的 open() 不会打开编辑器，而是带着这个 query
 * 跳到这里：这里再按 item 过滤、并在只有一条录音时直接进详情。画布/数据库
 * 条目不经过这条路径，行为不变。
 */
const itemFilter = computed(() => String(route.query.item ?? ''))

const records = ref<MeetingRecording[]>([])
const loading = ref(false)
/** 状态筛选：全部 / 已就绪 / 转写中 / 需处理，与简报四格、工具条胶囊同口径。 */
const filter = ref<'all' | 'ready' | 'busy' | 'issue'>('all')
/** 名称关键词：匹配标题（大小写不敏感），与状态、日期筛选同时生效。 */
const keyword = ref('')
/** 创建日期区间 [起, 止]，YYYY-MM-DD；空数组表示不限。 */
const dateRange = ref<string[]>([])
const drawerOpen = ref(false)
/** 抽屉的续录对象：为空是新建模式，非空是打开这条草稿继续录。 */
const draftForDrawer = ref<MeetingRecording | null>(null)

/** 启动命令与服务地址无关：容器只在本地 compose 里，展示给用户复制执行。 */
const ASR_START_COMMAND = 'docker compose --profile meetings up -d asr-sidecar'

/** 语音转写状态：null 表示还没探测过（显示「检测中」）。 */
const asrStatus = ref<MeetingASRStatus | null>(null)
const asrChecking = ref(false)
const asrDialogOpen = ref(false)
/** 一键安装是否在本页进行中（后端状态为准，这里只用于关掉重复点击）。 */
const asrStarting = ref(false)
/** 关闭服务进行中。 */
const asrStopping = ref(false)
/** 轮询安装进度的定时器。 */
let installTimer: ReturnType<typeof setTimeout> | null = null

const asrReady = computed(() => asrStatus.value?.available === true)
/** 容器是否已创建：已装过但被关闭时只显示「启动服务」，不再引导安装。 */
const asrInstalled = computed(() => asrStatus.value?.installed === true)
const installState = computed(() => asrStatus.value?.install ?? null)
const asrInstalling = computed(
  () => asrStarting.value || installState.value?.state === 'installing',
)
/** 按钮文案：未安装→一键安装；已安装但未运行→启动服务；进行中显示动名词。 */
const asrButtonLabel = computed(() => {
  const key = asrInstalled.value
    ? asrInstalling.value
      ? 'workbench.meeting.asr.starting'
      : 'workbench.meeting.asr.start'
    : asrInstalling.value
      ? 'workbench.meeting.asr.installing'
      : 'workbench.meeting.asr.install'
  return t(key)
})
/** 只有真正开始安装后才显示进度清单，避免每次打开弹窗都是一排灰点。 */
const showInstallProgress = computed(
  () => installState.value != null && installState.value.state !== 'idle',
)
const installError = computed(() =>
  installState.value?.state === 'failed' ? installState.value.error ?? '' : '',
)

/**
 * 进度清单的固定顺序。
 *
 * 「等待模型加载」在多数机器上是最长的一段（首次要下 550MB 权重），
 * 单独列出来，用户才不会以为卡在启动容器。
 */
const INSTALL_STAGES: readonly MeetingASRInstallStage[] = [
  'pull-image',
  'create-container',
  'start-container',
  'wait-engine',
]

const installSteps = computed(() => {
  const current = installState.value
  const order = INSTALL_STAGES.indexOf(current?.stage as MeetingASRInstallStage)
  return INSTALL_STAGES.map((stage, index) => {
    let status: 'pending' | 'active' | 'done' | 'failed' = 'pending'
    if (current?.state === 'failed') {
      // 失败：库存在失败那一步标红，之前已完成，之后的仍是待办
      if (index === order) status = 'failed'
      else if (index < order) status = 'done'
    } else if (current?.stage === 'ready') {
      status = 'done'
    } else if (index < order) {
      status = 'done'
    } else if (index === order) {
      // state=done 但阶段仍停在 wait-engine：容器已起、模型还在加载，
      // 这一步继续转圈，直到 asr-status 报 available 才关弹窗。
      status = 'active'
    }
    return { key: stage, label: t(`workbench.meeting.asr.stage.${stage}`), status }
  })
})

const asrChipClass = computed(() => {
  const status = asrStatus.value
  if (!status || asrChecking.value) return 'is-checking'
  if (asrInstalling.value) return 'is-checking'
  if (!status.enabled) return 'is-disabled'
  return status.available ? 'is-ready' : 'is-stopped'
})

const asrLabel = computed(() => {
  const status = asrStatus.value
  if (asrInstalling.value) return t('workbench.meeting.asr.installing')
  if (!status || (asrChecking.value && !status.available)) {
    return t('workbench.meeting.asr.checking')
  }
  if (!status.enabled) return t('workbench.meeting.asr.disabled')
  return status.available
    ? t('workbench.meeting.asr.ready')
    : t('workbench.meeting.asr.stopped')
})

/** 部署已关闭 ASR 时，提示里要说明「光启动容器还不够」。 */
const asrDialogNote = computed(() =>
  asrStatus.value && !asrStatus.value.enabled
    ? t('workbench.meeting.asr.disabledNote')
    : t('workbench.meeting.asr.dialogNote'),
)

/** 重新探测；探测失败按「未启动」处理，宁可提示启动也不放行到必然失败的转写。 */
async function refreshASR(): Promise<boolean> {
  asrChecking.value = true
  try {
    asrStatus.value = await getMeetingASRStatus()
  } catch {
    asrStatus.value = { enabled: true, available: false }
  } finally {
    asrChecking.value = false
  }
  return asrStatus.value?.available === true
}

/** 用到转写时才检查：没就绪就弹启动指引，返回是否放行。 */
async function ensureASR(): Promise<boolean> {
  if (asrStatus.value?.available === true) return true
  if (await refreshASR()) return true
  asrDialogOpen.value = true
  return false
}

function openAsrHelp() {
  asrDialogOpen.value = true
  if (!asrStatus.value) void refreshASR()
}

async function copyAsrCommand() {
  try {
    await navigator.clipboard.writeText(ASR_START_COMMAND)
    MessagePlugin.success(t('workbench.meeting.asr.copied'))
  } catch {
    // 非安全上下文没有剪切板权限：退化成把命令显示出来让用户手抄
    MessagePlugin.warning(ASR_START_COMMAND)
  }
}

async function recheckASR() {
  if (await refreshASR()) {
    asrDialogOpen.value = false
    MessagePlugin.success(t('workbench.meeting.asr.recheckOk'))
    return
  }
  MessagePlugin.warning(t('workbench.meeting.asr.recheckStill'))
}

/**
 * 一键安装：触发后端安装，然后轮询 asr-status 直到就绪 / 失败 / 超时。
 *
 * 首次安装要拉约 3.9GB 镜像再下载 550MB 模型，因此上限给 20 分钟；
 * 超时不等于失败——安装可能仍在后端进行，保留「重新检测」让用户稍后再点。
 */
async function installASR() {
  asrStarting.value = true
  try {
    await startMeetingASRSidecar()
    pollInstall()
  } catch (err) {
    // 501（部署不支持）或容器控制失败：把后端原因直接展示，命令仍在弹窗里可复制
    asrStarting.value = false
    const detail = (err as { message?: string })?.message
    MessagePlugin.error(detail || t('workbench.meeting.asr.startFailed'))
  }
}

/**
 * 轮询安装进度。
 *
 * 用 setTimeout 串行而不是 setInterval：单次探测本身有限时，固定间隔会把
 * 请求堆在一起，看上去反而像卡住。
 */
function pollInstall() {
  stopInstallPolling()
  const deadline = Date.now() + 20 * 60 * 1000
  const tick = async () => {
    if (disposed) return
    if (await refreshASR()) {
      asrStarting.value = false
      stopInstallPolling()
      asrDialogOpen.value = false
      MessagePlugin.success(t('workbench.meeting.asr.recheckOk'))
      return
    }
    const state = asrStatus.value?.install?.state
    if (state === 'failed') {
      asrStarting.value = false
      stopInstallPolling()
      MessagePlugin.error(asrStatus.value?.install?.error || t('workbench.meeting.asr.startFailed'))
      return
    }
    if (Date.now() > deadline) {
      asrStarting.value = false
      stopInstallPolling()
      MessagePlugin.warning(t('workbench.meeting.asr.startTimeout'))
      return
    }
    installTimer = setTimeout(tick, 3000)
  }
  void tick()
}

function stopInstallPolling() {
  if (installTimer) {
    clearTimeout(installTimer)
    installTimer = null
  }
}

/**
 * 关闭语音转写服务以释放内存与 CPU。
 *
 * 只停容器，镜像与模型卷都保留，下次「一键安装」无需重新下载。
 * 后端在仍有转写任务时返回 409，这里把原因展示给用户，让他先等待或取消。
 */
function stopASR() {
  const dialog = DialogPlugin.confirm({
    header: t('workbench.meeting.asr.stopTitle'),
    body: t('workbench.meeting.asr.stopBody'),
    confirmBtn: t('workbench.meeting.asr.stop'),
    cancelBtn: t('workbench.meeting.asr.cancel'),
    theme: 'danger',
    onConfirm: async () => {
      dialog.hide()
      asrStopping.value = true
      try {
        await stopMeetingASRSidecar()
        await refreshASR()
        MessagePlugin.success(t('workbench.meeting.asr.stopDone'))
      } catch (err) {
        // 409：还有转写任务；其余为 Docker 控制失败，都直接透出后端原因
        const detail = (err as { message?: string })?.message
        MessagePlugin.error(detail || t('workbench.meeting.asr.stopFailed'))
      } finally {
        asrStopping.value = false
      }
    },
  })
}

let timer: ReturnType<typeof setInterval> | null = null
/** 组件是否已销毁：迟到的异步结果不得再写状态、重启轮询。 */
let disposed = false
/** 请求代次：详情分支的旧请求晚到时，不能把列表数据又填回去。 */
let loadToken = 0

/**
 * 每行 uploading 记录的「客户端观测快照」：id → 首次看到该行的时间 + 当时
 * 服务端给的 updated_at。判定废弃只看本客户端观测了多久没变化，避免拿本地
 * 时钟去比服务端时间戳（时钟偏差会让判定整体失效）。
 *
 * 必须随组件实例存在（setup 作用域内的普通 Map）：换实例 = 换观测者，
 * 沿用上一实例的 firstSeen 会让新页面一进来就把行判成废弃。
 */
const uploadWatch = new Map<string, { updatedAt: string; firstSeen: number }>()

/**
 * 用最新一次列表结果刷新观测快照。
 *
 * - 首次见到某条 uploading：记录「本客户端第一眼看到它」的时刻；
 * - updated_at 变了：服务端 worker 刚摸过这行，刷新两个字段，重新计时；
 * - 不再出现的 id（转终态、被删除）：删掉条目，Map 不会无限增长。
 */
function syncUploadWatch(rows: MeetingRecording[]) {
  const seen = new Set<string>()
  for (const row of rows) {
    if (row.status !== 'uploading') continue
    seen.add(row.id)
    const watch = uploadWatch.get(row.id)
    if (!watch || watch.updatedAt !== row.updated_at) {
      uploadWatch.set(row.id, { updatedAt: row.updated_at, firstSeen: Date.now() })
    }
  }
  for (const id of uploadWatch.keys()) {
    if (!seen.has(id)) uploadWatch.delete(id)
  }
}

/**
 * 上传中断的判定：uploading 且本客户端持续观测到它没有任何变化。
 *
 * 残留缺口：卡在 queued / transcribing 的行（worker 已死）依旧会被当成
 * 「活着」而无限轮询。这类僵尸行只有后端扫尾任务能收敛，本视图无从判断
 * （它看不到 worker 的心跳），所以不在前端猜。
 */
function isAbandonedUploading(row: MeetingRecording): boolean {
  if (row.status !== 'uploading') return false
  const watch = uploadWatch.get(row.id)
  if (!watch) return false
  // updated_at 变化过 → 服务端还有人在推进这一行，快照已在 syncUploadWatch 重置
  if (watch.updatedAt !== row.updated_at) return false
  // 只用客户端自己的两次 Date.now() 相减，不拿本地时钟比对服务端时间戳
  return Date.now() - watch.firstSeen > STALE_UPLOADING_MS
}

/** 还会自己变化的记录：非终态且不是被遗弃的 uploading，且不是草稿。 */
function isAlive(row: MeetingRecording): boolean {
  // 草稿不会自己变化：它只在用户操作时前进。把它算进轮询会让列表在草稿存在
  // 期间每 2 秒打一次接口，而草稿可能一放就是好几天。
  if (row.status === 'draft') return false
  return !TERMINAL.has(row.status) && !isAbandonedUploading(row)
}

const visible = computed(() => {
  // `?item=` 是「只看这个会议条目」的入口（工作台列表跳过来的），优先于状态过滤。
  let rows = itemFilter.value
    ? records.value.filter((row) => row.item_id === itemFilter.value)
    : records.value
  // 四档状态：已就绪 / 转写中（含上传）/ 需处理（部分完成或失败）
  if (filter.value === 'ready') rows = rows.filter((row) => row.status === 'ready')
  else if (filter.value === 'busy') rows = rows.filter(isBusyRow)
  else if (filter.value === 'issue') {
    rows = rows.filter((row) => row.status === 'partial' || row.status === 'failed')
  }

  // 名称关键词：标题里包含即可（忽略大小写与首尾空白）
  const needle = keyword.value.trim().toLowerCase()
  if (needle) {
    rows = rows.filter((row) => (row.title || '').toLowerCase().includes(needle))
  }

  // 日期区间：按本地日期闭区间比较，避免用 UTC 截断导致跨时区错位一天
  const [start, end] = dateRange.value ?? []
  if (start || end) {
    rows = rows.filter((row) => {
      const day = localDate(row.created_at)
      if (!day) return false
      if (start && day < start) return false
      if (end && day > end) return false
      return true
    })
  }
  return rows
})

/** 转写中：服务端还在推进，且不是草稿、也不是中途断掉的上传。 */
function isBusyRow(row: MeetingRecording): boolean {
  return !TERMINAL.has(row.status) && row.status !== 'draft' && !isAbandonedUploading(row)
}

/** 简报四格与工具条胶囊的计数口径，和 visible 的筛选保持一致。 */
const echoCounts = computed(() => ({
  ready: records.value.filter((row) => row.status === 'ready').length,
  busy: records.value.filter(isBusyRow).length,
  issue: records.value.filter((row) => row.status === 'partial' || row.status === 'failed').length,
}))

const filterOptions = computed(() => [
  { value: 'all' as const, label: t('workbench.paper.echoAll'), count: records.value.length },
  { value: 'ready' as const, label: t('workbench.paper.echoReady'), count: echoCounts.value.ready },
  { value: 'busy' as const, label: t('workbench.paper.echoBusy'), count: echoCounts.value.busy },
  { value: 'issue' as const, label: t('workbench.paper.echoIssue'), count: echoCounts.value.issue },
])

/** 侧记统计：本周录音数、累计时长、已同步事项数，口径与列表一致。 */
const echoStats = computed(() => {
  const weekStart = new Date()
  weekStart.setHours(0, 0, 0, 0)
  weekStart.setDate(weekStart.getDate() - 6)
  const weekMs = weekStart.getTime()
  let week = 0
  let totalMs = 0
  for (const row of records.value) {
    if (new Date(row.created_at).getTime() >= weekMs) week += 1
    totalMs += row.duration_ms ?? 0
  }
  return {
    week,
    duration: formatDuration(totalMs),
    synced: records.value.filter((row) => row.item_id).length,
  }
})

/** 简报右上角日期：与最近 / 模板 / 总结页同一格式。 */
const todayText = computed(() => {
  const now = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${now.getFullYear()} / ${pad(now.getMonth() + 1)} / ${pad(now.getDate())}`
})

const hasRunning = computed(() => records.value.some(isAlive))

/** 有非终态记录才需要轮询；watch 而不是在 load 里判断，避免重复起两个定时器。 */
watch(hasRunning, (running) => {
  if (running) startPolling()
  else stopPolling()
})

/**
 * `?item=` 变化（从工作台列表点了另一个会议条目）：视图实例被复用、不会重新
 * 挂载，数据也已经在手，直接据此挑一条打开即可。数据还没到时交给 load 的收尾。
 */
watch(itemFilter, () => {
  if (disposed || records.value.length === 0) return
  openSingleRecordingOfItem()
})

/**
 * 列表 ⇄ 详情切换。
 *
 * 进详情时列表的定时器与数据都失去意义，必须停掉并清空——否则详情占位页上
 * 仍有 2 秒一次的请求在跑；回到列表时实例被复用、`onMounted` 不会再触发，
 * 所以这里补一次 `load()`，`hasRunning` 随结果变化自动起重启轮询。
 */
watch(
  () => props.recordingId,
  (id) => {
    if (disposed) return
    if (id) {
      stopPolling()
      // 代次 +1 让还在飞的列表响应作废，避免它把 records 填回来又拉起轮询
      loadToken += 1
      records.value = []
      // 观测快照跟着列表一起清：回到列表时重新以「第一眼」起算
      uploadWatch.clear()
      loading.value = false
      return
    }
    void load()
  },
)

function startPolling() {
  if (timer !== null) return
  timer = setInterval(() => {
    void load(true)
  }, POLL_MS)
}

function stopPolling() {
  if (timer === null) return
  clearInterval(timer)
  timer = null
}

async function load(silent = false) {
  const token = ++loadToken
  if (!silent) loading.value = true
  try {
    // 取服务端硬上限（200）：检索在前端做，拉得越多，关键词/日期越能覆盖到更早的记录。
    const rows = await listMeetingRecordings(200)
    // 已销毁 / 已切到详情 / 被更新的请求超越：丢弃这次结果
    if (token !== loadToken || disposed || props.recordingId) return
    // 先更新观测快照再替换 records：isAbandonedUploading 依赖快照判断「多久没变」
    syncUploadWatch(rows)
    records.value = rows
    openSingleRecordingOfItem()
  } catch {
    // 轮询失败不打断界面：保留上一份数据，下一次 tick 再试
    if (!silent && token === loadToken && !disposed && !props.recordingId) {
      MessagePlugin.error(t('workbench.meeting.loadFailed'))
    }
  } finally {
    if (!silent && token === loadToken && !disposed) loading.value = false
  }
}

/**
 * `?item=` 入口的收尾：该会议条目下只有一条录音时直接进详情。
 *
 * 只有一条才自动打开是刻意的：多条录音说明用户在这个条目下录过多次，需要自己
 * 挑一条；零条时留在列表（空态引导新建），绝不为了「看起来打开了」而造一条。
 * `replace` 而不是 `push`：从会议列表跳详情不该在浏览器历史里留下中间态；
 * 详情页的「返回」会回到不带 query 的列表。
 */
function openSingleRecordingOfItem() {
  const item = itemFilter.value
  if (!item || props.recordingId) return
  // 草稿不算「可以自动进详情」的那一条：它还没有音频与转写，进详情只会看到
  // 一个空壳；草稿应当在列表里被点开抽屉继续录。
  const matched = records.value.filter((row) => row.item_id === item && row.status !== 'draft')
  if (matched.length !== 1) return
  void router.replace({ name: 'workbenchMeetingDetail', params: { recordingId: matched[0].id } })
}

onMounted(() => {
  // 详情路由直链进入时不要先为空列表打一次接口
  if (!props.recordingId) {
    void load()
    // 语音转写默认不启动：进列表时探测一次，供状态条与新建闸门使用
    void refreshASR()
  }
})

onBeforeUnmount(() => {
  disposed = true
  // 销毁后即使还有迟到的响应也不会再启动新的定时器
  loadToken += 1
  stopPolling()
  // 离开页面不必再探测安装进度：后端安装不受影响，下次进来重新读状态即可
  stopInstallPolling()
})

function openDetail(id: string) {
  void router.push({ name: 'workbenchMeetingDetail', params: { recordingId: id } })
}

/** 新建：先清掉续录对象，否则抽屉会沿用上一次打开的草稿。 */
async function openCreate() {
  // 用到转写时才检查：没就绪先弹启动指引，不把用户送进必然失败的抽屉
  if (!(await ensureASR())) return
  draftForDrawer.value = null
  drawerOpen.value = true
}

/** 卡片点击：草稿去抽屉续录，其余进详情。 */
async function openRecord(row: MeetingRecording) {
  if (row.status === 'draft') {
    // 续录同样依赖转写服务，闸门与新建一致
    if (!(await ensureASR())) return
    draftForDrawer.value = row
    drawerOpen.value = true
    return
  }
  openDetail(row.id)
}

/**
 * 删除一条会议记录（软删 + 删音频，后端已实现）。
 *
 * 为什么要二次确认：删除会连带删掉原始音频，而音频是不可重建的 —— 纪要能重跑，
 * 录音不能重录。列表是清理失败记录的唯一入口（失败记录永远进不了详情页的
 * 正常流程），所以入口必须在这里，但不能一点就走。
 *
 * 删除后本地立即移除那一行，不重拉整个列表：轮询每 2 秒一次，重拉反而会让
 * 卡片先消失再出现。
 */
function confirmDelete(row: MeetingRecording) {
  const dialog = DialogPlugin.confirm({
    header: t('workbench.meeting.delete.title'),
    body: t('workbench.meeting.delete.body', { title: row.title || t('workbench.meeting.untitled') }),
    confirmBtn: t('workbench.meeting.delete.confirm'),
    cancelBtn: t('workbench.meeting.delete.cancel'),
    theme: 'danger',
    onConfirm: async () => {
      dialog.hide()
      try {
        await deleteMeetingRecording(row.id)
        records.value = records.value.filter((item) => item.id !== row.id)
        uploadWatch.delete(row.id)
        MessagePlugin.success(t('workbench.meeting.delete.done'))
      } catch {
        MessagePlugin.error(t('workbench.meeting.delete.failed'))
      }
    },
  })
}

/**
 * 空态里的「查看全部」：同时清掉状态过滤、检索词、日期区间与 `?item=`（会议条目过滤）。
 *
 * 只清 filter 不够：从工作台列表带 `?item=` 进来、而该条目没有录音时，用户点
 * 这个按钮会看到列表还是空的 —— 因为条目过滤仍在生效。
 */
function resetFilters() {
  filter.value = 'all'
  keyword.value = ''
  dateRange.value = []
  if (itemFilter.value) {
    void router.replace({ name: 'workbenchMeetings' })
  }
}

function backToList() {
  void router.push({ name: 'workbenchMeetings' })
}

/** 新建完成：抽屉已在录音/上传后跳转，这里只做一次回源保证卡片就位。 */
function onCreated() {
  void load(true)
}

/** 卡片图标：失败优先用告警色，否则按采集方式区分麦克风与文件。 */
function glyphIcon(row: MeetingRecording): string {
  if (row.status === 'failed') return 'error-circle'
  if (row.status === 'partial') return 'time'
  return row.source === 'mic' ? 'microphone' : 'file'
}

function glyphTone(row: MeetingRecording): string {
  if (row.status === 'failed') return 'is-err'
  if (row.status === 'partial') return 'is-warn'
  return ''
}

/**
 * 状态标签配色：与原型标签同一套语义（绿=就绪、蓝=进行中、橙=部分、红=失败）。
 * 上传中断的记录用灰色：它不会再自己动，不该继续显示成「进行中」的蓝。
 */
function tagTone(row: MeetingRecording): string {
  if (isAbandonedUploading(row)) return 'is-gray'
  const status = row.status
  if (status === 'ready') return 'is-green'
  if (status === 'partial') return 'is-amber'
  if (status === 'failed') return 'is-red'
  if (status === 'cancelled') return 'is-gray'
  // 草稿是「待继续」，不是进行中的流水线，用中性灰避免看起来正在跑
  if (status === 'draft') return 'is-gray'
  return 'is-blue'
}

/**
 * 卡片上的状态文案。
 *
 * 被遗弃的 uploading 单独给一句「上传中断」：它和正在录像的「上传中」在
 * 界面上必须能区分，否则用户会一直等一个永远不会结束的转圈。
 */
function statusLabel(row: MeetingRecording): string {
  if (isAbandonedUploading(row)) return t('workbench.meeting.staleUploading')
  return meetingStatusLabel(row.status, t)
}

/**
 * 进度百分比：仅转写中且有 slice_state 时给出，其余状态不画进度条。
 *
 * done/total 是切片粒度的进度；后端未写 slice_state 时返回 null，
 * 让卡片退化成「只有状态标签」，不画一条永远 0% 的假进度。
 */
function progressOf(row: MeetingRecording): number | null {
  if (row.status !== 'transcribing') return null
  const state = row.slice_state
  if (!state || state.total <= 0) return null
  return Math.min(100, Math.round((state.done / state.total) * 100))
}

/** partial / failed 的内联说明：前者缺片区间，后者服务端错误文案。 */
function failureNote(row: MeetingRecording): string {
  if (row.status === 'partial') {
    const failed = row.slice_state?.failed ?? []
    if (failed.length === 0) return ''
    return t('workbench.meeting.partialNote', { slices: failed.map((n) => n + 1).join(', ') })
  }
  if (row.status === 'failed') return row.error_message || t('workbench.meeting.failedNote')
  return ''
}

/** 时长 mm:ss / h:mm:ss；未知（0）显示破折号，避免出现 00:00 的误导。 */
function formatDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return '—'
  const total = Math.round(ms / 1000)
  const hours = Math.floor(total / 3600)
  const minutes = Math.floor((total % 3600) / 60)
  const seconds = total % 60
  const pad = (n: number) => String(n).padStart(2, '0')
  return hours > 0 ? `${hours}:${pad(minutes)}:${pad(seconds)}` : `${pad(minutes)}:${pad(seconds)}`
}

/** 日期：当语言环境可本地化就用短日期，非法值留空。 */
function formatDate(raw: string): string {
  const time = new Date(raw)
  if (!Number.isFinite(time.getTime())) return ''
  return time.toLocaleDateString(locale.value, { month: 'numeric', day: 'numeric' })
}

/**
 * 取本地日期 YYYY-MM-DD 用于区间比较。
 *
 * 不用 toISOString().slice(0,10)：那是 UTC 日期，东八区 08:00 之前的记录会被
 * 算到前一天，用户在「今天」筛选里看不到刚建的记录。
 */
function localDate(raw: string): string {
  const time = new Date(raw)
  if (!Number.isFinite(time.getTime())) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${time.getFullYear()}-${pad(time.getMonth() + 1)}-${pad(time.getDate())}`
}
</script>

<style lang="less" scoped>
/* 详情页外壳（原型 .surface）：白底圆角卡片，与列表页共用同一视觉层级 */
.wb-surface {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  margin: var(--app-space-2) var(--app-space-2) var(--app-space-3);
  background: var(--sop-card);
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-xl);
  box-shadow: var(--sop-shadow-panel);
  overflow: hidden;
}

.wb-page {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  padding: var(--app-space-5) var(--app-space-6) 0;
  overflow: hidden;
}

.page-head {
  display: flex;
  align-items: flex-start;
  gap: var(--app-space-3);
  margin-bottom: var(--app-space-4);
}

.page-title {
  font-size: var(--app-text-3xl);
  font-weight: 600;
  line-height: 1.3;
  color: var(--sop-ink);
}

.page-sub {
  margin-top: 3px;
  font-size: var(--app-text-sm);
  color: var(--sop-muted);
}

.spacer {
  flex: 1;
}

/* 语音转写状态条：默认灰（未探测/未启动），就绪才绿 */
.asr-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 30px;
  padding: 0 12px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-pill);
  background: var(--sop-card);
  color: var(--sop-ink-2);
  font-size: var(--app-text-xs);
  cursor: pointer;

  .asr-dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--sop-muted);
  }

  &.is-ready .asr-dot {
    background: var(--sop-moss);
  }

  &.is-stopped .asr-dot,
  &.is-disabled .asr-dot {
    background: var(--sop-amber);
  }
}

.asr-dialog-body {
  margin: 0 0 var(--app-space-3);
}

.asr-command {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: 10px 12px;
  background: var(--sop-surface-soft);
  border-radius: var(--app-radius-md);

  code {
    flex: 1;
    font-size: var(--app-text-sm);
    word-break: break-all;
  }
}

.asr-dialog-note {
  margin: var(--app-space-3) 0 0;
  font-size: var(--app-text-xs);
  line-height: 1.6;
  color: var(--sop-muted);
}

/* 分阶段安装进度 */
.asr-steps {
  margin: var(--app-space-3) 0 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
}

.asr-step {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  font-size: var(--app-text-sm);
  color: var(--sop-muted);

  .asr-step-dot {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 16px;
    height: 16px;
    border-radius: 50%;
    border: 1px solid var(--sop-line);
    color: #fff;
  }

  &.is-active {
    color: var(--sop-ink);
    font-weight: 500;

    .asr-step-dot {
      border-color: var(--sop-moss);
      border-top-color: transparent;
      animation: asr-step-spin 0.8s linear infinite;
    }
  }

  &.is-done {
    color: var(--sop-ink-2);

    .asr-step-dot {
      background: var(--sop-moss);
      border-color: var(--sop-moss);
    }
  }

  &.is-failed {
    color: var(--sop-red);

    .asr-step-dot {
      background: var(--sop-red);
      border-color: var(--sop-red);
    }
  }
}

@keyframes asr-step-spin {
  to {
    transform: rotate(360deg);
  }
}

.asr-install-error {
  margin: var(--app-space-2) 0 0;
  font-size: var(--app-text-xs);
  line-height: 1.6;
  color: var(--sop-red);
}

.asr-dialog-actions {
  display: flex;
  justify-content: flex-end;
  align-items: center;
  gap: var(--app-space-2);
  margin-top: var(--app-space-4);
}

/* 普通成员：说明启停由管理员执行，不给他一个点了会 403 的按钮 */
.asr-admin-hint {
  margin-right: auto;
  font-size: var(--app-text-xs);
  color: var(--sop-muted);
}

.list-toolbar {
  display: flex;
  align-items: center;
  gap: var(--app-space-3);
  margin-bottom: var(--app-space-4);
}

/* 检索控件与状态筛选同一行：搜索框可伸缩，日期区间只占固定宽度 */
.list-search {
  width: 220px;
  flex: 0 1 220px;
}

.list-date {
  width: 220px;
  flex: 0 0 220px;
  /* 自带描边由内层 .t-range-input 负责，外层只做宽度约束 */
  background: transparent;
}

.toolbar-meta {
  font-size: var(--app-text-xs);
  color: var(--sop-muted);
  white-space: nowrap;
}

.list-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 0 var(--app-space-1) var(--app-space-6);
}

/* 原型 .rec：图标 / 主信息 / 进度 / 时长四列，卡片形态 */
.mcard {
  display: grid;
  grid-template-columns: 38px minmax(0, 1fr) 148px 80px;
  align-items: center;
  gap: var(--app-space-3);
  padding: 12px 14px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-card);
  cursor: pointer;
  transition:
    border-color var(--app-motion-base) ease,
    box-shadow var(--app-motion-base) ease,
    transform var(--app-motion-base) ease;

  &:hover,
  &:focus-visible {
    border-color: var(--sop-line-2);
    box-shadow: 0 12px 26px -24px rgba(22, 29, 24, 0.65);
    transform: translateY(-1px);
    outline: none;
  }
}

.mcard-glyph {
  width: 38px;
  height: 38px;
  display: grid;
  place-items: center;
  border-radius: var(--app-radius-md);
  background: var(--sop-moss-tint);
  color: var(--sop-moss);

  &.is-warn {
    background: var(--sop-amber-bg);
    color: var(--sop-amber);
  }

  &.is-err {
    background: var(--sop-red-bg);
    color: var(--sop-red);
  }
}

.mcard-main {
  min-width: 0;
}

.mcard-title {
  font-size: var(--app-text-md);
  font-weight: 600;
  color: var(--sop-ink);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.mcard-meta {
  margin-top: 5px;
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  font-size: var(--app-text-xs);
  color: var(--sop-muted);
}

.mcard-src {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.mcard-meta .sep {
  width: 1px;
  height: 10px;
  background: var(--sop-line);
}

.mcard-note {
  color: var(--sop-amber);
}

.mcard-dur {
  font-variant-numeric: tabular-nums;
}

.mcard-prog {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 6px;
}

.bar {
  width: 132px;
  height: 4px;
  border-radius: var(--app-radius-pill);
  background: var(--sop-track);
  overflow: hidden;

  i {
    display: block;
    height: 100%;
    border-radius: var(--app-radius-pill);
    background: var(--sop-moss-bright);
    transition: width 0.4s ease;

    &.is-part {
      background: var(--sop-amber);
    }
  }
}

.tag {
  display: inline-flex;
  align-items: center;
  padding: 2px 7px;
  border-radius: var(--app-radius-pill);
  font-size: var(--app-text-2xs);
  font-weight: 500;
  line-height: 1.6;
  white-space: nowrap;
  background: var(--sop-surface-soft);
  color: var(--sop-ink-2);

  &.is-green {
    background: var(--sop-moss-tint);
    color: var(--sop-moss);
  }

  &.is-blue {
    background: var(--sop-blue-bg);
    color: var(--sop-blue);
  }

  &.is-amber {
    background: var(--sop-amber-bg);
    color: var(--sop-amber);
  }

  &.is-red {
    background: var(--sop-red-bg);
    color: var(--sop-red);
  }

  &.is-gray {
    background: var(--sop-surface-soft);
    color: var(--sop-muted);
  }
}

.mcard-right {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 3px;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.02em;
  color: var(--sop-muted);
}

/* 删除按钮默认不可见：卡片整体是可点区域，常驻一个图标会让误删风险变高。
   悬停/键盘聚焦时才出现，且只在悬停态给 hover 样式。 */
.mcard-del {
  display: grid;
  place-items: center;
  width: 24px;
  height: 24px;
  margin-top: 2px;
  border: none;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--sop-muted);
  cursor: pointer;
  opacity: 0;
  transition: opacity var(--app-motion-fast), background-color var(--app-motion-fast),
    color var(--app-motion-fast);
}

.mcard:hover .mcard-del,
.mcard:focus-within .mcard-del,
.mcard-del:focus-visible {
  opacity: 1;
}

.mcard-del:hover {
  background: var(--sop-red-bg);
  color: var(--sop-red);
}

.wb-loading {
  flex: 1;
  display: grid;
  place-items: center;
}

.wb-empty {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-2);
  text-align: center;
}

.empty-glyph {
  width: 56px;
  height: 56px;
  display: grid;
  place-items: center;
  margin-bottom: var(--app-space-1);
  border-radius: var(--app-radius-xl);
  background: var(--sop-surface-soft);
  color: var(--sop-muted);
}

.empty-title {
  font-size: var(--app-text-xl);
  font-weight: 600;
  color: var(--sop-ink);
}

.empty-sub {
  max-width: 420px;
  font-size: var(--app-text-md);
  color: var(--sop-muted);
}

/* ============ 纸感皮肤：列表页（简报 + 工具条 + 行列表） ============ */
.wb-page.wb-paper {
  display: block;
  padding: var(--app-space-5) var(--app-space-6) var(--app-space-8);
  overflow-y: auto;
  background: var(--sop-paper);
}

/* 工具条里的 TDesign 控件收到与自绘胶囊同一档圆角 */
.wb-page.wb-paper .paper-toolbar :deep(.t-input) {
  border-radius: var(--app-radius-md);
}

/*
 * 日期区间：TDesign 默认是灰框 + 蓝聚焦环，与纸感工具条不是一套语言。
 * 这里统一成 32px 胶囊：细描边、白底、苔绿聚焦环，内层两个输入去掉自带底色。
 */
.wb-page.wb-paper .paper-toolbar :deep(.t-range-input) {
  height: 32px;
  padding: 0 var(--app-space-2) 0 var(--app-space-3);
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-md);
  background: var(--sop-card);
  box-shadow: none;
  transition:
    border-color var(--app-motion-fast) ease,
    box-shadow var(--app-motion-fast) ease;

  &:hover {
    border-color: var(--sop-line-2);
  }
}

/* 展开面板时的高亮：TDesign 会给外层加 --visible，改写成苔绿而不是品牌蓝 */
.wb-page.wb-paper .paper-toolbar :deep(.t-range-input-popup--visible .t-range-input) {
  border-color: color-mix(in srgb, var(--sop-moss) 45%, transparent);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--sop-moss) 6%, transparent);
}

/* 内层输入：去掉 hover 灰底与独立描边，只保留文字本身 */
.wb-page.wb-paper .paper-toolbar :deep(.t-range-input__inner .t-input) {
  padding: 0 var(--app-space-1);
  border: 0;
  background: transparent;
  box-shadow: none;

  &:hover,
  &.t-is-focused {
    background: transparent;
  }
}

.wb-page.wb-paper .paper-toolbar :deep(.t-range-input__inner .t-input__inner) {
  font-size: var(--app-text-xs);
  color: var(--sop-ink);

  &::placeholder {
    color: var(--sop-muted);
  }
}

.wb-page.wb-paper .paper-toolbar :deep(.t-range-input__inner) {
  gap: 2px;
}

/* 分隔符、日历图标、清除按钮：统一成 muted 色，不再有整块灰底 */
.wb-page.wb-paper .paper-toolbar :deep(.t-range-input__inner-separator) {
  color: var(--sop-line-2);
}

.wb-page.wb-paper .paper-toolbar :deep(.t-range-input__prefix .t-icon),
.wb-page.wb-paper .paper-toolbar :deep(.t-range-input__suffix .t-icon) {
  flex-shrink: 0;
  font-size: var(--app-text-lg);
  color: var(--sop-muted);
}

.wb-page.wb-paper .asr-chip {
  height: 32px;
  border-radius: var(--app-radius-md);
  border-color: var(--sop-line);
  background: var(--sop-card);
}

.wb-page.wb-paper .list-scroll {
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
}

/* 录音卡副信息：等宽小字，与设计稿 .rec__meta 同口径 */
.wb-page.wb-paper .mcard-glyph {
  border: 1px solid color-mix(in srgb, var(--sop-moss) 16%, transparent);
  background: var(--sop-moss-tint);
  color: var(--sop-moss);

  &.is-warn {
    border-color: color-mix(in srgb, var(--sop-amber) 22%, transparent);
    background: var(--sop-amber-bg);
    color: var(--sop-amber);
  }

  &.is-err {
    border-color: color-mix(in srgb, var(--sop-red) 22%, transparent);
    background: var(--sop-red-bg);
    color: var(--sop-red);
  }
}

.wb-page.wb-paper .mcard-title {
  font-size: var(--app-text-sm);
  font-weight: 500;
  color: var(--sop-ink);
}

.wb-page.wb-paper .mcard-meta {
  margin-top: 4px;
  gap: var(--app-space-2);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.02em;
  color: var(--sop-muted);
}

.wb-page.wb-paper .mcard-meta .sep {
  background: var(--sop-line);
}

.wb-page.wb-paper .mcard-note {
  color: var(--sop-amber);
}

/* 空态：虚线纸卡，和最近 / 模板页一致 */
.wb-page.wb-paper .wb-empty {
  border: 1px dashed var(--sop-line);
  border-radius: var(--app-radius-xl);
  background: color-mix(in srgb, var(--sop-card) 70%, transparent);
}

.wb-page.wb-paper .empty-title {
  font-family: var(--sop-serif);
  font-size: var(--app-text-lg);
  letter-spacing: 0.04em;
  color: var(--sop-ink);
}

.wb-page.wb-paper .empty-sub {
  color: var(--sop-muted);
}
</style>
