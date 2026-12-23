-- P2-B：编译空间组织共享（跨工作区只读已发布资产）。
CREATE TABLE IF NOT EXISTS compile_space_shares (
  id                varchar(36)  NOT NULL,
  tenant_id         bigint       NOT NULL,
  space_id          varchar(36)  NOT NULL,
  organization_id   varchar(36)  NOT NULL,
  shared_by_user_id varchar(64)  NOT NULL DEFAULT '',
  permission        varchar(32)  NOT NULL DEFAULT 'viewer',
  created_at        timestamptz  NOT NULL,
  updated_at        timestamptz  NOT NULL,
  deleted_at        timestamptz,
  PRIMARY KEY (id)
);

CREATE INDEX IF NOT EXISTS idx_compile_space_shares_space
  ON compile_space_shares (tenant_id, space_id);
CREATE INDEX IF NOT EXISTS idx_compile_space_shares_org
  ON compile_space_shares (organization_id);
