-- SQLite 3.35+ 支持 DROP COLUMN。
ALTER TABLE compile_relations DROP COLUMN quality_flags;
ALTER TABLE compile_entities DROP COLUMN quality_flags;
