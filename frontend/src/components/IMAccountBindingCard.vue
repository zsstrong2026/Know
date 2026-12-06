<template>
  <t-card :title="'IM 账号绑定'" :bordered="false" class="im-account-binding-card">
    <p class="im-account-binding-card__desc">
      绑定后可直接在微信里与助手对话，助手会以你的网页账号身份执行操作。
    </p>

    <!-- 绑定状态：已绑定 / 未绑定 / 加载中 -->
    <div class="im-account-binding-card__status">
      <template v-if="loadingStatus">
        <t-loading size="small" />
        <span class="im-account-binding-card__status-text">正在查询绑定状态…</span>
      </template>
      <template v-else-if="bindings.length">
        <t-tag theme="success" variant="light">
          已绑定 {{ platformText }}
        </t-tag>
      </template>
      <template v-else>
        <t-tag theme="default" variant="light">未绑定</t-tag>
      </template>
    </div>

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
  </t-card>
</template>

<script setup lang="ts">
// 个人设置页嵌入的 IM 绑定卡片（查询状态 / 生成一次性绑定码 / 解绑）。
// 后端：GET /api/v1/user/im-binding、POST /api/v1/user/im-binding/code、
// DELETE /api/v1/user/im-binding。
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { listIMBindings, requestIMBindingCode, revokeIMBinding, type IMBinding } from '@/api/im-binding'

const code = ref('')
const expiresAt = ref<Date | null>(null)
const remaining = ref(0)
const generating = ref(false)
const revoking = ref(false)
const loadingStatus = ref(false)
const bindings = ref<IMBinding[]>([])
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

// computed（而非普通函数）: 模板里 {{ countdownText }} 会自动解包为字符串。
const countdownText = computed(() => {
  const m = Math.floor(remaining.value / 60)
  const s = remaining.value % 60
  return `${m}:${String(s).padStart(2, '0')}`
})

const platformText = computed(() =>
  Array.from(new Set(bindings.value.map((b) => b.platform))).join(' / '),
)

async function loadStatus() {
  if (loadingStatus.value) return
  loadingStatus.value = true
  try {
    const res = await listIMBindings()
    bindings.value = res.bindings || []
  } catch (e: any) {
    MessagePlugin.error(e?.message || '查询绑定状态失败')
  } finally {
    loadingStatus.value = false
  }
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
    bindings.value = []
    void loadStatus()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '解绑失败')
  } finally {
    revoking.value = false
  }
}

onMounted(loadStatus)
onBeforeUnmount(stopTimer)
</script>

<style scoped>
.im-account-binding-card__desc {
  margin: 0 0 12px;
  color: var(--td-text-color-secondary, #666);
  font-size: 13px;
}

.im-account-binding-card__status {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 12px;
}

.im-account-binding-card__status-text {
  font-size: 13px;
  color: var(--td-text-color-secondary, #666);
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
