-- Migration: 000116_insight_self_versions（PostgreSQL 000219 的 SQLite 对应实现）
-- 类型映射：timestamptz→DATETIME、jsonb→TEXT、bigint→INTEGER。

ALTER TABLE insight_self ADD COLUMN version_seq INTEGER NOT NULL DEFAULT 0;
ALTER TABLE insight_self_messages ADD COLUMN version_id VARCHAR(36) NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_insight_self_messages_version
  ON insight_self_messages (tenant_id, owner_id, version_id, created_at);

CREATE TABLE IF NOT EXISTS insight_self_versions (
  id           VARCHAR(36) PRIMARY KEY,
  tenant_id    INTEGER     NOT NULL,
  owner_id     VARCHAR(36) NOT NULL,
  version_no   INTEGER     NOT NULL,
  content_json TEXT,
  meta_json    TEXT,
  model_id     VARCHAR(64) NOT NULL DEFAULT '',
  created_at   DATETIME    NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_insight_self_versions_owner_no
  ON insight_self_versions (tenant_id, owner_id, version_no);
CREATE INDEX IF NOT EXISTS idx_insight_self_versions_owner
  ON insight_self_versions (tenant_id, owner_id, version_no DESC);

CREATE TABLE IF NOT EXISTS insight_self_change (
  id            VARCHAR(36) PRIMARY KEY,
  tenant_id     INTEGER     NOT NULL,
  owner_id      VARCHAR(36) NOT NULL,
  status        VARCHAR(24) NOT NULL DEFAULT 'idle',
  content_json  TEXT,
  model_id      VARCHAR(64) NOT NULL DEFAULT '',
  versions_json TEXT,
  error         TEXT        NOT NULL DEFAULT '',
  created_at    DATETIME    NOT NULL,
  updated_at    DATETIME    NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_insight_self_change_owner
  ON insight_self_change (tenant_id, owner_id);

CREATE TABLE IF NOT EXISTS insight_self_change_messages (
  id         VARCHAR(36) PRIMARY KEY,
  tenant_id  INTEGER     NOT NULL,
  owner_id   VARCHAR(36) NOT NULL,
  role       VARCHAR(16) NOT NULL,
  content    TEXT        NOT NULL DEFAULT '',
  created_at DATETIME    NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_insight_self_change_messages_thread
  ON insight_self_change_messages (tenant_id, owner_id, created_at);
