-- 事项模板方式三态（custom / default / none），口径见 versioned/000208_sop_item_template_mode.up.sql。

ALTER TABLE sop_items ADD COLUMN template_mode varchar(16) NOT NULL DEFAULT 'default';
UPDATE sop_items SET template_mode = 'custom' WHERE template_id IS NOT NULL AND template_id <> '';
