-- Migration: 000191_workbench_template_text_backfill
-- Description: 回填存量模板的 text_content。
--
-- 只能覆盖「从文档另存为模板」的行：模板快照就是源文档快照，
-- 直接复制 workbench_items.text_content 即可，无需解析 Y.Doc。
-- 其余由客户端快照创建的模板没有服务端可读的文本，
-- 由模板编辑器首次打开时自动投影并回写（懒回填）。

UPDATE workbench_templates
SET text_content = (
  SELECT workbench_items.text_content
  FROM workbench_items
  WHERE workbench_items.id = workbench_templates.source_item_id
)
WHERE text_content = ''
  AND source_item_id IS NOT NULL
  AND EXISTS (
    SELECT 1
    FROM workbench_items
    WHERE workbench_items.id = workbench_templates.source_item_id
      AND workbench_items.text_content <> ''
  );
