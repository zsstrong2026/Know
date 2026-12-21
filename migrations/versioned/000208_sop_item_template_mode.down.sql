-- Migration: 000208_sop_item_template_mode (down)

ALTER TABLE sop_items DROP COLUMN IF EXISTS template_mode;
