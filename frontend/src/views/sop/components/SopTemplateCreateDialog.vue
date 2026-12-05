<template>
  <!-- 新建模板：名称 + 描述 + 可选的 AI 编排提示词（填写即创建后自动编排） -->
  <t-dialog
    :visible="visible"
    width="560px"
    placement="center"
    :header="t('sop.tpl.createTitle')"
    :confirm-btn="t('sop.tpl.createConfirm')"
    :cancel-btn="t('common.cancel')"
    :confirm-loading="creating"
    :close-on-overlay-click="!creating"
    @confirm="onConfirm"
    @cancel="close"
    @close="close"
  >
    <div class="stc">
      <label class="stc-field">
        <span class="stc-label">{{ t('sop.tpl.nameLabel') }}</span>
        <t-input
          v-model="name"
          :maxlength="NAME_MAX"
          :disabled="creating"
          :placeholder="t('sop.tpl.namePlaceholder')"
          @enter="onConfirm"
        />
      </label>

      <label class="stc-field">
        <span class="stc-label">{{ t('sop.tpl.descLabel') }}</span>
        <t-textarea
          v-model="description"
          :maxlength="DESC_MAX"
          :disabled="creating"
          :autosize="{ minRows: 2, maxRows: 4 }"
          :placeholder="t('sop.tpl.descPlaceholder')"
        />
      </label>

      <label class="stc-field">
        <span class="stc-label">
          {{ t('sop.tpl.aiLabel') }}
          <span class="stc-optional">{{ t('sop.tpl.aiOptional') }}</span>
        </span>
        <!-- 行业示例：点选即整段填入下方输入框，用户再按自己的业务改 -->
        <div class="stc-examples">
          <span class="stc-examples-label">{{ t('sop.tpl.aiExamples') }}</span>
          <button
            v-for="example in examples"
            :key="example.key"
            type="button"
            class="stc-example"
            :class="{ on: activeExample === example.key }"
            :disabled="creating"
            @click="pickExample(example.key)"
          >
            {{ example.label }}
          </button>
        </div>
        <t-textarea
          v-model="aiPrompt"
          :maxlength="AI_MAX"
          :disabled="creating"
          :autosize="{ minRows: 6, maxRows: 12 }"
          :placeholder="t('sop.tpl.aiPlaceholder')"
        />
        <span class="stc-hint">{{ t('sop.tpl.aiHint') }}</span>
      </label>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
/**
 * 新建模板弹窗。
 *
 * 三个字段：
 *  - 名称必填；
 *  - 描述可选，用于模板卡片展示；
 *  - AI 编排提示词可选，内置一段提示词模板，用户改动后创建完成会自动触发一次编排。
 *
 * 「是否自动编排」的判定放在组件内：提示词非空且与内置模板不同即视为用户已编辑，
 * 避免把用户只是打开弹窗、没动过提示词的情况也当成一次编排请求。
 */
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';

const NAME_MAX = 80;
const DESC_MAX = 500;
const AI_MAX = 2000;

const props = defineProps<{
  visible: boolean;
  creating?: boolean;
}>();

const emit = defineEmits<{
  'update:visible': [value: boolean];
  submit: [payload: { name: string; description: string; aiPrompt: string }];
}>();

const { t } = useI18n();

const name = ref('');
const description = ref('');
const aiPrompt = ref('');

/** 当前选中的行业示例（仅用于高亮，不参与提交）。 */
const activeExample = ref('product');

/** 行业示例清单：key 对应 i18n 的 sop.tpl.aiPromptExamples.<key>。 */
const examples = computed(() => [
  { key: 'product', label: t('sop.tpl.aiExampleProduct') },
  { key: 'software', label: t('sop.tpl.aiExampleSoftware') },
  { key: 'marketing', label: t('sop.tpl.aiExampleMarketing') },
  { key: 'finance', label: t('sop.tpl.aiExampleFinance') },
  { key: 'hr', label: t('sop.tpl.aiExampleHr') },
  { key: 'research', label: t('sop.tpl.aiExampleResearch') },
  { key: 'support', label: t('sop.tpl.aiExampleSupport') },
  { key: 'manufacture', label: t('sop.tpl.aiExampleManufacture') },
  { key: 'legal', label: t('sop.tpl.aiExampleLegal') },
  { key: 'procurement', label: t('sop.tpl.aiExampleProcurement') },
  { key: 'data', label: t('sop.tpl.aiExampleData') },
  { key: 'education', label: t('sop.tpl.aiExampleEducation') },
  { key: 'content', label: t('sop.tpl.aiExampleContent') },
  { key: 'security', label: t('sop.tpl.aiExampleSecurity') },
]);

/** 内置提示词模板：每次打开弹窗都重置，用户在此基础上补充自己的需求。 */
function defaultPrompt(): string {
  return t('sop.tpl.aiPromptExamples.product');
}

/** 点示例：整段填入输入框（覆盖当前内容），用户再按自己业务改写。 */
function pickExample(key: string) {
  if (props.creating) return;
  activeExample.value = key;
  aiPrompt.value = t(`sop.tpl.aiPromptExamples.${key}`);
}

const promptDirty = computed(
  () => aiPrompt.value.trim() !== '' && aiPrompt.value.trim() !== defaultPrompt().trim(),
);

const canSubmit = computed(() => name.value.trim().length > 0);

watch(
  () => props.visible,
  (open) => {
    if (!open) return;
    name.value = '';
    description.value = '';
    activeExample.value = 'product';
    aiPrompt.value = defaultPrompt();
  },
  { immediate: true },
);

function close() {
  if (props.creating) return;
  emit('update:visible', false);
}

function onConfirm() {
  if (!canSubmit.value || props.creating) return;
  // 提示词未改动就传空串：设计器不会自动编排，画布保持空白
  emit('submit', {
    name: name.value.trim(),
    description: description.value.trim(),
    aiPrompt: promptDirty.value ? aiPrompt.value.trim() : '',
  });
}
</script>

<style lang="less" scoped>
.stc {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
}

.stc-field {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-1);
}

.stc-label {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--td-text-color-primary);
  font-size: var(--app-text-sm);
}

.stc-optional {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-2xs);
}

.stc-hint {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-2xs);
}

/* 行业示例：小胶囊按钮，选中态沿用品牌淡底 + 描边 */
.stc-examples {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  margin-bottom: 2px;
}

.stc-examples-label {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-2xs);
}

.stc-example {
  padding: 2px 10px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-2xs);
  cursor: pointer;

  &:hover:not(:disabled) {
    border-color: var(--td-brand-color);
    color: var(--td-brand-color);
  }

  &.on {
    border-color: var(--td-brand-color);
    background: var(--td-brand-color-1);
    color: var(--td-brand-color);
    font-weight: 600;
  }

  &:disabled {
    cursor: not-allowed;
    opacity: 0.6;
  }
}
</style>
