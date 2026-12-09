-- Migration: 000090_workbench_template_text_backfill（PostgreSQL 000191 的 SQLite 对应实现）
-- Description: 从源文档回填存量模板的 text_content；其余由编辑器首次打开时懒回填。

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
