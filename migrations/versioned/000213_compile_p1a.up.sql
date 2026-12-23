-- P1-A：编译空间高置信度自动通过开关（默认关）与轻量 Skill 指令包记录。
ALTER TABLE compile_spaces ADD COLUMN IF NOT EXISTS auto_approve_enabled boolean NOT NULL DEFAULT false;
ALTER TABLE compile_spaces ADD COLUMN IF NOT EXISTS auto_approve_threshold numeric(5,4) NOT NULL DEFAULT 0.85;

CREATE TABLE IF NOT EXISTS compile_skills (
  id          varchar(36)  NOT NULL,
  tenant_id   bigint       NOT NULL,
  space_id    varchar(36)  NOT NULL,
  asset_id    varchar(36)  NOT NULL DEFAULT '',
  catalog_id  varchar(64)  NOT NULL DEFAULT '',
  name        varchar(255) NOT NULL,
  description text         NOT NULL DEFAULT '',
  archive     bytea        NOT NULL,
  created_by  varchar(64)  NOT NULL DEFAULT '',
  created_at  timestamptz  NOT NULL,
  updated_at  timestamptz  NOT NULL,
  PRIMARY KEY (id)
);

CREATE INDEX IF NOT EXISTS idx_compile_skills_space
  ON compile_skills (tenant_id, space_id);
