-- 回滚事项级定时调度字段组。SQLite 3.35+ 支持 DROP COLUMN。

DROP INDEX IF EXISTS ix_sop_items_schedule_due;

ALTER TABLE sop_items DROP COLUMN schedule_skip_reason;
ALTER TABLE sop_items DROP COLUMN schedule_skip_at;
ALTER TABLE sop_items DROP COLUMN schedule_added_at;
ALTER TABLE sop_items DROP COLUMN schedule_owner;
ALTER TABLE sop_items DROP COLUMN schedule_success_count;
ALTER TABLE sop_items DROP COLUMN schedule_consecutive_fails;
ALTER TABLE sop_items DROP COLUMN schedule_next_run_at;
ALTER TABLE sop_items DROP COLUMN schedule_last_run_at;
ALTER TABLE sop_items DROP COLUMN schedule_once_at;
ALTER TABLE sop_items DROP COLUMN schedule_timezone;
ALTER TABLE sop_items DROP COLUMN schedule_cron;
ALTER TABLE sop_items DROP COLUMN schedule_interval_key;
ALTER TABLE sop_items DROP COLUMN schedule_mode;
ALTER TABLE sop_items DROP COLUMN schedule_status;
