<template>
  <!-- 生成产物弹窗：选形态 + 标题 + 补充要求 → store.requestArtifact（202 异步） -->
  <!-- z-index 2700：需高于 ArtifactDrawer 显式设置的 2600，否则弹窗被抽屉面板遮挡 -->
  <t-dialog :visible="visible" :header="$t('meeting.generateArtifact')" :width="560" :z-index="2700"
    dialog-class-name="meeting-form-dialog"
    :close-on-overlay-click="false" attach="body"
    :confirm-btn="{ content: $t('meeting.generateArtifact'), loading: submitting, disabled: skillsLoading }"
    :cancel-btn="{ content: $t('meeting.cancel') }" @confirm="submit"
    @close="emit('update:visible', false)">
    <t-form :data="form" label-width="90" class="gen-form">
      <t-form-item :label="$t('meeting.artifactKind')" required>
        <div class="kind-grid">
          <button v-for="k in KINDS" :key="k.value" type="button" class="kind-cell"
            :class="{ 'is-active': form.kindType === k.value }" @click="form.kindType = k.value">
            {{ $t(k.label) }}
          </button>
        </div>
      </t-form-item>
      <t-form-item :label="$t('meeting.artifactGenerator')">
        <t-select v-model="form.agentId" :options="agentOptions"
          :placeholder="agentOptions.length ? $t('meeting.artifactGeneratorPlaceholder') : $t('meeting.artifactGeneratorEmpty')"
          :disabled="!agentOptions.length" />
      </t-form-item>
      <t-form-item :label="$t('meeting.artifactSkills')">
        <div class="skill-field">
          <t-select v-model="form.skillNames" :options="skillOptions" multiple clearable filterable
            :loading="skillsLoading" :disabled="skillsLoading"
            :placeholder="skillPlaceholder" />
          <p class="skill-hint">{{ skillHint }}</p>
        </div>
      </t-form-item>
      <t-form-item :label="$t('meeting.artifactTitle')">
        <t-input v-model="form.title" :maxlength="100"
          :placeholder="$t('meeting.artifactTitlePlaceholder')" />
      </t-form-item>
      <t-form-item :label="$t('meeting.artifactRequirement')">
        <t-textarea v-model="form.requirement" :autosize="{ minRows: 3, maxRows: 6 }"
          :placeholder="$t('meeting.artifactRequirementPlaceholder')" />
      </t-form-item>
    </t-form>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { MessagePlugin } from 'tdesign-vue-next';
import { useMeetingStore } from '@/stores/meeting';
import { filterBoundArtifactSkills, type ArtifactKindType } from '@/api/meeting';
import { getAgentById } from '@/api/agent';
import { listSkills } from '@/api/skill';
import { listSandboxConfigs } from '@/api/system';

const props = defineProps<{ visible: boolean; initialKind?: ArtifactKindType }>();
const emit = defineEmits<{ 'update:visible': [boolean]; requested: [] }>();

const { t } = useI18n();
const store = useMeetingStore();
const submitting = ref(false);

// 9 种形态（顺序即展示顺序；与后端白名单一致）。方案排首位并作为默认项
const KINDS: Array<{ value: ArtifactKindType; label: string }> = [
  { value: 'solution', label: 'meeting.kindSolution' },
  { value: 'report_markdown', label: 'meeting.kindReportMarkdown' },
  { value: 'minutes', label: 'meeting.kindMinutes' },
  { value: 'todo_list', label: 'meeting.kindTodoList' },
  { value: 'docx', label: 'meeting.kindDocx' },
  { value: 'xlsx', label: 'meeting.kindXlsx' },
  { value: 'pptx', label: 'meeting.kindPptx' },
  { value: 'html_report', label: 'meeting.kindHtmlReport' },
  { value: 'chart_image', label: 'meeting.kindChartImage' },
];

const form = reactive({
  kindType: 'solution' as ArtifactKindType,
  agentId: '',
  skillNames: [] as string[],
  title: '',
  requirement: '',
});

const skillOptions = ref<Array<{ label: string; value: string; description?: string }>>([]);
const skillsLoading = ref(false);
let skillLoadSeq = 0;

const skillPlaceholder = computed(() => {
  if (skillsLoading.value) return t('meeting.artifactSkillsLoading');
  return skillOptions.value.length
    ? t('meeting.artifactSkillsPlaceholder')
    : t('meeting.artifactSkillsNone');
});
const skillHint = computed(() => (skillsLoading.value
  ? t('meeting.artifactSkillsLoading')
  : skillOptions.value.length
    ? t('meeting.artifactSkillsHint')
    : t('meeting.artifactSkillsNone')));

// 生成智能体候选 = 本会议参会智能体；产物由所选智能体生成并在聊天流中署名
const agentOptions = computed(() => (store.currentRoom?.participants ?? [])
  .filter(p => p.kind === 'agent' && p.agent_id)
  .map(p => ({ label: p.display_name || p.agent_id.slice(0, 8), value: p.agent_id })));

// 拉取所选智能体绑定的技能：先取智能体配置（技能模式与绑定沙箱），再取沙箱内实际可用技能求交集。
// 默认勾选全部绑定技能（与原先全量可用行为一致），用户可取消部分或全部。
async function loadBoundSkills(agentId: string) {
  const seq = ++skillLoadSeq;
  skillOptions.value = [];
  form.skillNames = [];
  if (!agentId) return;
  skillsLoading.value = true;
  try {
    const agentRes = await getAgentById(agentId);
    const cfg = agentRes.data?.config;
    // 与后端 buildArtifactExecutor 一致：智能体未指定沙箱时回退租户第一个沙箱配置
    let sandboxId = cfg?.sandbox_config_id || '';
    if (!sandboxId) {
      const sandboxRes = await listSandboxConfigs().catch(() => null);
      sandboxId = sandboxRes?.data?.[0]?.id || '';
    }
    if (!sandboxId || cfg?.skills_selection_mode === 'none') {
      return;
    }
    const skillsRes = await listSkills(sandboxId);
    if (seq !== skillLoadSeq) return;
    skillOptions.value = filterBoundArtifactSkills(cfg, skillsRes.data ?? []);
    form.skillNames = skillOptions.value.map(o => o.value);
  } catch {
    if (seq === skillLoadSeq) {
      skillOptions.value = [];
      form.skillNames = [];
    }
  } finally {
    if (seq === skillLoadSeq) skillsLoading.value = false;
  }
}

let resettingForm = false;

// 每次打开重置表单，避免沿用上次残留；initialKind 让「生成方案」入口直达方案形态
watch(() => props.visible, (v) => {
  skillLoadSeq++; // 关闭时作废进行中的技能请求
  skillsLoading.value = false;
  if (v) {
    resettingForm = true;
    form.kindType = props.initialKind ?? 'solution';
    form.agentId = agentOptions.value[0]?.value ?? '';
    form.skillNames = [];
    form.title = '';
    form.requirement = '';
    resettingForm = false;
    void loadBoundSkills(form.agentId);
  }
});

watch(() => form.agentId, (agentId, prev) => {
  if (!resettingForm && props.visible && agentId !== prev) void loadBoundSkills(agentId);
}, { flush: 'sync' });

async function submit() {
  submitting.value = true;
  try {
    await store.requestArtifact(
      form.kindType, form.title.trim(), form.requirement.trim(), form.agentId, [...form.skillNames],
    );
    emit('update:visible', false);
    emit('requested'); // 抽屉据此保持在列表态，观看 loading 卡片
  } catch (e) {
    const msg = (e as Error)?.message || '';
    // 409：同房间已有生成任务（room 级互斥）
    if (msg.includes('409') || msg.includes('正在生成') || msg.includes('Conflict')) {
      MessagePlugin.warning(t('meeting.artifactBusy'));
      return;
    }
    MessagePlugin.error(msg || t('meeting.loadFailed'));
  } finally {
    submitting.value = false;
  }
}
</script>

<style lang="less" scoped>
.gen-form {
  padding-top: var(--app-space-2);
}

.skill-field {
  width: 100%;
}

.skill-hint {
  margin: var(--app-space-1) 0 0;
  font-size: var(--app-text-xs, 12px);
  color: var(--sop-ink-2);
  line-height: 1.5;
}

.kind-grid {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: var(--app-space-2);
  width: 100%;
}

// 单选形态：纸面描边，选中态走「苔绿淡底 + 1px 苔绿描边 + 苔绿加粗文字」
.kind-cell {
  height: 34px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-sm);
  background: var(--sop-card);
  color: var(--sop-ink-2);
  font-family: inherit;
  font-size: var(--app-text-sm);
  cursor: pointer;
  transition:
    border-color var(--app-motion-fast),
    background-color var(--app-motion-fast),
    color var(--app-motion-fast);

  &:hover {
    border-color: var(--sop-line-2);
    color: var(--sop-ink);
  }

  &:focus-visible {
    outline: 1px solid var(--sop-moss);
    outline-offset: 1px;
  }

  &.is-active {
    border-color: var(--sop-moss);
    background: var(--sop-moss-tint);
    color: var(--sop-moss);
    font-weight: 600;
  }
}
</style>
