import { test } from 'node:test';
import assert from 'node:assert/strict';
import { buildRejectEdgePath, resolveLaneY, roundedPolyline } from './backEdgePath';

test('折线拐角倒圆且去掉重合点', () => {
  const d = roundedPolyline([
    { x: 0, y: 0 },
    { x: 0, y: 0 },
    { x: 100, y: 0 },
    { x: 100, y: 80 },
  ]);
  assert.ok(d.startsWith('M 0,0'));
  assert.ok(d.includes('Q 100,0'));
  assert.ok(d.endsWith('L 100,80'));
});

test('车道默认落在两卡底部之下并随序号下移', () => {
  const base = Math.max(100 + 150, 100 + 150);
  assert.equal(resolveLaneY(0, 300, base, []), base + 24);
  assert.equal(resolveLaneY(0, 300, base, [], 2), base + 24 + 32);
});

test('车道被下方节点挡住时下移到节点之下', () => {
  const blocker = { x: 0, y: 180, width: 300, height: 150 };
  const lane = resolveLaneY(0, 300, 150 + 150, [blocker]);
  assert.ok(lane > blocker.y + blocker.height, `车道 ${lane} 应在遮挡节点下方`);
});

test('打回边从源卡右侧下探、沿车道回到目标左侧入口', () => {
  const d = buildRejectEdgePath({
    source: { x: 300, y: 160 },
    target: { x: 100, y: 100 },
    sourceBottom: 180,
    targetBottom: 175,
    obstacles: [],
  });
  // 源点 → 右侧沟槽 → 车道 → 目标左侧沟槽 → 目标入口
  const laneY = 180 + 24;
  assert.ok(d.includes(`M 300,160`), d);
  assert.ok(d.includes(`324,`) && d.includes(`${laneY}`), d);
  assert.ok(d.endsWith('L 100,100'), d);
});
