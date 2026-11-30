-- 可逆：down 直接删列，已保存的默认智能体选择随之丢失。
ALTER TABLE sop_projects DROP COLUMN default_agent_id;
