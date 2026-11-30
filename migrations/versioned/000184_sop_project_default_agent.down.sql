-- 可逆：down 直接删列，已保存的默认智能体选择随之丢失，不影响智能体本身。
ALTER TABLE sop_projects DROP COLUMN IF EXISTS default_agent_id;
