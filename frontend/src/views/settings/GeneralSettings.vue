<template>
  <div class="general-settings">
    <div class="section-header">
      <h2>{{ $t('general.title') }}</h2>
      <p class="section-description">{{ $t('general.description') }}</p>
    </div>

    <div class="settings-group">
      <!-- 语言选择 -->
      <div class="setting-row">
        <div class="setting-info">
          <label>{{ $t('language.language') }}</label>
          <p class="desc">{{ $t('language.languageDescription') }}</p>
        </div>
        <div class="setting-control">
          <t-select
            v-model="localLanguage"
            :placeholder="$t('language.selectLanguage')"
            @change="handleLanguageChange"
            style="width: 280px;"
          >
            <t-option value="zh-CN" :label="$t('language.zhCN')">{{ $t('language.zhCN') }}</t-option>
            <t-option value="zh-TW" :label="$t('language.zhTW')">{{ $t('language.zhTW') }}</t-option>
            <t-option value="en-US" :label="$t('language.enUS')">{{ $t('language.enUS') }}</t-option>
            <t-option value="ru-RU" :label="$t('language.ruRU')">{{ $t('language.ruRU') }}</t-option>
            <t-option value="ko-KR" :label="$t('language.koKR')">{{ $t('language.koKR') }}</t-option>
            <t-option value="ja-JP" :label="$t('language.jaJP')">{{ $t('language.jaJP') }}</t-option>
          </t-select>
        </div>
      </div>

      <!-- 主题设置 -->
      <div class="setting-row">
        <div class="setting-info">
          <label>{{ $t('theme.theme') }}</label>
          <p class="desc">{{ $t('theme.themeDescription') }}</p>
        </div>
        <div class="setting-control">
          <t-select
            v-model="localTheme"
            style="width: 280px;"
            :placeholder="$t('theme.selectTheme')"
            @change="handleThemeChange"
          >
            <t-option value="light" :label="$t('theme.light')">{{ $t('theme.light') }}</t-option>
            <t-option value="dark" :label="$t('theme.dark')">{{ $t('theme.dark') }}</t-option>
            <t-option value="system" :label="$t('theme.system')">{{ $t('theme.system') }}</t-option>
          </t-select>
        </div>
      </div>

      <!-- 界面字体 -->
      <div class="setting-row">
        <div class="setting-info">
          <label>{{ $t('font.uiFont') }}</label>
          <p class="desc">{{ $t('font.uiFontDescription') }}</p>
        </div>
        <div class="setting-control setting-control--stacked">
          <t-select
            v-model="localSansFont"
            style="width: 280px;"
            :placeholder="$t('font.selectFont')"
            @change="handleSansFontChange"
          >
            <t-option
              v-for="opt in sansFontOptions"
              :key="opt.value"
              :value="opt.value"
              :label="opt.label"
            >
              <span :style="{ fontFamily: opt.preview }">{{ opt.label }}</span>
            </t-option>
          </t-select>
          <div class="font-preview" :style="{ fontFamily: currentSansStack }">
            {{ $t('font.sansPreview') }}
          </div>
        </div>
      </div>

      <!-- 代码字体 -->
      <div class="setting-row">
        <div class="setting-info">
          <label>{{ $t('font.monoFont') }}</label>
          <p class="desc">{{ $t('font.monoFontDescription') }}</p>
        </div>
        <div class="setting-control setting-control--stacked">
          <t-select
            v-model="localMonoFont"
            style="width: 280px;"
            :placeholder="$t('font.selectFont')"
            @change="handleMonoFontChange"
          >
            <t-option
              v-for="opt in monoFontOptions"
              :key="opt.value"
              :value="opt.value"
              :label="opt.label"
            >
              <span :style="{ fontFamily: opt.preview }">{{ opt.label }}</span>
            </t-option>
          </t-select>
          <div class="font-preview font-preview--mono" :style="{ fontFamily: currentMonoStack }">
            {{ $t('font.monoPreview') }}
          </div>
        </div>
      </div>

      <!-- 字体大小 -->
      <div class="setting-row">
        <div class="setting-info">
          <label>{{ $t('font.fontSize') }}</label>
          <p class="desc">{{ $t('font.fontSizeDescription') }}</p>
        </div>
        <div class="setting-control">
          <t-radio-group
            v-model="localFontSize"
            @change="handleFontSizeChange"
          >
            <t-radio-button value="small">{{ $t('font.size.small') }}</t-radio-button>
            <t-radio-button value="normal">{{ $t('font.size.normal') }}</t-radio-button>
            <t-radio-button value="large">{{ $t('font.size.large') }}</t-radio-button>
          </t-radio-group>
        </div>
      </div>

      <!-- 系统图标 -->
      <div class="setting-row">
        <div class="setting-info">
          <label>{{ $t('branding.systemIcon') }}</label>
          <p class="desc">{{ $t('branding.systemIconDescription') }}</p>
        </div>
        <div class="setting-control">
          <div class="brand-preview" :class="{ 'brand-preview--custom': customIcon }">
            <img v-if="customIcon" :src="customIcon" :alt="$t('branding.systemIcon')">
            <img v-else class="brand-preview__default" src="@/assets/img/weknora-animated.gif" alt="">
          </div>
          <input ref="iconInputRef" type="file" class="brand-file-input"
            accept="image/png,image/jpeg,image/webp,image/gif,image/svg+xml" @change="handleIconFileChange">
          <t-button theme="default" variant="outline" size="small" @click="pickIconFile">
            {{ $t('branding.changeIcon') }}
          </t-button>
          <t-button v-if="customIcon" theme="default" variant="text" size="small" @click="handleResetIcon">
            {{ $t('branding.resetIcon') }}
          </t-button>
        </div>
      </div>

      <!-- 系统名称 -->
      <div class="setting-row">
        <div class="setting-info">
          <label>{{ $t('branding.systemName') }}</label>
          <p class="desc">{{ $t('branding.systemNameDescription') }}</p>
        </div>
        <div class="setting-control">
          <t-input v-model="localSystemName" style="width: 280px;" :maxlength="SYSTEM_NAME_MAX_LENGTH"
            :placeholder="$t('branding.systemNamePlaceholder')" @change="handleSystemNameChange"
            @enter="handleSystemNameChange" />
          <t-button v-if="customName" theme="default" variant="text" size="small" @click="handleResetName">
            {{ $t('branding.resetName') }}
          </t-button>
        </div>
      </div>

      <HostApprovalDefaultSetting v-if="authStore.isLiteMode" />

      <!-- 自动下载更新开关 (Lite edition only) -->
      <div class="setting-row" v-if="authStore.isLiteMode">
        <div class="setting-info">
          <label>{{ $t('settings.autoCheckUpdate') }}</label>
          <p class="desc">{{ $t('settings.autoCheckUpdateDesc') }}</p>
        </div>
        <div class="setting-control">
          <t-switch
            v-model="isAutoCheckUpdateEnabled"
          />
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, computed, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import { normalizeMainLocale, setI18nLanguage } from '@/i18n'
import { useSettingsStore } from '@/stores/settings'
import { useAuthStore } from '@/stores/auth'
import { useTheme, type ThemeMode } from '@/composables/useTheme'
import { useBranding, SYSTEM_NAME_MAX_LENGTH } from '@/composables/useBranding'
import HostApprovalDefaultSetting from './components/HostApprovalDefaultSetting.vue'
import {
  useFont,
  SANS_STACKS,
  MONO_STACKS,
  visibleSansKeys,
  visibleMonoKeys,
  type FontKey,
  type MonoFontKey,
  type FontSizeKey,
} from '@/composables/useFont'

const { t, locale } = useI18n()
const settingsStore = useSettingsStore()
const authStore = useAuthStore()
const { currentTheme, setTheme } = useTheme()
const {
  customIcon,
  customName,
  systemName,
  setSystemIcon,
  resetSystemIcon,
  setSystemName,
  resetSystemName,
} = useBranding()
const {
  currentSans,
  currentMono,
  currentSize,
  setSansFont,
  setMonoFont,
  setFontSize,
} = useFont()

// 本地状态
const localLanguage = ref(locale.value || 'zh-CN')
const localTheme = ref<ThemeMode>(currentTheme.value)
const localSansFont = ref<FontKey>(currentSans.value)
const localMonoFont = ref<MonoFontKey>(currentMono.value)
const localFontSize = ref<FontSizeKey>(currentSize.value)
const localSystemName = ref(systemName.value)
const iconInputRef = ref<HTMLInputElement | null>(null)

// Keep the form in sync if preferences change externally (e.g. on user switch).
watch(locale, (val) => { if (val) localLanguage.value = val })
watch(currentTheme, (val) => { localTheme.value = val })
watch(currentSans, (val) => { localSansFont.value = val })
watch(currentMono, (val) => { localMonoFont.value = val })
watch(currentSize, (val) => { localFontSize.value = val })
watch(systemName, (val) => { localSystemName.value = val })

// 系统图标：仅接受常见图片格式，限制 512KB，转为 data URL 存入本地偏好
const MAX_ICON_FILE_SIZE = 512 * 1024
const ACCEPTED_ICON_TYPES = ['image/png', 'image/jpeg', 'image/webp', 'image/gif', 'image/svg+xml']

const pickIconFile = () => {
  iconInputRef.value?.click()
}

const handleIconFileChange = (event: Event) => {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  // 清空 value，允许重复选择同一文件
  input.value = ''
  if (!file) return
  if (!ACCEPTED_ICON_TYPES.includes(file.type)) {
    MessagePlugin.error(t('branding.iconInvalidType'))
    return
  }
  if (file.size > MAX_ICON_FILE_SIZE) {
    MessagePlugin.error(t('branding.iconTooLarge'))
    return
  }
  const reader = new FileReader()
  reader.onload = () => {
    if (typeof reader.result === 'string' && setSystemIcon(reader.result)) {
      MessagePlugin.success(t('branding.iconSaved'))
    } else {
      MessagePlugin.error(t('branding.iconReadFailed'))
    }
  }
  reader.onerror = () => MessagePlugin.error(t('branding.iconReadFailed'))
  reader.readAsDataURL(file)
}

const handleResetIcon = () => {
  resetSystemIcon()
  MessagePlugin.success(t('branding.iconReset'))
}

// 失焦/回车时提交；提交后回写归一化后的名称（空值或默认名称会回退为「天禄」）
const handleSystemNameChange = () => {
  setSystemName(localSystemName.value)
  localSystemName.value = systemName.value
}

const handleResetName = () => {
  resetSystemName()
  localSystemName.value = systemName.value
}

const sansFontOptions = computed<{ value: FontKey; label: string; preview: string }[]>(() =>
  visibleSansKeys().map((key) => ({
    value: key,
    label: t(`font.sans.${key}`),
    preview: SANS_STACKS[key],
  })),
)

const monoFontOptions = computed<{ value: MonoFontKey; label: string; preview: string }[]>(() =>
  visibleMonoKeys().map((key) => ({
    value: key,
    label: t(`font.mono.${key}`),
    preview: MONO_STACKS[key],
  })),
)

// Live preview stacks, driven by the local form refs so the preview row
// updates immediately on selection — even before handleSansFontChange
// commits the choice to the global store and writes the CSS variable.
const currentSansStack = computed(() => SANS_STACKS[localSansFont.value] ?? SANS_STACKS.system)
const currentMonoStack = computed(() => MONO_STACKS[localMonoFont.value] ?? MONO_STACKS.system)

// 自动检查更新状态
const isAutoCheckUpdateEnabled = computed({
  get: () => settingsStore.isAutoCheckUpdateEnabled,
  set: (val) => {
    settingsStore.toggleAutoCheckUpdate(val)
    if (val) {
      // @ts-ignore
      if (window.go && window.go.main && window.go.main.App && window.go.main.App.AutoCheckForUpdates) {
        // @ts-ignore
        window.go.main.App.AutoCheckForUpdates()
      }
    }
  }
})

// 初始化加载
onMounted(async () => {
  // 从 localStorage 加载语言设置
  const savedLocale = localStorage.getItem('locale')
  if (savedLocale) {
    try {
      localLanguage.value = await setI18nLanguage(savedLocale)
    } catch {
      localLanguage.value = locale.value
    }
  } else {
    localLanguage.value = locale.value
  }
})

// 处理语言变化
const handleLanguageChange = async () => {
  const requested = normalizeMainLocale(localLanguage.value)
  try {
    const applied = await setI18nLanguage(requested)
    localLanguage.value = applied
    if (applied === requested) {
      MessagePlugin.success(t('language.languageSaved'))
    }
  } catch (err) {
    localLanguage.value = locale.value
    console.error('[WeKnora] Failed to switch language:', err)
    MessagePlugin.error(t('common.failed'))
  }
}

// 处理主题变化
const handleThemeChange = (val: ThemeMode) => {
  if (!setTheme(val)) {
    // Setter rejected the value (validation guard); roll the form back to
    // the canonical state so the UI doesn't drift.
    localTheme.value = currentTheme.value
    return
  }
}

// 处理字体变化
const handleSansFontChange = (val: FontKey) => {
  if (!setSansFont(val)) {
    localSansFont.value = currentSans.value
    return
  }
}

const handleMonoFontChange = (val: MonoFontKey) => {
  if (!setMonoFont(val)) {
    localMonoFont.value = currentMono.value
    return
  }
}

const handleFontSizeChange = (val: FontSizeKey) => {
  if (!setFontSize(val)) {
    localFontSize.value = currentSize.value
    return
  }
}
</script>

<style lang="less" scoped>
@import (reference) '@/components/css/settings-section.less';

.general-settings {
  width: 100%;
}

.section-header {
  .settings-section-header();
}

.settings-group {
  display: flex;
  flex-direction: column;
  gap: 0;
}

.setting-row {
  .setting-row();
}

.setting-info {
  .setting-info();
}

.setting-control {
  .setting-control();
}

// When a font picker is rendered, stack the select on top of a live
// preview line so the user can verify their choice without hunting for
// an API Info page or a code block.
.setting-control--stacked {
  flex-direction: column;
  align-items: flex-end;
  gap: 8px;
}

.brand-preview {
  width: 108px;
  height: 36px;
  flex: none;
  display: flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;

  img {
    max-width: 100%;
    max-height: 100%;
    object-fit: contain;
  }

  // 自定义图标：方形描边预览框
  &--custom {
    width: 40px;
    height: 40px;
    border: 1px solid var(--td-component-stroke);
    border-radius: var(--app-radius-sm);
    background: var(--td-bg-color-container);
  }
}

// 深色模式下默认 Logo 需反色，自定义图标保持原色
:global(html[theme-mode="dark"]) .brand-preview__default {
  filter: invert(1) hue-rotate(180deg);
}

.brand-file-input {
  display: none;
}

.font-preview {
  width: 280px;
  padding: 8px 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--td-radius-medium);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-primary);
  font-size: var(--app-text-base);
  line-height: 1.4;
  text-align: left;
  box-sizing: border-box;

  &--mono {
    // Harden the preview against wrap-around for long monospace samples.
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
}
</style>
