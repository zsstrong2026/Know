<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { load as yamlLoad } from 'js-yaml'
import { listCompileOfficialSkills, parseCompileFiles } from '@/api/compile'
import type { CompileOfficialSkill } from '@/api/compile/types'
import { listSkillCatalog } from '@/api/skill'
import type { SkillCatalogItem } from '@/api/skill'

interface SourceOption {
  id: string
  label: string
  meta?: string
}

interface SelectedSkill {
  id: string
  name: string
  official: boolean
  template?: string
}

const props = defineProps<{ disabled?: boolean; sources?: SourceOption[] }>()
const emit = defineEmits<{
  (
    e: 'submit',
    payload: {
      template: 'ontology' | 'graph'
      prompt: string
      inputSchema?: string
      sourceIds: string[]
      skillIds: string[]
    },
  ): void
}>()

const PRESETS = {
  ontology: {
    hint: '按 Schema 抽取对象与关系实例，人工审阅后发布',
    placeholder: '用自然语言描述业务目标，例如：梳理设备维修手册中的设备、部件、故障与维修工单之间的关系；输入 @ 引用知识',
    label: '生成 Schema 提案',
  },
  graph: {
    hint: '直接从文档抽取实体与关系，不依赖 Neo4j，可图谱探索与审阅',
    placeholder: '可选：描述抽取关注点，例如：重点是产品、套餐、价格与竞品之间的关系；输入 @ 引用知识',
    label: '构建知识图谱',
  },
}

const template = ref<'ontology' | 'graph'>('ontology')
const prompt = ref('')
const schemaText = ref('')
const parsingFiles = ref(false)
const uploadedFiles = ref<{ name: string; kind: string; error?: string }[]>([])

// @ 引用知识：只编译选中的来源；为空表示使用空间全部引用知识
const textareaRef = ref<HTMLTextAreaElement | null>(null)
const selectedSourceIds = ref<string[]>([])
const mentionOpen = ref(false)
const mentionQuery = ref('')
const mentionStart = ref(-1)

// 调用 Skill：官方 Skill（内置模板）与工作区技能目录 Skill
const officialSkills = ref<CompileOfficialSkill[]>([])
const catalogSkills = ref<SkillCatalogItem[]>([])
const selectedSkills = ref<SelectedSkill[]>([])
const selectedSkillKey = ref('')

const MAX_FILES = 5
const MAX_FILE_SIZE = 20 * 1024 * 1024

const preset = computed(() => PRESETS[template.value])
const selectedSources = computed(() => {
  const byId = new Map((props.sources || []).map((src) => [src.id, src]))
  return selectedSourceIds.value.map((id) => byId.get(id)).filter(Boolean) as SourceOption[]
})
// 未手动 @ 时展示全部可用来源，提示本次默认引用范围
const displaySources = computed(() =>
  selectedSources.value.length > 0 ? selectedSources.value : props.sources || [],
)
const filteredSources = computed(() => {
  const list = props.sources || []
  const q = mentionQuery.value.trim().toLowerCase()
  if (!q) return list
  return list.filter((src) => src.label.toLowerCase().includes(q))
})

const loadSkills = async () => {
  const [officialRes, catalogRes] = await Promise.allSettled([
    listCompileOfficialSkills(),
    listSkillCatalog(),
  ])
  if (officialRes.status === 'fulfilled') {
    officialSkills.value = officialRes.value.skills || []
  }
  if (catalogRes.status === 'fulfilled') {
    catalogSkills.value = (catalogRes.value as any)?.data || []
  }
}

const onPromptInput = (event: Event) => {
  const el = event.target as HTMLTextAreaElement
  const caret = el.selectionStart ?? prompt.value.length
  const before = prompt.value.slice(0, caret)
  const match = before.match(/(^|\s)@([^\s@]*)$/)
  if (match) {
    mentionStart.value = before.length - match[2].length - 1
    mentionQuery.value = match[2]
    mentionOpen.value = true
  } else {
    mentionOpen.value = false
  }
}

const pickSource = async (source: SourceOption) => {
  const el = textareaRef.value
  const caret = el?.selectionStart ?? prompt.value.length
  const start = mentionStart.value >= 0 ? mentionStart.value : caret
  // 用「@来源名」替换正在输入的 @ 查询串
  prompt.value = `${prompt.value.slice(0, start)}@${source.label} ${prompt.value.slice(caret)}`
  if (!selectedSourceIds.value.includes(source.id)) {
    selectedSourceIds.value.push(source.id)
  }
  mentionOpen.value = false
  mentionQuery.value = ''
  mentionStart.value = -1
  await nextTick()
  textareaRef.value?.focus()
}

const removeSource = (id: string) => {
  selectedSourceIds.value = selectedSourceIds.value.filter((item) => item !== id)
}

const setTemplate = (next: 'ontology' | 'graph') => {
  template.value = next
  // 手动切换模板时，移除与新模板不匹配的官方 Skill
  const current = selectedSkills.value[0]
  if (current?.official && current.template && current.template !== next) {
    selectedSkills.value = []
    selectedSkillKey.value = ''
  }
}

// 下拉单选：选中的官方 Skill 会联动模板并带入推荐目标 / 预置 Schema
const onSkillSelect = (event: Event) => {
  const key = (event.target as HTMLSelectElement).value
  selectedSkillKey.value = key
  if (!key) {
    selectedSkills.value = []
    return
  }
  const [kind, id] = key.split(':')
  if (kind === 'official') {
    const skill = officialSkills.value.find((item) => item.id === id)
    if (!skill) return
    const nextTemplate = skill.template === 'graph' ? 'graph' : 'ontology'
    template.value = nextTemplate
    selectedSkills.value = [{ id: skill.id, name: skill.name, official: true, template: skill.template }]
    if (!prompt.value.trim() && skill.recommended_prompt) {
      prompt.value = skill.recommended_prompt
    }
    if (skill.schema && !schemaText.value.trim()) {
      schemaText.value = JSON.stringify(skill.schema, null, 2)
    }
    MessagePlugin.success(`已调用 Skill：${skill.name}，其指令会注入本次编译`)
    return
  }
  const catalog = catalogSkills.value.find((item) => item.id === id)
  if (!catalog) return
  selectedSkills.value = [{ id: catalog.id, name: catalog.name, official: false }]
  MessagePlugin.success(`已调用 Skill：${catalog.name}，其指令会注入本次编译`)
}

// 将 JSON / YAML 文本规范化为 JSON 字符串；不是对象时返回 null
const normalizeSchemaText = (text: string, name: string): string | null => {
  const trimmed = text.trim()
  if (!trimmed) return null
  try {
    const parsed =
      name.toLowerCase().endsWith('.json') || trimmed.startsWith('{')
        ? JSON.parse(trimmed)
        : yamlLoad(trimmed)
    if (parsed && typeof parsed === 'object' && Array.isArray((parsed as any).objects)) {
      return JSON.stringify(parsed)
    }
    return JSON.stringify(parsed)
  } catch {
    return null
  }
}

const onFileChange = async (event: Event) => {
  const input = event.target as HTMLInputElement
  const list = Array.from(input.files || [])
  input.value = ''
  if (!list.length) return
  if (list.length > MAX_FILES) {
    MessagePlugin.warning(`最多上传 ${MAX_FILES} 个文件`)
    return
  }
  const oversized = list.find((file) => file.size > MAX_FILE_SIZE)
  if (oversized) {
    MessagePlugin.warning(`文件「${oversized.name}」超过 20MB 上限`)
    return
  }
  parsingFiles.value = true
  try {
    const resp = await parseCompileFiles(list)
    const results = resp.files || []
    uploadedFiles.value = results.map((item) => ({
      name: item.name,
      kind: item.kind,
      error: item.error,
    }))
    let schemaApplied = false
    for (const item of results) {
      if (item.error || !item.text) continue
      const normalized = item.kind === 'schema' ? normalizeSchemaText(item.text, item.name) : null
      if (normalized && !schemaApplied) {
        schemaText.value = normalized
        schemaApplied = true
        continue
      }
      prompt.value = `${prompt.value}\n\n补充材料（${item.name}）：\n${item.text}`.trim()
    }
    if (!schemaApplied && results.some((item) => item.kind === 'schema' && !item.error)) {
      MessagePlugin.warning('Schema 文件不是合法 JSON / YAML，已作为补充材料加入目标描述')
    }
  } catch (e: any) {
    MessagePlugin.error(e?.message || '文件解析失败')
  } finally {
    parsingFiles.value = false
  }
}

const submit = () => {
  if (props.disabled) return
  const value = prompt.value.trim()
  // 知识图谱模板直接构建图谱，不要求填写目标；本体语义模板需要业务目标
  if (template.value === 'ontology' && !value) {
    MessagePlugin.warning('请输入编译目标')
    return
  }
  let inputSchema: string | undefined
  if (template.value === 'ontology') {
    const rawSchema = schemaText.value.trim()
    if (rawSchema) {
      try {
        JSON.parse(rawSchema)
        inputSchema = rawSchema
      } catch {
        MessagePlugin.warning('Schema 约束不是合法 JSON，已忽略')
      }
    }
  }
  emit('submit', {
    template: template.value,
    prompt: value,
    inputSchema,
    sourceIds: [...selectedSourceIds.value],
    skillIds: selectedSkills.value.map((item) => item.id),
  })
}

const onKeydown = (e: KeyboardEvent) => {
  if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
    e.preventDefault()
    submit()
  }
}

onMounted(loadSkills)
</script>

<template>
  <div class="composer">
    <div class="composer-row">
      <div class="seg" role="group" aria-label="编译目标模板">
        <button type="button" :class="{ 'is-on': template === 'ontology' }" :disabled="props.disabled" @click="setTemplate('ontology')">
          本体语义
        </button>
        <button type="button" :class="{ 'is-on': template === 'graph' }" :disabled="props.disabled" @click="setTemplate('graph')">
          知识图谱
        </button>
      </div>
      <span class="tpl-hint">{{ preset.hint }}</span>
      <div class="at-row">
        <span v-for="src in displaySources" :key="src.id" class="at-chip">
          <b>@</b>{{ src.label }}
          <button
            v-if="selectedSourceIds.includes(src.id)"
            type="button"
            class="at-chip__x"
            aria-label="取消引用该来源"
            @click="removeSource(src.id)"
          >×</button>
        </span>
      </div>
    </div>

    <div class="skill-call-row">
      <label class="skill-call-field">
        <span class="notes-k">调用 Skill（可选）</span>
        <select class="field field--sm" :value="selectedSkillKey" :disabled="props.disabled" aria-label="调用 Skill" @change="onSkillSelect">
          <option value="">不调用 Skill</option>
          <optgroup v-if="officialSkills.length" label="官方 Skill">
            <option v-for="skill in officialSkills" :key="skill.id" :value="`official:${skill.id}`">
              {{ skill.name }}（官方 · {{ skill.template === 'graph' ? '知识图谱' : '本体语义' }}）
            </option>
          </optgroup>
          <optgroup v-if="catalogSkills.length" label="自定义 Skill（工作区技能目录）">
            <option v-for="skill in catalogSkills" :key="skill.id" :value="`catalog:${skill.id}`">
              {{ skill.name }}（自定义{{ skill.version ? ` · v${skill.version}` : '' }}）
            </option>
          </optgroup>
        </select>
      </label>
      <span class="composer__hint">选择官方或工作区 Skill，其指令会注入本次编译</span>
      <span v-if="selectedSkills.length" class="at-chip"><b>已调用 Skill</b> {{ selectedSkills[0].name }}</span>
    </div>

    <div class="mention-wrap">
      <textarea
        ref="textareaRef"
        v-model="prompt"
        class="field composer__prompt composer__prompt--lg"
        :placeholder="preset.placeholder"
        :disabled="props.disabled"
        @input="onPromptInput"
        @keydown="onKeydown"
      />
      <div v-if="mentionOpen" class="mention-dropdown">
        <div v-if="filteredSources.length === 0" class="mention-empty">没有匹配的引用知识，请先在步骤 01 添加引用知识</div>
        <button
          v-for="src in filteredSources"
          :key="src.id"
          type="button"
          class="mention-item"
          @mousedown.prevent="pickSource(src)"
        >
          <span class="mention-item__name">@{{ src.label }}</span>
          <span v-if="src.meta" class="mention-item__meta">{{ src.meta }}</span>
        </button>
      </div>
    </div>

    <div v-if="template === 'ontology'" class="schema-box">
      <div class="schema-box__head">
        <span class="notes-k">Schema Constraints · 可选</span>
        <span class="composer__hint">粘贴已有 Schema JSON / YAML，或上传文件自动填入（仅本体语义 · 最多 5 个，单个 ≤ 20MB）</span>
        <label class="btn btn--sm file-btn">
          {{ parsingFiles ? '解析中…' : '上传文件' }}
          <input
            type="file"
            multiple
            accept=".json,.yaml,.yml,.md,.markdown,.txt,.ttl,.pdf,.docx,.doc"
            :disabled="props.disabled || parsingFiles"
            @change="onFileChange"
          />
        </label>
      </div>
      <textarea
        v-model="schemaText"
        class="field composer__constraint"
        placeholder="粘贴已有 Schema JSON / YAML（可选）"
        :disabled="props.disabled"
      />
      <div v-if="uploadedFiles.length" class="uploaded-list">
        <span v-for="file in uploadedFiles" :key="file.name" class="upload-chip">
          {{ file.name }}
          <em>{{ file.error || (file.kind === 'schema' ? 'Schema' : '补充材料') }}</em>
        </span>
      </div>
    </div>

    <div class="composer__foot">
      <span class="composer__hint">Ctrl / ⌘ + Enter 提交</span>
      <button class="btn btn--pri" type="button" :disabled="props.disabled" @click="submit">
        <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3v18M3 12h18" /></svg>
        {{ preset.label }}
      </button>
    </div>
  </div>
</template>

<style scoped>
.mention-wrap {
  position: relative;
}
.mention-dropdown {
  position: absolute;
  z-index: 30;
  left: 0;
  top: calc(100% + 4px);
  min-width: 240px;
  max-width: 100%;
  max-height: 260px;
  overflow-y: auto;
  padding: 6px;
  border: 1px solid var(--line, #e6e1d5);
  border-radius: 9px;
  background: var(--card, #fff);
  box-shadow: var(--sh-pop, 0 18px 36px -20px rgba(22, 29, 24, 0.45));
}
.mention-item {
  width: 100%;
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 6px 8px;
  border-radius: 7px;
  text-align: left;
}
.mention-item:hover {
  background: var(--surface-soft, #f8f9f8);
}
.mention-item__name {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--ink, #161d18);
}
.mention-item__meta {
  font-family: var(--mono, monospace);
  font-size: 9px;
  color: var(--muted, #8b9088);
}
.mention-empty {
  padding: 8px 6px;
  font-size: 11px;
  color: var(--muted, #8b9088);
}
.file-btn input {
  display: none;
}
.at-chip__x {
  margin-left: 2px;
  color: var(--muted, #8b9088);
  font-size: 12px;
  line-height: 1;
}
.at-chip__x:hover {
  color: var(--red, #b0452f);
}
</style>
