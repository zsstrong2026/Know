<template>
  <t-dialog
    v-if="visible"
    :visible="true"
    width="1280px"
    placement="center"
    :confirm-btn="null"
    :cancel-btn="null"
    class="sop-create-dialog"
    @close="close"
  >
    <!-- 头部：左侧标题（各字段的填写说明直接贴在字段标签右侧，不再集中放在头部） -->
    <template #header>
      <div class="sop-create-head">
        <h2 class="sop-create-title">{{ $t('sop.create.title') }}</h2>
      </div>
    </template>

    <div class="sop-create">
      <!-- 左：表单（字段区可滚动，操作按钮固定在底部） -->
      <section class="sop-create-form">
        <div class="sop-create-fields">
          <label class="sop-field sop-field--title">
            <span class="sop-field-label">
              <b>{{ $t('sop.create.itemTitle') }}</b>
              <i class="sop-req">*</i>
              <small class="sop-field-hint">{{ $t('sop.create.titlePlaceholder') }}</small>
            </span>
            <!-- 说明已上移到标签右侧，输入框内不再重复同一句占位文案 -->
            <t-input v-model="form.title" :maxlength="200" />
          </label>

          <div class="sop-field-row">
            <label class="sop-field">
              <span class="sop-field-label">
                <b>{{ $t('sop.items.colSource') }}</b>
                <i class="sop-req">*</i>
              </span>
              <t-select v-model="form.source" :options="sourceOptions" />
            </label>
            <label class="sop-field">
              <span class="sop-field-label">
                <b>{{ $t('sop.drawer.proposer') }}</b>
              </span>
              <t-input v-model="form.proposer" :maxlength="200" />
            </label>
          </div>

          <div class="sop-field-row">
            <label class="sop-field">
              <span class="sop-field-label">
                <b>{{ $t('sop.items.colPriority') }}</b>
              </span>
              <t-radio-group class="sop-choice sop-pips" v-model="form.priority" variant="outline">
                <t-radio-button value="P0">P0</t-radio-button>
                <t-radio-button value="P1">P1</t-radio-button>
                <t-radio-button value="P2">P2</t-radio-button>
                <t-radio-button value="P3">P3</t-radio-button>
              </t-radio-group>
            </label>
            <label class="sop-field">
              <span class="sop-field-label">
                <b>{{ $t('sop.drawer.kind') }}</b>
              </span>
              <t-select v-model="form.kind" :options="kindOptions" />
            </label>
          </div>

          <!-- 初步想法：模板随上方「类型」切换，每个提示条件后留空行便于直接填写 -->
          <label class="sop-field sop-field--idea">
            <span class="sop-field-label">
              <b>{{ $t('sop.create.idea') }}</b>
              <small class="sop-field-hint">{{ $t('sop.create.ideaPlaceholder') }}</small>
            </span>
            <span class="sop-idea">
              <textarea
                v-model="form.description"
                class="sop-textarea"
                rows="10"
                maxlength="2000"
                :placeholder="$t('sop.create.ideaPlaceholder')"
              />
              <span class="sop-idea-foot">
                <small class="sop-counter">{{ form.description.length }}/2000</small>
              </span>
            </span>
          </label>

          <div class="sop-field-row">
            <div class="sop-field">
              <span class="sop-field-label">
                <b>{{ $t('sop.create.template') }}</b>
                <t-button
                  size="small"
                  variant="text"
                  class="sop-tpl-ai-btn"
                  :disabled="!form.title.trim() || streaming || matchLoading"
                  @click="runTemplateMatch"
                >
                  ✦ {{ $t('sop.create.tplMatch.aiMatchEntry') }}
                </t-button>
                <small class="sop-field-hint">{{ templateModeHint }}</small>
              </span>
              <t-select
                v-model="form.templateBinding"
                :options="templateOptions"
                :disabled="submitting"
                @change="onTemplateChange"
              />
            </div>

            <label v-if="bigParentOptions.length" class="sop-field">
              <span class="sop-field-label">
                <b>{{ $t('sop.split.parentPicker') }}</b>
              </span>
              <t-select
                v-model="form.parent_id"
                :options="bigParentOptions"
                clearable
                :placeholder="$t('sop.split.parentNone')"
              />
              <small class="sop-hint">{{ $t('sop.split.parentHint') }}</small>
            </label>
          </div>

          <!-- 独立事项：与项目其他事项无任务关系时开启，运行时不带兄弟事项内容（默认关=共享） -->
          <div class="sop-field">
            <span class="sop-field-label">
              <b>{{ $t('sop.isolated.label') }}</b>
              <small class="sop-field-hint">{{ $t('sop.isolated.hint') }}</small>
            </span>
            <div class="sop-isolated-row">
              <t-switch v-model="form.context_isolated" size="small" />
              <small class="sop-hint">{{ $t('sop.isolated.kbRisk') }}</small>
            </div>
          </div>

          <div class="sop-field">
            <span class="sop-field-label">
              <b>{{ $t('sop.create.attachments') }}</b>
            </span>
            <!-- 原生 input 只做选择入口并隐藏：默认的「未选择任何文件」文案会和下方已选标签互相矛盾 -->
            <input ref="fileInputEl" type="file" multiple class="sop-file-native" @change="onFilesPicked" />
            <!-- 选择入口与「创建后自动上传」提示同一行：提示紧跟在按钮右侧 -->
            <div class="sop-upload-bar">
              <t-button size="small" variant="outline" @click="pickFiles">
                {{ $t('sop.create.attachPick') }}
              </t-button>
              <small v-if="attachments.length" class="sop-hint">
                {{ $t('sop.create.attachmentsPending', { n: attachments.length }) }}
              </small>
            </div>
            <!-- 已选附件标签：文件名过长省略，右侧 ✕ 直接移除 -->
            <div v-if="attachments.length" class="sop-file-row">
              <span v-for="(file, index) in attachments" :key="file.id" class="sop-file-chip">
                <t-icon name="file" size="14px" />
                <span class="sop-file-name" :title="file.name">{{ file.name }}</span>
                <span class="sop-file-size">{{ formatBytes(file.size) }}</span>
                <button
                  type="button"
                  class="sop-file-remove"
                  :aria-label="$t('sop.create.attachRemove')"
                  :title="$t('sop.create.attachRemove')"
                  @click="removeFile(index)"
                >
                  <t-icon name="close" size="12px" />
                </button>
              </span>
            </div>
          </div>
        </div>
      </section>

      <!-- 右：AI 拆解面板（与左栏等高，输入框固定在面板底部） -->
      <aside class="sop-create-ai">
        <div class="sop-ai-head">
          <t-select v-model="agentId" :options="agentOptions" size="small" filterable
            :loading="agentsLoading" :placeholder="$t('sop.create.agentPlaceholder')" />
          <t-button
            size="small"
            variant="text"
            :disabled="agentsLoading || selectedAgentId === projectDefaultAgentId()"
            @click="saveAgentAsDefault"
          >
            {{ $t('sop.create.setDefaultAgent') }}
          </t-button>
        </div>

        <div ref="scrollEl" class="sop-ai-messages">
          <div v-if="!messages.length" class="sop-ai-empty">
            <p>{{ $t('sop.create.aiEmpty') }}</p>
            <t-button size="small" theme="primary" :loading="streaming" @click="startBreakdown">
              {{ $t('sop.create.startBreakdown') }}
            </t-button>
          </div>
          <div v-for="(msg, index) in messages" :key="index" class="sop-ai-msg" :class="`is-${msg.role}`">
            <PmMarkdown v-if="msg.role === 'assistant'" :content="msg.text" />
            <p v-else>{{ msg.text }}</p>
          </div>
          <!-- 澄清阶段：逐条追问 + 推测答案，用户整段答复或点「采纳推测」 -->
          <div v-if="pendingQuestions.length" class="sop-ai-card">
            <h5>{{ $t('sop.create.clarifyTitle') }}</h5>
            <ol class="sop-ai-questions">
              <li v-for="(q, index) in pendingQuestions" :key="index">
                <b>{{ q.question }}</b>
                <p v-if="q.guess" class="sop-ai-guess">{{ $t('sop.create.guessLabel') }}：{{ q.guess }}</p>
              </li>
            </ol>
            <p class="sop-ai-acceptance">{{ $t('sop.create.answerHint') }}</p>
          </div>
          <div v-if="card && card.phase === 'breakdown'" class="sop-ai-card">
            <h5>{{ $t('sop.create.cardGoal') }}：{{ card.goal }}</h5>
            <!-- AI 先表态「拆/不拆」，用户可在这里推翻它 -->
            <p v-if="card.split_reason" class="sop-ai-split-advice">{{ card.split_reason }}</p>
            <div class="sop-ai-split-toggle">
              <t-switch v-model="splitEnabled" size="small" :disabled="!card.sub_items.length" />
              <span>
                {{
                  splitEnabled
                    ? $t('sop.create.splitOn', { n: pickedSubs.size, total: card.sub_items.length })
                    : $t('sop.create.splitOff')
                }}
              </span>
            </div>
            <ul v-if="splitEnabled" class="sop-subs">
              <li v-for="(sub, index) in card.sub_items" :key="index" class="sop-sub-row">
                <input
                  type="checkbox"
                  :checked="pickedSubs.has(index)"
                  @change="toggleSub(index, ($event.target as HTMLInputElement).checked)"
                />
                <div>
                  <b>{{ sub.title }}</b>
                  <span v-if="sub.executor" class="sop-tag sop-tag--gray">{{ executorLabel(sub.executor) }}</span>
                  <p v-if="sub.description">{{ sub.description }}</p>
                </div>
              </li>
            </ul>
            <p class="sop-ai-acceptance">{{ $t('sop.create.cardAcceptance') }}：{{ card.acceptance }}</p>
            <SopTemplateMatchPanel
              :match="matchResult"
              :error="matchError"
              :loading="matchLoading"
              :current-binding="form.templateBinding"
              :touched="templateTouched"
              @adopt="adoptTemplate"
              @retry="runTemplateMatch"
              @create-template="openTemplateCreate"
              @suggestion="onMatchSuggestion"
            />
            <div class="sop-ai-card-actions">
              <!-- 卡片只负责写入描述：不直接建事项，创建统一由底部「确认事项」负责 -->
              <t-button size="small" variant="outline" @click="writeToDescription">
                {{ $t('sop.create.writeToDesc') }}
              </t-button>
              <t-button
                size="small"
                variant="outline"
                :disabled="!splitEnabled || !pickedSubs.size"
                @click="writePickedToDescription"
              >
                {{ $t('sop.split.writePicked', { n: pickedSubs.size }) }}
              </t-button>
            </div>
          </div>
          <!-- 未梳理时点「✦ AI 匹配」：独立展示推荐模板卡片 -->
          <SopTemplateMatchPanel
            v-if="(!card || card.phase === 'clarify') && (matchResult || matchError || matchLoading)"
            :match="matchResult"
            :error="matchError"
            :loading="matchLoading"
            :current-binding="form.templateBinding"
            :touched="templateTouched"
            @adopt="adoptTemplate"
            @retry="runTemplateMatch"
            @create-template="openTemplateCreate"
            @suggestion="onMatchSuggestion"
          />
        </div>

        <div class="sop-ai-footer">
          <div class="sop-ai-footer-hints">
            <t-button size="small" variant="text" :disabled="streaming" @click="skipToBreakdown">
              {{ $t('sop.create.skipToBreakdown') }}
            </t-button>
            <!-- 澄清阶段：一键把模型推测的答案填进输入框，用户再改一下就能发 -->
            <t-button
              v-if="pendingQuestions.length"
              size="small"
              variant="text"
              :disabled="streaming"
              @click="adoptGuesses"
            >
              {{ $t('sop.create.adoptGuesses') }}
            </t-button>
          </div>
          <div class="sop-ai-input">
            <t-input
              v-model="followUp"
              :disabled="streaming"
              :placeholder="pendingQuestions.length ? $t('sop.create.answerPlaceholder') : $t('sop.create.followUpPlaceholder')"
              @enter="sendFollowUp"
            />
            <t-button size="small" theme="primary" :disabled="!followUp.trim() || streaming" @click="sendFollowUp">
              {{ $t('sop.create.send') }}
            </t-button>
          </div>
        </div>
      </aside>

      <!-- 底部操作：横跨两栏，固定在弹窗右下角 -->
      <div class="sop-create-actions">
        <t-button variant="outline" @click="close">{{ $t('common.cancel') }}</t-button>
        <!-- 先开会再建项：带上已填标题/想法去会议室，讨论结果可一键整理为事项 -->
        <t-button variant="outline" @click="startMeeting">{{ $t('sop.create.startMeeting') }}</t-button>
        <t-button variant="outline" :loading="submitting" @click="submit('backlog')">
          {{ $t('sop.create.saveDraft') }}
        </t-button>
        <t-button theme="primary" :loading="submitting" @click="submit('todo')">
          {{ confirmLabel }}
        </t-button>
      </div>
    </div>
  </t-dialog>

  <SopTemplateCreateDialog
    v-if="visible"
    v-model:visible="tplCreateVisible"
    :creating="tplCreating"
    :prefill-description="tplPrefill.desc"
    :prefill-ai-prompt="tplPrefill.prompt"
    @submit="submitNewTemplate"
  />
</template>

<script setup lang="ts">
import { useRouter } from 'vue-router';
import { computed, nextTick, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { MessagePlugin } from 'tdesign-vue-next';
import { storeToRefs } from 'pinia';
import {
  addAttachment,
  addClarification,
  answerClarification,
  breakdownItems,
  createItem,
  createTemplate,
  listTemplates,
  matchTemplate,
  splitItem,
  updateProject,
  type ItemStatus,
  type SopBreakdownCard,
  type SopBreakdownQuestion,
  type SopChildItemSpec,
  type SopItem,
  type SopTemplateMatch,
  type TemplateMode,
} from '@/api/sop';
import {
  formatBytes,
  KIND_LABELS,
  SOURCE_LABELS,
  upsertBreakdownBlock,
} from '@/api/sop/helpers';
import { listAgents, type CustomAgent } from '@/api/agent';
import { useSopStore } from '@/stores/sop';
import PmMarkdown from '@/views/pm/components/PmMarkdown.vue';
import SopTemplateCreateDialog from './components/SopTemplateCreateDialog.vue';
import SopTemplateMatchPanel from './components/SopTemplateMatchPanel.vue';

const props = defineProps<{ visible: boolean; projectId: string }>();
const emit = defineEmits<{ 'update:visible': [boolean]; created: [SopItem] }>();

const { t } = useI18n();
const store = useSopStore();
const { templates } = storeToRefs(store);

interface ChatMessage {
  role: 'user' | 'assistant';
  text: string;
}

/** 模板下拉的两个非模板占位值：跟随项目默认 / 不挂模板（手动事项），其余值即模板 id。 */
const TEMPLATE_DEFAULT = '__default__';
const TEMPLATE_NONE = '__none__';

const form = reactive({
  title: '',
  // 初步想法默认带一份可编辑的结构化模板，用户在此基础上补充即可
  description: t('sop.create.ideaTemplates.requirement'),
  source: 'internal',
  proposer: '',
  priority: 'P2',
  kind: 'requirement',
  /** 下拉绑定值：TEMPLATE_DEFAULT / TEMPLATE_NONE / 模板 id */
  templateBinding: '',
  parent_id: '',
  /** 独立事项：默认关（共享项目上下文，行为同现状）。 */
  context_isolated: false,
});

/** 各类型自带模板（KIND_LABELS 的每一项都有），用于识别「描述仍是模板原样」的未编辑状态。 */
const IDEA_TEMPLATE_KINDS = Object.keys(KIND_LABELS);

/** 当前类型对应的初步想法模板。 */
const ideaTemplate = computed(() => t(`sop.create.ideaTemplates.${form.kind}`));

/**
 * 切换类型时套用新模板：仅当描述为空、或仍是某个类型的模板原样时才替换，
 * 用户已经写进去的内容不覆盖，避免切换类型丢草稿。
 */
function applyIdeaTemplate() {
  const untouched =
    !form.description.trim() ||
    IDEA_TEMPLATE_KINDS.some(
      (kind) => form.description === t(`sop.create.ideaTemplates.${kind}`),
    );
  if (untouched) form.description = ideaTemplate.value;
}

watch(() => form.kind, applyIdeaTemplate);

/** 待上传附件：id 为 objectURL，既是列表 key 也是 pendingFiles 的索引。 */
interface PendingAttachment {
  id: string;
  name: string;
  size: number;
}

const attachments = ref<PendingAttachment[]>([]);
const fileInputEl = ref<HTMLInputElement | null>(null);
const pickedSubs = ref(new Set<number>());
const messages = ref<ChatMessage[]>([]);
const card = ref<SopBreakdownCard | null>(null);
/** 澄清阶段本轮的追问（card.phase=clarify 时展示，答复后清空）。 */
const pendingQuestions = ref<SopBreakdownQuestion[]>([]);
/** 梳理会话 id：每轮带回去，模型才知道此前问过什么、答过什么。 */
const clarifySessionId = ref('');
/** 已经答过的追问（问题 + 用户答复）：创建事项后作为已回答澄清留痕。 */
const clarifyLog = ref<{ question: string; answer: string }[]>([]);
/** 拆/不拆开关：AI 给建议值，用户可在此推翻；关闭时不建子项。 */
const splitEnabled = ref(false);
const followUp = ref('');
// ---- 模板方式与匹配 ----
const templateTouched = ref(false);
const autoSelectedId = ref('');
const matchResult = ref<SopTemplateMatch | null>(null);
const matchError = ref('');
const matchLoading = ref(false);
// 用此事项新建模板的叠加弹窗
const tplCreateVisible = ref(false);
const tplCreating = ref(false);
const tplPrefill = reactive({ desc: '', prompt: '' });
/** 「跟随空间默认模型」在下拉里的占位值：空串会让 TDesign 当成「未选择」显示占位符 */
const FOLLOW_DEFAULT_AGENT = 'default';
const agentId = ref(FOLLOW_DEFAULT_AGENT);
const agents = ref<CustomAgent[]>([]);
const agentsLoading = ref(false);
const streaming = ref(false);
const submitting = ref(false);
const router = useRouter();

// 未落库的「先讨论」入口：只带标题与想法去会议室，来源为空（同步时仅支持新建事项）。
function startMeeting() {
  const title = form.title.trim();
  if (!title) {
    MessagePlugin.warning(t('sop.create.titleRequired'));
    return;
  }
  const description = form.description.slice(0, 300);
  close();
  void router.push({
    name: 'meetingList',
    query: { title, description, source_kind: 'sop_item' },
  });
}
const scrollEl = ref<HTMLElement | null>(null);

const sourceOptions = computed(() =>
  Object.entries(SOURCE_LABELS).map(([value, label]) => ({ value, label })),
);
const kindOptions = computed(() =>
  Object.entries(KIND_LABELS).map(([value, label]) => ({ value, label })),
);

/** 项目当前配置的默认模板（仅已发布可用，草稿/已归档不生效）。 */
const projectDefaultTemplate = computed(() => {
  const pid = store.projects.find((p) => p.id === props.projectId)?.default_template_id || '';
  if (!pid) return null;
  return templates.value.find((tpl) => tpl.id === pid && tpl.status === 'published') || null;
});

/** 下拉选项：跟随项目默认 + 不挂模板（手动事项）+ 分组「指定模板」。 */
const templateOptions = computed(() => {
  const published = templates.value
    .filter((tpl) => tpl.status === 'published')
    .map((tpl) => ({ value: tpl.id, label: tpl.name }));
  const defaultTpl = projectDefaultTemplate.value;
  const options: any[] = [
    {
      value: TEMPLATE_DEFAULT,
      label: defaultTpl
        ? t('sop.create.tpl.modeDefault', { name: defaultTpl.name })
        : t('sop.create.tpl.modeDefaultUnset'),
      disabled: !defaultTpl,
    },
    { value: TEMPLATE_NONE, label: t('sop.create.tpl.modeNone') },
  ];
  if (published.length) {
    options.push({ group: t('sop.create.tpl.modeCustomGroup'), children: published });
  }
  return options;
});

/** 未手动选择时的基线：项目有默认模板 → 跟随默认；否则 → 不挂模板。 */
function baselineBinding(): string {
  return projectDefaultTemplate.value ? TEMPLATE_DEFAULT : TEMPLATE_NONE;
}

function hasPublishedTemplate(id: string): boolean {
  return templates.value.some((tpl) => tpl.id === id && tpl.status === 'published');
}

/** 下拉框下方的模板方式提示（跟随默认 / AI 预选 / 保留手动 / 手动事项）。 */
const templateModeHint = computed(() => {
  const binding = form.templateBinding;
  if (binding === TEMPLATE_NONE) return t('sop.create.tpl.hintManualNone');
  const m = matchResult.value;
  if (m && m.status === 'matched' && m.primary) {
    if (templateTouched.value) {
      if (binding === TEMPLATE_DEFAULT) return t('sop.create.tplMatch.hintKeptDefault');
      return t('sop.create.tplMatch.keptManual');
    }
    if (autoSelectedId.value && binding === autoSelectedId.value) {
      return t('sop.create.tplMatch.autoSelected', { name: m.primary.name });
    }
  }
  if (binding === TEMPLATE_DEFAULT) {
    return projectDefaultTemplate.value
      ? t('sop.create.tpl.hintDefault', { name: projectDefaultTemplate.value.name })
      : t('sop.create.tpl.hintDefaultUnset');
  }
  return t('sop.create.tplMatch.manualTag');
});

/** 创建/拆分提交时的模板方式与模板 id。 */
function templatePayload(): { template_mode: TemplateMode; template_id?: string } {
  if (form.templateBinding === TEMPLATE_NONE) return { template_mode: 'none' };
  if (form.templateBinding === TEMPLATE_DEFAULT) return { template_mode: 'default' };
  return { template_mode: 'custom', template_id: form.templateBinding };
}

/** 确认按钮文案：不挂模板时为「创建为手动事项」。 */
const confirmLabel = computed(() => {
  if (form.templateBinding === TEMPLATE_NONE) return t('sop.create.tpl.confirmManual');
  if (willSplit.value && pickedSubs.value.size) {
    return t('sop.create.confirmWithSplit', { n: pickedSubs.value.size });
  }
  return t('sop.create.confirm');
});

/** 用户手动改下拉（任一选项）：置 touched，后续 AI 匹配不覆盖。 */
function onTemplateChange() {
  templateTouched.value = true;
  autoSelectedId.value = '';
}

/**
 * 把匹配结论写入下拉：未手动操作（跟随默认也算未手动）且主选有效时自动切到指定模板；
 * 结论变为缺模板/超边界时，仅回退此前由 AI 自动预选的值到基线。
 */
function applyMatchSelection(match: SopTemplateMatch | null) {
  if (
    match &&
    match.status === 'matched' &&
    match.primary &&
    hasPublishedTemplate(match.primary.template_id)
  ) {
    if (!templateTouched.value) {
      form.templateBinding = match.primary.template_id;
      autoSelectedId.value = form.templateBinding;
    }
    return;
  }
  if (!templateTouched.value && autoSelectedId.value && form.templateBinding === autoSelectedId.value) {
    form.templateBinding = baselineBinding();
    autoSelectedId.value = '';
  }
}

function adoptTemplate(templateId: string) {
  if (!hasPublishedTemplate(templateId)) {
    MessagePlugin.warning(t('sop.create.tplMatch.unavailable'));
    return;
  }
  form.templateBinding = templateId;
  templateTouched.value = true;
  autoSelectedId.value = '';
}

/** 独立匹配（✦ AI 匹配 / 重新匹配）：未梳理用 draft，已拆解用 breakdown 上下文。 */
async function runTemplateMatch() {
  const title = form.title.trim();
  if (!title) {
    MessagePlugin.warning(t('sop.create.titleRequired'));
    return;
  }
  if (matchLoading.value) return;
  matchLoading.value = true;
  matchError.value = '';
  const breakdownReady = Boolean(card.value && card.value.phase === 'breakdown');
  try {
    const result = await matchTemplate({
      project_id: props.projectId,
      title,
      description: form.description,
      kind: form.kind,
      attachments: attachments.value.map((a) => a.name),
      basis: breakdownReady ? 'breakdown' : 'draft',
      goal: breakdownReady ? card.value!.goal : undefined,
      acceptance: breakdownReady ? card.value!.acceptance : undefined,
      sub_items: breakdownReady ? card.value!.sub_items : undefined,
      agent_id: selectedAgentId.value || undefined,
    });
    matchResult.value = result;
    applyMatchSelection(result);
  } catch (error: any) {
    matchError.value = error?.message || t('sop.create.tplMatch.failed');
  } finally {
    matchLoading.value = false;
  }
}

/** 超出边界建议：仅「创建为手动事项」直接切换下拉；其余仅提示已记录。 */
function onMatchSuggestion(code: string) {
  if (code === 'create_without_template') {
    form.templateBinding = TEMPLATE_NONE;
    templateTouched.value = true;
    autoSelectedId.value = '';
    return;
  }
  const key = `sop.create.tplMatch.suggestions.${code}`;
  const label = t(key);
  MessagePlugin.info(label === key ? code : label);
}

/** 按当前事项内容与梳理结果组装「用此事项新建模板」的预填描述与 AI 编排提示词。 */
function openTemplateCreate() {
  const title = form.title.trim() || t('sop.create.untitled');
  const goal = card.value?.goal || '';
  const desc = goal
    ? `${title}\n${t('sop.create.cardGoal')}：${goal}`
    : `${title}\n${form.description.slice(0, 200)}`;
  const shape = matchResult.value?.suggested_shape || 'multi_step';
  const shapeKeyMap: Record<string, string> = {
    single_step: 'shapeSingleStep',
    review_loop: 'shapeReviewLoop',
    multi_step: 'shapeMultiStep',
    iterative_loop: 'shapeIterativeLoop',
  };
  const shapeReqKeyMap: Record<string, string> = {
    single_step: 'shapeReqSingleStep',
    review_loop: 'shapeReqReviewLoop',
    multi_step: 'shapeReqMultiStep',
    iterative_loop: 'shapeReqIterativeLoop',
  };
  const subs = card.value?.sub_items || [];
  const steps = subs.length
    ? subs
        .slice(0, 8)
        .map((sub, index) => `${index + 1}. ${sub.title}${sub.description ? `：${sub.description}` : ''}`)
        .join('\n')
    : t('sop.create.tpl.prefillNoSteps');
  const atts = attachments.value.map((a) => a.name);
  const prompt = t('sop.create.tpl.prefillTemplate', {
    title,
    kind: form.kind,
    goal: goal || t('sop.create.tpl.prefillGoalFallback'),
    inputs: atts.length
      ? t('sop.create.tpl.prefillInputsWithAttachments', { attachments: atts.join('、') })
      : t('sop.create.tpl.prefillInputs'),
    deliverable: t('sop.create.tpl.prefillDeliverable'),
    acceptance: card.value?.acceptance || t('sop.create.tpl.prefillAcceptanceFallback'),
    steps,
    shape: t(`sop.create.tpl.${shapeKeyMap[shape] || shapeKeyMap.multi_step}`),
    shapeReq: t(`sop.create.tpl.${shapeReqKeyMap[shape] || shapeReqKeyMap.multi_step}`),
  });
  tplPrefill.desc = desc.slice(0, 500);
  tplPrefill.prompt = prompt.slice(0, 2000);
  tplCreateVisible.value = true;
}

/** 从事项弹窗新建模板：落成草稿并刷新列表；有提示词时新开设计器自动编排，保留事项弹窗草稿。 */
async function submitNewTemplate(payload: { name: string; description: string; aiPrompt: string }) {
  tplCreating.value = true;
  try {
    const tpl = await createTemplate({
      project_id: props.projectId,
      name: payload.name,
      description: payload.description,
      definition: { nodes: [], edges: [], input_schema: [], on_success_item_status: '' },
    });
    tplCreateVisible.value = false;
    if (store.currentProjectId === props.projectId) {
      await store.loadTemplates();
    } else {
      store.templates = await listTemplates(props.projectId);
    }
    MessagePlugin.success(t('sop.create.tplMatch.tplCreatedDraft'));
    if (payload.aiPrompt.trim()) {
      const route = router.resolve({
        name: 'sopDesigner',
        params: { id: tpl.id },
        query: { ai: payload.aiPrompt },
      });
      window.open(route.href, '_blank', 'noopener');
    }
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.create.tpl.createFailed'));
  } finally {
    tplCreating.value = false;
  }
}

/**
 * 智能体下拉：首项「跟随空间默认模型」（空值），其余按「内置 / 我的」分组。
 * 与拆解请求的 agent_id 一一对应——选首项即不传 agent_id。
 */
const agentOptions = computed(() => {
  const toOption = (agent: CustomAgent) => ({ label: agent.name, value: agent.id });
  const groups = [
    {
      group: t('sop.create.agentGroupBuiltin'),
      children: agents.value.filter((agent) => agent.is_builtin).map(toOption),
    },
    {
      group: t('sop.create.agentGroupMine'),
      children: agents.value.filter((agent) => !agent.is_builtin).map(toOption),
    },
  ].filter((item) => item.children.length > 0);
  return [{ label: t('sop.create.agentFollowDefault'), value: FOLLOW_DEFAULT_AGENT }, ...groups];
});

/** 归属大项下拉：只列大项（两级上限由后端兜底）。 */
const bigParentOptions = computed(() =>
  store.items
    .filter((it) => it.is_big)
    .map((it) => ({ value: it.id, label: `${it.no} ${it.title}`.trim() })),
);

function toggleSub(index: number, checked: boolean) {
  const next = new Set(pickedSubs.value);
  if (checked) next.add(index);
  else next.delete(index);
  pickedSubs.value = next;
}

watch(
  () => props.visible,
  (open) => {
    if (!open) return;
    form.title = '';
    form.description = t('sop.create.ideaTemplates.requirement');
    form.source = 'internal';
    form.proposer = '';
    form.priority = 'P2';
    form.kind = 'requirement';
    form.templateBinding = baselineBinding();
    form.parent_id = '';
    templateTouched.value = false;
    autoSelectedId.value = '';
    matchResult.value = null;
    matchError.value = '';
    matchLoading.value = false;
    tplCreateVisible.value = false;
    tplPrefill.desc = '';
    tplPrefill.prompt = '';
    pickedSubs.value = new Set();
    // 关闭时释放上一轮选的附件 objectURL，避免内存泄漏
    attachments.value.forEach((entry) => URL.revokeObjectURL(entry.id));
    attachments.value = [];
    pendingFiles.clear();
    messages.value = [];
    card.value = null;
    pendingQuestions.value = [];
    clarifySessionId.value = '';
    clarifyLog.value = [];
    splitEnabled.value = false;
    followUp.value = '';
    streaming.value = false;
    submitting.value = false;
    // 每次打开都重新套用项目默认智能体：配置页刚改过也能立刻生效
    agentId.value = projectDefaultAgentId() || FOLLOW_DEFAULT_AGENT;
    void loadAgents();
    // 刷新模板列表，保证默认模板/新发布模板的选项最新
    void store.loadTemplates().catch(() => undefined);
  },
);

/** 项目配置里的默认拆解智能体（按当前模态所属项目取，避免依赖「当前项目」状态）。 */
function projectDefaultAgentId(): string {
  return store.projects.find((p) => p.id === props.projectId)?.default_agent_id || '';
}

/**
 * 加载可选智能体；项目默认智能体若已失效（被删/跨空间），
 * 静默回落到「跟随空间默认模型」，避免下拉显示一个不存在的值。
 */
async function loadAgents() {
  agentsLoading.value = true;
  try {
    const res = await listAgents();
    agents.value = res.data ?? [];
    const preferred = projectDefaultAgentId();
    if (preferred && !agents.value.some((agent) => agent.id === preferred)) {
      agentId.value = FOLLOW_DEFAULT_AGENT;
    }
  } catch {
    agents.value = [];
  } finally {
    agentsLoading.value = false;
  }
}

function close() {
  emit('update:visible', false);
}

function executorLabel(executor: string): string {
  switch (executor) {
    case 'cli':
      return t('sop.create.execCli');
    case 'script':
      return t('sop.create.execScript');
    case 'approval':
      return t('sop.create.execApproval');
    case 'platform_agent':
    default:
      return t('sop.create.execAgent');
  }
}

async function scrollToBottom() {
  await nextTick();
  if (scrollEl.value) scrollEl.value.scrollTop = scrollEl.value.scrollHeight;
}

/** 当前下拉值 → 请求里的 agent_id：占位值表示不指定（跟随空间默认模型）。 */
const selectedAgentId = computed(() =>
  agentId.value === FOLLOW_DEFAULT_AGENT ? '' : agentId.value,
);

/** 把当前选择存为项目默认：之后新建事项自动选中，不必每次重选。 */
async function saveAgentAsDefault() {
  try {
    await updateProject(props.projectId, { default_agent_id: selectedAgentId.value });
    await store.loadProjects();
    MessagePlugin.success(t('sop.create.setDefaultAgentDone'));
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.create.setDefaultAgentFailed'));
  }
}

/**
 * 跑一轮需求梳理：后端按信息充分度返回「追问」或「拆解卡」。
 *
 * 每轮都带上一次返回的 session_id：模型复用同一助手会话，
 * 才不会再问一遍已经答过的内容（这是多轮澄清不重复的关键）。
 */
async function runBreakdown(prompt: string) {
  streaming.value = true;
  messages.value.push({ role: 'user', text: prompt });
  await scrollToBottom();
  try {
    const result = await breakdownItems({
      project_id: props.projectId,
      title: form.title || t('sop.create.untitled'),
      description: form.description,
      instruction: prompt,
      // 空串不传：后端据此跟随空间默认对话模型
      agent_id: selectedAgentId.value || undefined,
      session_id: clarifySessionId.value || undefined,
    });
    clarifySessionId.value = result.session_id || clarifySessionId.value;
    card.value = result;
    if (result.phase === 'clarify') {
      pendingQuestions.value = result.questions || [];
      messages.value.push({ role: 'assistant', text: breakdownSummary(result) });
    } else {
      pendingQuestions.value = [];
      // AI 表态「拆/不拆」；建议拆时默认全选，用户可以取消勾选或直接关掉开关
      splitEnabled.value = Boolean(result.recommend_split && result.sub_items.length);
      pickedSubs.value = new Set(result.sub_items.map((_, index) => index));
      messages.value.push({ role: 'assistant', text: breakdownSummary(result) });
      // 同一次拆解响应带回模板匹配结论：套用预选/不覆盖规则
      matchResult.value = result.template_match || null;
      matchError.value = result.template_match
        ? ''
        : result.template_match_error || t('sop.create.tplMatch.failed');
      applyMatchSelection(matchResult.value);
    }
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.create.aiFailed'));
  } finally {
    streaming.value = false;
    await scrollToBottom();
  }
}

/** 助手气泡里的摘要：卡片主体在下方单独渲染，这里只说明本轮产出。 */
function breakdownSummary(result: SopBreakdownCard): string {
  if (result.phase === 'clarify') {
    return t('sop.create.clarifyResult', { n: (result.questions || []).length });
  }
  if (!result.sub_items.length) return t('sop.create.aiEmptyResult');
  return t('sop.create.aiResult', { n: result.sub_items.length });
}

function startBreakdown() {
  return runBreakdown(t('sop.create.breakdownPrompt'));
}

function skipToBreakdown() {
  return runBreakdown(t('sop.create.skipPrompt'));
}

function sendFollowUp() {
  const text = followUp.value.trim();
  if (!text || streaming.value) return;
  followUp.value = '';
  // 回答的是这一轮追问：记下问题与答案，创建事项后落成已回答澄清
  if (pendingQuestions.value.length) {
    clarifyLog.value.push({
      question: pendingQuestions.value.map((q) => q.question).join('；'),
      answer: text,
    });
  }
  return runBreakdown(text);
}

/** 「采纳推测」：把本轮问题的推测答案拼成一段答复草稿，用户改完再发。 */
function adoptGuesses() {
  const lines = pendingQuestions.value
    .map((q, index) =>
      q.guess ? `${index + 1}. ${q.question}\n${t('sop.create.guessReply')}${q.guess}` : '',
    )
    .filter(Boolean);
  if (lines.length) followUp.value = lines.join('\n');
}

/** 确认事项时是否真的拆：开关打开且至少勾了一条。 */
const willSplit = computed(
  () => Boolean(card.value && splitEnabled.value && pickedSubs.value.size),
);

/** 把拆解卡写进描述：indexes 为空表示全部条目，否则只写勾选的；创建只走底部「确认事项」。 */
function writeBreakdownToDescription(indexes?: number[]) {
  if (!card.value) return;
  const subs = indexes
    ? indexes
        .slice()
        .sort((a, b) => a - b)
        .map((index) => card.value!.sub_items[index])
        .filter(Boolean)
    : card.value.sub_items;
  const lines = [
    `${t('sop.create.cardGoal')}：${card.value.goal}`,
    ...subs.map((sub) => `- ${sub.title}${sub.description ? `：${sub.description}` : ''}`),
    `${t('sop.create.cardAcceptance')}：${card.value.acceptance}`,
  ];
  // 覆盖语义在 helpers 里：重复写入只替换标记块，用户原文不动
  form.description = upsertBreakdownBlock(form.description, lines.join('\n'));
}

function writeToDescription() {
  writeBreakdownToDescription();
}

function writePickedToDescription() {
  if (pickedSubs.value.size) writeBreakdownToDescription([...pickedSubs.value]);
}

function pickFiles() {
  fileInputEl.value?.click();
}

async function onFilesPicked(event: Event) {
  const input = event.target as HTMLInputElement;
  const files = Array.from(input.files || []);
  // 清空值，用户才能重复选同一个文件
  input.value = '';
  if (!files.length) return;
  for (const file of files) {
    try {
      // 附件必须挂在事项上：先记住文件，创建成功后再逐个上传。
      // objectURL 只生成一次：它是列表 key，也是 pendingFiles 的索引，重复生成会导致取不到文件。
      const id = URL.createObjectURL(file);
      attachments.value.push({ id, name: file.name, size: file.size });
      pendingFiles.set(id, file);
    } catch {
      MessagePlugin.error(t('sop.create.attachmentFailed', { name: file.name }));
    }
  }
}

/** 删除已选附件：同步释放 objectURL 并从待上传表里移除，避免创建时被上传。 */
function removeFile(index: number) {
  const [removed] = attachments.value.splice(index, 1);
  if (!removed) return;
  pendingFiles.delete(removed.id);
  URL.revokeObjectURL(removed.id);
}

const pendingFiles = new Map<string, File>();

async function submit(status: ItemStatus) {
  if (!form.title.trim()) {
    MessagePlugin.warning(t('sop.create.titleRequired'));
    return;
  }
  if (willSplit.value) writePickedToDescription();
  submitting.value = true;
  try {
    const item = await createItem(props.projectId, {
      title: form.title.trim(),
      description: form.description,
      source: form.source,
      proposer: form.proposer.trim(),
      priority: form.priority,
      kind: form.kind,
      ...templatePayload(),
      parent_id: form.parent_id || undefined,
      context_isolated: form.context_isolated,
      outcome: {},
      domain_data: {},
    });
    // 勾选了子项才拆：先建父项、再按勾选条目 split（split_source=ai）
    if (willSplit.value && card.value) {
      const specs: SopChildItemSpec[] = [...pickedSubs.value]
        .sort((a, b) => a - b)
        .map((index) => card.value!.sub_items[index])
        .filter(Boolean)
        .map((sub) => ({
          title: sub.title,
          description: sub.description,
          template_id: templatePayload().template_id,
        }));
      await splitItem(item.id, { children: specs, source: 'ai' });
    }
    // 状态：saveDraft=backlog 由后端默认；确认事项需要单独迁移到 todo
    if (status === 'todo') {
      const { setItemStatus } = await import('@/api/sop');
      await setItemStatus(item.id, 'todo');
    }
    // 附件在创建后才可上传
    for (const entry of attachments.value) {
      const file = pendingFiles.get(entry.id);
      if (!file) continue;
      await addAttachment(item.id, file).catch(() => undefined);
    }
    // 澄清阶段答过的追问 seeding 成已回答澄清，事项详情里能回看依据
    for (const entry of clarifyLog.value) {
      const created = await addClarification(item.id, entry.question, 'ai').catch(() => null);
      if (created) await answerClarification(item.id, created.id, entry.answer).catch(() => undefined);
    }
    MessagePlugin.success(
      form.templateBinding === TEMPLATE_NONE
        ? t('sop.create.tpl.confirmManualToast')
        : willSplit.value
          ? t('sop.create.createdWithSplit', { n: pickedSubs.value.size })
          : t('sop.create.created'),
    );
    // 只通知父级：关闭由父级统一改 visible，避免 enter/leave 过渡互相打断
    emit('created', item);
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.create.createFailed'));
  } finally {
    submitting.value = false;
  }
}
</script>

<style lang="less" scoped src="./sopItemCreateModal.less"></style>

<!-- 弹窗壳必须用全局样式：TDesign 通过 Teleport 渲染 .t-dialog，scoped 的 data-v 打不到它，
     写成 :deep() 也只是无效的死规则。这里用弹窗自己的 class 收口，不影响其他弹窗。 -->
<style lang="less">
.sop-create-dialog {
  .t-dialog {
    display: flex;
    flex-direction: column;
    max-width: calc(100vw - 96px);
    // 与 TDesign .t-dialog__position 的上下 48px 留白对齐，避免外层出现第二层滚动条
    max-height: calc(100vh - 96px);
    // 切掉 TDesign 默认 32px 内边距，让两栏布局铺满整个弹窗
    padding: 0;
    overflow: hidden;
    border-radius: var(--app-radius-xl);
    background: var(--sop-card);
    box-shadow: var(--sop-shadow-pop);
  }

  // 头部：标题与填写口径同排，发丝线收口
  .t-dialog__header {
    display: flex;
    align-items: flex-start;
    gap: var(--app-space-4);
    padding: var(--app-space-5) var(--app-space-6) var(--app-space-4);
    border-bottom: 1px solid var(--sop-line);
    background: var(--sop-card);
  }

  .t-dialog__header-content {
    display: block;
    flex: 1;
    min-width: 0;
  }

  // 关闭按钮：从右上角绝对定位拉回标题行，悬停只描边不提亮
  .t-dialog__close {
    position: static;
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 30px;
    height: 30px;
    margin: 0;
    border: 1px solid transparent;
    border-radius: var(--app-radius-md);
    color: var(--sop-muted);
    transition:
      color var(--app-motion-fast),
      border-color var(--app-motion-fast),
      background-color var(--app-motion-fast);

    &:hover {
      border-color: var(--sop-line);
      background: var(--sop-surface-soft);
      color: var(--sop-ink);
    }
  }

  // 内容区交给两栏网格自己管高度：弹窗是 flex 列，这里用 flex 列把剩余高度显式传给 .sop-create，
  // 避免子级 height:100% 在「仅 max-height 封顶」的弹窗里解析为 auto 而撑高网格
  .t-dialog__body {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    padding: 0;
    overflow: hidden;
    background: var(--sop-card);
  }

  // confirm-btn/cancel-btn 已置空，TDesign 仍会渲染一个空 footer（自带 16px 上内距），
  // 去掉它，底部操作行才能贴到弹窗下边缘
  .t-dialog__footer {
    display: none;
  }

  @media (max-width: 1080px) {
    .t-dialog__body {
      overflow-y: auto;
    }
  }
}
</style>
