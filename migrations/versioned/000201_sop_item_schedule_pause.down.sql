-- Migration: 000201_sop_item_schedule_pause (down)

ALTER TABLE sop_items DROP COLUMN IF EXISTS schedule_pause_reason;
