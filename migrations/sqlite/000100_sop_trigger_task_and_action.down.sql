-- 回滚独立触发任务、连接凭据与节点证据列（SQLite 3.35+ 支持 DROP COLUMN）。

DROP TABLE IF EXISTS sop_connection_credentials;
DROP TABLE IF EXISTS sop_trigger_task_logs;
DROP TABLE IF EXISTS sop_trigger_tasks;

ALTER TABLE sop_node_runs DROP COLUMN evidence;
