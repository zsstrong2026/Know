-- 编译资产引用（SQLite / lite 模式）。
--
-- 对应 migrations/versioned/000217_compile_references.up.sql。
-- 说明：SQLite 迁移链不创建 meeting_rooms（会议室完整能力仅标准版 PG 路径），
-- 因此这里只给 sop_projects 加列，避免全量 SQLite 迁移中断。

ALTER TABLE sop_projects ADD COLUMN compile_asset_ids JSON NOT NULL DEFAULT '[]';
