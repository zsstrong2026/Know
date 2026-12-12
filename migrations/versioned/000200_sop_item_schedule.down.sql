-- Migration: 000200_sop_item_schedule (down)
-- 回滚只删列与索引；不回滚 schedule_success_count 的统计口径（那是应用层逻辑）。

DROP INDEX IF EXISTS ix_sop_items_schedule_due;

ALTER TABLE sop_items DROP COLUMN IF EXISTS schedule_skip_reason;
ALTER TABLE sop_items DROP COLUMN IF EXISTS schedule_skip_at;
ALTER TABLE sop_items DROP COLUMN IF EXISTS schedule_added_at;
ALTER TABLE sop_items DROP COLUMN IF EXISTS schedule_owner;
ALTER TABLE sop_items DROP COLUMN IF EXISTS schedule_success_count;
ALTER TABLE sop_items DROP COLUMN IF EXISTS schedule_consecutive_fails;
ALTER TABLE sop_items DROP COLUMN IF EXISTS schedule_next_run_at;
ALTER TABLE sop_items DROP COLUMN IF EXISTS schedule_last_run_at;
ALTER TABLE sop_items DROP COLUMN IF EXISTS schedule_once_at;
ALTER TABLE sop_items DROP COLUMN IF EXISTS schedule_timezone;
ALTER TABLE sop_items DROP COLUMN IF EXISTS schedule_cron;
ALTER TABLE sop_items DROP COLUMN IF EXISTS schedule_interval_key;
ALTER TABLE sop_items DROP COLUMN IF EXISTS schedule_mode;
ALTER TABLE sop_items DROP COLUMN IF EXISTS schedule_status;
