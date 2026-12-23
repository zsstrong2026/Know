// 条件边路径：水平正交折线，支持同一对节点间多条并行边按车道上下错开。
// 多条条件边（如 route:feasible 与 default 指向同一目标）若共用一条路径，
// 线条与标签会完全重叠，既看不清条件也点不中下面那条边。

export interface LaneEdgeInput {
  sourceX: number;
  sourceY: number;
  targetX: number;
  targetY: number;
  /** 车道偏移（像素）：0 为标准中线，正数下移、负数上移。 */
  offsetY?: number;
  /** 离节点的水平出线距离，默认 24（与原 smoothstep offset 一致）。 */
  inset?: number;
  /** 拐角圆角半径，默认 10（与原 smoothstep borderRadius 一致）。 */
  radius?: number;
}

export interface LaneEdgeResult {
  path: string;
  labelX: number;
  labelY: number;
}

/** 折线转圆角路径：每个拐点用二次贝塞尔倒角。 */
function roundedPolyline(points: Array<[number, number]>, radius: number): string {
  const cmds: string[] = [`M ${points[0][0]} ${points[0][1]}`];
  for (let i = 1; i < points.length - 1; i += 1) {
    const [px, py] = points[i - 1];
    const [cx, cy] = points[i];
    const [nx, ny] = points[i + 1];
    const inLen = Math.hypot(cx - px, cy - py);
    const outLen = Math.hypot(nx - cx, ny - cy);
    const r = Math.min(radius, inLen / 2, outLen / 2);
    if (r <= 0) {
      cmds.push(`L ${cx} ${cy}`);
      continue;
    }
    const ix = cx - ((cx - px) / inLen) * r;
    const iy = cy - ((cy - py) / inLen) * r;
    const ox = cx + ((nx - cx) / outLen) * r;
    const oy = cy + ((ny - cy) / outLen) * r;
    cmds.push(`L ${ix} ${iy}`, `Q ${cx} ${cy} ${ox} ${oy}`);
  }
  const last = points[points.length - 1];
  cmds.push(`L ${last[0]} ${last[1]}`);
  return cmds.join(' ');
}

export function buildLaneEdgePath(input: LaneEdgeInput): LaneEdgeResult {
  const { sourceX: sx, sourceY: sy, targetX: tx, targetY: ty } = input;
  const offsetY = input.offsetY || 0;
  const inset = input.inset ?? 24;
  const radius = input.radius ?? 10;
  // 无车道偏移且两端等高：一条直线即可，与原有 smoothstep 表现一致
  if (Math.abs(ty - sy) < 0.5 && Math.abs(offsetY) < 0.5) {
    return { path: `M ${sx} ${sy} L ${tx} ${ty}`, labelX: (sx + tx) / 2, labelY: sy };
  }
  const midY = (sy + ty) / 2 + offsetY;
  const x1 = sx + inset;
  const x2 = tx - inset;
  const points: Array<[number, number]> = [
    [sx, sy],
    [x1, sy],
    [x1, midY],
    [x2, midY],
    [x2, ty],
    [tx, ty],
  ];
  return {
    path: roundedPolyline(points, radius),
    labelX: (x1 + x2) / 2,
    labelY: midY,
  };
}
