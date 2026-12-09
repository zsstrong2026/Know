<template>
  <!-- 识别事项：AI 识别 / 归档候选 / 正文待办 的候选 → 预览勾选（可编辑）→ 确认后同步到「事项」库 -->
  <t-dialog
    :visible="visible"
    :header="dialogTitle"
    width="640px"
    :confirm-btn="t('workbench.collect.confirm')"
    :cancel-btn="t('workbench.collect.cancel')"
    :confirm-disabled="!canConfirm"
    :confirm-loading="loading"
    @confirm="onConfirm"
    @cancel="close"
    @close="close"
  >
    <div class="collect">
      <p class="collect-hint">{{ loading ? t('workbench.collect.recognizing') : hint }}</p>

      <p v-if="!loading && rows.length === 0" class="collect-empty">{{ emptyText }}</p>

      <template v-else>
        <div class="collect-head">
          <span>
            {{ t('workbench.collect.count', { selected: selectedCount, total: rows.length }) }}
          </span>
          <div class="collect-head-actions">
            <t-button v-if="allowIgnore" variant="text" size="small" @click="onIgnoreAll">
              {{ t('workbench.candidates.ignoreAll') }}
            </t-button>
            <t-button variant="text" size="small" @click="selectAll(true)">
              {{ t('workbench.collect.selectAll') }}
            </t-button>
            <t-button variant="text" size="small" @click="selectAll(false)">
              {{ t('workbench.collect.selectNone') }}
            </t-button>
          </div>
        </div>

        <div class="collect-body">
          <section v-for="group in groups" :key="group.key" class="collect-group">
            <!-- 归档候选按来源文档分组：用户能一眼看出这条安排出自哪篇文档 -->
            <p v-if="group.title" class="collect-group-title">
              {{ group.title }}
              <span>{{ t('workbench.candidates.groupCount', { count: group.count }) }}</span>
            </p>
            <ul class="collect-list">
              <li
                v-for="entry in group.rows"
                :key="entry.index"
                :class="{ 'is-off': !checked[entry.index] }"
              >
                <label class="collect-row">
                  <t-checkbox v-model="checked[entry.index]" />
                  <!-- 标题就地可改：AI 给出的措辞常常需要用户润色后才入库；
                       IM 待办候选写的是服务端补丁，标题只读，避免「改了不生效」的误解 -->
                  <input
                    v-if="!readonlyTitle"
                    v-model="rows[entry.index].title"
                    class="collect-title"
                    :aria-label="t('workbench.collect.titleField')"
                  />
                  <span v-else class="collect-title-text">{{ entry.row.title }}</span>
                </label>
                <div class="collect-meta">
                  <!-- 归档候选允许就地改截止日：格式不合法时确认阶段会清空该字段 -->
                  <input
                    v-if="editableDue"
                    v-model="rows[entry.index].due"
                    class="collect-due"
                    :aria-label="t('workbench.database.columns.date')"
                    :placeholder="t('workbench.candidates.duePlaceholder')"
                  />
                  <span v-else-if="entry.row.due" class="collect-chip">
                    {{ t('workbench.database.columns.date') }} {{ entry.row.due }}
                  </span>
                  <span v-if="entry.row.owner" class="collect-chip">{{ entry.row.owner }}</span>
                  <span v-if="entry.row.priority" class="collect-chip">{{ entry.row.priority }}</span>
                  <t-button
                    v-if="allowIgnore"
                    class="collect-ignore"
                    variant="text"
                    size="small"
                    @click.prevent="onIgnore(entry.row)"
                  >
                    {{ t('workbench.candidates.ignore') }}
                  </t-button>
                </div>
                <p v-if="entry.row.evidence" class="collect-evidence">{{ entry.row.evidence }}</p>
              </li>
            </ul>
          </section>
        </div>
      </template>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
/**
 * 识别事项预览弹窗。
 *
 * 责任边界：只做「展示 + 勾选 + 编辑标题/截止日 + 确认/忽略」，不写编辑器、不写事项库。
 * 候选来源可以是 AI 抽取、归档候选池，也可以是正文待办规则路径；写入由所属页面负责。
 */
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ItemCandidate } from '@/workbench/ai/item-candidates'

const props = defineProps<{
  visible: boolean
  /** 待确认的候选，按出现顺序排列；打开时复制一份供就地编辑 */
  candidates: ItemCandidate[]
  /** AI 正在识别：展示进度文案并禁用确认 */
  loading?: boolean
  /** 候选来源：决定提示语与空态文案 */
  origin?: 'ai' | 'archive' | 'todo'
  /** 按来源文档分组展示（归档候选池） */
  grouped?: boolean
  /** 允许就地编辑截止日 */
  editableDue?: boolean
  /** 允许逐条 / 全部忽略（归档候选池） */
  allowIgnore?: boolean
  /** 覆盖默认标题（IM 待办候选复用本组件但标题语义不同） */
  title?: string
  /** 覆盖默认提示语 */
  hint?: string
  /** 标题只读：候选写入的是服务端补丁，就地改标题不会生效 */
  readonlyTitle?: boolean
}>()

const emit = defineEmits<{
  'update:visible': [value: boolean]
  confirm: [candidates: ItemCandidate[]]
  ignore: [candidate: ItemCandidate]
  'ignore-all': []
}>()

const { t } = useI18n()

/** 可编辑副本：直接改 props 会污染调用方状态 */
const rows = ref<ItemCandidate[]>([])
/** 与 rows 同下标的勾选状态；每次打开默认全选 */
const checked = ref<boolean[]>([])

const hint = computed(() => {
  if (props.hint) return props.hint
  if (props.origin === 'todo') return t('workbench.collect.hintTodo')
  if (props.origin === 'archive') {
    return props.loading ? t('workbench.candidates.applying') : t('workbench.candidates.hint')
  }
  return t('workbench.collect.hint')
})

const dialogTitle = computed(() => {
  if (props.title) return props.title
  return props.origin === 'archive'
    ? t('workbench.candidates.dialogTitle')
    : t('workbench.collect.title')
})

const emptyText = computed(() =>
  props.origin === 'todo' ? t('workbench.collect.empty') : t('workbench.collect.emptyAi'),
)

/** 分组视图：未开启分组时退化为单个无标题分组，保持旧调用方的渲染结果。 */
const groups = computed(() => {
  const list = rows.value.map((row, index) => ({ row, index }))
  if (!props.grouped) {
    return [{ key: 'all', title: '', count: list.length, rows: list }]
  }
  const buckets = new Map<
    string,
    { key: string; title: string; count: number; rows: typeof list }
  >()
  for (const entry of list) {
    const key = entry.row.sourceId || entry.row.sourceTitle || 'unknown'
    const bucket = buckets.get(key) ?? {
      key,
      title: entry.row.sourceTitle ?? '',
      count: 0,
      rows: [],
    }
    bucket.rows.push(entry)
    bucket.count += 1
    buckets.set(key, bucket)
  }
  return [...buckets.values()]
})

watch(
  () => [props.visible, props.candidates] as const,
  ([open]) => {
    if (!open) return
    rows.value = props.candidates.map((candidate) => ({ ...candidate }))
    checked.value = rows.value.map(() => true)
  },
  { immediate: true, deep: true },
)

const selectedCount = computed(() => checked.value.filter(Boolean).length)
const canConfirm = computed(
  () => !props.loading && rows.value.length > 0 && selectedCount.value > 0,
)

function selectAll(value: boolean) {
  checked.value = rows.value.map(() => value)
}

function close() {
  emit('update:visible', false)
}

/** 截止日只接受 YYYY-MM-DD；用户输入其它写法时清空，不把脏值写进日期列。 */
function normalizeDue(value: string | undefined): string {
  const text = (value ?? '').trim()
  if (!/^\d{4}-\d{2}-\d{2}$/.test(text)) return ''
  const month = Number(text.slice(5, 7))
  const day = Number(text.slice(8, 10))
  if (month < 1 || month > 12 || day < 1 || day > 31) return ''
  return text
}

function onConfirm() {
  const picked = rows.value
    .filter((row, index) => checked.value[index] && row.title.trim())
    .map((row) => ({ ...row, title: row.title.trim(), due: normalizeDue(row.due) }))
  if (picked.length === 0) return
  emit('confirm', picked)
}

function onIgnore(candidate: ItemCandidate) {
  emit('ignore', { ...candidate })
}

function onIgnoreAll() {
  emit('ignore-all')
}
</script>

<style lang="less" scoped>
.collect {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
}

.collect-hint,
.collect-empty {
  margin: 0;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.collect-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.collect-head-actions {
  display: flex;
  align-items: center;
  gap: var(--app-space-1);
}

.collect-body {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  max-height: 420px;
  overflow-y: auto;
}

.collect-group-title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin: 0 0 var(--app-space-1);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-2xs);
  font-weight: 600;
}

.collect-group-title span {
  font-weight: 400;
  color: var(--td-text-color-placeholder);
}

.collect-list {
  margin: 0;
  padding: 0;
  overflow: hidden;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  list-style: none;
}

.collect-list li {
  padding: var(--app-space-2) var(--app-space-3);
}

.collect-list li + li {
  border-top: 1px solid var(--td-component-stroke);
}

.collect-list li.is-off {
  background: var(--td-bg-color-secondarycontainer);
}

.collect-row {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  cursor: pointer;
}

.collect-title {
  flex: 1;
  min-width: 0;
  padding: 2px 4px;
  border: 1px solid transparent;
  border-radius: var(--app-radius-xs);
  background: transparent;
  color: var(--td-text-color-primary);
  font-size: var(--app-text-sm);
  font-family: inherit;

  &:hover,
  &:focus {
    border-color: var(--td-component-stroke);
    background: var(--td-bg-color-container);
    outline: none;
  }
}

/* 只读标题：与行内输入同样字号，但不显示可编辑的边框与悬停反馈 */
.collect-title-text {
  flex: 1;
  min-width: 0;
  color: var(--td-text-color-primary);
  font-size: var(--app-text-sm);
  word-break: break-word;
}

.collect-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--app-space-1);
  margin: 4px 0 0 26px;
}

.collect-chip {
  padding: 0 6px;
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-2xs);
  line-height: 18px;
}

.collect-due {
  width: 118px;
  padding: 2px 6px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-xs);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-primary);
  font-size: var(--app-text-2xs);
  font-family: inherit;

  &:focus {
    border-color: var(--td-brand-color);
    outline: none;
  }
}

.collect-ignore {
  margin-left: auto;
}

.collect-evidence {
  margin: 4px 0 0 26px;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-2xs);
  line-height: 1.5;
  word-break: break-word;
}
</style>
