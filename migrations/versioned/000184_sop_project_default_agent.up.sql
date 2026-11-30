-- Migration: 000184_sop_project_default_agent
-- Description: SOP 项目记录「AI 拆解」默认智能体
--
-- 空串表示不再跟随某个具体智能体，而是使用空间默认对话模型（与改造前一致）。
-- 不建外键：智能体可被删除，项目上的引用保持悬空，读取时按可用清单回退。

ALTER TABLE sop_projects ADD COLUMN IF NOT EXISTS default_agent_id varchar(36) NOT NULL DEFAULT '';
