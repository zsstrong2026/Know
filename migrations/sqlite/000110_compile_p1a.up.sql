-- P1-A：编译空间自动通过开关与轻量 Skill 记录，口径见 versioned/000213_compile_p1a.up.sql。
ALTER TABLE compile_spaces ADD COLUMN auto_approve_enabled INTEGER NOT NULL DEFAULT 0;
ALTER TABLE compile_spaces ADD COLUMN auto_approve_threshold REAL NOT NULL DEFAULT 0.85;

CREATE TABLE IF NOT EXISTS compile_skills (
  id          VARCHAR(36)  NOT NULL PRIMARY KEY,
  tenant_id   INTEGER      NOT NULL,
  space_id    VARCHAR(36)  NOT NULL,
  asset_id    VARCHAR(36)  NOT NULL DEFAULT '',
  catalog_id  VARCHAR(64)  NOT NULL DEFAULT '',
  name        VARCHAR(255) NOT NULL,
  description TEXT         NOT NULL DEFAULT '',
  archive     BLOB         NOT NULL,
  created_by  VARCHAR(64)  NOT NULL DEFAULT '',
  created_at  DATETIME     NOT NULL,
  updated_at  DATETIME     NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_compile_skills_space
  ON compile_skills (tenant_id, space_id);
