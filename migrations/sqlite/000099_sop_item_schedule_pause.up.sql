-- 定时事项的暂停原因。口径见 versioned/000201_sop_item_schedule_pause.up.sql。

ALTER TABLE sop_items ADD COLUMN schedule_pause_reason varchar(32) NOT NULL DEFAULT '';
