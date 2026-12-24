<template>
  <div class="meeting-room">
    <!-- 顶栏：会议标题 + 元信息 + 操作按钮（排版对齐「新对话」的 topbar） -->
    <header class="room-topbar">
      <div class="tb-main">
        <div class="tb-title-row">
          <div class="tb-title">{{ store.currentRoom?.title }}</div>
          <t-tag v-if="isFreeMode" size="small" theme="warning" variant="light">
            {{ $t('meeting.modeFree') }}
          </t-tag>
          <!-- 显式阶段：点击展开事件时间线，回答「会议现在走到哪」 -->
          <t-tag v-if="phaseLabel" class="phase-tag" size="small" variant="light"
            :theme="meetingPhaseTheme(store.currentRoom?.phase || '')" :title="$t('meeting.phaseHint')"
            @click="showTimeline = true">
            {{ phaseLabel }}
          </t-tag>
        </div>
        <div v-if="store.currentRoom?.description" class="tb-desc">{{ store.currentRoom.description }}</div>
      </div>
      <div class="tb-actions">
        <t-button size="small" theme="default" variant="outline" :disabled="!store.discussing" @click="interrupt">
          {{ $t('meeting.interrupt') }}
        </t-button>
        <t-button size="small" theme="default" variant="outline" :disabled="isArchived" @click="openGenerate()">
          {{ $t('meeting.generateArtifact') }}
        </t-button>
        <t-button size="small" theme="default" variant="outline" @click="showArtifacts = true">
          {{ $t('meeting.artifacts') }}
        </t-button>
        <t-button size="small" theme="default" variant="outline" :disabled="isArchived"
          @click="showItemDrafts = true">
          {{ $t('meeting.itemDrafts') }}
        </t-button>
      </div>
    </header>

    <!-- 归档只读态提示条 -->
    <t-alert v-if="isArchived" :message="$t('meeting.archivedBanner')" theme="info" class="archived-banner" />

    <!-- 议程条：开启结构性治理且已拆解议程时展示，回答"讨论到哪、还剩什么" -->
    <div v-if="store.currentRoom?.agenda_enabled && store.agenda.length" class="agenda-bar">
      <div class="agenda-summary">
        <span class="agenda-progress">
          {{ $t('meeting.agendaProgress', { current: agendaCurrentIndex, total: store.agenda.length }) }}
        </span>
        <span v-if="store.activeAgendaItem" class="agenda-current">
          {{ store.activeAgendaItem.title }}
        </span>
      </div>
      <div class="agenda-items">
        <t-tag v-for="item in store.agenda" :key="item.id" size="small" variant="light"
          :theme="agendaTagTheme(item.status)" :title="item.goal">
          {{ item.seq + 1 }}. {{ item.title }}
        </t-tag>
      </div>
      <t-button size="small" theme="default" variant="outline" :loading="advancingAgenda"
        :disabled="store.discussing || isArchived || !store.activeAgendaItem" @click="nextAgenda">
        {{ $t('meeting.endAgenda') }}
      </t-button>
    </div>

    <div ref="scrollRef" class="msg-scroll">
      <div class="msg-list">
        <!-- 进房/切换会议时先给加载占位，避免消息尚未拉回时对话框短暂空白 -->
        <div v-if="store.loadingRoom && !store.messages.length" class="room-loading">
          <t-loading size="small" />
          <span>{{ $t('meeting.loadingRoom') }}</span>
        </div>
        <div v-if="store.guardNotice" class="guard-notice">
          <span>{{ $t('meeting.guardNotice') }}</span>
          <t-button size="small" variant="text" @click="store.clearGuardNotice()">✕</t-button>
        </div>
        <!-- 本轮发言全部失败：讨论已暂停，用户可手动重跑本轮（失败明细见时间轴系统消息） -->
        <div v-if="store.turnFailed" class="turn-failed-notice">
          <span>{{ $t('meeting.turnFailedNotice') }}</span>
          <t-button size="small" variant="outline" :disabled="isArchived" @click="store.retryTurn()">
            {{ $t('meeting.retryTurn') }}
          </t-button>
        </div>
        <!-- 裁判判定收敛：讨论结束，由输入区上方的「下一步」决策坞引导会议走向 -->
        <div v-if="store.hasMore" class="load-earlier" @click="store.loadEarlier()">
          {{ $t('meeting.loadEarlier') }}
        </div>

        <template v-for="item in timeline" :key="item.key">
          <!-- 消息：系统 / 用户 / 智能体与主持人 -->
          <template v-if="item.type === 'message'">
            <!-- 系统消息：居中弱化胶囊 -->
            <div v-if="item.msg.sender_kind === 'system'" class="sys-msg">
              <span>{{ item.msg.content }}</span>
            </div>

            <!-- 用户消息：右对齐纯文本（不做 Markdown 解析，避免曲解输入） -->
            <div v-else-if="item.msg.sender_kind === 'user'" class="msg is-user">
              <div class="msg-body">
                <div class="sender is-user">{{ $t('meeting.senderMe') }}</div>
                <div class="bubble is-plain">{{ item.msg.content }}</div>
              </div>
            </div>

            <!-- 智能体 / 主持人消息：左对齐头像 + Markdown 渲染（引用标签转 chip） -->
            <div v-else class="msg">
              <div class="avatar" :class="messageAvatarClass(item.msg)">{{ avatarText(item.msg) }}</div>
              <div class="msg-body">
                <div class="sender">
                  <span class="sender-name">{{ senderLabel(item.msg) }}</span>
                  <t-tag v-if="item.msg.is_solution" size="small" theme="primary" variant="light">
                    {{ $t('meeting.solution') }} v{{ item.msg.solution_version }}
                  </t-tag>
                  <t-tag v-else-if="item.msg.is_consensus" size="small" theme="success" variant="light">
                    {{ $t('meeting.consensus') }}
                  </t-tag>
                  <t-tag v-else-if="item.msg.sender_kind === 'agent'" size="small" variant="light">
                    {{ $t('meeting.senderAgent') }}
                  </t-tag>
                </div>
                <!-- 方案消息不在对话流内展开正文，仅展示方案链接，点击弹窗查看 -->
                <button v-if="item.msg.is_solution" type="button" class="solution-link"
                  @click="openSolution(item.msg)">
                  <t-icon name="file" />
                  <span>{{ $t('meeting.viewSolution', { v: item.msg.solution_version }) }}</span>
                </button>
                <div v-else class="bubble markdown-content" :class="{ 'is-consensus': item.msg.is_consensus }"
                  v-html="renderMarkdown(item.msg)" />
              </div>
            </div>
          </template>

          <!-- 产物交付：由生成它的智能体署名，按生成时刻插入对话流，不再固定在底部 -->
          <div v-else-if="item.type === 'artifact'" class="msg artifact-inline" :data-artifact-id="item.artifact.id">
            <div class="avatar artifact-avatar" :class="artifactAvatarClass(item.artifact)">{{ artifactAvatarText(item.artifact) }}</div>
            <div class="msg-body">
              <div class="sender">
                <span class="sender-name">{{ artifactSenderLabel(item.artifact) }}</span>
                <t-tag size="small" theme="primary" variant="light">
                  {{ $t('meeting.inlineArtifacts') }}
                </t-tag>
              </div>
              <div class="artifact-cards">
                <div class="artifact-card">
                  <div class="ac-main">
                    <div class="ac-title" :title="inlineArtifactTitle(item.artifact)">{{ inlineArtifactTitle(item.artifact) }}</div>
                    <div class="ac-meta">
                      <span>{{ inlineArtifactKind(item.artifact) }}</span>
                      <span v-if="item.artifact.file_size">· {{ inlineArtifactSize(item.artifact.file_size) }}</span>
                    </div>
                  </div>
                  <t-button size="small" theme="primary" variant="text" @click="openInlineArtifact(item.artifact)">
                    {{ item.artifact.file_name ? $t('meeting.download') : $t('meeting.exportMd') }}
                  </t-button>
                </div>
              </div>
            </div>
          </div>
        </template>

        <!-- 优先展示具体是谁在组织发言，否则退回通用的"讨论中" -->
        <div v-if="store.thinkingSpeaker" class="discussing">
          <t-loading size="small" />
          <span>{{ $t('meeting.thinking', { name: store.thinkingSpeaker.agent_name }) }}</span>
        </div>
        <div v-else-if="store.discussing" class="discussing">
          <t-loading size="small" />
          <span>{{ $t('meeting.discussing') }}</span>
        </div>

        <!-- 主持人分析议题中：开场消息尚未回流，先在对话框内给出明确等待提示（避免空白无反馈） -->
        <div v-if="openingWaiting" class="discussing">
          <t-loading size="small" />
          <span>{{ $t('meeting.openingAnalyzing') }}</span>
        </div>
      </div>
    </div>

    <ArtifactDrawer v-model:visible="showArtifacts" :room-id="roomId"
      :current-solution-message-id="store.currentRoom?.current_solution_message_id ?? ''" />

    <!-- 整理为事项：讨论结果 → 结构化草稿 → 确认同步到 SOP 项目 -->
    <ItemDraftDialog v-model:visible="showItemDrafts" :room-id="roomId"
      :has-source="!!store.currentRoom?.source_id"
      :source-item-id="store.currentRoom?.source_id ?? ''" @synced="onItemDraftsSynced" />

    <MeetingTimelineDrawer v-model:visible="showTimeline" :room-id="roomId" />

    <ArtifactGenerateDialog v-model:visible="showGenerate" :initial-kind="generateKind"
      @requested="onArtifactRequested" />

    <!-- 方案正文弹窗：对话流仅展示方案链接，点击后在此查看完整方案 -->
    <t-dialog :visible="!!solutionMsg" :header="solutionDialogTitle" :footer="false" :width="1000"
      placement="center" :z-index="2700" dialog-class-name="meeting-form-dialog meeting-solution-dialog"
      attach="body" @close="solutionMsg = null">
      <div v-if="solutionMsg" class="solution-dialog-content markdown-content"
        v-html="renderMarkdown(solutionMsg)" />
    </t-dialog>

    <!-- 开场确认坞：待确认态常驻输入区上方，免去回滚消息找按钮；两种语义（澄清 / 确认）共用一处 -->
    <div v-if="isAwaiting" class="confirm-dock">
      <div class="confirm-dock__main">
        <div class="confirm-dock__title">
          <t-icon name="chat-bubble-smile" />
          <span>{{ needsClarification ? $t('meeting.confirmDockClarifyTitle') : $t('meeting.confirmDockTitle') }}</span>
        </div>
        <p class="confirm-dock__desc">
          {{ needsClarification ? $t('meeting.confirmDockClarifyDesc') : $t('meeting.confirmDockDesc') }}
        </p>
        <!-- 已收敛主题：让用户先核对主持人理解的是否为他要讨论的议题 -->
        <p v-if="topicBrief" class="confirm-dock__topic">
          <span class="confirm-dock__topic-label">{{ $t('meeting.confirmDockTopic') }}</span>
          <span>{{ topicBrief }}</span>
        </p>
      </div>
      <div class="confirm-dock__actions">
        <t-button theme="primary" :loading="confirming" :disabled="adjustMode" @click="startMeeting">
          {{ needsClarification ? $t('meeting.skipClarifyStart') : $t('meeting.startMeeting') }}
        </t-button>
        <t-button theme="default" variant="outline" :disabled="confirming" @click="toggleAdjustMode">
          {{ adjustMode ? $t('meeting.cancelAdjustFlow') : $t('meeting.adjustFlow') }}
        </t-button>
      </div>
    </div>

    <!-- 共识后的「下一步」：收敛即引导会议走向（生成方案 / 补充讨论 / 追加议题 / 结束会议），替代旧的采纳评审 -->
    <div v-if="showNextStepDock" class="next-step-dock">
      <div class="next-step-dock__main">
        <div class="next-step-dock__title">
          <t-icon name="check-circle" />
          <span>{{ $t('meeting.nextStepTitle') }}</span>
        </div>
        <p class="next-step-dock__desc">{{ $t('meeting.nextStepDesc') }}</p>
        <!-- 追加新议题：就地输入标题与目标，确认后才创建并开题 -->
        <div v-if="appendingAgenda" class="next-step-dock__form">
          <t-input v-model="newAgendaTitle" size="small" :maxlength="40"
            :placeholder="$t('meeting.newAgendaTitlePlaceholder')" />
          <t-input v-model="newAgendaGoal" size="small" :maxlength="120"
            :placeholder="$t('meeting.newAgendaGoalPlaceholder')" />
        </div>
      </div>
      <div class="next-step-dock__actions">
        <template v-if="appendingAgenda">
          <t-button size="small" theme="primary" :loading="agendaActing" :disabled="!newAgendaTitle.trim()"
            @click="submitNewAgenda">{{ $t('meeting.confirmAppendAgenda') }}</t-button>
          <t-button size="small" theme="default" variant="outline" :disabled="agendaActing" @click="cancelAppendAgenda">
            {{ $t('meeting.cancel') }}
          </t-button>
        </template>
        <template v-else>
          <t-button size="small" theme="primary" :loading="artifactGenerating" @click="openGenerate('solution')">
            {{ $t('meeting.nextStepGenerate') }}
          </t-button>
          <t-button v-if="store.agenda.length" size="small" theme="default" variant="outline" :loading="agendaActing"
            :disabled="!supplementItemId" @click="continueAgenda">{{ $t('meeting.nextStepSupplement') }}</t-button>
          <t-button size="small" theme="default" variant="outline" :disabled="agendaActing" @click="openAppendAgenda">
            {{ $t('meeting.nextStepAppend') }}
          </t-button>
          <t-button size="small" theme="default" variant="text" @click="endMeeting">
            {{ $t('meeting.nextStepEnd') }}
          </t-button>
        </template>
      </div>
    </div>

    <!-- 智能体在讨论中向你提问：讨论已暂停，直接回复即可继续 -->
    <div v-if="store.awaitingUser && !isArchived" class="await-user-dock">
      <div class="await-user-dock__title">
        <t-icon name="chat-bubble-smile" />
        <span>{{ $t('meeting.awaitingUserTitle', { name: senderLabel(store.awaitingUser) }) }}</span>
      </div>
      <p class="await-user-dock__desc">{{ $t('meeting.awaitingUserDesc') }}</p>
    </div>

    <footer class="input-bar">
      <div class="input-inner">
        <!-- 会议引用的编译知识：随会议持久化，发言与产物生成均注入为参考资料 -->
        <div v-if="store.compileAssetIds.length" class="meeting-files meeting-compile-refs">
          <t-tag v-for="id in store.compileAssetIds" :key="id" size="small" variant="light" theme="success"
            class="meeting-file-tag" :title="catalogLabelOf(id)">
            <t-icon name="book" class="meeting-file-icon" />
            <span class="meeting-file-name">{{ catalogLabelOf(id) }}</span>
            <t-icon v-if="!isArchived" name="close" class="meeting-file-remove" @click="removeCompileRef(id)" />
          </t-tag>
        </div>
        <!-- 会议文件：上传后后台解析，ready 后自动进入智能体发言上下文 -->
        <div v-if="store.attachments.length || store.attachmentUploading" class="meeting-files">
          <t-tag v-for="file in store.attachments" :key="file.id" size="small" variant="light"
            :theme="fileTagTheme(file.status)" :title="file.error_message || file.file_name"
            class="meeting-file-tag">
            <t-icon name="file" class="meeting-file-icon" />
            <span class="meeting-file-name">{{ file.file_name }}</span>
            <span class="meeting-file-status">{{ fileStatusText(file.status) }}</span>
            <t-icon v-if="!isArchived" name="close" class="meeting-file-remove" @click="removeFile(file.id)" />
          </t-tag>
          <t-tag v-if="store.attachmentUploading" size="small" variant="light" theme="primary">
            {{ $t('meeting.fileUploading') }}
          </t-tag>
        </div>
        <!-- 已选 @ 的智能体 chip，可点关闭移除 -->
        <div v-if="mentions.length" class="mention-chips">
          <t-tag v-for="m in mentions" :key="m.agent_id" size="small" closable theme="primary" variant="light"
            @close="removeMention(m.agent_id)">
            @{{ m.display_name }}
          </t-tag>
        </div>
        <div v-if="adjustMode" class="adjust-chip">
          <t-tag size="small" theme="warning" variant="light" closable @close="adjustMode = false">
            {{ $t('meeting.adjustFlowMode') }}
          </t-tag>
        </div>
        <!-- 澄清态提示：告知用户当前输入用于补充会议主题（回答后主持人重出开场） -->
        <div v-else-if="needsClarification" class="adjust-chip">
          <t-tag size="small" theme="primary" variant="light">
            {{ $t('meeting.clarifyMode') }}
          </t-tag>
        </div>
        <!-- t-textarea 的键盘事件会以组件参数回调（非原生事件），故在其外层原生 div 上监听并借冒泡触发 -->
        <div class="editor" @keydown="onEditorKeydown">
          <t-textarea ref="draftRef" v-model="draft" :autosize="{ minRows: 2, maxRows: 6 }"
            :disabled="isArchived" :placeholder="inputPlaceholder" />
        </div>
        <div class="input-actions">
          <input ref="attachmentInputRef" type="file" class="attachment-input" multiple
            :accept="attachmentAccept" @change="onAttachmentSelected" />
          <t-tooltip content="引用编译知识" placement="top">
            <t-button size="small" shape="circle" variant="outline" class="attachment-trigger"
              :disabled="isArchived" aria-label="引用编译知识" @click="showCompilePicker = true">
              <t-icon name="book" size="16px" />
            </t-button>
          </t-tooltip>
          <t-tooltip :content="$t('meeting.fileUpload')" placement="top">
            <t-button size="small" shape="circle" variant="outline" class="attachment-trigger"
              :loading="store.attachmentUploading" :disabled="isArchived" :aria-label="$t('meeting.fileUpload')"
              @click="pickAttachment">
              <t-icon name="attach" size="16px" />
            </t-button>
          </t-tooltip>
          <MentionPicker @pick="addMention" />
          <t-button theme="primary" :disabled="isArchived || !draft.trim()" @click="send">
            {{ $t('meeting.send') }}
          </t-button>
        </div>
      </div>
    </footer>

    <!-- 引用 chip 的 chunk 原文浮层（组件内部已 Teleport 到 body） -->
    <ChatCitationFloat :float="citationFloat" :on-enter="cancelCitationClose" :on-leave="scheduleCitationClose" />
    <CompileReferencePicker
      :visible="showCompilePicker"
      :model-value="store.compileAssetIds"
      @update:model-value="onCompileRefsChange"
      @close="showCompilePicker = false"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRoute } from 'vue-router';
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next';
import { useMeetingStore } from '@/stores/meeting';
import { artifactDownloadUrl, exportArtifact, interruptMeeting, openMeetingStream } from '@/api/meeting';
import type {
  ArtifactKindType, MeetingArtifact, MeetingAttachmentStatus, MeetingMessage, MeetingParticipant,
} from '@/api/meeting';
import { MAX_FILE_SIZE_MB } from '@/utils';
import { createChatMarkdownRenderer, renderChatMarkdown } from '@/utils/chatMarkdownRenderer';
import { safeMarkdownToHTML, sanitizeMarkdownHTML } from '@/utils/security';
import { useChatCitationPopover } from '@/composables/useChatCitationPopover';
import { useChatReferencesDrawer } from '@/composables/useChatReferencesDrawer';
import { getChunkByIdOnly } from '@/api/knowledge-base';
import type { KnowledgeReferenceLike, ReferenceHighlightTarget } from '@/utils/referenceSources';
import ChatCitationFloat from '@/components/ChatCitationFloat.vue';
import MentionPicker from './components/MentionPicker.vue';
import ArtifactDrawer from './ArtifactDrawer.vue';
import ItemDraftDialog from './components/ItemDraftDialog.vue';
import MeetingTimelineDrawer from './MeetingTimelineDrawer.vue';
import ArtifactGenerateDialog from './components/ArtifactGenerateDialog.vue';
import CompileReferencePicker from '@/components/CompileReferencePicker.vue';
import { useCompileAssetCatalog } from '@/composables/useCompileAssetCatalog';
import { meetingPhaseLabelKey, meetingPhaseTheme } from '@/utils/meetingPhase';
import { avatarToneClass } from '@/utils/avatarTone';

const route = useRoute();
const { t } = useI18n();
const store = useMeetingStore();
const { labelOf: catalogLabelOf, ensureLoaded: ensureCompileCatalog } = useCompileAssetCatalog();
const showCompilePicker = ref(false);

const draft = ref('');
const draftRef = ref<{ focus?: () => void } | null>(null); // 「调整流程」时把光标送进输入框
// 本次发言 @ 提及的智能体（仅视图本地状态，发送时取其 agent_id 传给后端）
const mentions = ref<MeetingParticipant[]>([]);
const showArtifacts = ref(false); // 历史产物抽屉可见性（视图本地状态，不入 store）
const showTimeline = ref(false); // 会议时间线抽屉可见性
const showGenerate = ref(false); // 产物生成弹窗可见性（视图本地状态）
const showItemDrafts = ref(false); // 「整理为事项」弹窗可见性
const solutionMsg = ref<MeetingMessage | null>(null); // 方案弹窗当前展示的方案消息（null = 关闭）
// 弹窗打开时的预选形态：「下一步」的生成方案入口直达方案形态，其余入口用默认形态
const generateKind = ref<ArtifactKindType | undefined>(undefined);
const scrollRef = ref<HTMLElement | null>(null);
let closeStream: (() => void) | null = null;

// 一体化页面下切换会议只变路由参数、组件实例复用，故 roomId 需为响应式
const roomId = computed(() => (route.params.roomId as string) || '');

// 同步事项成功：关闭弹窗（事项已在 SOP 侧可查，会议视图不做二次跳转）
function onItemDraftsSynced() {
  showItemDrafts.value = false;
}

// 聊天流内产物：只展示已就绪的生成类产物（方案已有专用链接，避免重复展示）
const streamArtifacts = computed(() => store.artifacts
  .filter((a) => a.kind !== 'solution' && a.kind_type !== 'solution' && a.status === 'ready'));

// 消息与产物统一成一条时间线：产物出现在其生成时刻对应的对话位置，而不是固定末尾
type TimelineEntry =
  | { type: 'message'; key: string; at: number; msg: MeetingMessage }
  | { type: 'artifact'; key: string; at: number; artifact: MeetingArtifact };

const timeline = computed<TimelineEntry[]>(() => {
  const entries: TimelineEntry[] = store.messages.map((m) => ({
    type: 'message', key: `m:${m.id}`, at: Date.parse(m.created_at) || 0, msg: m,
  }));
  for (const a of streamArtifacts.value) {
    entries.push({ type: 'artifact', key: `a:${a.id}`, at: Date.parse(a.created_at) || 0, artifact: a });
  }
  // 同一时刻消息在前、产物紧随其后（对齐「智能体生成后立即交付」的语义）
  return entries.sort((x, y) => x.at - y.at
    || (x.type === y.type ? 0 : x.type === 'message' ? -1 : 1));
});

// 归档只读态：输入/发送/评审/生成方案全部禁用，SSE 仍保持接收（归档系统消息可推送到场）
const isArchived = computed(() => store.currentRoom?.status === 'archived');
// 自由模式：没有主持人开场与议程，顶栏给出模式标识
const isFreeMode = computed(() => store.currentRoom?.mode === 'free');
// 顶栏阶段徽标文案：仅后端已写入 phase 时展示；未知阶段回退原始值
const phaseLabel = computed(() => {
  const phase = store.currentRoom?.phase || '';
  if (!phase) return '';
  const key = meetingPhaseLabelKey(phase);
  return key ? t(key) : phase;
});

// 方案与产物共用同一生成通道：任一产物在生成中都视为「正在生成」，按钮给出 loading
const artifactGenerating = computed(() => store.artifacts.some((a) => a.status === 'generating'));

// 主持人分析议题中的等待态；超时后不再阻塞确认坞，避免 SSE 断流时用户被永久卡在等待中
const openingWaitTimedOut = ref(false);
const openingWaiting = computed(() => store.openingAnalyzing && !openingWaitTimedOut.value);
let openingWaitTimer: ReturnType<typeof setTimeout> | null = null;
function clearOpeningWaitTimer() {
  if (openingWaitTimer) clearTimeout(openingWaitTimer);
  openingWaitTimer = null;
}
// 只观察 store 侧的等待态：新一次分析开始时重置超时标记并重新计时
watch(() => store.openingAnalyzing, (analyzing) => {
  clearOpeningWaitTimer();
  openingWaitTimedOut.value = false;
  if (analyzing) openingWaitTimer = setTimeout(() => { openingWaitTimedOut.value = true; }, 120000);
}, { immediate: true });
onBeforeUnmount(clearOpeningWaitTimer);

// 待确认态：等待用户确认开场流程（确认后转 active）
// 主持人仍在分析议题（openingWaiting）时不展示确认坞，避免「分析未完成就先让用户开始会议」
const isAwaiting = computed(() => store.currentRoom?.status === 'awaiting_confirmation' && !openingWaiting.value);
const confirming = ref(false); // 「开始会议」按钮 loading
const adjustMode = ref(false); // 「调整流程」输入模式

// 切换调整模式：进入时聚焦输入框，让「去哪输入」这件事无需猜测
async function toggleAdjustMode() {
  adjustMode.value = !adjustMode.value;
  if (!adjustMode.value) return;
  await nextTick();
  draftRef.value?.focus?.();
}

// 待确认态展示的主持人收敛主题（未澄清时为空，仅展示原始标题语义）
const topicBrief = computed(() => (store.currentRoom?.topic_brief || '').trim());

// 澄清态：待确认 + 最近开场标记 needs_clarification，此时输入框语义为「补充说明主题」
const needsClarification = computed(() => isAwaiting.value && store.needsClarification);

// ---- 议程条 ----
const advancingAgenda = ref(false);
// 当前进度序号：已完成数 + 1（全部完成时停在总数）
const agendaCurrentIndex = computed(() =>
  Math.min(store.agendaDoneCount + 1, store.agenda.length || 1));
// 状态 → tdesign tag 主题：待讨论中性、讨论中主色、已覆盖成功、已跳过弱化
function agendaTagTheme(status: string): 'default' | 'primary' | 'success' | 'warning' {
  switch (status) {
    case 'active': return 'primary';
    case 'done': return 'success';
    case 'skipped': return 'warning';
    default: return 'default';
  }
}
async function nextAgenda() {
  if (!store.activeAgendaItem) return;
  advancingAgenda.value = true;
  try {
    await store.advanceAgenda(store.activeAgendaItem.id);
  } catch (e) {
    toastError(e);
  } finally {
    advancingAgenda.value = false;
  }
}

// ---- 共识后的「下一步」决策坞 ----
const appendingAgenda = ref(false);   // 追加议题内联表单是否展开
const newAgendaTitle = ref('');
const newAgendaGoal = ref('');
const agendaActing = ref(false);      // 追加/恢复议题请求进行中

// 收敛提示到达即展开决策坞；但只有"全部议题都已完成"时才引导会议走向，
// 议题中途收束由主持人自动过渡到下一议题，不再打断用户节奏。
const allAgendaSettled = computed(() =>
  !store.agenda.length || store.agenda.every(it => it.status === 'done' || it.status === 'skipped'));
const showNextStepDock = computed(() => !!store.consensusNotice && allAgendaSettled.value && !isArchived.value);

// 「补充讨论」目标议题：优先最近一个已结束议题（收敛通常发生在其结束后），无则退回活跃议题
const supplementItemId = computed(() => {
  const list = store.agenda;
  for (let i = list.length - 1; i >= 0; i -= 1) {
    if (list[i].status === 'done') return list[i].id;
  }
  return store.activeAgendaItem?.id ?? '';
});

function openAppendAgenda() {
  appendingAgenda.value = true;
  newAgendaTitle.value = '';
  newAgendaGoal.value = '';
}

function cancelAppendAgenda() {
  appendingAgenda.value = false;
}

// 议题操作统一收口：loading 开关 + 错误提示，避免多处重复
async function runAgendaAction(action: () => Promise<void>) {
  agendaActing.value = true;
  try {
    await action();
  } catch (e) {
    toastError(e);
  } finally {
    agendaActing.value = false;
  }
}

// 追加议题：后端落开题消息并经 SSE 回流，成功后收起表单（store 同时清掉收敛提示）
async function submitNewAgenda() {
  const title = newAgendaTitle.value.trim();
  if (!title) return;
  await runAgendaAction(async () => {
    await store.appendAgenda(title, newAgendaGoal.value.trim());
    appendingAgenda.value = false;
  });
}

// 继续讨论本议题：恢复最近完成议题为 active，后端重新开题并跑一轮讨论
async function continueAgenda() {
  const itemId = supplementItemId.value;
  if (!itemId) return;
  await runAgendaAction(() => store.reopenAgenda(itemId));
}

// 结束会议：归档前二次确认，避免误触导致只读
function endMeeting() {
  const dialog = DialogPlugin.confirm({
    header: t('meeting.endMeetingTitle'),
    body: t('meeting.endMeetingDesc'),
    theme: 'warning',
    confirmBtn: t('meeting.endMeetingConfirm'),
    cancelBtn: t('meeting.cancel'),
    onConfirm: async () => {
      dialog.destroy();
      try {
        await store.archive();
      } catch (e) {
        toastError(e);
      }
    },
  });
}

const inputPlaceholder = computed(() => {
  if (adjustMode.value) return t('meeting.adjustFlowPlaceholder');
  if (needsClarification.value) return t('meeting.clarifyPlaceholder');
  // 讨论进行中不再锁输入：用户可随时插话，被 @ 的智能体会优先回应
  if (store.discussing) return t('meeting.speakingPlaceholder');
  return t('meeting.inputPlaceholder');
});

// 方案弹窗标题：按版本号展示，如「方案 v1」
const solutionDialogTitle = computed(() => (solutionMsg.value
  ? `${t('meeting.solution')} v${solutionMsg.value.solution_version}`
  : ''));

// 打开方案弹窗查看完整正文
function openSolution(m: MeetingMessage) {
  solutionMsg.value = m;
}

// Markdown 渲染器与结果缓存：同一消息内容未变时直接复用 HTML，避免重复 parse
const markdownRenderer = createChatMarkdownRenderer();
const renderCache = new Map<string, { content: string; html: string }>();

function renderMarkdown(m: MeetingMessage): string {
  const raw = m.content || '';
  const hit = renderCache.get(m.id);
  if (hit && hit.content === raw) return hit.html;
  const html = renderChatMarkdown(raw, {
    renderer: markdownRenderer,
    escapeMarkdown: safeMarkdownToHTML,
    sanitizeHtml: sanitizeMarkdownHTML,
    streaming: false,
  });
  renderCache.set(m.id, { content: raw, html });
  return html;
}

// 会议室消息里的引用 chip 只带 chunk id，点击时按需取回 chunk 元信息，
// 合成侧边栏「原位视图」所需的引用对象（与「新对话」的引用结构对齐）
async function loadCitationReferences(target: ReferenceHighlightTarget): Promise<KnowledgeReferenceLike[]> {
  const chunkId = String(target.chunkId || '').trim();
  if (!chunkId) return [];
  try {
    const res = await getChunkByIdOnly(chunkId) as { data?: Record<string, any> };
    const data = res?.data;
    if (!data?.knowledge_id) return [];
    return [{
      id: chunkId,
      knowledge_id: data.knowledge_id,
      knowledge_base_id: data.knowledge_base_id || target.knowledgeBaseId,
      knowledge_title: target.documentTitle,
      chunk_type: data.chunk_type,
      content: data.content,
      source_locators: data.source_locators,
    }];
  } catch {
    return []; // 取不到原文时回退到悬停浮层
  }
}

// 引用 chip 的 hover/click 交互：根容器上的事件代理，消息动态新增无需重新绑定
const { float: citationFloat, cancelClose: cancelCitationClose, scheduleClose: scheduleCitationClose }
  = useChatCitationPopover(scrollRef, { loadReferences: loadCitationReferences });

// 切换会议时关闭引用侧边栏，避免残留上一场会议的引用
const referencesDrawer = useChatReferencesDrawer();

onMounted(() => {
  void openRoom(roomId.value);
  // 编译资产目录用于引用 chip 名称展示，失败不阻塞会议
  void ensureCompileCatalog().catch(() => undefined);
});

// 侧栏切换会议：重新拉取房间与消息并重建 SSE 连接
watch(roomId, (id) => {
  void openRoom(id);
});

onBeforeUnmount(() => {
  closeStream?.();
  store.leaveRoom();
});

// 监听最后一条消息 id：prepend 加载更早消息时末条 id 不变，仅追加时滚动到底部
watch(() => store.messages[store.messages.length - 1]?.id, () => nextTick(scrollToBottom));

async function openRoom(id: string) {
  if (!id) return;
  // 切换房间前先断开旧连接并清空视图本地状态，避免串台
  closeStream?.();
  closeStream = null;
  renderCache.clear();
  referencesDrawer?.close();
  mentions.value = [];
  draft.value = '';
  showArtifacts.value = false;
  showGenerate.value = false;
  solutionMsg.value = null;
  adjustMode.value = false;
  confirming.value = false;
  store.leaveRoom();
  // 先订阅 SSE，再拉历史消息：开场与首轮讨论可能在拉取窗口内生成，
  // 先订阅可避免这些消息漏收；enterRoom 会按 id 去重合并。
  closeStream = openMeetingStream(id, {
    onEvent: (event, data) => store.applyStreamEvent(event, data),
    onError: () => { /* M1：视图显示离线提示即可，重连留给 M2 */ },
  });
  try {
    await store.enterRoom(id);
  } catch {
    closeStream?.();
    closeStream = null;
    MessagePlugin.error(t('meeting.loadFailed'));
    return;
  }
  await nextTick();
  scrollToBottom();
}

function scrollToBottom() {
  const el = scrollRef.value;
  if (el) el.scrollTop = el.scrollHeight;
}

// 聊天流内产物的展示与下载：文件走会话下载端点，纯文本形态走 .md 导出
// 产物署名：优先生成智能体的展示名，历史产物无生成者时回退通用「会议产物」标签
function artifactSenderLabel(a: MeetingArtifact): string {
  if (a.agent_name) return a.agent_name;
  if (a.agent_id) {
    const p = store.currentRoom?.participants?.find(
      (x) => x.kind === 'agent' && x.agent_id === a.agent_id);
    if (p?.display_name) return p.display_name;
  }
  return t('meeting.inlineArtifacts');
}

// 生成者头像与讨论消息共用色板；无生成者的历史产物用品牌浅绿兜底
function artifactAvatarClass(a: MeetingArtifact): string {
  return a.agent_id ? avatarToneClass(a.agent_id) : 'avatar-tone-brand';
}

function artifactAvatarText(a: MeetingArtifact): string {
  const label = artifactSenderLabel(a).trim();
  return label ? label.charAt(0).toUpperCase() : '产';
}

function inlineArtifactTitle(a: MeetingArtifact): string {
  return a.title || a.file_name || inlineArtifactKind(a);
}

function inlineArtifactKind(a: MeetingArtifact): string {
  const key: Record<string, string> = {
    report_markdown: 'kindReportMarkdown',
    minutes: 'kindMinutes',
    todo_list: 'kindTodoList',
    docx: 'kindDocx',
    xlsx: 'kindXlsx',
    pptx: 'kindPptx',
    html_report: 'kindHtmlReport',
    chart_image: 'kindChartImage',
  };
  return t(`meeting.${key[a.kind_type] || 'kindReportMarkdown'}`);
}

function inlineArtifactSize(bytes?: number): string {
  if (!bytes) return '';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
}

async function openInlineArtifact(a: MeetingArtifact) {
  try {
    // 动态引入保持首屏包体：下载/导出只在用户点击时加载
    const { getDown } = await import('../../utils/request');
    const blob = a.file_name
      ? await getDown(artifactDownloadUrl(roomId.value, a.id))
      : await exportArtifact(roomId.value, a.id);
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = a.file_name || `${inlineArtifactTitle(a)}.md`;
    link.click();
    URL.revokeObjectURL(url);
  } catch (e) {
    MessagePlugin.error((e as Error)?.message || t('meeting.loadFailed'));
  }
}

// 产物就绪后滚动到它所在的位置：产物按时间嵌在消息流中，不再固定末尾
watch(() => streamArtifacts.value.map((a) => a.id).join(','), async (ids) => {
  if (!ids) return;
  await nextTick();
  const last = streamArtifacts.value[streamArtifacts.value.length - 1];
  if (!last) return;
  scrollRef.value?.querySelector<HTMLElement>(`[data-artifact-id="${last.id}"]`)
    ?.scrollIntoView({ block: 'nearest' });
});

// 统一错误提示：后端对归档房间的写操作返回 403（message 含 archived），映射为只读提示
function toastError(e: unknown) {
  const msg = (e as Error)?.message || '';
  if (msg.includes('archived')) {
    MessagePlugin.warning(t('meeting.archivedForbidden'));
    return;
  }
  MessagePlugin.error(msg || t('meeting.loadFailed'));
}

function senderLabel(m: MeetingMessage): string {
  if (m.sender_kind === 'host') return t('meeting.senderHost');
  if (m.sender_kind === 'system') return t('meeting.senderSystem');
  if (m.sender_kind === 'user') return t('meeting.senderMe');
  const p = store.currentRoom?.participants?.find(
    x => x.kind === 'agent' && x.agent_id === m.sender_id);
  return p?.display_name ?? m.sender_id.slice(0, 8);
}

// 头像取发送者首字；系统/主持人/智能体均适配
function avatarText(m: MeetingMessage): string {
  const label = senderLabel(m).trim();
  return label ? label.charAt(0).toUpperCase() : '?';
}

// 智能体按 sender_id 稳定取色；主持人用中性灰，与智能体区分
function messageAvatarClass(m: MeetingMessage): string {
  return m.sender_kind === 'host' ? 'avatar-tone-host' : avatarToneClass(m.sender_id);
}

// 点击候选智能体加入 chip（按 agent_id 去重）
function addMention(p: MeetingParticipant) {
  if (!mentions.value.some(m => m.agent_id === p.agent_id)) {
    mentions.value.push(p);
  }
}

function removeMention(agentId: string) {
  mentions.value = mentions.value.filter(m => m.agent_id !== agentId);
}

// 开场消息判定与「最近一条」限定（调整流程会产生多条 opening，只渲染最后一组的按钮）
function isOpening(m: MeetingMessage): boolean {
  return (m.payload as { stage?: string } | null | undefined)?.stage === 'opening';
}

function isLatestOpening(m: MeetingMessage): boolean {
  if (!isOpening(m)) return false;
  const list = store.messages;
  for (let i = list.length - 1; i >= 0; i -= 1) {
    if (isOpening(list[i])) return list[i].id === m.id;
  }
  return false;
}

async function startMeeting() {
  confirming.value = true;
  try {
    await store.confirm();
  } catch (e) {
    toastError(e);
  } finally {
    confirming.value = false;
  }
}

// 输入框键盘约定：Enter 直接发送，Ctrl+Enter（及 Shift+Enter）换行；输入法组合中不拦截
function onEditorKeydown(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return;
  if (e.key !== 'Enter' || e.ctrlKey || e.shiftKey || e.altKey || e.metaKey) return;
  e.preventDefault();
  if (isArchived.value) return;
  void send();
}

async function send() {
  const content = draft.value.trim();
  if (!content) return;
  const ids = mentions.value.map(m => m.agent_id);
  draft.value = '';
  mentions.value = [];                            // 发送后清空已选 @ 的智能体
  try {
    await store.speak(content, ids, adjustMode.value);
    adjustMode.value = false;
  } catch (e) {
    draft.value = content;                          // 失败时回填，避免丢内容
    toastError(e);
  }
}

// ---- 会议文件上传 ----
const attachmentInputRef = ref<HTMLInputElement | null>(null);
const ATTACHMENT_MAX = 5; // 与后端 MaxTemporaryAttachmentsPerMessage 一致
// 与聊天附件支持的类型对齐；后端还会按租户解析引擎再校验一次
const attachmentAccept = '.pdf,.doc,.docx,.xls,.xlsx,.ppt,.pptx,.epub,.mhtml,.xmind,'
  + '.txt,.md,.markdown,.csv,.json,.xml,.html,.yaml,.yml,.log,.jpg,.jpeg,.png,.gif,.bmp,.tiff,.webp';

function pickAttachment() {
  if (isArchived.value) return;
  attachmentInputRef.value?.click();
}

async function onAttachmentSelected(event: Event) {
  const input = event.target as HTMLInputElement;
  const files = Array.from(input.files || []);
  input.value = ''; // 允许再次选择同一个文件
  if (!files.length) return;
  if (store.attachments.length + files.length > ATTACHMENT_MAX) {
    MessagePlugin.warning(t('meeting.fileTooMany', { max: ATTACHMENT_MAX }));
    return;
  }
  for (const file of files) {
    if (file.size > MAX_FILE_SIZE_MB * 1024 * 1024) {
      MessagePlugin.warning(t('meeting.fileTooLarge', { name: file.name, max: MAX_FILE_SIZE_MB }));
      continue;
    }
    try {
      await store.uploadAttachment(file);
      MessagePlugin.success(t('meeting.fileUploaded'));
    } catch (e) {
      toastError(e);
    }
  }
}

// 更新本会议引用的编译资产（选择器确认 / 移除 chip 共用）
async function onCompileRefsChange(ids: string[]) {
  try {
    await store.updateCompileRefs(ids);
    MessagePlugin.success('已更新编译知识引用');
  } catch (e: any) {
    MessagePlugin.error(e?.message || '更新编译知识引用失败');
  }
}
async function removeCompileRef(id: string) {
  await onCompileRefsChange(store.compileAssetIds.filter((x) => x !== id));
}

async function removeFile(attachmentId: string) {
  try {
    await store.removeAttachment(attachmentId);
  } catch (e) {
    toastError(e);
  }
}

function fileTagTheme(status: MeetingAttachmentStatus): 'primary' | 'success' | 'danger' | 'default' {
  switch (status) {
    case 'ready': return 'success';
    case 'failed': return 'danger';
    case 'uploaded':
    case 'processing': return 'primary';
    default: return 'default';
  }
}

function fileStatusText(status: MeetingAttachmentStatus): string {
  switch (status) {
    case 'ready': return t('meeting.fileReady');
    case 'failed': return t('meeting.fileFailed');
    default: return t('meeting.fileParsing');
  }
}

// 打开产物生成弹窗：kind 为空时用弹窗默认形态（含方案）；方案形态即原「生成方案」
function openGenerate(kind?: ArtifactKindType) {
  generateKind.value = kind;
  showGenerate.value = true;
}

// 产物提交成功：保持列表态观看 loading 卡片；方案形态同时打开历史产物抽屉便于查看进度
function onArtifactRequested() {
  showArtifacts.value = true;
}

// 主动打断进行中的讨论轮
async function interrupt() {
  try {
    await interruptMeeting(roomId.value);
  } catch (e) {
    toastError(e);
  }
}
</script>

<style lang="less" scoped>
// 会议室内页：纸感编辑风（白底纸面 + 暖米发丝线 + 苔绿强调 + 衬线标题/等宽数字）
// 视觉口径对齐 SOP 工作台；颜色/字体只取 --sop-*，字号/圆角/间距/动效只取 --app-*
// Markdown 排版与引用 chip 样式复用「新对话」的单一来源，会议室内保持一致观感
@import '../../components/css/chat-markdown.less';
@import '../../components/css/chat-citations.less';

.meeting-room {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--sop-paper);
  color: var(--sop-ink);
}

/* ================= TDesign 局部收口：标签 / 按钮 / 输入 ================= */
.meeting-room :deep(.t-tag) {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 20px;
  padding: 0 8px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-pill);
  background: var(--sop-surface-soft);
  color: var(--sop-ink-2);
  font-size: var(--app-text-2xs);
  font-weight: 400;
  line-height: 1;
  box-shadow: none;
}

.meeting-room :deep(.t-tag--primary),
.meeting-room :deep(.t-tag--success) {
  border-color: color-mix(in srgb, var(--sop-moss) 30%, transparent);
  background: var(--sop-moss-tint);
  color: var(--sop-moss);
}

.meeting-room :deep(.t-tag--warning) {
  border-color: color-mix(in srgb, var(--sop-amber) 32%, transparent);
  background: var(--sop-amber-bg);
  color: var(--sop-amber);
}

.meeting-room :deep(.t-tag--danger) {
  border-color: color-mix(in srgb, var(--sop-red) 30%, transparent);
  background: var(--sop-red-bg);
  color: var(--sop-red);
}

.meeting-room :deep(.t-tag--default) {
  border-color: var(--sop-line);
  background: var(--sop-surface-mute);
  color: var(--sop-muted);
}

.meeting-room :deep(.t-button) {
  height: 30px;
  padding: 0 var(--app-space-3);
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-sm);
  background: var(--sop-card);
  color: var(--sop-ink-2);
  font-size: var(--app-text-xs);
  box-shadow: none;
  transition:
    border-color var(--app-motion-fast),
    background-color var(--app-motion-fast),
    color var(--app-motion-fast);
}

.meeting-room :deep(.t-button__text) {
  font-size: inherit;
}

.meeting-room :deep(.t-button:hover) {
  border-color: var(--sop-line-2);
  background: var(--sop-card);
  color: var(--sop-ink);
}

.meeting-room :deep(.t-button.t-button--theme-primary) {
  border-color: var(--sop-moss);
  background: var(--sop-moss);
  color: var(--sop-paper);
}

.meeting-room :deep(.t-button.t-button--theme-primary:hover) {
  border-color: color-mix(in srgb, var(--sop-moss) 88%, var(--sop-ink));
  background: color-mix(in srgb, var(--sop-moss) 88%, var(--sop-ink));
  color: var(--sop-paper);
}

.meeting-room :deep(.t-button.t-button--theme-danger) {
  border-color: color-mix(in srgb, var(--sop-red) 34%, transparent);
  background: color-mix(in srgb, var(--sop-red) 5%, var(--sop-card));
  color: var(--sop-red);
}

.meeting-room :deep(.t-button.t-button--theme-danger:hover) {
  border-color: color-mix(in srgb, var(--sop-red) 52%, transparent);
  background: var(--sop-red-bg);
  color: var(--sop-red);
}

.meeting-room :deep(.t-button.t-button--variant-text) {
  padding: 0 8px;
  border-color: transparent;
  background: transparent;
  color: var(--sop-muted);
}

.meeting-room :deep(.t-button.t-button--variant-text:hover) {
  border-color: transparent;
  background: var(--sop-surface-mute);
  color: var(--sop-ink);
}

.meeting-room :deep(.t-button.t-button--variant-text.t-button--theme-primary) {
  color: var(--sop-moss);
}

.meeting-room :deep(.t-button.t-button--variant-text.t-button--theme-primary:hover) {
  background: var(--sop-moss-tint);
  color: var(--sop-moss);
}

.meeting-room :deep(.t-button.t-button--variant-text.t-button--theme-danger) {
  color: var(--sop-red);
}

.meeting-room :deep(.t-button.t-button--variant-text.t-button--theme-danger:hover) {
  background: var(--sop-red-bg);
  color: var(--sop-red);
}

.meeting-room :deep(.t-button.t-is-disabled) {
  opacity: 0.45;
  cursor: not-allowed;
}

.meeting-room :deep(.t-input) {
  border-color: var(--sop-line);
  border-radius: var(--app-radius-sm);
  background: var(--sop-card);
  box-shadow: none;
  transition:
    border-color var(--app-motion-fast),
    box-shadow var(--app-motion-fast);
}

.meeting-room :deep(.t-input:hover) {
  border-color: var(--sop-line-2);
}

.meeting-room :deep(.t-input.t-is-focused) {
  border-color: color-mix(in srgb, var(--sop-moss) 50%, transparent);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--sop-moss) 7%, transparent);
}

.meeting-room :deep(.t-input__inner) {
  color: var(--sop-ink);
  font-size: var(--app-text-sm);
}

.meeting-room :deep(.t-input__inner::placeholder) {
  color: var(--sop-muted);
}

/* ---------- 顶栏 ---------- */
.room-topbar {
  display: flex;
  align-items: center;
  gap: var(--app-space-3);
  flex: 0 0 56px;
  height: 56px;
  padding: 0 var(--app-space-4) 0 var(--app-space-5);
  border-bottom: 1px solid var(--sop-line);
  background: color-mix(in srgb, var(--sop-paper) 92%, transparent);
  backdrop-filter: blur(10px) saturate(1.1);
}

.tb-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 2px;
}

.tb-title-row {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  min-width: 0;
}

// 会议标题：衬线字，与工作台项目名同一层级
.tb-title {
  min-width: 0;
  overflow: hidden;
  color: var(--sop-ink);
  font-family: var(--sop-serif);
  font-size: var(--app-text-xl);
  font-weight: 600;
  line-height: 1.35;
  letter-spacing: 0.01em;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.phase-tag {
  flex: 0 0 auto;
  cursor: pointer;
  transition: opacity var(--app-motion-fast);
}

.phase-tag:hover {
  opacity: 0.82;
}

.tb-desc {
  overflow: hidden;
  color: var(--sop-muted);
  font-size: var(--app-text-xs);
  line-height: 1.5;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tb-actions {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

.tb-actions :deep(.t-button),
.agenda-bar :deep(.t-button) {
  height: 28px;
  padding: 0 10px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-sm);
  background: var(--sop-card);
  color: var(--sop-ink-2);
  font-size: var(--app-text-xs);
  box-shadow: none;
}

.tb-actions :deep(.t-button__text),
.agenda-bar :deep(.t-button__text) {
  font-size: inherit;
}

.tb-actions :deep(.t-button:hover),
.agenda-bar :deep(.t-button:hover) {
  border-color: var(--sop-line-2);
  background: var(--sop-card);
  color: var(--sop-ink);
}

.tb-actions :deep(.t-button.t-is-disabled),
.agenda-bar :deep(.t-button.t-is-disabled) {
  opacity: 0.45;
  cursor: not-allowed;
}

.archived-banner {
  flex: 0 0 auto;
  margin: var(--app-space-2) var(--app-space-5) 0;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-md);
  background: var(--sop-surface-soft);
  color: var(--sop-ink-2);
}

.archived-banner :deep(.t-alert__icon) {
  color: var(--sop-moss);
}

.archived-banner :deep(.t-alert__message) {
  color: var(--sop-ink-2);
  font-size: var(--app-text-xs);
  line-height: 1.6;
}

/* ---------- 议程条 ---------- */
.agenda-bar {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  gap: var(--app-space-3);
  margin: var(--app-space-2) var(--app-space-5) 0;
  padding: var(--app-space-2) var(--app-space-3);
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-card);
  box-shadow: var(--sop-shadow-panel);
}

.agenda-summary {
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 96px;
  padding-right: var(--app-space-3);
  border-right: 1px dashed var(--sop-line);
}

.agenda-progress {
  color: var(--sop-muted);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.04em;
}

.agenda-current {
  max-width: 200px;
  overflow: hidden;
  color: var(--sop-ink);
  font-size: var(--app-text-sm);
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.agenda-items {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  max-height: 48px;
  overflow-y: auto;
}

/* ---------- 消息滚动区 ---------- */
.msg-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior-y: contain;
  scrollbar-gutter: stable;
  scrollbar-width: thin;
  padding: var(--app-space-5) 0 var(--app-space-3);
}

.msg-list {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-5);
  width: 100%;
  max-width: 820px;
  margin: 0 auto;
  padding: 0 var(--app-space-5);
}

/* 系统消息：居中纸面胶囊 */
.sys-msg {
  text-align: center;
  color: var(--sop-muted);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.02em;

  span {
    display: inline-block;
    padding: 3px var(--app-space-3);
    border: 1px solid var(--sop-line);
    border-radius: var(--app-radius-pill);
    background: var(--sop-card);
  }
}

.load-earlier {
  align-self: center;
  padding: 0 0 1px;
  border-bottom: 1px solid color-mix(in srgb, var(--sop-moss) 28%, transparent);
  color: var(--sop-moss);
  font-size: var(--app-text-xs);
  cursor: pointer;
  transition: border-color var(--app-motion-fast);
}

.load-earlier:hover {
  border-bottom-color: var(--sop-moss);
}

.guard-notice {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: var(--app-space-2) var(--app-space-3);
  border: 1px solid color-mix(in srgb, var(--sop-amber) 30%, transparent);
  border-radius: var(--app-radius-md);
  background: var(--sop-amber-bg);
  color: var(--sop-amber);
  font-size: var(--app-text-xs);
  line-height: 1.6;
}

/* 淡红底：本轮发言全部失败，提供「重试本轮」入口 */
.turn-failed-notice {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-2);
  padding: var(--app-space-2) var(--app-space-3);
  border: 1px solid color-mix(in srgb, var(--sop-red) 30%, transparent);
  border-radius: var(--app-radius-md);
  background: var(--sop-red-bg);
  color: var(--sop-red);
  font-size: var(--app-text-xs);
  line-height: 1.6;
}

/* 淡绿底：裁判判定收敛提示，与护栏提示区分 */
.consensus-notice {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: var(--app-space-2) var(--app-space-3);
  border: 1px solid color-mix(in srgb, var(--sop-moss) 30%, transparent);
  border-radius: var(--app-radius-md);
  background: var(--sop-moss-tint);
  color: var(--sop-moss);
  font-size: var(--app-text-xs);
  line-height: 1.6;
}

.discussing {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-2);
  color: var(--sop-muted);
  font-size: var(--app-text-xs);
}

.room-loading {
  display: flex;
  flex: 1;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-2);
  min-height: 160px;
  color: var(--sop-muted);
  font-size: var(--app-text-xs);
}

/* ---------- 消息气泡 ---------- */
.msg {
  display: flex;
  gap: var(--app-space-3);

  &.is-user {
    flex-direction: row-reverse;
  }

  &.is-user .msg-body {
    align-items: flex-end;
    max-width: 70%;
  }
}

// 头像：纸面方形印章，去掉彩色雾面底，统一用发丝线 + 衬线首字
.avatar {
  flex: 0 0 32px;
  width: 32px;
  height: 32px;
  display: flex;
  align-items: center;
  justify-content: center;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-md);
  background: var(--sop-surface-soft);
  color: var(--sop-ink-2);
  box-shadow: none;
  font-family: var(--sop-serif);
  font-size: var(--app-text-sm);
  font-weight: 600;
  user-select: none;
}

.avatar.avatar-tone-host {
  border-color: var(--sop-line-2);
  background: var(--sop-card);
  color: var(--sop-ink);
}

.avatar.artifact-avatar {
  border-color: color-mix(in srgb, var(--sop-moss) 28%, transparent);
  background: var(--sop-moss-tint);
  color: var(--sop-moss);
}

.msg-body {
  min-width: 0;
  max-width: 100%;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.sender {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--sop-muted);
  font-size: var(--app-text-xs);

  &.is-user {
    justify-content: flex-end;
  }
}

.sender-name {
  color: var(--sop-ink-2);
  font-weight: 500;
}

/* ---------- 聊天气泡 ---------- */
.bubble {
  padding: var(--app-space-3) var(--app-space-4);
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-card);
  color: var(--sop-ink);
  font-size: var(--app-text-base);
  line-height: 1.75;
  word-break: break-word;
  box-shadow: var(--sop-shadow-panel);

  /* 用户气泡：纯文本 + 墨色实底 */
  &.is-plain {
    white-space: pre-wrap;
    border-color: var(--sop-ink);
    background: var(--sop-ink);
    color: var(--sop-paper);
  }

  /* 共识气泡：靛蓝浅底 + 描边，标识裁判判定的收敛结论 */
  &.is-consensus {
    border-color: color-mix(in srgb, var(--sop-blue) 24%, transparent);
    background: var(--sop-blue-bg);
  }
}

// Markdown 排版 + 引用 chip（body 字号按气泡 14px，避免气泡内文字过大）
.markdown-content {
  .chat-markdown-typography();
  .chat-citation-pills();

  color: var(--sop-ink);
  font-size: var(--app-text-base);
}

/* 方案链接：对话流内不展开方案正文，仅给入口，点击弹窗查看 */
.solution-link {
  display: inline-flex;
  align-items: center;
  align-self: flex-start;
  gap: 6px;
  max-width: 100%;
  padding: 8px 12px;
  border: 1px solid color-mix(in srgb, var(--sop-moss) 26%, transparent);
  border-radius: var(--app-radius-md);
  background: var(--sop-moss-tint);
  color: var(--sop-moss);
  font-size: var(--app-text-xs);
  line-height: 1.4;
  cursor: pointer;
  transition:
    border-color var(--app-motion-fast),
    background-color var(--app-motion-fast);

  &:hover {
    border-color: color-mix(in srgb, var(--sop-moss) 48%, transparent);
    background: color-mix(in srgb, var(--sop-moss) 12%, var(--sop-card));
  }
}

/* 方案弹窗正文：沿用对话流 Markdown 排版，长文在弹窗 body 内滚动 */
.solution-dialog-content {
  padding: 2px 0;
  line-height: 1.8;
  word-break: break-word;
}

/* ---------- 聊天流内产物卡片 ---------- */
.artifact-cards {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
}

.artifact-card {
  display: flex;
  align-items: center;
  gap: var(--app-space-3);
  max-width: 520px;
  padding: var(--app-space-3) var(--app-space-4);
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-card);
  box-shadow: var(--sop-shadow-panel);
  transition:
    border-color var(--app-motion-fast),
    box-shadow var(--app-motion-fast);

  &:hover {
    border-color: var(--sop-line-2);
    box-shadow: var(--sop-shadow-pop);
  }

  .ac-main {
    flex: 1;
    min-width: 0;
  }

  .ac-title {
    overflow: hidden;
    color: var(--sop-ink);
    font-size: var(--app-text-sm);
    font-weight: 600;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .ac-meta {
    display: flex;
    align-items: center;
    gap: 6px;
    margin-top: 4px;
    color: var(--sop-muted);
    font-family: var(--sop-mono);
    font-size: var(--app-text-2xs);
    letter-spacing: 0.02em;
  }
}

/* ---------- 开场确认坞 ---------- */
.confirm-dock {
  flex: 0 0 auto;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--app-space-3);
  margin: var(--app-space-2) var(--app-space-5) 0;
  padding: var(--app-space-3) var(--app-space-4);
  border: 1px solid color-mix(in srgb, var(--sop-amber) 30%, transparent);
  border-radius: var(--app-radius-xl);
  background: color-mix(in srgb, var(--sop-amber) 5%, var(--sop-card));
}

.confirm-dock__main {
  flex: 1 1 320px;
  min-width: 0;
}

.confirm-dock__title,
.next-step-dock__title,
.await-user-dock__title {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--sop-ink);
  font-size: var(--app-text-sm);
  font-weight: 600;
  letter-spacing: 0.01em;
}

.confirm-dock__title :deep(.t-icon) {
  color: var(--sop-amber);
}

.next-step-dock__title :deep(.t-icon) {
  color: var(--sop-moss);
}

.await-user-dock__title :deep(.t-icon) {
  color: var(--sop-blue);
}

.confirm-dock__desc,
.next-step-dock__desc,
.await-user-dock__desc {
  margin: 4px 0 0;
  color: var(--sop-ink-2);
  font-size: var(--app-text-xs);
  line-height: 1.7;
}

/* 收敛主题：一行内可换行，避免长主题把按钮挤出可视区 */
.confirm-dock__topic {
  margin: 6px 0 0;
  color: var(--sop-ink);
  font-size: var(--app-text-xs);
  line-height: 1.7;
  word-break: break-word;
}

.confirm-dock__topic-label {
  display: inline-block;
  margin-right: 6px;
  padding: 0 6px;
  border: 1px solid color-mix(in srgb, var(--sop-amber) 28%, transparent);
  border-radius: var(--app-radius-xs);
  background: var(--sop-card);
  color: var(--sop-amber);
  font-size: var(--app-text-2xs);
}

.confirm-dock__actions {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

/* ---------- 共识后的下一步决策坞 ---------- */
.next-step-dock {
  flex: 0 0 auto;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--app-space-3);
  margin: var(--app-space-2) var(--app-space-5) 0;
  padding: var(--app-space-3) var(--app-space-4);
  border: 1px solid color-mix(in srgb, var(--sop-moss) 30%, transparent);
  border-radius: var(--app-radius-xl);
  background: color-mix(in srgb, var(--sop-moss) 5%, var(--sop-card));
}

.next-step-dock__main {
  flex: 1 1 320px;
  min-width: 0;
}

/* 追加议题表单：标题与目标上下排布，避免挤压右侧按钮 */
.next-step-dock__form {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-1);
  margin-top: var(--app-space-2);
}

.next-step-dock__actions {
  flex: 0 0 auto;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--app-space-2);
}

.adjust-chip {
  display: flex;
  margin-bottom: var(--app-space-2);
}

/* ---------- 智能体等待用户回应 ---------- */
.await-user-dock {
  flex: 0 0 auto;
  margin: var(--app-space-2) var(--app-space-5) 0;
  padding: var(--app-space-3) var(--app-space-4);
  border: 1px solid color-mix(in srgb, var(--sop-blue) 28%, transparent);
  border-radius: var(--app-radius-xl);
  background: color-mix(in srgb, var(--sop-blue) 5%, var(--sop-card));
}

/* ---------- 输入区 ---------- */
.input-bar {
  flex: 0 0 auto;
  padding: var(--app-space-3) var(--app-space-5) var(--app-space-4);
  border-top: 1px solid var(--sop-line);
  background: var(--sop-paper);
}

.input-inner {
  max-width: 820px;
  margin: 0 auto;
}

.mention-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: var(--app-space-2);
}

/* ---------- 会议文件 ---------- */
.meeting-files {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: var(--app-space-2);
}

.meeting-file-tag {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  max-width: 100%;
}

.meeting-file-icon {
  flex: 0 0 auto;
  color: var(--sop-muted);
}

.meeting-file-name {
  max-width: 220px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.meeting-file-status {
  flex: 0 0 auto;
  color: var(--sop-muted);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
}

.meeting-file-remove {
  flex: 0 0 auto;
  margin-left: 2px;
  color: var(--sop-muted);
  cursor: pointer;
  transition: color var(--app-motion-fast);
}

.meeting-file-remove:hover {
  color: var(--sop-red);
}

/* ---------- 输入编辑器 ---------- */
.editor :deep(.t-textarea__inner) {
  min-height: 60px;
  padding: 10px 12px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-card);
  color: var(--sop-ink);
  font-size: var(--app-text-sm);
  line-height: 1.7;
  box-shadow: none;
  resize: none;
  transition:
    border-color var(--app-motion-fast),
    box-shadow var(--app-motion-fast);
}

.editor :deep(.t-textarea__inner::placeholder) {
  color: var(--sop-muted);
}

.editor :deep(.t-textarea__inner:hover) {
  border-color: var(--sop-line-2);
}

.editor :deep(.t-textarea__inner:focus),
.editor :deep(.t-textarea__inner.t-is-focused) {
  border-color: color-mix(in srgb, var(--sop-moss) 50%, transparent);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--sop-moss) 7%, transparent);
}

.attachment-input {
  display: none;
}

/* 上传按钮与 @ 按钮保持一致的圆形图标样式 */
.attachment-trigger {
  flex-shrink: 0;
}

.input-actions {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  margin-top: var(--app-space-2);
}

.input-actions :deep(.t-button.t-button--shape-circle) {
  width: 30px;
  height: 30px;
  padding: 0;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-pill);
  background: var(--sop-card);
  color: var(--sop-ink-2);
}

.input-actions :deep(.t-button.t-button--shape-circle:hover) {
  border-color: var(--sop-line-2);
  background: var(--sop-card);
  color: var(--sop-ink);
}

.input-actions :deep(.t-button.t-button--theme-primary) {
  height: 32px;
  padding: 0 var(--app-space-4);
  border-color: var(--sop-moss);
  border-radius: var(--app-radius-md);
  background: var(--sop-moss);
  color: var(--sop-paper);
  font-size: var(--app-text-sm);
  font-weight: 500;
  letter-spacing: 0.02em;
}

.input-actions :deep(.t-button.t-button--theme-primary:hover) {
  border-color: color-mix(in srgb, var(--sop-moss) 88%, var(--sop-ink));
  background: color-mix(in srgb, var(--sop-moss) 88%, var(--sop-ink));
  color: var(--sop-paper);
}
</style>
