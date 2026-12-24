<script setup lang="ts">
import { computed, reactive, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { load as yamlLoad } from 'js-yaml'
import type {
  CompileAsset,
  CompileAttributeSchema,
  CompileObjectSchema,
  CompileRelationSchema,
  CompileSchema,
} from '@/api/compile/types'
import { assetStatusPill, formatDateTime } from '../utils'

const props = defineProps<{
  schema: CompileSchema
  asset: CompileAsset
  /** 组织共享空间：只读锁定 */
  readonly?: boolean
}>()
const emit = defineEmits<{
  (e: 'save', schema: CompileSchema): void
  (e: 'publish', schema: CompileSchema): void
  (e: 'offline'): void
  (e: 'revisions'): void
  (e: 'export-yaml'): void
}>()

const ATTR_TYPES = ['string', 'number', 'integer', 'boolean', 'enum', 'date']

// 归一化 Schema：后端空 relations / objects 可能为 null，统一补齐并兼容 attrs / attributes 两种字段名
const normalizeSchema = (value?: CompileSchema | null): CompileSchema => {
  const src: any = JSON.parse(JSON.stringify(value || {}))
  const objects = (Array.isArray(src.objects) ? src.objects : []).map((o: any) => ({
    name: String(o.name ?? ''),
    label: String(o.label ?? ''),
    description: String(o.description ?? o.desc ?? ''),
    attributes: (Array.isArray(o.attributes) ? o.attributes : Array.isArray(o.attrs) ? o.attrs : []).map(
      (a: any) => ({
        name: String(a.name ?? ''),
        label: String(a.label ?? ''),
        type: a.type || 'string',
        required: Boolean(a.required),
        description: String(a.description ?? a.desc ?? ''),
      }),
    ),
  }))
  const relations = (Array.isArray(src.relations) ? src.relations : []).map((r: any) => ({
    name: String(r.name ?? ''),
    label: String(r.label ?? ''),
    from: String(r.from ?? ''),
    to: String(r.to ?? ''),
    cardinality: r.cardinality || 'many_to_one',
    description: String(r.description ?? ''),
  }))
  return { objects, relations }
}

const model = reactive<CompileSchema>(normalizeSchema(props.schema))

watch(
  () => props.schema,
  (value) => {
    const next = normalizeSchema(value)
    model.objects = next.objects
    model.relations = next.relations
  },
  { deep: true },
)

const isPublished = computed(() => props.asset.status === 'published')
const readonly = computed(() => Boolean(props.readonly) || isPublished.value)
const statusLabel = computed(() => {
  if (props.asset.status === 'published') return '已发布'
  if (props.asset.status === 'offline') return '已下线'
  return '草稿'
})
const statusPillClass = computed(() => {
  if (props.asset.status === 'published') return 'pill pill--run'
  if (props.asset.status === 'offline') return 'pill pill--blue'
  return 'pill pill--amber'
})
const attrTotal = computed(() =>
  model.objects.reduce((sum, obj) => sum + (obj.attributes?.length || 0), 0),
)

const addObject = () => {
  if (readonly.value) return
  model.objects.push({
    name: `Object${model.objects.length + 1}`,
    label: '',
    description: '',
    attributes: [],
  })
}

const removeObject = (index: number) => {
  if (readonly.value) return
  const removed = model.objects[index]?.name
  const before = model.relations.length
  model.objects.splice(index, 1)
  if (removed) {
    model.relations = model.relations.filter((r) => r.from !== removed && r.to !== removed)
  }
  const removedRels = before - model.relations.length
  const label = removed || '未命名对象'
  MessagePlugin.success(
    removedRels ? `已删除对象「${label}」，同时移除 ${removedRels} 条关联关系` : `已删除对象「${label}」`,
  )
}

const addAttribute = (obj: CompileObjectSchema) => {
  if (readonly.value) return
  if (!obj.attributes) obj.attributes = []
  const next: CompileAttributeSchema = {
    name: `attr${obj.attributes.length + 1}`,
    label: '',
    type: 'string',
    required: false,
  }
  obj.attributes.push(next)
}

const removeAttribute = (obj: CompileObjectSchema, index: number) => {
  if (readonly.value) return
  obj.attributes?.splice(index, 1)
}

const addRelation = () => {
  if (readonly.value) return
  if (!model.objects.length) {
    MessagePlugin.warning('请先新增对象，再添加关系')
    return
  }
  const first = model.objects[0]?.name || ''
  model.relations.push({
    name: `relation${model.relations.length + 1}`,
    label: '',
    from: first,
    to: first,
    cardinality: 'many_to_one',
  })
}

const removeRelation = (index: number) => {
  if (readonly.value) return
  model.relations.splice(index, 1)
}

// 校验口径与现有 SchemaEditor 对齐，并补充属性 name 非空校验
const validate = () => {
  const names = new Set<string>()
  for (const obj of model.objects) {
    const name = String(obj.name || '').trim()
    if (!name) {
      MessagePlugin.warning('对象 name 不能为空')
      return false
    }
    if (names.has(name)) {
      MessagePlugin.warning(`对象 name 重复：${name}`)
      return false
    }
    names.add(name)
    for (const attr of obj.attributes || []) {
      if (!String(attr.name || '').trim()) {
        MessagePlugin.warning(`对象「${obj.label || name}」存在空的属性 name`)
        return false
      }
    }
  }
  for (const rel of model.relations) {
    if (!names.has(rel.from) || !names.has(rel.to)) {
      MessagePlugin.warning(`关系 ${rel.name} 的 from / to 必须引用已存在的对象`)
      return false
    }
  }
  return true
}

const payload = (): CompileSchema => JSON.parse(JSON.stringify(model))

// 导入 Schema 文件（JSON / YAML），回填后由用户确认保存草稿
const onImportSchema = async (event: Event) => {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || readonly.value) return
  try {
    const text = await file.text()
    const parsed: any =
      file.name.toLowerCase().endsWith('.json') || text.trim().startsWith('{')
        ? JSON.parse(text)
        : yamlLoad(text)
    if (!parsed || typeof parsed !== 'object' || !Array.isArray(parsed.objects)) {
      MessagePlugin.warning('Schema 文件需包含 objects 数组')
      return
    }
    const next = normalizeSchema(parsed)
    model.objects = next.objects
    model.relations = next.relations
    MessagePlugin.success(
      `已导入 Schema（${model.objects.length} 个对象 / ${model.relations.length} 条关系），请检查后保存草稿`,
    )
  } catch (e: any) {
    MessagePlugin.error(e?.message || 'Schema 文件解析失败')
  }
}

const save = () => {
  if (readonly.value) return
  if (!validate()) return
  emit('save', payload())
}

const publish = () => {
  if (readonly.value) return
  if (!validate()) return
  emit('publish', payload())
}
</script>

<template>
  <div class="panel schema-editor" :class="{ 'is-readonly': readonly }">
    <div class="panel__head">
      <div>
        <div class="panel__eyebrow">Step 03 · Schema Review</div>
        <div class="panel__title">
          本体 Schema 审阅
          <small>{{ asset.name }} · {{ statusLabel }} v{{ asset.current_version }}</small>
        </div>
        <div class="panel__sub">
          审阅 AI 生成的本体草稿：可对对象、属性、关系做新增 / 修改 / 删除；发布后将自动创建 / 更新实例资产并触发构建。
        </div>
      </div>
      <div class="panel__acts">
        <label v-if="!readonly" class="btn btn--sm btn--ghost file-btn">
          导入 Schema 文件
          <input type="file" accept=".json,.yaml,.yml" @change="onImportSchema" />
        </label>
        <button class="btn btn--sm btn--ghost" type="button" @click="emit('revisions')">修订历史</button>
        <button class="btn btn--sm" type="button" @click="emit('export-yaml')">导出 YAML</button>
        <button v-if="!readonly" class="btn btn--sm" type="button" @click="save">保存草稿</button>
        <button v-if="!readonly" class="btn btn--sm btn--pri" type="button" @click="publish">发布并构建</button>
        <button
          v-if="!props.readonly && isPublished"
          class="btn btn--sm btn--moss"
          type="button"
          @click="emit('offline')"
        >
          下线后编辑
        </button>
      </div>
    </div>
    <div v-if="isPublished && !props.readonly" class="schema-readonly-hint">当前 Schema 已发布，需先下线后才能编辑。</div>

    <div class="schema-bar">
      <span :class="statusPillClass"><i></i>{{ statusLabel }}</span>
      <span class="chip">对象 <b>{{ model.objects.length }}</b></span>
      <span class="chip">属性 <b>{{ attrTotal }}</b></span>
      <span class="chip">关系 <b>{{ model.relations.length }}</b></span>
      <small v-if="asset.published_at" class="notes-k">发布于 {{ formatDateTime(asset.published_at) }}</small>
      <span class="spacer"></span>
      <button v-if="!readonly" class="btn btn--sm btn--moss" type="button" @click="addObject">＋ 新增对象</button>
      <button v-if="!readonly" class="btn btn--sm btn--moss" type="button" @click="addRelation">＋ 新增关系</button>
    </div>

    <div class="sub-block" style="margin-top: 2px; padding-top: 10px">
      <div class="notes-k">Object Types · 对象类型（{{ model.objects.length }}）</div>
      <div class="obj-list">
        <div v-for="(obj, objIndex) in model.objects" :key="objIndex" class="obj">
          <div class="obj__head">
            <input
              v-model="obj.label"
              class="field field--sm obj__label-in"
              placeholder="展示名（如：产品）"
              aria-label="对象展示名"
              :disabled="readonly"
            />
            <input
              v-model="obj.name"
              class="field field--sm obj__name-in"
              placeholder="对象 name（如：Product）"
              aria-label="对象 name"
              :disabled="readonly"
            />
            <span class="obj__attr-count">{{ obj.attributes?.length || 0 }} 个属性</span>
            <button v-if="!readonly" class="btn btn--sm btn--danger" type="button" @click="removeObject(objIndex)">删除对象</button>
          </div>
          <input
            v-model="obj.description"
            class="field field--sm obj__desc"
            placeholder="对象说明（可选）"
            aria-label="对象说明"
            :disabled="readonly"
          />
          <div class="attrs">
            <div class="attrs__head">
              <span class="notes-k">Attributes · 属性（{{ obj.attributes?.length || 0 }}）</span>
              <button v-if="!readonly" class="btn btn--sm" type="button" @click="addAttribute(obj)">＋ 新增属性</button>
            </div>
            <div v-for="(attr, attrIndex) in obj.attributes || []" :key="attrIndex" class="attr-row">
              <input v-model="attr.name" class="field field--sm" placeholder="属性 name" aria-label="属性 name" :disabled="readonly" />
              <input v-model="attr.label" class="field field--sm" placeholder="展示名" aria-label="属性展示名" :disabled="readonly" />
              <select v-model="attr.type" class="field field--sm" aria-label="属性类型" :disabled="readonly">
                <option v-for="type in ATTR_TYPES" :key="type" :value="type">{{ type }}</option>
              </select>
              <label class="attr-req">
                <input v-model="attr.required" type="checkbox" :disabled="readonly" /> 必填
              </label>
              <button v-if="!readonly" class="btn btn--sm btn--danger" type="button" @click="removeAttribute(obj, attrIndex)">删除</button>
            </div>
            <div v-if="!obj.attributes || obj.attributes.length === 0" class="empty-inline">暂无属性，点击「新增属性」添加</div>
          </div>
        </div>
        <div v-if="model.objects.length === 0" class="empty-inline">暂无对象类型，点击上方「＋ 新增对象」开始</div>
      </div>
    </div>

    <div class="sub-block">
      <div class="notes-k">Relation Types · 关系类型（{{ model.relations.length }}）</div>
      <div class="rel-list">
        <div v-for="(rel, relIndex) in model.relations" :key="relIndex" class="rel-row">
          <input v-model="rel.name" class="field field--sm" placeholder="关系 name" aria-label="关系 name" :disabled="readonly" />
          <input v-model="rel.label" class="field field--sm" placeholder="展示名" aria-label="关系展示名" :disabled="readonly" />
          <select v-model="rel.from" class="field field--sm" aria-label="关系起点对象" :disabled="readonly">
            <option v-for="obj in model.objects" :key="obj.name" :value="obj.name">
              {{ obj.label ? `${obj.label} (${obj.name || '未命名'})` : obj.name || '未命名对象' }}
            </option>
          </select>
          <span class="rel-arrow">→</span>
          <select v-model="rel.to" class="field field--sm" aria-label="关系终点对象" :disabled="readonly">
            <option v-for="obj in model.objects" :key="obj.name" :value="obj.name">
              {{ obj.label ? `${obj.label} (${obj.name || '未命名'})` : obj.name || '未命名对象' }}
            </option>
          </select>
          <button v-if="!readonly" class="btn btn--sm btn--danger" type="button" @click="removeRelation(relIndex)">删除</button>
        </div>
        <div v-if="model.relations.length === 0" class="empty-inline">暂无关系类型，点击上方「＋ 新增关系」开始</div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.file-btn input {
  display: none;
}
</style>
