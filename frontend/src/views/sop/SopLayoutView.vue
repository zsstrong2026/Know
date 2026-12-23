<template>
  <!-- SOP 工作台壳：品牌标识 + 五个文本 Tab（选中态下划线）+ 右侧项目切换与更多菜单 -->
  <div class="sop-shell">
    <header class="sop-topbar">
      <div class="sop-brand">
        <span class="sop-brand-mark">S</span>
        <span class="sop-brand-word">{{ t('sop.shell.title') }}</span>
      </div>

      <nav class="sop-tabs" :aria-label="t('sop.shell.title')">
        <RouterLink
          v-for="tab in tabs"
          :key="tab.name"
          class="sop-tab"
          :class="{ 'is-active': activeTab === tab.key }"
          :to="{ name: tab.name }"
        >
          <span>{{ t(tab.labelKey) }}</span>
          <span v-if="tab.key === 'approvals' && approvalCount > 0" class="sop-tab-dot">
            {{ approvalCount }}
          </span>
        </RouterLink>
      </nav>

      <div class="sop-actions">
        <t-button size="small" variant="outline" @click="refVisible = true">引用编译知识</t-button>
        <ProjectSwitcher @create="createVisible = true" />
        <t-dropdown
          :options="moreOptions"
          trigger="click"
          placement="bottom-right"
          attach="body"
          @click="onMoreAction"
        >
          <button class="sop-icon-btn" type="button" :aria-label="t('sop.shell.more')">
            <t-icon name="more" size="16px" />
          </button>
        </t-dropdown>
      </div>
    </header>

    <section class="sop-main">
      <div v-if="!loadingProjects && !projects.length" class="sop-empty">
        <div class="sop-empty-title">{{ t('sop.shell.noProject') }}</div>
        <div class="sop-empty-hint">{{ t('sop.shell.noProjectHint') }}</div>
        <t-button theme="primary" @click="createVisible = true">
          {{ t('sop.project.create') }}
        </t-button>
      </div>
      <RouterView v-else />
    </section>

    <ProjectCreateModal v-model:visible="createVisible" @created="onProjectCreated" />
    <CompileReferenceDrawer :visible="refVisible" @close="refVisible = false" />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRoute, useRouter } from 'vue-router';
import { storeToRefs } from 'pinia';
import { MessagePlugin } from 'tdesign-vue-next';
import { useSopStore } from '@/stores/sop';
import ProjectSwitcher from './components/ProjectSwitcher.vue';
import ProjectCreateModal from './components/ProjectCreateModal.vue';
import CompileReferenceDrawer from '@/components/CompileReferenceDrawer.vue';

const tabs = [
  { key: 'items', name: 'sopItems', labelKey: 'sop.shell.tabItems' },
  { key: 'runs', name: 'sopRuns', labelKey: 'sop.shell.tabRuns' },
  { key: 'approvals', name: 'sopApprovals', labelKey: 'sop.shell.tabApprovals' },
  { key: 'tasks', name: 'sopTasks', labelKey: 'sop.shell.tabTasks' },
  { key: 'templates', name: 'sopTemplates', labelKey: 'sop.shell.tabTemplates' },
] as const;

const router = useRouter();
const route = useRoute();
const { t } = useI18n();
const store = useSopStore();
const { projects, loadingProjects, approvalCount } = storeToRefs(store);

const createVisible = ref(false);
const refVisible = ref(false);
let addedWhileMounted = true;
let stopApprovals: (() => void) | null = null;

const activeTab = computed(() => (route.meta.sopTab as string) || 'items');

const moreOptions = computed(() => [
  { content: t('sop.settings.projectTitle'), value: 'project' },
  { content: t('sop.shell.executorSettings'), value: 'settings' },
]);

onMounted(async () => {
  addedWhileMounted = true;
  try {
    await store.loadProjects();
  } catch {
    if (addedWhileMounted) MessagePlugin.error(t('sop.shell.loadProjectsFailed'));
    return;
  }
  if (!store.currentProjectId || !addedWhileMounted) return;
  await Promise.all([
    // 统计带与审批角标各自兜底：任一失败都不该让工作台停在「加载失败」
    store.loadStats().catch(() => undefined),
    store.loadApprovals().catch(() => undefined),
  ]);
  // 组件可能在请求期间已卸载：此时绝不能再起 interval（否则永远清不掉）
  if (!addedWhileMounted) return;
  stopApprovals = store.startPolling(() => store.loadApprovals(), 60_000);
});

onUnmounted(() => {
  addedWhileMounted = false;
  stopApprovals?.();
});

// 切换项目时由 store.switchProject 负责重载审批，这里不再重复请求

function onMoreAction(data: { value?: string | number }) {
  if (data.value === 'project') {
    void router.push({ name: 'sopProjectSettings' });
    return;
  }
  if (data.value === 'settings') {
    void router.push({ name: 'sopSettings' });
  }
}

function onProjectCreated() {
  const name = store.currentProject?.name || '';
  MessagePlugin.success(t('sop.project.createSuccess', { name }));
  void router.push({ name: 'sopItems' });
}
</script>

<style lang="less" scoped>
/* 壳层：白底 + 发丝分割线，与事项详情等页面共用同一套 --sop-* 令牌 */
.sop-shell {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--sop-paper);
  color: var(--sop-ink);
}

.sop-topbar {
  position: sticky;
  top: 0;
  z-index: var(--z-sticky);
  display: flex;
  align-items: center;
  gap: var(--app-space-6);
  height: 56px;
  padding: 0 var(--app-space-8);
  border-bottom: 1px solid var(--sop-line);
  background: color-mix(in srgb, var(--sop-paper) 90%, transparent);
  backdrop-filter: blur(10px) saturate(1.1);
}

/* 品牌：一个圆形字母标 + 衬线字重的工作台名，作为整页唯一的大写标记 */
.sop-brand {
  display: inline-flex;
  flex: 0 0 auto;
  align-items: baseline;
  gap: 9px;
  white-space: nowrap;
}

.sop-brand-mark {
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
  transform: translateY(1px);
}

.sop-brand-word {
  font-family: var(--sop-serif);
  font-size: var(--app-text-base);
  letter-spacing: 0.04em;
}

/* Tab：纯文本 + 选中下划线，不再用胶囊底，把视觉重量留给页面内的卡片 */
.sop-tabs {
  flex: 0 1 auto;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: var(--app-space-6);
  height: 100%;
  overflow-x: auto;
  overflow-y: hidden;
  scrollbar-width: none;

  &::-webkit-scrollbar {
    display: none;
  }
}

.sop-tab-legacy {
  padding: 0 4px;
  border-radius: var(--app-radius-xs);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-placeholder);
  font-size: 10px;
  line-height: 1.4;
}

.sop-tab {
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

    &::after {
      content: '';
      position: absolute;
      right: 0;
      bottom: -1px;
      left: 0;
      height: 1.5px;
      background: var(--sop-moss);
    }
  }
}

/* 审批角标：红点计数，仅审批中心使用 */
.sop-tab-dot {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 15px;
  height: 15px;
  padding: 0 4px;
  border-radius: var(--app-radius-pill);
  background: var(--sop-red);
  color: #fff;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  line-height: 1;
}

.sop-actions {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  margin-left: auto;
}

.sop-icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  border: 1px solid transparent;
  border-radius: var(--app-radius-md);
  background: none;
  color: var(--sop-muted);
  cursor: pointer;
  transition:
    color var(--app-motion-base),
    border-color var(--app-motion-base),
    background-color var(--app-motion-base);

  &:hover {
    border-color: var(--sop-line);
    background: var(--sop-card);
    color: var(--sop-ink);
  }
}

.sop-main {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  // 只允许纵向滚动：页面内容哪怕有几像素横向溢出，也不该在底部露出横向滚动条灰色轨道
  // 需要横向滚动的区域（看板、宽表格）都在各自内部包了 overflow-x:auto 的容器
  overflow-x: hidden;
  overflow-x: clip;
  overflow-y: auto;
  // 滚动条同样不画：各 Tab 自带的滚动层都已隐藏，这里再画一条会让
  // 在 main 里滚动的页面（模板 / 审批 / 运行详情）比别的页窄 15px
  scrollbar-width: none;

  &::-webkit-scrollbar {
    width: 0;
    height: 0;
  }
}

.sop-empty {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-2);
  padding: 48px 24px;
}

.sop-empty-title {
  color: var(--sop-ink);
  font-size: var(--app-text-lg);
  font-weight: 600;
}

.sop-empty-hint {
  margin-bottom: var(--app-space-3);
  color: var(--sop-muted);
}
</style>
