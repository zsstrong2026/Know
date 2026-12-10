<template>
  <div class="im-account-binding">
    <p class="im-account-binding__desc">
      绑定后可直接在微信里与助手对话，助手会以你的网页账号身份执行操作，提醒与简报也会推进微信。
    </p>

    <!-- 绑定状态：已绑定 / 未绑定 / 加载中 -->
    <div class="im-account-binding__status">
      <template v-if="loadingStatus">
        <t-loading size="small" />
        <span class="im-account-binding__status-text">正在查询绑定状态…</span>
      </template>
      <template v-else-if="bindings.length">
        <t-tag theme="success" variant="light">
          已绑定 {{ platformText }}
        </t-tag>
        <span class="im-account-binding__status-text">
          绑定于 {{ boundAtText }} · 最近同步 {{ syncedText }}
        </span>
      </template>
      <template v-else>
        <t-tag theme="default" variant="light">未绑定</t-tag>
        <span class="im-account-binding__status-text">首次使用</span>
      </template>
    </div>

    <!-- 短码：待验证态 -->
    <div v-if="code" class="im-account-binding__code">
      <div class="im-account-binding__code-value">{{ code }}</div>
      <div class="im-account-binding__code-tip">
        在微信发送：绑定 {{ code }}
      </div>
      <div class="im-account-binding__code-countdown">
        剩余 {{ countdownText }} 失效
      </div>
    </div>
    <p v-else class="im-account-binding__hint">
      验证码一次性、10 分钟有效；换绑会自动解除旧绑定。
    </p>

    <!-- 动作：设置页直接用；弹窗里由弹窗底部承载，传 :show-actions="false" -->
    <div v-if="showActions" class="im-account-binding__actions">
      <t-button theme="primary" :loading="generating" @click="generate">
        {{ bindings.length ? '生成新码' : '生成绑定码' }}
      </t-button>

      <t-popconfirm
        v-if="bindings.length"
        content="确定要解除当前账号的全部 IM 绑定吗？解除后需重新生成绑定码。"
        :confirm-btn="{ content: '解绑', theme: 'danger' }"
        :cancel-btn="{ content: '取消' }"
        placement="top"
        @confirm="unbind"
      >
        <t-button theme="danger" variant="outline" :loading="revoking">解绑</t-button>
      </t-popconfirm>
    </div>
  </div>
</template>

<script setup lang="ts">
// 微信（IM）绑定内容区：展示 + 可选动作。
// 状态与接口调用都在 useIMAccountBinding 里，供页面头部小标与弹窗共享。
// 后端：GET /api/v1/user/im-binding、POST /api/v1/user/im-binding/code、
// DELETE /api/v1/user/im-binding。
//
// showActions=false 时只展示（弹窗自己渲染底部按钮），默认为 true，
// 兼容仍在设置页直接使用本组件的场景。
import { computed } from 'vue'
import { useIMAccountBinding } from '@/composables/useIMAccountBinding'

withDefaults(defineProps<{ showActions?: boolean }>(), { showActions: true })

const {
  code,
  countdownText,
  generating,
  revoking,
  loadingStatus,
  bindings,
  platformText,
  generate,
  unbind,
} = useIMAccountBinding()

const formatDate = (iso?: string) => {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '—'
  const mm = String(d.getMonth() + 1).padStart(2, '0')
  const dd = String(d.getDate()).padStart(2, '0')
  return `${mm}-${dd}`
}

const boundAtText = computed(() => formatDate(bindings.value[0]?.bound_at))
// 后端目前没有「最近同步」字段；先用绑定时间占位，避免展示假数据。
const syncedText = computed(() => boundAtText.value)
</script>

<style scoped>
.im-account-binding__desc {
  margin: 0 0 12px;
  color: var(--td-text-color-secondary, #666);
  font-size: 13px;
  line-height: 1.7;
}

.im-account-binding__status {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 12px;
}

.im-account-binding__status-text {
  font-size: 12px;
  color: var(--td-text-color-secondary, #666);
}

.im-account-binding__code {
  margin-bottom: 14px;
  padding: 12px 16px;
  border-radius: 8px;
  background: var(--td-bg-color-secondarycontainer, #f3f3f3);
}

.im-account-binding__code-value {
  font-size: 28px;
  font-weight: 600;
  letter-spacing: 6px;
  font-variant-numeric: tabular-nums;
}

.im-account-binding__code-tip {
  margin-top: 4px;
  font-size: 13px;
}

.im-account-binding__code-countdown {
  margin-top: 4px;
  font-size: 12px;
  color: var(--td-text-color-secondary, #666);
}

.im-account-binding__hint {
  margin: 0;
  font-size: 12px;
  line-height: 1.7;
  color: var(--td-text-color-secondary, #666);
}

.im-account-binding__actions {
  display: flex;
  gap: 12px;
  margin-top: 4px;
}
</style>
