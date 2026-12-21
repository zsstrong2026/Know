// 新建模板与 AI 编排示例弹窗共用的 4 个流程形态骨架示例（按流程形态而非行业划分）。
export const SOP_AI_PROMPT_EXAMPLES = [
  { key: 'single_step', labelKey: 'sop.tpl.aiExampleSingleStep', promptKey: 'sop.tpl.aiPromptExamples.single_step' },
  { key: 'review_loop', labelKey: 'sop.tpl.aiExampleReviewLoop', promptKey: 'sop.tpl.aiPromptExamples.review_loop' },
  { key: 'multi_step', labelKey: 'sop.tpl.aiExampleMultiStep', promptKey: 'sop.tpl.aiPromptExamples.multi_step' },
  { key: 'iterative_loop', labelKey: 'sop.tpl.aiExampleIterativeLoop', promptKey: 'sop.tpl.aiPromptExamples.iterative_loop' },
] as const;

export type SopAiPromptExampleKey = (typeof SOP_AI_PROMPT_EXAMPLES)[number]['key'];
