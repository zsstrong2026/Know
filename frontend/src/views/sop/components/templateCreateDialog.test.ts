import { test } from 'node:test';
import assert from 'node:assert/strict';
import { SOP_AI_PROMPT_EXAMPLES } from '../aiPromptExamples';

/**
 * 新建模板弹窗的流程形态骨架示例与「是否自动编排」判定。
 *
 * 判定规则：提示词非空才算用户填过，才触发自动编排。
 * 弹窗默认不预填提示词、不选中任何骨架示例，因此直接创建不会触发自动编排。
 */

/** 4 个流程形态骨架示例的 key（与 SopTemplateCreateDialog 的 examples 数组一致）。 */
const EXAMPLE_KEYS = ['single_step', 'review_loop', 'multi_step', 'iterative_loop'];

/** 各示例的提示词（这里用简化占位，真实文案在 i18n 的 sop.tpl.aiPromptExamples 下）。 */
const EXAMPLE_PROMPTS: Record<string, string> = {
  single_step: '请帮我设计一条单步生成流程：AI 产出交付物并校验',
  review_loop: '请帮我设计一条生成→人工确认→打回返工流程',
  multi_step: '请帮我设计一条多步串行→汇总报告流程',
  iterative_loop: '请帮我设计一条闭环迭代→不过返工直到过检流程',
};

/** 与组件内同口径：提示词非空即触发自动编排。 */
function shouldOrchestrate(prompt: string): boolean {
  return String(prompt || '').trim() !== '';
}

test('骨架示例覆盖四种流程形态', () => {
  assert.deepEqual(
    SOP_AI_PROMPT_EXAMPLES.map((item) => item.key),
    EXAMPLE_KEYS,
    '共享示例清单顺序与 4 种流程形态一致',
  );
  assert.equal(EXAMPLE_KEYS.length, 4);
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
