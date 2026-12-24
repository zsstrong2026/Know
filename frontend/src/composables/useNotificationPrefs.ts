// Myra 通知设置（用户级、按工作区隔离）的共享状态与读写动作。
// 数据存于 users.preferences.notification_prefs[tenantId]，通过 PATCH /auth/me/preferences 更新。
import { reactive, ref } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import { updateMyPreferences, type NotificationCategoryPrefs } from '@/api/auth'

export type NotificationCategory = 'todo_reminder' | 'sop_approval' | 'automation_approval'

export const NOTIFICATION_CATEGORIES: NotificationCategory[] = [
  'todo_reminder',
  'sop_approval',
  'automation_approval',
]

const prefs = reactive<Record<NotificationCategory, boolean>>({
  todo_reminder: true,
  sop_approval: true,
  automation_approval: true,
})
const loaded = ref(false)
const saving = reactive<Record<NotificationCategory, boolean>>({
  todo_reminder: false,
  sop_approval: false,
  automation_approval: false,
})

function applyFromPreferences(raw?: NotificationCategoryPrefs | null) {
  prefs.todo_reminder = raw?.todo_reminder ?? true
  prefs.sop_approval = raw?.sop_approval ?? true
  prefs.automation_approval = raw?.automation_approval ?? true
}

export function useNotificationPrefs() {
  const auth = useAuthStore()
  const tenantKey = () => String(auth.effectiveTenantId ?? auth.user?.tenant_id ?? '')

  // 首次打开面板时校准一次 /auth/me，避免多设备下读到旧快照。
  async function load() {
    try {
      await auth.refreshFromAuthMe()
    } catch {
      // 校准失败不阻塞：退回本地快照，缺省全开。
    }
    applyFromPreferences(auth.user?.preferences?.notification_prefs?.[tenantKey()])
    loaded.value = true
  }

  // 切换某一类：只发这一类的开关（后端按 PATCH 语义合并），失败回滚。
  async function toggle(category: NotificationCategory, enabled: boolean) {
    if (saving[category]) return
    const prev = prefs[category]
    prefs[category] = enabled
    saving[category] = true
    try {
      const patch: NotificationCategoryPrefs = { [category]: enabled }
      const res = await updateMyPreferences({ notification_prefs: patch })
      if (!res.success) throw new Error(res.message || 'update failed')
      // 用服务端返回的完整偏好回写，保证与服务端一致（含截断/缺省）。
      applyFromPreferences(res.data?.notification_prefs?.[tenantKey()])
    } catch (e: any) {
      prefs[category] = prev
      MessagePlugin.error(e?.message || '通知设置保存失败')
    } finally {
      saving[category] = false
    }
  }

  return { prefs, saving, loaded, load, toggle }
}
