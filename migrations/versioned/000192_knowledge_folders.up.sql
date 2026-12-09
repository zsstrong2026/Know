-- Migration: 000192_knowledge_folders
-- Description: 知识库显式文件夹。
--
-- 目录树原本完全由 knowledges.folder_path 派生，因此没有任何文档的文件夹
-- 无法存在。这张表保存用户手动创建的文件夹，目录树取「派生路径 ∪ 本表」
-- 的并集，使空文件夹也能展示、重命名和删除。

CREATE TABLE IF NOT EXISTS knowledge_folders (
  id                varchar(36) PRIMARY KEY,
  tenant_id         bigint        NOT NULL,
  knowledge_base_id varchar(36)   NOT NULL,
  path              varchar(1024) NOT NULL,
  created_at        timestamp with time zone NOT NULL DEFAULT now(),
  updated_at        timestamp with time zone NOT NULL DEFAULT now()
);

-- 同一知识库内同一路径只允许一条记录，重复创建由唯一约束兜底。
CREATE UNIQUE INDEX IF NOT EXISTS uk_knowledge_folders_path
  ON knowledge_folders (tenant_id, knowledge_base_id, path);
