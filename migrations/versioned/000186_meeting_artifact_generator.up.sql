-- 产物生成者：记录由哪个参会智能体产出，供聊天流内署名展示
ALTER TABLE meeting_artifacts ADD COLUMN agent_id VARCHAR(36) NOT NULL DEFAULT '';
ALTER TABLE meeting_artifacts ADD COLUMN agent_name VARCHAR(128) NOT NULL DEFAULT '';
