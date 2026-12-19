<template>
  <div class="sop-tpls">
    <!-- 开篇：身份 + 存量马赛克（数字全部由已加载的模板列表现算，只读展示，不承担筛选） -->
    <section class="sop-brief sop-rise">
      <div class="sop-brief-main">
        <div class="sop-eyebrow">
          <i class="sop-eyebrow-dot"></i>
          SOP
        </div>
        <h2 class="sop-brief-title">{{ $t('sop.tpl.title') }}</h2>
        <p class="sop-brief-sub">{{ $t('sop.tpl.desc') }}</p>
        <div class="sop-chips">
          <span class="sop-chip sop-chip--ghost">{{ $t('sop.tpl.nodes', { n: stats.nodes }) }}</span>
        </div>
      </div>

      <div class="sop-stats">
        <div class="sop-stat sop-stat--all">
          <span class="sop-stat-k"><i></i>{{ $t('sop.tpl.title') }}</span>
          <span class="sop-stat-v">{{ stats.total }}</span>
        </div>
        <div class="sop-stat sop-stat--published">
          <span class="sop-stat-k"><i></i>{{ $t('sop.tpl.statusPublished') }}</span>
          <span class="sop-stat-v">{{ stats.published }}</span>
        </div>
        <div class="sop-stat sop-stat--draft">
          <span class="sop-stat-k"><i></i>{{ $t('sop.tpl.statusDraft') }}</span>
          <span class="sop-stat-v">{{ stats.draft }}</span>
        </div>
        <div class="sop-stat sop-stat--builtin">
          <span class="sop-stat-k"><i></i>{{ $t('sop.tpl.scopeBuiltin') }}</span>
          <span class="sop-stat-v">{{ stats.builtin }}</span>
        </div>
        <div class="sop-stat sop-stat--project">
          <span class="sop-stat-k"><i></i>{{ $t('sop.tpl.scopeProject') }}</span>
          <span class="sop-stat-v">{{ stats.project }}</span>
        </div>
        <div class="sop-stat sop-stat--global">
          <span class="sop-stat-k"><i></i>{{ $t('sop.tpl.scopeGlobal') }}</span>
          <span class="sop-stat-v">{{ stats.global }}</span>
        </div>
      </div>
    </section>

    <!-- 工具条：真实可用的动作只有「新建模板」，按设计稿放在右侧主按钮位 -->
    <div class="sop-tools sop-rise">
      <t-button class="sop-new-tpl" theme="primary" :loading="creating" @click="createOpen = true">
        ＋ {{ $t('sop.tpl.create') }}
      </t-button>
    </div>

    <div class="sop-tpls-grid sop-rise">
      <article v-for="tpl in templates" :key="tpl.id" class="sop-tpl-card">
        <div class="sop-tpl-card-top">
          <h3 class="sop-tpl-card-name">{{ tpl.name }}</h3>
          <span
            class="sop-pill"
            :class="tpl.status === 'published' ? 'sop-pill--run' : 'sop-pill--amber'"
          >
            <i></i>{{ statusLabel(tpl.status) }}
          </span>
          <span class="sop-pill sop-pill--scope" :class="scopeClass(tpl)">{{ scopeLabel(tpl) }}</span>
        </div>

        <p class="sop-tpl-card-desc">{{ tpl.description || '—' }}</p>

        <!-- 节点构成：一条堆叠细条 + 类型图例，颜色即节点类型（与设计器同一套类型顺序） -->
        <div v-if="nodeMix(tpl).length" class="sop-mix-block">
          <div class="sop-mix">
            <i
              v-for="seg in nodeMix(tpl)"
              :key="seg.type"
              :class="`sop-mix-${seg.type}`"
              :style="{ flex: seg.count }"
            ></i>
          </div>
          <div class="sop-mixk">
            <span v-for="seg in nodeMix(tpl)" :key="seg.type">
              <i :class="`sop-mix-${seg.type}`"></i>{{ $t(seg.labelKey) }} {{ seg.count }}
            </span>
          </div>
        </div>

        <div class="sop-tpl-meta">
          <span class="sop-mono">v{{ tpl.version }}</span>
          <i></i>
          <span>{{ $t('sop.tpl.nodes', { n: tpl.definition?.nodes?.length || 0 }) }}</span>
          <template v-if="tpl.updated_at">
            <i></i>
            <span>{{ formatTime(tpl.updated_at) }}</span>
          </template>
        </div>

        <div class="sop-tpl-actions">
          <t-button class="sop-act-main" size="small" variant="outline" @click="openDesigner(tpl)">
            {{ tpl.is_builtin ? $t('sop.tpl.view') : $t('sop.tpl.design') }}
          </t-button>
          <t-button
            v-if="!tpl.is_builtin"
            :class="tpl.status === 'published' ? 'sop-act-ghost' : 'sop-act-pri'"
            size="small"
            theme="primary"
            :loading="publishing === tpl.id"
            @click="openPublish(tpl)"
          >
            {{ $t('sop.tpl.publish') }}
          </t-button>
          <t-button
            v-if="tpl.is_builtin"
            class="sop-act-ghost"
            size="small"
            theme="primary"
            variant="outline"
            @click="copyBuiltin(tpl)"
          >
            {{ $t('sop.tpl.copy') }}
          </t-button>
          <t-button class="sop-act-ghost" size="small" variant="text" @click="openRevisions(tpl)">
            {{ $t('sop.tpl.revisions') }}
          </t-button>
          <t-button
            v-if="!tpl.is_builtin"
            class="sop-act-del"
            size="small"
            variant="text"
            theme="danger"
            :loading="checkingId === tpl.id"
            @click="askDelete(tpl)"
          >
            {{ $t('common.delete') }}
          </t-button>
        </div>
      </article>
    </div>

    <div v-if="!loading && !templates.length" class="sop-tpls-empty">
      {{ $t('sop.tpl.empty') }}
    </div>

    <!-- 新建模板：名称/描述/可选 AI 编排提示词 -->
    <SopTemplateCreateDialog
      v-model:visible="createOpen"
      :creating="creating"
      @submit="createNew"
    />

    <!-- 发布范围选择：项目级 / 全局级 -->
    <SopPublishDialog
      v-if="publishTarget"
      v-model:visible="publishOpen"
      :template-name="publishTarget.name"
      :initial-scope="publishTarget.project_id ? 'project' : 'global'"
      :can-project="Boolean(publishTarget.project_id || currentProjectId)"
      :publishing="publishing === publishTarget.id"
      @confirm="confirmPublish"
    />

    <!-- 版本历史：必须挂到 body。抽屉常驻 DOM，若留在 .sop-tpls 内会被页面
         的「区块间距」规则（> * + * 的 margin-top:16px）整体下推 16px，
         撑出页面可滚动高度，一滚动就在底部露出 #eee 背景 -->
    <t-drawer
      :visible="revisionsOpen"
      attach="body"
      size="480px"
      placement="right"
      :header="$t('sop.tpl.revisionsTitle', { name: revisionTemplateName })"
      :footer="false"
      @close="revisionsOpen = false"
    >
      <div v-if="!revisions.length" class="sop-tpls-empty">{{ $t('sop.tpl.noRevisions') }}</div>
      <ul v-else class="sop-rev-list">
        <li v-for="rev in revisions" :key="rev.id" class="sop-rev-item">
          <div class="sop-rev-head">
            <b>v{{ rev.revision }}</b>
            <span class="sop-muted">{{ formatTime(rev.created_at) }}</span>
          </div>
          <div class="sop-rev-meta">
            {{ $t('sop.tpl.nodes', { n: rev.definition?.nodes?.length || 0 }) }}
          </div>
        </li>
      </ul>
    </t-drawer>

    <!-- 删除被占用：列清单说明「等事项到终态才能删」，并置灰删除按钮 -->
    <SopTemplateUsageDialog
      v-if="usageTemplate"
      v-model:visible="usageOpen"
      :template-id="usageTemplate.id"
      :template-name="usageTemplate.name"
    />

    <!-- 发布校验失败：逐条白话列出（后端 ValidateDefinition 的原因原文） -->
    <t-dialog
      :visible="errorsOpen"
      width="560px"
      placement="center"
      :header="$t('sop.tpl.publishBlocked')"
      :confirm-btn="$t('common.close')"
      :cancel-btn="null"
      @confirm="errorsOpen = false"
      @close="errorsOpen = false"
    >
      <p class="sop-hint">{{ $t('sop.tpl.publishBlockedHint') }}</p>
      <ul class="sop-err-list">
        <li v-for="(reason, index) in publishErrors" :key="index">{{ reason }}</li>
      </ul>
    </t-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import { storeToRefs } from 'pinia';
import { MessagePlugin } from 'tdesign-vue-next';
import {
  copyTemplate,
  createTemplate,
  deleteTemplate,
  getTemplateUsage,
  listRevisions,
  listTemplates,
  publishTemplate,
  validateTemplate,
  type SopTemplate,
  type SopTemplateRevision,
} from '@/api/sop';
import { useSopStore } from '@/stores/sop';
import { useConfirmDelete } from '@/components/settings/useConfirmDelete';
import SopTemplateCreateDialog from './components/SopTemplateCreateDialog.vue';
import SopPublishDialog from './components/SopPublishDialog.vue';
import SopTemplateUsageDialog from './components/SopTemplateUsageDialog.vue';

const router = useRouter();
const { t } = useI18n();
const confirmDanger = useConfirmDelete();
const store = useSopStore();
const { currentProjectId } = storeToRefs(store);

const templates = ref<SopTemplate[]>([]);
const loading = ref(false);
const creating = ref(false);
const createOpen = ref(false);
const publishing = ref('');
const publishOpen = ref(false);
/** 正在选择发布范围的模板 */
const publishTarget = ref<SopTemplate | null>(null);
const revisionsOpen = ref(false);
const revisions = ref<SopTemplateRevision[]>([]);
const revisionTemplateName = ref('');
const errorsOpen = ref(false);
const publishErrors = ref<string[]>([]);
const usageOpen = ref(false);
const usageTemplate = ref<SopTemplate | null>(null);
const checkingId = ref('');

// 节点类型顺序与图例文案对齐设计器，卡片摘要按此顺序堆叠细条
const MIX_TYPES = [
  { type: 'agent', labelKey: 'sop.designer.typeAgent' },
  { type: 'script', labelKey: 'sop.designer.typeScript' },
  { type: 'action', labelKey: 'sop.designer.typeAction' },
  { type: 'approval', labelKey: 'sop.designer.typeApproval' },
  { type: 'sop', labelKey: 'sop.designer.typeSop' },
  { type: 'preview', labelKey: 'sop.designer.typePreview' },
] as const;

/** 纯展示：由已加载的模板列表现算开篇马赛克，不参与请求与业务判断。 */
const stats = computed(() => {
  const list = templates.value;
  return {
    total: list.length,
    published: list.filter((tpl) => tpl.status === 'published').length,
    draft: list.filter((tpl) => tpl.status !== 'published').length,
    builtin: list.filter((tpl) => tpl.is_builtin).length,
    project: list.filter((tpl) => !tpl.is_builtin && !!tpl.project_id).length,
    global: list.filter((tpl) => !tpl.is_builtin && !tpl.project_id).length,
    nodes: list.reduce((sum, tpl) => sum + (tpl.definition?.nodes?.length || 0), 0),
  };
});

/** 纯展示：单条模板的节点类型分布，用于卡片上的堆叠细条与图例。 */
function nodeMix(tpl: SopTemplate) {
  const counts: Record<string, number> = {};
  (tpl.definition?.nodes || []).forEach((node) => {
    // 历史数据可能缺 type，按智能体兜底，与设计器同一口径
    const type = MIX_TYPES.some((item) => item.type === node.type) ? String(node.type) : 'agent';
    counts[type] = (counts[type] || 0) + 1;
  });
  return MIX_TYPES.map((item) => ({ ...item, count: counts[item.type] || 0 })).filter(
    (item) => item.count > 0,
  );
}

function scopeLabel(tpl: SopTemplate): string {
  if (tpl.is_builtin) return t('sop.tpl.scopeBuiltin');
  return tpl.project_id ? t('sop.tpl.scopeProject') : t('sop.tpl.scopeGlobal');
}

function scopeClass(tpl: SopTemplate): string {
  if (tpl.is_builtin) return 'sop-tag--gray';
  return tpl.project_id ? 'sop-tag--brand' : 'sop-tag--gray';
}

function statusLabel(status: string): string {
  return status === 'published' ? t('sop.tpl.statusPublished') : t('sop.tpl.statusDraft');
}

function formatTime(value: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

async function load() {
  loading.value = true;
  try {
    templates.value = await listTemplates(currentProjectId.value || undefined);
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.tpl.loadFailed'));
  } finally {
    loading.value = false;
  }
}

function openDesigner(tpl: SopTemplate, aiPrompt?: string) {
  void router.push({
    name: 'sopDesigner',
    params: { id: tpl.id },
    // 只有用户改过提示词才带 query，避免普通新建时设计器多发一次编排
    query: aiPrompt ? { ai: aiPrompt } : undefined,
  });
}

async function createNew(payload: { name: string; description: string; aiPrompt: string }) {
  creating.value = true;
  try {
    const tpl = await createTemplate({
      project_id: currentProjectId.value || undefined,
      name: payload.name || t('sop.tpl.newName'),
      description: payload.description,
      definition: { nodes: [], edges: [], input_schema: [], on_success_item_status: '' },
    });
    createOpen.value = false;
    await load();
    // 提示词有改动时进入设计器并自动发起一次 AI 编排（由设计器读路由 query 触发）
    openDesigner(tpl, payload.aiPrompt);
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.tpl.createFailed'));
  } finally {
    creating.value = false;
  }
}

/** 点击发布：先跑流程校验，通过后才弹出发布范围选择（项目 / 全局）。 */
async function openPublish(tpl: SopTemplate) {
  if (publishing.value) return;
  publishing.value = tpl.id;
  publishErrors.value = [];
  try {
    const errors = await validateTemplate(tpl.id);
    if (errors.length) {
      publishErrors.value = errors;
      errorsOpen.value = true;
      return;
    }
    publishTarget.value = tpl;
    publishOpen.value = true;
  } catch (error: any) {
    const message = String(error?.message || '');
    const details = error?.details;
    const list = Array.isArray(details) ? details.map((d: any) => String(d?.message || d)) : [];
    publishErrors.value = list.length ? list : [message || t('sop.tpl.publishFailed')];
    errorsOpen.value = true;
  } finally {
    publishing.value = '';
  }
}

/**
 * 发布：后端没有独立 validate 端点，Publish 会先跑同一套校验，
 * 失败时按行返回白话原因——这里直接把这些原因原样列出来。
 * 选择全局级时把归属切为空 project_id，让本租户所有项目都能使用该模板。
 */
async function confirmPublish(scope: 'project' | 'global') {
  const tpl = publishTarget.value;
  if (!tpl) return;
  publishing.value = tpl.id;
  publishErrors.value = [];
  try {
    const targetProjectId =
      scope === 'global' ? '' : tpl.project_id || currentProjectId.value || '';
    await publishTemplate(tpl.id, targetProjectId === (tpl.project_id || '') ? undefined : targetProjectId);
    publishOpen.value = false;
    MessagePlugin.success(t('sop.tpl.published', { name: tpl.name }));
    await load();
  } catch (error: any) {
    publishOpen.value = false;
    const message = String(error?.message || '');
    const details = error?.details;
    const list = Array.isArray(details) ? details.map((d: any) => String(d?.message || d)) : [];
    publishErrors.value = list.length ? list : [message || t('sop.tpl.publishFailed')];
    errorsOpen.value = true;
  } finally {
    publishing.value = '';
  }
}

async function copyBuiltin(tpl: SopTemplate) {
  try {
    // 副本与「新建模板」同口径归属当前项目，避免内置模板复制后落成全局级
    const copy = await copyTemplate(
      tpl.id,
      t('sop.tpl.copyName', { name: tpl.name }),
      currentProjectId.value || undefined,
    );
    await load();
    MessagePlugin.success(t('sop.tpl.copied', { name: copy.name }));
    openDesigner(copy);
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.tpl.copyFailed'));
  }
}

async function openRevisions(tpl: SopTemplate) {
  revisionTemplateName.value = tpl.name;
  revisionsOpen.value = true;
  try {
    revisions.value = await listRevisions(tpl.id);
  } catch {
    revisions.value = [];
  }
}

function openUsage(tpl: SopTemplate) {
  usageTemplate.value = tpl;
  usageOpen.value = true;
}

/**
 * 删除前先做占用预检：模板被未闭环的事项引用时后端会拒删，
 * 这里提前把「被谁占着」列给用户看，避免只抛一句错误 toast。
 */
async function askDelete(tpl: SopTemplate) {
  if (checkingId.value) return;
  checkingId.value = tpl.id;
  let blocked = false;
  try {
    const usage = await getTemplateUsage(tpl.id);
    blocked = !usage.deletable && usage.open > 0;
  } catch {
    // 预检失败不阻断：仍走二次确认，删除接口若拒绝（409）再打开同一弹窗
  } finally {
    checkingId.value = '';
  }
  if (blocked) {
    openUsage(tpl);
    return;
  }
  confirmDanger({
    title: t('sop.tpl.deleteTitle'),
    body: t('sop.tpl.deleteBody', { name: tpl.name }),
    confirmText: t('common.delete'),
    onConfirm: () => removeTemplate(tpl),
  });
}

async function removeTemplate(tpl: SopTemplate) {
  try {
    await deleteTemplate(tpl.id);
    MessagePlugin.success(t('sop.tpl.deleted'));
    await load();
  } catch (error: any) {
    // 后端兜底 ErrSopTemplateInUse：预检与删除之间又冒出新事项时也按「被占用」处理
    if (Number(error?.status) === 409) {
      openUsage(tpl);
      return;
    }
    MessagePlugin.error(error?.message || t('sop.tpl.deleteFailed'));
  }
}

watch(() => currentProjectId.value, () => void load());
onMounted(load);
</script>

<style lang="less" scoped src="./sopTemplateList.less"></style>
