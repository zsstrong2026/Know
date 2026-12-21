-- 回滚显式双链新增列。SQLite 3.35+ 支持 DROP COLUMN。

ALTER TABLE workbench_items DROP COLUMN heading_index;
ALTER TABLE workbench_item_links DROP COLUMN context_snippet;
ALTER TABLE workbench_item_links DROP COLUMN anchor_id;
ALTER TABLE workbench_item_links DROP COLUMN anchor_type;
ALTER TABLE workbench_item_links DROP COLUMN link_kind;
