// SOP 节点类型定义：每种节点「配置什么」的唯一事实来源。
//
// 语义对齐 LoopForge 的五类 LOOP 节点（Agent / Script / Human gate / Sub-LOOP / Preview build）：
//   - agent    智能体执行：执行者、任务书、规则技能 MCP、产出与校验；
//   - script   确定性脚本：Shell 正文 + 可选产出，不配置任务书/技能/MCP；
//   - approval 人工关口：只配置「需要确认什么」与默认打回，不产出交付物；
//   - sop      子流程：配置要跑的 SOP 与交给下一步的产物；
//   - preview  预览构建：配置构建命令与入口页，产出可在线打开的静态页面。
//
// 画布、检查器、默认值都以本表为准，避免各类型继续沿用智能体式的字段组合。
import type { SopNode } from '@/api/sop';

export type InspectorNodeType = 'agent' | 'script' | 'action' | 'approval' | 'sop' | 'preview';

/** 检查器里的配置分区；顺序即同一类型内的展示顺序。 */
export type NodeSectionId =
  | 'executor'       // 由谁执行（agent）
  | 'task'           // 这一步做什么（agent）
  | 'capabilities'   // 规则 / 技能 / MCP（agent）
  | 'script'         // 脚本正文（script）
  | 'action'         // 确定性外部动作配置（action）
  | 'previewBuild'   // 构建命令与入口页（preview）
  | 'confirm'        // 需要确认什么（approval）
  | 'approvalPolicy' // 默认打回与超时（approval）
  | 'childSop'       // 要跑的 SOP（sop）
  | 'artifacts'      // 产出与校验 / 交给下一步的产物
  | 'failure';       // 失败后怎么办

export type FailureOption = 'loop' | 'reject' | 'fail' | 'human';

export interface SopNodeTypeSpec {
  type: InspectorNodeType;
  /** 类型标签的 i18n key。 */
  labelKey: string;
  /** 调色板提示的 i18n key。 */
  paletteHintKey: string;
  /** 该类型需要配置的分区（未列出的分区不渲染）。 */
  sections: NodeSectionId[];
  /** 产物语义：produce=本节点产出；handoff=子流程交给下一步；none=不声明产物。 */
  artifactMode: 'produce' | 'handoff' | 'none';
  /** 失败策略候选；空数组表示不适用（人工关口由确认人当场决定）。 */
  failureOptions: FailureOption[];
  /** 新建节点的默认失败策略（空串=不设置）。 */
  defaultOnFailure: string;
  /** 新建节点的默认执行器（approval/sop 由引擎编排，不挂执行器）。 */
  defaultExecutorKind: string;
}

export const SOP_NODE_TYPE_SPECS: Record<InspectorNodeType, SopNodeTypeSpec> = {
  agent: {
    type: 'agent',
    labelKey: 'sop.designer.typeAgent',
    paletteHintKey: 'sop.designer.paletteAgent',
    sections: ['executor', 'task', 'capabilities', 'artifacts', 'failure'],
    artifactMode: 'produce',
    failureOptions: ['loop', 'reject', 'fail', 'human'],
    defaultOnFailure: 'loop',
    defaultExecutorKind: 'platform_agent',
  },
  script: {
    type: 'script',
    labelKey: 'sop.designer.typeScript',
    paletteHintKey: 'sop.designer.paletteScript',
    sections: ['script', 'artifacts', 'failure'],
    artifactMode: 'produce',
    failureOptions: ['loop', 'reject', 'fail', 'human'],
    defaultOnFailure: 'loop',
    defaultExecutorKind: 'script',
  },
  action: {
    type: 'action',
    labelKey: 'sop.designer.typeAction',
    paletteHintKey: 'sop.designer.paletteAction',
    // 确定性外部动作：只配置动作类型/参数与失败策略，不挂执行器也不写任务书。
    sections: ['action', 'failure'],
    artifactMode: 'none',
    failureOptions: ['loop', 'reject', 'fail', 'human'],
    defaultOnFailure: 'loop',
    defaultExecutorKind: '',
  },
  approval: {
    type: 'approval',
    labelKey: 'sop.designer.typeApproval',
    paletteHintKey: 'sop.designer.paletteApproval',
    // 人工关口只关心「确认什么」和默认打回；不配置任务书、技能、交付物。
    sections: ['confirm', 'approvalPolicy'],
    artifactMode: 'none',
    failureOptions: [],
    defaultOnFailure: '',
    defaultExecutorKind: '',
  },
  sop: {
    type: 'sop',
    labelKey: 'sop.designer.typeSop',
    paletteHintKey: 'sop.designer.paletteSop',
    sections: ['childSop', 'artifacts', 'failure'],
    artifactMode: 'handoff',
    failureOptions: ['loop', 'reject', 'fail', 'human'],
    defaultOnFailure: 'loop',
    defaultExecutorKind: '',
  },
  preview: {
    type: 'preview',
    labelKey: 'sop.designer.typePreview',
    paletteHintKey: 'sop.designer.palettePreview',
    // 预览构建只关心「怎么构建、入口在哪、产出什么」，不挂执行器也不写任务书。
    sections: ['previewBuild', 'artifacts', 'failure'],
    artifactMode: 'produce',
    failureOptions: ['loop', 'reject', 'fail', 'human'],
    defaultOnFailure: 'loop',
    defaultExecutorKind: 'script',
  },
};

/** 未知类型按 agent 兜底（历史数据可能缺 type）。 */
export function isInspectorNodeType(value: string): value is InspectorNodeType {
  return value === 'agent' || value === 'script' || value === 'action' ||
    value === 'approval' || value === 'sop' || value === 'preview';
}

export function nodeTypeSpec(type: string): SopNodeTypeSpec {
  return SOP_NODE_TYPE_SPECS[isInspectorNodeType(type) ? type : 'agent'];
}

/** 该类型是否需要渲染某个分区。 */
export function sectionEnabled(type: string, section: NodeSectionId): boolean {
  return nodeTypeSpec(type).sections.includes(section);
}

/** 执行器默认值：只有 agent/script/preview 真的走执行器。 */
export function defaultExecutor(type: InspectorNodeType): SopNode['executor'] {
  if (type === 'agent') return { kind: 'platform_agent', kb_scope: 'project' };
  if (type === 'script' || type === 'preview') return { kind: 'script' };
  return { kind: '' };
}
