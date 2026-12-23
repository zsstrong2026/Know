import test from 'node:test';
import assert from 'node:assert/strict';
import { buildLaneEdgePath } from './edgePath';

test('等高且无车道偏移时走直线', () => {
  const out = buildLaneEdgePath({ sourceX: 0, sourceY: 100, targetX: 300, targetY: 100 });
  assert.equal(out.path, 'M 0 100 L 300 100');
  assert.equal(out.labelX, 150);
  assert.equal(out.labelY, 100);
});

test('不同高度走正交折线，中线在两端中点', () => {
  const out = buildLaneEdgePath({ sourceX: 0, sourceY: 100, targetX: 300, targetY: 200 });
  assert.ok(out.path.includes('Q'));
  assert.equal(out.labelX, 150);
  assert.equal(out.labelY, 150);
});

test('车道偏移把中线与标签上下错开', () => {
  const up = buildLaneEdgePath({ sourceX: 0, sourceY: 100, targetX: 300, targetY: 100, offsetY: -14 });
  const down = buildLaneEdgePath({ sourceX: 0, sourceY: 100, targetX: 300, targetY: 100, offsetY: 14 });
  assert.equal(up.labelY, 86);
  assert.equal(down.labelY, 114);
  assert.notEqual(up.path, down.path);
});
