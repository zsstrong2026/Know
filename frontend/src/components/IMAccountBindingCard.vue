<template>
  <t-card :title="'IM 账号绑定'" :bordered="false" class="im-account-binding-card">
    <p class="im-account-binding-card__desc">
      绑定后可直接在微信里与助手对话，助手会以你的网页账号身份执行操作。
    </p>

    <div v-if="code" class="im-account-binding-card__code">
      <div class="im-account-binding-card__code-value">{{ code }}</div>
      <div class="im-account-binding-card__code-tip">
        10 分钟内有效，请在微信发送：绑定 {{ code }}
      </div>
      <div class="im-account-binding-card__code-countdown">
        剩余 {{ countdownText }}
      </div>
    </div>

    <div class="im-account-binding-card__actions">
      <t-button theme="primary" :loading="generating" @click="generate">
        生成绑定码
      </t-button>

      <t-popconfirm
        content="确定要解除当前账号的全部 IM 绑定吗？解除后需重新生成绑定码。"
        :confirm-btn="{ content: '解绑', theme: 'danger' }"
        :cancel-btn="{ content: '取消' }"
        placement="top"
        @confirm="unbind"
      >
        <t-button theme="danger" variant="outline" :loading="revoking">解绑</t-button>
      </t-popconfirm>
    </div>
  </t-card>
</template>

<script setup lang="ts">
// 个人设置页嵌入的 IM 绑定卡片（生成一次性绑定码 / 解绑）。
// 后端：POST /api/v1/user/im-binding/code、DELETE /api/v1/user/im-binding。
// 待手动验收：挂载到设置页后走 生成码 -> 微信发送「绑定 <码>」-> 解绑 全流程。
// TODO(wiring): 卡片尚未挂载到任何设置页视图，需后续在个人设置页引入 <IMAccountBindingCard />。
import { onBeforeUnmount, ref } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { requestIMBindingCode, revokeIMBinding } from '@/api/im-binding'

const code = ref('')
const expiresAt = ref<Date | null>(null)
const remaining = ref(0)
const generating = ref(false)
const revoking = ref(false)
let timer: number | undefined

function stopTimer() {
  if (timer !== undefined) {
    window.clearInterval(timer)
    timer = undefined
  }
}

function startCountdown(expires: Date) {
  stopTimer()
  expiresAt.value = expires
  tick()
  timer = window.setInterval(tick, 1000)
}

function tick() {
  if (!expiresAt.value) return
  const left = Math.max(0, Math.floor((expiresAt.value.getTime() - Date.now()) / 1000))
  remaining.value = left
  if (left <= 0) {
    stopTimer()
    code.value = ''
  }
}

const countdownText = () => {
  const m = Math.floor(remaining.value / 60)
  const s = remaining.value % 60
  return `${m}:${String(s).padStart(2, '0')}`
}

async function generate() {
  if (generating.value) return
  generating.value = true
  try {
    const res = await requestIMBindingCode()
    code.value = res.code
    const exp = new Date(res.expires_at)
    startCountdown(Number.isNaN(exp.getTime()) ? new Date(Date.now() + 10 * 60 * 1000) : exp)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '生成绑定码失败')
  } finally {
    generating.value = false
  }
}

async function unbind() {
  if (revoking.value) return
  revoking.value = true
  try {
    const res = await revokeIMBinding()
    MessagePlugin.success(`已解除 ${res.revoked} 个绑定`)
    code.value = ''
    stopTimer()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '解绑失败')
  } finally {
    revoking.value = false
  }
}

onBeforeUnmount(stopTimer)
</script>

<style scoped>
.im-account-binding-card__desc {
  margin: 0 0 12px;
  color: var(--td-text-color-secondary, #666);
  font-size: 13px;
}

.im-account-binding-card__code {
  margin-bottom: 16px;
  padding: 12px 16px;
  border-radius: 8px;
  background: var(--td-bg-color-secondarycontainer, #f3f3f3);
}

.im-account-binding-card__code-value {
  font-size: 28px;
  font-weight: 600;
  letter-spacing: 6px;
  font-variant-numeric: tabular-nums;
}

.im-account-binding-card__code-tip {
  margin-top: 4px;
  font-size: 13px;
}

.im-account-binding-card__code-countdown {
  margin-top: 4px;
  font-size: 12px;
  color: var(--td-text-color-secondary, #666);
}

.im-account-binding-card__actions {
  display: flex;
  gap: 12px;
}
</style>
