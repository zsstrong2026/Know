-- Migration: 000217_compile_references (down)

ALTER TABLE meeting_rooms DROP COLUMN IF EXISTS compile_asset_ids;
ALTER TABLE sop_projects DROP COLUMN IF EXISTS compile_asset_ids;
