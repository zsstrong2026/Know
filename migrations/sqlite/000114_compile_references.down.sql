-- 回滚编译资产引用字段。SQLite 3.35+ 支持 DROP COLUMN。

ALTER TABLE sop_projects DROP COLUMN compile_asset_ids;
