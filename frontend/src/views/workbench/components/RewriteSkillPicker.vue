<template>
  <!-- AI 改写前的技能选择：技能只提供文风与结构参考，不执行脚本 -->
  <div class="rsp" role="dialog" :aria-label="t('workbench.pageAi.rewrite.title')">
    <header class="rsp-head">
      <b>{{ t('workbench.pageAi.rewrite.title') }}</b>
      <button type="button" :aria-label="t('workbench.pageAi.rewrite.cancel')" @click="emit('cancel')">
        <t-icon name="close" size="12px" />
      </button>
    </header>

    <p class="rsp-hint">{{ t('workbench.pageAi.rewrite.hint') }}</p>

    <p v-if="loading" class="rsp-note">{{ t('workbench.pageAi.rewrite.loading') }}</p>
    <div v-else class="rsp-list">
      <label v-for="skill in skills" :key="skill.name" class="rsp-item">
        <input
          type="checkbox"
          :checked="draft.includes(skill.name)"
          @change="toggle(skill.name)"
        />
        <span class="rsp-text">
          <span class="rsp-name">{{ skill.name }}</span>
          <span v-if="skill.description" class="rsp-desc">{{ skill.description }}</span>
        </span>
      </label>
    </div>

    <footer class="rsp-foot">
      <button type="button" class="rsp-clear" :disabled="loading || draft.length === 0" @click="draft = []">
        {{ t('workbench.pageAi.rewrite.none') }}
      </button>
      <span class="spacer" />
      <button type="button" class="rsp-go" :disabled="loading" @click="emit('confirm', [...draft])">
        {{ t('workbench.pageAi.rewrite.confirm') }}
      </button>
    </footer>
  </div>
</template>

<script setup lang="ts">
/**
 * 改写风格的技能选择面板。
 *
 * 只负责「选哪些技能」，不关心技能从哪来、选中后怎么发请求：
 * 技能清单由父组件按当前智能体拉取，确认后回调带出技能名。
 * 面板的默认勾选来自「按智能体记住的上次选择」。
 */
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

const props = defineProps<{
  /** 当前智能体可用的技能 */
  skills: Array<{ name: string; description?: string }>
  /** 默认勾选（上次为这个智能体选的技能） */
  selected: string[]
  loading?: boolean
}>()

const emit = defineEmits<{
  confirm: [skillNames: string[]]
  cancel: []
}>()

const { t } = useI18n()
const draft = ref<string[]>([...props.selected])

/** 技能清单换了一批（例如切换智能体）就重新对齐勾选，避免勾到不存在的名字。 */
watch(
  () => [props.selected, props.skills] as const,
  () => {
    const available = new Set(props.skills.map((skill) => skill.name))
    draft.value = props.selected.filter((name) => available.has(name))
  },
  { deep: true },
)

function toggle(name: string) {
  draft.value = draft.value.includes(name)
    ? draft.value.filter((item) => item !== name)
    : [...draft.value, name]
}
</script>

<style lang="less" scoped>
.rsp {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-1);
  max-height: 320px;
  padding: var(--app-space-2);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
  box-shadow: var(--td-shadow-2);
}

.rsp-head {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);

  b {
    flex: 1;
    font-size: var(--app-text-sm);
    font-weight: 600;
    color: var(--td-text-color-primary);
  }

  button {
    display: grid;
    place-items: center;
    width: 20px;
    height: 20px;
    border-radius: var(--app-radius-xs);
    color: var(--td-text-color-placeholder);

    &:hover {
      background: var(--td-bg-color-container-hover);
    }
  }
}

.rsp-hint,
.rsp-note {
  margin: 0;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.rsp-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.rsp-item {
  display: flex;
  align-items: flex-start;
  gap: var(--app-space-1);
  padding: 4px var(--app-space-1);
  border-radius: var(--app-radius-xs);
  cursor: pointer;

  &:hover {
    background: var(--td-brand-color-1);
  }

  input {
    margin-top: 2px;
  }
}

.rsp-text {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.rsp-name {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-primary);
  word-break: break-word;
}

.rsp-desc {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
  word-break: break-word;
}

.rsp-foot {
  display: flex;
  align-items: center;
  gap: var(--app-space-1);
  padding-top: var(--app-space-1);
  border-top: 1px solid var(--td-component-stroke);
}

.rsp-clear,
.rsp-go {
  padding: 2px var(--app-space-2);
  border-radius: var(--app-radius-xs);
  font-size: var(--app-text-2xs);
}

.rsp-clear {
  color: var(--td-text-color-secondary);

  &:hover:not(:disabled) {
    background: var(--td-bg-color-container-hover);
  }

  &:disabled {
    opacity: 0.45;
    cursor: default;
  }
}

.rsp-go {
  background: var(--td-brand-color);
  color: var(--td-text-color-anti);
}

.spacer {
  flex: 1;
}
</style>
