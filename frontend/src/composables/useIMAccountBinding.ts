// 微信（IM）账号绑定的共享状态与动作。
//
// 抽出来的原因：绑定短码要跨「弹窗」与「页面头部状态小标」两处共享——
// 关闭弹窗后倒计时必须继续、头部小标要显示「待验证 mm:ss」。如果状态留在
// 弹窗组件里，一关就没了。
//
// 用法：
//   const binding = useIMAccountBinding()          // 页面级单例（见下方单例段）
//   binding.ensureLoaded()                         // 进页面时查一次
//   await binding.generate()                       // 生成短码
//   await binding.unbind()                         // 解绑
//
// 注意：状态是模块级单例，DP 的「一人一账号一工作区」场景下够用；
// 若将来同一页面出现多个绑定对象，改为工厂函数即可。
import { computed, onBeforeUnmount, ref } from 'vue'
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

function tick() {
  if (!expiresAt.value) return
  const left = Math.max(0, Math.floor((expiresAt.value.getTime() - Date.now()) / 1000))
  remaining.value = left
  if (left <= 0) {
    stopTimer()
    code.value = ''
    expiresAt.value = null
  }
}

function startCountdown(expires: Date) {
  stopTimer()
  expiresAt.value = expires
  tick()
  timer = window.setInterval(tick, 1000)
}

const countdownText = computed(() => {
  const m = Math.floor(remaining.value / 60)
  const s = remaining.value % 60
  return `${m}:${String(s).padStart(2, '0')}`
})

const bound = computed(() => bindings.value.length > 0)
const platformText = computed(() =>
  Array.from(new Set(bindings.value.map((b) => b.platform))).join(' / '),
)
// 待验证：已生成短码且尚未过期。头部小标据此切橙点。
const pendingVerification = computed(() => !!code.value && remaining.value > 0)

async function loadStatus(): Promise<void> {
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

let loaded = false
// ensureLoaded 幂等：页面与弹窗都可调用，只请求一次。
async function ensureLoaded(): Promise<void> {
  if (loaded) return
  loaded = true
  await loadStatus()
}

async function generate(): Promise<void> {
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

async function unbind(): Promise<void> {
  if (revoking.value) return
  revoking.value = true
  try {
    const res = await revokeIMBinding()
    MessagePlugin.success(`已解除 ${res.revoked} 个绑定`)
    code.value = ''
    stopTimer()
    expiresAt.value = null
    bindings.value = []
    await loadStatus()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '解绑失败')
  } finally {
    revoking.value = false
  }
}

// 页面级调用一次即可在卸载时停表；弹窗不必重复注册。
function useIMAccountBinding() {
  onBeforeUnmount(stopTimer)
  return {
    code,
    remaining,
    countdownText,
    generating,
    revoking,
    loadingStatus,
    bindings,
    bound,
    platformText,
    pendingVerification,
    loadStatus,
    ensureLoaded,
    generate,
    unbind,
  }
}

export { useIMAccountBinding }
