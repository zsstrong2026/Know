-- Migration: 000208_sop_item_template_mode
-- Description: 事项模板方式三态（custom / default / none）
--
-- 口径：
--   custom  指定了模板（template_id 必填）
--   default 跟随项目默认模板（template_id 为空）
--   none    不挂模板（手动事项，不可触发 SOP；template_id 为空）
--
-- 存量兼容：template_id 非空 → custom；为空 → default（保持旧行为：触发回落项目默认）。

ALTER TABLE sop_items ADD COLUMN IF NOT EXISTS template_mode varchar(16) NOT NULL DEFAULT 'default';
UPDATE sop_items SET template_mode = 'custom' WHERE template_id IS NOT NULL AND template_id <> '';
