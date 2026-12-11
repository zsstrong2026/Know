<template>
  <t-dialog
    v-model:visible="visible"
    header="微信绑定"
    width="460px"
    :footer="false"
    :close-on-overlay-click="true"
  >
    <IMAccountBindingCard :show-actions="false" />

    <!-- 前置条件提示：没有微信渠道时短码无法被消费，需先到设置里建渠道 -->
    <p class="assembind-modal__notice">
      提示：需先在
      <RouterLink class="assembind-modal__notice-link" :to="imIntegrationRoute">
        设置 → IM 集成
      </RouterLink>
      中添加微信渠道，否则绑定码发送后无法完成绑定。
    </p>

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
import { RouterLink } from 'vue-router'
import { useIMAccountBinding } from '@/composables/useIMAccountBinding'
import IMAccountBindingCard from './IMAccountBindingCard.vue'

const props = defineProps<{ visible: boolean }>()
const emit = defineEmits<{ (e: 'update:visible', v: boolean): void }>()

const visible = computed({
  get: () => props.visible,
  set: (v: boolean) => emit('update:visible', v),
})

const { bound, generating, revoking, generate, unbind } = useIMAccountBinding()

// 跳转到设置里的 IM 集成页（规范 section 为 integration-im）
const imIntegrationRoute = { path: '/platform/settings', query: { section: 'integration-im' } }
</script>

<style scoped>
.assembind-modal__notice {
  margin: 12px 0 0;
  padding: 8px 12px;
  border-radius: 6px;
  background: var(--td-bg-color-secondarycontainer, #f3f3f3);
  font-size: 12px;
  line-height: 1.7;
  color: var(--td-text-color-secondary, #666);
}

.assembind-modal__notice-link {
  color: var(--td-brand-color, #0052d9);
  text-decoration: underline;
}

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
