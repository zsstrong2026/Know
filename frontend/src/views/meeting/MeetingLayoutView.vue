<template>
  <!-- 会议室一体化页面：左侧会议卡片列表常驻，右侧为子路由出口（空态 / 会议详情） -->
  <div class="meeting-shell" :class="{ 'has-references-panel': drawerVisible }"
    :style="{ '--references-panel-width': `${drawerPanelWidth}px` }">
    <aside class="room-sidebar">
      <div class="sb-head">
        <div class="sb-title-row">
          <span class="sb-title">
            <span class="sb-mark" aria-hidden="true">M</span>
            {{ $t('menu.meetings') }}
          </span>
          <t-button class="sb-create" size="small" theme="primary" @click="showCreate = true">
            <template #icon><t-icon name="add" /></template>
            {{ $t('meeting.createShort') }}
          </t-button>
        </div>
        <div class="sb-ref-entry">
          <t-button size="small" variant="outline" block @click="refVisible = true">引用编译知识</t-button>
        </div>
        <!-- 搜索仅在本地过滤已加载的会议，避免每次输入都打接口 -->
        <t-input v-model="keyword" class="sb-search" clearable
          :placeholder="$t('meeting.searchPlaceholder')">
          <template #prefix-icon><t-icon name="search" /></template>
        </t-input>
      </div>

      <!-- 状态筛选：切换即重新拉取列表 -->
      <div class="sb-filter">
        <button v-for="f in filterOptions" :key="f.value" type="button" class="chip-filter"
          :class="{ 'is-active': filter === f.value }" @click="setFilter(f.value)">
          {{ f.label }}
        </button>
      </div>

      <div class="room-cards">
        <div v-for="room in filteredRooms" :key="room.id" class="room-card"
          :class="{ 'is-active': room.id === activeRoomId }" @click="openRoom(room.id)">
          <div class="rc-title">
            <span>{{ room.title }}</span>
          </div>
          <div v-if="room.description" class="rc-desc">{{ room.description }}</div>
          <!-- 卡片页脚：状态标签 + 管理操作（紧随状态右侧）+ 时间，避免长标题与操作重叠 -->
          <div class="rc-foot">
            <t-tag :theme="statusTheme(room.status)" size="small" variant="light">
              {{ statusLabel(room.status) }}
            </t-tag>
            <!-- 管理操作：紧随状态标签右侧，hover 或选中时浮现，@click.stop 阻断卡片跳转 -->
            <div class="rc-actions" @click.stop>
              <t-button size="small" variant="text" @click="openDetail(room)">
                {{ $t('meeting.detail') }}
              </t-button>
              <t-button v-if="room.status !== 'archived'" size="small" variant="text" theme="primary"
                @click="archive(room)">
                {{ $t('meeting.archive') }}
              </t-button>
              <t-button size="small" variant="text" theme="danger" @click="remove(room)">
                {{ $t('meeting.delete') }}
              </t-button>
            </div>
            <span class="rc-time">{{ formatTime(room.created_at) }}</span>
          </div>
        </div>
        <div v-if="!filteredRooms.length" class="rc-empty">
          {{ keyword ? $t('meeting.emptySearch') : $t('meeting.emptyRooms') }}
        </div>
      </div>
    </aside>

    <section class="room-main">
      <RouterView />
    </section>

    <MeetingCreateDialog v-model:visible="showCreate" :prefill="createPrefill" @created="onCreated" />
    <MeetingDetailDialog v-model:visible="showDetail" :room="detailRoom" @saved="refresh" />

    <!-- 引用侧边栏：与「新对话」一致，点击引用 chip 从右侧调出原文定位 -->
    <ChatReferencesDrawer />
    <CompileReferenceDrawer :visible="refVisible" @close="refVisible = false" />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRoute, useRouter } from 'vue-router';
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next';
import { useMeetingStore } from '@/stores/meeting';
import { archiveMeeting, deleteMeeting, type MeetingRoom } from '@/api/meeting';
import MeetingCreateDialog from './components/MeetingCreateDialog.vue';
import MeetingDetailDialog from './components/MeetingDetailDialog.vue';
import ChatReferencesDrawer from '@/components/ChatReferencesDrawer.vue';
import CompileReferenceDrawer from '@/components/CompileReferenceDrawer.vue';
import { provideChatReferencesDrawer } from '@/composables/useChatReferencesDrawer';

const store = useMeetingStore();
const router = useRouter();
const route = useRoute();
const { t } = useI18n();

// 引用侧边栏状态由布局层提供，子路由（会议室详情）内的引用点击才能取到同一实例
const referencesDrawer = provideChatReferencesDrawer();
const { visible: drawerVisible, panelWidth: drawerPanelWidth } = referencesDrawer;

const keyword = ref('');
const filter = ref(''); // ''=全部 / active / archived
const showCreate = ref(false);
const showDetail = ref(false);
const refVisible = ref(false);
const detailRoom = ref<MeetingRoom | null>(null);
// 从 SOP 事项跳转过来的预填上下文（打开创建弹窗后即用即清）
const createPrefill = ref<{ title?: string; description?: string; sourceKind?: string; sourceId?: string } | null>(null);

// 筛选档位文案随语言切换刷新，故放 computed
const filterOptions = computed(() => [
  { value: '', label: t('meeting.filterAll') },
  { value: 'active', label: t('meeting.filterActive') },
  // M1 起新建会议默认进入待确认态，单列一档否则会被「进行中」筛掉
  { value: 'awaiting_confirmation', label: t('meeting.filterAwaiting') },
  { value: 'archived', label: t('meeting.filterArchived') },
]);

// 当前选中的会议（由子路由参数驱动高亮）
const activeRoomId = computed(() => (route.params.roomId as string) || '');

// 搜索词只在已加载列表内做标题/描述匹配
const filteredRooms = computed(() => {
  const kw = keyword.value.trim().toLowerCase();
  if (!kw) return store.rooms;
  return store.rooms.filter(
    (r) => r.title?.toLowerCase().includes(kw) || r.description?.toLowerCase().includes(kw),
  );
});

onMounted(() => {
  void refresh();
  consumeCreateQuery();
});

// 从 SOP 事项「发起会议」跳转：查询串带标题/来源，长描述走路由 state，进入后直接打开创建弹窗并预填。
// 用完立即清 query 与 state，避免刷新或返回时重复弹出。
function consumeCreateQuery() {
  const q = route.query;
  const pick = (k: string) => (typeof q[k] === 'string' ? (q[k] as string) : '');
  const title = pick('title');
  const sourceId = pick('source_id');
  if (!title && !sourceId) return;
  const descState = router.options.history.state.meetingPrefillDescription;
  createPrefill.value = {
    title,
    description: typeof descState === 'string' ? descState : '',
    sourceKind: pick('source_kind'),
    sourceId,
  };
  showCreate.value = true;
  // replace 会合并旧 history.state，需显式置空描述字段，否则刷新后仍会带出
  void router.replace({ path: route.path, query: {}, state: { meetingPrefillDescription: undefined } });
}

// 弹窗关闭后清空预填，避免下一次手动新建沿用上次来源
watch(showCreate, (v) => {
  if (!v) createPrefill.value = null;
});

async function refresh() {
  try {
    await store.fetchRooms(filter.value);
  } catch {
    MessagePlugin.error(t('meeting.loadFailed'));
  }
}

function setFilter(value: string) {
  if (filter.value === value) return;
  filter.value = value;
  void refresh();
}

function openRoom(roomId: string) {
  if (roomId === activeRoomId.value) return;
  router.push({ name: 'meetingRoom', params: { roomId } });
}

// 打开详情弹窗（@click.stop 已由 rc-actions 容器承担阻断跳转）
function openDetail(room: MeetingRoom) {
  detailRoom.value = room;
  showDetail.value = true;
}

// 会议状态标签：三态（进行中 / 待确认 / 已归档）
function statusLabel(status: MeetingRoom['status']) {
  switch (status) {
    case 'active': return t('meeting.filterActive');
    case 'awaiting_confirmation': return t('meeting.filterAwaiting');
    default: return t('meeting.filterArchived');
  }
}

function statusTheme(status: MeetingRoom['status']): 'success' | 'warning' | 'default' {
  switch (status) {
    case 'active': return 'success';
    case 'awaiting_confirmation': return 'warning';
    default: return 'default';
  }
}

// 列表时间展示：1 分钟内“刚刚”，当天按分钟/小时，跨天显示日期
function formatTime(iso: string): string {
  const ts = iso ? new Date(iso).getTime() : NaN;
  if (Number.isNaN(ts)) return '';
  const minutes = Math.floor((Date.now() - ts) / 60000);
  if (minutes < 1) return t('meeting.timeJustNow');
  if (minutes < 60) return t('meeting.timeMinutesAgo', { n: minutes });
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return t('meeting.timeHoursAgo', { n: hours });
  if (hours < 48) return t('meeting.timeYesterday');
  const d = new Date(ts);
  const pad = (v: number) => String(v).padStart(2, '0');
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

// 新建成功后刷新列表并进入新会议
function onCreated(room: MeetingRoom) {
  showCreate.value = false;
  void refresh();
  router.push({ name: 'meetingRoom', params: { roomId: room.id } });
}

function archive(room: MeetingRoom) {
  const confirm = DialogPlugin.confirm({
    header: t('meeting.archive'),
    body: t('meeting.archiveConfirm'),
    confirmBtn: { content: t('meeting.archive'), theme: 'primary' },
    cancelBtn: t('meeting.cancel'),
    onConfirm: async () => {
      try {
        await archiveMeeting(room.id);
        confirm.destroy();
        MessagePlugin.success(t('meeting.archiveDone'));
        await refresh();
      } catch (e) {
        confirm.destroy();
        MessagePlugin.error((e as Error)?.message || t('meeting.loadFailed'));
      }
    },
  });
}

function remove(room: MeetingRoom) {
  const confirm = DialogPlugin.confirm({
    header: t('meeting.delete'),
    body: t('meeting.deleteConfirm'),
    confirmBtn: { content: t('meeting.delete'), theme: 'danger' },
    cancelBtn: t('meeting.cancel'),
    onConfirm: async () => {
      try {
        await deleteMeeting(room.id);
        confirm.destroy();
        MessagePlugin.success(t('meeting.deleteDone'));
        // 删掉的正是当前打开的房间时回到空态，避免详情页停留在已删除数据上
        if (room.id === activeRoomId.value) {
          router.replace({ name: 'meetingList' });
        }
        await refresh();
      } catch (e) {
        confirm.destroy();
        MessagePlugin.error((e as Error)?.message || t('meeting.loadFailed'));
      }
    },
  });
}
</script>

<style lang="less" scoped>
// 会议室侧栏：沿用 SOP 工作台纸感编辑风（白底纸面 + 暖米发丝线 + 苔绿强调）
.meeting-shell {
  flex: 1;
  min-height: 0;
  display: flex;
  background: var(--sop-paper);
  color: var(--sop-ink);
  transition: padding-right var(--app-motion-base);

  /* 侧边栏为 fixed 定位，宽屏时给内容让位，避免引用面板遮挡对话与列表 */
  &.has-references-panel {
    @media (min-width: 960px) {
      padding-right: var(--references-panel-width, 420px);
      box-sizing: border-box;
    }
  }
}

/* ---------- 左侧会议卡片列表 ---------- */
.room-sidebar {
  width: 300px;
  flex: 0 0 300px;
  display: flex;
  flex-direction: column;
  border-right: 1px solid var(--sop-line);
  background: var(--sop-paper);
}

.sb-head {
  padding: var(--app-space-5) var(--app-space-4) var(--app-space-3);
}

.sb-title-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-2);
}

// 标题：圆形字母标 + 衬线字，与 SOP 工作台壳层品牌标识同源
.sb-title {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  color: var(--sop-ink);
  font-family: var(--sop-serif);
  font-size: var(--app-text-xl);
  font-weight: 600;
  letter-spacing: 0.02em;
}

.sb-mark {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  border: 1px solid var(--sop-ink);
  border-radius: var(--app-radius-pill);
  font-family: var(--sop-serif);
  font-size: var(--app-text-2xs);
  line-height: 1;
  letter-spacing: 0;
}

.sb-title-row :deep(.t-button.sb-create) {
  flex: 0 0 auto;
  height: 30px;
  padding: 0 var(--app-space-3);
  border: 1px solid var(--sop-moss);
  border-radius: var(--app-radius-md);
  background: var(--sop-moss);
  color: var(--sop-paper);
  font-size: var(--app-text-sm);
  font-weight: 500;
  box-shadow: none;
  transition:
    border-color var(--app-motion-fast),
    background-color var(--app-motion-fast);
}

.sb-title-row :deep(.t-button.sb-create .t-button__text),
.sb-title-row :deep(.t-button.sb-create .t-icon) {
  color: inherit;
  font-size: inherit;
}

.sb-title-row :deep(.t-button.sb-create:hover) {
  border-color: color-mix(in srgb, var(--sop-moss) 88%, var(--sop-ink));
  background: color-mix(in srgb, var(--sop-moss) 88%, var(--sop-ink));
  color: var(--sop-paper);
}

.sb-search {
  margin-top: var(--app-space-3);

  :deep(.t-input) {
    height: 32px;
    padding: 0 10px;
    border-color: var(--sop-line);
    border-radius: var(--app-radius-md);
    background: var(--sop-card);
    box-shadow: none;
    transition:
      border-color var(--app-motion-fast),
      box-shadow var(--app-motion-fast);
  }

  :deep(.t-input__inner) {
    color: var(--sop-ink);
    font-size: var(--app-text-xs);

    &::placeholder {
      color: var(--sop-muted);
    }
  }

  :deep(.t-input__prefix-icon),
  :deep(.t-input__suffix) {
    color: var(--sop-muted);
  }

  :deep(.t-input:hover) {
    border-color: var(--sop-line-2);
  }

  :deep(.t-input.t-is-focused) {
    border-color: color-mix(in srgb, var(--sop-moss) 50%, transparent);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--sop-moss) 7%, transparent);
  }
}

.sb-filter {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  padding: 0 var(--app-space-4) var(--app-space-3);
  border-bottom: 1px solid var(--sop-line);
}

// 筛选 chip：纸面发丝线描边，选中态苔绿淡底 + 加粗
.chip-filter {
  display: inline-flex;
  align-items: center;
  height: 26px;
  padding: 0 10px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-pill);
  background: var(--sop-card);
  color: var(--sop-ink-2);
  font-family: inherit;
  font-size: var(--app-text-xs);
  letter-spacing: 0.01em;
  white-space: nowrap;
  cursor: pointer;
  transition:
    border-color var(--app-motion-fast),
    background-color var(--app-motion-fast),
    color var(--app-motion-fast);

  &:hover {
    border-color: var(--sop-line-2);
    color: var(--sop-ink);
  }

  &.is-active {
    border-color: color-mix(in srgb, var(--sop-moss) 35%, transparent);
    background: var(--sop-moss-tint);
    color: var(--sop-moss);
    font-weight: 600;
  }
}

.room-cards {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: var(--app-space-3) var(--app-space-3) var(--app-space-4);
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  scrollbar-width: none;

  &::-webkit-scrollbar {
    width: 0;
    height: 0;
  }
}

.rc-empty {
  padding: var(--app-space-8) var(--app-space-4);
  border: 1px dashed var(--sop-line);
  border-radius: var(--app-radius-xl);
  background: var(--sop-surface-soft);
  text-align: center;
  color: var(--sop-muted);
  font-size: var(--app-text-xs);
  line-height: 1.7;
}

.room-card {
  position: relative;
  padding: var(--app-space-3) var(--app-space-3) 10px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-xl);
  background: var(--sop-card);
  cursor: pointer;
  transition:
    border-color var(--app-motion-fast),
    background-color var(--app-motion-fast),
    box-shadow var(--app-motion-fast);

  &:hover {
    border-color: var(--sop-line-2);
    box-shadow: var(--sop-shadow-panel);

    .rc-title {
      color: var(--sop-moss);
    }
  }

  &.is-active {
    border-color: color-mix(in srgb, var(--sop-moss) 32%, transparent);
    background: var(--sop-moss-tint);

    // 选中态左侧苔绿细轨
    &::before {
      content: '';
      position: absolute;
      left: 0;
      top: 12px;
      bottom: 12px;
      width: 2px;
      border-radius: 0 var(--app-radius-xs) var(--app-radius-xs) 0;
      background: var(--sop-moss);
    }

    .rc-title {
      color: var(--sop-moss);
    }

    .rc-actions {
      opacity: 1;
    }
  }

  &:hover .rc-actions {
    opacity: 1;
  }
}

.rc-title {
  display: flex;
  align-items: center;
  gap: var(--app-space-1);
  min-width: 0;
  color: var(--sop-ink);
  font-size: var(--app-text-base);
  font-weight: 600;
  line-height: 1.45;
  transition: color var(--app-motion-fast);

  span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}

.rc-desc {
  margin-top: var(--app-space-1);
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  color: var(--sop-muted);
  font-size: var(--app-text-sm);
  line-height: 1.65;
}

.rc-foot {
  margin-top: 10px;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-1) var(--app-space-2);
}

// 状态胶囊：发丝线描边 + 语义淡底，与工作台状态标签同一口径
.rc-foot :deep(.t-tag) {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 8px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-pill);
  background: var(--sop-surface-soft);
  color: var(--sop-muted);
  font-size: var(--app-text-2xs);
  font-weight: 400;
  line-height: 1;
  box-shadow: none;
}

.rc-foot :deep(.t-tag--success) {
  border-color: color-mix(in srgb, var(--sop-moss) 30%, transparent);
  background: var(--sop-moss-tint);
  color: var(--sop-moss);
}

.rc-foot :deep(.t-tag--warning) {
  border-color: color-mix(in srgb, var(--sop-amber) 32%, transparent);
  background: var(--sop-amber-bg);
  color: var(--sop-amber);
}

.rc-foot :deep(.t-tag--default) {
  border-color: var(--sop-line);
  background: var(--sop-surface-mute);
  color: var(--sop-muted);
}

.rc-time {
  margin-left: auto;
  color: var(--sop-muted);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.02em;
  white-space: nowrap;
}

.rc-actions {
  display: flex;
  align-items: center;
  gap: 0;
  opacity: 0;
  transition: opacity var(--app-motion-fast);

  // 文本按钮在卡片页脚内更紧凑，避免挤占时间显示
  :deep(.t-button) {
    height: 22px;
    padding: 0 6px;
    border: 0;
    border-radius: var(--app-radius-sm);
    background: transparent;
    color: var(--sop-muted);
    font-size: var(--app-text-2xs);
    box-shadow: none;
  }

  :deep(.t-button__text) {
    font-size: inherit;
  }

  :deep(.t-button:hover) {
    background: var(--sop-surface-mute);
    color: var(--sop-ink);
  }

  :deep(.t-button.t-button--theme-primary) {
    color: var(--sop-moss);
  }

  :deep(.t-button.t-button--theme-primary:hover) {
    background: var(--sop-moss-tint);
    color: var(--sop-moss);
  }

  :deep(.t-button.t-button--theme-danger) {
    color: var(--sop-red);
  }

  :deep(.t-button.t-button--theme-danger:hover) {
    background: var(--sop-red-bg);
    color: var(--sop-red);
  }
}

/* ---------- 右侧子路由出口 ---------- */
.room-main {
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--sop-paper);
}
</style>

<style lang="less">
/* 会议室表单弹窗（teleport 到 body，必须用非 scoped 样式）。
   表单新增议题治理配置后会超过矮视口；居中布局下超长内容会把底部按钮裁到视口外，
   表现为“提交/保存按钮点击无响应”。这里固定卡片最大高度、让 body 自身滚动，
   保证 header 与 footer 始终可见可点。 */
.meeting-form-dialog.t-dialog {
  display: flex;
  flex-direction: column;
  max-height: calc(100vh - 96px);
  max-height: calc(100dvh - 96px);
  box-sizing: border-box;
  overflow: hidden;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-xl);
  background: var(--sop-card);
  color: var(--sop-ink);
  box-shadow: var(--sop-shadow-pop);
}

.meeting-form-dialog .t-dialog__header,
.meeting-form-dialog .t-dialog__footer {
  flex: 0 0 auto;
}

.meeting-form-dialog .t-dialog__header {
  padding: 18px 22px 14px;
  border-bottom: 1px solid var(--sop-line);
  color: var(--sop-ink);
  font-family: var(--sop-serif);
  font-size: var(--app-text-lg);
  font-weight: 600;
  letter-spacing: 0.01em;
}

.meeting-form-dialog .t-dialog__body {
  flex: 1 1 auto;
  min-height: 0;
  padding: 16px 22px;
  overflow-y: auto;
  overscroll-behavior: contain;
  color: var(--sop-ink-2);
}

.meeting-form-dialog .t-dialog__footer {
  padding: 12px 22px 16px;
  border-top: 1px solid var(--sop-line);
}

/* 表单标签与输入控件：与项目配置页同一套纸面描边 */
.meeting-form-dialog .t-form__label {
  color: var(--sop-ink-2);
  font-size: var(--app-text-xs);
  font-weight: 500;
  letter-spacing: 0.02em;
}

.meeting-form-dialog .t-input {
  height: 32px;
  padding: 0 10px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-sm);
  background: var(--sop-card);
  box-shadow: none;
  transition:
    border-color var(--app-motion-fast),
    box-shadow var(--app-motion-fast);
}

.meeting-form-dialog .t-input:hover {
  border-color: var(--sop-line-2);
}

.meeting-form-dialog .t-input.t-is-focused {
  border-color: color-mix(in srgb, var(--sop-moss) 50%, transparent);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--sop-moss) 7%, transparent);
}

.meeting-form-dialog .t-input.t-is-disabled {
  border-color: var(--sop-line);
  background: var(--sop-surface-soft);
}

.meeting-form-dialog .t-input__inner {
  color: var(--sop-ink);
  font-size: var(--app-text-sm);
}

.meeting-form-dialog .t-input__inner::placeholder {
  color: var(--sop-muted);
}

.meeting-form-dialog .t-input.t-is-disabled .t-input__inner {
  color: var(--sop-muted);
}

.meeting-form-dialog .t-input__suffix,
.meeting-form-dialog .t-fake-arrow {
  color: var(--sop-muted);
}

.meeting-form-dialog .t-select {
  min-width: 0;
}

.meeting-form-dialog .t-textarea__inner {
  padding: 9px 10px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-sm);
  background: var(--sop-card);
  color: var(--sop-ink);
  font-size: var(--app-text-sm);
  line-height: 1.7;
  box-shadow: none;
  transition:
    border-color var(--app-motion-fast),
    box-shadow var(--app-motion-fast);
}

.meeting-form-dialog .t-textarea__inner:hover {
  border-color: var(--sop-line-2);
}

.meeting-form-dialog .t-textarea__inner:focus,
.meeting-form-dialog .t-textarea__inner.t-is-focused {
  border-color: color-mix(in srgb, var(--sop-moss) 50%, transparent);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--sop-moss) 7%, transparent);
}

.meeting-form-dialog .t-textarea__inner::placeholder {
  color: var(--sop-muted);
}

/* 按钮：发丝线描边；主操作苔绿实心，危险操作朱红描边 */
.meeting-form-dialog .t-button {
  height: 30px;
  padding: 0 var(--app-space-3);
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-sm);
  background: var(--sop-card);
  color: var(--sop-ink-2);
  font-size: var(--app-text-sm);
  box-shadow: none;
  transition:
    border-color var(--app-motion-fast),
    background-color var(--app-motion-fast),
    color var(--app-motion-fast);
}

.meeting-form-dialog .t-button__text {
  font-size: inherit;
}

.meeting-form-dialog .t-button:hover {
  border-color: var(--sop-line-2);
  background: var(--sop-card);
  color: var(--sop-ink);
}

.meeting-form-dialog .t-button.t-button--theme-primary {
  border-color: var(--sop-moss);
  background: var(--sop-moss);
  color: var(--sop-paper);
}

.meeting-form-dialog .t-button.t-button--theme-primary:hover {
  border-color: color-mix(in srgb, var(--sop-moss) 88%, var(--sop-ink));
  background: color-mix(in srgb, var(--sop-moss) 88%, var(--sop-ink));
  color: var(--sop-paper);
}

.meeting-form-dialog .t-button.t-button--theme-danger {
  border-color: color-mix(in srgb, var(--sop-red) 34%, transparent);
  background: color-mix(in srgb, var(--sop-red) 5%, var(--sop-card));
  color: var(--sop-red);
}

.meeting-form-dialog .t-button.t-button--theme-danger:hover {
  border-color: color-mix(in srgb, var(--sop-red) 52%, transparent);
  background: var(--sop-red-bg);
  color: var(--sop-red);
}

.meeting-form-dialog .t-button.t-is-disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

/* 单选控件：统一为「苔绿淡底 + 1px 苔绿描边 + 苔绿加粗文字」 */
.meeting-form-dialog .t-radio-group {
  padding: 3px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-md);
  background: var(--sop-surface-mute);
}

.meeting-form-dialog .t-radio-group .t-radio-button {
  height: 28px;
  padding: 0 12px;
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--sop-muted);
  font-size: var(--app-text-sm);
  line-height: 28px;
  transition:
    color var(--app-motion-fast),
    background-color var(--app-motion-fast);
}

.meeting-form-dialog .t-radio-group .t-radio-group__bg-block {
  border-radius: var(--app-radius-sm);
  background-color: var(--sop-card);
  box-shadow:
    0 1px 2px color-mix(in srgb, var(--sop-ink) 8%, transparent),
    inset 0 0 0 1px color-mix(in srgb, var(--sop-moss) 45%, transparent);
}

.meeting-form-dialog .t-radio-group .t-radio-button:hover:not(.t-is-disabled):not(.t-is-checked) {
  background: transparent;
  color: var(--sop-ink);
}

.meeting-form-dialog .t-radio-group .t-radio-button.t-is-checked,
.meeting-form-dialog .t-radio-group .t-radio-button.t-is-checked:hover:not(.t-is-disabled),
.meeting-form-dialog .t-radio-group .t-radio-button.t-is-checked .t-radio-button__label,
.meeting-form-dialog .t-radio-group .t-radio-button.t-is-checked:hover:not(.t-is-disabled) .t-radio-button__label,
.meeting-form-dialog .t-radio-group .t-radio-button.t-is-checked > span {
  border-color: transparent;
  background: transparent;
  color: var(--sop-moss);
  font-weight: 600;
}

/* 弹窗内标签胶囊：与侧栏状态标签同一套纸面语言 */
.meeting-form-dialog .t-tag {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 20px;
  padding: 0 8px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-pill);
  background: var(--sop-surface-soft);
  color: var(--sop-ink-2);
  font-size: var(--app-text-2xs);
  font-weight: 400;
  box-shadow: none;
}

.meeting-form-dialog .t-tag--primary,
.meeting-form-dialog .t-tag--success {
  border-color: color-mix(in srgb, var(--sop-moss) 30%, transparent);
  background: var(--sop-moss-tint);
  color: var(--sop-moss);
}

.meeting-form-dialog .t-tag--warning {
  border-color: color-mix(in srgb, var(--sop-amber) 32%, transparent);
  background: var(--sop-amber-bg);
  color: var(--sop-amber);
}

.meeting-form-dialog .t-tag--danger {
  border-color: color-mix(in srgb, var(--sop-red) 30%, transparent);
  background: var(--sop-red-bg);
  color: var(--sop-red);
}

.meeting-form-dialog .t-tag--default {
  border-color: var(--sop-line);
  background: var(--sop-surface-mute);
  color: var(--sop-muted);
}
</style>
