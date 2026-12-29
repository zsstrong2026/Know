<template>
  <!-- 助手模块壳（对齐 SOP 工作台顶栏）：品牌 + 顶部 Tab（语音对话 / 概览 / 画像 / 记录）+ 右侧绑定与刷新 -->
  <div class="assistant-shell">
    <header class="assistant-topbar">
      <div class="brand">
        <span class="brand-mark">M</span>
        <span class="brand-word">Myra</span>
      </div>

      <nav class="assistant-tabs" :aria-label="$t('assistant.title')">
        <RouterLink
          v-for="tab in tabs"
          :key="tab.name"
          :to="{ name: tab.name }"
          class="assistant-tab"
          exact-active-class="is-active"
        >
          {{ tab.label }}
          <span v-if="tab.badge && tab.badge > 0" class="assistant-tab__badge">{{ tab.badge }}</span>
        </RouterLink>
      </nav>

      <div class="topbar-actions">
        <span class="bind-state" :class="`is-${bindState}`">
          <i class="bind-state__dot" />
          {{ bindStateText }}
        </span>
        <t-button size="small" variant="outline" @click="bindingOpen = true">
          {{ bound ? $t('assistant.binding.manage') : $t('assistant.binding.bind') }}
        </t-button>
        <t-popup v-model:visible="notifyOpen" trigger="click" placement="bottom-right"
          :overlay-inner-style="{ padding: 0 }">
          <t-button size="small" variant="outline">{{ $t('assistant.notifySettings.title') }}</t-button>
          <template #content>
            <div class="assistant-notify">
              <p class="assistant-notify__title">{{ $t('assistant.notifySettings.title') }}</p>
              <p class="assistant-notify__hint">{{ $t('assistant.notifySettings.hint') }}</p>
              <div v-for="cat in NOTIFICATION_CATEGORIES" :key="cat" class="assistant-notify__row">
                <span>{{ $t(`assistant.notifySettings.categories.${cat}`) }}</span>
                <t-switch :value="prefs[cat]" :loading="saving[cat]" @change="(v: unknown) => toggle(cat, !!v)" />
              </div>
              <p class="assistant-notify__state">
                {{ bound ? $t('assistant.binding.bound', { platform: platformText }) : $t('assistant.binding.unbound') }}
              </p>
              <p class="assistant-notify__hint">{{ $t('assistant.notifySettings.wechatHint') }}</p>
            </div>
          </template>
        </t-popup>
        <t-button size="small" theme="primary" :loading="refreshing" @click="onRefresh">
          {{ $t('assistant.refreshProfile') }}
        </t-button>
      </div>
    </header>

    <div class="assistant-body">
      <RouterView />
    </div>

    <AssistantBindingModal v-model:visible="bindingOpen" />
  </div>
</template>

<script setup lang="ts">
/**
 * 助手模块布局：顶栏（品牌 + 顶部 Tab + 绑定状态与刷新）。
 *
 * 语音对话是首位 Tab 且是进入 Myra 的默认页（路由 redirect）。
 * 绑定状态在此层查询一次（useIMAccountBinding 单例），供头部小标与弹窗共享；
 * 画像待确认数从 summary 拉取，用于「画像」tab 的徽标。
 */
import { computed, onMounted, ref, watch } from 'vue'
import { RouterLink, RouterView, useRoute } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import AssistantBindingModal from '@/components/AssistantBindingModal.vue'
import { useIMAccountBinding } from '@/composables/useIMAccountBinding'
import { useNotificationPrefs, NOTIFICATION_CATEGORIES } from '@/composables/useNotificationPrefs'
import { getProfileSummary, refreshProfile } from '@/api/user-profile'

const { t } = useI18n()
const route = useRoute()
const { bound, pendingVerification, countdownText, platformText, ensureLoaded } = useIMAccountBinding()

// 主动通知开关（待办到期 / SOP 审批 / 自动化审批），按工作区隔离，每次打开弹层时校准。
const notifyOpen = ref(false)
const { prefs, saving, load: loadNotifyPrefs, toggle } = useNotificationPrefs()
watch(notifyOpen, (open) => {
  if (!open) return
  void loadNotifyPrefs()
})

const bindingOpen = ref(false)
const refreshing = ref(false)
const pendingCount = ref(0)

const tabs = computed(() => [
  { name: 'assistantVoice', label: t('assistant.tab.voice') },
  { name: 'assistantOverview', label: t('assistant.tab.overview') },
  { name: 'assistantProfile', label: t('assistant.tab.profile'), badge: pendingCount.value },
  { name: 'assistantLog', label: t('assistant.tab.log') },
])

type BindState = 'bound' | 'pending' | 'unbound'
const bindState = computed<BindState>(() => {
  if (pendingVerification.value) return 'pending'
  return bound.value ? 'bound' : 'unbound'
})
const bindStateText = computed(() => {
  if (bindState.value === 'pending') return t('assistant.binding.pending', { time: countdownText.value })
  if (bindState.value === 'bound') return t('assistant.binding.bound', { platform: platformText.value })
  return t('assistant.binding.unbound')
})

async function loadPending() {
  try {
    const res = await getProfileSummary()
    pendingCount.value = (res.domains ?? []).reduce(
      (n, d) => n + (d.items ?? []).filter((it) => it.unconfirmed).length,
      0,
    )
  } catch {
    // 徽标失败静默：不阻塞页面。
  }
}

async function onRefresh() {
  refreshing.value = true
  try {
    await refreshProfile()
    MessagePlugin.success(t('assistant.refreshQueued'))
    window.setTimeout(loadPending, 1500)
  } catch {
    MessagePlugin.error(t('assistant.refreshFailed'))
  } finally {
    refreshing.value = false
  }
}

onMounted(() => {
  void ensureLoaded()
  void loadPending()
})

// 切到画像页时刷新一次待确认数（确认/忽略后返回也生效）。
watch(() => route.name, (n) => {
  if (n === 'assistantProfile' || n === 'assistantOverview') void loadPending()
})
</script>

<style lang="less" scoped>
/* 壳层：纸感编辑风（令牌见 sop-tokens.css），顶栏单行吸顶，Tab 选中态为苔绿下划线 */
.assistant-shell {
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--sop-paper);
  color: var(--sop-ink);
}

.assistant-topbar {
  position: sticky;
  top: 0;
  z-index: var(--z-sticky);
  display: flex;
  align-items: center;
  gap: var(--app-space-5);
  height: 56px;
  padding: 0 var(--app-space-5);
  border-bottom: 1px solid var(--sop-line);
  background: color-mix(in srgb, var(--sop-paper) 90%, transparent);
  backdrop-filter: blur(10px) saturate(1.1);
}

.brand {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-2);
  white-space: nowrap;
}

.brand-mark {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  border: 1px solid var(--sop-ink);
  border-radius: var(--app-radius-pill);
  font-family: var(--sop-serif);
  font-size: var(--app-text-2xs);
  line-height: 1;
}

.brand-word {
  font-family: var(--sop-serif);
  font-size: var(--app-text-lg);
  font-weight: 600;
  letter-spacing: 0.04em;
}

.assistant-tabs {
  flex: 0 1 auto;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: var(--app-space-5);
  height: 100%;
  overflow-x: auto;
  overflow-y: hidden;
  scrollbar-width: none;

  &::-webkit-scrollbar {
    display: none;
  }
}

.assistant-tab {
  position: relative;
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 100%;
  color: var(--sop-muted);
  font-size: var(--app-text-sm);
  letter-spacing: 0.02em;
  text-decoration: none;
  white-space: nowrap;
  transition: color var(--app-motion-base);

  &:hover {
    color: var(--sop-ink);
  }

  &.is-active {
    color: var(--sop-ink);
    font-weight: 600;

    &::after {
      content: '';
      position: absolute;
      right: 0;
      bottom: 0;
      left: 0;
      height: 1.5px;
      background: var(--sop-moss);
    }
  }
}

.assistant-tab__badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 16px;
  height: 16px;
  padding: 0 5px;
  border-radius: var(--app-radius-pill);
  background: var(--sop-amber-bg);
  color: var(--sop-amber);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  font-weight: 600;
}

.topbar-actions {
  flex: 0 0 auto;
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

.bind-state {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 26px;
  padding: 0 9px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-pill);
  background: var(--sop-paper);
  font-size: var(--app-text-xs);
  color: var(--sop-ink-2);

  &__dot {
    width: 5px;
    height: 5px;
    border-radius: var(--app-radius-pill);
    background: var(--sop-line-2);
  }

  &.is-bound &__dot {
    background: var(--sop-moss-bright);
  }

  &.is-pending &__dot {
    background: var(--sop-amber);
  }
}

.assistant-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}

// 顶栏「通知设置」弹层（复用 useNotificationPrefs 的共享状态）
.assistant-notify {
  width: 280px;
  padding: 14px 16px;
  display: flex;
  flex-direction: column;
  gap: 8px;

  &__title {
    margin: 0;
    font-size: 13px;
    font-weight: 600;
    color: var(--td-text-color-primary);
  }

  &__hint {
    margin: 0;
    font-size: 12px;
    line-height: 1.6;
    color: var(--td-text-color-placeholder);
  }

  &__row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    font-size: 13px;
    color: var(--td-text-color-primary);
  }

  &__state {
    margin: 4px 0 0;
    padding-top: 10px;
    border-top: 1px solid var(--td-component-border);
    font-size: 12px;
    color: var(--td-text-color-secondary);
  }
}
</style>
