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
        <button type="button" class="mar-ts mono" @click.stop="emit('seek')">
          {{ formatMeetingTimestamp(item.atMs) }}
        </button>
        <span v-if="item.owner?.trim()" class="mar-ref">{{ item.owner.trim() }}</span>
        <span v-else class="mar-ref is-amber">{{ t('workbench.meeting.detail.actions.ownerMissing') }}</span>
        <span v-if="item.due?.trim()" class="mar-ref">
          {{ t('workbench.meeting.detail.actions.due', { date: item.due.trim() }) }}
        </span>
        <span v-if="item.evidence" class="mar-evidence">原话：{{ item.evidence }}</span>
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
/* 原型 .todo：一行的纸卡，勾选 + 描述 + 引用信息 */
.mar {
  display: flex;
  gap: 9px;
  padding: 9px 10px;
  margin-bottom: 7px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-md);
  background: var(--sop-card);
}

.mar-chk {
  flex: none;
  width: 14px;
  height: 14px;
  margin-top: 2px;
  display: grid;
  place-items: center;
  border: 1.5px solid var(--sop-line-2);
  border-radius: var(--app-radius-xs);
  color: #fff;

  .mar.is-on & {
    background: var(--sop-moss);
    border-color: var(--sop-moss);
  }
}

.mar-body {
  flex: 1;
  min-width: 0;
}

.mar-desc {
  font-size: var(--app-text-xs);
  line-height: 1.7;
  color: var(--sop-ink);

  .mar.is-on & {
    color: var(--sop-muted);
    text-decoration: line-through;
    text-decoration-color: var(--sop-line-2);
  }
}

.mar-refs {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 7px;
  margin-top: 4px;
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

/* 负责人 / 截止：纯文字，不再做胶囊，避免和状态标签抢注意力 */
.mar-ref {
  &.is-amber {
    color: var(--sop-amber);
  }
}

.mar-ts {
  padding: 0 4px;
  border-radius: var(--app-radius-xs);
  background: var(--sop-moss-tint);
  color: var(--sop-moss);
  font-family: var(--sop-mono);
  line-height: 17px;
  cursor: pointer;

  &:hover {
    background: color-mix(in srgb, var(--sop-moss) 14%, transparent);
  }
}

.mono {
  font-variant-numeric: tabular-nums;
}

/* 原话证据：弱化成一行省略，避免长句把引用行撑开 */
.mar-evidence {
  min-width: 0;
  max-width: 30em;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-family: var(--app-font-family);
  font-size: var(--app-text-2xs);
  color: var(--sop-line-2);
}
</style>
