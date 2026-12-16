// 新建模板与 AI 编排示例弹窗共用的 14 个行业提示词示例。
export const SOP_AI_PROMPT_EXAMPLES = [
  { key: 'product', labelKey: 'sop.tpl.aiExampleProduct', promptKey: 'sop.tpl.aiPromptExamples.product' },
  { key: 'software', labelKey: 'sop.tpl.aiExampleSoftware', promptKey: 'sop.tpl.aiPromptExamples.software' },
  { key: 'marketing', labelKey: 'sop.tpl.aiExampleMarketing', promptKey: 'sop.tpl.aiPromptExamples.marketing' },
  { key: 'finance', labelKey: 'sop.tpl.aiExampleFinance', promptKey: 'sop.tpl.aiPromptExamples.finance' },
  { key: 'hr', labelKey: 'sop.tpl.aiExampleHr', promptKey: 'sop.tpl.aiPromptExamples.hr' },
  { key: 'research', labelKey: 'sop.tpl.aiExampleResearch', promptKey: 'sop.tpl.aiPromptExamples.research' },
  { key: 'support', labelKey: 'sop.tpl.aiExampleSupport', promptKey: 'sop.tpl.aiPromptExamples.support' },
  { key: 'manufacture', labelKey: 'sop.tpl.aiExampleManufacture', promptKey: 'sop.tpl.aiPromptExamples.manufacture' },
  { key: 'legal', labelKey: 'sop.tpl.aiExampleLegal', promptKey: 'sop.tpl.aiPromptExamples.legal' },
  { key: 'procurement', labelKey: 'sop.tpl.aiExampleProcurement', promptKey: 'sop.tpl.aiPromptExamples.procurement' },
  { key: 'data', labelKey: 'sop.tpl.aiExampleData', promptKey: 'sop.tpl.aiPromptExamples.data' },
  { key: 'education', labelKey: 'sop.tpl.aiExampleEducation', promptKey: 'sop.tpl.aiPromptExamples.education' },
  { key: 'content', labelKey: 'sop.tpl.aiExampleContent', promptKey: 'sop.tpl.aiPromptExamples.content' },
  { key: 'security', labelKey: 'sop.tpl.aiExampleSecurity', promptKey: 'sop.tpl.aiPromptExamples.security' },
] as const;

export type SopAiPromptExampleKey = (typeof SOP_AI_PROMPT_EXAMPLES)[number]['key'];
