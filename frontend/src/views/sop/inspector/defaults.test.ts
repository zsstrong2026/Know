import { test } from 'node:test';
import assert from 'node:assert/strict';
import { defaultArtifactPath, inspectorDefaults, rejectCandidates, failureHelpText } from './defaults';

test('新节点默认值与 spec §16.15 一致', () => {
  const n = inspectorDefaults('agent');
  // 技能默认全不选中：空数组，而非 null（null 会被后端解释为「角色全部技能」）
  assert.deepEqual(n.skills, []);
  assert.deepEqual(n.mcp, ['know-kb']);
  assert.equal(n.carry_over, true);
  assert.equal(n.max_attempts, 3);
  assert.equal(n.loop_max_iterations, 20);
  assert.equal(n.on_failure, 'loop');
  assert.equal(n.executor.kind, 'platform_agent');
  assert.equal(n.web_search_enabled, false);
  assert.equal(inspectorDefaults('script').executor.kind, 'script');
  assert.equal(inspectorDefaults('agent').artifact_outputs.length, 0);
  assert.equal(inspectorDefaults('agent').timeout_minutes, 60);
});

test('节点类型定义决定默认配置面', () => {
  // 人工关口不挂执行器、不设置失败策略（通过/打回/终止由确认人当场决定）
  const approval = inspectorDefaults('approval');
  assert.equal(approval.executor.kind, '');
  assert.equal(approval.on_failure, '');
  assert.deepEqual(approval.mcp, []);

  // 子流程由引擎编排，同样不挂执行器
  const sop = inspectorDefaults('sop');
  assert.equal(sop.executor.kind, '');
  assert.deepEqual(sop.mcp, []);

  // 脚本不需要知识库 MCP
  assert.deepEqual(inspectorDefaults('script').mcp, []);

  // 预览构建：走脚本执行器，默认声明入口页为必需产物
  const preview = inspectorDefaults('preview');
  assert.equal(preview.executor.kind, 'script');
  assert.deepEqual(preview.mcp, []);
  assert.equal(preview.preview_entry, 'out/index.html');
  assert.equal(preview.artifact_outputs.length, 1);
  assert.equal(preview.artifact_outputs[0].path, 'out/index.html');
  assert.equal(preview.artifact_outputs[0].required, true);
});

test('交付物路径默认落在 out/ 下且重名自动加序号', () => {
  assert.equal(defaultArtifactPath('分析报告'), 'out/分析报告.md');
  assert.equal(defaultArtifactPath('分析报告', 'text/markdown', ['out/分析报告.md']), 'out/分析报告-2.md');
  // 名称里的空白与路径分隔符会被安全化
  assert.equal(defaultArtifactPath(' a/b '), 'out/a-b.md');
  // 未填名称时回落到通用文件名
  assert.equal(defaultArtifactPath(''), 'out/artifact.md');
});

test('扩展名由格式决定，改名不再残留旧扩展名', () => {
  assert.equal(defaultArtifactPath('数据集', 'application/json'), 'out/数据集.json');
  assert.equal(defaultArtifactPath('表格', 'text/csv'), 'out/表格.csv');
  assert.equal(defaultArtifactPath('页面', 'text/html'), 'out/页面.html');
  // 名称里带扩展名时先剥掉再按格式追加，避免 out/x.md.json
  assert.equal(defaultArtifactPath('分析报告.md', 'application/json'), 'out/分析报告.json');
  // 同格式不同名不冲突；同格式同名才加序号
  assert.equal(defaultArtifactPath('A', 'application/json', ['out/B.json']), 'out/A.json');
});

test('新节点默认带空验收标准，预览入口不参与 AI 校验', () => {
  assert.deepEqual(inspectorDefaults('agent').acceptance_criteria, []);
  const preview = inspectorDefaults('preview');
  assert.equal(preview.artifact_outputs[0].judge, false);
});

test('打回候选=上游祖先且文案随策略切换', () => {
  const def: any = {
    nodes: [{ id: 'a' }, { id: 'b' }, { id: 'c' }],
    edges: [{ source: 'a', target: 'b' }, { source: 'b', target: 'c' }],
  };
  assert.deepEqual(rejectCandidates(def, 'c').map((n: any) => n.id), ['a', 'b']);
  assert.deepEqual(rejectCandidates(def, 'a').map((n: any) => n.id), []);
  assert.notEqual(failureHelpText('loop'), failureHelpText('reject'));
  assert.ok(failureHelpText('human').includes('人'));
  assert.notEqual(failureHelpText('fail'), failureHelpText('loop'));
});
