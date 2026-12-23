<script setup lang="ts">
import { ref } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'

const props = defineProps<{ disabled?: boolean }>()
const emit = defineEmits<{
  (e: 'submit', payload: { template: 'ontology' | 'graph'; prompt: string; inputSchema?: string }): void
}>()

const template = ref<'ontology' | 'graph'>('ontology')
const prompt = ref('')
const schemaText = ref('')
const schemaFileName = ref('')

const onFileChange = async (event: Event) => {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  const text = await file.text()
  schemaFileName.value = file.name
  if (file.name.toLowerCase().endsWith('.json') || text.trim().startsWith('{')) {
    schemaText.value = text
  } else {
    prompt.value = `${prompt.value}\n\n补充材料（${file.name}）：\n${text}`.trim()
  }
  input.value = ''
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
  schemaFileName.value = ''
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
        <span>可选：Schema 约束（JSON）</span>
        <label class="file-btn">
          上传文件
          <input type="file" accept=".json,.yaml,.yml,.md,.txt,.pdf,.docx" @change="onFileChange" />
        </label>
      </div>
      <textarea
        v-model="schemaText"
        class="textarea small"
        rows="3"
        placeholder="粘贴已有 Schema JSON，或上传文件自动填入"
        :disabled="props.disabled"
      />
      <div v-if="schemaFileName" class="file-name">已选择：{{ schemaFileName }}</div>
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
.composer-actions {
  display: flex;
  gap: 8px;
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
