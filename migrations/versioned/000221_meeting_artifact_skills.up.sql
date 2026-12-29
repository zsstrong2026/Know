-- 会议产物本次启用的技能白名单（JSON 数组；NULL 兼容历史产物）
ALTER TABLE meeting_artifacts ADD COLUMN skill_names JSONB;
