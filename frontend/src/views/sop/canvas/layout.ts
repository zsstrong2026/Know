// 画布自动排版：按依赖边做 Kahn 分层，上游恒在左；环直接报白话错误。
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
export function topoLayers(def: Pick<SopDefinition, 'nodes' | 'edges'>): string[][] {
  const ids = (def.nodes || []).map((node) => node.id);
  const known = new Set(ids);
  const indegree = new Map<string, number>(ids.map((id) => [id, 0]));
  const next = new Map<string, string[]>(ids.map((id) => [id, []]));

  for (const edge of (def.edges || []) as EdgeLike[]) {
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
 * 自动排版：返回新定义（不修改入参）。列距固定 280，行距按同层节点数
 * 取 max(110, 170)，保证双出口节点卡（约 170 高）不会重叠。
 * 同层顺序用重心法重排，尽量让连线不交叉。
 */
export function autoLayout(def: SopDefinition): SopDefinition {
  const layers = reduceCrossings(topoLayers(def), (def.edges || []) as EdgeLike[]);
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

const posKey = (p: { x: number; y: number }) => `${Math.round(p.x)},${Math.round(p.y)}`;

/**
 * AI 草稿的落位修正——模型不写坐标，原样上画布会让所有卡片叠在原点。
 *
 * 整份草稿（所有节点坐标相同，通常是全 0）直接自动排版；
 * 增量草稿只给「新增且与已有卡片同位」的节点另找右侧空列，用户摆好的位置不动。
 */
export function settleAiPositions(next: SopDefinition, prev: SopDefinition | null): SopDefinition {
  const nodes = (next.nodes || []) as SopNode[];
  if (!nodes.length) return next;
  const posOf = (node: SopNode) => node.position || { x: 0, y: 0 };
  const first = posOf(nodes[0]);
  const collapsed = nodes.every((node) => posKey(posOf(node)) === posKey(first));
  if (collapsed) {
    try {
      return autoLayout(next);
    } catch {
      // 有环时不做整份排版，交给校验提示用户改
      return next;
    }
  }

  const prevNodes = (prev?.nodes || []) as SopNode[];
  if (!prevNodes.length) return next;
  const prevIds = new Set(prevNodes.map((node) => node.id));
  const occupied = new Set(prevNodes.map((node) => posKey(posOf(node))));
  let cursorX = Math.max(...prevNodes.map((node) => posOf(node).x)) + LAYER_GAP_X;
  const placed = nodes.map((node) => {
    if (prevIds.has(node.id)) return node;
    const at = posOf(node);
    // 新节点坐标是 (0,0)（模型没写）或与已有卡片重合时才挪开，其余坐标尊重原样
    const needsMove = (at.x === 0 && at.y === 0) || occupied.has(posKey(at));
    if (!needsMove) {
      occupied.add(posKey(at));
      return node;
    }
    const position = { x: cursorX, y: 0 };
    cursorX += LAYER_GAP_X;
    occupied.add(posKey(position));
    return { ...node, position };
  });
  return { ...next, nodes: placed };
}
