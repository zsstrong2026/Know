import { computed, ref } from 'vue'
import {
  loadPreference,
  savePreference,
  migratePreferencesIntoUser,
  safeRemoveItem,
  userKey,
} from './preferenceStorage'

/** 默认系统名称（与 index.html 的 <title>、侧边栏默认 Logo 保持一致） */
export const DEFAULT_SYSTEM_NAME = '天禄'
export const SYSTEM_NAME_MAX_LENGTH = 20

const ICON_KEY = 'system_icon'
const NAME_KEY = 'system_name'

function loadIcon(): string {
  return loadPreference(ICON_KEY) || ''
}

function loadName(): string {
  return (loadPreference(NAME_KEY) || '').trim().slice(0, SYSTEM_NAME_MAX_LENGTH)
}

// 模块级共享状态：设置页修改后，侧边栏等所有消费方立即响应
const customIcon = ref<string>(loadIcon())
const customName = ref<string>(loadName())

/** 实际展示的系统名称：未自定义时回退到默认名称 */
const systemName = computed(() => customName.value || DEFAULT_SYSTEM_NAME)
/** 是否做过任意品牌自定义（图标或名称） */
const hasCustomBranding = computed(() => Boolean(customIcon.value || customName.value))

function applyDocumentTitle() {
  if (typeof document !== 'undefined') {
    document.title = systemName.value
  }
}

export function useBranding() {
  function setSystemIcon(dataUrl: string): boolean {
    const value = dataUrl.trim()
    if (!value) return false
    customIcon.value = value
    savePreference(ICON_KEY, value)
    return true
  }

  function resetSystemIcon() {
    customIcon.value = ''
    safeRemoveItem(userKey(ICON_KEY))
  }

  function setSystemName(name: string): boolean {
    const value = name.trim().slice(0, SYSTEM_NAME_MAX_LENGTH)
    // 空值或等于默认名称时直接清理偏好，回退到默认名称
    if (!value || value === DEFAULT_SYSTEM_NAME) {
      resetSystemName()
      return true
    }
    customName.value = value
    savePreference(NAME_KEY, value)
    applyDocumentTitle()
    return true
  }

  function resetSystemName() {
    customName.value = ''
    safeRemoveItem(userKey(NAME_KEY))
    applyDocumentTitle()
  }

  return {
    customIcon,
    customName,
    systemName,
    hasCustomBranding,
    setSystemIcon,
    resetSystemIcon,
    setSystemName,
    resetSystemName,
  }
}

/** 启动时读取偏好并同步浏览器标签标题（在 main.ts 挂载前调用） */
export function initBranding() {
  migratePreferencesIntoUser()
  customIcon.value = loadIcon()
  customName.value = loadName()
  applyDocumentTitle()
}

/** 切换账号后重新读取当前用户的偏好 */
export function reloadBrandingFromStorage() {
  initBranding()
}
