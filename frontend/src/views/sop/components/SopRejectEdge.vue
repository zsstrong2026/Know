<template>
  <!-- 失败打回回边：从卡片下方车道绕回上游，避免横线穿过卡片被遮挡 -->
  <BaseEdge
    :id="id"
    :path="path"
    :marker-end="markerEnd"
    :style="mergedStyle"
    :interaction-width="interactionWidth ?? 20"
  />
</template>

<script setup lang="ts">
import { computed, type CSSProperties } from 'vue';
import { BaseEdge, useVueFlow } from '@vue-flow/core';
import { buildRejectEdgePath, type Box, type Point } from '../canvas/backEdgePath';

// Vue Flow 会额外透传 pathOptions/events 等，无需落到 DOM 上
defineOptions({ inheritAttrs: false });

const props = defineProps<{
  id: string;
  source: string;
  target: string;
  sourceX: number;
  sourceY: number;
  targetX: number;
  targetY: number;
  style?: CSSProperties;
  markerEnd?: string;
  data?: { laneIndex?: number };
  selected?: boolean;
  interactionWidth?: number;
}>();

/**
 * 打回边默认是红色虚线，内联 style 优先级高于样式表；
 * 选中时在这里覆盖颜色与线宽，和成功边的选中态保持一致。
 */
const mergedStyle = computed<CSSProperties>(() => ({
  ...(props.style || {}),
  // 选中时保持打回语义的红色，只加粗并改为流动虚线（dash 周期 10 与上游 dashdraw 动画无缝衔接）
  ...(props.selected
    ? { stroke: 'var(--td-error-color)', strokeWidth: 2.5, strokeDasharray: '5' }
    : {}),
}));

const CARD_W = 220;
const CARD_H = 150;
/** 打回端口距卡片底部的距离（与节点卡「失败打回」行高度一致）。 */
const REJECT_INSET = 24;

const { nodeLookup } = useVueFlow();

function boxOf(id: string): Box | null {
  const node = nodeLookup.value.get(id);
  if (!node) return null;
  return toBox(node);
}

function toBox(node: { computedPosition?: Point; position?: Point; dimensions?: { width: number; height: number } }): Box {
  const pos = node.computedPosition || node.position || { x: 0, y: 0 };
  return {
    x: pos.x,
    y: pos.y,
    width: node.dimensions?.width || CARD_W,
    height: node.dimensions?.height || CARD_H,
  };
}

const path = computed(() => {
  const sourceBox = boxOf(props.source);
  const targetBox = boxOf(props.target);
  // 其余节点作为避让障碍：车道不能压在其上
  const obstacles: Box[] = [];
  nodeLookup.value.forEach((node, id) => {
    if (id === props.source || id === props.target) return;
    obstacles.push(toBox(node));
  });
  return buildRejectEdgePath({
    source: { x: props.sourceX, y: props.sourceY },
    target: { x: props.targetX, y: props.targetY },
    sourceBottom: sourceBox ? sourceBox.y + sourceBox.height : props.sourceY + REJECT_INSET,
    targetBottom: targetBox ? targetBox.y + targetBox.height : props.targetY + CARD_H / 2,
    obstacles,
    laneIndex: props.data?.laneIndex || 0,
  });
});
</script>
