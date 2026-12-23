<template>
  <div class="sop-designer">
    <header class="sop-designer-head">
      <div class="sop-designer-title">
        <button type="button" class="sop-back" @click="backToList">← {{ $t('sop.designer.back') }}</button>
        <!-- 模板名支持点击就地重命名；内置模板只读，仍按纯文本展示 -->
        <input
          v-if="editingName"
          ref="nameInputEl"
          v-model="nameDraft"
          class="sop-title-input"
          type="text"
          maxlength="80"
          :placeholder="$t('sop.designer.renamePlaceholder')"
          :disabled="renaming"
          @keydown.enter.prevent="commitName"
          @keydown.esc.prevent="cancelNameEdit"
          @blur="commitName"
        />
        <b
          v-else
          class="sop-title-text"
          :class="{ editable: !readonly }"
          :title="readonly ? '' : $t('sop.designer.renameHint')"
          @click="startNameEdit"
        >{{ template?.name || $t('sop.designer.untitled') }}</b>
        <span v-if="template?.is_builtin" class="sop-tag">{{ $t('sop.designer.builtinReadonly') }}</span>
      </div>
      <div class="sop-designer-actions">
        <div class="sop-seg" role="tablist">
          <button
            type="button"
            role="tab"
            class="sop-seg-item"
            :class="{ on: sidePanel === 'inspector' }"
            :aria-selected="sidePanel === 'inspector'"
            @click="sidePanel = 'inspector'"
          >
            {{ $t('sop.designer.panelCanvas') }}
          </button>
          <StarBorderButton
            class="sop-seg-ai"
            role="tab"
            :active="sidePanel === 'ai'"
            :aria-selected="sidePanel === 'ai'"
            :radius="6"
            :trail-length="0.34"
            :glow="0.55"
            :duration="4.5"
            @click="sidePanel = 'ai'"
          >
            <span class="sop-seg-spark" aria-hidden="true">✦</span>{{ $t('sop.ai.title') }}
          </StarBorderButton>
        </div>
        <t-button size="small" variant="outline" :loading="saving" :disabled="readonly" @click="saveDraft">
          {{ $t('sop.designer.saveDraft') }}
        </t-button>
        <t-button size="small" theme="primary" :loading="publishing" :disabled="readonly" @click="startPublish">
          {{ $t('sop.designer.publish') }}
        </t-button>
      </div>
    </header>

    <div v-if="template?.is_builtin" class="sop-banner">
      {{ $t('sop.designer.builtinBanner') }}
      <t-button size="small" theme="primary" variant="outline" @click="copyBuiltin">
        {{ $t('sop.tpl.copy') }}
      </t-button>
    </div>

    <div class="sop-designer-body">
      <aside v-if="!readonly" class="sop-palette">
        <div class="sop-palette-title">{{ $t('sop.designer.palette') }}</div>
        <button
          v-for="kind in paletteKinds"
          :key="kind.type"
          type="button"
          class="sop-palette-item"
          draggable="true"
          @dragstart="onPaletteDragStart(kind.type)"
          @click="addNode(kind.type)"
        >
          <b>{{ kind.label }}</b>
          <span>{{ kind.hint }}</span>
        </button>
      </aside>

      <div
        class="sop-canvas"
        @dragover.prevent
        @drop="onCanvasDrop"
      >
        <VueFlow
          :nodes="flowNodes"
          :edges="flowEdges"
          :min-zoom="0.2"
          :max-zoom="1.6"
          :zoom-on-scroll="true"
          :pan-on-drag="[1, 2]"
          :nodes-draggable="!readonly"
          :nodes-connectable="!readonly"
          :connect-on-click="false"
          :connection-radius="26"
          :fit-view-on-init="true"
          :delete-key-code="null"
          @node-drag-stop="onNodeDragStop"
          @node-click="onNodeClick"
          @edge-click="onEdgeClick"
          @pane-click="onPaneClick"
          @connect="onConnect"
          @connect-start="onConnectStart"
          @connect-end="onConnectEnd"
        >
          <template #node-sop="{ id, data }">
            <SopNodeCard
              :node="data.node"
              :readonly="readonly"
              :selected="id === selectedNodeId"
              :pending-source="pendingSource"
              :agent-name="data.agentName"
              :reject-target-name="data.rejectTargetName"
              @exit-click="onExitClick"
            />
          </template>
          <!-- 失败打回走底部车道，避免回边横穿卡片被遮挡 -->
          <template #edge-sop-reject="edgeProps">
            <SopRejectEdge v-bind="edgeProps" />
          </template>
          <!-- 条件边：并行分支按车道错开，避免多条边与标签重叠 -->
          <template #edge-sop-condition="edgeProps">
            <SopConditionEdge v-bind="edgeProps" />
          </template>
        </VueFlow>

        <SopCanvasToolbar
          :readonly="readonly"
          :can-undo="history.canUndo"
          :can-redo="history.canRedo"
          :zoom="zoom"
          :minimap="minimap"
          @undo="undo"
          @redo="redo"
          @zoom-in="zoomBy(1.2)"
          @zoom-out="zoomBy(1 / 1.2)"
          @fit="fitView"
          @auto-layout="doAutoLayout"
          @toggle-minimap="minimap = !minimap"
        />

        <svg
          v-if="minimap && minimapViewBox"
          class="sop-minimap"
          :viewBox="minimapViewBox"
          @pointerdown="onMinimapPointerDown"
        >
          <line
            v-for="(edge, index) in miniEdges"
            :key="index"
            :x1="edge.x1"
            :y1="edge.y1"
            :x2="edge.x2"
            :y2="edge.y2"
            class="sop-mini-edge"
            :class="{ reject: edge.reject }"
            vector-effect="non-scaling-stroke"
          />
          <rect
            v-for="rect in miniNodes"
            :key="rect.id"
            :x="rect.x"
            :y="rect.y"
            :width="rect.w"
            :height="rect.h"
            rx="6"
            class="sop-mini-node"
            vector-effect="non-scaling-stroke"
          />
          <!-- 当前视口框：随画布平移/缩放实时变化，也可点/拖小地图反向定位 -->
          <rect
            :x="visibleRect.x"
            :y="visibleRect.y"
            :width="visibleRect.width"
            :height="visibleRect.height"
            class="sop-mini-viewport"
            vector-effect="non-scaling-stroke"
          />
        </svg>
      </div>

      <SopInspector
        v-if="sidePanel === 'inspector' && selectedNode"
        :key="selectedNode.id"
        :node="selectedNode"
        :def="definition"
        :readonly="readonly"
        :inventory="inspectorInventory"
        @change="onInspectorChange"
        @ai-configure="onAiConfigure"
      />

      <!-- 连线条件：普通边 / route 分支边 / default 默认边 -->
      <aside v-else-if="sidePanel === 'inspector' && selectedEdge" class="sop-edge-panel">
        <header class="sop-edge-panel-head">
          <b>连线条件</b>
          <span class="sop-edge-panel-path">{{ selectedEdge.source }} → {{ selectedEdge.target }}</span>
        </header>
        <label class="sop-field">
          <span>条件类型</span>
          <t-select :model-value="edgeConditionKind" :options="edgeConditionOptions" :disabled="readonly"
            @update:model-value="setEdgeConditionKind" />
        </label>
        <label v-if="edgeConditionKind === 'route'" class="sop-field">
          <span>分支标签（route）</span>
          <t-input :model-value="edgeRouteLabel" :disabled="readonly" placeholder="如 over_threshold"
            @update:model-value="setEdgeRouteLabel" />
        </label>
        <p v-if="edgeConditionKind === 'route' && !edgeRouteLabel" class="sop-edge-panel-error">
          还没填分支标签：这条连线不会被任何 route 匹配到，发布校验也会拦截。
        </p>
        <p class="sop-edge-panel-hint">
          route：上游节点返回的标签等于此值时走这条线；default：上游没有任何 route 条件匹配时走这条线；success：无条件顺序边。
        </p>
        <div class="sop-edge-panel-actions">
          <t-button size="small" theme="danger" variant="outline" :disabled="readonly" @click="deleteEdge(selectedEdgeId)">
            删除连线
          </t-button>
        </div>
      </aside>

      <!-- 会话与草稿存在 sopAi store（按模板 id），面板卸载不丢记录 -->
      <SopAiPanel
        v-else-if="sidePanel === 'ai'"
        :template-id="String(route.params.id || '')"
        :def="definition"
        :readonly="readonly"
        :node-id="aiNodeId || undefined"
        :node-name="aiNodeName"
        :auto-instruction="autoInstruction"
        @apply-definition="onAiApply"
        @exit-node-mode="aiNodeId = ''"
        @auto-consumed="onAutoConsumed"
      />
    </div>

    <!-- 发布范围选择：项目级 / 全局级 -->
    <SopPublishDialog
      v-if="template"
      v-model:visible="publishOpen"
      :template-name="template.name"
      :initial-scope="template.project_id ? 'project' : 'global'"
      :can-project="Boolean(template.project_id || sopStore.currentProjectId)"
      :publishing="publishing"
      @confirm="publish"
    />

    <!-- 返回模板库前校验未保存改动：可保存草稿后返回、直接返回或取消 -->
    <t-dialog
      v-if="leaveConfirmOpen"
      :visible="true"
      width="460px"
      placement="center"
      :header="$t('sop.designer.leaveTitle')"
      :confirm-btn="null"
      :cancel-btn="null"
      :close-on-overlay-click="!saving"
      @close="cancelLeave"
    >
      <div class="sop-leave">
        <p class="sop-leave-body">{{ $t('sop.designer.leaveBody') }}</p>
        <div class="sop-leave-foot">
          <t-button class="sop-leave-btn is-cancel" variant="outline" :disabled="saving" @click="cancelLeave">
            {{ $t('common.cancel') }}
          </t-button>
          <t-button
            class="sop-leave-btn is-discard"
            variant="outline"
            theme="danger"
            :disabled="saving"
            @click="leaveToList"
          >
            {{ $t('sop.designer.leaveDiscard') }}
          </t-button>
          <t-button class="sop-leave-btn is-save" theme="primary" :loading="saving" @click="saveAndLeave">
            {{ $t('sop.designer.leaveSave') }}
          </t-button>
        </div>
      </div>
    </t-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRoute, useRouter } from 'vue-router';
import { MessagePlugin } from 'tdesign-vue-next';
import {
  VueFlow,
  useVueFlow,
  type Connection,
  type Edge,
  type Node,
  type OnConnectStartParams,
} from '@vue-flow/core';
import {
  cliStatus,
  copyTemplate,
  getTemplate,
  listCredentials,
  publishTemplate,
  updateTemplate,
  validateTemplate,
  type CLICredentialMasked,
  type CLIStatus,
  type SopDefinition,
  type SopNode,
  type SopTemplate,
} from '@/api/sop';
import { installedSkillOptions, applyNodeOps, edgeIdOf, normalizeEdgeIds } from '@/api/sop/helpers';
import { listAgents, type CustomAgent } from '@/api/agent';
import { useEditorResourcesStore } from '@/stores/editorResources';
import { useSopStore } from '@/stores/sop';
import '@vue-flow/core/dist/style.css';
import '@vue-flow/core/dist/theme-default.css';
import SopNodeCard from './components/SopNodeCard.vue';
import SopPublishDialog from './components/SopPublishDialog.vue';
import SopRejectEdge from './components/SopRejectEdge.vue';
import SopConditionEdge from './components/SopConditionEdge.vue';
import SopCanvasToolbar from './components/SopCanvasToolbar.vue';
import StarBorderButton from './components/StarBorderButton.vue';
import SopInspector from './components/SopInspector.vue';
import SopAiPanel from './components/SopAiPanel.vue';
import { inspectorDefaults } from './inspector/defaults';
import { isInspectorNodeType } from './inspector/nodeTypes';
import { SnapshotHistory } from './canvas/history';
import { autoLayout, isCollapsedLayout, isTightLayout, stripCycleEdges } from './canvas/layout';
import {
  minimapTransform,
  unionRect,
  viewportToRect,
  type MiniBox,
  type Rect,
} from './canvas/anchors';

const route = useRoute();
const router = useRouter();
const { t } = useI18n();
const editorResources = useEditorResourcesStore();
const sopStore = useSopStore();

/** 节点技能下拉的候选：只列真实安装到沙箱且已就绪的技能。 */
const skillInventory = computed(() => installedSkillOptions(editorResources.skillCatalog));

/** 用户创建的智能体：作为节点「平台智能体」的角色候选（内置智能体不参与选择）。 */
const agents = ref<CustomAgent[]>([]);
const agentOptions = computed(() => agents.value.map((agent) => ({ value: agent.id, label: agent.name })));
const agentNames = computed(() => new Map(agents.value.map((agent) => [agent.id, agent.name])));

async function loadAgents() {
  try {
    const res = await listAgents();
    agents.value = (res?.data || []).filter((agent) => !agent.is_builtin);
  } catch {
    // 拉取失败时下拉为空，不影响画布编辑
    agents.value = [];
  }
}

/** 本地 CLI 执行器候选：只有「已安装 + 已配置凭据」才真正跑得起来。 */
const cliStatuses = ref<CLIStatus[]>([]);
const cliCredentials = ref<CLICredentialMasked[]>([]);
/** 安装状态探测成功后才生效，避免接口失败时把下拉误清空。 */
const cliLoaded = ref(false);
/** 凭据读不到（如只读成员）时退化为仅按安装状态过滤，而不是全部隐藏。 */
const cliCredentialKnown = ref(false);

async function loadCliInventory() {
  try {
    cliStatuses.value = await cliStatus();
  } catch {
    return; // 探测失败：保持未加载，检查器退回全量清单
  }
  try {
    cliCredentials.value = await listCredentials();
    cliCredentialKnown.value = true;
  } catch {
    cliCredentialKnown.value = false;
  }
  cliLoaded.value = true;
}

const cliOptions = computed(() => {
  const configured = new Set(cliCredentials.value.map((cred) => cred.cli_kind));
  return cliStatuses.value
    .filter((item) => item.installed && (!cliCredentialKnown.value || configured.has(item.kind)))
    .map((item) => ({ value: item.kind, label: item.kind }));
});

/** 检查器清单：CLI 数据回来前传 undefined，避免闪现「暂无可选」。 */
const inspectorInventory = computed(() => ({
  skills: skillInventory.value,
  roles: agentOptions.value,
  clis: cliLoaded.value ? cliOptions.value : undefined,
}));

const template = ref<SopTemplate | null>(null);
const definition = shallowRef<SopDefinition>({ nodes: [], edges: [], input_schema: [], on_success_item_status: '' });
const history = new SnapshotHistory<SopDefinition>(50);
const saving = ref(false);
const publishing = ref(false);
const publishOpen = ref(false);
const leaveConfirmOpen = ref(false);
/** 最近一次加载或保存时的定义快照，用于判断画布是否有未保存改动 */
let savedSnapshot = '';
const zoom = ref(1);
const minimap = ref(false);
const pendingSource = ref<{ nodeId: string; kind: 'success' | 'reject' } | null>(null);
const dragType = ref('');
const selectedNodeId = ref('');
/** 当前选中的连线 id（成功边与打回边共用；与节点选中互斥，按 Delete/Backspace 删除）。 */
const selectedEdgeId = ref('');
const sidePanel = ref<'inspector' | 'ai'>('inspector');
/**
 * 新建模板时带入的 AI 编排提示词（列表页通过路由 query 传入）。
 * 命中后自动切到 AI 面板并发起编排；消费一次即清空。
 */
const autoInstruction = ref('');

const { fitView, setViewport, zoomTo, onViewportChange, viewport, dimensions, nodeLookup, screenToFlowCoordinate } =
  useVueFlow();

onViewportChange((viewport) => {
  zoom.value = viewport.zoom;
});

const readonly = computed(() => !!template.value?.is_builtin);

/** 键排序后的稳定序列化：避免字段顺序变化导致误判为有改动 */
function stableSnapshot(value: unknown): string {
  if (Array.isArray(value)) return `[${value.map(stableSnapshot).join(',')}]`;
  if (value && typeof value === 'object') {
    const record = value as Record<string, unknown>;
    const entries = Object.keys(record)
      .sort()
      .map((key) => `${JSON.stringify(key)}:${stableSnapshot(record[key])}`);
    return `{${entries.join(',')}}`;
  }
  return JSON.stringify(value ?? null);
}

const hasUnsavedChanges = computed(
  () => !readonly.value && !!template.value && stableSnapshot(definition.value) !== savedSnapshot,
);

// 标题就地重命名：草稿态可编辑，内置模板只读
const editingName = ref(false);
const renaming = ref(false);
const nameDraft = ref('');
const nameBeforeEdit = ref('');
const nameInputEl = ref<HTMLInputElement | null>(null);

function startNameEdit() {
  if (!template.value || readonly.value || renaming.value) return;
  nameBeforeEdit.value = template.value?.name || '';
  nameDraft.value = nameBeforeEdit.value;
  editingName.value = true;
  // 等输入框挂载后再聚焦并全选，方便直接覆盖旧名
  void nextTick(() => {
    nameInputEl.value?.focus();
    nameInputEl.value?.select();
  });
}

function cancelNameEdit() {
  if (renaming.value) return;
  editingName.value = false;
}

/** 失焦或回车提交；空名与未变更都视为取消，不打扰后端。 */
async function commitName() {
  if (!editingName.value || renaming.value || !template.value) return;
  const next = nameDraft.value.trim();
  if (!next || next === nameBeforeEdit.value) {
    editingName.value = false;
    return;
  }
  renaming.value = true;
  try {
    // 只提交 name，后端按字段覆盖，不会碰到未保存的画布定义
    const tpl = await updateTemplate(template.value.id, { name: next });
    template.value = tpl;
    editingName.value = false;
    MessagePlugin.success(t('sop.designer.renamed'));
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.designer.renameFailed'));
  } finally {
    renaming.value = false;
  }
}

const selectedNode = computed(
  () => (definition.value.nodes || []).find((node) => node.id === selectedNodeId.value) || null,
);

/** 当前选中的普通连线（打回线不在 edges 表中，返回 null）。 */
const selectedEdge = computed(() => {
  const id = selectedEdgeId.value;
  if (!id || id.startsWith('reject:')) return null;
  return (definition.value.edges || []).find((e) => edgeIdOf(e) === id) || null;
});
const edgeConditionOptions = [
  { value: 'success', label: '始终（上游成功后执行）' },
  { value: 'route', label: '按分支标签（route:<标签>）' },
  { value: 'default', label: '默认分支（无 route 匹配时）' },
];
const edgeConditionKind = computed<'success' | 'route' | 'default'>(() => {
  const when = (selectedEdge.value?.when || '').trim();
  if (when === 'default') return 'default';
  if (when.startsWith('route:')) return 'route';
  return 'success';
});
const edgeRouteLabel = computed(() => {
  const when = (selectedEdge.value?.when || '').trim();
  return when.startsWith('route:') ? when.slice('route:'.length) : '';
});
function commitEdgeWhen(when: string) {
  const edge = selectedEdge.value;
  if (!edge || readonly.value) return;
  const id = edgeIdOf(edge);
  commit({
    ...definition.value,
    edges: (definition.value.edges || []).map((e) =>
      edgeIdOf(e) === id ? { ...e, when } : e,
    ),
  });
}
function setEdgeConditionKind(kind: string) {
  if (kind === 'route') {
    // 不写占位标签：空标签留空由面板提示 + 发布校验拦截，避免写出永远不会命中的 route:label
    commitEdgeWhen(`route:${edgeRouteLabel.value}`);
    return;
  }
  commitEdgeWhen(kind || 'success');
}
function setEdgeRouteLabel(value: unknown) {
  const label = String(value || '').trim();
  commitEdgeWhen(`route:${label}`);
}

const paletteKinds = computed(() => [
  { type: 'agent', label: t('sop.designer.typeAgent'), hint: t('sop.designer.paletteAgent') },
  { type: 'script', label: t('sop.designer.typeScript'), hint: t('sop.designer.paletteScript') },
  { type: 'action', label: t('sop.designer.typeAction'), hint: t('sop.designer.paletteAction') },
  { type: 'approval', label: t('sop.designer.typeApproval'), hint: t('sop.designer.paletteApproval') },
  { type: 'sop', label: t('sop.designer.typeSop'), hint: t('sop.designer.paletteSop') },
  { type: 'preview', label: t('sop.designer.typePreview'), hint: t('sop.designer.palettePreview') },
]);

/** 画布节点：位置来自 definition，业务字段挂在 data.node 上（拖拽位置由事件回写）。 */
const flowNodes = computed<Node[]>(() =>
  (definition.value.nodes || []).map((node) => ({
    id: node.id,
    type: 'sop',
    position: node.position || { x: 0, y: 0 },
    data: {
      node,
      // 卡片展示「用的是哪个智能体」；取不到名字时回退 agent_id
      agentName: node.executor?.agent_id
        ? agentNames.value.get(node.executor.agent_id) || node.executor.agent_id
        : '',
      rejectTargetName: node.reject_to
        ? (definition.value.nodes || []).find((n) => n.id === node.reject_to)?.name || node.reject_to
        : '',
    },
  })),
);

/** 正交连线需要 pathOptions、选中态需要 selected/selectable，基础 Edge 类型未完整声明，这里补扩展类型。 */
type FlowEdge = Edge & {
  pathOptions?: { borderRadius?: number; offset?: number };
  selected?: boolean;
  selectable?: boolean;
};

const flowEdges = computed<Edge[]>(() => {
  const edges: FlowEdge[] = [];
  const list = definition.value.edges || [];
  // 同一对节点的并行边（如 route:feasible 与 default 指向同一目标）按车道上下错开
  const pairGroups = new Map<string, string[]>();
  for (const edge of list) {
    const key = `${edge.source}->${edge.target}`;
    if (!pairGroups.has(key)) pairGroups.set(key, []);
    pairGroups.get(key)!.push(edgeIdOf(edge));
  }
  for (const edge of list) {
    const id = edgeIdOf(edge);
    const group = pairGroups.get(`${edge.source}->${edge.target}`) || [id];
    const laneOffset = group.length > 1
      ? (group.indexOf(id) - (group.length - 1) / 2) * 28
      : 0;
    edges.push({
      id,
      source: edge.source,
      target: edge.target,
      sourceHandle: 'success',
      targetHandle: 'in',
      // 正交折线比贝塞尔更贴合「右出左入」，也更容易读出不交叉的走向
      type: 'sop-condition',
      data: { laneOffset },
      // 选中时用流动虚线标出方向：从源节点流向目标节点
      animated: id === selectedEdgeId.value,
      selectable: !readonly.value,
      selected: id === selectedEdgeId.value,
      label: edgeLabel(edge.when),
    });
  }
  // 打回关系不是 edges 表里的行（后端写 node.reject_to），单独画红色虚线
  const rejects: FlowEdge[] = [];
  for (const node of definition.value.nodes || []) {
    if (!node.reject_to) continue;
    if (!(definition.value.nodes || []).some((n) => n.id === node.reject_to)) continue;
    const id = `reject:${node.id}->${node.reject_to}`;
    rejects.push({
      id,
      source: node.id,
      target: node.reject_to,
      sourceHandle: 'reject',
      targetHandle: 'in',
      // 自定义回边：统一从卡片下方车道绕回，多条线按序号错开避免重叠
      type: 'sop-reject',
      style: { stroke: 'var(--td-error-color)', strokeDasharray: '4 4' },
      animated: id === selectedEdgeId.value,
      selectable: !readonly.value,
      selected: id === selectedEdgeId.value,
    });
  }
  rejects.forEach((edge, laneIndex) => {
    edge.data = { laneIndex };
  });
  edges.push(...rejects);
  return edges;
});

/** 小地图面板尺寸（与 less 中 .sop-minimap 保持一致），用于锁定缩略图宽高比。 */
const MINIMAP_W = 180;
const MINIMAP_H = 120;

/** 画布当前可见区域（画布坐标），视口框据此绘制。 */
const visibleRect = computed(() =>
  viewportToRect(viewport.value, dimensions.value.width, dimensions.value.height),
);

/** 迷你节点尺寸优先取 Vue Flow 实测值，首帧未测量时用卡片默认尺寸兜底。 */
function miniSize(id: string): { w: number; h: number } {
  const measured = nodeLookup.value.get(id)?.dimensions;
  return { w: measured?.width || 220, h: measured?.height || 150 };
}

const miniNodes = computed(() =>
  (definition.value.nodes || []).map((node) => {
    const { w, h } = miniSize(node.id);
    return { id: node.id, x: node.position?.x || 0, y: node.position?.y || 0, w, h };
  }),
);

const miniEdges = computed(() => {
  const nodes = definition.value.nodes || [];
  /** 连线端点：右缘出、左缘入；yRatio 用于区分成功线与打回线的高度。 */
  const point = (id: string, side: 'left' | 'right', yRatio = 0.5) => {
    const node = nodes.find((n) => n.id === id);
    const { w, h } = miniSize(id);
    const x = node?.position?.x || 0;
    return { x: side === 'right' ? x + w : x, y: (node?.position?.y || 0) + h * yRatio };
  };
  const success = (definition.value.edges || []).map((edge) => {
    const from = point(edge.source, 'right');
    const to = point(edge.target, 'left');
    return { x1: from.x, y1: from.y, x2: to.x, y2: to.y, reject: false };
  });
  const reject = nodes
    .filter((node) => node.reject_to && nodes.some((n) => n.id === node.reject_to))
    .map((node) => {
      const from = point(node.id, 'right', 0.8);
      const to = point(node.reject_to, 'left', 0.8);
      return { x1: from.x, y1: from.y, x2: to.x, y2: to.y, reject: true };
    });
  return [...success, ...reject];
});

/** 拖动小地图时冻结坐标框，避免"拖动→视口变→框变"的反馈抖动。 */
const frozenMinimapBox = ref<MiniBox | null>(null);

/** 小地图范围 = 节点 bbox ∪ 当前视口，平移到空白区时缩略图也会跟着移动。 */
const minimapBox = computed<MiniBox | null>(() => {
  if (frozenMinimapBox.value) return frozenMinimapBox.value;
  const [first, ...rest] = miniNodes.value;
  if (!first) return null;
  const nodeRect = rest.reduce<Rect>(
    (acc, rect) => unionRect(acc, { x: rect.x, y: rect.y, width: rect.w, height: rect.h }),
    { x: first.x, y: first.y, width: first.w, height: first.h },
  );
  return minimapTransform(unionRect(nodeRect, visibleRect.value), MINIMAP_W / MINIMAP_H);
});

const minimapViewBox = computed(() => {
  const box = minimapBox.value;
  return box ? `${box.minX} ${box.minY} ${box.width} ${box.height}` : '';
});

/** 点/拖小地图：把对应的画布坐标移到画布中心，让小地图真正能导航。 */
function onMinimapPointerDown(event: PointerEvent) {
  const box = minimapBox.value;
  const el = event.currentTarget as SVGSVGElement | null;
  if (!box || !el) return;
  el.setPointerCapture(event.pointerId);
  frozenMinimapBox.value = box;

  const centerAt = (e: PointerEvent) => {
    const rect = el.getBoundingClientRect();
    // 面板与 viewBox 同宽高比，等比换算即可
    const scale = box.width / rect.width;
    const flowX = box.minX + (e.clientX - rect.left) * scale;
    const flowY = box.minY + (e.clientY - rect.top) * scale;
    const currentZoom = viewport.value.zoom;
    const { width, height } = dimensions.value;
    void setViewport({
      x: width / 2 - flowX * currentZoom,
      y: height / 2 - flowY * currentZoom,
      zoom: currentZoom,
    });
  };

  centerAt(event);
  const onMove = (e: PointerEvent) => centerAt(e);
  const onUp = () => {
    frozenMinimapBox.value = null;
    el.removeEventListener('pointermove', onMove);
    el.removeEventListener('pointerup', onUp);
    el.removeEventListener('pointercancel', onUp);
  };
  el.addEventListener('pointermove', onMove);
  el.addEventListener('pointerup', onUp);
  el.addEventListener('pointercancel', onUp);
}

/** 画布连线标签：默认边显示「默认」，空标签的 route 边明确提示未配置。 */
function edgeLabel(when?: string): string | undefined {
  const w = String(when || '').trim();
  if (!w || w === 'success') return undefined;
  if (w === 'default') return '默认';
  if (w === 'route:') return 'route（未填标签）';
  return w;
}

function commit(next: SopDefinition) {
  // 每次提交都归一化连线 id：同一对节点间可并存多条条件边，id 必须唯一，
  // 否则画布会把多条边合并、选中/编辑/删除会串线
  const normalized = normalizeEdgeIds(next);
  definition.value = normalized;
  history.push(normalized);
}

function nodeName(id: string): string {
  return (definition.value.nodes || []).find((n) => n.id === id)?.name || id;
}

function makeNode(type: string, position: { x: number; y: number }): SopNode {
  // 字段默认值统一来自 nodeTypes 的类型定义，避免画布与检查器两套口径
  return {
    ...inspectorDefaults(isInspectorNodeType(type) ? type : 'agent'),
    id: `n${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`,
    // 默认名在 designer.defaultName.* 下；缺键时回退到类型标签，避免露出原始 key
    name: t(`sop.designer.defaultName.${type}`, t(`sop.designer.type${type[0].toUpperCase()}${type.slice(1)}`)),
    type,
    position,
  };
}

function addNode(type: string, position?: { x: number; y: number }) {
  if (readonly.value) return;
  const node = makeNode(type, position || { x: 80 + Math.random() * 60, y: 80 + Math.random() * 60 });
  commit({
    ...definition.value,
    nodes: [...definition.value.nodes, node],
  });
  // 新增（拖入或点击）后默认选中该节点，右侧直接展示它的配置
  selectedNodeId.value = node.id;
  selectedEdgeId.value = '';
  sidePanel.value = 'inspector';
}

function onPaletteDragStart(type: string) {
  dragType.value = type;
}

function onCanvasDrop(event: DragEvent) {
  if (readonly.value || !dragType.value) return;
  // 用 Vue Flow 自带的坐标换算，自动扣除画布平移(tx/ty)与缩放，避免平移后落点偏移
  const position = screenToFlowCoordinate({ x: event.clientX, y: event.clientY });
  addNode(dragType.value, position);
  dragType.value = '';
}

/** 点出口 → 再点目标节点左缘：成功建边，失败写 reject_to。 */
function onExitClick(nodeId: string, kind: 'success' | 'reject') {
  if (readonly.value) return;
  if (pendingSource.value?.nodeId === nodeId && pendingSource.value.kind === kind) {
    pendingSource.value = null;
    return;
  }
  pendingSource.value = { nodeId, kind };
  MessagePlugin.info(
    kind === 'success' ? t('sop.designer.pickSuccessTarget') : t('sop.designer.pickRejectTarget'),
  );
}

/** 成功边：落在 edges 表里；仅无条件边重复时忽略（条件边可并行指向同一目标）。 */
function linkSuccess(source: string, target: string) {
  if (source === target) return;
  const exists = (definition.value.edges || []).some(
    (edge) => edge.source === source && edge.target === target
      && (!edge.when || edge.when === 'success'),
  );
  if (exists) return;
  const baseId = `${source}->${target}`;
  const used = new Set((definition.value.edges || []).map(edgeIdOf));
  let id = baseId;
  for (let n = 2; used.has(id); n += 1) id = `${baseId}#${n}`;
  commit({
    ...definition.value,
    edges: [...definition.value.edges, { id, source, target, when: 'success' }],
  });
}

/** 打回边：后端用 node.reject_to 表达，不占 edges 表。 */
function linkReject(source: string, target: string) {
  if (source === target) return;
  if (!(definition.value.nodes || []).some((node) => node.id === target)) return;
  commit({
    ...definition.value,
    nodes: definition.value.nodes.map((node) =>
      node.id === source ? { ...node, reject_to: target } : node,
    ),
  });
}

function connectToTarget(targetId: string) {
  const pending = pendingSource.value;
  if (!pending || pending.nodeId === targetId) return;
  pendingSource.value = null;
  if (pending.kind === 'success') {
    linkSuccess(pending.nodeId, targetId);
    return;
  }
  linkReject(pending.nodeId, targetId);
}

/** 正在拖拽的连线草稿，用于松开在节点卡片上（未吸附到端口）时的兜底连线。 */
const connectDraft = ref<{ source: string; kind: 'success' | 'reject' } | null>(null);

/** 拖拽连线：源端口是 reject 就打回，其余（success）按成功边处理。 */
function onConnect(conn: Connection) {
  if (readonly.value) return;
  pendingSource.value = null;
  connectDraft.value = null;
  if (!conn.source || !conn.target) return;
  if (conn.sourceHandle === 'reject') {
    linkReject(conn.source, conn.target);
    return;
  }
  linkSuccess(conn.source, conn.target);
}

function onConnectStart(params: OnConnectStartParams) {
  connectDraft.value =
    params.handleType === 'source' && params.nodeId
      ? { source: params.nodeId, kind: params.handleId === 'reject' ? 'reject' : 'success' }
      : null;
}

/** 拖到目标节点任意位置松开也能连：命中节点卡即按出口类型建边。 */
function onConnectEnd(event?: MouseEvent) {
  const draft = connectDraft.value;
  connectDraft.value = null;
  if (!draft || readonly.value) return;
  const target = event?.target as HTMLElement | null;
  const nodeEl = target?.closest?.('.vue-flow__node') as HTMLElement | null;
  const targetId = nodeEl?.getAttribute('data-id') || '';
  if (!targetId || targetId === draft.source) return;
  if (draft.kind === 'reject') {
    linkReject(draft.source, targetId);
    return;
  }
  linkSuccess(draft.source, targetId);
}

/** 有待连接的出口时，点目标节点即完成连线；否则选中节点交给检查器。 */
function onNodeClick(event: { node: Node }) {
  selectedEdgeId.value = '';
  if (pendingSource.value) {
    connectToTarget(event.node.id);
    return;
  }
  selectedNodeId.value = event.node.id;
}

/** 点击连线：选中该连线并取消节点选中（两类选中互斥），供 Delete/Backspace 删除。 */
function onEdgeClick(event: { edge: Edge }) {
  if (readonly.value) return;
  selectedEdgeId.value = event.edge.id;
  selectedNodeId.value = '';
  pendingSource.value = null;
}

/** 点击画布空白：取消连线选中。 */
function onPaneClick() {
  selectedEdgeId.value = '';
}

/**
 * 删除节点：复用 applyNodeOps 的 remove_node，一次性清掉引用它的边、
 * 后续节点的 task_refs 与 reject_to，避免画布上留下悬空指向。
 * 选中态由本组件维护（selectedNodeId），所以不能依赖 Vue Flow 自带删除。
 */
function deleteNode(nodeId: string) {
  if (readonly.value || !nodeId) return;
  if (!(definition.value.nodes || []).some((node) => node.id === nodeId)) return;
  commit(applyNodeOps(definition.value, [{ op: 'remove_node', node_id: nodeId }]));
  selectedNodeId.value = '';
  selectedEdgeId.value = '';
  pendingSource.value = null;
}

/**
 * 删除连线：成功边从 edges 表移除；打回边复用 node.reject_to，清空源节点的指向。
 * 连线的 id 与画布展示口径一致，避免依赖 Vue Flow 内部状态。
 */
function deleteEdge(edgeId: string) {
  if (readonly.value || !edgeId) return;
  const rejectSource = (definition.value.nodes || []).find(
    (node) => node.reject_to && `reject:${node.id}->${node.reject_to}` === edgeId,
  );
  if (rejectSource) {
    commit({
      ...definition.value,
      nodes: definition.value.nodes.map((node) =>
        node.id === rejectSource.id ? { ...node, reject_to: '' } : node,
      ),
    });
  } else {
    const before = definition.value.edges || [];
    const edges = before.filter((edge) => edgeIdOf(edge) !== edgeId);
    if (edges.length === before.length) return;
    commit({ ...definition.value, edges });
  }
  selectedEdgeId.value = '';
}

/**
 * Backspace / Delete 删除当前选中的连线或节点（两者单选互斥）。
 * 输入框、文本域、下拉等可编辑元素里按键时不拦截，避免影响正常输入。
 */
function onKeydownDelete(event: KeyboardEvent) {
  if (event.key !== 'Backspace' && event.key !== 'Delete') return;
  if (readonly.value) return;
  const edgeId = selectedEdgeId.value;
  const nodeId = selectedNodeId.value;
  if (!edgeId && !nodeId) return;
  const el = event.target as HTMLElement | null;
  const tag = (el?.tagName || '').toLowerCase();
  if (tag === 'input' || tag === 'textarea' || el?.isContentEditable) return;
  if (el?.closest?.('.t-input, .t-textarea, .t-select, [contenteditable="true"]')) return;
  event.preventDefault();
  if (edgeId) {
    deleteEdge(edgeId);
    return;
  }
  deleteNode(nodeId);
}

/** AI 面板消费完自动提示词：清状态并抹掉 URL 上的 ai 参数，避免刷新时重复编排。 */
function onAutoConsumed() {
  autoInstruction.value = '';
  if (route.query.ai) {
    const query = { ...route.query };
    delete query.ai;
    void router.replace({ query });
  }
}

/** 检查器改字段：合并进定义并 push 历史（与拖拽/连线同一套撤销栈）。 */
function onInspectorChange(fields: Partial<SopNode>) {
  if (!selectedNode.value) return;
  const nodes = definition.value.nodes.map((node) =>
    node.id === selectedNode.value!.id ? { ...node, ...fields } : node,
  );
  commit({ ...definition.value, nodes });
}

const aiNodeId = ref('');

const aiNodeName = computed(
  () => (definition.value.nodes || []).find((node) => node.id === aiNodeId.value)?.name || '',
);

/** ✦ AI 配这一步：切到 AI 面板并进入 node 模式（与检查器互斥）。 */
function onAiConfigure(nodeId: string) {
  aiNodeId.value = nodeId;
  sidePanel.value = 'ai';
}

/** AI 产出草稿：只改未保存定义并入历史栈，不自动保存/发布。 */
function onAiApply(next: SopDefinition) {
  const before = new Set((definition.value.nodes || []).map((node) => node.id));
  const changedShape = (next.nodes || []).some((node) => !before.has(node.id))
    || before.size !== (next.nodes || []).length;
  commit(next);
  selectedEdgeId.value = '';
  // 草稿可能删掉了当前选中的节点，右侧检查器随之收起
  if (!(next.nodes || []).some((node) => node.id === selectedNodeId.value)) selectedNodeId.value = '';
  // 节点增删后整图可能被重排（如 AI 草稿补排版），把视角拉回全图；单字段改动不打扰当前视角
  if (changedShape) void nextTick(() => fitView({ padding: 0.2 }));
}

function onNodeDragStop(event: { node: Node }) {
  if (readonly.value) return;
  const next = definition.value.nodes.map((node) =>
    node.id === event.node.id ? { ...node, position: { ...event.node.position } } : node,
  );
  commit({ ...definition.value, nodes: next });
}

function undo() {
  const snap = history.undo();
  if (snap) {
    definition.value = snap;
    selectedEdgeId.value = '';
    if (!snap.nodes.some((node) => node.id === selectedNodeId.value)) selectedNodeId.value = '';
  }
}

function redo() {
  const snap = history.redo();
  if (snap) {
    definition.value = snap;
    selectedEdgeId.value = '';
  }
}

/** 缩放围绕画布中心进行：旧实现 setViewport({x:0,y:0}) 会把视角直接跳回原点。 */
function zoomBy(factor: number) {
  const next = Math.min(1.6, Math.max(0.2, zoom.value * factor));
  // zoomTo 内部用 d3 scaleTo（以容器中心为锚点），zoom 数值由 onViewportChange 回写
  void zoomTo(next);
}

function doAutoLayout() {
  try {
    commit(autoLayout(definition.value));
    void fitView();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.designer.layoutFailed'));
  }
}

async function load() {
  const id = String(route.params.id || '');
  if (!id) return;
  try {
    const tpl = await getTemplate(id);
    template.value = tpl;
    // 归一化连线 id：历史草稿里同一对节点间的多条条件边可能撞 id，加载时先修好
    const loaded = normalizeEdgeIds(JSON.parse(JSON.stringify(tpl.definition)) as SopDefinition);
    // 内置模板与过紧/叠在一起的布局在打开时自动重排（仅视图层，不改服务端定义）：
    // 避免用户看到卡片贴靠或重叠的不可读画布
    const needsLayout = tpl.is_builtin || isCollapsedLayout(loaded) || isTightLayout(loaded);
    definition.value = needsLayout ? autoLayout(stripCycleEdges(loaded).definition) : loaded;
    savedSnapshot = stableSnapshot(definition.value);
    history.reset();
    history.push(definition.value);
    selectedEdgeId.value = '';
    // 新建模板时填了 AI 提示词：加载完定义后切到 AI 面板自动编排一次
    const ai = String(route.query.ai || '').trim();
    if (ai && !readonly.value) {
      autoInstruction.value = ai;
      sidePanel.value = 'ai';
    }
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.tpl.loadFailed'));
  }
}

/** 保存草稿；返回是否成功，供「保存并返回」决定是否导航 */
async function saveDraft(): Promise<boolean> {
  if (!template.value) return false;
  saving.value = true;
  try {
    const tpl = await updateTemplate(template.value.id, { definition: definition.value });
    template.value = tpl;
    savedSnapshot = stableSnapshot(definition.value);
    MessagePlugin.success(t('sop.designer.saved'));
    return true;
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.designer.saveFailed'));
    return false;
  } finally {
    saving.value = false;
  }
}

/**
 * 点击发布：先用当前草稿跑流程校验（不保存脏草稿），通过后才弹出范围选择；
 * 校验失败直接列出逐条原因，不进入发布范围弹窗。
 */
async function startPublish() {
  if (!template.value || publishing.value) return;
  publishing.value = true;
  try {
    const errors = await validateTemplate(template.value.id, definition.value);
    if (errors.length) {
      MessagePlugin.error(errors.join('；'));
      return;
    }
    publishOpen.value = true;
  } catch (error: any) {
    const details = error?.details;
    const list = Array.isArray(details) ? details.map((d: any) => String(d?.message || d)) : [];
    MessagePlugin.error(list.length ? list.join('；') : error?.message || t('sop.tpl.publishFailed'));
  } finally {
    publishing.value = false;
  }
}

/**
 * 确认发布（已通过流程校验）：scope=global 发布为租户内所有项目可用的全局模板，
 * scope=project 归属当前项目；范围变化时随发布一起提交。
 */
async function publish(scope: 'project' | 'global') {
  if (!template.value) return;
  publishing.value = true;
  try {
    const targetProjectId =
      scope === 'global' ? '' : template.value.project_id || sopStore.currentProjectId || '';
    await updateTemplate(template.value.id, { definition: definition.value });
    await publishTemplate(
      template.value.id,
      targetProjectId === (template.value.project_id || '') ? undefined : targetProjectId,
    );
    publishOpen.value = false;
    MessagePlugin.success(t('sop.designer.published'));
    await load();
  } catch (error: any) {
    publishOpen.value = false;
    const details = error?.details;
    const list = Array.isArray(details) ? details.map((d: any) => String(d?.message || d)) : [];
    MessagePlugin.error(list.length ? list.join('；') : error?.message || t('sop.tpl.publishFailed'));
  } finally {
    publishing.value = false;
  }
}

async function copyBuiltin() {
  if (!template.value) return;
  try {
    // 副本与「新建模板」同口径归属当前项目，避免内置模板复制后落成全局级
    const copy = await copyTemplate(
      template.value.id,
      t('sop.tpl.copyName', { name: template.value.name }),
      sopStore.currentProjectId || undefined,
    );
    MessagePlugin.success(t('sop.tpl.copied', { name: copy.name }));
    await router.push({ name: 'sopDesigner', params: { id: copy.id } });
    await load();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.tpl.copyFailed'));
  }
}

function backToList() {
  if (saving.value) return;
  if (!hasUnsavedChanges.value) {
    leaveToList();
    return;
  }
  leaveConfirmOpen.value = true;
}

function cancelLeave() {
  if (saving.value) return;
  leaveConfirmOpen.value = false;
}

function leaveToList() {
  leaveConfirmOpen.value = false;
  void router.push({ name: 'sopTemplates' });
}

/** 弹窗内「保存草稿并返回」：保存失败时留在弹窗，允许重试或取消 */
async function saveAndLeave() {
  if (saving.value) return;
  const ok = await saveDraft();
  if (!ok) return;
  leaveToList();
}

onMounted(() => {
  void load();
  void loadAgents();
  void loadCliInventory();
  // 技能目录拉取失败时下拉为空，不影响画布编辑
  void editorResources.ensureSkillCatalog();
  // 删除键在 window 上监听：节点选中态未同步给 Vue Flow，无法用其内置删除
  window.addEventListener('keydown', onKeydownDelete);
});

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydownDelete);
});
</script>

<style lang="less" scoped src="./sopDesigner.less"></style>
