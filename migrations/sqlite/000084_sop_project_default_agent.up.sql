-- Migration: 000084_sop_project_default_agent（PostgreSQL 000184 的 SQLite 对应实现）
-- Description: SOP 项目记录「AI 拆解」默认智能体
--
-- 空串表示跟随空间默认对话模型（与改造前一致）。

ALTER TABLE sop_projects ADD COLUMN default_agent_id VARCHAR(36) NOT NULL DEFAULT '';
