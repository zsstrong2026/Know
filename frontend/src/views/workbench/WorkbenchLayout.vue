<template>
  <!-- 工作台壳：左侧二级导航 + 右侧内容区；BlockSuite 只随条目编辑页异步加载 -->
  <div class="workbench-shell" :style="editorStyle" :data-canvas-scheme="editorPrefs.canvasScheme">
    <WorkbenchNav :active-folder-id="activeFolderId" @created="onCreated" />
    <main class="workbench-main">
      <!-- 页面顶栏：与设计稿一致的 52px 面包屑栏，给每个模块一个固定定位 -->
      <header class="wb-topbar">
        <div class="wb-crumb">
          <span>{{ t('workbench.nav.title') }}</span>
          <span class="sep">/</span>
          <b>{{ crumbLabel }}</b>
        </div>
        <!-- 页面级动作挂载点：模块用 Teleport 把操作收进顶栏（设计稿 .top-acts） -->
        <div class="wb-topbar-acts" data-workbench-topbar-acts />
        <span class="wb-today">{{ todayLabel }}</span>
        <span class="wb-avatar" aria-hidden="true">墨</span>
      </header>
      <!-- 语义检索提示（§5.4）：工作库还没有向量索引，但空间里有可用 Embedding 模型 -->
      <div v-if="showSemanticHint" class="semantic-hint" role="status">
        <t-icon name="info-circle" size="14px" />
        <span class="semantic-text">{{ $t('workbench.semantic.hint') }}</span>
        <t-button size="small" variant="text" :loading="semanticBusy" @click="enableSemantic">
          {{ $t('workbench.semantic.enable') }}
        </t-button>
        <button class="semantic-close" type="button" :aria-label="$t('workbench.semantic.dismiss')" @click="dismissSemantic">
          <t-icon name="close" size="12px" />
        </button>
      </div>
      <WorkbenchNoticeBanner
        :notices="store.notices"
        @read="onNoticeRead"
        @read-all="onNoticeReadAll"
      />
      <RouterView />
    </main>
  </div>
</template>

<script setup lang="ts">
/**
 * 工作台布局。
 *
 * 职责只有三段：二级导航、内容出口、进入时拉一次 bootstrap 与文件夹树。
 * 刻意不静态 import 任何 @blocksuite/*，保证首屏不加载编辑器代码。
 *
 * 编辑器偏好在这里以 CSS 变量 + data 属性的形式挂在根节点上：
 * 只影响渲染，不写 Y.Doc、不产生 snapshot_version（§9.14.3）。
 */
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import { RouterView } from 'vue-router'
import WorkbenchNav from './components/WorkbenchNav.vue'
import WorkbenchNoticeBanner from './components/WorkbenchNoticeBanner.vue'
import { useWorkbenchStore } from '@/stores/workbench'
import { useWorkbenchPrefs } from '@/workbench/use-workbench-prefs'
import { requestSemanticIndex } from '@/api/workbench'
import { WORKBENCH_ERROR, workbenchErrorCode } from '@/workbench/error-code'
// 原生 button 兜底外观：组件内 scoped 写不出 0 优先级规则，见文件头注释
import './workbench-buttons.css'
// 墨匣纸感样式层：六个重设计页面共用，统一收口在 .wb-paper 作用域内
import './workbench-paper.less'

const route = useRoute()
const { t } = useI18n()
const store = useWorkbenchStore()
const { editorPrefs, editorStyle } = useWorkbenchPrefs()

const activeFolderId = computed(() => String(route.params.folderId ?? ''))

/** 顶栏面包屑：路由名 → 页面文案，未命中的路由不显示末级 */
const BREADCRUMB_KEYS: Record<string, string> = {
  workbenchRecent: 'workbench.nav.recent',
  workbenchJournals: 'workbench.nav.journals',
  workbenchJournalDay: 'workbench.nav.journals',
  workbenchDatabases: 'workbench.nav.databases',
  workbenchInsights: 'workbench.nav.insights',
  workbenchSummaries: 'workbench.nav.summaries',
  workbenchMeetings: 'workbench.nav.meetings',
  workbenchMeetingDetail: 'workbench.nav.meetings',
  workbenchFavorites: 'workbench.nav.favorites',
  workbenchTemplates: 'workbench.nav.templates',
  workbenchTrash: 'workbench.nav.trash',
  workbenchFolder: 'workbench.nav.folders',
  workbenchItem: 'workbench.item.document',
  workbenchSettings: 'workbench.settings.title',
}
const crumbLabel = computed(() => {
  const key = BREADCRUMB_KEYS[String(route.name ?? '')]
  return key ? t(key) : ''
})

/** 顶栏右侧日期：等宽小字，与页面里的简报日期同口径 */
const todayLabel = computed(() => {
  const now = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${now.getFullYear()} / ${pad(now.getMonth() + 1)} / ${pad(now.getDate())}`
})

/** 语义检索提示：bootstrap 判定为需要且用户没有主动关掉（§5.4）。 */
const semanticDismissed = ref(false)
const semanticBusy = ref(false)
const showSemanticHint = computed(
  () => Boolean(store.bootstrap?.needs_semantic_index) && !semanticDismissed.value,
)

function dismissSemantic() {
  semanticDismissed.value = true
}

/**
 * 启用语义检索：绑定默认 Embedding 模型并重建索引。
 *
 * 成功只提示入队条数，不做前端索引进度模拟 —— 进度以知识库的
 * processing_count 为准（§5.4 第 4 步）。
 */
async function enableSemantic() {
  semanticBusy.value = true
  try {
    const result = await requestSemanticIndex()
    MessagePlugin.success(t('workbench.semantic.enabled', { count: result.queued }))
    semanticDismissed.value = true
    await store.fetchBootstrap()
  } catch (error) {
    if (workbenchErrorCode(error) === WORKBENCH_ERROR.noEmbeddingModel) {
      MessagePlugin.warning(t('workbench.semantic.noModel'))
    } else {
      MessagePlugin.error(t('workbench.semantic.failed'))
    }
  } finally {
    semanticBusy.value = false
  }
}

onMounted(async () => {
  // bootstrap 失败通常意味着工作知识库不可用（未登录/无成员权限），
  // 此时只提示一次，列表页自己会显示空态，不阻塞导航。
  try {
    await store.fetchBootstrap()
  } catch {
    MessagePlugin.warning(t('workbench.editor.loadFailed'))
  }
  try {
    await store.fetchFolders()
  } catch {
    // 文件夹树拉取失败不影响条目列表，静默降级为空树。
  }
  // 通知是用户级资源（tenantless），独立拉取：失败只是不显示通知条。
  void store.fetchNotices()
})

/** 导航栏新建条目后，子列表页需要重新拉取；用事件触发一次即可。 */
function onCreated() {
  window.dispatchEvent(new CustomEvent('workbench:items-changed'))
}

function onNoticeRead(id: string) {
  void store.markNoticeRead(id)
}

function onNoticeReadAll() {
  void store.markAllNoticesRead()
}
</script>

<style lang="less" scoped>
.workbench-shell {
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  /* 纸感底色：设计稿整页是白纸，导航卡靠发丝线浮在上面，不再用灰色页面底 */
  background: var(--sop-paper);
}

/* 画布配色（§9.14.2）：只改 Edgeless 的背景与网格变量，不重着色已有元素。
   app 保持主题自带值，因此这里只覆盖 plain / contrast 两种。 */
.workbench-shell[data-canvas-scheme='plain'] {
  --affine-edgeless-grid-color: transparent;
}

.workbench-shell[data-canvas-scheme='contrast'] {
  --affine-edgeless-grid-color: var(--td-text-color-placeholder);
}

/* 纯白底色只挂在画布视口上：它同时是页面 / 数据库的通用底色变量，
   若写在壳上会串到文档页与事项页，深色主题下把整页刷成白色。 */
.workbench-shell[data-canvas-scheme='plain'] :deep(.affine-edgeless-viewport),
.workbench-shell[data-canvas-scheme='contrast'] :deep(.affine-edgeless-viewport) {
  --affine-background-primary-color: #ffffff;
}

.workbench-main {
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

/* 顶栏：与设计稿 .topbar 同规格（52px、发丝底边、半透明纸面） */
.wb-topbar {
  display: flex;
  align-items: center;
  gap: var(--app-space-3);
  flex: none;
  height: 52px;
  padding: 0 var(--app-space-6);
  border-bottom: 1px solid var(--sop-line);
  background: color-mix(in srgb, var(--sop-card) 90%, transparent);
  backdrop-filter: blur(8px);
}

.wb-crumb {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.1em;
  color: var(--sop-muted);
}

.wb-crumb b {
  color: var(--sop-ink-2);
  font-weight: 500;
  letter-spacing: 0.06em;
}

.wb-crumb .sep {
  color: var(--sop-line-2);
}

.spacer {
  flex: 1;
}

/* 顶栏动作区：紧跟面包屑，左侧一条细分隔线；没有页面动作时只占用剩余空间 */
.wb-topbar-acts {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 2px;
  margin-left: var(--app-space-1);
  padding-left: var(--app-space-3);
  border-left: 1px solid var(--sop-line);
}

.wb-today {
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.06em;
  color: var(--sop-muted);
}

.wb-avatar {
  width: 28px;
  height: 28px;
  flex: none;
  display: grid;
  place-items: center;
  border: 1px solid color-mix(in srgb, var(--sop-moss) 20%, transparent);
  border-radius: var(--app-radius-pill);
  background: var(--sop-moss-tint);
  color: var(--sop-moss);
  font-family: var(--sop-serif);
  font-size: var(--app-text-xs);
}

/* 语义检索提示条：与通知条同一视觉层级，但不抢内容区高度 */
.semantic-hint {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  margin: 10px 16px 0;
  padding: 8px 12px;
  border: 1px solid var(--td-brand-color-2);
  border-radius: var(--app-radius-lg);
  background: var(--td-brand-color-1);
  color: var(--td-text-color-primary);
  font-size: var(--app-text-sm);
}

.semantic-text {
  flex: 1;
  min-width: 0;
}

.semantic-close {
  display: grid;
  place-items: center;
  width: 20px;
  height: 20px;
  flex: none;
  border-radius: var(--app-radius-pill);
  color: var(--td-text-color-placeholder);

  &:hover {
    background: var(--td-bg-color-container-hover);
  }
}
</style>
