<template>
  <!-- 条件边：正交折线按车道错开，并在路径中点渲染条件标签（默认 / route:xxx） -->
  <BaseEdge
    :id="id"
    :path="geo.path"
    :marker-end="markerEnd"
    :style="style"
    :interaction-width="interactionWidth ?? 20"
  />
  <EdgeLabelRenderer v-if="labelText">
    <div
      class="sop-condition-edge-label"
      :class="{ 'is-selected': selected }"
      :style="labelStyle"
    >
      {{ labelText }}
    </div>
  </EdgeLabelRenderer>
</template>

<script setup lang="ts">
import { computed, type CSSProperties } from 'vue';
import { BaseEdge, EdgeLabelRenderer } from '@vue-flow/core';
import { buildLaneEdgePath } from '../canvas/edgePath';

// Vue Flow 会额外透传 pathOptions/events 等，无需落到 DOM 上
defineOptions({ inheritAttrs: false });

const props = defineProps<{
  id: string;
  sourceX: number;
  sourceY: number;
  targetX: number;
  targetY: number;
  style?: CSSProperties;
  markerEnd?: string;
  /** Vue Flow 透传的标签，可能被调用方传成 VNode，这里只渲染纯文本条件。 */
  label?: unknown;
  selected?: boolean;
  interactionWidth?: number;
  data?: { laneOffset?: number };
}>();

const labelText = computed(() => (typeof props.label === 'string' ? props.label : ''));

const geo = computed(() =>
  buildLaneEdgePath({
    sourceX: props.sourceX,
    sourceY: props.sourceY,
    targetX: props.targetX,
    targetY: props.targetY,
    offsetY: props.data?.laneOffset || 0,
  }),
);

// EdgeLabelRenderer 的容器在视口坐标系内，标签按路径中点居中
const labelStyle = computed<CSSProperties>(() => ({
  transform: `translate(-50%, -50%) translate(${geo.value.labelX}px, ${geo.value.labelY}px)`,
}));
</script>

<style lang="less" scoped>
.sop-condition-edge-label {
  position: absolute;
  padding: 1px 5px;
  border: 1px solid var(--td-component-stroke);
  border-radius: 3px;
  background: var(--td-bg-color-container);
  color: var(--td-text-color-primary);
  font-size: 10px;
  line-height: 1.5;
  white-space: nowrap;
  pointer-events: none;

  &.is-selected {
    border-color: var(--td-brand-color);
    color: var(--td-brand-color);
  }
}
</style>
