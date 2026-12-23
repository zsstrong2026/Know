-- 知识编译 P0（本体语义最小闭环）：与 versioned/000211_compile 同口径。
-- SQLite 以 TEXT 存 JSON 与时间，REAL 存置信度。

CREATE TABLE IF NOT EXISTS compile_spaces (
  id               VARCHAR(36)  NOT NULL PRIMARY KEY,
  tenant_id        INTEGER      NOT NULL,
  name             VARCHAR(255) NOT NULL,
  description      TEXT         NOT NULL DEFAULT '',
  visibility       VARCHAR(16)  NOT NULL DEFAULT 'workspace',
  default_model_id VARCHAR(64)  NOT NULL DEFAULT '',
  created_by       VARCHAR(64)  NOT NULL DEFAULT '',
  created_at       DATETIME     NOT NULL,
  updated_at       DATETIME     NOT NULL,
  deleted_at       DATETIME
);

CREATE INDEX IF NOT EXISTS idx_compile_spaces_tenant
  ON compile_spaces (tenant_id, deleted_at);
CREATE INDEX IF NOT EXISTS idx_compile_spaces_visibility
  ON compile_spaces (tenant_id, visibility);

CREATE TABLE IF NOT EXISTS compile_sources (
  id             VARCHAR(36) NOT NULL PRIMARY KEY,
  tenant_id      INTEGER     NOT NULL,
  space_id       VARCHAR(36) NOT NULL,
  mode           VARCHAR(16) NOT NULL DEFAULT 'once',
  kb_id          VARCHAR(36) NOT NULL,
  scope_type     VARCHAR(16) NOT NULL,
  scope_ids      TEXT        NOT NULL DEFAULT '[]',
  last_synced_at DATETIME,
  watermark      TEXT        NOT NULL DEFAULT '{}',
  status         VARCHAR(16) NOT NULL DEFAULT 'active',
  created_at     DATETIME    NOT NULL,
  updated_at     DATETIME    NOT NULL,
  deleted_at     DATETIME
);

CREATE INDEX IF NOT EXISTS idx_compile_sources_space
  ON compile_sources (tenant_id, space_id, deleted_at);
CREATE INDEX IF NOT EXISTS idx_compile_sources_kb
  ON compile_sources (tenant_id, kb_id);

CREATE TABLE IF NOT EXISTS compile_runs (
  id              VARCHAR(36) NOT NULL PRIMARY KEY,
  tenant_id       INTEGER     NOT NULL,
  space_id        VARCHAR(36) NOT NULL,
  type            VARCHAR(16) NOT NULL,
  template        VARCHAR(32) NOT NULL DEFAULT 'ontology',
  prompt          TEXT        NOT NULL DEFAULT '',
  input_schema    TEXT,
  source_snapshot TEXT,
  target_asset_id VARCHAR(36) NOT NULL DEFAULT '',
  model_id        VARCHAR(64) NOT NULL DEFAULT '',
  status          VARCHAR(16) NOT NULL DEFAULT 'queued',
  progress        TEXT        NOT NULL DEFAULT '{}',
  error           TEXT        NOT NULL DEFAULT '',
  created_by      VARCHAR(64) NOT NULL DEFAULT '',
  started_at      DATETIME,
  finished_at     DATETIME,
  created_at      DATETIME    NOT NULL,
  updated_at      DATETIME    NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_compile_runs_space
  ON compile_runs (tenant_id, space_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_compile_runs_status
  ON compile_runs (tenant_id, status);

CREATE TABLE IF NOT EXISTS compile_assets (
  id              VARCHAR(36)  NOT NULL PRIMARY KEY,
  tenant_id       INTEGER      NOT NULL,
  space_id        VARCHAR(36)  NOT NULL,
  kind            VARCHAR(32)  NOT NULL,
  schema_asset_id VARCHAR(36)  NOT NULL DEFAULT '',
  name            VARCHAR(255) NOT NULL,
  description     TEXT         NOT NULL DEFAULT '',
  status          VARCHAR(16)  NOT NULL DEFAULT 'draft',
  current_version INTEGER      NOT NULL DEFAULT 0,
  content         TEXT,
  stats           TEXT         NOT NULL DEFAULT '{}',
  source_refs     TEXT         NOT NULL DEFAULT '[]',
  source_state    TEXT         NOT NULL DEFAULT '{}',
  published_at    DATETIME,
  created_by      VARCHAR(64)  NOT NULL DEFAULT '',
  created_at      DATETIME     NOT NULL,
  updated_at      DATETIME     NOT NULL,
  deleted_at      DATETIME
);

CREATE INDEX IF NOT EXISTS idx_compile_assets_space
  ON compile_assets (tenant_id, space_id, deleted_at);
CREATE INDEX IF NOT EXISTS idx_compile_assets_kind
  ON compile_assets (tenant_id, space_id, kind);
CREATE INDEX IF NOT EXISTS idx_compile_assets_schema
  ON compile_assets (tenant_id, schema_asset_id);

CREATE TABLE IF NOT EXISTS compile_asset_revisions (
  id             VARCHAR(36) NOT NULL PRIMARY KEY,
  tenant_id      INTEGER     NOT NULL,
  asset_id       VARCHAR(36) NOT NULL,
  version        INTEGER     NOT NULL,
  content        TEXT,
  change_summary TEXT        NOT NULL DEFAULT '',
  created_by     VARCHAR(64) NOT NULL DEFAULT '',
  created_at     DATETIME    NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_compile_asset_revisions_asset_version
  ON compile_asset_revisions (asset_id, version);
CREATE INDEX IF NOT EXISTS idx_compile_asset_revisions_asset
  ON compile_asset_revisions (tenant_id, asset_id, version DESC);

CREATE TABLE IF NOT EXISTS compile_entities (
  id               VARCHAR(36)  NOT NULL PRIMARY KEY,
  tenant_id        INTEGER      NOT NULL,
  asset_id         VARCHAR(36)  NOT NULL,
  stable_key       VARCHAR(512) NOT NULL,
  entity_type      VARCHAR(128) NOT NULL,
  name             VARCHAR(512) NOT NULL,
  label            VARCHAR(512) NOT NULL DEFAULT '',
  aliases          TEXT         NOT NULL DEFAULT '[]',
  properties       TEXT         NOT NULL DEFAULT '{}',
  draft_properties TEXT,
  conflicts        TEXT         NOT NULL DEFAULT '[]',
  source_refs      TEXT         NOT NULL DEFAULT '[]',
  chunk_refs       TEXT         NOT NULL DEFAULT '[]',
  confidence       REAL         NOT NULL DEFAULT 0,
  review_status    VARCHAR(16)  NOT NULL DEFAULT 'pending',
  review_note      TEXT         NOT NULL DEFAULT '',
  created_at       DATETIME     NOT NULL,
  updated_at       DATETIME     NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_compile_entities_asset_stable_key
  ON compile_entities (tenant_id, asset_id, stable_key);
CREATE INDEX IF NOT EXISTS idx_compile_entities_review
  ON compile_entities (tenant_id, asset_id, review_status);
CREATE INDEX IF NOT EXISTS idx_compile_entities_type
  ON compile_entities (tenant_id, asset_id, entity_type);

CREATE TABLE IF NOT EXISTS compile_relations (
  id               VARCHAR(36)  NOT NULL PRIMARY KEY,
  tenant_id        INTEGER      NOT NULL,
  asset_id         VARCHAR(36)  NOT NULL,
  stable_key       VARCHAR(512) NOT NULL,
  relation_type    VARCHAR(128) NOT NULL,
  name             VARCHAR(512) NOT NULL,
  label            VARCHAR(512) NOT NULL DEFAULT '',
  source_entity_id VARCHAR(36)  NOT NULL DEFAULT '',
  target_entity_id VARCHAR(36)  NOT NULL DEFAULT '',
  properties       TEXT         NOT NULL DEFAULT '{}',
  draft_properties TEXT,
  conflicts        TEXT         NOT NULL DEFAULT '[]',
  source_refs      TEXT         NOT NULL DEFAULT '[]',
  chunk_refs       TEXT         NOT NULL DEFAULT '[]',
  confidence       REAL         NOT NULL DEFAULT 0,
  review_status    VARCHAR(16)  NOT NULL DEFAULT 'pending',
  review_note      TEXT         NOT NULL DEFAULT '',
  created_at       DATETIME     NOT NULL,
  updated_at       DATETIME     NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_compile_relations_asset_stable_key
  ON compile_relations (tenant_id, asset_id, stable_key);
CREATE INDEX IF NOT EXISTS idx_compile_relations_review
  ON compile_relations (tenant_id, asset_id, review_status);
CREATE INDEX IF NOT EXISTS idx_compile_relations_type
  ON compile_relations (tenant_id, asset_id, relation_type);
CREATE INDEX IF NOT EXISTS idx_compile_relations_source
  ON compile_relations (tenant_id, asset_id, source_entity_id);

CREATE TABLE IF NOT EXISTS compile_entity_revisions (
  id          VARCHAR(36)  NOT NULL PRIMARY KEY,
  tenant_id   INTEGER      NOT NULL,
  asset_id    VARCHAR(36)  NOT NULL,
  revision_id VARCHAR(36)  NOT NULL,
  stable_key  VARCHAR(512) NOT NULL,
  entity_type VARCHAR(128) NOT NULL,
  name        VARCHAR(512) NOT NULL,
  label       VARCHAR(512) NOT NULL DEFAULT '',
  properties  TEXT         NOT NULL DEFAULT '{}',
  source_refs TEXT         NOT NULL DEFAULT '[]',
  chunk_refs  TEXT         NOT NULL DEFAULT '[]',
  confidence  REAL         NOT NULL DEFAULT 0,
  created_at  DATETIME     NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_compile_entity_revisions_rev_type
  ON compile_entity_revisions (revision_id, entity_type);
CREATE INDEX IF NOT EXISTS idx_compile_entity_revisions_rev_key
  ON compile_entity_revisions (revision_id, stable_key);
CREATE INDEX IF NOT EXISTS idx_compile_entity_revisions_asset
  ON compile_entity_revisions (tenant_id, asset_id, revision_id);

CREATE TABLE IF NOT EXISTS compile_relation_revisions (
  id                VARCHAR(36)  NOT NULL PRIMARY KEY,
  tenant_id         INTEGER      NOT NULL,
  asset_id          VARCHAR(36)  NOT NULL,
  revision_id       VARCHAR(36)  NOT NULL,
  stable_key        VARCHAR(512) NOT NULL,
  relation_type     VARCHAR(128) NOT NULL,
  name              VARCHAR(512) NOT NULL,
  label             VARCHAR(512) NOT NULL DEFAULT '',
  source_entity_key VARCHAR(512) NOT NULL DEFAULT '',
  target_entity_key VARCHAR(512) NOT NULL DEFAULT '',
  properties        TEXT         NOT NULL DEFAULT '{}',
  source_refs       TEXT         NOT NULL DEFAULT '[]',
  chunk_refs        TEXT         NOT NULL DEFAULT '[]',
  confidence        REAL         NOT NULL DEFAULT 0,
  created_at        DATETIME     NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_compile_relation_revisions_rev_type
  ON compile_relation_revisions (revision_id, relation_type);
CREATE INDEX IF NOT EXISTS idx_compile_relation_revisions_rev_key
  ON compile_relation_revisions (revision_id, stable_key);
CREATE INDEX IF NOT EXISTS idx_compile_relation_revisions_asset
  ON compile_relation_revisions (tenant_id, asset_id, revision_id);
