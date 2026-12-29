-- Migration: 000220_sop_item_context_isolated (down)

ALTER TABLE sop_runs DROP COLUMN IF EXISTS context_isolated;
ALTER TABLE sop_items DROP COLUMN IF EXISTS context_isolated;
