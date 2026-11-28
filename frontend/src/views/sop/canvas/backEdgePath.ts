// 失败打回回边路径：统一从卡片下方车道绕回上游节点，避免横线穿过卡片被遮挡。

export interface Point {
  x: number;
  y: number;
}

export interface Box {
  x: number;
  y: number;
  width: number;
  height: number;
}

/** 竖直段与卡片左右边缘的水平间距（正好落在列间空白沟槽里）。 */
const GUTTER = 24;
/** 车道与上方卡片底部的间距。 */
const LANE_GAP = 24;
/** 多条回边之间逐条下移的车道层距。 */
const LANE_STEP = 16;
/** 折角圆角半径。 */
const CORNER = 10;

const round = (v: number) => Math.round(v * 100) / 100;

/** 去掉零长度线段，避免圆角计算出现除零。 */
function dedupe(points: Point[]): Point[] {
  const out: Point[] = [];
  for (const p of points) {
    const last = out[out.length - 1];
    if (!last || Math.abs(last.x - p.x) > 0.01 || Math.abs(last.y - p.y) > 0.01) out.push(p);
  }
  return out;
}

/** 折线转 SVG path，拐角用二次贝塞尔倒圆（半径自动收缩到半边长以内）。 */
export function roundedPolyline(points: Point[], radius = CORNER): string {
  const pts = dedupe(points);
  if (pts.length < 2) return '';
  let d = `M ${round(pts[0].x)},${round(pts[0].y)}`;
  for (let i = 1; i < pts.length - 1; i += 1) {
    const prev = pts[i - 1];
    const cur = pts[i];
    const next = pts[i + 1];
    const inLen = Math.hypot(cur.x - prev.x, cur.y - prev.y);
    const outLen = Math.hypot(next.x - cur.x, next.y - cur.y);
    const r = Math.min(radius, inLen / 2, outLen / 2);
    if (r < 1) {
      d += ` L ${round(cur.x)},${round(cur.y)}`;
      continue;
    }
    const start = { x: cur.x - ((cur.x - prev.x) / inLen) * r, y: cur.y - ((cur.y - prev.y) / inLen) * r };
    const end = { x: cur.x + ((next.x - cur.x) / outLen) * r, y: cur.y + ((next.y - cur.y) / outLen) * r };
    d += ` L ${round(start.x)},${round(start.y)} Q ${round(cur.x)},${round(cur.y)} ${round(end.x)},${round(end.y)}`;
  }
  const last = pts[pts.length - 1];
  return `${d} L ${round(last.x)},${round(last.y)}`;
}

/**
 * 车道高度：先落在两卡底部之下，若压在下方节点上则逐次下移到该节点下方。
 * 迭代次数设上限，极端布局下也不会死循环。
 */
export function resolveLaneY(
  spanMinX: number,
  spanMaxX: number,
  baseBottom: number,
  obstacles: Box[],
  laneIndex = 0,
): number {
  let lane = baseBottom + LANE_GAP + laneIndex * LANE_STEP;
  for (let guard = 0; guard < 8; guard += 1) {
    const blocked = obstacles
      .filter((box) => box.x < spanMaxX && box.x + box.width > spanMinX)
      .filter((box) => box.y < lane + LANE_GAP / 2 && box.y + box.height > lane - LANE_GAP / 2);
    if (!blocked.length) break;
    lane = Math.max(...blocked.map((box) => box.y + box.height)) + LANE_GAP;
  }
  return lane;
}

export interface RejectEdgeGeometry {
  /** 打回出口：卡片右缘靠下。 */
  source: Point;
  /** 上游入口：卡片左缘中心。 */
  target: Point;
  sourceBottom: number;
  targetBottom: number;
  /** 除首尾两张卡之外的节点包围盒，用于避让。 */
  obstacles: Box[];
  laneIndex?: number;
}

/** 打回边走向：右出一小段 → 下到车道 → 左行 → 上到目标入口高度 → 右入。 */
export function buildRejectEdgePath(geo: RejectEdgeGeometry): string {
  const laneY = resolveLaneY(
    Math.min(geo.source.x, geo.target.x),
    Math.max(geo.source.x, geo.target.x),
    Math.max(geo.sourceBottom, geo.targetBottom),
    geo.obstacles,
    geo.laneIndex,
  );
  const sx = geo.source.x + GUTTER;
  // 目标左侧竖直段必须留在源点竖线左边，保证 U 形不被压扁
  const tx = Math.min(geo.target.x - GUTTER, sx - CORNER);
  return roundedPolyline([
    geo.source,
    { x: sx, y: geo.source.y },
    { x: sx, y: laneY },
    { x: tx, y: laneY },
    { x: tx, y: geo.target.y },
    geo.target,
  ]);
}
