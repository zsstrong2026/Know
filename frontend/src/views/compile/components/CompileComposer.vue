<script setup lang="ts">
import { ref } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { load as yamlLoad } from 'js-yaml'
import { parseCompileFiles } from '@/api/compile'

const props = defineProps<{ disabled?: boolean }>()
const emit = defineEmits<{
  (e: 'submit', payload: { template: 'ontology' | 'graph'; prompt: string; inputSchema?: string }): void
}>()

const template = ref<'ontology' | 'graph'>('ontology')
const prompt = ref('')
const schemaText = ref('')
const parsingFiles = ref(false)
const uploadedFiles = ref<{ name: string; kind: string; error?: string }[]>([])

const MAX_FILES = 5
const MAX_FILE_SIZE = 20 * 1024 * 1024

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
  emit('submit', { template: template.value, prompt: value, inputSchema })
}

const clear = () => {
  prompt.value = ''
  schemaText.value = ''
  uploadedFiles.value = []
}
</script>

<template>
  <div class="composer">
    <div class="composer-title">编译目标</div>
    <div class="template-row">
      <button
        class="template-chip"
        :class="{ active: template === 'ontology' }"
        :disabled="props.disabled"
        @click="template = 'ontology'"
      >
        本体语义
      </button>
      <button
        class="template-chip"
        :class="{ active: template === 'graph' }"
        :disabled="props.disabled"
        @click="template = 'graph'"
      >
        知识图谱
      </button>
      <span class="template-hint">
        {{
          template === 'graph'
            ? '直接从文档抽取实体与关系，不依赖 Neo4j，可图谱探索与审阅'
            : '按 Schema 抽取对象与关系实例，人工审阅后发布'
        }}
      </span>
    </div>
    <textarea
      v-model="prompt"
      class="textarea"
      rows="5"
      :placeholder="
        template === 'graph'
          ? '可选：描述抽取关注点，例如：重点是产品、套餐、价格与竞品之间的关系'
          : '用自然语言描述业务目标，例如：梳理设备维修手册中的设备、部件、故障与维修工单之间的关系'
      "
      :disabled="props.disabled"
    />
    <div v-if="template === 'ontology'" class="schema-box">
      <div class="schema-head">
        <span>可选：Schema 约束（JSON / YAML）· 支持上传提示词或 Schema 文件（最多 5 个，单个 ≤ 20MB）</span>
        <label class="file-btn">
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
        class="textarea small"
        rows="3"
        placeholder="粘贴已有 Schema JSON / YAML，或上传文件自动填入"
        :disabled="props.disabled"
      />
      <div v-if="uploadedFiles.length" class="uploaded-list">
        <div v-for="file in uploadedFiles" :key="file.name" class="uploaded-item">
          <span class="file-name">{{ file.name }}</span>
          <span v-if="file.error" class="file-error">{{ file.error }}</span>
          <span v-else class="file-ok">{{ file.kind === 'schema' ? 'Schema' : '补充材料' }}</span>
        </div>
      </div>
    </div>
    <div class="composer-actions">
      <button class="btn primary" :disabled="props.disabled" @click="submit">
        {{ template === 'graph' ? '构建知识图谱' : '生成 Schema 提案' }}
      </button>
      <button class="btn" :disabled="props.disabled" @click="clear">清空</button>
    </div>
  </div>
</template>

<style scoped>
.composer {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.composer-title {
  font-weight: 600;
  font-size: 14px;
}
.template-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.template-chip {
  padding: 3px 10px;
  border-radius: 999px;
  font-size: 12px;
  background: #fff;
  color: #4b5563;
  border: 1px solid #d1d5db;
  cursor: pointer;
}
.template-chip.active {
  background: #eff6ff;
  color: #2563eb;
  border-color: #bfdbfe;
  font-weight: 600;
}
.template-chip:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}
.template-hint {
  font-size: 12px;
  color: #6b7280;
}
.textarea {
  width: 100%;
  box-sizing: border-box;
  padding: 8px 10px;
  border: 1px solid #d1d5db;
  border-radius: 8px;
  font-size: 13px;
  resize: vertical;
  outline: none;
  font-family: inherit;
}
.textarea:focus {
  border-color: #2563eb;
}
.textarea.small {
  font-size: 12px;
}
.schema-box {
  border: 1px solid #e5e7eb;
  border-radius: 8px;
  padding: 8px;
  background: #fafafa;
}
.schema-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  font-size: 12px;
  color: #4b5563;
  margin-bottom: 6px;
}
.file-btn {
  color: #2563eb;
  cursor: pointer;
  font-size: 12px;
}
.file-btn input {
  display: none;
}
.file-name {
  margin-top: 4px;
  font-size: 11px;
  color: #6b7280;
}
.uploaded-list {
  margin-top: 6px;
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.uploaded-item {
  display: flex;
  gap: 6px;
  font-size: 11px;
}
.file-error {
  color: #dc2626;
}
.file-ok {
  color: #059669;
}
.composer-actions {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}
.btn {
  height: 32px;
  padding: 0 12px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  background: #fff;
  cursor: pointer;
  font-size: 13px;
}
.btn.primary {
  background: #2563eb;
  border-color: #2563eb;
  color: #fff;
}
.btn:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}
</style>
