-- 回滚事项模板方式字段。SQLite 3.35+ 支持 DROP COLUMN。

ALTER TABLE sop_items DROP COLUMN template_mode;
