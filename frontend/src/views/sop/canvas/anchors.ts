// 端口注册表：节点卡挂载时登记真实 DOM，边据此按实测圆心绘制。
export type PortKind = 'in' | 'success' | 'reject';

const registry = new Map<string, HTMLElement>();

function key(nodeId: string, kind: PortKind): string {
  return `${nodeId}:${kind}`;
}

export const portRegistry = {
  register(nodeId: string, kind: PortKind, el: HTMLElement): void {
    registry.set(key(nodeId, kind), el);
  },
  unregister(nodeId: string, kind: PortKind): void {
    registry.delete(key(nodeId, kind));
  },
  get(nodeId: string, kind: PortKind): HTMLElement | undefined {
    return registry.get(key(nodeId, kind));
  },
  clear(): void {
    registry.clear();
  },
};

export interface Point {
  x: number;
  y: number;
}

export interface Viewport {
  x: number;
  y: number;
  zoom: number;
}

/**
 * 由端口 DOM 实测圆心换算成画布坐标：
 * 先减容器 rect（屏幕→容器局部），再除以 zoom 并减平移（局部→画布）。
 */
export function computeEdgeAnchors(
  flowEl: HTMLElement,
  from: { nodeId: string; kind: PortKind },
  to: { nodeId: string; kind: PortKind },
  viewport: Viewport,
): { source: Point; target: Point } | null {
  const fromEl = portRegistry.get(from.nodeId, from.kind);
  const toEl = portRegistry.get(to.nodeId, to.kind);
  if (!fromEl || !toEl) return null;

  const base = flowEl.getBoundingClientRect();
  const zoom = viewport.zoom || 1;
  const toPoint = (el: HTMLElement): Point => {
    const rect = el.getBoundingClientRect();
    return {
      x: (rect.left + rect.width / 2 - base.left) / zoom - viewport.x,
      y: (rect.top + rect.height / 2 - base.top) / zoom - viewport.y,
    };
  };
  return { source: toPoint(fromEl), target: toPoint(toEl) };
}

export interface Rect {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface MiniBox {
  minX: number;
  minY: number;
  width: number;
  height: number;
}

/** 视口（平移 + 缩放）换算成画布坐标下的可见矩形，供小地图画视口框。 */
export function viewportToRect(viewport: Viewport, width: number, height: number): Rect {
  const zoom = viewport.zoom || 1;
  return {
    x: -viewport.x / zoom,
    y: -viewport.y / zoom,
    width: width / zoom,
    height: height / zoom,
  };
}

/** 两个矩形取并集：小地图内容 = 节点范围 ∪ 当前视口。 */
export function unionRect(a: Rect, b: Rect): Rect {
  const x = Math.min(a.x, b.x);
  const y = Math.min(a.y, b.y);
  return {
    x,
    y,
    width: Math.max(a.x + a.width, b.x + b.width) - x,
    height: Math.max(a.y + a.height, b.y + b.height) - y,
  };
}

/**
 * 小地图归一化：内容矩形按比例补边，再按面板宽高比扩成同一比例。
 * 这样缩略图能铺满面板（不再被压成一条细线），内容也保持居中。
 */
export function minimapTransform(content: Rect, aspect: number, paddingRatio = 0.06): MiniBox {
  const padding = Math.max(content.width, content.height) * paddingRatio;
  const paddedW = Math.max(content.width, 1) + padding * 2;
  const paddedH = Math.max(content.height, 1) + padding * 2;
  const width = paddedW / paddedH < aspect ? paddedH * aspect : paddedW;
  const height = width / aspect;
  return {
    minX: content.x + content.width / 2 - width / 2,
    minY: content.y + content.height / 2 - height / 2,
    width,
    height,
  };
}

/** 画布坐标 → 小地图 viewBox 坐标（同一坐标系，直接可用）。 */
export function canvasToMinimap(point: Point, box: MiniBox): Point {
  return { x: point.x - box.minX, y: point.y - box.minY };
}
