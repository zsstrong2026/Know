// 检查器的默认值与派生逻辑（纯函数，供组件与测试共用）。
import type { SopDefinition, SopNode } from '@/api/sop';
import { defaultExecutor, nodeTypeSpec, type InspectorNodeType } from './nodeTypes';

export type { InspectorNodeType } from './nodeTypes';

/**
 * 新节点默认值：字段口径由 nodeTypes 的类型定义决定。
 *
 * 与后端 NormalizeSopDefinition 的补默认口径一致；approval/sop 不挂执行器，
 * 人工关口也不设置失败策略（由确认人当场选择通过/打回/终止）。
 * 预览构建默认产出 out/index.html 作为入口页，与后端默认入口页一致。
 */
export function inspectorDefaults(type: InspectorNodeType): SopNode {
  const spec = nodeTypeSpec(type);
  const node: SopNode = {
    id: '',
    name: '',
    type,
    executor: defaultExecutor(type),
    task_prompt: '',
    task_refs: [],
    extra_rules: '',
    // 技能默认一个都不勾：null 在后端表示「角色全部技能」，新节点应显式从空集开始
    skills: [],
    // 只有智能体节点默认挂 Know 知识库 MCP；脚本/人工关口/子流程/预览构建不需要
    mcp: type === 'agent' ? ['know-kb'] : [],
    // 联网搜索默认关闭，按步骤需要显式开启
    web_search_enabled: false,
    artifact_outputs: [],
    // 验收标准只属于智能体节点；空数组=只校验文件存在
    acceptance_criteria: [],
    gate_commands: [],
    gate_extra: '',
    on_failure: spec.defaultOnFailure,
    reject_to: '',
    max_attempts: 3,
    max_reworks: 2,
    loop_max_iterations: 20,
    carry_over: true,
    serial_group: '',
    timeout_minutes: 60,
    position: { x: 0, y: 0 },
  };
  if (type === 'preview') {
    node.preview_entry = 'out/index.html';
    node.artifact_outputs = [{
      name: '预览入口',
      path: 'out/index.html',
      media_type: 'text/html',
      required: true,
      check: { type: 'exists' },
      judge: false,
    }];
  }
  if (type === 'action') {
    // 外部动作默认给一条 HTTP 配置骨架，用户在检查器里补地址与凭据。
    node.action = { type: 'http_request', http: { method: 'GET', url: '', body: '' } };
  }
  return node;
}

/**
 * 交付物格式注册表：格式是扩展名的唯一定义处。
 * 界面只让用户选格式，路径由「名称 + 格式」派生，避免出现「改了路径也不生效」。
 */
export const ARTIFACT_FORMATS: { value: string; ext: string; labelKey: string; judgeable: boolean }[] = [
  { value: 'text/markdown', ext: '.md', labelKey: 'sop.insp.mediaMarkdown', judgeable: true },
  { value: 'text/plain', ext: '.txt', labelKey: 'sop.insp.mediaText', judgeable: true },
  { value: 'application/json', ext: '.json', labelKey: 'sop.insp.mediaJson', judgeable: true },
  { value: 'text/csv', ext: '.csv', labelKey: 'sop.insp.mediaCsv', judgeable: true },
  { value: 'text/html', ext: '.html', labelKey: 'sop.insp.mediaHtml', judgeable: true },
  { value: 'text/x-code', ext: '.txt', labelKey: 'sop.insp.mediaCode', judgeable: true },
];

/** 按 media_type 查扩展名；未登记的历史值按 .md 兜底。 */
export function artifactExt(mediaType: string): string {
  return ARTIFACT_FORMATS.find((f) => f.value === mediaType)?.ext || '.md';
}

/**
 * 交付物路径默认值：统一落在运行工作区的 out/ 子目录下，文件名由交付物名称
 * 派生（空白与路径非法字符替换为 -），扩展名由格式决定；与其他交付物重名时追加序号。
 * 引擎会把 out/<file> 再改写到 out/<node>/，与既有产物口径一致。
 */
export function defaultArtifactPath(
  name: string,
  mediaType = 'text/markdown',
  taken: string[] = [],
): string {
  const ext = artifactExt(mediaType);
  const stem = (name || '')
    .trim()
    .replace(/\.[a-z0-9]+$/i, '')
    .replace(/[\\/:*?"<>|\s]+/g, '-')
    .replace(/^-+|-+$/g, '') || 'artifact';
  let candidate = `out/${stem}${ext}`;
  let seq = 2;
  while (taken.includes(candidate)) {
    candidate = `out/${stem}-${seq}${ext}`;
    seq += 1;
  }
  return candidate;
}

function edgesOf(def: Pick<SopDefinition, 'edges'>): { from: string; to: string }[] {
  return ((def.edges || []) as any[]).map((edge) => ({
    from: String(edge.source ?? edge.from ?? ''),
    to: String(edge.target ?? edge.to ?? ''),
  }));
}

/**
 * 打回候选 = 该节点的上游祖先集合（沿依赖边反向可达）。
 * 与后端 T9 的 Upstreams 同口径：不含自身，不含下游。
 */
export function rejectCandidates(
  def: Pick<SopDefinition, 'nodes' | 'edges'>,
  nodeId: string,
): { id: string; name: string }[] {
  const edges = edgesOf(def);
  const parents = new Map<string, string[]>();
  for (const edge of edges) {
    if (!edge.from || !edge.to) continue;
    parents.set(edge.to, [...(parents.get(edge.to) || []), edge.from]);
  }
  const seen = new Set<string>();
  const queue = [...(parents.get(nodeId) || [])];
  while (queue.length) {
    const current = queue.shift() as string;
    if (seen.has(current)) continue;
    seen.add(current);
    queue.push(...(parents.get(current) || []));
  }
  const nodes = def.nodes || [];
  // 按定义顺序返回，保证下拉顺序稳定
  return nodes
    .filter((node) => seen.has(node.id))
    .map((node) => ({ id: node.id, name: node.name || node.id }));
}

/** 第 5 步 ? 气泡的动态文案（策略不同解释不同）。 */
export function failureHelpText(onFailure: string): string {
  switch (onFailure) {
    case 'reject':
      return '打回上游：把返工意见写进上一步的任务书，让上游重做，然后重新往下走。需要指定打回哪一步。';
    case 'fail':
      return '标记失败：不再自动尝试，运行直接失败并等人处理。适合不可恢复的错误。';
    case 'human':
      return '停下等人：运行停在人工关口，等人补充信息或决定后续，不会自己往下走。';
    case 'loop':
    default:
      return '原地重试：同一个节点带着失败原因再跑一次，次数用完才按后续策略处理。';
  }
}

/** 角色技能摘要：null=角色全部，空数组=全不选。 */
export function skillSummary(roleSkillCount: number, selected: string[] | null): string {
  if (selected === null) return `角色全部技能（${roleSkillCount}）`;
  if (!selected.length) return '未选择技能';
  return selected.join('、');
}
