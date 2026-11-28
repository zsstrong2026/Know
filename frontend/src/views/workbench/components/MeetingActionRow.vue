<template>
  <!--
    单条事项候选（对齐原型 .ai-row）：勾选 / 描述 / 负责人 / 截止 / 证据 / 时间点。
    纪要底部预览与事项 Tab 共用同一行，避免两处排版与字段口径漂移。
  -->
  <div class="mar" :class="{ 'is-on': checked, 'is-static': !selectable }">
    <button
      v-if="selectable"
      type="button"
      class="mar-chk"
      role="checkbox"
      :aria-checked="checked"
      :aria-label="item.description"
      @click.stop="emit('toggle')"
    >
      <t-icon v-if="checked" name="check" size="12px" />
    </button>
    <div class="mar-body">
      <div class="mar-desc">{{ item.description }}</div>
      <div class="mar-refs">
        <span v-if="item.owner?.trim()" class="mar-chip">
          <t-icon name="user" size="11px" />{{ item.owner.trim() }}
        </span>
        <span v-else class="mar-chip is-amber">{{ t('workbench.meeting.detail.actions.ownerMissing') }}</span>
        <span v-if="item.due?.trim()" class="mar-chip">
          {{ t('workbench.meeting.detail.actions.due', { date: item.due.trim() }) }}
        </span>
        <button type="button" class="mar-ts mono" @click.stop="emit('seek')">
          {{ formatMeetingTimestamp(item.atMs) }}
        </button>
        <span v-if="item.evidence" class="mar-evidence">“{{ item.evidence }}”</span>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
/**
 * 事项行。
 *
 * 勾选状态由父层持有：纪要预览里只是展示，事项 Tab 里要参与「同步事项」的
 * 选择集，状态放在子组件里会变成两份真相。
 */
import { useI18n } from 'vue-i18n'
import { formatMeetingTimestamp } from '@/workbench/meeting-slice'
import type { MeetingActionItem } from '@/types/workbench'

defineProps<{
  item: MeetingActionItem
  checked: boolean
  /** 纪要预览里不可勾选：那里只做「前 3 条」的展示 */
  selectable?: boolean
}>()

const emit = defineEmits<{
  toggle: []
  /** 点时间点：走详情页的 seekTo，与时间轴同一条跳播路径 */
  seek: []
}>()

const { t } = useI18n()
</script>

<style lang="less" scoped>
/* 原型 .ai-row */
.mar {
  display: flex;
  gap: 10px;
  padding: 10px 11px;
  margin-bottom: 8px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
}

.mar-chk {
  flex: none;
  width: 16px;
  height: 16px;
  margin-top: 2px;
  display: grid;
  place-items: center;
  border: 1.5px solid var(--td-component-stroke);
  border-radius: var(--app-radius-xs);
  color: #fff;

  .mar.is-on & {
    background: var(--td-brand-color);
    border-color: var(--td-brand-color);
  }
}

.mar-body {
  flex: 1;
  min-width: 0;
}

.mar-desc {
  font-size: var(--app-text-sm);
  line-height: 1.7;
  color: var(--td-text-color-primary);
}

.mar-refs {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  margin-top: 6px;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.mar-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 0 6px;
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
  line-height: 18px;

  &.is-amber {
    background: var(--td-warning-color-1);
    color: var(--td-warning-color-7);
  }
}

.mar-ts {
  padding: 0 5px;
  border-radius: var(--app-radius-xs);
  background: var(--td-brand-color-1);
  color: var(--td-brand-color-7);
  font-family: var(--app-font-mono, monospace);
  line-height: 18px;

  &:hover {
    background: var(--td-brand-color-2);
  }
}

.mono {
  font-variant-numeric: tabular-nums;
}

.mar-evidence {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--td-text-color-placeholder);
}
</style>
