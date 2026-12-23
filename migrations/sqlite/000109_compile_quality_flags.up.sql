-- P1-0：编译实例质量标记，口径见 versioned/000212_compile_quality_flags.up.sql。
ALTER TABLE compile_entities ADD COLUMN quality_flags TEXT NOT NULL DEFAULT '[]';
ALTER TABLE compile_relations ADD COLUMN quality_flags TEXT NOT NULL DEFAULT '[]';
