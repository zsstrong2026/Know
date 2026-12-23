<template>
  <!-- 新建事项弹窗：按 docs/design/workbench-todo-redesign-v1.html 的 .sheet-mask 实现 -->
  <div v-if="open" class="nt-mask" @click.self="close">
    <div class="nt-sheet" role="dialog" aria-modal="true" aria-labelledby="nt-heading">
      <div class="nt-head">
        <span class="nt-pulse" />
        <span id="nt-heading" class="nt-eyebrow">TO-DO · 新建事项</span>
        <button class="nt-x" type="button" aria-label="关闭" @click="close">
          <t-icon name="close" size="13px" />
        </button>
      </div>

      <div class="nt-body">
        <!-- 标题：必填，衬线大字，空值提交时字段底线转红 -->
        <div class="nt-fld" :class="{ 'is-err': titleError }">
          <label class="nt-k" for="nt-title">标题 <span class="req">*</span></label>
          <input
            id="nt-title"
            ref="titleRef"
            v-model="title"
            class="nt-title"
            type="text"
            placeholder="要做什么？一句话写清楚"
            autocomplete="off"
            @input="titleError = false"
            @keydown.enter.prevent="submit"
          />
        </div>

        <!-- 备注：选填，存进事项表的备注列 -->
        <div class="nt-fld">
          <label class="nt-k" for="nt-note">备注</label>
          <textarea
            id="nt-note"
            v-model="note"
            class="nt-note"
            placeholder="补充上下文，稍后自己看得懂就行"
            @keydown.ctrl.enter.prevent="submit"
            @keydown.meta.enter.prevent="submit"
          />
        </div>

        <!-- 时间：两颗日期胶囊；用 TDesign 日期面板替换浏览器原生控件，选中色与纸感一致 -->
        <div class="nt-fld">
          <span class="nt-k">时间</span>
          <div class="nt-daterow">
            <label class="nt-date">
              <span class="nt-date-k">开始</span>
              <t-date-picker
                v-model="startIso"
                class="nt-date-picker"
                value-type="YYYY-MM-DD"
                format="YYYY.MM.DD"
                :clearable="false"
                :allow-input="false"
                placeholder="未设置"
              />
              <t-icon name="calendar" size="13px" />
            </label>
            <span class="nt-date-sep">→</span>
            <label class="nt-date">
              <span class="nt-date-k">截止</span>
              <t-date-picker
                v-model="dueIso"
                class="nt-date-picker"
                value-type="YYYY-MM-DD"
                format="YYYY.MM.DD"
                :clearable="false"
                :allow-input="false"
                :disable-date="startIso ? { before: startIso } : undefined"
                placeholder="未设置"
              />
              <t-icon name="calendar" size="13px" />
            </label>
          </div>
        </div>

        <!-- 优先级：与事项库一致，P0 紧急（红）/ P1 重要（橙）/ P2 常规（灰），默认 P1 -->
        <div class="nt-fld">
          <span class="nt-k">优先级</span>
          <div class="nt-opts">
            <button
              v-for="item in PRIORITIES"
              :key="item.value"
              type="button"
              class="nt-opt"
              :class="[`is-${item.value.toLowerCase()}`, { 'is-on': priority === item.value }]"
              :aria-pressed="priority === item.value"
              @click="priority = item.value"
            >
              {{ item.label }}
            </button>
          </div>
        </div>
      </div>

      <div class="nt-foot">
        <span class="nt-hint">Ctrl / ⌘ + ↵ 提交 · Esc 取消</span>
        <!-- 勾选后点创建不清空表单，直接进入下一条 -->
        <label class="nt-continue">
          <input v-model="continueNext" type="checkbox" />
          <span class="nt-box" :class="{ 'is-on': continueNext }">
            <t-icon v-if="continueNext" name="check" size="10px" />
          </span>
          继续新建下一个
        </label>
        <button class="nt-act" type="button" @click="close">取消</button>
        <button class="nt-act is-main" type="button" :disabled="submitting" @click="submit">
          {{ submitting ? '创建中…' : '创建' }}
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
/**
 * 新建事项弹窗。
 *
 * 表单字段与设计稿一致：标题（必填）/ 备注 / 起止时间 / 优先级。
 * 写入由宿主提供的 create 回调完成（复用同一个 dataSource），
 * 勾选「继续新建下一个」时创建成功后保留弹窗并清空标题与备注，方便连续录入。
 */
import { nextTick, onBeforeUnmount, ref, watch } from 'vue'

const props = defineProps<{
  open: boolean
  /** 从日历格打开时带上的默认截止日 */
  defaultDue?: string
  /** 返回 true 表示写入成功；false 时保持弹窗内容不动 */
  create: (input: {
    title: string
    note?: string
    startIso?: string
    dueIso?: string
    priority?: string
  }) => boolean | Promise<boolean>
}>()

const emit = defineEmits<{ close: [] }>()

const PRIORITIES = [
  { value: 'P0', label: 'P0 紧急' },
  { value: 'P1', label: 'P1 重要' },
  { value: 'P2', label: 'P2 常规' },
] as const

const title = ref('')
const note = ref('')
const startIso = ref('')
const dueIso = ref('')
const priority = ref<'P0' | 'P1' | 'P2'>('P1')
const continueNext = ref(false)
const titleError = ref(false)
const submitting = ref(false)
const titleRef = ref<HTMLInputElement | null>(null)

function resetKeepContext() {
  title.value = ''
  note.value = ''
  titleError.value = false
}

function resetAll() {
  resetKeepContext()
  startIso.value = ''
  dueIso.value = props.defaultDue ?? ''
  priority.value = 'P1'
  continueNext.value = false
}

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return
    resetAll()
    void nextTick(() => titleRef.value?.focus())
  },
  { immediate: true },
)

function close() {
  if (submitting.value) return
  emit('close')
}

async function submit() {
  if (submitting.value) return
  const value = title.value.trim()
  if (!value) {
    titleError.value = true
    titleRef.value?.focus()
    return
  }
  submitting.value = true
  try {
    const ok = await props.create({
      title: value,
      note: note.value.trim() || undefined,
      startIso: startIso.value || undefined,
      dueIso: dueIso.value || undefined,
      priority: priority.value,
    })
    if (!ok) return
    if (continueNext.value) {
      // 保留日期与优先级，只清标题与备注，接着录下一条
      resetKeepContext()
      await nextTick()
      titleRef.value?.focus()
    } else {
      emit('close')
    }
  } finally {
    submitting.value = false
  }
}

/** Esc 关闭：弹窗打开时才挂监听，关闭后立即摘掉 */
function onKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape') {
    event.preventDefault()
    close()
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) window.addEventListener('keydown', onKeydown)
    else window.removeEventListener('keydown', onKeydown)
  },
  { immediate: true },
)

onBeforeUnmount(() => window.removeEventListener('keydown', onKeydown))
</script>

<style lang="less" scoped>
/* 遮罩：压暗 + 轻微模糊，弹窗垂直居中 */
.nt-mask {
  position: fixed;
  inset: 0;
  z-index: 60;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: var(--app-space-5);
  background: rgba(22, 29, 24, 0.32);
  backdrop-filter: blur(3px);
}

/* 面板：540 上限，矮屏时正文内部滚动、底部按钮常驻 */
.nt-sheet {
  width: 100%;
  max-width: 540px;
  max-height: calc(100vh - 48px);
  display: flex;
  flex-direction: column;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-xl);
  background: var(--sop-card);
  box-shadow: 0 40px 80px -40px rgba(22, 29, 24, 0.55), 0 2px 6px rgba(22, 29, 24, 0.06);
  overflow: hidden;
}

.nt-head {
  flex: none;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: 13px 16px;
  border-bottom: 1px solid var(--sop-line);
}

.nt-pulse {
  width: 5px;
  height: 5px;
  border-radius: var(--app-radius-pill);
  background: var(--sop-moss-bright);
}

.nt-eyebrow {
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.16em;
  color: var(--sop-muted);
}

.nt-x {
  margin-left: auto;
  width: 22px;
  height: 22px;
  display: grid;
  place-items: center;
  border-radius: var(--app-radius-xs);
  color: var(--sop-muted);
  cursor: pointer;

  &:hover {
    background: var(--sop-surface-soft);
    color: var(--sop-ink);
  }
}

.nt-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 2px 16px 0;
}

/* 字段行：极细分隔线，聚焦时标签转苔绿 */
.nt-fld {
  padding: 13px 0;
  border-bottom: 1px solid var(--sop-line);

  &:last-child {
    border-bottom: 0;
  }

  &:focus-within .nt-k {
    color: var(--sop-moss);
  }

  &.is-err {
    border-bottom-color: color-mix(in srgb, var(--sop-red) 55%, transparent);

    .nt-k {
      color: var(--sop-red);
    }
  }
}

.nt-k {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-bottom: var(--app-space-2);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.14em;
  color: var(--sop-muted);

  .req {
    color: var(--sop-red);
  }
}

.nt-title,
.nt-note {
  width: 100%;
  border: 0;
  outline: 0;
  background: transparent;
  color: var(--sop-ink);
  resize: none;

  &::placeholder {
    color: var(--sop-line-2);
    font-family: var(--app-font-family);
    font-weight: 400;
    letter-spacing: 0;
  }
}

.nt-title {
  height: 26px;
  font-family: var(--sop-serif);
  font-size: var(--app-text-xl);
  font-weight: 600;
  letter-spacing: 0.02em;
}

.nt-note {
  height: 48px;
  font-size: var(--app-text-sm);
  line-height: 1.65;
}

.nt-daterow {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

/* 起止日期：自绘胶囊 + 透明原生 input 覆盖，点哪都能唤起面板 */
.nt-date {
  position: relative;
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  height: 34px;
  padding: 0 10px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-md);
  background: var(--sop-card);
  cursor: pointer;
  transition: border-color var(--app-motion-fast) ease, background var(--app-motion-fast) ease;

  &:hover {
    border-color: var(--sop-line-2);
    background: var(--sop-surface-soft);
  }

  &:focus-within {
    border-color: color-mix(in srgb, var(--sop-moss) 42%, transparent);
    background: var(--sop-card);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--sop-moss) 8%, transparent);
  }

  > .t-icon {
    flex: none;
    color: var(--sop-muted);
  }
}

/* 日期选择器本体：去掉 TDesign 自带边框/底色/图标，只留可点的文字 */
.nt-date-picker {
  flex: 1;
  min-width: 0;

  :deep(.t-input) {
    height: 22px;
    padding: 0;
    border: 0;
    background: transparent;
    box-shadow: none;

    &:hover {
      background: transparent;
    }
  }

  :deep(.t-input__inner) {
    font-family: var(--sop-mono);
    font-size: var(--app-text-xs);
    letter-spacing: 0.02em;
    color: var(--sop-ink);
    font-variant-numeric: tabular-nums;
    text-align: left;

    &::placeholder {
      color: var(--sop-line-2);
    }
  }

  /* 图标由外层自绘，TDesign 的前后缀都不显示 */
  :deep(.t-input__prefix),
  :deep(.t-input__suffix) {
    display: none;
  }
}

.nt-date-k {
  flex: none;
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

.nt-date-sep {
  font-family: var(--sop-mono);
  font-size: var(--app-text-xs);
  color: var(--sop-line-2);
}

.nt-opts {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.nt-opt {
  height: 26px;
  padding: 0 10px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-sm);
  background: var(--sop-card);
  font-size: var(--app-text-xs);
  color: var(--sop-ink-2);
  cursor: pointer;
  transition: border-color var(--app-motion-fast) ease, color var(--app-motion-fast) ease;

  &:hover {
    border-color: var(--sop-line-2);
    color: var(--sop-ink);
  }

  &.is-on {
    border-color: color-mix(in srgb, var(--sop-moss) 40%, transparent);
    background: var(--sop-moss-tint);
    color: var(--sop-moss);
    font-weight: 500;
  }

  &.is-p0.is-on {
    border-color: color-mix(in srgb, var(--sop-red) 35%, transparent);
    background: var(--sop-red-bg);
    color: var(--sop-red);
  }

  &.is-p1.is-on {
    border-color: color-mix(in srgb, var(--sop-amber) 35%, transparent);
    background: var(--sop-amber-bg);
    color: var(--sop-amber);
  }

  &.is-p2.is-on {
    border-color: color-mix(in srgb, var(--sop-muted) 35%, transparent);
    background: var(--sop-surface-mute);
    color: var(--sop-muted);
  }
}

.nt-foot {
  flex: none;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: 12px 16px;
  border-top: 1px solid var(--sop-line);
  background: var(--sop-surface-soft);
}

.nt-hint {
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.04em;
  color: var(--sop-muted);
}

/* 「继续新建下一个」：自绘方框，勾选后显示对勾 */
.nt-continue {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  margin-left: auto;
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
  cursor: pointer;
  user-select: none;

  input {
    position: absolute;
    opacity: 0;
    pointer-events: none;
  }

  &:hover {
    color: var(--sop-ink-2);
  }
}

.nt-box {
  width: 13px;
  height: 13px;
  display: grid;
  place-items: center;
  border: 1px solid var(--sop-line-2);
  border-radius: 3px;
  background: var(--sop-card);
  color: #fff;

  &.is-on {
    border-color: var(--sop-moss);
    background: var(--sop-moss);
  }
}

.nt-act {
  height: 30px;
  padding: 0 13px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-md);
  background: var(--sop-card);
  font-size: var(--app-text-xs);
  color: var(--sop-ink-2);
  cursor: pointer;
  transition: border-color var(--app-motion-fast) ease, color var(--app-motion-fast) ease;

  &:hover {
    border-color: var(--sop-line-2);
    color: var(--sop-ink);
  }

  &.is-main {
    border-color: var(--sop-moss);
    background: var(--sop-moss);
    color: #fff;

    &:hover {
      border-color: var(--sop-moss-bright);
      background: var(--sop-moss-bright);
    }
  }

  &:disabled {
    opacity: 0.6;
    pointer-events: none;
  }
}

@media (max-width: 620px) {
  .nt-foot {
    flex-wrap: wrap;
  }

  .nt-continue {
    margin-left: 0;
    width: 100%;
    order: 2;
  }

  .nt-act {
    order: 3;
    margin-left: auto;
  }
}
</style>
