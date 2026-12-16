<template>
  <t-popup
    v-model:visible="visible"
    trigger="click"
    placement="top-left"
    :overlay-inner-class-name="'meeting-mention-popup'"
  >
    <t-button size="small" shape="circle" variant="outline" class="mention-trigger">@</t-button>
    <template #content>
      <div class="mention-list">
        <div
          v-for="p in agentParticipants"
          :key="p.agent_id"
          class="meeting-mention-item"
          @click="pick(p)"
        >
          {{ p.display_name }}
        </div>
        <div v-if="!agentParticipants.length" class="meeting-mention-empty">
          {{ $t('meeting.noAgents') }}
        </div>
      </div>
    </template>
  </t-popup>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useMeetingStore } from '@/stores/meeting';
import type { MeetingParticipant } from '@/api/meeting';

const emit = defineEmits<{ pick: [p: MeetingParticipant] }>();
const store = useMeetingStore();
const visible = ref(false);

// 仅 agent 角色可被 @（主持人默认关注全场，不可 @）
const agentParticipants = computed(() =>
  (store.currentRoom?.participants ?? []).filter(p => p.kind === 'agent'));

// 选中后收起候选列表，已选列表由父组件维护
function pick(p: MeetingParticipant) {
  emit('pick', p);
  visible.value = false;
}
</script>

<style scoped>
.mention-trigger {
  flex-shrink: 0;
}
</style>

<style>
/* 候选浮层被 Teleport 到 body，需全局样式；用唯一类名避免与其它 mention 组件冲突
   纸感编辑风：发丝线描边 + 苔绿悬停反馈 */
.meeting-mention-popup {
  min-width: 180px;
  max-width: 280px;
  padding: 6px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-card);
  box-shadow: var(--sop-shadow-pop);
}
.meeting-mention-popup .mention-list {
  max-height: 260px;
  overflow-y: auto;
}
.meeting-mention-popup .meeting-mention-item {
  padding: 7px 10px;
  border-radius: var(--app-radius-sm);
  color: var(--sop-ink);
  font-size: var(--app-text-sm);
  cursor: pointer;
  transition:
    background-color var(--app-motion-fast),
    color var(--app-motion-fast);
}
.meeting-mention-popup .meeting-mention-item:hover {
  background: var(--sop-moss-tint);
  color: var(--sop-moss);
}
.meeting-mention-popup .meeting-mention-empty {
  padding: 16px 12px;
  text-align: center;
  color: var(--sop-muted);
  font-size: var(--app-text-xs);
}
</style>
