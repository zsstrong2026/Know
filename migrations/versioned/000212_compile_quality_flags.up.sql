-- P1-0：编译实例质量标记（必填缺失、占位值、证据落地、业务语义等问题）。
ALTER TABLE compile_entities ADD COLUMN IF NOT EXISTS quality_flags jsonb NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE compile_relations ADD COLUMN IF NOT EXISTS quality_flags jsonb NOT NULL DEFAULT '[]'::jsonb;
