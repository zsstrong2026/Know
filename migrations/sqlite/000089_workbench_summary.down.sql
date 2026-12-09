DROP TABLE IF EXISTS workbench_summary_runs;
DROP TABLE IF EXISTS workbench_summary_plans;
-- SQLite 3.35+ 支持 DROP COLUMN；旧版本若失败可忽略（列留空不影响读写）。
ALTER TABLE workbench_templates DROP COLUMN text_content;
