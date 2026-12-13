<template>
  <!-- 项目切换器：当前项 ✓ + 编号前缀，底部「＋ 新建项目…」 -->
  <t-dropdown
    :options="options"
    trigger="click"
    placement="bottom-right"
    attach="body"
    @click="onSelect"
  >
    <button class="sop-project-trigger" type="button">
      <span class="sop-project-label">{{ $t('sop.project.label') }}</span>
      <span class="sop-project-sep" />
      <span class="sop-project-name">{{ store.currentProject?.name || $t('sop.project.none') }}</span>
      <t-icon name="chevron-down" size="14px" />
    </button>
  </t-dropdown>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import { MessagePlugin } from 'tdesign-vue-next';
import { storeToRefs } from 'pinia';
import { useSopStore } from '@/stores/sop';

const emit = defineEmits<{ create: [] }>();

const { t } = useI18n();
const store = useSopStore();
const { projects } = storeToRefs(store);

const options = computed(() => [
  ...projects.value.map((project) => ({
    value: project.id,
    content: `${store.currentProjectId === project.id ? '✓ ' : ''}${project.name}（${project.code}）`,
  })),
  { value: '__create__', content: `＋ ${t('sop.project.createEllipsis')}` },
]);

async function onSelect(data: { value?: string | number }) {
  const value = String(data.value || '');
  if (!value) return;
  if (value === '__create__') {
    emit('create');
    return;
  }
  if (value === store.currentProjectId) return;
  try {
    await store.switchProject(value);
  } catch {
    MessagePlugin.error(t('sop.project.switchFailed'));
  }
}
</script>

<style lang="less" scoped>
/* 项目切换：胶囊外壳 + 竖线分段，跟顶部导航同一套纸感令牌 */
.sop-project-trigger {
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-2);
  max-width: 320px;
  height: 30px;
  padding: 0 var(--app-space-3);
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-pill);
  background: var(--sop-card);
  color: var(--sop-ink-2);
  font-size: var(--app-text-xs);
  cursor: pointer;
  transition:
    border-color var(--app-motion-base),
    box-shadow var(--app-motion-base);

  &:hover {
    border-color: var(--sop-line-2);
    box-shadow: 0 1px 0 rgba(22, 29, 24, 0.03);
  }
}

.sop-project-label {
  color: var(--sop-muted);
}

.sop-project-sep {
  width: 1px;
  height: 11px;
  background: var(--sop-line);
}

.sop-project-name {
  max-width: 200px;
  overflow: hidden;
  color: var(--sop-ink);
  font-weight: 600;
  letter-spacing: 0.01em;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
