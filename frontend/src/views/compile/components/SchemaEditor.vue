<script setup lang="ts">
import { reactive, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { load as yamlLoad } from 'js-yaml'
import type {
  CompileAttributeSchema,
  CompileObjectSchema,
  CompileRelationSchema,
  CompileSchema,
} from '@/api/compile/types'

const props = defineProps<{
  schema: CompileSchema
  readonly?: boolean
}>()
const emit = defineEmits<{
  (e: 'save', schema: CompileSchema): void
  (e: 'publish', schema: CompileSchema): void
  (e: 'export-yaml'): void
}>()

// 归一化 Schema：后端对空 relations / objects 可能序列化为 null，统一补齐为数组避免渲染异常。
const clone = (value?: CompileSchema | null): CompileSchema => {
  const src = JSON.parse(JSON.stringify(value || {}))
  return {
    objects: Array.isArray(src.objects) ? src.objects : [],
    relations: Array.isArray(src.relations) ? src.relations : [],
  }
}
const model = reactive<CompileSchema>(clone(props.schema))

watch(
  () => props.schema,
  (value) => {
    const next = clone(value)
    model.objects = next.objects
    model.relations = next.relations
  },
  { deep: true },
)

const addObject = () => {
  model.objects.push({ name: `Object${model.objects.length + 1}`, label: '', description: '', attributes: [] })
}
const removeObject = (index: number) => {
  const removed = model.objects[index]?.name
  model.objects.splice(index, 1)
  if (removed) {
    model.relations = model.relations.filter((r) => r.from !== removed && r.to !== removed)
  }
}
const addAttribute = (obj: CompileObjectSchema) => {
  if (!obj.attributes) obj.attributes = []
  obj.attributes.push({ name: `attr${obj.attributes.length + 1}`, label: '', type: 'string', required: false })
}
const removeAttribute = (obj: CompileObjectSchema, index: number) => {
  obj.attributes?.splice(index, 1)
}
const addRelation = () => {
  const first = model.objects[0]?.name || ''
  model.relations.push({ name: `relation${model.relations.length + 1}`, label: '', from: first, to: first, cardinality: 'many_to_one' })
}
const removeRelation = (index: number) => {
  model.relations.splice(index, 1)
}
const validate = () => {
  const names = new Set<string>()
  for (const obj of model.objects) {
    const name = obj.name.trim()
    if (!name) {
      MessagePlugin.warning('对象 name 不能为空')
      return false
    }
    if (names.has(name)) {
      MessagePlugin.warning(`对象 name 重复：${name}`)
      return false
    }
    names.add(name)
  }
  for (const rel of model.relations) {
    if (!names.has(rel.from) || !names.has(rel.to)) {
      MessagePlugin.warning(`关系 ${rel.name} 的 from/to 必须引用已存在的对象`)
      return false
    }
  }
  return true
}
const payload = (): CompileSchema => JSON.parse(JSON.stringify(model))

// 从 JSON / YAML 文件导入 Schema 到当前编辑态（需人工确认后保存）
const onImportSchema = async (event: Event) => {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || props.readonly) return
  try {
    const text = await file.text()
    const parsed: any = file.name.toLowerCase().endsWith('.json') || text.trim().startsWith('{')
      ? JSON.parse(text)
      : yamlLoad(text)
    if (!parsed || typeof parsed !== 'object' || !Array.isArray(parsed.objects)) {
      MessagePlugin.warning('Schema 文件需包含 objects 数组')
      return
    }
    const next = clone({
      objects: Array.isArray(parsed.objects) ? parsed.objects : [],
      relations: Array.isArray(parsed.relations) ? parsed.relations : [],
    })
    model.objects = next.objects
    model.relations = next.relations
    MessagePlugin.success(`已导入 Schema（${model.objects.length} 个对象 / ${model.relations.length} 条关系），请检查后保存草稿`)
  } catch (e: any) {
    MessagePlugin.error(e?.message || 'Schema 文件解析失败')
  }
}

const save = () => {
  if (props.readonly) return
  if (!validate()) return
  emit('save', payload())
}
const publish = () => {
  if (props.readonly) return
  if (!validate()) return
  emit('publish', payload())
}
</script>

<template>
  <div class="schema-editor">
    <div class="toolbar">
      <div class="toolbar-title">本体 Schema 审阅</div>
      <div class="toolbar-actions">
        <label v-if="!props.readonly" class="btn file-import-btn">
          导入 Schema 文件
          <input type="file" accept=".json,.yaml,.yml" @change="onImportSchema" />
        </label>
        <button class="btn" @click="emit('export-yaml')">导出 YAML</button>
        <button class="btn" :disabled="props.readonly" @click="addObject">新增对象</button>
        <button class="btn" :disabled="props.readonly" @click="addRelation">新增关系</button>
        <button class="btn" :disabled="props.readonly" @click="save">保存草稿</button>
        <button class="btn primary" :disabled="props.readonly" @click="publish">发布并构建</button>
      </div>
    </div>
    <div v-if="props.readonly" class="readonly-hint">当前 Schema 已发布，需先下线后才能编辑。</div>

    <div class="section-title">对象类型（{{ model.objects.length }}）</div>
    <div v-for="(obj, objIndex) in model.objects" :key="objIndex" class="object-card">
      <div class="row">
        <input v-model="obj.name" class="input" placeholder="对象 name" :disabled="props.readonly" />
        <input v-model="obj.label" class="input" placeholder="展示名" :disabled="props.readonly" />
        <button class="btn danger small" :disabled="props.readonly" @click="removeObject(objIndex)">删除对象</button>
      </div>
      <input v-model="obj.description" class="input full" placeholder="对象说明" :disabled="props.readonly" />
      <div class="attrs-head">
        <span>属性（{{ obj.attributes?.length || 0 }}）</span>
        <button class="btn small" :disabled="props.readonly" @click="addAttribute(obj)">新增属性</button>
      </div>
      <div v-for="(attr, attrIndex) in obj.attributes || []" :key="attrIndex" class="attr-row">
        <input v-model="attr.name" class="input" placeholder="属性 name" :disabled="props.readonly" />
        <input v-model="attr.label" class="input" placeholder="展示名" :disabled="props.readonly" />
        <select v-model="attr.type" class="input select" :disabled="props.readonly">
          <option value="string">string</option>
          <option value="number">number</option>
          <option value="integer">integer</option>
          <option value="boolean">boolean</option>
          <option value="enum">enum</option>
          <option value="date">date</option>
        </select>
        <label class="check">
          <input v-model="attr.required" type="checkbox" :disabled="props.readonly" />
          必填
        </label>
        <button class="btn danger small" :disabled="props.readonly" @click="removeAttribute(obj, attrIndex)">删除</button>
      </div>
      <div v-if="!obj.attributes || obj.attributes.length === 0" class="empty-inline">暂无属性</div>
    </div>
    <div v-if="model.objects.length === 0" class="empty-inline">暂无对象类型</div>

    <div class="section-title">关系类型（{{ model.relations.length }}）</div>
    <div v-for="(rel, relIndex) in model.relations" :key="relIndex" class="relation-row">
      <input v-model="rel.name" class="input" placeholder="关系 name" :disabled="props.readonly" />
      <input v-model="rel.label" class="input" placeholder="展示名" :disabled="props.readonly" />
      <select v-model="rel.from" class="input select" :disabled="props.readonly">
        <option v-for="obj in model.objects" :key="obj.name" :value="obj.name">{{ obj.name }}</option>
      </select>
      <span class="arrow">→</span>
      <select v-model="rel.to" class="input select" :disabled="props.readonly">
        <option v-for="obj in model.objects" :key="obj.name" :value="obj.name">{{ obj.name }}</option>
      </select>
      <button class="btn danger small" :disabled="props.readonly" @click="removeRelation(relIndex)">删除</button>
    </div>
    <div v-if="model.relations.length === 0" class="empty-inline">暂无关系类型</div>
  </div>
</template>

<style scoped>
.schema-editor {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.toolbar-title {
  font-weight: 600;
  font-size: 14px;
}
.toolbar-actions {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}
.file-import-btn {
  display: inline-flex;
  align-items: center;
  cursor: pointer;
}
.file-import-btn input {
  display: none;
}
.readonly-hint {
  padding: 6px 10px;
  border-radius: 6px;
  background: #fef3c7;
  color: #92400e;
  font-size: 12px;
}
.section-title {
  margin-top: 6px;
  font-size: 13px;
  font-weight: 600;
  color: #374151;
}
.object-card {
  border: 1px solid #e5e7eb;
  border-radius: 8px;
  padding: 10px;
  background: #fafafa;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.row {
  display: flex;
  gap: 6px;
  align-items: center;
  flex-wrap: wrap;
}
.row .input {
  flex: 1 1 120px;
}
.attrs-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 12px;
  color: #4b5563;
}
.attr-row,
.relation-row {
  display: flex;
  gap: 6px;
  align-items: center;
  flex-wrap: wrap;
}
.arrow {
  color: #6b7280;
}
.input {
  height: 30px;
  padding: 0 8px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  background: #fff;
  font-size: 12px;
  outline: none;
  min-width: 90px;
}
.input.full {
  width: 100%;
  box-sizing: border-box;
}
.input.select {
  min-width: 110px;
}
.check {
  display: flex;
  align-items: center;
  gap: 4px;
  font-size: 12px;
  color: #4b5563;
}
.btn {
  height: 30px;
  padding: 0 10px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  background: #fff;
  cursor: pointer;
  font-size: 12px;
}
.btn.primary {
  background: #2563eb;
  border-color: #2563eb;
  color: #fff;
}
.btn.danger {
  color: #dc2626;
  border-color: #fecaca;
}
.btn.small {
  height: 26px;
  padding: 0 8px;
  font-size: 11px;
}
.btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}
.empty-inline {
  font-size: 12px;
  color: #9ca3af;
  padding: 6px 0;
}
</style>
