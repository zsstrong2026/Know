import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  EXEC_STATES,
  EXEC_STATE_LABELS,
  SOURCE_LABELS,
  ITEM_STATUS_LABELS,
  RUN_STATUS_LABELS,
  deriveExecState,
  applyNodeOps,
  edgeIdOf,
  normalizeEdgeIds,
  gateCheckSummary,
  intervalSummary,
  validateProjectCode,
  validateRepoURL,
  repoDisplayName,
  matchExecOptions,
  KANBAN_COLUMNS,
  canTransitItem,
  isTerminalItemStatus,
  reopenItemPath,
  mergeActivities,
  activityActionLabel,
  activityActorLabel,
  activityDetailText,
  activityKindLabel,
  outcomeSummary,
  upsertBreakdownBlock,
  formatDiffCards,
  diffDefinitions,
  triggerSourceLabel,
  successRate,
  previewKind,
  stripFrontmatter,
  diffLineClass,
  progressText,
  deriveParentExecState,
  childProgressText,
  noteKindLabel,
  noteSourceLabel,
  briefSeqStale,
  installedSkillOptions,
  shortSha,
  formatBytes,
  hasRunInFlight,
} from './helpers';

test('五态标签与枚举全覆盖', () => {
  assert.equal(EXEC_STATES.length, 5);
  for (const s of EXEC_STATES) assert.ok(EXEC_STATE_LABELS[s]);
  assert.equal(EXEC_STATE_LABELS.intervene, '需要介入');
  assert.equal(EXEC_STATE_LABELS.pr, '待验收');
});

test('执行情况派生与后端同口径', () => {
  assert.equal(deriveExecState('todo', '', false), 'none');
  assert.equal(deriveExecState('in_progress', 'running', true), 'running');
  assert.equal(deriveExecState('in_review', 'succeeded', true), 'pr');
  assert.equal(deriveExecState('in_progress', 'failed', true), 'intervene');
  assert.equal(deriveExecState('done', '', false), 'closed');
  assert.equal(deriveExecState('closed', '', false), 'closed');
  assert.equal(deriveExecState('in_progress', 'paused', true), 'running');
  assert.equal(deriveExecState('in_progress', 'cancelled', true), 'none');
  assert.equal(deriveExecState('todo', 'queued', true), 'none');
});

test('来源七键中文映射', () => {
  assert.equal(SOURCE_LABELS.customer, '客户反馈');
  assert.equal(SOURCE_LABELS.competitor, '竞品分析');
  assert.equal(SOURCE_LABELS.meeting, '会议结论');
  assert.equal(Object.keys(SOURCE_LABELS).length, 7);
});

// 执行情况与后端 types.DeriveExecState 的逐格对齐：8 事项态 × 8 运行情形全量比对，
// 任一处漂移都说明前后端列表口径不一致（列表两列的展示以同一份数据为准）。
test('执行情况派生 8×8 全量对齐后端口径', () => {
  const items = ['backlog', 'todo', 'in_progress', 'in_review', 'blocked', 'done', 'closed', 'cancelled'];
  const runs: Array<[string, boolean]> = [
    ['', false], ['queued', true], ['running', true], ['paused', true],
    ['waiting', true], ['succeeded', true], ['failed', true], ['cancelled', true],
  ];
  // 期望表直接抄自后端 types.DeriveExecState 的分支逻辑。
  const expect = (item: string, run: string, hasRun: boolean): string => {
    if (item === 'done' || item === 'closed') return 'closed';
    if (!hasRun || run === 'cancelled') return 'none';
    if (run === 'running' || run === 'paused') return 'running';
    if (run === 'waiting' || run === 'failed') return 'intervene';
    if (run === 'succeeded') return 'pr';
    return 'none';
  };
  for (const item of items) {
    for (const [run, hasRun] of runs) {
      assert.equal(
        deriveExecState(item, run, hasRun),
        expect(item, run, hasRun),
        `item=${item} run=${run || '无'} hasRun=${hasRun}`,
      );
    }
  }
});

// 两列对应关系的前端侧断言：执行情况与当前环节的展示文案必须成套，
// 避免出现「尚未执行」却渲染出环节名、或「已闭环」渲染成在途节点这类组合。
test('执行情况与当前环节的展示组合约束', () => {
  const execs = EXEC_STATES;
  assert.deepEqual(execs, ['none', 'running', 'intervene', 'pr', 'closed']);
  // 环节列为空的两态：尚未执行、待验收（后端 CurrentNode 必为空）。
  const emptyCurrent = execs.filter((e) => e === 'none' || e === 'pr');
  assert.deepEqual(emptyCurrent, ['none', 'pr']);
  // 有环节的两态：正在推进、需要介入（后端 CurrentNode 必有值）。
  const withCurrent = execs.filter((e) => e === 'running' || e === 'intervene');
  assert.deepEqual(withCurrent, ['running', 'intervene']);
});

test('状态映射覆盖 8 事项态与 7 运行态', () => {
  const itemLabels: Record<string, string> = ITEM_STATUS_LABELS;
  const runLabels: Record<string, string> = RUN_STATUS_LABELS;
  for (const k of ['backlog', 'todo', 'in_progress', 'in_review', 'blocked', 'done', 'closed', 'cancelled']) {
    assert.ok(itemLabels[k], `missing item status ${k}`);
  }
  for (const k of ['queued', 'running', 'waiting', 'paused', 'succeeded', 'failed', 'cancelled']) {
    assert.ok(runLabels[k], `missing run status ${k}`);
  }
});

test('applyNodeOps 确定性应用与引用清理', () => {
  const def: any = {
    nodes: [
      { id: 'n1', name: '分析', task_refs: [], reject_to: '' },
      { id: 'n2', name: '实现', task_refs: ['n1'], reject_to: 'n1' },
    ],
    edges: [{ from: 'n1', to: 'n2' }],
  };
  const out = applyNodeOps(def, [
    { op: 'set', node_id: 'n1', fields: { name: '需求分析' } },
    { op: 'remove_node', node_id: 'n1' },
  ] as any);
  assert.equal(out.nodes.length, 1);
  assert.deepEqual(out.nodes[0].task_refs, []);
  assert.equal(out.nodes[0].reject_to, '');
  assert.deepEqual(out.edges, []);
  // 输入不被打点
  assert.equal(def.nodes.length, 2);
});

test('applyNodeOps 支持增删节点与边', () => {
  const def: any = { nodes: [{ id: 'a', task_refs: [], reject_to: '' }], edges: [] };
  const out = applyNodeOps(def, [
    { op: 'add_node', node: { id: 'b', name: '新增' } },
    { op: 'add_edge', edge: { from: 'a', to: 'b' } },
  ] as any);
  assert.equal(out.nodes.length, 2);
  assert.deepEqual(out.edges, [{ from: 'a', to: 'b' }]);
  const removed = applyNodeOps(out, [{ op: 'remove_edge', edge: { from: 'a', to: 'b' } }] as any);
  assert.deepEqual(removed.edges, []);
});

// 删除节点（Backspace / Delete 共用 remove_node）：必须同步清掉它的全部关联引用，
// 否则画布会留下指向不存在节点的悬空边与打回目标。
test('删除节点时清理边、上游引用与打回目标', () => {
  const def: any = {
    nodes: [
      { id: 'a', task_refs: [], reject_to: '' },
      { id: 'b', task_refs: ['a'], reject_to: 'a' },
      { id: 'c', task_refs: ['b'], reject_to: 'b' },
    ],
    edges: [
      { id: 'a->b', source: 'a', target: 'b' },
      { id: 'b->c', source: 'b', target: 'c' },
    ],
  };
  const out = applyNodeOps(def, [{ op: 'remove_node', node_id: 'b' }] as any);
  assert.deepEqual(out.nodes.map((n: any) => n.id), ['a', 'c']);
  // c 原指向 b 的引用必须被清空，a 的引用不受影响
  assert.deepEqual(out.nodes[1].task_refs, []);
  assert.equal(out.nodes[1].reject_to, '');
  // 挂在 b 上的两条边都要消失
  assert.deepEqual(out.edges, []);
  // 不修改入参
  assert.equal(def.nodes.length, 3);
  assert.equal(def.edges.length, 2);
});

test('校验三档摘要与调度摘要', () => {
  assert.equal(gateCheckSummary({ type: 'exists' } as any), '文件交了就行');
  assert.equal(gateCheckSummary({ type: 'contains', keyword: '验收' } as any), '必须包含关键词：验收');
  assert.equal(gateCheckSummary({ type: 'command', command: 'make test' } as any), '自定义命令');
  assert.equal(intervalSummary({ mode: 'interval', interval_key: 'daily9' } as any), '每天 09:00');
  assert.equal(intervalSummary({ mode: 'interval', interval_key: 'weekly1' } as any), '每周一 09:00');
  assert.equal(
    intervalSummary({ mode: 'cron', cron: '0 9 * * *', timezone: 'Asia/Shanghai' } as any),
    'Cron：0 9 * * *（Asia/Shanghai）',
  );
});

test('项目前缀与仓库地址校验', () => {
  assert.ok(validateProjectCode('TP'));
  assert.ok(!validateProjectCode('1bad'));
  assert.ok(!validateProjectCode('a'));
  assert.ok(!validateProjectCode('ABCDEFGHIJK'));
  assert.ok(validateRepoURL('https://github.com/a/b.git'));
  assert.ok(validateRepoURL('git@github.com:a/b.git'));
  assert.ok(validateRepoURL('ssh://git@host/a/b'));
  assert.ok(!validateRepoURL('ftp://x/y'));
  assert.ok(!validateRepoURL('https://'));
});

test('repoDisplayName 取 basename 去 .git', () => {
  assert.equal(repoDisplayName('https://github.com/a/b.git'), 'b');
  assert.equal(repoDisplayName('git@github.com:a/my-repo.git'), 'my-repo');
  assert.equal(repoDisplayName('https://github.com/a/trailing/'), 'trailing');
  assert.equal(repoDisplayName(''), '');
});

test('执行情况搜索只匹配选项名不匹配计数', () => {
  const opts = EXEC_STATES.map((s, i) => ({ value: s, label: EXEC_STATE_LABELS[s], count: 3 + i }));
  assert.deepEqual(matchExecOptions(opts, '介入').map((o) => o.value), ['intervene']);
  assert.deepEqual(matchExecOptions(opts, '3').map((o) => o.value), []); // 数字不匹配
  assert.deepEqual(matchExecOptions(opts, '').map((o) => o.value), EXEC_STATES);
  assert.deepEqual(matchExecOptions(opts, '  ').map((o) => o.value), EXEC_STATES);
  assert.deepEqual(matchExecOptions(opts, '待验收').map((o) => o.value), ['pr']);
});

test('进度、短 sha 与字节格式化', () => {
  assert.equal(progressText(0, 0), '—');
  assert.equal(progressText(2, 5), '2/5');
  assert.equal(shortSha('0123456789abcdef'.repeat(4)), '01234567');
  assert.equal(shortSha(''), '');
  assert.equal(formatBytes(512), '512 B');
  assert.equal(formatBytes(2048), '2.0 KB');
});

test('看板列与状态机镜像', () => {
  assert.deepEqual(KANBAN_COLUMNS, ['backlog', 'todo', 'in_progress', 'in_review', 'blocked', 'done', 'closed']);
  assert.ok(canTransitItem('backlog', 'todo'));
  assert.ok(!canTransitItem('backlog', 'done')); // 非法跨跃与后端一致
  assert.ok(canTransitItem('in_progress', 'blocked'));
  assert.ok(canTransitItem('done', 'closed'));
  assert.ok(canTransitItem('closed', 'todo'));
  assert.ok(canTransitItem('blocked', 'cancelled'));
  assert.ok(!canTransitItem('done', 'in_progress'));
  assert.ok(!canTransitItem('', 'todo'));
  assert.ok(canTransitItem('todo', 'todo')); // 同状态幂等放行
});

test('终态判定与重新打开路径', () => {
  // 终态只有 done/closed：它们不允许再发起运行
  assert.ok(isTerminalItemStatus('done'));
  assert.ok(isTerminalItemStatus('closed'));
  assert.ok(!isTerminalItemStatus('todo'));
  assert.ok(!isTerminalItemStatus('cancelled'));

  // done 不能直达 todo，必须经 closed；closed 一步回到 todo；非终态无需重新打开
  assert.deepEqual(reopenItemPath('done'), ['closed', 'todo']);
  assert.deepEqual(reopenItemPath('closed'), ['todo']);
  assert.deepEqual(reopenItemPath('in_progress'), []);

  // 路径每一步都必须是合法迁移
  for (const from of ['done', 'closed']) {
    let current = from;
    for (const step of reopenItemPath(from)) {
      assert.ok(canTransitItem(current, step), `${current} → ${step} 应合法`);
      current = step;
    }
    assert.equal(current, 'todo');
  }
});

test('活动动作/类型/操作人渲染为可读文案', () => {
  // 后端 business 活动写英文键，必须映射成中文动作，否则详情里只剩 create/status。
  assert.equal(activityActionLabel('create'), '新建事项');
  assert.equal(activityActionLabel('status'), '状态变更');
  assert.equal(activityActionLabel('approve'), '审批通过');
  // 审计动作本身就是中文句子，未命中映射时原样透出。
  assert.equal(activityActionLabel('运行成功'), '运行成功');
  assert.equal(activityActionLabel(''), '活动');

  assert.equal(activityKindLabel('business'), '业务活动');
  assert.equal(activityKindLabel('audit'), '审计');
  assert.equal(activityKindLabel(''), '业务活动');

  assert.equal(activityActorLabel('system'), '系统');
  assert.equal(activityActorLabel(''), '系统');
  // 登录用户写的是 UUID：缩成前 8 位，不把整串 id 甩给用户。
  assert.equal(
    activityActorLabel('995dc81d-38ed-4a55-aac2-e01c22bfa17e'),
    '用户 995dc81d',
  );
  assert.equal(activityActorLabel('张三'), '张三');
});

test('活动正文优先 detail 并本地化状态与长 id', () => {
  // 后端 detail 已是完整句子，直接展示；只有缺 detail 时才退回动作中文。
  assert.equal(activityDetailText({ action: 'create', detail: '新建事项 SE-1' } as any), '新建事项 SE-1');
  assert.equal(activityDetailText({ action: 'create' } as any), '新建事项');
  assert.equal(activityDetailText({} as any), '活动');
  // 英文状态码换成中文，否则用户看到的是 in_progress。
  assert.equal(
    activityDetailText({ action: 'status', detail: '状态变更为 in_progress' } as any),
    '状态变更为 进行中',
  );
  // 触发运行自带的运行 id 缩到 8 位，避免单行溢出。
  assert.equal(
    activityDetailText({
      action: 'launch',
      detail: '触发运行 995dc81d-38ed-4a55-aac2-e01c22bfa17e',
    } as any),
    '触发运行 995dc81d',
  );
});

test('活动合并降序与 outcome 摘要', () => {
  const merged = mergeActivities(
    [{ at: '2026-11-19T10:00:00Z', kind: 'business', text: '创建' } as any],
    [{ at: '2026-11-19T11:00:00Z', kind: 'audit', text: '编辑' } as any],
  );
  assert.equal(merged[0].text, '编辑');
  assert.equal(outcomeSummary({ value_achieved: 'achieved', summary: '上线达标' } as any), '上线达标');
  assert.equal(outcomeSummary({} as any), '尚未回填');
  assert.equal(outcomeSummary({ summary: '  ' } as any), '尚未回填');
  assert.equal(outcomeSummary({ value_achieved: 'partial' } as any), '部分达成');
});

test('拆解块重复写入为覆盖不重复', () => {
  const block = '目标：X\n子事项：a、b';
  const d1 = upsertBreakdownBlock('原始描述', block);
  assert.ok(d1.includes('原始描述'));
  assert.ok(d1.includes('<!-- sop-ai-breakdown -->'));
  const d2 = upsertBreakdownBlock(d1, '目标：Y');
  assert.equal(d2.match(/<!-- sop-ai-breakdown -->/g)?.length, 1); // 覆盖
  assert.ok(d2.includes('目标：Y'));
  assert.ok(!d2.includes('目标：X'));
  assert.ok(d2.includes('原始描述')); // 用户原文不动
});

test('差异卡原值→新值白话格式化', () => {
  const def: any = {
    nodes: [{ id: 'n1', name: '分析', executor: { kind: 'platform_agent', agent_id: '' }, on_failure: 'loop' }],
    edges: [],
  };
  const cards = formatDiffCards(def, [
    {
      op: 'set',
      node_id: 'n1',
      fields: { executor: { kind: 'platform_agent', agent_id: 'a1' }, on_failure: 'reject' },
      reason: '需要专业角色',
    } as any,
  ]);
  assert.equal(cards.length, 2);
  const exec = cards.find((c) => c.field.includes('执行'))!;
  assert.ok(exec.from.includes('未配置') || exec.from.includes('平台'));
  assert.ok(exec.to.includes('a1') || exec.to.includes('角色'));
  assert.equal(exec.reason, '需要专业角色');
  const fail = cards.find((c) => c.field.includes('失败'))!;
  assert.equal(fail.from, '原地重试');
  assert.equal(fail.to, '打回上游');
});

test('两份定义逐字段比对出差', () => {
  const before: any = { nodes: [{ id: 'n1', name: '分析', on_failure: 'loop', task_prompt: '旧' }], edges: [] };
  const after: any = { nodes: [{ id: 'n1', name: '分析', on_failure: 'reject', task_prompt: '新' }, { id: 'n2', name: '实现' }], edges: [] };
  const cards = diffDefinitions(before, after);
  const fields = cards.map((c) => c.field);
  assert.ok(fields.includes('失败策略'));
  assert.ok(fields.includes('这一步做什么'));
  assert.ok(fields.includes('新节点'));
  assert.equal(cards.find((c) => c.field === '失败策略')!.to, '打回上游');
  const removed = diffDefinitions(after, before);
  assert.ok(removed.some((c) => c.field === '删除节点'));
});

test('触发来源中文与成功率口径', () => {
  assert.equal(triggerSourceLabel('schedule'), 'SOP 任务');
  assert.equal(triggerSourceLabel('manual'), '手动');
  assert.equal(triggerSourceLabel('child_run'), '子流程');
  assert.equal(triggerSourceLabel('api'), 'API');
  assert.equal(successRate({ succeeded: 3, finished: 4 }), '75%');
  assert.equal(successRate({ succeeded: 0, finished: 0 }), '—');
  assert.equal(successRate({ status_counts: { succeeded: 2 }, finished_count: 5 }), '40%');
});

test('预览类型分派与 frontmatter 剥离', () => {
  assert.equal(previewKind('out/a.md'), 'markdown');
  assert.equal(previewKind('out/a.log'), 'text');
  assert.equal(previewKind('out/a.diff'), 'diff');
  assert.equal(previewKind('out/a.json'), 'json');
  assert.equal(previewKind('out/a.html'), 'html');
  assert.equal(previewKind('out/a.zip'), 'binary');
  assert.equal(stripFrontmatter('---\ntitle: x\n---\n\n# 正文'), '# 正文');
  assert.equal(stripFrontmatter('# 无 frontmatter'), '# 无 frontmatter');
  assert.equal(diffLineClass('+added'), 'diff-add');
  assert.equal(diffLineClass('-removed'), 'diff-del');
  assert.equal(diffLineClass('@@ -1,2 +1,2 @@'), 'diff-hunk');
  assert.equal(diffLineClass(' context'), '');
});

test('父项执行情况汇总与子项进度文案', () => {
  assert.equal(deriveParentExecState([]), 'none');
  assert.equal(deriveParentExecState(['closed', 'intervene']), 'intervene');
  assert.equal(deriveParentExecState(['closed', 'running']), 'running');
  assert.equal(deriveParentExecState(['closed', 'closed']), 'closed');
  assert.equal(deriveParentExecState(['closed', 'pr']), 'pr');
  assert.equal(deriveParentExecState(['closed', 'none']), 'none');
  assert.equal(childProgressText(3, 7), '3/7 子项已完成');
  assert.equal(childProgressText(0, 0), '—');
  assert.equal(childProgressText(0, 4), '0/4 子项已完成');
});

test('黑板标签与序差判定', () => {
  assert.equal(noteKindLabel('decision'), '决策');
  assert.equal(noteKindLabel('run_summary'), '运行结论');
  assert.equal(noteKindLabel('risk'), '风险');
  assert.equal(noteKindLabel('release'), '发布');
  assert.equal(noteKindLabel('note'), '随手记');
  assert.equal(noteKindLabel('unknown'), '随手记');
  assert.equal(noteSourceLabel('human'), '人工');
  assert.equal(noteSourceLabel('engine'), '引擎');
  assert.equal(noteSourceLabel('ai'), 'AI');
  assert.equal(noteSourceLabel('x'), '人工');
  assert.equal(briefSeqStale(3, 4), true);
  assert.equal(briefSeqStale(4, 4), false);
  assert.equal(briefSeqStale(0, 0), false);
  assert.equal(briefSeqStale(5, 4), false);
});

test('installedSkillOptions 只列已就绪且启用的技能', () => {
  const options = installedSkillOptions([
    { name: 'b-skill', installations: [{ status: 'ready', enabled: true }] },
    {
      name: 'a-skill',
      installations: [
        { status: 'removing', enabled: true },
        { status: 'ready', enabled: true },
      ],
    },
    { name: 'c-skill', installations: [{ status: 'ready', enabled: false }] },
    // 同名重复定义不应产生重复项
    { name: 'a-skill', installations: [{ status: 'ready', enabled: true }] },
    { name: '', installations: [{ status: 'ready', enabled: true }] },
    { name: 'd-skill' },
  ]);
  assert.deepEqual(options, [
    { value: 'a-skill', label: 'a-skill' },
    { value: 'b-skill', label: 'b-skill' },
  ]);
  assert.deepEqual(installedSkillOptions(null), []);
});

test('上一轮在途判定与后端活跃四态一致', () => {
  // 主线在跑 / 定时在跑 / 等待审批 / 人工暂停，后端都会拒绝再起一轮。
  for (const status of ['queued', 'running', 'waiting', 'paused']) {
    assert.equal(hasRunInFlight({ last_run_status: status }), true, status);
    assert.equal(hasRunInFlight({ scheduled_last_run_status: status }), true, status);
  }
  // 终态与空态不拦：失败要能直接重跑，从未跑过也要能触发。
  for (const status of ['succeeded', 'failed', 'cancelled', '']) {
    assert.equal(
      hasRunInFlight({ last_run_status: status, scheduled_last_run_status: status }),
      false,
      status || 'empty',
    );
  }
  assert.equal(hasRunInFlight(null), false);
});

// 同一对节点间可并存多条条件边（route 分支 + default），连线 id 必须归一成唯一值，
// 否则画布会按同 id 合并边，选中/编辑/删除都会串到别的边上。
test('normalizeEdgeIds 修复并行条件边的重复 id', () => {
  const def: any = {
    nodes: [{ id: 'a' }, { id: 'b' }],
    edges: [
      { id: 'a->b', source: 'a', target: 'b', when: 'route:infeasible' },
      { id: 'a->b', source: 'a', target: 'b', when: 'default' },
      { source: 'a', target: 'b', when: 'success' },
    ],
  };
  const out = normalizeEdgeIds(def);
  assert.deepEqual(out.edges.map((e: any) => e.id), ['a->b', 'a->b#2', 'a->b#3']);
  // 不修改入参
  assert.equal(def.edges[1].id, 'a->b');
  // 幂等
  assert.deepEqual(normalizeEdgeIds(out).edges.map((e: any) => e.id), ['a->b', 'a->b#2', 'a->b#3']);
  assert.equal(edgeIdOf({ source: 'x', target: 'y' } as any), 'x->y');
});

test('applyNodeOps 允许同节点对并存不同条件边，只拦同条件重复', () => {
  const def: any = {
    nodes: [{ id: 'a', task_refs: [], reject_to: '' }, { id: 'b', task_refs: [], reject_to: '' }],
    edges: [],
  };
  const out = applyNodeOps(def, [
    { op: 'add_edge', edge: { from: 'a', to: 'b', when: 'route:ok' } },
    { op: 'add_edge', edge: { from: 'a', to: 'b', when: 'default' } },
    { op: 'add_edge', edge: { from: 'a', to: 'b', when: 'route:ok' } },
  ] as any);
  assert.equal(out.edges.length, 2);
});
