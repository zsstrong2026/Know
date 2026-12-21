-- 墨匣显式双链（一期）：链接分类/锚点/上下文列 + 条目派生标题索引。
-- 口径见 versioned/000209_workbench_explicit_links.up.sql。

ALTER TABLE workbench_item_links ADD COLUMN link_kind VARCHAR(16) NOT NULL DEFAULT 'mention';
ALTER TABLE workbench_item_links ADD COLUMN anchor_type VARCHAR(16);
ALTER TABLE workbench_item_links ADD COLUMN anchor_id VARCHAR(64);
ALTER TABLE workbench_item_links ADD COLUMN context_snippet VARCHAR(512);
ALTER TABLE workbench_items ADD COLUMN heading_index TEXT;
