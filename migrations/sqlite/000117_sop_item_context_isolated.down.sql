-- 回滚独立事项开关与运行快照列。SQLite 3.35+ 支持 DROP COLUMN。

ALTER TABLE sop_runs DROP COLUMN context_isolated;
ALTER TABLE sop_items DROP COLUMN context_isolated;
