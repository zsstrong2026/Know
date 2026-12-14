<template>
  <!--
    回音壁 Tab：把这一场回声的转写交给平台智能体（可带技能）整理成文章。
    生成是后台任务：点完可以切走，回来轮询到结果。
  -->
  <div class="mew">
    <div v-if="!canGenerate" class="mew-empty">
      <t-icon name="chat" size="22px" />
      <span>{{ t('workbench.meeting.detail.echo.needTranscript') }}</span>
    </div>

    <template v-else>
      <!-- 配置区：智能体 + 本次技能 -->
      <section class="mew-config">
        <div class="mew-config-head">
          <span class="mew-config-title">
            <t-icon name="user-circle" size="14px" />
            {{ t('workbench.meeting.detail.echo.agent') }}
          </span>
          <span class="mew-config-hint">{{ t('workbench.meeting.detail.echo.skillsHint') }}</span>
        </div>

        <t-select
          v-model="agentId"
          class="mew-select"
          :options="agentOptions"
          :placeholder="t('workbench.meeting.detail.echo.agentPlaceholder')"
          :disabled="generating"
          filterable
        />

        <div class="mew-skills-head">
          <span class="mew-config-title">
            <t-icon name="extension" size="14px" />
            {{ t('workbench.meeting.detail.echo.skills') }}
          </span>
          <span v-if="skillsLoading" class="mew-skills-note">{{ t('workbench.meeting.detail.echo.skillsLoading') }}</span>
        </div>
        <p v-if="skillsUnavailable" class="mew-skills-warn">
          <t-icon name="info-circle" size="13px" />
          <span>{{ t('workbench.meeting.detail.echo.noSandbox') }}</span>
        </p>
        <template v-else>
          <t-select
            v-model="selectedSkills"
            class="mew-select"
            :options="skillOptions"
            multiple
            clearable
            filterable
            :disabled="generating || skillOptions.length === 0"
            :placeholder="skillOptions.length ? t('workbench.meeting.detail.echo.skillsPlaceholder') : t('workbench.meeting.detail.echo.skillsNone')"
            @change="onSkillsChange"
          />
          <p class="mew-skills-note">
            {{ selectedSkills.length === 0
              ? t('workbench.meeting.detail.echo.skillsOff')
              : t('workbench.meeting.detail.echo.skillsCount', { count: selectedSkills.length }) }}
          </p>
        </template>

        <div class="mew-actions">
          <t-button
            theme="primary"
            :loading="generating"
            :disabled="!agentId || !canGenerate"
            @click="generate"
          >
            <template #icon><t-icon name="edit" /></template>
            {{ hasArticle && article?.status === 'ready'
              ? t('workbench.meeting.detail.echo.regenerate')
              : t('workbench.meeting.detail.echo.generate') }}
          </t-button>
          <t-button
            v-if="article?.status === 'ready' && article.saved_item_id"
            variant="outline"
            :disabled="generating"
            @click="openSavedDoc"
          >
            <template #icon><t-icon name="file-copy" /></template>
            {{ t('workbench.meeting.detail.echo.openDoc') }}
          </t-button>
          <!-- 把当前智能体 + 技能记为默认，之后新建的回声自动套用，不用每次重选 -->
          <t-button
            variant="text"
            :disabled="generating || !agentId || isDefault"
            :title="t('workbench.meeting.detail.echo.defaultHint')"
            @click="saveAsDefault"
          >
            <template #icon>
              <t-icon :name="isDefault ? 'check-circle' : 'bookmark-add'" />
            </template>
            {{ isDefault
              ? t('workbench.meeting.detail.echo.defaultSaved')
              : t('workbench.meeting.detail.echo.setDefault') }}
          </t-button>
        </div>
      </section>

      <!-- 生成中 -->
      <section v-if="showProgress" class="mew-state">
        <t-loading size="small" :loading="true" />
        <div class="mew-state-text">
          <b>{{ article?.status === 'queued'
            ? t('workbench.meeting.detail.echo.queued')
            : t('workbench.meeting.detail.echo.generating') }}</b>
          <span>{{ t('workbench.meeting.detail.echo.generatingHint') }}</span>
        </div>
      </section>

      <!-- 失败 -->
      <section v-else-if="article?.status === 'failed'" class="mew-error">
        <t-icon name="error-circle" size="15px" />
        <div class="mew-error-text">
          <b>{{ t('workbench.meeting.detail.echo.failed') }}</b>
          <span>{{ article.error_message || t('workbench.meeting.detail.echo.failedHint') }}</span>
        </div>
        <t-button size="small" variant="outline" :loading="generating" @click="generate">
          {{ t('workbench.meeting.detail.echo.retry') }}
        </t-button>
      </section>

      <!-- 已生成：编辑 + 预览 -->
      <section v-else-if="article?.status === 'ready'" class="mew-result">
        <div class="mew-result-head">
          <t-input
            v-model="docTitle"
            class="mew-title"
            size="small"
            :placeholder="t('workbench.meeting.detail.echo.docTitle')"
            :disabled="saving"
          />
          <div class="mew-view-toggle">
            <button
              type="button"
              class="mew-toggle"
              :class="{ 'is-on': preview }"
              @click="preview = true"
            >
              {{ t('workbench.meeting.detail.echo.preview') }}
            </button>
            <button
              type="button"
              class="mew-toggle"
              :class="{ 'is-on': !preview }"
              @click="preview = false"
            >
              {{ t('workbench.meeting.detail.echo.edit') }}
            </button>
          </div>
        </div>

        <pre v-if="preview" class="mew-preview">{{ markdown }}</pre>
        <textarea
          v-else
          v-model="markdown"
          class="mew-editor"
          spellcheck="false"
          :placeholder="t('workbench.meeting.detail.echo.editorPlaceholder')"
        />

        <div class="mew-save">
          <span v-if="article.saved_item_id" class="mew-saved">
            <t-icon name="check-circle" size="14px" />
            {{ t('workbench.meeting.detail.echo.saved', { title: article.saved_title || docTitle }) }}
          </span>
          <span v-else class="mew-saved-hint">{{ t('workbench.meeting.detail.echo.saveHint') }}</span>
          <t-button
            theme="primary"
            size="small"
            :loading="saving"
            :disabled="!markdown.trim() || saving"
            @click="saveDoc"
          >
            <template #icon><t-icon name="file-add" /></template>
            {{ article.saved_item_id
              ? t('workbench.meeting.detail.echo.saveAgain')
              : t('workbench.meeting.detail.echo.saveDoc') }}
          </t-button>
        </div>
      </section>

      <!-- 初始态：还没生成过 -->
      <section v-else class="mew-empty mew-empty--start">
        <t-icon name="chat" size="22px" />
        <span>{{ t('workbench.meeting.detail.echo.empty') }}</span>
      </section>
    </template>
  </div>
</template>

<script setup lang="ts">
/**
 * 回音壁：选择平台智能体（可增减其绑定技能）→ 后台生成文章 → 编辑 → 保存为墨匣文档。
 *
 * 只保留最新一次生成：一条回声对应一篇；历史文章由保存后的文档承载。
 */
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
import { listAgents } from '@/api/agent'
import { listSkills } from '@/api/skill'
import { generateEchoArticle, getEchoArticle, markEchoArticleSaved } from '@/api/workbench'
import { saveMarkdownAsWorkbenchDoc } from '@/workbench/insight-export'
import { sameSkillSet } from '@/workbench/meeting-echo-prefs'
import { useWorkbenchPrefs } from '@/workbench/use-workbench-prefs'
import type { MeetingEchoArticle, MeetingRecording } from '@/types/workbench'
import type { CustomAgent } from '@/api/agent'

const props = defineProps<{ record: MeetingRecording }>()
const { t } = useI18n()
const router = useRouter()
/** 回音壁的默认智能体与技能：新建回音时套用，避免每条重选 */
const { echoPrefs, setEchoPrefs } = useWorkbenchPrefs()

const article = ref<MeetingEchoArticle | null>(null)
const loading = ref(false)
const generating = ref(false)
const saving = ref(false)
const preview = ref(true)
const markdown = ref('')
const docTitle = ref('')

const agents = ref<CustomAgent[]>([])
const agentId = ref('')
const skills = ref<Array<{ label: string; value: string }>>([])
const selectedSkills = ref<string[]>([])
const skillsLoading = ref(false)
const skillsUnavailable = ref(false)
/** 用户是否手动改过技能：没改过时默认一个都不启用，需要手动勾选。 */
const skillsTouched = ref(false)
/** 从历史文章恢复 agentId 时置位，避免 watcher 把恢复出的技能选择重置掉。 */
const restoringAgent = ref(false)

let pollTimer: ReturnType<typeof setTimeout> | null = null

/** 只有已经转写出内容的回声才能生成。 */
const canGenerate = computed(
  () =>
    (props.record.status === 'ready' || props.record.status === 'partial') &&
    (props.record.segments?.length ?? 0) > 0,
)

const hasArticle = computed(() => article.value !== null)

/** 当前选择是否正好就是默认配置（智能体 + 技能集合）。 */
const isDefault = computed(
  () =>
    Boolean(agentId.value) &&
    agentId.value === echoPrefs.value.agentId &&
    sameSkillSet(echoPrefs.value.skillNames, selectedSkills.value),
)

/** 把当前智能体与技能记为默认：之后打开其他回声自动套用。 */
function saveAsDefault() {
  if (!agentId.value) return
  setEchoPrefs({ agentId: agentId.value, skillNames: [...selectedSkills.value] })
  MessagePlugin.success(t('workbench.meeting.detail.echo.setDefaultDone'))
}

const showProgress = computed(
  () => article.value?.status === 'queued' || article.value?.status === 'running',
)

// 智能体选项按「内置 / 我的」分组展示，确保内置智能体在下拉里清晰可见、可选。
const agentOptions = computed(() => {
  const toOption = (agent: CustomAgent) => ({ label: agent.name, value: agent.id })
  return [
    {
      group: t('workbench.meeting.detail.echo.agentGroupBuiltin'),
      children: agents.value.filter((agent) => agent.is_builtin).map(toOption),
    },
    {
      group: t('workbench.meeting.detail.echo.agentGroupMine'),
      children: agents.value.filter((agent) => !agent.is_builtin).map(toOption),
    },
  ].filter((item) => item.children.length > 0)
})

const skillOptions = computed(() => skills.value)

function stopPoll() {
  if (pollTimer) {
    clearTimeout(pollTimer)
    pollTimer = null
  }
}

/** 生成中每 3 秒回读一次；结束后停止。 */
function schedulePoll() {
  stopPoll()
  if (!showProgress.value) return
  pollTimer = setTimeout(async () => {
    await loadArticle()
    schedulePoll()
  }, 3000)
}

async function loadArticle() {
  loading.value = true
  try {
    const data = await getEchoArticle(props.record.id)
    article.value = data
    if (data) {
      markdown.value = data.markdown ?? ''
      if (!docTitle.value) docTitle.value = defaultTitle()
      // 已有文章：按记录恢复技能（null 表示没有记录，保持不启用），
      // 不再套用默认配置——默认只用于这条回声从没生成过的场景。
      selectedSkills.value = Array.isArray(data.skill_names) ? [...data.skill_names] : []
      skillsTouched.value = true
      if (data.agent_id && agentId.value !== data.agent_id) {
        restoringAgent.value = true
        agentId.value = data.agent_id
      }
    } else if (!docTitle.value) {
      docTitle.value = defaultTitle()
    }
    schedulePoll()
  } catch {
    // 读取失败按初始态处理：用户可以重新点生成
  } finally {
    loading.value = false
  }
}

function defaultTitle(): string {
  const base = (props.record.title || t('workbench.meeting.detail.echo.untitled')).trim()
  return `${base} · ${t('workbench.meeting.detail.echo.tabSuffix')}`
}

async function loadAgents() {
  try {
    const res = await listAgents()
    agents.value = res.data ?? []
    // 已有历史文章时优先用文章里的智能体，别被默认值覆盖。
    if (!agentId.value && !article.value?.agent_id) {
      // 优先套用「回音壁默认智能体」，失效或未设置时退回列表第一项。
      const preferred = echoPrefs.value.agentId
      const usable = preferred && agents.value.some((agent) => agent.id === preferred)
      agentId.value = usable ? preferred : agents.value[0]?.id ?? ''
    }
  } catch {
    agents.value = []
  }
}

/** 选中智能体变化：拉取其可用技能；用户没指定时套用回音壁默认技能。 */
async function loadSkillsForAgent() {
  const agent = agents.value.find((item) => item.id === agentId.value)
  const config = agent?.config
  skillsUnavailable.value = false
  skills.value = []
  if (!agent) {
    selectedSkills.value = []
    return
  }
  if (!config?.sandbox_config_id) {
    // 没有运行环境时技能装了也跑不起来，直接提示，只允许用提示词生成。
    skillsUnavailable.value = true
    selectedSkills.value = []
    return
  }
  skillsLoading.value = true
  try {
    const res = await listSkills(config.sandbox_config_id)
    if (res.skills_available === false) {
      skillsUnavailable.value = true
      return
    }
    skills.value = (res.data ?? []).map((skill) => ({ label: skill.name, value: skill.name }))
    if (!skillsTouched.value) {
      // 未手动改过：命中默认智能体时套用默认技能，并且只保留当前真正可用的那些。
      const available = new Set(skills.value.map((skill) => skill.value))
      selectedSkills.value =
        agentId.value === echoPrefs.value.agentId
          ? echoPrefs.value.skillNames.filter((name) => available.has(name))
          : []
    }
  } catch {
    skills.value = []
  } finally {
    skillsLoading.value = false
  }
}

function onSkillsChange() {
  skillsTouched.value = true
}

watch(agentId, () => {
  if (restoringAgent.value) {
    // 恢复分支：保留文章里的技能勾选，只补拉选项。
    restoringAgent.value = false
    void loadSkillsForAgent()
    return
  }
  skillsTouched.value = false
  selectedSkills.value = []
  void loadSkillsForAgent()
})

/**
 * 生成。已有未保存的 ready 内容时二次确认，避免覆盖掉刚写完还没保存的稿子。
 */
function generate() {
  if (!agentId.value || generating.value) return
  if (article.value?.status === 'ready' && markdown.value.trim() && !article.value.saved_item_id) {
    const dialog = DialogPlugin.confirm({
      header: t('workbench.meeting.detail.echo.overwriteTitle'),
      body: t('workbench.meeting.detail.echo.overwriteBody'),
      confirmBtn: t('workbench.meeting.detail.echo.overwriteConfirm'),
      cancelBtn: t('workbench.meeting.detail.echo.cancel'),
      onConfirm: () => {
        dialog.hide()
        void doGenerate()
      },
    })
    return
  }
  void doGenerate()
}

async function doGenerate() {
  generating.value = true
  try {
    // 始终传显式数组：空数组表示本次禁用全部技能，只用智能体提示词。
    const body = {
      agent_id: agentId.value,
      skill_names: selectedSkills.value,
    }
    const created = await generateEchoArticle(props.record.id, body)
    article.value = created
    markdown.value = created.markdown ?? ''
    preview.value = true
    MessagePlugin.success(t('workbench.meeting.detail.echo.submitted'))
    schedulePoll()
  } catch {
    MessagePlugin.error(t('workbench.meeting.detail.echo.submitFailed'))
  } finally {
    generating.value = false
  }
}

/** 保存为墨匣文档，再回写「已保存」回指。 */
async function saveDoc() {
  if (saving.value || !markdown.value.trim()) return
  saving.value = true
  try {
    const saved = await saveMarkdownAsWorkbenchDoc({
      title: docTitle.value || defaultTitle(),
      markdown: markdown.value,
    })
    if (article.value) {
      const updated = await markEchoArticleSaved(props.record.id, {
        item_id: saved.itemId,
        title: saved.title,
      })
      article.value = updated
    }
    MessagePlugin.success(t('workbench.meeting.detail.echo.saveDone'))
  } catch {
    MessagePlugin.error(t('workbench.meeting.detail.echo.saveFailed'))
  } finally {
    saving.value = false
  }
}

function openSavedDoc() {
  if (!article.value?.saved_item_id) {
    MessagePlugin.info(t('workbench.meeting.detail.echo.saveFirst'))
    return
  }
  void router.push({
    name: 'workbenchItem',
    params: { itemId: article.value.saved_item_id },
  })
}

watch(
  () => props.record.id,
  () => {
    stopPoll()
    article.value = null
    markdown.value = ''
    docTitle.value = ''
    agentId.value = ''
    selectedSkills.value = []
    skillsTouched.value = false
    void loadArticle()
    void loadAgents()
  },
  { immediate: true },
)

onBeforeUnmount(stopPoll)
</script>

<style lang="less" scoped>
.mew {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
  min-height: 0;
}

.mew-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: 40px 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
  text-align: center;
}

.mew-empty--start {
  padding: 28px 0;
}

.mew-config {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 14px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-xl);
  background: var(--td-bg-color-container);
}

.mew-config-head,
.mew-skills-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.mew-config-title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.mew-config-hint,
.mew-skills-note {
  margin: 0;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.mew-select {
  width: 100%;
}

.mew-skills-warn {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  margin: 0;
  padding: 8px 10px;
  border-radius: var(--app-radius-md);
  background: var(--td-warning-color-1);
  color: var(--td-warning-color-7);
  font-size: var(--app-text-xs);
  line-height: 1.7;
}

.mew-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--app-space-2);
  margin-top: 4px;
}

.mew-state {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 16px;
  border: 1px solid var(--td-brand-color-2);
  border-radius: var(--app-radius-xl);
  background: linear-gradient(135deg, var(--td-brand-color-1), var(--td-bg-color-container));
}

.mew-state-text {
  display: flex;
  flex-direction: column;
  gap: 2px;

  b {
    font-size: var(--app-text-sm);
    color: var(--td-text-color-primary);
  }

  span {
    font-size: var(--app-text-xs);
    color: var(--td-text-color-secondary);
  }
}

.mew-error {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 12px 14px;
  border-radius: var(--app-radius-xl);
  background: var(--td-error-color-1);
  color: var(--td-error-color-7);
}

.mew-error-text {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;

  b {
    font-size: var(--app-text-sm);
  }

  span {
    font-size: var(--app-text-xs);
    line-height: 1.7;
    word-break: break-word;
  }
}

.mew-result {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.mew-result-head {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

.mew-title {
  flex: 1;
  min-width: 0;
}

.mew-view-toggle {
  display: inline-flex;
  padding: 2px;
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-secondarycontainer);
}

.mew-toggle {
  padding: 4px 10px;
  border-radius: var(--app-radius-sm);
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);

  &.is-on {
    background: var(--td-bg-color-container);
    color: var(--td-text-color-primary);
    box-shadow: 0 1px 3px rgba(0, 0, 0, 0.08);
  }
}

.mew-preview,
.mew-editor {
  /* width:100% + 内边距/描边：不显式声明 border-box 时盒子会比容器宽出 34px，
     撑出 .mdt-main 底部那条横向滚动条 */
  box-sizing: border-box;
  width: 100%;
  min-height: 320px;
  margin: 0;
  padding: 14px 16px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-container);
  font-family: var(--app-font-mono, ui-monospace, monospace);
  font-size: var(--app-text-sm);
  line-height: 1.9;
  color: var(--td-text-color-primary);
  white-space: pre-wrap;
  word-break: break-word;
}

.mew-editor {
  resize: vertical;
  outline: none;

  &:focus {
    border-color: var(--td-brand-color);
  }
}

.mew-save {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-2);
}

.mew-saved {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: var(--app-text-xs);
  color: var(--td-success-color);
}

.mew-saved-hint {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}
</style>
