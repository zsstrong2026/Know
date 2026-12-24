<template>
  <!-- 项目配置：摘要条 + 四个 Tab（基本设置 / 知识库与简报 / 代码仓库 / 危险操作）-->
  <div class="sop-settings">
    <div class="sop-settings-inner">
      <nav class="sop-crumb">
        <button class="sop-back" type="button" @click="backToItems">
          <span class="sop-back-arrow">←</span>{{ $t('sop.settings.backItems') }}
        </button>
        <span class="sop-crumb-sub">{{ $t('sop.settings.projectDesc') }}</span>
      </nav>

      <div v-if="!project" class="sop-empty-card">
        <t-empty :description="$t('sop.shell.noProject')" />
      </div>

      <template v-else>
        <header class="sop-summary sop-rise">
          <div class="sop-summary-mark" aria-hidden="true">{{ project.code.slice(0, 2) }}</div>
          <div class="sop-summary-main">
            <div class="sop-eyebrow">
              <i class="sop-eyebrow-dot"></i>
              SOP · {{ $t('sop.settings.projectTitle') }}
            </div>
            <h2 class="sop-summary-name">{{ project.name }}</h2>
            <p class="sop-summary-meta" :title="project.description || $t('sop.settings.noDesc')">
              <span class="sop-summary-code">{{ project.code }}</span>
              <span class="sop-summary-sep">/</span>
              <span class="sop-summary-desc">{{ project.description || $t('sop.settings.noDesc') }}</span>
            </p>
          </div>
          <div class="sop-summary-stats">
            <div class="sop-stat">
              <span class="sop-stat-k"><i></i>{{ $t('sop.settings.statItems') }}</span>
              <span class="sop-stat-v">{{ stats.total }}</span>
            </div>
            <div class="sop-stat">
              <span class="sop-stat-k"><i></i>{{ $t('sop.settings.statProgress') }}</span>
              <span class="sop-stat-v">{{ stats.running + stats.intervene }}</span>
            </div>
            <div class="sop-stat">
              <span class="sop-stat-k"><i></i>{{ $t('sop.settings.statKb') }}</span>
              <span class="sop-stat-v sop-stat-v--text" :title="kbLabel">{{ kbLabel }}</span>
            </div>
          </div>
          <t-button class="sop-save" theme="primary" :loading="saving" @click="saveBasic">
            {{ $t('sop.settings.save') }}
          </t-button>
        </header>

        <div class="sop-settings-tabs sop-rise" role="tablist">
          <button
            v-for="tab in tabs"
            :key="tab.key"
            type="button"
            class="sop-settings-tab"
            :class="{ on: activeTab === tab.key }"
            role="tab"
            :aria-selected="activeTab === tab.key"
            @click="activeTab = tab.key"
          >
            {{ tab.label }}
          </button>
        </div>

        <section v-if="activeTab === 'basic'" class="sop-pane">
          <div class="sop-cols">
            <div class="sop-card">
              <h4>{{ $t('sop.settings.basicTitle') }}</h4>
              <p class="sop-card-sub">{{ $t('sop.settings.basicSub') }}</p>
              <label class="sop-field">
                <span>{{ $t('sop.settings.name') }}</span>
                <t-input v-model="form.name" :maxlength="200" />
              </label>
              <label class="sop-field">
                <span>{{ $t('sop.settings.code') }}</span>
                <t-input v-model="form.code" disabled class="sop-mono" />
                <small class="sop-hint">{{ $t('sop.settings.codeHint', { code: project.code }) }}</small>
              </label>
              <label class="sop-field sop-field--grow">
                <span>{{ $t('sop.settings.desc') }}</span>
                <textarea v-model="form.description" class="sop-textarea" rows="6"
                  :placeholder="$t('sop.settings.descPlaceholder')" />
                <small class="sop-hint">{{ $t('sop.settings.descHint') }}</small>
              </label>
            </div>

            <div class="sop-card">
              <h4>{{ $t('sop.settings.defaultsTitle') }}</h4>
              <p class="sop-card-sub">{{ $t('sop.settings.defaultsSub') }}</p>
              <label class="sop-field">
                <span>{{ $t('sop.settings.defaultTemplate') }}</span>
                <t-select
                  v-model="form.default_template_id"
                  :options="templateOptions"
                  :placeholder="$t('sop.settings.defaultTemplateEmpty')"
                  clearable
                />
                <small class="sop-hint">{{ $t('sop.settings.defaultTemplateHint') }}</small>
              </label>
              <label class="sop-field">
                <span>{{ $t('sop.settings.defaultExecutor') }}</span>
                <t-select v-model="form.default_executor" :options="executorOptions" />
                <small class="sop-hint">{{ $t('sop.settings.defaultExecutorHint') }}</small>
              </label>
              <label class="sop-field">
                <span>{{ $t('sop.settings.defaultAgent') }}</span>
                <t-select
                  v-model="form.default_agent_id"
                  :options="agentOptions"
                  :loading="agentsLoading"
                  filterable
                  :placeholder="$t('sop.settings.defaultAgentEmpty')"
                />
                <small class="sop-hint">{{ $t('sop.settings.defaultAgentHint') }}</small>
              </label>
              <label class="sop-field">
                <span>{{ $t('sop.settings.onSuccess') }}</span>
                <t-select
                  v-model="form.on_run_success_item_status"
                  :options="onSuccessOptions"
                  :placeholder="$t('sop.settings.onSuccessNone')"
                  clearable
                />
                <small class="sop-hint">{{ $t('sop.settings.onSuccessHint') }}</small>
              </label>
              <div class="sop-field">
                <span>{{ $t('sop.settings.workspace') }}</span>
                <div class="sop-path-row">
                  <t-input
                    v-model="form.workspace_root"
                    class="sop-mono sop-grow"
                    :placeholder="$t('sop.settings.workspacePlaceholder')"
                  />
                  <!-- 目录浏览器对所有部署可用：浏览器版没有原生选择器 -->
                  <t-button variant="outline" @click="dirPickerVisible = true">
                    {{ $t('sop.settings.workspaceBrowse') }}
                  </t-button>
                </div>
                <small class="sop-hint">{{ $t('sop.settings.workspaceHint') }}</small>
              </div>
            </div>
          </div>

          <div class="sop-card sop-card--wide">
            <h4>{{ $t('sop.settings.notifyTitle') }}</h4>
            <p class="sop-card-sub">{{ $t('sop.settings.notifySub') }}</p>
            <div class="sop-switchrow">
              <t-switch v-model="form.notify_on_gate_or_fail" />
              <span>{{ $t('sop.settings.notifyLabel') }}</span>
            </div>
          </div>
        </section>

        <section v-if="activeTab === 'kb'" class="sop-pane">
          <div class="sop-cols sop-cols--asym">
            <div>
              <div class="sop-card">
                <h4>
                  {{ $t('sop.kbCard.title') }}
                  <span class="sop-tag" :class="kbOwnerClass">{{ kbOwnerLabel }}</span>
                </h4>
                <p class="sop-card-sub">{{ $t('sop.kbCard.sub') }}</p>
                <div class="sop-kv"><span class="k">{{ $t('sop.settings.kbCurrent') }}</span><span class="v">{{ kbLabel }}</span></div>
                <div class="sop-kv"><span class="k">{{ $t('sop.settings.kbBrief') }}</span><span class="v">{{ briefDocLabel }}</span></div>
                <div class="sop-kv sop-kv--last">
                  <span class="k">{{ $t('sop.settings.kbDelete') }}</span>
                  <span class="v">{{ kbDeletePolicy }}</span>
                </div>
                <div class="sop-row">
                  <t-select
                    :model-value="kbSelectValue"
                    class="sop-grow"
                    :options="kbOptions"
                    :placeholder="$t('sop.kbCard.bindTitle')"
                    @update:model-value="onKbPick"
                  />
                  <t-button
                    size="small"
                    :disabled="!rebindKbId || rebindKbId === project.kb_id || rebindingKb"
                    :loading="rebindingKb"
                    @click="rebindKB"
                  >
                    {{ $t('sop.kbCard.bindConfirm') }}
                  </t-button>
                  <t-button
                    size="small"
                    theme="danger"
                    variant="outline"
                    :disabled="project.kb_owner !== 'project' || !project.kb_id"
                    :title="$t('sop.kbCard.unbindWarn')"
                    @click="askUnbindKb"
                  >
                    {{ $t('sop.kbCard.unbindDelete') }}
                  </t-button>
                </div>
                <small class="sop-hint">{{ $t('sop.settings.kbRebindHint') }}</small>
              </div>

              <div class="sop-card">
                <h4>引用编译知识</h4>
                <p class="sop-card-sub">
                  把已发布的编译资产（本体实例 / 知识图谱）绑定到本项目，项目内 Agent 节点执行时会作为事实依据注入任务书。
                </p>
                <div v-if="compileAssetIds.length" class="sop-compile-refs">
                  <t-tag
                    v-for="id in compileAssetIds"
                    :key="id"
                    size="small"
                    variant="light"
                    theme="success"
                    closable
                    :title="catalogLabelOf(id)"
                    @close="removeCompileRef(id)"
                  >
                    {{ catalogLabelOf(id) }}
                  </t-tag>
                </div>
                <div v-else class="sop-compile-empty">尚未引用编译资产</div>
                <div class="sop-row">
                  <t-button size="small" variant="outline" :loading="savingCompileRefs" @click="compilePickerVisible = true">
                    选择编译资产
                  </t-button>
                </div>
                <div class="sop-compile-guide">
                  <div class="sop-compile-guide-title">节点接入说明</div>
                  <ul>
                    <li>方式一：项目绑定后，任务书自动注入上述资产快照，节点无需额外配置。</li>
                    <li>
                      方式二：Agent 节点在 MCP / Skills 中启用
                      <code>compile_list_assets</code>、<code>compile_get_schema</code>、
                      <code>compile_query_entities</code>、<code>compile_query_relations</code> 主动查询。
                    </li>
                    <li>方式三：在对应编译空间生成编译 Skill，并安装到节点使用的沙箱配置。</li>
                  </ul>
                </div>
              </div>

              <div class="sop-card">
                <h4>{{ $t('sop.brief.panelTitle') }}</h4>
                <p class="sop-card-sub">{{ $t('sop.settings.briefSub', { name: project.name }) }}</p>
                <div class="sop-kv">
                  <span class="k">{{ $t('sop.settings.briefLast') }}</span>
                  <span class="v">{{ briefLastText }}</span>
                </div>
                <div class="sop-kv sop-kv--last">
                  <span class="k">{{ $t('sop.brief.preview') }}</span>
                  <span class="v">
                    <span v-if="!briefKbBound" class="sop-tag sop-tag--muted">{{ $t('sop.brief.unbound') }}</span>
                    <span v-else-if="briefStale" class="sop-tag sop-tag--warn">
                      {{ $t('sop.brief.stale', { n: briefNotesMaxSeq - briefRenderedSeq }) }}
                    </span>
                    <span v-else class="sop-tag sop-tag--brand">{{ $t('sop.brief.synced') }}</span>
                  </span>
                </div>
                <div class="sop-row sop-row--end">
                  <t-button size="small" variant="outline" @click="briefPanelVisible = true">
                    {{ $t('sop.split.panel') }}
                  </t-button>
                  <t-button
                    v-if="briefStale && briefKbBound"
                    size="small"
                    theme="primary"
                    :loading="renderingBrief"
                    @click="renderBriefNow"
                  >
                    {{ $t('sop.brief.renderNow') }}
                  </t-button>
                </div>
              </div>
            </div>

            <div class="sop-card sop-card--preview">
              <h4>{{ $t('sop.brief.preview') }}</h4>
              <p class="sop-card-sub">
                {{ project.kb_id ? $t('sop.settings.briefPreviewSub') : $t('sop.settings.briefNoKb') }}
              </p>
              <div class="sop-preview">
                <PmMarkdown v-if="briefMarkdown.trim()" :content="briefMarkdown" />
                <t-empty v-else :description="$t('sop.brief.previewEmpty')" />
              </div>
            </div>
          </div>
        </section>

        <section v-if="activeTab === 'repos'" class="sop-pane">
          <div class="sop-card">
            <h4>
              {{ $t('sop.settings.repoTitle') }}
              <span class="sop-card-note">{{ $t('sop.settings.repoCount', { n: repos.length }) }}</span>
            </h4>
            <p class="sop-card-sub">{{ $t('sop.settings.repoSub') }}</p>

            <div v-if="!repos.length" class="sop-repo-empty">
              <div class="sop-repo-empty-title">{{ $t('sop.settings.repoEmpty') }}</div>
              <ol class="sop-repo-steps">
                <li>{{ $t('sop.settings.repoStep1') }}</li>
                <li>{{ $t('sop.settings.repoStep2') }}</li>
                <li>{{ $t('sop.settings.repoStep3') }}</li>
              </ol>
              <t-button theme="primary" variant="outline" @click="openAddRepo">
                {{ $t('sop.settings.repoAddFirst') }}
              </t-button>
            </div>

            <template v-else>
              <div v-for="repo in repos" :key="repo.id" class="sop-repo-row">
                <div class="sop-repo-main">
                  <div class="sop-repo-name">
                    {{ repo.name }}
                    <span class="sop-tag sop-tag--sm">{{ repo.branch || 'main' }}</span>
                    <span v-if="repo.default" class="sop-tag sop-tag--brand sop-tag--sm">{{ $t('sop.settings.repoDefault') }}</span>
                  </div>
                  <div class="sop-repo-url">{{ repo.url }}</div>
                </div>
                <div class="sop-repo-actions">
                  <t-button v-if="!repo.default" size="small" variant="text" @click="makeDefault(repo)">
                    {{ $t('sop.settings.repoSetDefault') }}
                  </t-button>
                  <t-button size="small" variant="text" theme="danger" @click="askRemoveRepo(repo)">
                    {{ $t('sop.settings.repoRemove') }}
                  </t-button>
                </div>
              </div>
              <div class="sop-row">
                <t-button size="small" theme="primary" variant="outline" @click="openAddRepo">
                  {{ $t('sop.settings.repoAdd') }}
                </t-button>
              </div>
            </template>
          </div>
          <div class="sop-tip">
            <span>⑂</span>
            <div>{{ $t('sop.settings.repoTip') }}</div>
          </div>
        </section>
        <section v-if="activeTab === 'danger'" class="sop-pane">
          <div class="sop-card sop-card--danger">
            <h4 class="sop-danger-title">{{ $t('sop.settings.dangerTitle') }}</h4>
            <p class="sop-card-sub">{{ $t('sop.settings.dangerSub') }}</p>
            <div class="sop-kv">
              <span class="k">{{ $t('sop.settings.dangerWillDelete') }}</span>
              <span class="v">{{ $t('sop.settings.dangerWillDeleteValue', { items: stats.total, runs: runCount }) }}</span>
            </div>
            <div class="sop-kv">
              <span class="k">{{ $t('sop.settings.dangerKb') }}</span>
              <span class="v">{{ dangerKbPolicy }}</span>
            </div>
            <div class="sop-kv sop-kv--last">
              <span class="k">{{ $t('sop.settings.dangerKeep') }}</span>
              <span class="v">{{ $t('sop.settings.dangerKeepValue') }}</span>
            </div>
            <div class="sop-row sop-row--end">
              <t-tooltip :content="deleteBlockedReason" :disabled="!deleteBlockedReason">
                <t-button theme="danger" :disabled="!!deleteBlockedReason" @click="askDeleteProject">
                  {{ $t('sop.settings.dangerDelete') }}
                </t-button>
              </t-tooltip>
            </div>
          </div>
        </section>
      </template>
    </div>

    <t-dialog
      v-model:visible="repoModal.visible"
      :header="$t('sop.settings.repoAddTitle')"
      width="520px"
      placement="center"
      :confirm-btn="{ content: $t('sop.settings.repoAdd'), loading: repoModal.submitting }"
      :cancel-btn="$t('common.cancel')"
      :on-confirm="submitRepo"
    >
      <label class="sop-field">
        <span>{{ $t('sop.settings.repoUrl') }}</span>
        <t-input v-model="repoModal.url" class="sop-mono" placeholder="https://github.com/org/repo.git" />
      </label>
      <label class="sop-field">
        <span>{{ $t('sop.settings.repoBranch') }}</span>
        <t-input v-model="repoModal.branch" class="sop-mono" placeholder="main" />
      </label>
      <label class="sop-field">
        <span>{{ $t('sop.settings.repoName') }}</span>
        <t-input v-model="repoModal.name" :placeholder="$t('sop.settings.repoNameHint')" />
      </label>
      <div v-if="repoModal.error" class="sop-form-error">{{ repoModal.error }}</div>
    </t-dialog>

    <SopProjectBriefPanel
      v-if="project"
      :visible="briefPanelVisible"
      :project-id="project.id"
      @close="briefPanelVisible = false"
      @changed="loadBriefStatus"
    />

    <!-- 引用编译知识：项目级绑定，随任务书注入各 Agent 节点 -->
    <CompileReferencePicker
      :visible="compilePickerVisible"
      :model-value="compileAssetIds"
      @update:model-value="onCompileRefsConfirm"
      @close="compilePickerVisible = false"
    />

    <!-- 工作区根目录：服务端目录浏览器，选中的路径回填到输入框 -->
    <SopDirPicker
      v-model:visible="dirPickerVisible"
      :initial="form.workspace_root"
      @picked="form.workspace_root = $event"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRoute, useRouter } from 'vue-router';
import { storeToRefs } from 'pinia';
import { MessagePlugin } from 'tdesign-vue-next';
import {
  addRepo,
  deleteProject,
  getBrief,
  getProject,
  listRuns,
  listTemplates,
  removeRepo,
  renderBrief,
  replaceProjectKB,
  setDefaultRepo,
  unbindProjectKB,
  updateProject,
  type SopBriefStatus,
  type SopProject,
  type SopRepo,
} from '@/api/sop';
import { briefSeqStale } from '@/api/sop/helpers';
import { listAgents, type CustomAgent } from '@/api/agent';
import SopProjectBriefPanel from './components/SopProjectBriefPanel.vue';
import PmMarkdown from '@/views/pm/components/PmMarkdown.vue';
import { listKnowledgeBases } from '@/api/knowledge-base';
import { repoDisplayName, validateRepoURL, ITEM_STATUS_LABELS } from '@/api/sop/helpers';
import { useSopStore } from '@/stores/sop';
import { useConfirmDelete } from '@/components/settings/useConfirmDelete';
import SopDirPicker from './components/SopDirPicker.vue';
import CompileReferencePicker from '@/components/CompileReferencePicker.vue';
import { useCompileAssetCatalog } from '@/composables/useCompileAssetCatalog';

type SettingsTab = 'basic' | 'kb' | 'repos' | 'danger';

const SETTINGS_TABS: SettingsTab[] = ['basic', 'kb', 'repos', 'danger'];

/** 「跟随空间默认对话模型」在下拉里的占位值：空串会被 TDesign 当作未选择而显示占位符。 */
const FOLLOW_DEFAULT_AGENT = 'default';

const router = useRouter();
const route = useRoute();
const { t } = useI18n();
const confirmDanger = useConfirmDelete();
const store = useSopStore();
const { currentProject, itemStats } = storeToRefs(store);

const project = ref<SopProject | null>(null);
const repos = ref<SopRepo[]>([]);
const templates = ref<{ id: string; name: string; status: string }[]>([]);
const kbList = ref<{ id: string; name: string }[]>([]);
const agents = ref<CustomAgent[]>([]);
const agentsLoading = ref(false);
const runCount = ref(0);
const activeRuns = ref(0);
const rebindKbId = ref('');
const saving = ref(false);
const dirPickerVisible = ref(false);
const rebindingKb = ref(false);
const renderingBrief = ref(false);
const briefPanelVisible = ref(false);
const brief = ref<SopBriefStatus | null>(null);
const compilePickerVisible = ref(false);
const savingCompileRefs = ref(false);
const { labelOf: catalogLabelOf, ensureLoaded: ensureCompileCatalog } = useCompileAssetCatalog();
// 项目绑定的已发布编译资产 ID（执行时注入节点任务书）
const compileAssetIds = computed(() => project.value?.compile_asset_ids || []);

/** 更新项目编译资产引用：后端校验已发布后落库，返回最新项目。 */
async function onCompileRefsConfirm(ids: string[]) {
  if (!project.value) return;
  savingCompileRefs.value = true;
  try {
    const updated = await updateProject(project.value.id, { compile_asset_ids: ids });
    project.value = updated;
    MessagePlugin.success('已更新编译知识引用');
  } catch (error: any) {
    MessagePlugin.error(error?.message || '更新编译知识引用失败');
  } finally {
    savingCompileRefs.value = false;
  }
}

async function removeCompileRef(id: string) {
  await onCompileRefsConfirm(compileAssetIds.value.filter((x) => x !== id));
}
const activeTab = ref<SettingsTab>(
  // 支持 ?tab=kb 直达「知识库与简报」：事项页提示「知识库已删除」时点一下就能到这里
  SETTINGS_TABS.find((key) => key === route.query.tab) || 'basic',
);
const repoModal = reactive({ visible: false, url: '', branch: 'main', name: '', error: '', submitting: false });

const form = reactive({
  name: '',
  code: '',
  description: '',
  default_template_id: '',
  default_executor: 'platform_agent',
  /** 新建事项时 AI 拆解的默认智能体；FOLLOW_DEFAULT_AGENT 表示跟随空间默认对话模型 */
  default_agent_id: FOLLOW_DEFAULT_AGENT,
  on_run_success_item_status: '',
  workspace_root: '',
  notify_on_gate_or_fail: true,
});

const stats = computed(() => itemStats.value);

const tabs = computed<{ key: SettingsTab; label: string }[]>(() => [
  { key: 'basic', label: t('sop.settings.tabBasic') },
  { key: 'kb', label: t('sop.settings.tabKb') },
  {
    key: 'repos',
    label: repos.value.length
      ? t('sop.settings.tabReposCount', { n: repos.value.length })
      : t('sop.settings.tabRepos'),
  },
  { key: 'danger', label: t('sop.settings.tabDanger') },
]);

const templateOptions = computed(() =>
  templates.value
    .filter((tpl) => tpl.status === 'published')
    .map((tpl) => ({ label: tpl.name, value: tpl.id })),
);

const executorOptions = computed(() => [
  { label: t('sop.settings.executorPlatform'), value: 'platform_agent' },
]);

/** 默认拆解智能体：首项空值=跟随空间默认对话模型，其余按内置/我的分组。 */
const agentOptions = computed(() => {
  const toOption = (agent: CustomAgent) => ({ label: agent.name, value: agent.id });
  const groups = [
    {
      group: t('sop.settings.agentGroupBuiltin'),
      children: agents.value.filter((agent) => agent.is_builtin).map(toOption),
    },
    {
      group: t('sop.settings.agentGroupMine'),
      children: agents.value.filter((agent) => !agent.is_builtin).map(toOption),
    },
  ].filter((item) => item.children.length > 0);
  return [{ label: t('sop.settings.defaultAgentEmpty'), value: FOLLOW_DEFAULT_AGENT }, ...groups];
});

const onSuccessOptions = computed(() =>
  ['todo', 'in_progress', 'in_review', 'done'].map((status) => ({
    label: ITEM_STATUS_LABELS[status as keyof typeof ITEM_STATUS_LABELS],
    value: status,
  })),
);

const kbOptions = computed(() => kbList.value.map((kb) => ({ label: kb.name, value: kb.id })));

/**
 * 下拉始终回显当前已绑定的库；选择新库只更新 rebindKbId 这个「待绑定草稿」，
 * 这样绑定成功后框里仍显示实际绑定项，且顶部保存不会把旧值重复提交触发改绑。
 */
const kbSelectValue = computed(() => rebindKbId.value || project.value?.kb_id || '');

/** 选中下拉项时只记录待绑定草稿，真正的绑定仍由「确认绑定」触发。 */
function onKbPick(value: unknown) {
  rebindKbId.value = value ? String(value) : '';
}

const kbLabel = computed(() => {
  if (!project.value?.kb_id) return t('sop.settings.kbUnbound');
  return kbList.value.find((kb) => kb.id === project.value?.kb_id)?.name || project.value.kb_id;
});

const kbOwnerLabel = computed(() => {
  switch (project.value?.kb_owner) {
    case 'linked':
      return t('sop.settings.kbOwnerLinked');
    case 'pm':
      return t('sop.settings.kbOwnerPm');
    case 'project':
      return t('sop.settings.kbOwnerProject');
    default:
      return t('sop.settings.kbOwnerNone');
  }
});

const kbOwnerClass = computed(() => {
  if (!project.value?.kb_id) return 'sop-tag--muted';
  return project.value.kb_owner === 'project' ? 'sop-tag--brand' : 'sop-tag--gray';
});

const kbDeletePolicy = computed(() => {
  if (!project.value?.kb_id) return t('sop.settings.kbPolicyNone');
  return project.value.kb_owner === 'project'
    ? t('sop.settings.kbPolicyProject')
    : t('sop.settings.kbPolicyLinked');
});

const dangerKbPolicy = computed(() => {
  if (!project.value?.kb_id) return t('sop.settings.kbPolicyNone');
  return project.value.kb_owner === 'project'
    ? t('sop.settings.dangerKbProject', { name: kbLabel.value })
    : t('sop.settings.dangerKbLinked', { name: kbLabel.value });
});

const briefDocLabel = computed(() =>
  project.value?.kb_id ? t('sop.settings.briefRendered') : t('sop.settings.briefUnbound'),
);

const briefMarkdown = computed(() => brief.value?.markdown || '');
const briefRenderedSeq = computed(() => brief.value?.rendered_seq || 0);
const briefNotesMaxSeq = computed(() => brief.value?.notes_max_seq || 0);
const briefKbBound = computed(() => !!brief.value?.kb_bound);
const briefStale = computed(() =>
  briefSeqStale(briefRenderedSeq.value, briefNotesMaxSeq.value),
);
const briefLastText = computed(() => {
  const at = brief.value?.last_rendered_at;
  if (!at) return t('sop.settings.briefNever');
  return at;
});

const deleteBlockedReason = computed(() => {
  if (!project.value) return t('sop.settings.deleteNoProject');
  if (store.projects.length <= 1) return t('sop.settings.deleteLast');
  if (activeRuns.value > 0) return t('sop.settings.deleteBusy', { n: activeRuns.value });
  return '';
});

watch(
  () => store.currentProjectId,
  () => {
    activeTab.value = 'basic';
    void load();
  },
);

function backToItems() {
  void router.push({ name: 'sopItems' });
}

function syncForm(target: SopProject) {
  form.name = target.name;
  form.code = target.code;
  form.description = target.description;
  form.default_template_id = target.default_template_id;
  form.default_executor = target.default_executor || 'platform_agent';
  form.default_agent_id = target.default_agent_id || FOLLOW_DEFAULT_AGENT;
  form.on_run_success_item_status = target.on_run_success_item_status;
  form.workspace_root = target.workspace_root;
  form.notify_on_gate_or_fail = target.notify_on_gate_or_fail;
}

/**
 * 打开本页时可能带着 localStorage 里的旧项目 id（项目已被删/换账号），
 * 或项目列表还没拉回来。先对齐到真实存在的项目，避免 404 变成未捕获异常。
 */
async function ensureProject(): Promise<string> {
  if (!store.projects.length) {
    await store.loadProjects().catch(() => undefined);
  }
  const ids = store.projects.map((p) => p.id);
  if (ids.includes(store.currentProjectId)) return store.currentProjectId;
  const fallback = ids[0] || '';
  if (fallback) await store.switchProject(fallback).catch(() => undefined);
  return fallback;
}

async function load() {
  const projectId = await ensureProject();
  if (!projectId) {
    project.value = null;
    return;
  }
  let detail: SopProject;
  let runs: Awaited<ReturnType<typeof listRuns>>;
  try {
    [detail, runs] = await Promise.all([
      getProject(projectId),
      listRuns({ project_id: projectId }).catch(() => []),
    ]);
  } catch {
    project.value = null;
    return;
  }
  project.value = detail;
  repos.value = detail.repos || [];
  runCount.value = runs.length;
  // 进行中/待审批的运行会阻塞删除：后端也会拒绝，前端提前禁用并说明原因
  activeRuns.value = runs.filter((run) =>
    ['queued', 'running', 'waiting', 'paused'].includes(run.status),
  ).length;
  syncForm(detail);
  // 附录数据失败不阻塞页面：下拉为空比整页报错更好用
  const [tpls, kbs] = await Promise.all([
    listTemplates(projectId).catch(() => []),
    listKnowledgeBases().catch(() => ({ data: [] as { id: string; name: string }[] })),
  ]);
  templates.value = tpls;
  const kbData = (kbs as { data?: { id: string; name: string }[] })?.data || [];
  kbList.value = kbData.map((kb) => ({ id: String(kb.id), name: kb.name }));
  await loadAgentOptions();
  await store.loadStats().catch(() => undefined);
  await loadBriefStatus();
  // 编译资产目录用于 chip 名称展示，失败不阻塞配置页
  void ensureCompileCatalog().catch(() => undefined);
}

/** 默认智能体下拉的数据源：失败不影响配置页其他部分。 */
async function loadAgentOptions() {
  agentsLoading.value = true;
  try {
    const res = await listAgents();
    agents.value = res.data ?? [];
  } catch {
    agents.value = [];
  } finally {
    agentsLoading.value = false;
  }
}

/** 简报状态（正文 + 水位 + 绑库）：失败不阻塞配置页，只让卡片显示未渲染。 */
async function loadBriefStatus() {
  if (!project.value) return;
  try {
    brief.value = await getBrief(project.value.id);
  } catch {
    brief.value = null;
  }
}

/** 改绑知识库：后端把旧自建库改名「（已迁移）」并清空简报绑定后全量重渲染。 */
async function rebindKB() {
  if (!project.value || !rebindKbId.value) return;
  rebindingKb.value = true;
  try {
    project.value = await replaceProjectKB(project.value.id, rebindKbId.value);
    repos.value = project.value.repos || [];
    rebindKbId.value = '';
    MessagePlugin.success(t('sop.kbCard.bindDone'));
    await store.loadProjects().catch(() => undefined);
    await loadBriefStatus();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.kbCard.bindFailed'));
  } finally {
    rebindingKb.value = false;
  }
}

/** 卡片上的「立即重新生成」：等价于面板里的同一操作。 */
async function renderBriefNow() {
  if (!project.value) return;
  renderingBrief.value = true;
  try {
    brief.value = await renderBrief(project.value.id);
    MessagePlugin.success(t('sop.brief.rendered'));
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.brief.renderFailed'));
  } finally {
    renderingBrief.value = false;
  }
}

async function saveBasic() {
  if (!project.value) return;
  const name = form.name.trim();
  if (!name) {
    MessagePlugin.warning(t('sop.project.nameRequired'));
    return;
  }
  saving.value = true;
  try {
    // 描述多行折叠为单行：后端按单行存，避免列表/统计带出现换行
    const updated = await updateProject(project.value.id, {
      name,
      description: form.description.replace(/\s*\n\s*/g, ' ').trim(),
      kb_id: rebindKbId.value || undefined,
      default_template_id: form.default_template_id || undefined,
      default_executor: form.default_executor || undefined,
      // 空串是有意义的（改回跟随空间默认模型），所以不能像其他字段一样省略
      default_agent_id:
        form.default_agent_id === FOLLOW_DEFAULT_AGENT ? '' : form.default_agent_id,
      on_run_success_item_status: form.on_run_success_item_status || undefined,
      workspace_root: form.workspace_root.trim() || undefined,
      notify_on_gate_or_fail: form.notify_on_gate_or_fail,
    });
    project.value = updated;
    repos.value = updated.repos || [];
    syncForm(updated);
    if (rebindKbId.value) rebindKbId.value = '';
    MessagePlugin.success(t('sop.settings.saveSuccess'));
    await store.loadProjects();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.settings.saveFailed'));
  } finally {
    saving.value = false;
  }
}

function openAddRepo() {
  repoModal.visible = true;
  repoModal.url = '';
  repoModal.branch = 'main';
  repoModal.name = '';
  repoModal.error = '';
  repoModal.submitting = false;
}

async function submitRepo() {
  if (!project.value) return;
  const url = repoModal.url.trim();
  repoModal.error = '';
  if (!validateRepoURL(url)) {
    repoModal.error = t('sop.settings.repoUrlInvalid');
    return;
  }
  repoModal.submitting = true;
  try {
    const added = await addRepo(project.value.id, {
      url,
      branch: repoModal.branch.trim() || 'main',
      name: repoModal.name.trim() || repoDisplayName(url),
    });
    repos.value = [...repos.value, added];
    await refreshProject();
    repoModal.visible = false;
    MessagePlugin.success(t('sop.settings.repoAdded'));
  } catch (error: any) {
    repoModal.error = error?.message || t('sop.settings.repoAddFailed');
  } finally {
    repoModal.submitting = false;
  }
}

async function makeDefault(repo: SopRepo) {
  if (!project.value) return;
  try {
    await setDefaultRepo(project.value.id, repo.id);
    await refreshProject();
    MessagePlugin.success(t('sop.settings.repoDefaultSet', { name: repo.name }));
  } catch {
    MessagePlugin.error(t('sop.settings.repoDefaultFailed'));
  }
}

function askRemoveRepo(repo: SopRepo) {
  if (!project.value) return;
  confirmDanger({
    title: t('sop.settings.repoRemoveTitle'),
    body: t('sop.settings.repoRemoveBody', { name: repo.name }),
    confirmText: t('sop.settings.repoRemove'),
    onConfirm: async () => {
      try {
        await removeRepo(project.value!.id, repo.id);
        await refreshProject();
        MessagePlugin.success(t('sop.settings.repoRemoved'));
      } catch {
        MessagePlugin.error(t('sop.settings.repoRemoveFailed'));
      }
    },
  });
}

async function refreshProject() {
  if (!project.value) return;
  const detail = await getProject(project.value.id);
  project.value = detail;
  repos.value = detail.repos || [];
  await store.loadProjects().catch(() => undefined);
}

function askDeleteProject() {
  if (!project.value) return;
  confirmDanger({
    title: t('sop.settings.dangerConfirmTitle', { name: project.value.name }),
    body: t('sop.settings.dangerConfirmBody', {
      items: stats.value.total,
      runs: runCount.value,
    }),
    confirmText: t('sop.settings.dangerDelete'),
    onConfirm: async () => {
      try {
        await deleteProject(project.value!.id);
        MessagePlugin.success(t('sop.settings.dangerDeleted'));
        await store.loadProjects();
        await router.push({ name: 'sopItems' });
      } catch (error: any) {
        MessagePlugin.error(error?.message || t('sop.settings.dangerDeleteFailed'));
      }
    },
  });
}

function askUnbindKb() {
  confirmDanger({
    title: t('sop.settings.kbUnbindTitle'),
    body: t('sop.settings.kbUnbindBody'),
    confirmText: t('sop.settings.kbUnbind'),
    onConfirm: async () => {
      if (!project.value) return;
      try {
        // 解绑走独立端点：自建库由后端连带删除，清空 kb_id/kb_owner 与简报绑定。
        // updateProject({kb_id:''}) 会被后端当成「未传」而变成空操作。
        const updated = await unbindProjectKB(project.value.id);
        project.value = updated;
        MessagePlugin.success(t('sop.settings.kbUnboundDone'));
        await store.loadProjects().catch(() => undefined);
      } catch (error: any) {
        MessagePlugin.error(error?.message || t('sop.settings.saveFailed'));
      }
    },
  });
}

onMounted(load);
</script>
<style lang="less" scoped src="./sopProjectSettings.less"></style>
