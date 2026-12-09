-- 知识库显式文件夹（SQLite / lite 模式）。
--
-- 对应 migrations/versioned/000192_knowledge_folders.up.sql。
-- 目录树 = 由 knowledges.folder_path 派生的路径 ∪ 本表记录的文件夹。

CREATE TABLE IF NOT EXISTS knowledge_folders (
  id                TEXT PRIMARY KEY,
  tenant_id         INTEGER NOT NULL,
  knowledge_base_id TEXT NOT NULL,
  path              TEXT NOT NULL,
  created_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_knowledge_folders_path
  ON knowledge_folders (tenant_id, knowledge_base_id, path);
