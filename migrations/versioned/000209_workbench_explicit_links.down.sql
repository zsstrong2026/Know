-- Migration: 000209_workbench_explicit_links (down)

ALTER TABLE workbench_items DROP COLUMN IF EXISTS heading_index;
ALTER TABLE workbench_item_links
  DROP COLUMN IF EXISTS context_snippet,
  DROP COLUMN IF EXISTS anchor_id,
  DROP COLUMN IF EXISTS anchor_type,
  DROP COLUMN IF EXISTS link_kind;
