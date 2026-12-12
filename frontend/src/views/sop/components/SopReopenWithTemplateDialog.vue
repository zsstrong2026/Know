<template>
  <t-dialog
    v-if="visible"
    :visible="true"
    width="520px"
    placement="center"
    :header="$t('sop.items.reopen.title')"
    :confirm-btn="null"
    :cancel-btn="null"
    @close="close"
  >
    <div class="sop-reopen">
      <p class="sop-reopen-body">
        {{ $t('sop.items.reopen.body', { title: itemTitle, tpl: oldTemplateName }) }}
      </p>

      <div v-if="options.length" class="sop-reopen-pick">
        <label class="sop-reopen-label">{{ $t('sop.items.reopen.pickLabel') }}</label>
        <t-select v-model="picked" :options="options" class="sop-reopen-select" />
      </div>
      <p v-else class="sop-reopen-empty">{{ $t('sop.items.reopen.emptyTemplates') }}</p>

      <!-- 换模板只改之后跑什么，历史运行仍挂在原模板快照上 -->
      <div class="sop-reopen-keep">{{ keepText }}</div>

      <div class="sop-reopen-foot">
        <t-button variant="outline" @click="close">{{ $t('common.cancel') }}</t-button>
        <t-button theme="primary" :disabled="!picked" @click="confirm">
          {{ $t('sop.items.reopen.confirm') }}
        </t-button>
      </div>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { SopTemplate } from '@/api/sop';

const props = defineProps<{
  visible: boolean;
  itemTitle: string;
  /** 原模板名：已被删除时由父级退化成「原模板」 */
  oldTemplateName: string;
  /** 历史运行轮次；拿不到时省略轮次措辞 */
  rounds?: number;
  templates: SopTemplate[];
}>();

const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void;
  (e: 'confirm', templateId: string): void;
}>();

const { t } = useI18n();
const picked = ref('');

const options = computed(() =>
  props.templates.map((tpl) => ({
    label: t('sop.items.reopen.option', {
      name: tpl.name,
      n: tpl.definition?.nodes?.length || 0,
      status: tpl.status === 'published' ? t('sop.tpl.statusPublished') : t('sop.tpl.statusDraft'),
    }),
    value: tpl.id,
  })),
);

const keepText = computed(() =>
  props.rounds ? t('sop.items.reopen.keep', { n: props.rounds }) : t('sop.items.reopen.keepNoRounds'),
);

/** 每次打开都默认选中第一条模板：多数场景下用户只想「随便换个能跑的」 */
watch(
  () => [props.visible, props.templates],
  () => {
    if (props.visible) picked.value = props.templates[0]?.id || '';
  },
  { immediate: true },
);

function close() {
  emit('update:visible', false);
}

function confirm() {
  if (!picked.value) return;
  emit('confirm', picked.value);
}
</script>

<style lang="less" scoped src="./sopReopenWithTemplateDialog.less"></style>
