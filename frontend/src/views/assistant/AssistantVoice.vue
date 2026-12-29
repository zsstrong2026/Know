<template>
  <div class="voice-page" :class="{ 'is-fullscreen': fullscreen, 'is-subs-off': !subtitleOn }">
    <!-- 顶部：对话者胶囊 / 计时 / 字幕与全屏 -->
    <header class="voice-top">
      <div class="agent-wrap">
        <button type="button" class="agent-pill" @click.stop="toggleMenu">
          <span class="agent-mark">{{ agentInitial }}</span>
          <span class="agent-name">{{ effectiveAgent.name }}</span>
          <svg class="ic ic--sm" viewBox="0 0 24 24" aria-hidden="true"><path d="m6 9 6 6 6-6" /></svg>
        </button>

        <!-- 对话者 + 转写设置面板 -->
        <div v-if="menuOpen" class="agent-menu" @click.stop>
          <div class="pop-title">{{ t('assistant.voice.agentTitle') }}</div>
          <button
            v-for="a in agentOptions"
            :key="a.id"
            type="button"
            class="pop-item"
            :class="{ 'is-on': a.id === effectiveAgent.id }"
            @click="selectAgent(a)"
          >
            <span class="pop-item__main">
              <span class="pop-item__t">
                {{ a.name }}
                <span class="tag" :class="a.is_builtin ? 'tag--gray' : 'tag--moss'">
                  {{ a.is_builtin ? t('assistant.voice.agentBuiltin') : t('assistant.voice.agentCustom') }}
                </span>
              </span>
              <span class="pop-item__d">{{ optionDesc(a) }}</span>
            </span>
            <svg v-if="a.id === effectiveAgent.id" class="ic ic--sm pop-item__check" viewBox="0 0 24 24" aria-hidden="true">
              <path d="m5 12 5 5 9-10" />
            </svg>
          </button>

          <div class="pop-divider" />
          <div class="pop-title">{{ t('assistant.voice.asrTitle') }}</div>
          <button
            type="button"
            class="pop-item"
            :class="{ 'is-on': asrMode === 'auto' }"
            @click="setAsrMode('auto')"
          >
            <span class="pop-item__main">
              <span class="pop-item__t">
                {{ t('assistant.voice.asrAuto') }}
                <span class="tag tag--moss">{{ t('assistant.voice.asrRecommended') }}</span>
              </span>
              <span class="pop-item__d">{{ t('assistant.voice.asrAutoDesc') }}</span>
            </span>
            <svg v-if="asrMode === 'auto'" class="ic ic--sm pop-item__check" viewBox="0 0 24 24" aria-hidden="true">
              <path d="m5 12 5 5 9-10" />
            </svg>
          </button>
          <button
            type="button"
            class="pop-item"
            :class="{ 'is-on': asrMode === 'vendor' }"
            @click="setAsrMode('vendor')"
          >
            <span class="pop-item__main">
              <span class="pop-item__t">
                {{ vendorModelId
                  ? t('assistant.voice.asrVendor', { model: asrModelLabel })
                  : t('assistant.voice.asrVendorGeneric') }}
              </span>
              <span class="pop-item__d">
                {{ vendorModelId ? t('assistant.voice.asrVendorDesc') : t('assistant.voice.asrVendorUnset') }}
              </span>
            </span>
            <svg v-if="asrMode === 'vendor'" class="ic ic--sm pop-item__check" viewBox="0 0 24 24" aria-hidden="true">
              <path d="m5 12 5 5 9-10" />
            </svg>
          </button>
          <button
            type="button"
            class="pop-item"
            :class="{ 'is-on': asrMode === 'local' }"
            @click="setAsrMode('local')"
          >
            <span class="pop-item__main">
              <span class="pop-item__t">{{ t('assistant.voice.asrLocal') }}</span>
              <span class="pop-item__d">{{ t('assistant.voice.asrLocalDesc') }}</span>
            </span>
            <svg v-if="asrMode === 'local'" class="ic ic--sm pop-item__check" viewBox="0 0 24 24" aria-hidden="true">
              <path d="m5 12 5 5 9-10" />
            </svg>
          </button>

          <div class="pop-divider" />
          <div class="pop-title">{{ t('assistant.voice.voiceAsrTitle') }}</div>
          <button
            type="button"
            class="pop-item"
            :class="{ 'is-on': !vendorModelId }"
            @click="selectVoiceAsr('')"
          >
            <span class="pop-item__main">
              <span class="pop-item__t">{{ t('assistant.voice.voiceAsrNone') }}</span>
            </span>
            <svg v-if="!vendorModelId" class="ic ic--sm pop-item__check" viewBox="0 0 24 24" aria-hidden="true">
              <path d="m5 12 5 5 9-10" />
            </svg>
          </button>
          <button
            v-for="m in asrModels"
            :key="m.id"
            type="button"
            class="pop-item"
            :class="{ 'is-on': m.id === vendorModelId }"
            @click="selectVoiceAsr(m.id || '')"
          >
            <span class="pop-item__main">
              <span class="pop-item__t">{{ m.display_name || m.name }}</span>
              <span class="pop-item__d">{{ m.id }}</span>
            </span>
            <svg v-if="m.id === vendorModelId" class="ic ic--sm pop-item__check" viewBox="0 0 24 24" aria-hidden="true">
              <path d="m5 12 5 5 9-10" />
            </svg>
          </button>
          <div v-if="!asrModels.length" class="pop-note">{{ t('assistant.voice.voiceAsrEmpty') }}</div>

          <div class="pop-divider" />
          <div class="pop-title">{{ t('assistant.voice.voiceTtsTitle') }}</div>
          <button
            type="button"
            class="pop-item"
            :class="{ 'is-on': readAloud }"
            @click="toggleReadAloud"
          >
            <span class="pop-item__main">
              <span class="pop-item__t">{{ t('assistant.voice.ttsReadAloud') }}</span>
              <span class="pop-item__d">{{ t('assistant.voice.ttsReadAloudDesc') }}</span>
            </span>
            <svg v-if="readAloud" class="ic ic--sm pop-item__check" viewBox="0 0 24 24" aria-hidden="true">
              <path d="m5 12 5 5 9-10" />
            </svg>
          </button>
          <button
            type="button"
            class="pop-item"
            :class="{ 'is-on': !ttsModelId }"
            @click="selectVoiceTts('')"
          >
            <span class="pop-item__main">
              <span class="pop-item__t">{{ t('assistant.voice.voiceTtsNone') }}</span>
            </span>
            <svg v-if="!ttsModelId" class="ic ic--sm pop-item__check" viewBox="0 0 24 24" aria-hidden="true">
              <path d="m5 12 5 5 9-10" />
            </svg>
          </button>
          <button
            v-for="m in ttsModels"
            :key="m.id"
            type="button"
            class="pop-item"
            :class="{ 'is-on': m.id === ttsModelId }"
            @click="selectVoiceTts(m.id || '')"
          >
            <span class="pop-item__main">
              <span class="pop-item__t">{{ m.display_name || m.name }}</span>
              <span class="pop-item__d">{{ m.id }}</span>
            </span>
            <svg v-if="m.id === ttsModelId" class="ic ic--sm pop-item__check" viewBox="0 0 24 24" aria-hidden="true">
              <path d="m5 12 5 5 9-10" />
            </svg>
          </button>
          <div v-if="!ttsModels.length" class="pop-note">{{ t('assistant.voice.voiceTtsEmpty') }}</div>
          <div class="pop-note">{{ t('assistant.voice.ttsHalfDuplexNote') }}</div>

          <div class="pop-divider" />
          <div class="pop-title">{{ t('assistant.voice.localTtsTitle') }}</div>
          <div class="local-tts">
            <span
              class="local-tts__state"
              :class="{
                'is-on': localTts.running,
                'is-err': localTts.checked && (!localTts.supervisorAvailable || !localTts.installed),
              }"
            >
              <i class="local-tts__dot" />{{ localTtsStateText }}
            </span>
            <button
              v-if="localTts.running || localTts.starting"
              type="button"
              class="mini-btn"
              :disabled="localTts.busy"
              @click="onLocalTtsStop"
            >
              {{ t('assistant.voice.localTtsStop') }}
            </button>
            <button
              v-else
              type="button"
              class="mini-btn mini-btn--solid"
              :disabled="localTts.busy || (localTts.checked && (!localTts.supervisorAvailable || !localTts.installed))"
              @click="onLocalTtsStart"
            >
              {{ t('assistant.voice.localTtsStart') }}
            </button>
          </div>
          <div class="pop-note">{{ localTtsHint }}</div>

          <div class="pop-divider" />
          <div class="pop-meta">
            {{ t('assistant.voice.transcribed') }}
            <span class="mono">{{ fmtClock(Math.round(transcribedSeconds)) }}</span>
            <template v-if="costText">
              <span class="pop-meta__dot">·</span>{{ costText }}
            </template>
          </div>
          <div class="pop-note">{{ t('assistant.voice.fallbackNote') }}</div>
        </div>
      </div>

      <div class="voice-timer mono">{{ fmtClock(sessionSeconds) }}</div>

      <div class="top-actions">
        <button type="button" class="sub-toggle" @click="toggleSubtitle">
          <svg class="ic" viewBox="0 0 24 24" aria-hidden="true">
            <rect x="3" y="5" width="18" height="14" rx="2" />
            <path d="M7 12h4M13 12h4M7 16h7" />
          </svg>
          <span>{{ subtitleOn ? t('assistant.voice.closeSubtitle') : t('assistant.voice.showSubtitle') }}</span>
        </button>
        <button
          type="button"
          class="icon-btn"
          :title="fullscreen ? t('assistant.voice.exitFullscreen') : t('assistant.voice.fullscreen')"
          @click="toggleFullscreen"
        >
          <svg v-if="fullscreen" class="ic" viewBox="0 0 24 24" aria-hidden="true">
            <path d="M9 4v5H4M15 4v5h5M9 20v-5H4M15 20v-5h5" />
          </svg>
          <svg v-else class="ic" viewBox="0 0 24 24" aria-hidden="true">
            <path d="M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5" />
          </svg>
        </button>
      </div>
    </header>

    <!-- 本地转写未就绪提示 -->
    <div v-if="localWarnVisible" class="warn-bar">
      <svg class="ic" viewBox="0 0 24 24" aria-hidden="true">
        <path d="M12 4 3 20h18L12 4Z" /><path d="M12 10v4M12 17h.01" />
      </svg>
      <span class="warn-bar__text">{{ t('assistant.voice.localWarn') }}</span>
      <button type="button" class="mini-btn" :disabled="localStatus.checking" @click="retryLocal">
        {{ t('assistant.voice.retryLocal') }}
      </button>
      <button type="button" class="mini-btn mini-btn--solid" @click="switchToVendor">
        {{ t('assistant.voice.switchToVendor') }}
      </button>
    </div>

    <!-- 会话字幕流 -->
    <div v-show="subtitleOn" class="stream-wrap">
      <div
        ref="streamEl"
        class="stream"
        @scroll.passive="onStreamScroll"
        @wheel.passive="onUserScrollIntent"
        @touchmove.passive="onUserScrollIntent"
      >
        <div ref="streamInnerEl" class="stream-inner">
          <template v-for="m in messages" :key="m.id">
            <div v-if="m.role === 'user'" class="bubble bubble--user">
              <div class="bubble__body">{{ m.text }}</div>
            </div>
            <div v-else-if="m.role === 'assistant'" class="bubble bubble--agent">
              <div class="bubble__body">
                <span v-if="m.streaming && !m.sentences?.length" class="dots"><i /><i /><i /></span>
                <span v-for="(s, si) in m.sentences" :key="si" class="sentence">{{ s }}</span>
                <span v-if="m.interrupted" class="interrupted-mark">{{ t('assistant.voice.interrupted') }}</span>
              </div>
            </div>
            <div v-else class="chip-row"><span class="chip">{{ m.text }}</span></div>
          </template>
        </div>
      </div>
      <button v-show="!pinned" type="button" class="back-bottom" @click="jumpBottom">
        <svg class="ic ic--sm" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 5v14M6 13l6 6 6-6" /></svg>
        {{ t('assistant.voice.backBottom') }}
      </button>
    </div>

    <!-- 关闭字幕时：中间区域展示语音 Orb 动态光球 -->
    <div v-if="!subtitleOn" class="orb-stage">
      <div class="orb-stage__inner">
        <VoiceOrb
          :colors="orbColors"
          background-color=""
          :hue="275"
          :size="0.52"
          :glow="1.1"
          :bleed="1"
          :wobble="1"
          :highlight="1"
          :trail="1"
          :speed="1"
          :hover-intensity="1"
          :rotate-on-hover="true"
          :follow-cursor="true"
          :click-pulse="true"
          :intro="false"
        />
      </div>
    </div>

    <!-- 底部：临时字幕 + 状态提示 + 三键 -->
    <footer class="voice-foot">
      <!-- 关闭字幕时：只在底部显示最新一次 Myra 回复（逐句） -->
      <div v-show="!subtitleOn" class="latest-reply">
        <template v-if="latestReply">
          <span v-if="latestReply.streaming && !latestReply.sentences?.length" class="dots"><i /><i /><i /></span>
          <span v-for="(s, si) in latestReply.sentences" :key="si" class="sentence">{{ s }}</span>
          <span v-if="latestReply.interrupted" class="interrupted-mark">{{ t('assistant.voice.interrupted') }}</span>
        </template>
      </div>

      <div v-show="subtitleOn && status === 'recognizing'" class="interim-row">
        <span class="interim-tag">{{ t('assistant.voice.interimTag') }}</span>
        <span class="interim-text">{{ interimText }}</span>
      </div>

      <div class="foot-hint">
        <span class="mini-wave" :class="{ 'is-paused': status === 'paused' }"><i /><i /><i /><i /><i /></span>
        <span class="hint-text">{{ hintText }}</span>
      </div>

      <div class="controls">
        <!-- 左：结束（浅色小圆，文字按钮） -->
        <button type="button" class="round-btn round-btn--end" @click="endDiscussion">
          {{ t('assistant.voice.end') }}
        </button>
        <!-- 中：启停语音（墨色大圆，主操作）；默认未开启，点一下才开始收音 -->
        <button
          type="button"
          class="round-btn round-btn--mic"
          :class="{
            'is-live': captureStarted && status !== 'paused',
            'is-off': captureStarted && status === 'paused',
          }"
          :title="speaking ? t('assistant.voice.micStopSpeak') : status === 'paused' ? t('assistant.voice.micResume') : t('assistant.voice.micPause')"
          @click="togglePause"
        >
          <svg v-if="status === 'paused' && captureStarted" class="ic ic--lg" viewBox="0 0 24 24" aria-hidden="true">
            <rect x="9" y="3" width="6" height="11" rx="3" /><path d="M5 11a7 7 0 0 0 14 0M12 18v3M4 4l16 16" />
          </svg>
          <svg v-else class="ic ic--lg" viewBox="0 0 24 24" aria-hidden="true">
            <rect x="9" y="3" width="6" height="11" rx="3" /><path d="M5 11a7 7 0 0 0 14 0M12 18v3" />
          </svg>
        </button>
        <button
          type="button"
          class="round-btn round-btn--camera"
          :class="{ 'is-on': cameraOn }"
          :title="cameraOn ? t('assistant.voice.cameraCloseTitle') : t('assistant.voice.cameraTitle')"
          @click="toggleCamera"
        >
          <svg class="ic ic--lg" viewBox="0 0 24 24" aria-hidden="true">
            <rect x="3" y="7" width="12" height="10" rx="2" /><path d="m15 10 6-3v10l-6-3" />
          </svg>
        </button>
      </div>
    </footer>

    <!-- 影像：开启后在右下角悬浮显示摄像头画面；提问时自动抽取当前帧随消息发给智能体 -->
    <div v-if="cameraOn" class="camera-float">
      <video ref="cameraVideo" class="camera-float__video" autoplay playsinline muted />
      <button
        type="button"
        class="camera-float__close"
        :title="t('assistant.voice.cameraCloseTitle')"
        @click="stopCamera"
      >
        <svg class="ic ic--sm" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18" /></svg>
      </button>
      <div v-if="!cameraAttachEnabled" class="camera-float__warn">
        {{ t('assistant.voice.cameraImageOff') }}
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
/**
 * Myra · 语音对话（一期）：纯语音界面。
 * 采集：useVoiceDialog（16k PCM + 本地 VAD 断句）→ 分片转写（厂商优先，失败回退本地 sidecar）
 * 对话：复用 assistant 会话 SSE（kind=assistant_voice），回答按句逐句显示；开口即打断。
 */
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import VoiceOrb from './VoiceOrb.vue'
import { useAuthStore } from '@/stores/auth'
import {
  BUILTIN_WEKNORA_ASSISTANT_ID,
  listAgents,
  listAllIMChannels,
  type CustomAgent,
  type CustomAgentConfig,
} from '@/api/agent'
import { updateMyPreferences, type MyraVoiceBinding } from '@/api/auth'
import { listModels, type ModelConfig } from '@/api/model'
import { createSessions, stopSession, updateSession } from '@/api/chat'
import { useStream } from '@/api/chat/streame'
import {
  deleteVoiceSession,
  getLocalTTSStatus,
  getVoiceASRStatus,
  startLocalTTS,
  stopLocalTTS,
  synthesizeVoice,
  transcribeVoiceDialog,
  warmupVoiceDialog,
  type VoiceASRBackend,
  type VoiceASRMode,
} from '@/api/assistant-voice'
import { useVoiceDialog, type VoiceDialogCaptureError } from '@/composables/useVoiceDialog'
import { cleanVoiceReply, findLeadingClauseEnd, splitReplySentences } from './voiceReply'

type VoiceStatus = 'listening' | 'recognizing' | 'answering' | 'paused'

interface VoiceMessage {
  id: number
  role: 'user' | 'assistant' | 'system'
  text?: string
  sentences?: string[]
  streaming?: boolean
  interrupted?: boolean
}

interface EffectiveAgent {
  id: string
  name: string
  isBuiltin: boolean
  config: CustomAgentConfig
  source: 'myra' | 'wechat' | 'builtin'
  sourceTenantId?: number
}

const { t, locale } = useI18n()
const auth = useAuthStore()
const { onChunk, startStream, stopStream } = useStream()

// ---------------- 状态 ----------------
const agents = ref<CustomAgent[]>([])
// 当前工作区可选的 ASR 模型（语音对讲专用，与智能体「附件上传」的 ASR 无关）
const asrModels = ref<ModelConfig[]>([])
// 当前工作区可选的 TTS 模型（回答朗读用）
const ttsModels = ref<ModelConfig[]>([])
// 是否朗读回答：默认开启，用户可关闭（持久化到 localStorage）
const readAloud = ref(localStorage.getItem('myra-voice-read-aloud') !== '0')
// 是否正在朗读（播放 TTS 音频）
const speaking = ref(false)
const wechatAgent = ref<{ id: string; name: string } | null>(null)
const localBinding = ref<MyraVoiceBinding | null>(null)
const asrMode = ref<VoiceASRMode>(
  (localStorage.getItem('myra-voice-asr-mode') as VoiceASRMode) || 'auto',
)
const localStatus = reactive({ checked: false, ready: false, checking: false })
// 本地 TTS 服务（GPT-SoVITS）启停状态：打开面板时探测，启动期间轮询直到运行
const localTts = reactive({
  checked: false,
  supervisorAvailable: false,
  running: false,
  starting: false,
  installed: true,
  busy: false,
})
let localTtsPollTimer: number | null = null
let localTtsStartAt = 0
const backendUsed = ref<VoiceASRBackend>('vendor')
const modelUsed = ref('')
const transcribedSeconds = ref(0)
const vendorSeconds = ref(0)
const sessionSeconds = ref(0)
const status = ref<VoiceStatus>('paused')
// 是否已成功开启过麦克风（区分「默认未开始」与「收音中手动暂停」的按钮样式）
const captureStarted = ref(false)
const interimText = ref('')
const messages = ref<VoiceMessage[]>([])
// 进入 Myra 语音对话默认关闭字幕（仅显示最新一次回复）
const subtitleOn = ref(false)
// Orb 光球配色（两色旋流 + 深色光晕底色）
const orbColors = ['#9c43fe', '#4cc2e9', '#101499']
const fullscreen = ref(false)
const menuOpen = ref(false)
const pinned = ref(true)
const streamEl = ref<HTMLElement | null>(null)
const streamInnerEl = ref<HTMLElement | null>(null)
// 字幕流滚动动画运行时状态（打字机式平滑跟随底部）
let scrollRaf = 0
let lastAutoScrollAt = 0
let streamObserver: ResizeObserver | null = null
// ---- 影像（摄像头）状态 ----
const cameraOn = ref(false)
const cameraStarting = ref(false)
const cameraVideo = ref<HTMLVideoElement | null>(null)
let cameraStream: MediaStream | null = null
let cameraReqSeq = 0
let cameraAgentWarned = false

// 非响应式运行时状态
let sessionId: string | null = null
// 预创建的语音会话（进入页面即发起）：首轮提问直接复用，省一次建会话往返
let precreatedSession: Promise<string | null> | null = null
// 当前会话是否已发过提问：结束时据此区分「更新标题」与「清理空会话」
let sessionSpoken = false
let assistantMessageId = ''
let answerRaw = ''
let currentAnswer: VoiceMessage | null = null
let msgSeq = 0
let utteranceSeq = 0
// 提问/回答轮次令牌：新提问、打断、暂停都会自增，用来丢弃过期的在途提问
let answerTurn = 0
let interimInFlight = false
let clockTimer: number | null = null
// ---- TTS 朗读运行时状态 ----
// speechEpoch 每次停止朗读自增，用于丢弃旧回答的合成结果与播放回调。
let speechEpoch = 0
// 朗读队列项：blob 为预取的合成结果（null 表示尚未发起预取）
interface SpeechItem {
  text: string
  // 估算播放时长（秒），用于按时间提前量决定预取范围
  estSec: number
  blob: Promise<Blob | null> | null
}
// 按时间提前量预取：保持队列头部约 18 秒音频已发起/已就绪。
// 实测 TTS 合成 p50≈3.2s，慢时段单句可到 8~14s，提前量需覆盖多句才能在播放期间不断供
const SPEECH_LEAD_SECONDS = 18
// TTS 请求并发上限：同时最多 2 个在途，避免厂商并发长尾（实测 3 并发时有请求卡满超时）
const SPEECH_MAX_CONCURRENCY = 2
// 单句过长时按字符硬切，避免超过 TTS 接口/厂商单次合成上限导致整句被跳过
const SPEECH_MAX_CHARS = 450
let speechQueue: SpeechItem[] = []
let speechPlaying = false
// 在途合成请求的取消控制器：打断/切轮次时主动 abort，让后端也取消对厂商的调用
let speechSynthControllers: AbortController[] = []
// TTS 请求并发闸门：speechFetchActive 是已发放的槽位数，waiters 是排队等槽位的回调
let speechFetchActive = 0
let speechFetchWaiters: Array<() => boolean> = []
// 朗读执行序号：stopSpeech 时自增，旧 runner 立刻失效并允许新队列马上启动
let speechRunnerSeq = 0
let speechAudio: HTMLAudioElement | null = null
let speechAbort: (() => void) | null = null
// 是否因朗读而暂停了拾音（播放结束后据此恢复）
let speechPausedCapture = false
// 当前回答里已经入队朗读的句子数（流式重算时避免重复入队）
let spokenSentenceCount = 0
// 首句提前切分点（0 表示未切分）：首句未到句末标点时先按逗号级停顿切出首片段提前合成
let speechEarlyEnd = 0

// ---------------- 对话者解析：Myra 绑定 → 微信渠道绑定 → 内置天禄助手 ----------------
const tenantKey = computed(() => String(auth.effectiveTenantId ?? auth.user?.tenant_id ?? ''))
const bound = computed<MyraVoiceBinding | null>(
  () => localBinding.value ?? auth.user?.preferences?.myra_voice_binding?.[tenantKey.value] ?? null,
)

const effectiveAgent = computed<EffectiveAgent>(() => {
  const list = agents.value
  const boundId = bound.value?.agent_id
  if (boundId) {
    const found = list.find((a) => a.id === boundId)
    if (found) {
      return {
        id: found.id,
        name: found.name,
        isBuiltin: !!found.is_builtin,
        config: found.config || {},
        source: 'myra',
        sourceTenantId: bound.value?.agent_source_tenant_id,
      }
    }
  }
  if (wechatAgent.value) {
    const found = list.find((a) => a.id === wechatAgent.value!.id)
    return {
      id: wechatAgent.value.id,
      name: found?.name || wechatAgent.value.name,
      isBuiltin: !!found?.is_builtin,
      config: found?.config || {},
      source: 'wechat',
    }
  }
  const builtin = list.find((a) => a.id === BUILTIN_WEKNORA_ASSISTANT_ID)
  return {
    id: BUILTIN_WEKNORA_ASSISTANT_ID,
    name: builtin?.name || '天禄助手',
    isBuiltin: true,
    config: builtin?.config || {},
    source: 'builtin',
  }
})

const agentOptions = computed<CustomAgent[]>(() => {
  // 内置智能体放前面，其余保持接口顺序
  const builtin = agents.value.filter((a) => a.is_builtin)
  const others = agents.value.filter((a) => !a.is_builtin)
  return [...builtin, ...others]
})

const agentInitial = computed(() => (effectiveAgent.value.name || '天').trim().slice(0, 1))
// 语音对讲专用 ASR 模型：来自 Myra 绑定（不是智能体「附件上传」里的 asr_model_id）
const vendorModelId = computed(() => bound.value?.asr_model_id || '')
const asrModelLabel = computed(() => {
  const m = asrModels.value.find((x) => x.id === vendorModelId.value)
  return m ? (m.display_name || m.name) : vendorModelId.value
})
// 朗读用 TTS 模型：来自 Myra 绑定
const ttsModelId = computed(() => bound.value?.tts_model_id || '')
// 当前对话者是否允许携带图片（后端只对开启「图片上传」的智能体接收 images 字段）
const cameraAttachEnabled = computed(() => !!effectiveAgent.value.config?.image_upload_enabled)
const localWarnVisible = computed(() => asrMode.value === 'local' && localStatus.checked && !localStatus.ready)

// 本地 TTS 面板状态文案与提示（按优先级：未探测 → 控制器 → 未安装 → 运行/启动/停止）
const localTtsStateText = computed(() => {
  if (!localTts.checked) return t('assistant.voice.localTtsChecking')
  if (!localTts.supervisorAvailable) return t('assistant.voice.localTtsSupervisorDown')
  if (!localTts.installed) return t('assistant.voice.localTtsNotInstalled')
  if (localTts.running) return t('assistant.voice.localTtsStateRunning')
  if (localTts.starting) return t('assistant.voice.localTtsStateStarting')
  return t('assistant.voice.localTtsStateStopped')
})
const localTtsHint = computed(() => {
  if (localTts.checked && !localTts.supervisorAvailable) return t('assistant.voice.localTtsSupervisorHint')
  if (localTts.checked && !localTts.installed) return t('assistant.voice.localTtsNotInstalledHint')
  if (localTts.running) return t('assistant.voice.localTtsRunningHint')
  if (localTts.starting) return t('assistant.voice.localTtsStartingHint')
  return t('assistant.voice.localTtsHint')
})

// ---------------- 提示文案与计费 ----------------
const hintText = computed(() => {
  if (speaking.value) return t('assistant.voice.hintSpeaking')
  switch (status.value) {
    case 'recognizing': return t('assistant.voice.hintRecognizing')
    case 'answering': return t('assistant.voice.hintAnswering')
    case 'paused': return t('assistant.voice.hintPaused')
    default: return t('assistant.voice.hintListening')
  }
})

// 已知厂商单价（元/秒）：阿里 qwen 系列 0.00022、小米 mimo 0.5 元/小时
const COST_RATES: Array<[RegExp, number]> = [
  [/qwen/i, 0.00022],
  [/mimo/i, 0.00014],
]
const costText = computed(() => {
  if (backendUsed.value === 'local') return t('assistant.voice.costLocal')
  const rate = COST_RATES.find(([re]) => re.test(modelUsed.value))?.[1]
  if (!rate) return ''
  return t('assistant.voice.costEstimate', { cost: (vendorSeconds.value * rate).toFixed(2) })
})

const latestReply = computed<VoiceMessage | null>(() => {
  for (let i = messages.value.length - 1; i >= 0; i--) {
    if (messages.value[i].role === 'assistant') return messages.value[i]
  }
  return null
})

function fmtClock(total: number): string {
  const s = Math.max(0, Math.floor(total))
  return `${String(Math.floor(s / 60)).padStart(2, '0')}:${String(s % 60).padStart(2, '0')}`
}

function optionDesc(a: CustomAgent): string {
  const parts: string[] = []
  if (a.id === bound.value?.agent_id) parts.push(t('assistant.voice.agentBoundMyra'))
  if (a.id === wechatAgent.value?.id) parts.push(t('assistant.voice.agentBoundWechat'))
  if (parts.length) return parts.join(' · ')
  return a.description || t('assistant.voice.agentCustom')
}

// ---------------- 消息与滚动 ----------------
function pushMessage(patch: Omit<VoiceMessage, 'id'>): VoiceMessage {
  const msg: VoiceMessage = { id: ++msgSeq, ...patch }
  messages.value.push(msg)
  return messages.value[messages.value.length - 1]
}

function pushSystem(text: string) {
  pushMessage({ role: 'system', text })
  scrollToBottomIfPinned()
}

function stopScrollAnim() {
  if (scrollRaf) {
    cancelAnimationFrame(scrollRaf)
    scrollRaf = 0
  }
}

/**
 * 打字机式平滑滚动到底部：每帧向目标逼近，内容持续增长时自动续追。
 * 新消息、逐句回答、临时状态都会走这里，保证最新内容始终可见。
 */
function smoothScrollToBottom() {
  const el = streamEl.value
  if (!el) return
  if (scrollRaf) return
  const step = () => {
    const node = streamEl.value
    if (!node) {
      scrollRaf = 0
      return
    }
    // 每帧重读 scrollHeight：流式内容增长时目标随之抬高，避免滚到旧位置就停
    const target = Math.max(0, node.scrollHeight - node.clientHeight)
    const diff = target - node.scrollTop
    if (Math.abs(diff) < 0.8) {
      node.scrollTop = target
      scrollRaf = 0
      lastAutoScrollAt = performance.now()
      return
    }
    node.scrollTop += diff * 0.18
    lastAutoScrollAt = performance.now()
    scrollRaf = requestAnimationFrame(step)
  }
  scrollRaf = requestAnimationFrame(step)
}

function scrollToBottomIfPinned() {
  if (!pinned.value) return
  void nextTick(() => smoothScrollToBottom())
}

/** 用户主动滚动（滚轮/触摸）：立即让出控制权，由 scroll 事件重算是否继续跟随。 */
function onUserScrollIntent() {
  stopScrollAnim()
  lastAutoScrollAt = 0
}

function onStreamScroll() {
  // 程序滚动触发的 scroll 事件不改写「跟随底部」状态，避免自动滚动把自己打断
  if (performance.now() - lastAutoScrollAt < 200) return
  const el = streamEl.value
  if (!el) return
  pinned.value = el.scrollTop + el.clientHeight >= el.scrollHeight - 32
}

function jumpBottom() {
  pinned.value = true
  smoothScrollToBottom()
}

// ---------------- 回答流：按句切分、逐句显示与朗读 ----------------
// 朗读队列：逐句合成并串行播放；播放期间暂停拾音（半双工），队列播完后恢复。
function pauseCaptureForSpeech() {
  if (speechPausedCapture) return
  if (capture.isRunning() && status.value !== 'paused') {
    capture.pause()
    speechPausedCapture = true
  }
}

function resumeCaptureFromSpeech() {
  if (!speechPausedCapture) return
  speechPausedCapture = false
  if (capture.isRunning() && status.value !== 'paused') {
    capture.resume()
  }
}

function finishSpeech() {
  speaking.value = false
  resumeCaptureFromSpeech()
}

/** 停止当前朗读并清空队列（不影响对话流与转写）。 */
function stopSpeech() {
  speechEpoch++
  // 立即释放 runner 占用：否则旧 runner 还在 await 时，新队列调用 runSpeechQueue
  // 会因 speechPlaying=true 直接返回，导致后续句子永远没人播（语音内容不全）。
  speechRunnerSeq++
  speechPlaying = false
  // 取消在途合成请求：客户端断开后后端 ctx 随之取消，不会继续占着厂商的并发
  for (const ctrl of speechSynthControllers) {
    try { ctrl.abort() } catch { /* 忽略 */ }
  }
  speechSynthControllers = []
  // 重置并发闸门：丢弃等待槽位的旧请求（其唤醒回调会因 epoch 变化自动放弃）
  speechFetchActive = 0
  const waiters = speechFetchWaiters.splice(0)
  for (const wake of waiters) wake()
  speechQueue = []
  const audio = speechAudio
  speechAudio = null
  if (audio) {
    audio.onended = null
    audio.onerror = null
    audio.ontimeupdate = null
    try { audio.pause() } catch { /* 忽略 */ }
    if (audio.src) URL.revokeObjectURL(audio.src)
  }
  const abort = speechAbort
  speechAbort = null
  abort?.()
  speaking.value = false
  resumeCaptureFromSpeech()
}

/** 播放一段音频，直到播完/出错/被 stopSpeech 中断。 */
function playSpeechBlob(blob: Blob, epoch: number): Promise<void> {
  return new Promise((resolve) => {
    if (epoch !== speechEpoch) {
      resolve()
      return
    }
    const url = URL.createObjectURL(blob)
    const audio = new Audio(url)
    speechAudio = audio
    speaking.value = true
    pauseCaptureForSpeech()
    const done = () => {
      audio.ontimeupdate = null
      URL.revokeObjectURL(url)
      if (speechAudio === audio) speechAudio = null
      speechAbort = null
      resolve()
    }
    speechAbort = done
    audio.onended = done
    audio.onerror = done
    // 播放期间持续推进预取窗口：否则后面的句子要等当前句播完才开始合成，容易断供停顿
    audio.ontimeupdate = () => prefetchSpeech()
    void audio.play().catch(done)
  })
}

/** 估算一句音频的播放时长（秒）：中文口语约 4.5 字/秒，最短按 1.2 秒计。 */
function estimateSpeechSeconds(text: string): number {
  const chars = Array.from(text).length
  return Math.max(1.2, chars / 4.5)
}

/** 获取一个 TTS 请求并发槽位（最多 SPEECH_MAX_CONCURRENCY 个在途）；返回是否成功获得。 */
function acquireSpeechSlot(epoch: number): Promise<boolean> {
  if (epoch !== speechEpoch) return Promise.resolve(false)
  if (speechFetchActive < SPEECH_MAX_CONCURRENCY) {
    speechFetchActive++
    return Promise.resolve(true)
  }
  // 槽位已满：排队等待释放；唤醒时若已切轮次则放弃
  return new Promise((resolve) => {
    speechFetchWaiters.push(() => {
      const ok = epoch === speechEpoch
      resolve(ok)
      return ok
    })
  })
}

/** 释放并发槽位：优先直接转交给仍在等待的同轮次请求，否则归还计数。 */
function releaseSpeechSlot(epoch: number) {
  if (epoch !== speechEpoch) return // 旧轮次的槽位已由 stopSpeech 重置
  while (speechFetchWaiters.length) {
    const wake = speechFetchWaiters.shift()!
    if (wake()) return // 槽位已转交，计数不变
  }
  speechFetchActive = Math.max(0, speechFetchActive - 1)
}

/** 单句合成（最多尝试 3 次），全部失败解析为 null，播放时静默跳过，避免厂商波动导致整句漏读。 */
async function synthesizeSpeechSafe(text: string, epoch: number): Promise<Blob | null> {
  const modelId = ttsModelId.value
  if (!modelId) return null
  for (let attempt = 0; attempt < 3; attempt++) {
    // 已被打断/切到新一轮：旧句不再重试，避免浪费请求占用在途名额
    if (epoch !== speechEpoch) return null
    // 通过并发闸门控制同时最多 2 个在途 TTS 请求
    const granted = await acquireSpeechSlot(epoch)
    if (!granted) return null
    const ctrl = new AbortController()
    speechSynthControllers.push(ctrl)
    try {
      return await synthesizeVoice(text, modelId, ctrl.signal)
    } catch {
      // 失败（含厂商超时）：短暂等待后重试，重试时往往能快速成功
      if (attempt < 2 && epoch === speechEpoch) {
        await new Promise((resolve) => window.setTimeout(resolve, 350))
      }
    } finally {
      const idx = speechSynthControllers.indexOf(ctrl)
      if (idx >= 0) speechSynthControllers.splice(idx, 1)
      releaseSpeechSlot(epoch)
    }
  }
  return null
}

/** 把超长句切成不超过上限的片段，按原顺序朗读。 */
function splitLongSpeechText(text: string): string[] {
  const chars = Array.from(text)
  if (chars.length <= SPEECH_MAX_CHARS) return [text]
  const parts: string[] = []
  for (let i = 0; i < chars.length; i += SPEECH_MAX_CHARS) {
    const part = chars.slice(i, i + SPEECH_MAX_CHARS).join('').trim()
    if (part) parts.push(part)
  }
  return parts
}

/**
 * 按时间提前量预取：从队首累加估算播放时长直到达到 SPEECH_LEAD_SECONDS，
 * 为这段范围内的句子发起合成（未发起的才发起）。
 * 同时最多 2 个请求在途，多余的请求会在并发闸门处排队，保证句首优先级最高。
 */
function prefetchSpeech() {
  if (!ttsModelId.value) return
  const epoch = speechEpoch
  let leadSec = 0
  for (let i = 0; i < speechQueue.length; i++) {
    const item = speechQueue[i]
    // 已累计足够提前量：不再为更后面的句子发起（队首始终至少处理一次）
    if (i > 0 && leadSec >= SPEECH_LEAD_SECONDS) break
    if (!item.blob) {
      item.blob = synthesizeSpeechSafe(item.text, epoch)
    }
    leadSec += item.estSec
  }
}

async function runSpeechQueue(epoch: number) {
  if (speechPlaying) return
  speechPlaying = true
  const runner = ++speechRunnerSeq
  const stale = () => epoch !== speechEpoch || runner !== speechRunnerSeq
  try {
    while (speechQueue.length && !stale()) {
      const item = speechQueue.shift()!
      // 当前句优先发起（避免被后续预取请求挤在并发等待队列后面），再补齐剩余提前量
      if (!item.blob) item.blob = synthesizeSpeechSafe(item.text, epoch)
      prefetchSpeech()
      const blob = await item.blob
      if (stale() || !blob) continue
      await playSpeechBlob(blob, epoch)
      if (stale()) return
      prefetchSpeech()
    }
  } finally {
    // 已被 stopSpeech 取代的旧 runner：不要覆盖新 runner 的 speechPlaying，也不要调用 finishSpeech
    if (runner === speechRunnerSeq) {
      speechPlaying = false
      if (epoch === speechEpoch) finishSpeech()
    }
  }
}

/** 把新出现的完整句子加入朗读队列（未配置 TTS 或关闭朗读时跳过）。 */
function enqueueSpeech(sentences: string[]) {
  const start = spokenSentenceCount
  spokenSentenceCount = sentences.length
  if (!readAloud.value || !ttsModelId.value) return
  for (let i = start; i < sentences.length; i++) {
    const s = sentences[i].trim()
    if (!s) continue
    for (const part of splitLongSpeechText(s)) {
      speechQueue.push({ text: part, estSec: estimateSpeechSeconds(part), blob: null })
    }
  }
  if (speechQueue.length) {
    // 播放中新增的句子也要立刻开始预取，否则要等当前句播完才发起合成
    prefetchSpeech()
    void runSpeechQueue(speechEpoch)
  }
}

function flushSentences(final: boolean) {
  const ans = currentAnswer
  if (!ans) return
  // 先整理再按句切分：去掉工具结果片段（url=/title=/裸链接）、Markdown 记号与字面量 \n。
  // 每次都从完整原文重算，避免清洗规则跨流式分片失效；已有句子按索引复用 DOM，不重复入场动画。
  const cleaned = cleanVoiceReply(answerRaw)
  // 首句还没出现句末标点时，先按第一个自然停顿切出首片段，提前送 TTS 合成以缩短首句等待；
  // 切点一旦确定就固定，后续内容从切点之后继续按句切分，保证不重复不漏读。
  if (!final && speechEarlyEnd === 0 && cleaned && !splitReplySentences(cleaned, false).length) {
    speechEarlyEnd = findLeadingClauseEnd(cleaned)
  }
  let sentences: string[]
  if (speechEarlyEnd > 0 && cleaned.length >= speechEarlyEnd) {
    const first = cleaned.slice(0, speechEarlyEnd).trim()
    const rest = splitReplySentences(cleaned.slice(speechEarlyEnd), final)
    sentences = first ? [first, ...rest] : rest
  } else {
    sentences = splitReplySentences(cleaned, final)
  }
  ans.sentences = sentences
  if (sentences.length) {
    scrollToBottomIfPinned()
    // 被打断/取消的回答不再入队朗读
    if (!ans.interrupted) enqueueSpeech(sentences)
  }
}

function finishAnswer() {
  const ans = currentAnswer
  if (ans) ans.streaming = false
  currentAnswer = null
  assistantMessageId = ''
  if (status.value !== 'paused') status.value = 'listening'
}

function handleChunk(data: any) {
  const rt = data?.response_type
  if (rt === 'agent_query') {
    if (data.assistant_message_id) assistantMessageId = String(data.assistant_message_id)
    return
  }
  if (rt === 'answer') {
    if (!currentAnswer || !currentAnswer.streaming) return
    const content = typeof data.content === 'string' ? data.content : ''
    if (data?.data?.replace) {
      answerRaw = content
      currentAnswer.sentences = []
      // 整段替换：清掉旧句子的朗读队列与游标
      stopSpeech()
      spokenSentenceCount = 0
      speechEarlyEnd = 0
    } else {
      answerRaw += content
    }
    flushSentences(false)
    return
  }
  if (rt === 'complete' || rt === 'stop') {
    flushSentences(true)
    finishAnswer()
    return
  }
  if (rt === 'error') {
    flushSentences(true)
    if (currentAnswer && !currentAnswer.sentences?.length) {
      pushSystem(t('assistant.voice.errorAnswer'))
    }
    finishAnswer()
  }
}

/**
 * 收尾当前回答：停掉 SSE、通知后端停止生成，并按需把未完成标记为「被打断」。
 * 所有收尾路径（新提问、打断、暂停、结束）都必须走这里，避免留下永远不结束的「…」气泡。
 */
function finalizeCurrentAnswer(interrupted: boolean, flushFinal = true) {
  const sid = sessionId
  const mid = assistantMessageId
  stopStream()
  if (sid && mid) void Promise.resolve(stopSession(sid, mid)).catch(() => undefined)
  assistantMessageId = ''
  const ans = currentAnswer
  if (ans) {
    // 先置 interrupted，flush 时就不会把残句再送去朗读
    if (interrupted) ans.interrupted = true
    ans.streaming = false
    if (flushFinal) flushSentences(true)
    currentAnswer = null
  }
}

/** 打断：停掉本地 SSE、后端生成与朗读，标记当前回答，开始新一轮聆听。 */
function interruptAnswer() {
  if (status.value !== 'answering' || !currentAnswer) return
  answerTurn++
  stopSpeech()
  spokenSentenceCount = 0
  speechEarlyEnd = 0
  finalizeCurrentAnswer(true)
  pushSystem(t('assistant.voice.interruptedChip'))
  status.value = 'listening'
}

// ---------------- 提问（复用 assistant 会话 SSE） ----------------
async function askAgent(text: string, originSeq: number) {
  // 只接受仍属于「当前这句话」的提问：转写期间用户又开口（utteranceSeq 已自增）则丢弃旧句
  if (originSeq !== utteranceSeq || (status.value as VoiceStatus) === 'paused') return
  // 每轮提问领一个令牌，异步创建会话期间若被新语音/暂停/打断抢先，就在下面直接放弃
  const myTurn = ++answerTurn
  stopSpeech()
  spokenSentenceCount = 0
  speechEarlyEnd = 0
  // 上一轮回答还没收尾（例如连续说了两句、没停顿就触发新一轮）：先把旧回答标记打断并停掉旧 SSE，
  // 否则旧气泡的「…」会永远残留，形成两条回答同时卡死
  if (currentAnswer || status.value === 'answering') {
    finalizeCurrentAnswer(true)
    pushSystem(t('assistant.voice.interruptedChip'))
  }
  if (!sessionId) {
    // 优先复用进入页面时预创建的会话（可能仍在创建中）；预创建失败或未发起时回退现场创建
    const pre = precreatedSession
    precreatedSession = null
    sessionId = pre ? await pre : null
    if (!sessionId) {
      try {
        const res: any = await createSessions({ kind: 'assistant_voice' })
        sessionId = res?.data?.id || null
      } catch {
        sessionId = null
      }
    }
    // 等待建会话期间，用户可能已开始下一句 / 点了暂停 / 又发起了新提问
    if (myTurn !== answerTurn || originSeq !== utteranceSeq || (status.value as VoiceStatus) === 'paused') return
    if (!sessionId) {
      pushSystem(t('assistant.voice.errorSend'))
      if (status.value === 'recognizing') status.value = 'listening'
      return
    }
  }
  pushMessage({ role: 'user', text })
  // 本轮已进入正式提问：结束对话时保留该会话并更新标题
  sessionSpoken = true
  answerRaw = ''
  assistantMessageId = ''
  const ans = pushMessage({ role: 'assistant', sentences: [], streaming: true })
  currentAnswer = ans
  scrollToBottomIfPinned()
  status.value = 'answering'

  const agent = effectiveAgent.value
  // 影像开启且对话者允许图片上传时，把当前画面抽一帧随本轮提问发送给智能体/视觉模型
  const frame = cameraOn.value && cameraAttachEnabled.value ? captureCameraFrame() : null
  void startStream({
    session_id: sessionId,
    query: text,
    method: 'POST',
    url: '/api/v1/agent-chat',
    agent_enabled: true,
    agent_id: agent.id,
    agent_source_tenant_id: agent.sourceTenantId,
    // 联网搜索：与嵌入助手（AssistantPanel）同口径——请求侧放开，最终由智能体自身的
    // web_search_enabled 与服务商配置决定（后端按 customAgent.Config.WebSearchEnabled && req.WebSearchEnabled 计算）。
    web_search_enabled: true,
    // 语音对话轮次：后端只在本轮系统提示词末尾追加口语化约束（短句、无 Markdown/链接/工具原始结果）。
    voice_dialogue: true,
    images: frame ? [{ data: frame }] : undefined,
  })
}

// ---------------- 采集与转写 ----------------
function transcribeParams() {
  return {
    asrModelId: vendorModelId.value || undefined,
    mode: asrMode.value,
    locale: locale.value,
  }
}

function applyTranscriptionMeta(data: { backend?: VoiceASRBackend; model?: string }) {
  if (data.backend) backendUsed.value = data.backend
  if (data.model) modelUsed.value = data.model
}

async function handleInterim(wav: Blob) {
  // 临时字幕：同一时刻只允许一个在飞请求，失败静默
  if (interimInFlight || status.value !== 'recognizing') return
  interimInFlight = true
  const seq = utteranceSeq
  try {
    const res = await transcribeVoiceDialog(wav, transcribeParams())
    const data = res?.data
    if (!data) return
    applyTranscriptionMeta(data)
    if (data.text && seq === utteranceSeq && status.value === 'recognizing') {
      interimText.value = data.text
    }
  } catch {
    // 临时字幕失败不影响主流程
  } finally {
    interimInFlight = false
  }
}

async function handleFinal(wav: Blob, durationMs: number) {
  if (status.value === 'paused') return
  // 记录本句的语音序号：转写是异步的，期间用户若又开口，utteranceSeq 会自增，此时旧句结果直接丢弃
  const seq = utteranceSeq
  interimText.value = ''
  try {
    const res = await transcribeVoiceDialog(wav, transcribeParams())
    // 转写期间用户又说了下一句 / 点了暂停 / 结束：这条旧片段不能再触发回答
    if ((status.value as VoiceStatus) === 'paused' || seq !== utteranceSeq) return
    const data = res?.data
    if (!data) {
      if (status.value === 'recognizing') status.value = 'listening'
      return
    }
    applyTranscriptionMeta(data)
    const secs = durationMs / 1000
    transcribedSeconds.value += secs
    if (data.backend === 'vendor') vendorSeconds.value += secs
    const text = (data.text || '').trim()
    if (text) {
      await askAgent(text, seq)
    } else if (status.value === 'recognizing') {
      status.value = 'listening'
    }
  } catch (err: any) {
    // 已被新语音/暂停取代的旧片段：静默忽略，避免干扰当前收音状态
    if ((status.value as VoiceStatus) === 'paused' || seq !== utteranceSeq) return
    const msg = String(err?.message || '')
    if (msg.includes('ASR model')) {
      // 绑定的语音对讲 ASR 模型被删除 / 停用 / 类型不对：提示去面板重新选择
      MessagePlugin.warning(t('assistant.voice.errorAsrModel'))
    } else if (msg.includes('local transcription')) {
      void probeLocal(false)
      MessagePlugin.warning(t('assistant.voice.errorLocalUnavailable'))
    } else {
      MessagePlugin.error(t('assistant.voice.errorTranscribe'))
    }
    if (status.value === 'recognizing') status.value = 'listening'
  }
}

function handleCaptureError(kind: VoiceDialogCaptureError) {
  status.value = 'paused'
  const key =
    kind === 'permission' ? 'assistant.voice.errorMicPermission'
      : kind === 'insecure' ? 'assistant.voice.errorMicInsecure'
        : kind === 'unsupported' ? 'assistant.voice.errorMicUnsupported'
          : 'assistant.voice.errorMicDevice'
  MessagePlugin.warning(t(key))
}

const capture = useVoiceDialog({
  onSpeechStart: () => {
    if (status.value === 'answering') interruptAnswer()
    if (status.value === 'paused') return
    utteranceSeq++
    interimText.value = ''
    interimInFlight = false
    status.value = 'recognizing'
  },
  onInterim: (wav) => { void handleInterim(wav) },
  onFinal: (wav, durationMs) => { void handleFinal(wav, durationMs) },
})

async function startCapture() {
  const ok = await capture.start()
  if (ok) {
    captureStarted.value = true
    status.value = 'listening'
    // 开始收音时确保会话已预创建（结束上一段对话后重新开始时也提前建好）
    precreateSession()
  }
}

function cancelOngoing() {
  // 作废在途提问，并干净收尾当前回答（暂停/结束场景不需要补朗读）
  answerTurn++
  stopSpeech()
  spokenSentenceCount = 0
  speechEarlyEnd = 0
  finalizeCurrentAnswer(false, false)
  interimText.value = ''
  interimInFlight = false
  utteranceSeq++
}

function togglePause() {
  if (speaking.value) {
    // 播放期间点麦克风：停止朗读并恢复拾音（半双工打断）
    if (status.value === 'answering' && currentAnswer) {
      interruptAnswer()
    } else {
      stopSpeech()
    }
    return
  }
  if (status.value === 'paused') {
    // 继续收音：若采集从未启动（首次拒绝/未授权）则重新申请
    if (capture.isRunning()) {
      capture.resume()
      status.value = 'listening'
    } else {
      void startCapture()
    }
    return
  }
  cancelOngoing()
  capture.pause()
  status.value = 'paused'
}

// ---------------- 对话者 / 转写后端 ----------------
function toggleMenu() {
  menuOpen.value = !menuOpen.value
  if (menuOpen.value) {
    void probeLocalTts()
  } else {
    stopLocalTtsPolling()
  }
}

// ---------------- 本地 TTS 服务（GPT-SoVITS）手动启停 ----------------
function stopLocalTtsPolling() {
  if (localTtsPollTimer) {
    window.clearInterval(localTtsPollTimer)
    localTtsPollTimer = null
  }
}

function ensureLocalTtsPolling() {
  if (localTtsPollTimer) return
  localTtsPollTimer = window.setInterval(() => {
    void probeLocalTts()
  }, 2000)
}

/** 探测本地 TTS 状态；启动期间自动轮询，运行后或超时停止轮询。 */
async function probeLocalTts() {
  try {
    const res = await getLocalTTSStatus()
    const data = res?.data
    localTts.supervisorAvailable = !!data?.supervisor_available
    localTts.running = !!data?.running
    localTts.starting = !!data?.starting
    localTts.installed = data?.installed !== false
  } catch {
    // 探测请求本身失败：按控制器不可用处理
    localTts.supervisorAvailable = false
    localTts.running = false
    localTts.starting = false
  } finally {
    localTts.checked = true
  }
  if (localTts.running) {
    localTts.starting = false
    localTtsStartAt = 0
    stopLocalTtsPolling()
    return
  }
  if (localTts.starting) {
    // 面板打开时若已在启动中，从首次观察到的时间开始计时
    if (!localTtsStartAt) localTtsStartAt = Date.now()
    if (Date.now() - localTtsStartAt > 180000) {
      localTts.starting = false
      localTtsStartAt = 0
      stopLocalTtsPolling()
      MessagePlugin.warning(t('assistant.voice.localTtsStartTimeout'))
      return
    }
    ensureLocalTtsPolling()
    return
  }
  localTtsStartAt = 0
  stopLocalTtsPolling()
}

async function onLocalTtsStart() {
  if (localTts.busy) return
  localTts.busy = true
  try {
    const res = await startLocalTTS()
    if (!res?.success) {
      MessagePlugin.warning(res?.message || t('assistant.voice.localTtsStartFailed'))
      return
    }
    localTts.starting = true
    localTtsStartAt = Date.now()
    ensureLocalTtsPolling()
  } catch {
    MessagePlugin.warning(t('assistant.voice.localTtsStartFailed'))
  } finally {
    localTts.busy = false
  }
}

async function onLocalTtsStop() {
  if (localTts.busy) return
  localTts.busy = true
  try {
    const res = await stopLocalTTS()
    if (!res?.success) {
      MessagePlugin.warning(res?.message || t('assistant.voice.localTtsStopFailed'))
    }
  } catch {
    MessagePlugin.warning(t('assistant.voice.localTtsStopFailed'))
  } finally {
    localTts.busy = false
    localTts.starting = false
    localTtsStartAt = 0
    stopLocalTtsPolling()
    void probeLocalTts()
  }
}

async function loadAgents() {
  try {
    const res: any = await listAgents({ creator: 'all' })
    agents.value = res?.data ?? []
  } catch {
    agents.value = []
  }
}

async function loadWechatAgent() {
  try {
    const res = await listAllIMChannels()
    const list = res?.data ?? []
    const ch = list.find((c) => c.platform === 'wechat' && c.enabled && c.agent_id)
    if (ch) wechatAgent.value = { id: ch.agent_id, name: ch.agent_name || ch.agent_id }
  } catch {
    // 渠道读取失败不影响默认回退
  }
}

async function selectAgent(a: CustomAgent) {
  // 保留已选的语音对讲 ASR 与朗读 TTS，只更新对话者
  const patch: MyraVoiceBinding = {
    agent_id: a.id,
    asr_model_id: bound.value?.asr_model_id || '',
    tts_model_id: bound.value?.tts_model_id || '',
  }
  const res = await updateMyPreferences({ myra_voice_binding: patch })
  if (!res.success) {
    MessagePlugin.error(res.message || t('assistant.voice.errorSend'))
    return
  }
  localBinding.value = patch
  menuOpen.value = false
  MessagePlugin.success(t('assistant.voice.toastAgentSwitched', { name: a.name }))
  void auth.refreshFromAuthMe().catch(() => undefined)
}

// 选择 / 清除语音对讲专用 ASR 模型：写入 Myra 绑定，不改动智能体自身的附件 ASR 配置
async function selectVoiceAsr(modelId: string) {
  const patch: MyraVoiceBinding = {
    agent_id: bound.value?.agent_id || '',
    agent_source_tenant_id: bound.value?.agent_source_tenant_id,
    asr_model_id: modelId,
    tts_model_id: bound.value?.tts_model_id || '',
  }
  const res = await updateMyPreferences({ myra_voice_binding: patch })
  if (!res.success) {
    MessagePlugin.error(res.message || t('assistant.voice.errorSend'))
    return
  }
  localBinding.value = patch
  if (modelId) {
    const m = asrModels.value.find((x) => x.id === modelId)
    MessagePlugin.success(
      t('assistant.voice.toastVoiceAsrSet', { model: m?.display_name || m?.name || modelId }),
    )
  } else {
    MessagePlugin.success(t('assistant.voice.toastVoiceAsrCleared'))
  }
  void auth.refreshFromAuthMe().catch(() => undefined)
}

async function selectVoiceTts(modelId: string) {
  const patch: MyraVoiceBinding = {
    agent_id: bound.value?.agent_id || '',
    agent_source_tenant_id: bound.value?.agent_source_tenant_id,
    asr_model_id: bound.value?.asr_model_id || '',
    tts_model_id: modelId,
  }
  const res = await updateMyPreferences({ myra_voice_binding: patch })
  if (!res.success) {
    MessagePlugin.error(res.message || t('assistant.voice.errorSend'))
    return
  }
  localBinding.value = patch
  if (modelId) {
    const m = ttsModels.value.find((x) => x.id === modelId)
    MessagePlugin.success(
      t('assistant.voice.toastVoiceTtsSet', { model: m?.display_name || m?.name || modelId }),
    )
  } else {
    stopSpeech()
    MessagePlugin.success(t('assistant.voice.toastVoiceTtsCleared'))
  }
  void auth.refreshFromAuthMe().catch(() => undefined)
}

function toggleReadAloud() {
  readAloud.value = !readAloud.value
  localStorage.setItem('myra-voice-read-aloud', readAloud.value ? '1' : '0')
  if (!readAloud.value) stopSpeech()
}

async function loadAsrModels() {
  try {
    asrModels.value = await listModels('ASR')
  } catch {
    asrModels.value = []
  }
}

async function loadTtsModels() {
  try {
    ttsModels.value = await listModels('TTS')
  } catch {
    ttsModels.value = []
  }
}

async function probeLocal(announce: boolean) {
  localStatus.checking = true
  try {
    const res = await getVoiceASRStatus()
    localStatus.ready = !!res?.data?.local_ready
    localStatus.checked = true
    if (announce && !localStatus.ready) MessagePlugin.warning(t('assistant.voice.toastLocalDown'))
  } catch {
    localStatus.ready = false
    localStatus.checked = true
  } finally {
    localStatus.checking = false
  }
}

function setAsrMode(mode: VoiceASRMode) {
  asrMode.value = mode
  localStorage.setItem('myra-voice-asr-mode', mode)
  if (mode === 'local') {
    void probeLocal(true)
    return
  }
  localStatus.checked = false
  if (mode === 'vendor') MessagePlugin.success(t('assistant.voice.toastVendor'))
  else MessagePlugin.success(t('assistant.voice.toastAuto'))
}

function retryLocal() {
  MessagePlugin.info(t('assistant.voice.toastProbing'))
  void probeLocal(false).then(() => {
    if (!localStatus.ready) MessagePlugin.warning(t('assistant.voice.toastLocalStillDown'))
  })
}

function switchToVendor() {
  setAsrMode('auto')
}

// ---------------- 字幕 / 全屏 / 结束 ----------------
function toggleSubtitle() {
  subtitleOn.value = !subtitleOn.value
  if (subtitleOn.value) scrollToBottomIfPinned()
}

function toggleFullscreen() {
  fullscreen.value = !fullscreen.value
}

// ---------------- 影像（摄像头预览 + 每轮抽帧） ----------------
function toggleCamera() {
  if (cameraStarting.value) return
  if (cameraOn.value) {
    stopCamera()
    return
  }
  void startCamera()
}

async function startCamera() {
  if (!navigator.mediaDevices?.getUserMedia) {
    MessagePlugin.warning(t('assistant.voice.cameraErrUnsupported'))
    return
  }
  const reqId = ++cameraReqSeq
  cameraStarting.value = true
  try {
    const stream = await navigator.mediaDevices.getUserMedia({
      audio: false,
      video: { facingMode: 'user', width: { ideal: 1280 }, height: { ideal: 720 } },
    })
    // 等待权限期间用户已取消/离开：立刻释放刚拿到的轨道
    if (reqId !== cameraReqSeq) {
      stream.getTracks().forEach((tr) => tr.stop())
      return
    }
    cameraStream = stream
    cameraOn.value = true
    await nextTick()
    if (reqId !== cameraReqSeq) return
    const video = cameraVideo.value
    if (video) {
      video.srcObject = stream
      await video.play().catch(() => undefined)
    }
    // 当前对话者未开启图片上传时，画面无法随提问发送，只提示一次
    if (!cameraAttachEnabled.value && !cameraAgentWarned) {
      cameraAgentWarned = true
      MessagePlugin.warning(t('assistant.voice.cameraImageOff'))
    }
  } catch (err: any) {
    if (reqId !== cameraReqSeq) return
    const name = String(err?.name || '')
    if (name === 'NotAllowedError' || name === 'SecurityError') {
      MessagePlugin.warning(t('assistant.voice.cameraErrDenied'))
    } else if (name === 'NotFoundError' || name === 'DevicesNotFoundError' || name === 'OverconstrainedError') {
      MessagePlugin.warning(t('assistant.voice.cameraErrNotFound'))
    } else if (name === 'NotReadableError' || name === 'AbortError') {
      MessagePlugin.warning(t('assistant.voice.cameraErrBusy'))
    } else {
      MessagePlugin.warning(t('assistant.voice.cameraErrGeneric'))
    }
  } finally {
    if (reqId === cameraReqSeq) cameraStarting.value = false
  }
}

function stopCamera() {
  cameraReqSeq++
  cameraStarting.value = false
  cameraOn.value = false
  if (cameraStream) {
    cameraStream.getTracks().forEach((tr) => tr.stop())
    cameraStream = null
  }
  if (cameraVideo.value) cameraVideo.value.srcObject = null
}

/** 抽取当前摄像头画面为 JPEG Data URI（限制长边 1024，避免请求体过大）；摄像头未就绪返回 null。 */
function captureCameraFrame(): string | null {
  const video = cameraVideo.value
  if (!cameraOn.value || !video || video.readyState < 2 || !video.videoWidth || !video.videoHeight) return null
  const maxSide = 1024
  const scale = Math.min(1, maxSide / Math.max(video.videoWidth, video.videoHeight))
  const canvas = document.createElement('canvas')
  canvas.width = Math.max(1, Math.round(video.videoWidth * scale))
  canvas.height = Math.max(1, Math.round(video.videoHeight * scale))
  const ctx = canvas.getContext('2d')
  if (!ctx) return null
  ctx.drawImage(video, 0, 0, canvas.width, canvas.height)
  try {
    return canvas.toDataURL('image/jpeg', 0.82)
  } catch {
    return null
  }
}

/** 预创建语音会话：进入页面时发起，首轮提问直接复用（省一次建会话往返）；失败返回 null。 */
function precreateSession() {
  if (precreatedSession || sessionId) return
  precreatedSession = (async () => {
    try {
      const res: any = await createSessions({ kind: 'assistant_voice' })
      return res?.data?.id ? String(res.data.id) : null
    } catch {
      return null
    }
  })()
}

/**
 * 脱离当前会话并重置会话状态：返回会话 ID 与是否发过提问（含仍在途的预创建会话）。
 * 结束对话与离开页面时据此决定「更新标题」还是「删除空会话」。
 */
async function detachSession(): Promise<{ sid: string | null; spoken: boolean }> {
  const spoken = sessionSpoken
  let sid = sessionId
  sessionId = null
  sessionSpoken = false
  const pending = precreatedSession
  precreatedSession = null
  if (!sid && pending) sid = await pending
  return { sid, spoken }
}

async function endDiscussion() {
  cancelOngoing()
  stopSpeech()
  capture.pause()
  status.value = 'paused'
  // 预创建但从未提问的空会话直接删除，避免语音记录列表出现空记录；发过言的会话更新标题留档
  const { sid, spoken } = await detachSession()
  if (sid) {
    if (spoken) {
      const title = `${t('assistant.voice.recordTitlePrefix')} · ${effectiveAgent.value.name}`
      try {
        await updateSession(sid, { title })
      } catch {
        // 标题保存失败不影响结束
      }
    } else {
      try {
        await deleteVoiceSession(sid)
      } catch {
        // 空会话清理失败不影响结束
      }
    }
  }
  messages.value = []
  interimText.value = ''
  sessionSeconds.value = 0
  transcribedSeconds.value = 0
  vendorSeconds.value = 0
  pinned.value = true
  MessagePlugin.success(t('assistant.voice.toastEnded'))
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && fullscreen.value) fullscreen.value = false
}

function closeMenu() {
  if (!menuOpen.value) return
  menuOpen.value = false
  stopLocalTtsPolling()
}

// ---------------- 生命周期 ----------------
onMounted(async () => {
  onChunk(handleChunk)
  clockTimer = window.setInterval(() => {
    if (status.value !== 'paused') sessionSeconds.value += 1
  }, 1000)
  document.addEventListener('click', closeMenu)
  window.addEventListener('keydown', onKeydown)
  // 内容高度变化（新增句子/消息、换行等）时，若处于跟随状态就平滑滚到底
  if (typeof ResizeObserver !== 'undefined' && streamInnerEl.value) {
    streamObserver = new ResizeObserver(() => {
      if (pinned.value && subtitleOn.value) smoothScrollToBottom()
    })
    streamObserver.observe(streamInnerEl.value)
  }
  await Promise.all([loadAgents(), loadWechatAgent(), loadAsrModels(), loadTtsModels()])
  if (asrMode.value === 'local') void probeLocal(false)
  // 进入页面默认不开启语音：保持「已暂停」状态，等用户点麦克风按钮再申请权限并开始收音
  status.value = 'paused'
  // 进入页面即预创建语音会话并预热后端（记忆召回/对话模型/TTS 配置）：
  // 首轮提问直接复用会话，缩短首句等待；预热失败静默，不影响正常对话
  precreateSession()
  void warmupVoiceDialog({
    agentId: effectiveAgent.value.id,
    agentSourceTenantId: effectiveAgent.value.sourceTenantId,
    ttsModelId: ttsModelId.value,
  })
})

onBeforeUnmount(() => {
  if (clockTimer) window.clearInterval(clockTimer)
  stopLocalTtsPolling()
  stopScrollAnim()
  streamObserver?.disconnect()
  streamObserver = null
  document.removeEventListener('click', closeMenu)
  window.removeEventListener('keydown', onKeydown)
  stopSpeech()
  stopStream()
  stopCamera()
  capture.stop()
  // 离开页面：清理预创建但从未提问的空会话，避免记录列表出现空记录
  void detachSession().then(({ sid, spoken }) => {
    if (sid && !spoken) void deleteVoiceSession(sid).catch(() => undefined)
  })
})
</script>

<style lang="less" scoped src="./assistantVoice.less"></style>
