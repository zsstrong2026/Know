-- Migration: 000209_workbench_explicit_links
-- Description: 墨匣显式双链（一期）：链接分类/锚点/上下文列 + 条目派生标题索引
--
-- 口径（见 docs/superpowers/specs/2026-12-19-workbench-explicit-links-design.md）：
--   link_kind       explicit | mention；DEFAULT 'mention' 让存量提及行自动归类，无需数据迁移
--   anchor_type     explicit 专用：item | heading；提及行为 NULL
--   anchor_id       anchor_type='heading' 时为目标条目的标题块 ID
--   context_snippet explicit 专用：来源块上下文摘要（服务端按 rune 截断）
--   heading_index   workbench_items 派生列：JSON 数组 [{"id":"标题块ID","text":"标题文本"}]
--
-- source_block_id 复用既有列：explicit 填来源块 ID，mention 行为 NULL。

ALTER TABLE workbench_item_links
  ADD COLUMN IF NOT EXISTS link_kind varchar(16) NOT NULL DEFAULT 'mention',
  ADD COLUMN IF NOT EXISTS anchor_type varchar(16),
  ADD COLUMN IF NOT EXISTS anchor_id varchar(64),
  ADD COLUMN IF NOT EXISTS context_snippet varchar(512);

ALTER TABLE workbench_items
  ADD COLUMN IF NOT EXISTS heading_index text;
