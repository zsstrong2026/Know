-- Migration: 000202_sop_trigger_task_and_action (down)

DROP TABLE IF EXISTS sop_connection_credentials;
DROP TABLE IF EXISTS sop_trigger_task_logs;
DROP TABLE IF EXISTS sop_trigger_tasks;

ALTER TABLE sop_node_runs DROP COLUMN IF EXISTS evidence;
