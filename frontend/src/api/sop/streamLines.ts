// 运行事件行模型：SSE 实时流与节点 JSONL 历史日志共用同一套归一化逻辑。
// 纯函数、不依赖 @/ 别名，便于 node:test 直接加载。
//
// 为什么要聚合：执行器按 token 吐 text_delta，一条回复可能上千条事件；
// 逐条渲染既卡又难读，因此同节点连续的 text_delta 合并成一行。

export type StreamLineKind =
  | 'text'
  | 'tool'
  | 'tool_result'
  | 'result'
  | 'error'
  | 'log'
  | 'system';

export interface StreamLine {
  /** 渲染 key：单调递增，保证 v-for 稳定。 */
  id: number;
  nodeId: string;
  kind: StreamLineKind;
  text: string;
  toolName?: string;
  /** 工具入参（已序列化为字符串，超长截断）。 */
  payload?: string;
  at?: string;
}

/** 后端 executor.StreamEvent 的前端形状。 */
export interface RawStreamEvent {
  type?: string;
  text?: string;
  tool_name?: string;
  payload?: unknown;
  node_id?: string;
  at?: string;
  [key: string]: unknown;
}

const MAX_PAYLOAD_CHARS = 400;

function stringifyPayload(payload: unknown): string {
  if (payload === null || payload === undefined) return '';
  if (typeof payload === 'string') return payload;
  try {
    return JSON.stringify(payload);
  } catch {
    return '';
  }
}

function clip(text: string, limit = MAX_PAYLOAD_CHARS): string {
  return text.length > limit ? `${text.slice(0, limit)}…` : text;
}

/** 把一条执行器事件转成列表行；node_status / 未知类型返回 null（由调用方另行处理）。 */
export function eventToLine(
  ev: RawStreamEvent,
  fallbackNodeId: string,
  nextId: number,
): StreamLine | null {
  const nodeId = String(ev.node_id || fallbackNodeId || '');
  const base = { id: nextId, nodeId, at: ev.at };
  switch (ev.type) {
    case 'text_delta':
      return { ...base, kind: 'text', text: String(ev.text || '') };
    case 'tool_call':
      return {
        ...base,
        kind: 'tool',
        text: '',
        toolName: String(ev.tool_name || ''),
        payload: clip(stringifyPayload(ev.payload)),
      };
    case 'tool_result':
      return {
        ...base,
        kind: 'tool_result',
        text: clip(String(ev.text || '')),
        toolName: String(ev.tool_name || ''),
      };
    case 'result':
      return { ...base, kind: 'result', text: String(ev.text || '') };
    case 'error':
      return { ...base, kind: 'error', text: String(ev.text || '') };
    default:
      return null;
  }
}

/**
 * 追加一行，必要时与上一行合并：
 * - 同节点、同为 text 且都来自实时 delta → 拼接（流式输出读起来才连贯）；
 * - log 行不参与聚合（每行是独立日志）。
 */
export function appendLine(lines: StreamLine[], line: StreamLine): StreamLine {
  const last = lines[lines.length - 1];
  if (
    last &&
    last.kind === 'text' &&
    line.kind === 'text' &&
    last.nodeId === line.nodeId
  ) {
    last.text += line.text;
    return last;
  }
  lines.push(line);
  return line;
}

/**
 * 解析节点历史日志（JSONL）：**每个事件一条行、不合并**。
 * 不合并是为了能按「第几条事件」与实时流对齐去重（见运行详情页的补齐逻辑）；
 * 展示前再调 mergeLines 合并连续正文。
 */
export function parseLogEvents(raw: string, nodeId: string, startId = 1): StreamLine[] {
  const out: StreamLine[] = [];
  let next = startId;
  for (const row of String(raw || '').split('\n')) {
    const text = row.trim();
    if (!text) continue;
    let parsed: RawStreamEvent | null = null;
    if (text.startsWith('{')) {
      try {
        parsed = JSON.parse(text) as RawStreamEvent;
      } catch {
        parsed = null;
      }
    }
    const line = parsed ? eventToLine(parsed, nodeId, next) : null;
    next += 1;
    if (line) {
      out.push(line);
      continue;
    }
    // 非 JSON 或 node_status 等非展示事件：按纯日志行保留
    out.push({ id: next, nodeId, kind: 'log', text: clip(text, 1000) });
  }
  return out;
}

/** 把连续的同节点正文合并成一行（历史回放与实时流共用相同的展示口径）。 */
export function mergeLines(lines: StreamLine[]): StreamLine[] {
  const out: StreamLine[] = [];
  for (const line of lines) appendLine(out, { ...line });
  return out;
}

/** 历史日志直接出「合并后」的行（事件 tab 与单测用）。 */
export function parseLogLines(raw: string, nodeId: string, startId = 1): StreamLine[] {
  return mergeLines(parseLogEvents(raw, nodeId, startId));
}

/** 更新行 id 起点：批量插入历史后继续追加实时事件时避免 key 冲突。 */
export function nextLineId(lines: StreamLine[]): number {
  return lines.reduce((max, line) => Math.max(max, line.id), 0) + 1;
}

/** 行数裁剪：长时间运行的输出保留末尾 N 行，避免内存与渲染压力。 */
export function trimLines(lines: StreamLine[], limit = 800): StreamLine[] {
  return lines.length > limit ? lines.slice(lines.length - limit) : lines;
}
