<template>
  <!-- 右侧空态：未选中会议时展示引导；列表非空时自动进入第一个会议 -->
  <div class="room-empty">
    <span class="re-seal"><t-icon name="chat" size="20px" class="re-icon" /></span>
    <div class="re-title">{{ $t('meeting.selectRoom') }}</div>
    <div class="re-hint">{{ $t('meeting.selectRoomHint') }}</div>
  </div>
</template>

<script setup lang="ts">
import { watch } from 'vue';
import { useRouter } from 'vue-router';
import { useMeetingStore } from '@/stores/meeting';

const router = useRouter();
const store = useMeetingStore();

// 列表加载完成后自动打开第一个会议，避免右侧长期停留在空态
watch(
  () => store.rooms.length,
  (len) => {
    if (len > 0) {
      router.replace({ name: 'meetingRoom', params: { roomId: store.rooms[0].id } });
    }
  },
  { immediate: true },
);
</script>

<style lang="less" scoped>
// 空态：纸面底 + 方形徽记 + 衬线标题，与 SOP 工作台空态同一气质
.room-empty {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-2);
  background: var(--sop-paper);
  color: var(--sop-ink);
}

.re-seal {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 52px;
  height: 52px;
  margin-bottom: var(--app-space-2);
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-pill);
  background: var(--sop-surface-soft);
  color: var(--sop-muted);
}

.re-icon {
  color: inherit;
}

.re-title {
  color: var(--sop-ink);
  font-family: var(--sop-serif);
  font-size: var(--app-text-xl);
  font-weight: 600;
  letter-spacing: 0.01em;
}

.re-hint {
  color: var(--sop-muted);
  font-size: var(--app-text-xs);
  line-height: 1.7;
}
</style>
