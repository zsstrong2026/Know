-- SQLite 3.35+ 支持 DROP COLUMN。
DROP TABLE IF EXISTS compile_skills;
ALTER TABLE compile_spaces DROP COLUMN auto_approve_threshold;
ALTER TABLE compile_spaces DROP COLUMN auto_approve_enabled;
