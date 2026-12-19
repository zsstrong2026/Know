-- Migration: 000203_sop_periodic_builtin_template
-- Description: 周期办公内置模板《周度项目巡检》（独立触发任务验收模板）
--
-- 该模板只用 script + action 节点（不依赖具体执行角色），可直接被触发任务绑定运行：
--   inspect（脚本生成巡检报告）→ archive（写入知识库，kb_id 取自运行输入）→ notify（通知负责人）。
-- 输入参数：scope/period/focus/kb_id；通知人留空时默认通知运行创建者（触发任务负责人）。

INSERT INTO sop_templates (id, tenant_id, project_id, name, description, status, version, published_revision_id, is_builtin, metric_category, definition, created_at, updated_at)
VALUES ('b0000000-0000-4000-8000-000000000003', 0, '', '周度项目巡检',
 '周期办公模板：按周生成巡检报告 → 归档到知识库 → 通知负责人。支持独立触发任务（定时/Webhook），无需绑定事项。',
 'published', 1, '', TRUE, '运维',
 '{"nodes":[
  {"id":"inspect","name":"生成巡检报告","type":"script","script":"set -e\nmkdir -p out\nscope=\"${SOP_INPUT_SCOPE:-全项目}\"\nperiod=\"${SOP_INPUT_PERIOD:-本周}\"\nfocus=\"${SOP_INPUT_FOCUS:-进度、风险与待办}\"\nreport=\"out/weekly-inspection.md\"\ncat > \"$report\" <<EOF\n# 周度项目巡检报告\n\n- 巡检范围：${scope}\n- 巡检周期：${period}\n- 巡检重点：${focus}\n\n## 巡检摘要\n本周巡检已按计划完成。请结合项目知识库与成员反馈，核对以下要点：\n1. 计划内任务完成情况与偏差原因；\n2. 阻塞项、风险与需要协调的资源；\n3. 下周优先事项与责任边界。\n\n## 后续行动\n- 对未完成项逐一确认原因与补救计划；\n- 将风险与待办同步给相关成员；\n- 需要人工判断的事项请在项目看板中更新状态。\nEOF\necho \"weekly inspection report generated: $report\"","artifact_outputs":[{"name":"周度巡检报告","path":"out/weekly-inspection.md","media_type":"text/markdown","required":true,"check":{"type":"exists"}}],"on_failure":"loop","max_attempts":3,"max_reworks":2,"loop_max_iterations":3,"carry_over":true,"timeout_minutes":10,"position":{"x":0,"y":0}},
  {"id":"archive","name":"归档到知识库","type":"action","action":{"type":"kb_ingest","kb_ingest":{"kb_id":"{{input.kb_id}}","title":"周度项目巡检报告 · {{input.period}}","file":"weekly-inspection.md"}},"on_failure":"loop","max_attempts":3,"max_reworks":2,"loop_max_iterations":3,"carry_over":true,"timeout_minutes":10,"position":{"x":280,"y":0}},
  {"id":"notify","name":"通知负责人","type":"action","action":{"type":"notify","notify":{"title":"周度项目巡检已完成","body":"巡检周期：{{input.period}}；巡检范围：{{input.scope}}；报告已归档到知识库。"}},"on_failure":"loop","max_attempts":3,"max_reworks":2,"loop_max_iterations":3,"carry_over":true,"timeout_minutes":5,"position":{"x":560,"y":0}}],
  "edges":[{"id":"e1","source":"inspect","target":"archive","when":"success"},{"id":"e2","source":"archive","target":"notify","when":"success"}],
  "input_schema":[],
  "input_params":[
    {"key":"scope","label":"巡检范围","type":"text","required":false,"default":"全项目","description":"如：销售部、华东区项目组"},
    {"key":"period","label":"巡检周期","type":"text","required":false,"default":"本周","description":"写入报告标题与通知，如：2026-W51"},
    {"key":"focus","label":"巡检重点","type":"text","required":false,"default":"进度、风险与待办","description":"报告摘要中提示的巡检关注点"},
    {"key":"kb_id","label":"归档知识库","type":"text","required":true,"description":"报告写入的目标知识库 ID（触发任务里选择）"}
  ],
  "on_success_item_status":""}',
 NOW(), NOW())
ON CONFLICT (id) DO NOTHING;
