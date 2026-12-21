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

      <!-- 不能沿用 label 包裹：内部有多个按钮，点 label 空白处会转发点击到第一个按钮，导致示例被误选中 -->
      <div class="stc-field">
        <span class="stc-label">
          {{ t('sop.tpl.aiLabel') }}
          <span class="stc-optional">{{ t('sop.tpl.aiOptional') }}</span>
        </span>
        <!-- 流程形态示例：四个并排一行，点选即整段填入下方输入框，用户再按自己的业务改 -->
        <div class="stc-examples" role="radiogroup" :aria-label="t('sop.tpl.aiExamples')">
          <button
            v-for="example in examples"
            :key="example.key"
            type="button"
            role="radio"
            :aria-checked="activeExample === example.key"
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
      </div>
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
 *  - AI 编排提示词可选，默认不预填、不选中任何行业示例，用户填写后创建完成会自动触发一次编排。
 *
 * 「是否自动编排」的判定放在组件内：提示词非空即视为用户要编排，
 * 避免把用户只是打开弹窗、没填提示词的情况也当成一次编排请求。
 */
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { SOP_AI_PROMPT_EXAMPLES } from '../aiPromptExamples';

const NAME_MAX = 80;
const DESC_MAX = 500;
const AI_MAX = 2000;

const props = defineProps<{
  visible: boolean;
  creating?: boolean;
  /** 预填描述（事项弹窗「用此事项新建模板」带入） */
  prefillDescription?: string;
  /** 预填 AI 编排提示词（事项弹窗按梳理结果组装） */
  prefillAiPrompt?: string;
}>();

const emit = defineEmits<{
  'update:visible': [value: boolean];
  submit: [payload: { name: string; description: string; aiPrompt: string }];
}>();

const { t } = useI18n();

const name = ref('');
const description = ref('');
const aiPrompt = ref('');

/** 行业示例清单：key 对应 i18n 的 sop.tpl.aiPromptExamples.<key>。 */
const examples = computed(() =>
  SOP_AI_PROMPT_EXAMPLES.map((example) => ({
    key: example.key,
    label: t(example.labelKey),
    prompt: t(example.promptKey),
  })),
);

/**
 * 当前选中的行业示例：由提示词内容反推，保证与输入框一致。
 * 默认未填提示词 → 不选中；用户手改或清空后匹配不到示例 → 高亮自动取消。
 */
const activeExample = computed(() => {
  const current = aiPrompt.value.trim();
  if (!current) return '';
  return examples.value.find((example) => example.prompt.trim() === current)?.key || '';
});

/** 单选切换：选中则整段填入（覆盖当前内容）；再点已选中的示例则取消选中并清空提示词。 */
function pickExample(key: string) {
  if (props.creating) return;
  const example = examples.value.find((item) => item.key === key);
  if (!example) return;
  aiPrompt.value = activeExample.value === key ? '' : example.prompt;
}

const canSubmit = computed(() => name.value.trim().length > 0);

watch(
  () => props.visible,
  (open) => {
    if (!open) return;
    name.value = '';
    // 预填只在打开时注入一次，用户随后可自由修改或清空
    description.value = props.prefillDescription || '';
    aiPrompt.value = props.prefillAiPrompt || '';
  },
  { immediate: true },
);

function close() {
  if (props.creating) return;
  emit('update:visible', false);
}

function onConfirm() {
  if (!canSubmit.value || props.creating) return;
  // 提示词为空就不触发编排：设计器不会自动编排，画布保持空白
  emit('submit', {
    name: name.value.trim(),
    description: description.value.trim(),
    aiPrompt: aiPrompt.value.trim(),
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

/* 流程形态示例：四等分并排一行，文字过长时自动换行；选中态沿用品牌淡底 + 描边 */
.stc-examples {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 6px;
  margin-bottom: 2px;
}

.stc-example {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 30px;
  padding: 4px 6px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-2xs);
  line-height: 1.35;
  text-align: center;
  word-break: break-word;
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
