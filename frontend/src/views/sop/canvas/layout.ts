// 画布自动排版：按依赖边做 Kahn 分层，上游恒在左；带环时先剔除回边再排版。
import type { SopDefinition, SopNode } from '@/api/sop';

const LAYER_GAP_X = 280;
const MIN_ROW_GAP_Y = 110;
const DEFAULT_ROW_GAP_Y = 170;

/** 取某节点在参考层里的平均行号；没有邻居时落在原位置，避免整层被挤到末位。 */
function barycenter(neighbors: string[] | undefined, ref: Map<string, number>, fallback: number): number {
  const rows = (neighbors || []).map((id) => ref.get(id)).filter((row): row is number => row !== undefined);
  if (!rows.length) return fallback;
  return rows.reduce((sum, row) => sum + row, 0) / rows.length;
}

/**
 * 同层排序：按相邻层邻居的平均行号重排（重心法），
 * 自上而下 + 自下而上各扫一遍，可显著减少连线交叉。
 */
function reduceCrossings(layers: string[][], edges: EdgeLike[]): string[][] {
  const parents = new Map<string, string[]>();
  const children = new Map<string, string[]>();

  for (const edge of edges) {
    const source = edgeSource(edge);
    const target = edgeTarget(edge);
    if (!source || !target || source === target) continue;
    if (!children.has(source)) children.set(source, []);
    children.get(source)!.push(target);
    if (!parents.has(target)) parents.set(target, []);
    parents.get(target)!.push(source);
  }

  const order = layers.map((layer) => [...layer]);
  if (order.length < 2) return order;
  const indexOf = (layer: string[]) => new Map(layer.map((id, i) => [id, i]));

  const sweep = (from: number, to: number, step: number, adjacency: Map<string, string[]>) => {
    for (let i = from; i !== to; i += step) {
      const ref = indexOf(order[i - step]);
      const current = indexOf(order[i]);
      order[i] = [...order[i]].sort(
        (a, b) =>
          barycenter(adjacency.get(a), ref, current.get(a) ?? 0) -
          barycenter(adjacency.get(b), ref, current.get(b) ?? 0),
      );
    }
  };

  sweep(1, order.length, 1, parents);
  sweep(order.length - 2, -1, -1, children);
  return order;
}

interface EdgeLike {
  source?: string;
  target?: string;
  from?: string;
  to?: string;
}

function edgeSource(edge: EdgeLike): string {
  return String(edge.source ?? edge.from ?? '');
}

function edgeTarget(edge: EdgeLike): string {
  return String(edge.target ?? edge.to ?? '');
}

/** 依赖边分层：同一层内的节点互不依赖。有环时抛错（画布不该出现环）。 */
export function topoLayers(def: { nodes?: Array<{ id: string }>; edges?: EdgeLike[] }): string[][] {
  const ids = (def.nodes || []).map((node) => node.id);
  const known = new Set(ids);
  const indegree = new Map<string, number>(ids.map((id) => [id, 0]));
  const next = new Map<string, string[]>(ids.map((id) => [id, []]));

  for (const edge of def.edges || []) {
    const source = edgeSource(edge);
    const target = edgeTarget(edge);
    if (!source || !target || source === target) continue;
    if (!known.has(source) || !known.has(target)) continue;
    next.get(source)!.push(target);
    indegree.set(target, (indegree.get(target) || 0) + 1);
  }

  const layers: string[][] = [];
  let frontier = ids.filter((id) => (indegree.get(id) || 0) === 0);
  // 保持定义顺序，避免同层顺序随 Map 迭代抖动
  frontier.sort((a, b) => ids.indexOf(a) - ids.indexOf(b));
  let visited = 0;

  while (frontier.length) {
    layers.push(frontier);
    visited += frontier.length;
    const upcoming: string[] = [];
    for (const id of frontier) {
      for (const target of next.get(id) || []) {
        const left = (indegree.get(target) || 0) - 1;
        indegree.set(target, left);
        if (left === 0) upcoming.push(target);
      }
    }
    upcoming.sort((a, b) => ids.indexOf(a) - ids.indexOf(b));
    frontier = upcoming;
  }

  if (visited !== ids.length) {
    throw new Error('流程存在环：请检查节点依赖，环上的节点无法分层排版');
  }
  return layers;
}

/**
 * 挑出 DFS 回边并从边集里剔除：AI 草稿常有返工环（如 C→A），
 * 直接做拓扑分层会失败，排不了版反而让所有卡片叠在原点。
 * 剔除回边只是排版时的临时处理，不改动原始连线定义。
 */
function dropBackEdges(ids: string[], edges: EdgeLike[]): { kept: EdgeLike[]; removed: EdgeLike[] } {
  const known = new Set(ids);
  const next = new Map<string, string[]>();
  for (const edge of edges) {
    const source = edgeSource(edge);
    const target = edgeTarget(edge);
    if (!source || !target || source === target) continue;
    if (!known.has(source) || !known.has(target)) continue;
    if (!next.has(source)) next.set(source, []);
    next.get(source)!.push(target);
  }
  // 0=未访问 1=访问中（所在路径上） 2=已完成
  const state = new Map<string, number>();
  const backEdges = new Set<string>();
  const visit = (id: string) => {
    state.set(id, 1);
    for (const target of next.get(id) || []) {
      const st = state.get(target) || 0;
      if (st === 1) {
        backEdges.add(`${id}\u0000${target}`);
        continue;
      }
      if (st === 0) visit(target);
    }
    state.set(id, 2);
  };
  for (const id of ids) {
    if ((state.get(id) || 0) === 0) visit(id);
  }
  const isBack = (edge: EdgeLike) => backEdges.has(`${edgeSource(edge)}\u0000${edgeTarget(edge)}`);
  return {
    kept: edges.filter((edge) => !isBack(edge)),
    removed: edges.filter(isBack),
  };
}

/**
 * 清理 AI 整份草稿里的环：按 DFS 回边移除多余的反向成功连线，返回新定义。
 * 打回/返工关系由节点自己的 reject_to 表达，不应写成反向的流转边。
 */
export function stripCycleEdges(def: SopDefinition): {
  definition: SopDefinition;
  removed: Array<{ source: string; target: string }>;
} {
  const ids = (def.nodes || []).map((node) => node.id);
  const { kept, removed } = dropBackEdges(ids, (def.edges || []) as EdgeLike[]);
  if (!removed.length) return { definition: def, removed: [] };
  return {
    definition: {
      ...def,
      edges: (kept as SopDefinition['edges']).map((edge) => ({ ...edge })),
    },
    removed: removed.map((edge) => ({ source: edgeSource(edge), target: edgeTarget(edge) })),
  };
}

/**
 * 自动排版：返回新定义（不修改入参）。列距固定 280，行距按同层节点数
 * 取 max(110, 170)，保证双出口节点卡（约 170 高）不会重叠。
 * 同层顺序用重心法重排，尽量让连线不交叉；带环流程先剔除回边再分层。
 */
export function autoLayout(def: SopDefinition): SopDefinition {
  const ids = (def.nodes || []).map((node) => node.id);
  const { kept: safeEdges } = dropBackEdges(ids, (def.edges || []) as EdgeLike[]);
  const layers = reduceCrossings(topoLayers({ nodes: def.nodes, edges: safeEdges }), safeEdges);
  const rowGap = layers.some((layer) => layer.length > 1) ? DEFAULT_ROW_GAP_Y : MIN_ROW_GAP_Y;
  const positions = new Map<string, { x: number; y: number }>();

  layers.forEach((layer, layerIndex) => {
    const offset = ((layer.length - 1) * rowGap) / 2;
    layer.forEach((id, rowIndex) => {
      positions.set(id, {
        x: layerIndex * LAYER_GAP_X,
        y: Math.round(rowIndex * rowGap - offset),
      });
    });
  });

  return {
    ...def,
    nodes: (def.nodes || []).map((node) => ({
      ...node,
      position: positions.get(node.id) || node.position || { x: 0, y: 0 },
    })) as SopNode[],
    edges: (def.edges || []).map((edge) => ({ ...edge })),
    input_schema: [...(def.input_schema || [])],
  };
}

/** 卡片包围盒近似尺寸：坐标差小于它即视为重叠（节点卡宽 220，高约 150）。 */
const CARD_W = 220;
const CARD_H = 150;
type Pos = { x: number; y: number };
const overlaps = (a: Pos, b: Pos) => Math.abs(a.x - b.x) < CARD_W && Math.abs(a.y - b.y) < CARD_H;

/** 节点是否全部挤在同一小块区域（历史 AI 草稿叠在原点，打开时自动修复排版）。 */
export function isCollapsedLayout(def: SopDefinition): boolean {
  const nodes = (def.nodes || []) as SopNode[];
  if (nodes.length < 2) return false;
  const xs = nodes.map((node) => (node.position || { x: 0, y: 0 }).x);
  const ys = nodes.map((node) => (node.position || { x: 0, y: 0 }).y);
  return Math.max(...xs) - Math.min(...xs) < CARD_W && Math.max(...ys) - Math.min(...ys) < CARD_H;
}

/**
 * 节点是否排得过紧：构成本板卡片的横向净距小于 40px 时视为过紧。
 *
 * 内置模板历史坐标按 250 列距落库（卡片宽 220，只剩 30px），
 * 打开时需要自动重排，避免卡片几乎贴在一起。
 */
export function isTightLayout(def: SopDefinition): boolean {
  const nodes = (def.nodes || []) as SopNode[];
  if (nodes.length < 2) return false;
  const positions = nodes.map((node) => node.position || { x: 0, y: 0 });
  for (let i = 0; i < positions.length; i += 1) {
    for (let j = i + 1; j < positions.length; j += 1) {
      const dx = Math.abs(positions[i].x - positions[j].x);
      const dy = Math.abs(positions[i].y - positions[j].y);
      // 纵向不重叠的节点不构成卡片贴靠；列距小于卡片宽 + 40 即净距不足
      if (dx > 0 && dx < CARD_W + 40 && dy < CARD_H) return true;
    }
  }
  return false;
}

/**
 * AI 草稿的落位修正——模型不写坐标，原样上画布会让所有卡片叠在原点。
 *
 * 整份草稿（画布原本为空）直接自动排版；
 * 增量草稿只给「新增且与已有卡片重叠」的节点另找右侧空列，用户摆好的位置不动。
 */
export function settleAiPositions(next: SopDefinition, prev: SopDefinition | null): SopDefinition {
  const nodes = (next.nodes || []) as SopNode[];
  if (!nodes.length) return next;
  const posOf = (node: SopNode) => node.position || { x: 0, y: 0 };

  const prevNodes = (prev?.nodes || []) as SopNode[];
  // 整份草稿（画布原本为空）一律自动排版，不依赖模型是否恰好给了坐标
  if (!prevNodes.length) return autoLayout(next);

  const prevIds = new Set(prevNodes.map((node) => node.id));
  const occupied: Pos[] = prevNodes.map(posOf);
  let cursorX = Math.max(...occupied.map((pos) => pos.x)) + LAYER_GAP_X;
  const placed = nodes.map((node) => {
    if (prevIds.has(node.id)) return node;
    const at = posOf(node);
    // 新节点坐标是 (0,0)（模型没写）或与已有卡片重叠时才挪开，其余坐标尊重原样
    const needsMove = (at.x === 0 && at.y === 0) || occupied.some((pos) => overlaps(pos, at));
    if (!needsMove) {
      occupied.push(at);
      return node;
    }
    const position = { x: cursorX, y: 0 };
    cursorX += LAYER_GAP_X;
    occupied.push(position);
    return { ...node, position };
  });
  return { ...next, nodes: placed };
}
