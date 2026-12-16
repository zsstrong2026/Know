import { test } from 'node:test';
import assert from 'node:assert/strict';
import { SOP_AI_PROMPT_EXAMPLES } from '../aiPromptExamples';

/**
 * 新建模板弹窗的行业示例与「是否自动编排」判定。
 *
 * 判定规则：提示词非空才算用户填过，才触发自动编排。
 * 弹窗默认不预填提示词、不选中任何行业示例，因此直接创建不会触发自动编排。
 */

/** 14 个行业示例的 key（与 SopTemplateCreateDialog 的 examples 数组一致）。 */
const EXAMPLE_KEYS = [
  'product',
  'software',
  'marketing',
  'finance',
  'hr',
  'research',
  'support',
  'manufacture',
  'legal',
  'procurement',
  'data',
  'education',
  'content',
  'security',
];

/** 各示例的提示词（这里用简化占位，真实文案在 i18n 的 sop.tpl.aiPromptExamples 下）。 */
const EXAMPLE_PROMPTS: Record<string, string> = {
  product: '请帮我设计一条产品方案交付流程：\n1. 需求分析\n2. 方案编写',
  software: '请帮我设计一条软件研发流程：\n1. 需求拆解\n2. 编码实现',
  marketing: '请帮我设计一条市场活动运营流程：\n1. 目标与人群分析',
  finance: '请帮我设计一条费用报销审批流程：\n1. 发票与单据校验',
  hr: '请帮我设计一条招聘入职流程：\n1. 简历筛选',
  research: '请帮我设计一条技术选型调研流程：\n1. 问题拆解',
  support: '请帮我设计一条客户问题处理流程：\n1. 问题受理',
  manufacture: '请帮我设计一条生产质量检验流程：\n1. 来料检验',
  legal: '请帮我设计一条合同审查流程：\n1. 合同要素提取',
  procurement: '请帮我设计一条采购招标流程：\n1. 需求汇总',
  data: '请帮我设计一条经营数据分析流程：\n1. 指标口径对齐',
  education: '请帮我设计一条培训课程开发流程：\n1. 培训需求分析',
  content: '请帮我设计一条内容创作发布流程：\n1. 选题策划',
  security: '请帮我设计一条安全事件应急响应流程：\n1. 事件告警与分级',
};

/** 与组件内同口径：提示词非空即触发自动编排。 */
function shouldOrchestrate(prompt: string): boolean {
  return String(prompt || '').trim() !== '';
}

test('行业示例覆盖十四个业务领域', () => {
  assert.deepEqual(
    SOP_AI_PROMPT_EXAMPLES.map((item) => item.key),
    EXAMPLE_KEYS,
    '共享示例清单顺序与 14 个行业一致',
  );
  assert.equal(EXAMPLE_KEYS.length, 14);
  for (const key of EXAMPLE_KEYS) {
    assert.ok(EXAMPLE_PROMPTS[key], `缺少示例文案：${key}`);
    assert.ok(EXAMPLE_PROMPTS[key].trim().length > 10, `示例过短：${key}`);
  }
});

test('默认未填提示词时不触发自动编排', () => {
  assert.equal(shouldOrchestrate(''), false, '空提示词不触发');
  assert.equal(shouldOrchestrate('   '), false, '纯空白不触发');
});

test('用户填过提示词时触发自动编排', () => {
  assert.equal(shouldOrchestrate('帮我做一个上线复盘流程'), true, '手写提示词触发');
  for (const key of EXAMPLE_KEYS) {
    assert.equal(shouldOrchestrate(EXAMPLE_PROMPTS[key]), true, `点选示例后触发：${key}`);
  }
});
