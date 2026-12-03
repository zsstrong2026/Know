import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  appendLine,
  eventToLine,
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

test('JSONL 历史日志解析：JSON 行走事件，非 JSON 行按日志保留', () => {
  const raw = [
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
});

test('nextLineId 在最大值基础上递增，trimLines 保留尾部', () => {
  const lines = [makeLine({ id: 5 }), makeLine({ id: 9 })];
  assert.equal(nextLineId(lines), 10);
  const trimmed = trimLines(lines, 1);
  assert.equal(trimmed.length, 1);
  assert.equal(trimmed[0].id, 9);
});
