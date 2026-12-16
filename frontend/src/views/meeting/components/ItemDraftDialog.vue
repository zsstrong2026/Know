<template>
  <!-- 会议室「整理为事项」：生成结构化草稿 → 编辑勾选 → 同步到 SOP 项目 -->
  <t-dialog
    :visible="visible"
    :header="$t('meeting.itemDraftsTitle')"
    :width="760"
    placement="center"
    dialog-class-name="meeting-form-dialog"
    attach="body"
    :close-on-overlay-click="false"
    @close="close"
  >
    <div class="draft-body">
      <template v-if="loading">
        <div class="draft-empty"><t-loading size="small" /></div>
      </template>
      <template v-else>
      <p class="draft-hint">{{ $t('meeting.itemDraftsHint') }}</p>

      <!-- 空态：还没有整理过 -->
      <div v-if="!drafts.length" class="draft-empty">
        <t-button theme="primary" :loading="generating" @click="generate">
          {{ $t('meeting.itemDraftsGenerate') }}
        </t-button>
      </div>

      <template v-else>
        <div class="draft-toolbar">
          <t-checkbox :checked="allChecked" :indeterminate="partlyChecked" @change="toggleAll">
            {{ $t('meeting.itemDraftsSelectAll') }}
          </t-checkbox>
          <t-button size="small" variant="outline" :loading="generating" @click="generate">
            {{ $t('meeting.itemDraftsRegenerate') }}
          </t-button>
        </div>

        <div v-for="d in drafts" :key="d.id" class="draft-row"
          :class="{ 'is-synced': d.status !== 'draft' }">
          <t-checkbox :checked="checked.has(d.id)" :disabled="d.status !== 'draft'"
            @change="toggle(d.id)" />
          <span class="draft-seq">{{ d.seq }}</span>
          <div class="draft-fields">
            <t-input v-model="d.title" size="small" :disabled="d.status !== 'draft'" />
            <div class="draft-meta">
              <t-select v-model="d.priority" size="small" class="meta-priority"
                :disabled="d.status !== 'draft'" :options="priorityOptions" />
              <t-input v-model="d.owner" size="small" class="meta-owner"
                :disabled="d.status !== 'draft'" :placeholder="$t('meeting.itemDraftsOwner')" />
              <span v-if="d.parent_seq" class="draft-parent">
                {{ $t('meeting.itemDraftsChildOf', { seq: d.parent_seq }) }}
              </span>
              <t-tag v-if="d.status === 'synced'" theme="success" size="small" variant="light">
                {{ $t('meeting.itemDraftsSynced') }}
              </t-tag>
            </div>
            <t-textarea v-model="d.description" :autosize="{ minRows: 1, maxRows: 4 }"
              :disabled="d.status !== 'draft'" :placeholder="$t('meeting.itemDraftsDesc')" />
          </div>
        </div>

        <div class="draft-sync">
          <div class="sync-line">
            <span class="sync-label">{{ $t('meeting.itemDraftsProject') }}</span>
            <t-select v-model="projectId" class="sync-project" filterable clearable
              :options="projectOptions" :placeholder="$t('meeting.itemDraftsProjectPlaceholder')" />
          </div>
          <div class="sync-line">
            <span class="sync-label">{{ $t('meeting.itemDraftsMode') }}</span>
            <t-radio-group v-model="mode" variant="default-filled">
              <t-radio-button value="create">{{ $t('meeting.itemDraftsModeCreate') }}</t-radio-button>
              <t-radio-button v-if="hasSource" value="both">{{ $t('meeting.itemDraftsModeBoth') }}</t-radio-button>
              <t-radio-button v-if="hasSource" value="backfill">{{ $t('meeting.itemDraftsModeBackfill') }}</t-radio-button>
            </t-radio-group>
          </div>
          <div class="sync-actions">
            <t-button theme="primary" :loading="syncing" @click="sync">
              {{ $t('meeting.itemDraftsSync') }}
            </t-button>
          </div>
        </div>
      </template>
      </template>
    </div>
    <template #footer>
      <t-button theme="default" variant="outline" @click="close">{{ $t('meeting.cancel') }}</t-button>
    </template>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { MessagePlugin } from 'tdesign-vue-next';
import {
  generateItemDrafts, listItemDrafts, syncItemDrafts, updateItemDraft,
  type MeetingItemDraft, type MeetingItemSyncMode,
} from '@/api/meeting';
import { listProjects, type SopProject } from '@/api/sop';

const props = defineProps<{
  visible: boolean;
  roomId: string;
  // 会议是否由某条 SOP 事项发起：决定是否提供「回填原事项」同步方式
  hasSource?: boolean;
  // 来源事项 ID：新建的顶层草稿会作为它的子事项落库
  sourceItemId?: string;
}>();
const emit = defineEmits<{ 'update:visible': [boolean]; synced: [] }>();

const { t } = useI18n();
const drafts = ref<MeetingItemDraft[]>([]);
const projects = ref<SopProject[]>([]);
const checked = ref<Set<string>>(new Set());
const loading = ref(false);
const generating = ref(false);
const syncing = ref(false);
const projectId = ref('');
const mode = ref<MeetingItemSyncMode>('create');
// 打开时的字段快照：同步前只把改动过的行 PATCH 回去，减少无谓写请求
let snapshot = new Map<string, string>();

const priorityOptions = ['P0', 'P1', 'P2', 'P3'].map((v) => ({ label: v, value: v }));
const projectOptions = computed(() => projects.value.map((p) => ({ label: p.name, value: p.id })));
const draftRows = computed(() => drafts.value.filter((d) => d.status === 'draft'));
const allChecked = computed(() => draftRows.value.length > 0
  && draftRows.value.every((d) => checked.value.has(d.id)));
const partlyChecked = computed(() => !allChecked.value
  && draftRows.value.some((d) => checked.value.has(d.id)));

watch(() => props.visible, (v) => {
  if (v) void load();
});

// 打开：并行拉草稿与项目列表；默认勾选全部未同步草稿
async function load() {
  if (!props.roomId) return;
  loading.value = true;
  try {
    const [rows, projectsRes] = await Promise.all([listItemDrafts(props.roomId), listProjects()]);
    applyRows(rows);
    projects.value = projectsRes ?? [];
    if (!projectId.value && projects.value.length) projectId.value = projects.value[0].id;
  } catch (e) {
    MessagePlugin.error((e as Error)?.message || t('meeting.itemDraftsLoadFailed'));
  } finally {
    loading.value = false;
  }
}

function applyRows(rows: MeetingItemDraft[] | null | undefined) {
  // 后端空数据可能回 null，这里统一兜底为空数组
  const list = rows ?? [];
  drafts.value = list;
  checked.value = new Set(list.filter((d) => d.status === 'draft').map((d) => d.id));
  snapshot = new Map(list.map((d) => [d.id, rowKey(d)]));
  mode.value = props.hasSource ? 'both' : 'create';
}

// 参与 diff 的字段串：标题/描述/优先级/负责人任一变化才回写
function rowKey(d: MeetingItemDraft): string {
  return [d.title, d.description, d.priority, d.owner].join('\u0001');
}

function toggle(id: string) {
  const next = new Set(checked.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  checked.value = next;
}

function toggleAll(v: boolean) {
  checked.value = new Set(v ? draftRows.value.map((d) => d.id) : []);
}

async function generate() {
  generating.value = true;
  try {
    const rows = await generateItemDrafts(props.roomId);
    applyRows(rows);
    MessagePlugin.success(t('meeting.itemDraftsGenerated'));
  } catch (e) {
    MessagePlugin.error((e as Error)?.message || t('meeting.itemDraftsGenerateFailed'));
  } finally {
    generating.value = false;
  }
}

// 同步：先回写编辑过的草稿，再调用同步接口（幂等，重复点不会重复建项）
async function sync() {
  const ids = [...checked.value];
  // 仅回填时不需要勾选草稿；其余模式至少要有一条
  if (!ids.length && mode.value !== 'backfill') {
    MessagePlugin.warning(t('meeting.itemDraftsNoSelection'));
    return;
  }
  if (mode.value !== 'backfill' && !projectId.value) {
    MessagePlugin.warning(t('meeting.itemDraftsNoProject'));
    return;
  }
  syncing.value = true;
  try {
    for (const d of drafts.value) {
      if (d.status !== 'draft' || !checked.value.has(d.id)) continue;
      if (rowKey(d) === snapshot.get(d.id)) continue;
      await updateItemDraft(props.roomId, d.id, {
        title: d.title, description: d.description, priority: d.priority, owner: d.owner,
      });
    }
    const result = await syncItemDrafts(props.roomId, {
      project_id: projectId.value,
      draft_ids: ids,
      // 仅「回填 + 新建」时把新事项挂到来源事项下；纯新建按独立事项落库
      parent_item_id: mode.value === 'both' ? (props.sourceItemId || undefined) : undefined,
      mode: mode.value,
    });
    MessagePlugin.success(t('meeting.itemDraftsSyncDone', { n: result.items.length }));
    emit('synced');
    await load();
  } catch (e) {
    MessagePlugin.error((e as Error)?.message || t('meeting.itemDraftsSyncFailed'));
  } finally {
    syncing.value = false;
  }
}

function close() {
  emit('update:visible', false);
}
</script>

<style lang="less" scoped>
// 整理为事项：纸感编辑风，表格化草稿行 + 发丝线分隔
.draft-body {
  min-height: 120px;
  color: var(--sop-ink);
}

.draft-hint {
  margin: 0 0 var(--app-space-3);
  color: var(--sop-muted);
  font-size: var(--app-text-xs);
  line-height: 1.7;
}

.draft-empty {
  display: flex;
  justify-content: center;
  padding: var(--app-space-8) 0;
}

.draft-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-2);
  margin-bottom: var(--app-space-2);
  padding-bottom: var(--app-space-2);
  border-bottom: 1px solid var(--sop-line);
}

.draft-row {
  display: flex;
  gap: 10px;
  padding: var(--app-space-3) 0;
  border-top: 1px dashed var(--sop-line);

  &.is-synced {
    opacity: 0.6;
  }

  &:first-of-type {
    border-top: 0;
  }
}

.draft-seq {
  flex: none;
  width: 22px;
  color: var(--sop-muted);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  line-height: 32px;
  text-align: center;
  font-variant-numeric: tabular-nums;
}

.draft-fields {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.draft-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--app-space-2);
}

.meta-priority {
  flex: none;
  width: 88px;
}

.meta-owner {
  flex: none;
  width: 160px;
}

.draft-parent {
  color: var(--sop-muted);
  font-size: var(--app-text-2xs);
}

.draft-sync {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin-top: var(--app-space-4);
  padding-top: var(--app-space-3);
  border-top: 1px solid var(--sop-line);
}

.sync-line {
  display: flex;
  align-items: center;
  gap: 10px;
}

.sync-label {
  flex: none;
  width: 72px;
  color: var(--sop-ink-2);
  font-size: var(--app-text-xs);
  font-weight: 500;
  letter-spacing: 0.02em;
}

.sync-project {
  width: 280px;
}

.sync-actions {
  display: flex;
  justify-content: flex-end;
  margin-top: 2px;
}
</style>
