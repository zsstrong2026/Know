-- P2-B：编译空间组织共享，口径见 versioned/000214_compile_p2b.up.sql。
CREATE TABLE IF NOT EXISTS compile_space_shares (
  id                VARCHAR(36) NOT NULL PRIMARY KEY,
  tenant_id         INTEGER     NOT NULL,
  space_id          VARCHAR(36) NOT NULL,
  organization_id   VARCHAR(36) NOT NULL,
  shared_by_user_id VARCHAR(64) NOT NULL DEFAULT '',
  permission        VARCHAR(32) NOT NULL DEFAULT 'viewer',
  created_at        DATETIME    NOT NULL,
  updated_at        DATETIME    NOT NULL,
  deleted_at        DATETIME
);

CREATE INDEX IF NOT EXISTS idx_compile_space_shares_space
  ON compile_space_shares (tenant_id, space_id);
CREATE INDEX IF NOT EXISTS idx_compile_space_shares_org
  ON compile_space_shares (organization_id);
