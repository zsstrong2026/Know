import { test } from 'node:test';
import assert from 'node:assert/strict';
import { topoLayers, autoLayout, settleAiPositions, stripCycleEdges, isCollapsedLayout } from './layout';

test('拓扑分层上游恒在左', () => {
  const def: any = { nodes: [{ id: 'c' }, { id: 'a' }, { id: 'b' }], edges: [{ source: 'a', target: 'b' }, { source: 'b', target: 'c' }] };
  assert.deepEqual(topoLayers(def), [['a'], ['b'], ['c']]);
  const out = autoLayout(def);
  const x = (id: string) => out.nodes.find((n: any) => n.id === id)!.position.x;
  assert.ok(x('a') < x('b') && x('b') < x('c'));
  assert.equal(x('b') - x('a'), 280);
});

test('同层行距与环检测', () => {
  const def: any = { nodes: [{ id: 'a' }, { id: 'b' }, { id: 'c' }], edges: [{ source: 'a', target: 'c' }, { source: 'b', target: 'c' }] };
  const out = autoLayout(def);
  const ys = out.nodes
    .filter((n: any) => n.id !== 'c')
    .map((n: any) => n.position.y)
    .sort((p: number, q: number) => p - q);
  assert.ok(ys[1] - ys[0] >= 110);
  assert.throws(
    () => topoLayers({ nodes: [{ id: 'a' }, { id: 'b' }], edges: [{ source: 'a', target: 'b' }, { source: 'b', target: 'a' }] } as any),
    /环/,
  );
});

test('孤立节点单独成层且不改入参', () => {
  const def: any = { nodes: [{ id: 'a', position: { x: 5, y: 5 } }, { id: 'z' }], edges: [] };
  const out = autoLayout(def);
  assert.equal(out.nodes.length, 2);
  assert.notEqual(out, def);
  assert.deepEqual(def.nodes[0].position, { x: 5, y: 5 });
});

test('AI 草稿全零坐标时整份自动排版', () => {
  const def: any = {
    nodes: [
      { id: 'a', position: { x: 0, y: 0 } },
      { id: 'b', position: { x: 0, y: 0 } },
      { id: 'c', position: { x: 0, y: 0 } },
    ],
    edges: [{ source: 'a', target: 'b' }, { source: 'b', target: 'c' }],
  };
  const out = settleAiPositions(def, null);
  const pos = (id: string) => out.nodes.find((n: any) => n.id === id)!.position;
  assert.ok(pos('a').x < pos('b').x && pos('b').x < pos('c').x, '全零坐标应被排成一行不重叠');
});

test('AI 草稿带返工环依赖时仍自动排版且不重叠', () => {
  const def: any = {
    nodes: [
      { id: 'a', position: { x: 0, y: 0 } },
      { id: 'b', position: { x: 0, y: 0 } },
      { id: 'c', position: { x: 0, y: 0 } },
    ],
    edges: [
      { source: 'a', target: 'b' },
      { source: 'b', target: 'c' },
      { source: 'c', target: 'a' },
    ],
  };
  const out = settleAiPositions(def, null);
  const pos = (id: string) => out.nodes.find((n: any) => n.id === id)!.position;
  assert.ok(pos('a').x < pos('b').x && pos('b').x < pos('c').x, '有环也应分层排列而不是全部叠在原点');
  const keys = new Set(out.nodes.map((n: any) => `${n.position.x},${n.position.y}`));
  assert.equal(keys.size, 3, '排版后每个节点坐标应互不相同');
});

test('多环 / 双向边 / 自环草稿都能分层且坐标唯一', () => {
  const cases: Array<{ name: string; edges: Array<{ source: string; target: string }> }> = [
    { name: '双向边', edges: [{ source: 'a', target: 'b' }, { source: 'b', target: 'a' }] },
    {
      name: '多环',
      edges: [
        { source: 'a', target: 'b' },
        { source: 'b', target: 'c' },
        { source: 'c', target: 'a' },
        { source: 'c', target: 'd' },
        { source: 'd', target: 'b' },
      ],
    },
    { name: '自环', edges: [{ source: 'a', target: 'a' }, { source: 'a', target: 'b' }] },
  ];
  for (const item of cases) {
    const def: any = {
      nodes: ['a', 'b', 'c', 'd'].map((id) => ({ id, position: { x: 0, y: 0 } })),
      edges: item.edges,
    };
    const out = autoLayout(def);
    const keys = new Set(out.nodes.map((n: any) => `${n.position.x},${n.position.y}`));
    assert.equal(keys.size, 4, `${item.name}：排版后节点坐标应互不相同`);
  }
});

test('模型只给个别节点零散坐标（未全同）也整份自动排版', () => {
  // 复现线上草稿：多数节点 (0,0)，个别节点带极小偏移（如 0.625,-1.875），仍应整体排版
  const def: any = {
    nodes: [
      { id: 'a', position: { x: 0, y: 0 } },
      { id: 'b', position: { x: 0, y: 0 } },
      { id: 'c', position: { x: 0.625, y: -1.875 } },
    ],
    edges: [{ source: 'a', target: 'b' }, { source: 'b', target: 'c' }],
  };
  const out = settleAiPositions(def, null);
  const pos = (id: string) => out.nodes.find((n: any) => n.id === id)!.position;
  assert.ok(pos('a').x < pos('b').x && pos('b').x < pos('c').x, '零散坐标也应重排开');
});

test('清理 AI 草稿成环回边并保留主干链路', () => {
  const def: any = {
    nodes: ['a', 'b', 'c'].map((id) => ({ id, position: { x: 0, y: 0 } })),
    edges: [
      { id: 'a->b', source: 'a', target: 'b' },
      { id: 'b->c', source: 'b', target: 'c' },
      { id: 'c->a', source: 'c', target: 'a' },
    ],
  };
  const { definition, removed } = stripCycleEdges(def);
  assert.deepEqual(removed, [{ source: 'c', target: 'a' }], '应移除造成环的回边');
  assert.deepEqual(
    definition.edges.map((e: any) => e.id).sort(),
    ['a->b', 'b->c'],
    '主干链路保留',
  );
  assert.equal(def.edges.length, 3, '不修改入参');
});

test('识别历史遗留的叠成一团布局', () => {
  const collapsed: any = {
    nodes: [
      { id: 'a', position: { x: 0, y: 0 } },
      { id: 'b', position: { x: 0, y: 0 } },
      { id: 'c', position: { x: 0.625, y: -1.875 } },
    ],
    edges: [],
  };
  const spread: any = {
    nodes: [
      { id: 'a', position: { x: 0, y: 0 } },
      { id: 'b', position: { x: 280, y: 0 } },
    ],
    edges: [],
  };
  assert.equal(isCollapsedLayout(collapsed), true);
  assert.equal(isCollapsedLayout(spread), false);
});

test('增量草稿只给新增节点挪位，已有卡片位置不动', () => {
  const prev: any = { nodes: [{ id: 'a', position: { x: 100, y: 80 } }], edges: [] };
  const next: any = {
    nodes: [
      { id: 'a', position: { x: 100, y: 80 } },
      { id: 'b', position: { x: 0, y: 0 } },
      { id: 'c', position: { x: 0, y: 0 } },
    ],
    edges: [],
  };
  const out = settleAiPositions(next, prev);
  const pos = (id: string) => out.nodes.find((n: any) => n.id === id)!.position;
  assert.deepEqual(pos('a'), { x: 100, y: 80 });
  assert.notEqual(pos('b').x, pos('c').x, '两个新增节点不能落在同一格');
  assert.ok(pos('b').x > 100 && pos('c').x > 100, '新节点排在已占用区域右侧');
});
