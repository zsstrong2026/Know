<template>
  <!-- 发布范围选择：项目级仅当前项目可用，全局级在当前租户所有项目可用 -->
  <t-dialog
    v-if="visible"
    :visible="true"
    width="520px"
    placement="center"
    :header="t('sop.tpl.publishScopeTitle', { name: templateName })"
    :confirm-btn="t('sop.tpl.publish')"
    :cancel-btn="t('common.cancel')"
    :confirm-loading="publishing"
    :close-on-overlay-click="!publishing"
    @confirm="onConfirm"
    @cancel="close"
    @close="close"
  >
    <div class="spd">
      <p class="spd-label">{{ t('sop.tpl.publishScopeLabel') }}</p>
      <div class="spd-options" role="radiogroup" :aria-label="t('sop.tpl.publishScopeLabel')">
        <label
          class="spd-option"
          :class="{ 'is-active': picked === 'project', 'is-disabled': !canProject || publishing }"
        >
          <input
            v-model="picked"
            class="spd-input"
            type="radio"
            name="sop-publish-scope"
            value="project"
            :disabled="!canProject || publishing"
          />
          <span class="spd-radio" aria-hidden="true"></span>
          <span class="spd-option-main">
            <span class="spd-option-head">
              <span class="spd-option-icon" aria-hidden="true">
                <svg viewBox="0 0 16 16" width="14" height="14" fill="none">
                  <path
                    d="M1.8 4.2c0-.66.54-1.2 1.2-1.2h3.02l1.2 1.4h6.78c.66 0 1.2.54 1.2 1.2v6.2c0 .66-.54 1.2-1.2 1.2H3c-.66 0-1.2-.54-1.2-1.2V4.2Z"
                    stroke="currentColor"
                    stroke-width="1.3"
                    stroke-linejoin="round"
                  />
                </svg>
              </span>
              <span class="spd-option-title">{{ t('sop.tpl.scopeProject') }}</span>
            </span>
            <span class="spd-option-desc">{{ t('sop.tpl.publishScopeProjectHint') }}</span>
          </span>
        </label>
        <label
          class="spd-option"
          :class="{ 'is-active': picked === 'global', 'is-disabled': publishing }"
        >
          <input
            v-model="picked"
            class="spd-input"
            type="radio"
            name="sop-publish-scope"
            value="global"
            :disabled="publishing"
          />
          <span class="spd-radio" aria-hidden="true"></span>
          <span class="spd-option-main">
            <span class="spd-option-head">
              <span class="spd-option-icon" aria-hidden="true">
                <svg viewBox="0 0 16 16" width="14" height="14" fill="none">
                  <circle cx="8" cy="8" r="6" stroke="currentColor" stroke-width="1.3" />
                  <path
                    d="M2.2 8h11.6M8 2c1.7 1.65 2.55 3.65 2.55 6S9.7 12.35 8 14c-1.7-1.65-2.55-3.65-2.55-6S6.3 3.65 8 2Z"
                    stroke="currentColor"
                    stroke-width="1.3"
                    stroke-linecap="round"
                  />
                </svg>
              </span>
              <span class="spd-option-title">{{ t('sop.tpl.scopeGlobal') }}</span>
            </span>
            <span class="spd-option-desc">{{ t('sop.tpl.publishScopeGlobalHint') }}</span>
          </span>
        </label>
      </div>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
/**
 * 发布范围选择弹窗。
 *
 * 默认选中模板当前归属；项目级不可用时（没有可用项目）自动回落到全局级。
 * 只负责收集用户选择，归属校验与切换由父组件交给发布接口完成。
 */
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';

type PublishScope = 'project' | 'global';

const props = defineProps<{
  visible: boolean;
  templateName: string;
  /** 模板当前归属：project / global */
  initialScope: PublishScope;
  /** 是否有可用的当前项目（全局转项目级时需要） */
  canProject: boolean;
  publishing?: boolean;
}>();

const emit = defineEmits<{
  'update:visible': [value: boolean];
  confirm: [scope: PublishScope];
}>();

const { t } = useI18n();
const picked = ref<PublishScope>('project');

watch(
  () => [props.visible, props.initialScope, props.canProject] as const,
  () => {
    if (!props.visible) return;
    picked.value =
      props.initialScope === 'project' && !props.canProject ? 'global' : props.initialScope;
  },
  { immediate: true },
);

const canProject = computed(() => props.canProject);

function close() {
  if (props.publishing) return;
  emit('update:visible', false);
}

function onConfirm() {
  if (props.publishing) return;
  emit('confirm', picked.value);
}
</script>

<style lang="less" scoped>
.spd {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.spd-label {
  margin: 0;
  color: var(--td-text-color-primary);
  font-size: var(--app-text-sm, 13px);
  font-weight: 500;
}

.spd-options {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.spd-option {
  position: relative;
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 14px 12px;
  border: 1px solid var(--td-component-border, #e3e6eb);
  border-radius: 10px;
  background: var(--td-bg-color-container, #fff);
  cursor: pointer;
  transition:
    border-color 0.18s ease,
    background-color 0.18s ease,
    box-shadow 0.18s ease;

  &:hover:not(.is-disabled) {
    border-color: var(--td-brand-color-3, #8fd3b6);
    background: var(--td-bg-color-container-hover, #fafbfc);
  }

  &.is-active {
    border-color: var(--td-brand-color);
    background: var(--td-brand-color-1, #eef8f3);
    box-shadow: 0 0 0 2px var(--td-brand-color-1, #eef8f3);
  }

  &.is-active .spd-radio {
    border-color: var(--td-brand-color);

    &::after {
      transform: scale(1);
      opacity: 1;
    }
  }

  &.is-active .spd-option-icon {
    background: var(--td-brand-color);
    color: #fff;
  }

  &.is-active .spd-option-title {
    color: var(--td-brand-color);
  }

  &.is-disabled {
    cursor: not-allowed;
    opacity: 0.55;
  }

  &:has(.spd-input:focus-visible) {
    outline: 2px solid var(--td-brand-color-3, #8fd3b6);
    outline-offset: 2px;
  }
}

.spd-input {
  position: absolute;
  width: 1px;
  height: 1px;
  margin: 0;
  opacity: 0;
  pointer-events: none;
}

.spd-radio {
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  width: 16px;
  height: 16px;
  margin-top: 2px;
  border: 1.5px solid var(--td-border-level-2-color, #cfd5df);
  border-radius: 50%;
  background: var(--td-bg-color-container, #fff);
  transition: border-color 0.18s ease;

  &::after {
    content: '';
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--td-brand-color);
    transform: scale(0);
    opacity: 0;
    transition:
      transform 0.16s ease,
      opacity 0.16s ease;
  }
}

.spd-option-main {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}

.spd-option-head {
  display: flex;
  align-items: center;
  gap: 6px;
}

.spd-option-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  border-radius: 6px;
  background: var(--td-bg-color-secondarycontainer, #f2f4f7);
  color: var(--td-text-color-secondary, #6b7280);
  transition:
    background-color 0.18s ease,
    color 0.18s ease;
}

.spd-option-title {
  color: var(--td-text-color-primary);
  font-size: var(--app-text-sm, 13px);
  font-weight: 600;
  line-height: 22px;
  transition: color 0.18s ease;
}

.spd-option-desc {
  color: var(--td-text-color-placeholder, #8b93a1);
  font-size: var(--app-text-xs, 12px);
  line-height: 1.55;
  word-break: break-word;
}
</style>
