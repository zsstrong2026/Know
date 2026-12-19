-- Migration: 000204_sop_retire_trigger_task
-- Description: 下线独立触发任务；改造内置模板《周度项目巡检》适配事项定时流程
--
-- 口径（与产品共识一致）：
--   - 事项是唯一自动化载体：定时/周期任务统一由「已跑通事项」加入事项定时清单；
--   - 独立触发任务实体与日志下线，删除两张表（历史运行与节点证据保留，来源仍为 trigger_task/webhook）；
--   - 保留 action 节点 / 连接凭据 / evidence / 模板 input_params 等通用自动化能力；
--   - 《周度项目巡检》去掉必填 kb_id（kb_ingest 改为 auto 自动解析事项/项目绑定知识库），
--     参数 scope/period/focus 全部可选带默认值，事项跑通一次即可加定时。

DROP TABLE IF EXISTS sop_trigger_task_logs;
DROP TABLE IF EXISTS sop_trigger_tasks;

UPDATE sop_templates
SET definition = '{"nodes":[
  {"id":"inspect","name":"生成巡检报告","type":"script","script":"set -e\nmkdir -p out\nscope=\"${SOP_INPUT_SCOPE:-全项目}\"\nperiod=\"${SOP_INPUT_PERIOD:-本周}\"\nfocus=\"${SOP_INPUT_FOCUS:-进度、风险与待办}\"\nreport=\"out/weekly-inspection.md\"\ncat > \"$report\" <<EOF\n# 周度项目巡检报告\n\n- 巡检范围：${scope}\n- 巡检周期：${period}\n- 巡检重点：${focus}\n\n## 巡检摘要\n本周巡检已按计划完成。请结合项目知识库与成员反馈，核对以下要点：\n1. 计划内任务完成情况与偏差原因；\n2. 阻塞项、风险与需要协调的资源；\n3. 下周优先事项与责任边界。\n\n## 后续行动\n- 对未完成项逐一确认原因与补救计划；\n- 将风险与待办同步给相关成员；\n- 需要人工判断的事项请在项目看板中更新状态。\nEOF\necho \"weekly inspection report generated: $report\"","artifact_outputs":[{"name":"周度巡检报告","path":"out/weekly-inspection.md","media_type":"text/markdown","required":true,"check":{"type":"exists"}}],"on_failure":"loop","max_attempts":3,"max_reworks":2,"loop_max_iterations":3,"carry_over":true,"timeout_minutes":10,"position":{"x":0,"y":0}},
  {"id":"archive","name":"归档到知识库","type":"action","action":{"type":"kb_ingest","kb_ingest":{"kb_id":"auto","title":"周度项目巡检报告 · {{input.period}}","file":"weekly-inspection.md"}},"on_failure":"loop","max_attempts":3,"max_reworks":2,"loop_max_iterations":3,"carry_over":true,"timeout_minutes":10,"position":{"x":280,"y":0}},
  {"id":"notify","name":"通知负责人","type":"action","action":{"type":"notify","notify":{"title":"周度项目巡检已完成","body":"巡检周期：{{input.period}}；巡检范围：{{input.scope}}；报告已归档到知识库。"}},"on_failure":"loop","max_attempts":3,"max_reworks":2,"loop_max_iterations":3,"carry_over":true,"timeout_minutes":5,"position":{"x":560,"y":0}}],
  "edges":[{"id":"e1","source":"inspect","target":"archive","when":"success"},{"id":"e2","source":"archive","target":"notify","when":"success"}],
  "input_schema":[],
  "input_params":[
    {"key":"scope","label":"巡检范围","type":"text","required":false,"default":"全项目","description":"如：销售部、华东区项目组"},
    {"key":"period","label":"巡检周期","type":"text","required":false,"default":"本周","description":"写入报告标题与通知，如：2026-W51"},
    {"key":"focus","label":"巡检重点","type":"text","required":false,"default":"进度、风险与待办","description":"报告摘要中提示的巡检关注点"}
  ],
  "on_success_item_status":""}',
    updated_at = NOW()
WHERE id = 'b0000000-0000-4000-8000-000000000003' AND is_builtin = TRUE;
