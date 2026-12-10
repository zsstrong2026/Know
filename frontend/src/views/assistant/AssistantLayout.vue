<template>
  <!-- 助手模块壳：页面标题 + 顶部 tab + 头部绑定状态；内容交给子路由 -->
  <div class="assistant-shell">
    <header class="assistant-head">
      <div class="assistant-head__titles">
        <h1>{{ $t('assistant.title') }}</h1>
        <p class="assistant-head__sub">{{ subtitle }}</p>
      </div>
      <div class="assistant-head__actions">
        <span class="bind-state" :class="`is-${bindState}`">
          <i class="bind-state__dot" />
          {{ bindStateText }}
        </span>
        <t-button size="small" variant="outline" @click="bindingOpen = true">
          {{ bound ? $t('assistant.binding.manage') : $t('assistant.binding.bind') }}
        </t-button>
        <t-button size="small" theme="primary" :loading="refreshing" @click="onRefresh">
          {{ $t('assistant.refreshProfile') }}
        </t-button>
      </div>
    </header>

    <nav class="assistant-tabs">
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

    <div class="assistant-body">
      <RouterView />
    </div>

    <AssistantBindingModal v-model:visible="bindingOpen" />
  </div>
</template>

<script setup lang="ts">
/**
 * 助手模块布局：标题 + 顶部 tab（概览/画像/记录）+ 头部绑定状态小标。
 *
 * 绑定状态在此层查询一次（useIMAccountBinding 单例），供头部小标与弹窗共享；
 * 画像待确认数从 summary 拉取，用于「画像」tab 的徽标。
 */
import { computed, onMounted, ref, watch } from 'vue'
import { RouterLink, RouterView, useRoute } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import AssistantBindingModal from '@/components/AssistantBindingModal.vue'
import { useIMAccountBinding } from '@/composables/useIMAccountBinding'
import { getProfileSummary, refreshProfile } from '@/api/user-profile'

const { t } = useI18n()
const route = useRoute()
const { bound, pendingVerification, countdownText, platformText, ensureLoaded } = useIMAccountBinding()

const bindingOpen = ref(false)
const refreshing = ref(false)
const pendingCount = ref(0)

const tabs = computed(() => [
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

const subtitle = computed(() => {
  if (route.name === 'assistantProfile') return t('assistant.subtitle.profile')
  if (route.name === 'assistantLog') return t('assistant.subtitle.log')
  return t('assistant.subtitle.overview')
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
.assistant-shell {
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--td-bg-color-container);
}

.assistant-head {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 16px 20px 12px;
  border-bottom: 1px solid var(--td-component-border);

  &__titles h1 {
    margin: 0;
    font-size: 20px;
    font-weight: 650;
    letter-spacing: -0.01em;
    color: var(--td-text-color-primary);
  }

  &__sub {
    margin: 3px 0 0;
    font-size: 12px;
    color: var(--td-text-color-placeholder);
  }

  &__actions {
    margin-left: auto;
    display: flex;
    align-items: center;
    gap: 8px;
  }
}

.bind-state {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 26px;
  padding: 0 9px;
  border-radius: 999px;
  border: 1px solid var(--td-component-border);
  background: var(--td-bg-color-container);
  font-size: 11px;
  color: var(--td-text-color-secondary);

  &__dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--td-gray-color-6);
  }

  &.is-bound &__dot { background: var(--td-success-color); }
  &.is-pending &__dot { background: var(--td-warning-color); }
  &.is-unbound &__dot { background: var(--td-gray-color-6); }
}

.assistant-tabs {
  display: flex;
  gap: 2px;
  padding: 0 20px;
  border-bottom: 1px solid var(--td-component-border);
}

.assistant-tab {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 38px;
  padding: 0 10px;
  margin-bottom: -1px;
  border-bottom: 2px solid transparent;
  font-size: 13px;
  color: var(--td-text-color-secondary);
  text-decoration: none;

  &.is-active {
    color: var(--td-brand-color);
    font-weight: 600;
    border-bottom-color: var(--td-brand-color);
  }

  &__badge {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-width: 16px;
    height: 16px;
    padding: 0 5px;
    border-radius: 999px;
    background: var(--td-warning-color);
    color: #fff;
    font-size: 10px;
    font-weight: 600;
  }
}

.assistant-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}
</style>
