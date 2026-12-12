-- 事项级定时调度字段组。SQLite 的 ADD COLUMN 不支持 IF NOT EXISTS，迁移只跑一次。
-- 口径见 versioned/000200_sop_item_schedule.up.sql。

ALTER TABLE sop_items ADD COLUMN schedule_status varchar(16) NOT NULL DEFAULT '';
ALTER TABLE sop_items ADD COLUMN schedule_mode varchar(16) NOT NULL DEFAULT '';
ALTER TABLE sop_items ADD COLUMN schedule_interval_key varchar(16) NOT NULL DEFAULT '';
ALTER TABLE sop_items ADD COLUMN schedule_cron varchar(100) NOT NULL DEFAULT '';
ALTER TABLE sop_items ADD COLUMN schedule_timezone varchar(64) NOT NULL DEFAULT 'Asia/Shanghai';
ALTER TABLE sop_items ADD COLUMN schedule_once_at DATETIME;
ALTER TABLE sop_items ADD COLUMN schedule_last_run_at DATETIME;
ALTER TABLE sop_items ADD COLUMN schedule_next_run_at DATETIME;
ALTER TABLE sop_items ADD COLUMN schedule_consecutive_fails INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sop_items ADD COLUMN schedule_success_count BIGINT NOT NULL DEFAULT 0;
ALTER TABLE sop_items ADD COLUMN schedule_owner varchar(200) NOT NULL DEFAULT '';
ALTER TABLE sop_items ADD COLUMN schedule_added_at DATETIME;
-- 跳过留痕：重叠不补跑、事项闭环自动暂停只记最近一次，不落 run 记录。
ALTER TABLE sop_items ADD COLUMN schedule_skip_at DATETIME;
ALTER TABLE sop_items ADD COLUMN schedule_skip_reason varchar(32) NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS ix_sop_items_schedule_due
    ON sop_items(schedule_status, schedule_next_run_at);
