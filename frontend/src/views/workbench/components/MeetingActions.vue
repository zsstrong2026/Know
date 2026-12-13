<template>
  <!-- 事项 Tab（对齐原型 .ai-row / 写入目标）；「同步事项」按钮在详情页头部右上（原型 .detail-actions） -->
  <div class="mact">
    <div class="mact-head">
      <span class="mact-title">
        <t-icon name="check-rectangle" size="14px" />
        {{ t('workbench.meeting.detail.actions.found', { count: items.length }) }}
      </span>
      <span class="mact-hint">{{ t('workbench.meeting.detail.actions.selectHint') }}</span>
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

    <!-- 写入目标：事项库是唯一落点。关联文档只给提示，不给一个永远点不亮的复选框 -->
    <section class="mact-target">
      <h4>{{ t('workbench.meeting.detail.actions.targets') }}</h4>
      <div class="mact-targets">
        <span class="mact-target-chip is-on">
          <t-icon name="check" size="11px" />
          {{ t('workbench.meeting.detail.actions.targetLibrary') }}
          <b v-if="pickedCount">{{ pickedCount }}</b>
        </span>
        <span v-if="linkedDocTitle" class="mact-target-chip">
          <t-icon name="file" size="11px" />
          {{ linkedDocTitle }}
        </span>
      </div>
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
 * 为什么「同时写入关联文档」只给一行提示、不给复选框：会议条目的正文是录音
 * 元数据，纪要正文在导出文档时才产生；把候选写进关联文档需要先有文档，属于
 * 导出链路的职责。给一个永远点不亮的复选框比不给更糟——用户会反复点它，
 * 以为功能坏了。这里只说明「要写进文档请走导出」，真正的写入动作在导出链路。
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
  /** 关联文档标题：非空时才显示「写入文档请先导出」的提示 */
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
/* 原型 .group-head：等宽小字分组标题 + 计数 */
.mact-head {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  margin-bottom: var(--app-space-3);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.14em;
  color: var(--sop-muted);
}

.mact-title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-weight: 500;
  color: var(--sop-ink-2);
}

.mact-hint {
  flex: 1;
  min-width: 0;
  font-family: var(--app-font-family);
  letter-spacing: 0;
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

.mact-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--app-space-2);
  padding: 40px 0;
  font-size: var(--app-text-sm);
  color: var(--sop-muted);
}

.mact-list {
  display: flex;
  flex-direction: column;
}

.mact-target {
  margin-top: var(--app-space-4);
}

.mact-target h4 {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 0 0 var(--app-space-2);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.14em;
  font-weight: 400;
  color: var(--sop-muted);
}

/* 写入目标：虚线胶囊，已选中的事项库用苔绿实线 */
.mact-targets {
  display: flex;
  flex-wrap: wrap;
  gap: 7px;
}

.mact-target-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 24px;
  padding: 0 8px;
  border: 1px dashed var(--sop-line-2);
  border-radius: var(--app-radius-sm);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);

  &.is-on {
    border-style: solid;
    border-color: color-mix(in srgb, var(--sop-moss) 30%, transparent);
    color: var(--sop-moss);
  }

  b {
    font-family: var(--sop-mono);
    font-weight: 600;
  }
}

.mact-lead {
  margin: 0;
  font-size: var(--app-text-sm);
  line-height: 1.8;
  color: var(--sop-ink-2);
}

/* 「同时写入关联文档」不可勾选时的说明：与原型不同，这里明确告知生效路径 */
.mact-target-note {
  margin: var(--app-space-2) 0 0;
  font-size: var(--app-text-2xs);
  line-height: 1.7;
  color: var(--sop-muted);
}

.mact-confirm {
  margin: 12px 0 0;
  padding: 0;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-md);
  list-style: none;
}

.mact-confirm-row {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 9px 11px;
  font-size: var(--app-text-sm);
  color: var(--sop-ink);

  & + & {
    border-top: 1px solid var(--sop-line);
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
  background: var(--sop-surface-soft);
  color: var(--sop-ink-2);
  font-size: var(--app-text-2xs);
  line-height: 18px;

  &.is-amber {
    background: var(--sop-amber-bg);
    color: var(--sop-amber);
  }
}
</style>
