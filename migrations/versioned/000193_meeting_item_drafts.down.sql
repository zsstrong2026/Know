DROP TABLE IF EXISTS meeting_item_drafts;
ALTER TABLE meeting_rooms DROP COLUMN IF EXISTS source_id;
ALTER TABLE meeting_rooms DROP COLUMN IF EXISTS source_kind;
