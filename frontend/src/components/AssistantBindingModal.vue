<template>
  <t-dialog
    v-model:visible="visible"
    header="微信绑定"
    width="460px"
    :footer="false"
    :close-on-overlay-click="true"
  >
    <IMAccountBindingCard :show-actions="false" />

    <div class="assembind-modal__foot">
      <t-popconfirm
        v-if="bound"
        content="确定要解除当前账号的全部 IM 绑定吗？解除后需重新生成绑定码。"
        :confirm-btn="{ content: '解绑', theme: 'danger' }"
        :cancel-btn="{ content: '取消' }"
        placement="top"
        @confirm="unbind"
      >
        <span class="assembind-modal__danger" :class="{ 'is-busy': revoking }">解绑</span>
      </t-popconfirm>
      <span class="assembind-modal__spacer" />
      <t-button theme="default" variant="outline" size="small" @click="visible = false">关闭</t-button>
      <t-button theme="primary" size="small" :loading="generating" @click="generate">
        生成新码
      </t-button>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
// 微信绑定弹窗：内容复用 IMAccountBindingCard（只展示），
// 动作按钮放在弹窗底部以匹配原型（破坏性「解绑」做次级文字位）。
// 状态由 useIMAccountBinding 单例提供，关闭弹窗后短码继续倒计时。
import { computed } from 'vue'
import { useIMAccountBinding } from '@/composables/useIMAccountBinding'
import IMAccountBindingCard from './IMAccountBindingCard.vue'

const props = defineProps<{ visible: boolean }>()
const emit = defineEmits<{ (e: 'update:visible', v: boolean): void }>()

const visible = computed({
  get: () => props.visible,
  set: (v: boolean) => emit('update:visible', v),
})

const { bound, generating, revoking, generate, unbind } = useIMAccountBinding()
</script>

<style scoped>
.assembind-modal__foot {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 16px;
  padding-top: 12px;
  border-top: 1px solid var(--td-component-border, #e7e7e7);
}

.assembind-modal__danger {
  font-size: 13px;
  color: var(--td-error-color, #d54941);
  cursor: pointer;
}

.assembind-modal__danger.is-busy {
  opacity: 0.5;
  pointer-events: none;
}

.assembind-modal__spacer {
  margin-left: auto;
}
</style>
