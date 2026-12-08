import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  appendLine,
  eventToLine,
  mergeLines,
  nextLineId,
  parseLogLines,
  trimLines,
  type StreamLine,
} from './streamLines';

function makeLine(partial: Partial<StreamLine>): StreamLine {
  return { id: 1, nodeId: 'n1', kind: 'text', text: '', ...partial };
}

test('连续 text_delta 合并成一行', () => {
  const lines: StreamLine[] = [];
  appendLine(lines, makeLine({ id: 1, text: '你好' }));
  appendLine(lines, makeLine({ id: 2, text: '，世界' }));
  assert.equal(lines.length, 1);
  assert.equal(lines[0].text, '你好，世界');
});

test('不同节点或不同类型不合并', () => {
  const lines: StreamLine[] = [];
  appendLine(lines, makeLine({ id: 1, nodeId: 'n1', text: 'A' }));
  appendLine(lines, makeLine({ id: 2, nodeId: 'n2', text: 'B' }));
  appendLine(lines, makeLine({ id: 3, nodeId: 'n2', kind: 'log', text: 'C' }));
  assert.equal(lines.length, 3);
});

test('tool_call 保留工具名与截断后的入参', () => {
  const line = eventToLine(
    { type: 'tool_call', tool_name: 'search', payload: { q: 'x'.repeat(1000) }, node_id: 'n3' },
    '',
    7,
  );
  assert.ok(line);
  assert.equal(line!.kind, 'tool');
  assert.equal(line!.toolName, 'search');
  assert.equal(line!.nodeId, 'n3');
  assert.ok((line!.payload || '').endsWith('…'));
});

test('node_status 等非展示事件返回 null', () => {
  assert.equal(eventToLine({ type: 'node_status', payload: {} }, 'n1', 1), null);
  assert.equal(eventToLine({ type: 'unknown' }, 'n1', 1), null);
});

test('JSONL 历史日志解析：JSON 行走事件，会话元信息与非 JSON 行按规则处理', () => {
  const raw = [
    JSON.stringify({ type: 'session', payload: { session_id: 's1' } }),
    JSON.stringify({ type: 'text_delta', text: '第一段' }),
    JSON.stringify({ type: 'text_delta', text: '续写' }),
    JSON.stringify({ type: 'tool_call', tool_name: 'read_file', payload: { path: 'a.md' } }),
    'plain log line',
    '{"broken": ',
  ].join('\n');
  const lines = parseLogLines(raw, 'n9');
  assert.equal(lines.length, 4);
  assert.equal(lines[0].kind, 'text');
  assert.equal(lines[0].text, '第一段续写');
  assert.equal(lines[1].kind, 'tool');
  assert.equal(lines[1].toolName, 'read_file');
  assert.equal(lines[2].kind, 'log');
  assert.equal(lines[3].kind, 'log');
  assert.ok(lines.every((line) => line.nodeId === 'n9'));
  // session 元信息不渲染为日志行
  assert.ok(lines.every((line) => !line.text.includes('session_id')));
});

test('nextLineId 在最大值基础上递增，trimLines 保留尾部', () => {
  const lines = [makeLine({ id: 5 }), makeLine({ id: 9 })];
  assert.equal(nextLineId(lines), 10);
  const trimmed = trimLines(lines, 1);
  assert.equal(trimmed.length, 1);
  assert.equal(trimmed[0].id, 9);
});

test('连续同工具调用折叠成一行并计数，入参保留最新一帧', () => {
  const lines: StreamLine[] = [];
  for (let i = 1; i <= 50; i += 1) {
    appendLine(
      lines,
      makeLine({ id: i, kind: 'tool', toolName: 'write_sandbox_file', payload: `第${i}行` }),
    );
  }
  assert.equal(lines.length, 1);
  assert.equal(lines[0].repeat, 50);
  assert.equal(lines[0].payload, '第50行');
});

test('工具名不同则不折叠', () => {
  const lines: StreamLine[] = [];
  appendLine(lines, makeLine({ id: 1, kind: 'tool', toolName: 'read_document' }));
  appendLine(lines, makeLine({ id: 2, kind: 'tool', toolName: 'write_sandbox_file' }));
  assert.equal(lines.length, 2);
});

test('result 与已流式展示的正文完全一致时不重复成行', () => {
  const merged = mergeLines([
    makeLine({ id: 1, kind: 'text', text: '结论：' }),
    makeLine({ id: 2, kind: 'text', text: '可以提交' }),
    makeLine({ id: 3, kind: 'result', text: '结论：可以提交' }),
  ]);
  assert.equal(merged.length, 1);
  assert.equal(merged[0].kind, 'text');
});

test('未流式输出时 result 仍展示', () => {
  const merged = mergeLines([makeLine({ id: 1, kind: 'result', text: '完成' })]);
  assert.equal(merged.length, 1);
  assert.equal(merged[0].kind, 'result');
});

test('纯空白正文碎片不单独成行，并入上一段时保留空白', () => {
  const merged = mergeLines([
    makeLine({ id: 1, kind: 'text', text: '   ' }),
    makeLine({ id: 2, kind: 'text', text: '结论' }),
    makeLine({ id: 3, kind: 'text', text: '\n' }),
    makeLine({ id: 4, kind: 'text', text: '可行' }),
    makeLine({ id: 5, kind: 'result', text: '  ' }),
  ]);
  assert.equal(merged.length, 1);
  assert.equal(merged[0].text, '结论\n可行');
});
