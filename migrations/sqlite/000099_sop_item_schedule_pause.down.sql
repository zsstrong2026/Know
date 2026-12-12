-- 回滚定时事项的暂停原因。SQLite 3.35+ 支持 DROP COLUMN。

ALTER TABLE sop_items DROP COLUMN schedule_pause_reason;
