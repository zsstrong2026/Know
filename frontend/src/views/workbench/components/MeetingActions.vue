<template>
  <!-- 事项 Tab（对齐原型 .ai-row / 写入目标 /「同步事项」确认弹窗） -->
  <div class="mact">
    <div class="mact-head">
      <span class="mact-title">
        <t-icon name="check-rectangle" size="14px" />
        {{ t('workbench.meeting.detail.actions.found', { count: items.length }) }}
      </span>
      <span class="mact-hint">{{ t('workbench.meeting.detail.actions.selectHint') }}</span>
      <t-button
        size="small"
        theme="primary"
        :disabled="items.length === 0"
        :loading="syncing"
        @click="openConfirm"
      >
        <template #icon><t-icon name="task" size="13px" /></template>
        {{ t('workbench.meeting.detail.actions.sync') }}
      </t-button>
    </div>

    <div v-if="items.length === 0" class="mact-empty">
      <t-icon name="task" size="22px" />
      <span>{{ t('workbench.meeting.detail.actions.empty') }}</span>
    </div>

    <div v-else class="mact-list">
      <MeetingActionRow
        v-for="(item, index) in items"
        :key="`action-${index}`"
        :item="item"
        :checked="checked[index] === true"
        selectable
        @toggle="toggle(index)"
        @seek="emit('seek', item.atMs)"
      />
    </div>

    <!-- 写入目标：事项库是唯一落点，「同时写入关联文档」只在该录音挂了条目时出现 -->
    <section class="mact-target">
      <h4>
        <t-icon name="layers" size="13px" />
        {{ t('workbench.meeting.detail.actions.targets') }}
      </h4>
      <label class="mact-row is-on">
        <t-checkbox :model-value="true" disabled />
        <span>{{ t('workbench.meeting.detail.actions.targetLibrary') }}</span>
      </label>
      <label v-if="linkedDocTitle" class="mact-row">
        <t-checkbox :model-value="false" disabled />
        <span class="mact-row-text">{{ t('workbench.meeting.detail.actions.targetLinkedDoc', { title: linkedDocTitle }) }}</span>
      </label>
      <p v-if="linkedDocTitle" class="mact-target-note">
        {{ t('workbench.meeting.detail.actions.targetLinkedDocNote') }}
      </p>
    </section>

    <!-- 确认弹窗：与「导出为文档」同一个 t-dialog 骨架，先确认再写，避免误同步 -->
    <t-dialog
      :visible="confirmOpen"
      :header="t('workbench.meeting.detail.actions.syncTitle', { count: pickedCount })"
      width="520px"
      :confirm-btn="t('workbench.meeting.detail.actions.syncConfirm')"
      :cancel-btn="t('workbench.meeting.detail.actions.cancel')"
      :confirm-disabled="pickedCount === 0"
      :confirm-loading="syncing"
      @confirm="confirmSync"
      @cancel="confirmOpen = false"
      @close="confirmOpen = false"
    >
      <p class="mact-lead">{{ t('workbench.meeting.detail.actions.syncLead') }}</p>
      <ul v-if="pickedCount > 0" class="mact-confirm">
        <li v-for="item in pickedItems" :key="item.description" class="mact-confirm-row">
          <t-icon name="check" size="12px" />
          <span class="mact-confirm-text">{{ item.description }}</span>
          <span v-if="item.owner?.trim()" class="mact-chip">{{ item.owner.trim() }}</span>
          <span v-else class="mact-chip is-amber">{{ t('workbench.meeting.detail.actions.ownerMissing') }}</span>
          <span v-if="item.due?.trim()" class="mact-chip">{{ item.due.trim() }}</span>
        </li>
      </ul>
      <p v-else class="mact-lead">{{ t('workbench.meeting.detail.actions.syncEmpty') }}</p>
    </t-dialog>
  </div>
</template>

<script setup lang="ts">
/**
 * 事项 Tab。
 *
 * 同步链路刻意复用工作台既有的「识别事项」机制，而不是新写一条写入接口：
 *   MeetingActionRow 勾选 → 确认弹窗 → 映射成 ItemCandidate（meeting-export
 *   的纯函数）→ `store.setPendingCollect()` → 跳到事项条目。
 * 事项页在数据库工具就绪后 `takePendingCollect()` 并按真实列配置写入
 * （列 id / 选项文案随建库语言变化，只有它知道怎么落库）。这条链路与
 * WorkbenchItemView 的「识别事项」完全同一套，因此不需要额外适配层。
 *
 * 为什么「同时写入关联文档」不做成第二个写入动作：会议条目的正文是录音元数据，
 * 纪要正文在导出文档时才产生；把候选写进关联文档需要先有文档，属于导出链路
 * 的职责。这里显式告知用户该选项在导出时生效，不在本弹窗里静默多写一处。
 */
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import MeetingActionRow from './MeetingActionRow.vue'
import { meetingActionCandidates } from '@/workbench/meeting-export'
import { useWorkbenchStore } from '@/stores/workbench'
import type { MeetingActionItem, MeetingRecording } from '@/types/workbench'

const props = defineProps<{
  record: MeetingRecording
  /** 关联文档标题：非空时才显示「同时写入关联文档」 */
  linkedDocTitle?: string
}>()

const emit = defineEmits<{
  seek: [ms: number]
  /** 同步完成后请求父层回源（事项数与状态可能变化） */
  synced: []
}>()

const { t } = useI18n()
const router = useRouter()
const store = useWorkbenchStore()

const items = computed<MeetingActionItem[]>(() => props.record.summary?.actionItems ?? [])

/**
 * 勾选状态。
 *
 * 默认全选：模型抽出来的基本都是要跟进的事，让用户从零开始逐个勾是
 * 负向默认；取消勾选才是例外动作。
 *
 * 依赖项是「记录 id + 事项条数」而不是只有 id：详情页进 summarizing → ready
 * 是同一条记录，纪要（含 actionItems）晚于首帧到达，只监听 id 会让新到的
 * 事项一进来全是未勾选、且「同步」按钮是灰的。
 */
const checked = ref<boolean[]>([])
watch(
  () => [props.record.id, items.value.length] as const,
  () => {
    checked.value = items.value.map(() => true)
  },
  { immediate: true },
)

const confirmOpen = ref(false)
const syncing = ref(false)

const pickedItems = computed(() => items.value.filter((_, index) => checked.value[index] === true))
const pickedCount = computed(() => pickedItems.value.length)

function toggle(index: number) {
  const next = [...checked.value]
  next[index] = !next[index]
  checked.value = next
}

function openConfirm() {
  if (pickedCount.value === 0) {
    MessagePlugin.info(t('workbench.meeting.detail.actions.syncEmpty'))
    return
  }
  confirmOpen.value = true
}

/**
 * 供父层在「导出为文档」勾了包含事项后直接拉起确认弹窗。
 *
 * 导出与同步是两条链路（spec §6.5 要求分开两个按钮），导出侧只负责
 * 「把用户带到同步确认这一步」，真正的写入仍在这里完成，不重复实现。
 */
defineExpose({ openConfirm })

/**
 * 确认同步：候选暂存后跳到事项页。
 *
 * 不在本页直接写库：会议详情没有事项库的 dataSource（列配置、现有行指纹都
 * 在事项页手里），在这里硬写会绕过去重与选项映射。跳转后由事项页消费暂存，
 * 用户在那边能看到写入结果，也符合既有「识别事项」的交互。
 */
async function confirmSync() {
  if (syncing.value || pickedCount.value === 0) return
  syncing.value = true
  const candidates = meetingActionCandidates(pickedItems.value)
  try {
    const things = await store.ensureThingsItem()
    store.setPendingCollect({
      itemId: things.id,
      candidates,
      origin: 'ai',
      sourceTitle: props.record.title,
    })
    confirmOpen.value = false
    emit('synced')
    await router.push({
      name: 'workbenchItem',
      params: { itemId: things.id },
      query: { focus: 'database' },
    })
  } catch {
    MessagePlugin.error(t('workbench.meeting.detail.actions.syncFailed'))
  } finally {
    syncing.value = false
  }
}
</script>

<style lang="less" scoped>
.mact-head {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  margin-bottom: var(--app-space-3);
}

.mact-title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.mact-hint {
  flex: 1;
  min-width: 0;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.mact-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--app-space-2);
  padding: 40px 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

.mact-list {
  display: flex;
  flex-direction: column;
}

.mact-target {
  margin-top: 18px;
}

.mact-target h4 {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 0 0 8px;
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-secondary);
}

.mact-row {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: 8px 11px;
  margin-bottom: 6px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  font-size: var(--app-text-sm);
  color: var(--td-text-color-primary);
  cursor: pointer;

  &.is-on {
    border-color: var(--td-brand-color-3);
    background: var(--td-brand-color-1);
  }
}

.mact-lead {
  margin: 0;
  font-size: var(--app-text-sm);
  line-height: 1.8;
  color: var(--td-text-color-secondary);
}

/* 「同时写入关联文档」不可勾选时的说明：与原型不同，这里明确告知生效路径 */
.mact-target-note {
  margin: 0;
  font-size: var(--app-text-2xs);
  line-height: 1.7;
  color: var(--td-text-color-placeholder);
}

.mact-confirm {
  margin: 12px 0 0;
  padding: 0;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  list-style: none;
}

.mact-confirm-row {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 9px 11px;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-primary);

  & + & {
    border-top: 1px solid var(--td-component-stroke);
  }
}

.mact-confirm-text {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mact-chip {
  flex: none;
  padding: 0 6px;
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-2xs);
  line-height: 18px;

  &.is-amber {
    background: var(--td-warning-color-1);
    color: var(--td-warning-color-7);
  }
}
</style>
