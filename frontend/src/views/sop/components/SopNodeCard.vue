<template>
  <!-- 节点卡：标题 + 徽标 + 双出口（成功/失败打回）端口 -->
  <div
    class="sop-node"
    :class="[state ? `is-state-${state}` : '', { readonly, 'is-pending': !!pendingSource, 'is-selected': selected }]"
  >
    <!-- 入端口 id 必须与边上的 targetHandle="in" 一致，否则 Vue Flow 找不到锚点、边不渲染 -->
    <Handle id="in" type="target" :position="Position.Left" class="sop-handle sop-handle--in" />

    <!-- 成功出口独立挂在卡片上，钉在右缘垂直中心（不再跟随出口文字行） -->
    <Handle
      id="success"
      type="source"
      :position="Position.Right"
      class="sop-handle sop-handle--success"
      @click.stop="onSuccessClick"
    />

    <div class="sop-node-head">
      <span class="sop-node-type" :class="`is-${node.type}`">{{ typeLabel }}</span>
      <b class="sop-node-name">{{ node.name || node.id }}</b>
    </div>

    <div class="sop-node-badges">
      <!-- 运行状态改用卡片边框颜色区分，不再显示状态徽标 -->
      <span class="sop-badge" :title="executorLabel">{{ executorLabel }}</span>
      <span v-if="artifactCount" class="sop-badge">{{ $t('sop.designer.artifacts', { n: artifactCount }) }}</span>
      <span v-if="showFailure" class="sop-badge" :class="`is-${node.on_failure}`">{{ failureLabel }}</span>
    </div>

    <!-- 出口区在只读态同样渲染：保持卡片高度与打回端口位置和设计器完全一致，仅交互被禁用 -->
    <div class="sop-node-exits" @mousedown.stop>
      <!-- 成功出口的端口已上移到卡片右缘中心，这里只保留图例 -->
      <div class="sop-exit">
        <span class="sop-dot is-success" />
        <span class="sop-exit-label">{{ $t('sop.designer.exitSuccess') }}</span>
      </div>
      <div class="sop-exit">
        <span class="sop-dot is-reject" />
        <span class="sop-exit-label">{{ $t('sop.designer.exitReject') }}</span>
        <span v-if="rejectTargetName" class="sop-exit-target">→ {{ rejectTargetName }}</span>
        <Handle
          id="reject"
          type="source"
          :position="Position.Right"
          class="sop-handle sop-handle--reject"
          @click.stop="onRejectClick"
        />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import { Handle, Position } from '@vue-flow/core';
import type { SopNode } from '@/api/sop';
import { nodeTypeSpec } from '../inspector/nodeTypes';

const props = defineProps<{
  node: SopNode;
  readonly: boolean;
  pendingSource: { nodeId: string; kind: string } | null;
  /** 是否为当前选中节点（画布中高亮）。 */
  selected?: boolean;
  /** 节点运行状态（运行详情用）：pending/running/succeeded/failed 等，仅用于边框配色。 */
  state?: string;
  /** 平台智能体的显示名（由设计器用智能体清单解析后传入）。 */
  agentName?: string;
  /** 打回目标节点的显示名（由设计器解析后传入，避免卡片自己查全图）。 */
  rejectTargetName?: string;
}>();

const emit = defineEmits<{
  'exit-click': [nodeId: string, kind: 'success' | 'reject'];
  'inbound-click': [nodeId: string];
}>();

/** 只读态只作连线锚点，点击成功端口不应触发连线交互。 */
function onSuccessClick() {
  if (!props.readonly) emit('exit-click', props.node.id, 'success');
}

/** 打回端口同为只读锚点，设计态点击进入「再点目标建边」流程。 */
function onRejectClick() {
  if (!props.readonly) emit('exit-click', props.node.id, 'reject');
}

const { t } = useI18n();

/** action 节点的动作类型展示（HTTP/通知/知识库写入）。 */
const actionLabel = computed(() => {
  switch (props.node.action?.type) {
    case 'http_request':
      return 'HTTP 请求';
    case 'notify':
      return '发送通知';
    case 'kb_ingest':
      return '写入知识库';
    default:
      return '外部动作';
  }
});

const spec = computed(() => nodeTypeSpec(props.node.type));

const typeLabel = computed(() => t(spec.value.labelKey));

/**
 * 徽标按节点类型说明「这一步是谁/以什么方式完成」：
 * 智能体看执行器，脚本固定 Shell，人工关口是人工确认，子流程是子 SOP，预览构建是构建静态站。
 */
const executorLabel = computed(() => {
  switch (spec.value.type) {
    case 'script':
      return t('sop.designer.badgeScript');
    case 'action':
      return actionLabel.value;
    case 'approval':
      return t('sop.designer.badgeApproval');
    case 'sop':
      return t('sop.designer.typeSop');
    case 'preview':
      return t('sop.designer.badgePreview');
    default: {
      const executor = props.node.executor || { kind: 'platform_agent' };
      if (executor.kind === 'cli') {
        const cli = (executor.cli_kind || '').trim();
        return cli ? `${t('sop.designer.execCli')} · ${cli}` : t('sop.designer.execCli');
      }
      const agent = (props.agentName || '').trim();
      return agent ? `${t('sop.designer.execAgent')} · ${agent}` : t('sop.designer.execAgent');
    }
  }
});

const failureLabel = computed(() => {
  switch (props.node.on_failure) {
    case 'reject':
      return t('sop.designer.failReject');
    case 'fail':
      return t('sop.designer.failFail');
    case 'human':
      return t('sop.designer.failHuman');
    case 'loop':
    default:
      return t('sop.designer.failLoop');
  }
});

/** 人工关口没有失败策略，产物徽标也只对会产出产物的类型有意义。 */
const showFailure = computed(() => spec.value.failureOptions.length > 0);
const artifactCount = computed(() =>
  spec.value.artifactMode === 'none' ? 0 : (props.node.artifact_outputs || []).length,
);
</script>

<style lang="less" scoped src="./sopNodeCard.less"></style>
