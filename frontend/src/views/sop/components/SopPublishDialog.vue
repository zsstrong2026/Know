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
      <t-radio-group
        v-model="picked"
        class="sop-choice spd-group"
        variant="default-filled"
        :disabled="publishing"
      >
        <t-radio-button value="project" :disabled="!canProject">
          {{ t('sop.tpl.scopeProject') }}
        </t-radio-button>
        <t-radio-button value="global">{{ t('sop.tpl.scopeGlobal') }}</t-radio-button>
      </t-radio-group>
      <p class="spd-hint">
        {{ picked === 'global' ? t('sop.tpl.publishScopeGlobalHint') : t('sop.tpl.publishScopeProjectHint') }}
      </p>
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
@import '../sopChoice.less';

.spd {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
}

.spd-label {
  margin: 0;
  color: var(--td-text-color-primary);
  font-size: var(--app-text-sm);
}

.spd-group {
  display: flex;
  width: 100%;

  :deep(.t-radio-button) {
    flex: 1;
    justify-content: center;
  }
}

.spd-hint {
  margin: 0;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-xs);
  line-height: 1.6;
}
</style>
