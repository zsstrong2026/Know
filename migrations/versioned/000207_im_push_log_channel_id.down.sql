-- Migration: 000207_im_push_log_channel_id (down)

ALTER TABLE im_push_log DROP COLUMN IF EXISTS channel_id;
