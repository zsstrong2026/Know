-- Migration: 000211_compile
-- Description: 知识编译 P0（本体语义最小闭环）：空间、引用知识、任务、资产、版本、工作区实例与发布快照。

CREATE TABLE IF NOT EXISTS compile_spaces (
  id               varchar(36)  NOT NULL,
  tenant_id        bigint       NOT NULL,
  name             varchar(255) NOT NULL,
  description      text         NOT NULL DEFAULT '',
  visibility       varchar(16)  NOT NULL DEFAULT 'workspace',
  default_model_id varchar(64)  NOT NULL DEFAULT '',
  created_by       varchar(64)  NOT NULL DEFAULT '',
  created_at       timestamptz  NOT NULL,
  updated_at       timestamptz  NOT NULL,
  deleted_at       timestamptz,
  PRIMARY KEY (id)
);

CREATE INDEX IF NOT EXISTS idx_compile_spaces_tenant
  ON compile_spaces (tenant_id, deleted_at);
CREATE INDEX IF NOT EXISTS idx_compile_spaces_visibility
  ON compile_spaces (tenant_id, visibility);

CREATE TABLE IF NOT EXISTS compile_sources (
  id             varchar(36) NOT NULL,
  tenant_id      bigint      NOT NULL,
  space_id       varchar(36) NOT NULL,
  mode           varchar(16) NOT NULL DEFAULT 'once',
  kb_id          varchar(36) NOT NULL,
  scope_type     varchar(16) NOT NULL,
  scope_ids      jsonb       NOT NULL DEFAULT '[]'::jsonb,
  last_synced_at timestamptz,
  watermark      jsonb       NOT NULL DEFAULT '{}'::jsonb,
  status         varchar(16) NOT NULL DEFAULT 'active',
  created_at     timestamptz NOT NULL,
  updated_at     timestamptz NOT NULL,
  deleted_at     timestamptz,
  PRIMARY KEY (id)
);

CREATE INDEX IF NOT EXISTS idx_compile_sources_space
  ON compile_sources (tenant_id, space_id, deleted_at);
CREATE INDEX IF NOT EXISTS idx_compile_sources_kb
  ON compile_sources (tenant_id, kb_id);

CREATE TABLE IF NOT EXISTS compile_runs (
  id              varchar(36) NOT NULL,
  tenant_id       bigint      NOT NULL,
  space_id        varchar(36) NOT NULL,
  type            varchar(16) NOT NULL,
  template        varchar(32) NOT NULL DEFAULT 'ontology',
  prompt          text        NOT NULL DEFAULT '',
  input_schema    jsonb,
  source_snapshot jsonb,
  target_asset_id varchar(36) NOT NULL DEFAULT '',
  model_id        varchar(64) NOT NULL DEFAULT '',
  status          varchar(16) NOT NULL DEFAULT 'queued',
  progress        jsonb       NOT NULL DEFAULT '{}'::jsonb,
  error           text        NOT NULL DEFAULT '',
  created_by      varchar(64) NOT NULL DEFAULT '',
  started_at      timestamptz,
  finished_at     timestamptz,
  created_at      timestamptz NOT NULL,
  updated_at      timestamptz NOT NULL,
  PRIMARY KEY (id)
);

CREATE INDEX IF NOT EXISTS idx_compile_runs_space
  ON compile_runs (tenant_id, space_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_compile_runs_status
  ON compile_runs (tenant_id, status);

CREATE TABLE IF NOT EXISTS compile_assets (
  id               varchar(36)  NOT NULL,
  tenant_id        bigint       NOT NULL,
  space_id         varchar(36)  NOT NULL,
  kind             varchar(32)  NOT NULL,
  schema_asset_id  varchar(36)  NOT NULL DEFAULT '',
  name             varchar(255) NOT NULL,
  description      text         NOT NULL DEFAULT '',
  status           varchar(16)  NOT NULL DEFAULT 'draft',
  current_version  int          NOT NULL DEFAULT 0,
  content          jsonb,
  stats            jsonb        NOT NULL DEFAULT '{}'::jsonb,
  source_refs      jsonb        NOT NULL DEFAULT '[]'::jsonb,
  source_state     jsonb        NOT NULL DEFAULT '{}'::jsonb,
  published_at     timestamptz,
  created_by       varchar(64)  NOT NULL DEFAULT '',
  created_at       timestamptz  NOT NULL,
  updated_at       timestamptz  NOT NULL,
  deleted_at       timestamptz,
  PRIMARY KEY (id)
);

CREATE INDEX IF NOT EXISTS idx_compile_assets_space
  ON compile_assets (tenant_id, space_id, deleted_at);
CREATE INDEX IF NOT EXISTS idx_compile_assets_kind
  ON compile_assets (tenant_id, space_id, kind);
CREATE INDEX IF NOT EXISTS idx_compile_assets_schema
  ON compile_assets (tenant_id, schema_asset_id);

CREATE TABLE IF NOT EXISTS compile_asset_revisions (
  id             varchar(36) NOT NULL,
  tenant_id      bigint      NOT NULL,
  asset_id       varchar(36) NOT NULL,
  version        int         NOT NULL,
  content        jsonb,
  change_summary text        NOT NULL DEFAULT '',
  created_by     varchar(64) NOT NULL DEFAULT '',
  created_at     timestamptz NOT NULL,
  PRIMARY KEY (id),
  CONSTRAINT uq_compile_asset_revisions_asset_version UNIQUE (asset_id, version)
);

CREATE INDEX IF NOT EXISTS idx_compile_asset_revisions_asset
  ON compile_asset_revisions (tenant_id, asset_id, version DESC);

CREATE TABLE IF NOT EXISTS compile_entities (
  id                varchar(36)  NOT NULL,
  tenant_id         bigint       NOT NULL,
  asset_id          varchar(36)  NOT NULL,
  stable_key        varchar(512) NOT NULL,
  entity_type       varchar(128) NOT NULL,
  name              varchar(512) NOT NULL,
  label             varchar(512) NOT NULL DEFAULT '',
  aliases           jsonb        NOT NULL DEFAULT '[]'::jsonb,
  properties        jsonb        NOT NULL DEFAULT '{}'::jsonb,
  draft_properties  jsonb,
  conflicts         jsonb        NOT NULL DEFAULT '[]'::jsonb,
  source_refs       jsonb        NOT NULL DEFAULT '[]'::jsonb,
  chunk_refs        jsonb        NOT NULL DEFAULT '[]'::jsonb,
  confidence        numeric(5,4) NOT NULL DEFAULT 0,
  review_status     varchar(16)  NOT NULL DEFAULT 'pending',
  review_note       text         NOT NULL DEFAULT '',
  created_at        timestamptz  NOT NULL,
  updated_at        timestamptz  NOT NULL,
  PRIMARY KEY (id),
  CONSTRAINT uq_compile_entities_asset_stable_key UNIQUE (tenant_id, asset_id, stable_key)
);

CREATE INDEX IF NOT EXISTS idx_compile_entities_review
  ON compile_entities (tenant_id, asset_id, review_status);
CREATE INDEX IF NOT EXISTS idx_compile_entities_type
  ON compile_entities (tenant_id, asset_id, entity_type);

CREATE TABLE IF NOT EXISTS compile_relations (
  id                varchar(36)  NOT NULL,
  tenant_id         bigint       NOT NULL,
  asset_id          varchar(36)  NOT NULL,
  stable_key        varchar(512) NOT NULL,
  relation_type     varchar(128) NOT NULL,
  name              varchar(512) NOT NULL,
  label             varchar(512) NOT NULL DEFAULT '',
  source_entity_id  varchar(36)  NOT NULL DEFAULT '',
  target_entity_id  varchar(36)  NOT NULL DEFAULT '',
  properties        jsonb        NOT NULL DEFAULT '{}'::jsonb,
  draft_properties  jsonb,
  conflicts         jsonb        NOT NULL DEFAULT '[]'::jsonb,
  source_refs       jsonb        NOT NULL DEFAULT '[]'::jsonb,
  chunk_refs        jsonb        NOT NULL DEFAULT '[]'::jsonb,
  confidence        numeric(5,4) NOT NULL DEFAULT 0,
  review_status     varchar(16)  NOT NULL DEFAULT 'pending',
  review_note       text         NOT NULL DEFAULT '',
  created_at        timestamptz  NOT NULL,
  updated_at        timestamptz  NOT NULL,
  PRIMARY KEY (id),
  CONSTRAINT uq_compile_relations_asset_stable_key UNIQUE (tenant_id, asset_id, stable_key)
);

CREATE INDEX IF NOT EXISTS idx_compile_relations_review
  ON compile_relations (tenant_id, asset_id, review_status);
CREATE INDEX IF NOT EXISTS idx_compile_relations_type
  ON compile_relations (tenant_id, asset_id, relation_type);
CREATE INDEX IF NOT EXISTS idx_compile_relations_source
  ON compile_relations (tenant_id, asset_id, source_entity_id);

CREATE TABLE IF NOT EXISTS compile_entity_revisions (
  id            varchar(36)  NOT NULL,
  tenant_id     bigint       NOT NULL,
  asset_id      varchar(36)  NOT NULL,
  revision_id   varchar(36)  NOT NULL,
  stable_key    varchar(512) NOT NULL,
  entity_type   varchar(128) NOT NULL,
  name          varchar(512) NOT NULL,
  label         varchar(512) NOT NULL DEFAULT '',
  properties    jsonb        NOT NULL DEFAULT '{}'::jsonb,
  source_refs   jsonb        NOT NULL DEFAULT '[]'::jsonb,
  chunk_refs    jsonb        NOT NULL DEFAULT '[]'::jsonb,
  confidence    numeric(5,4) NOT NULL DEFAULT 0,
  created_at    timestamptz  NOT NULL,
  PRIMARY KEY (id)
);

CREATE INDEX IF NOT EXISTS idx_compile_entity_revisions_rev_type
  ON compile_entity_revisions (revision_id, entity_type);
CREATE INDEX IF NOT EXISTS idx_compile_entity_revisions_rev_key
  ON compile_entity_revisions (revision_id, stable_key);
CREATE INDEX IF NOT EXISTS idx_compile_entity_revisions_asset
  ON compile_entity_revisions (tenant_id, asset_id, revision_id);

CREATE TABLE IF NOT EXISTS compile_relation_revisions (
  id                varchar(36)  NOT NULL,
  tenant_id         bigint       NOT NULL,
  asset_id          varchar(36)  NOT NULL,
  revision_id       varchar(36)  NOT NULL,
  stable_key        varchar(512) NOT NULL,
  relation_type     varchar(128) NOT NULL,
  name              varchar(512) NOT NULL,
  label             varchar(512) NOT NULL DEFAULT '',
  source_entity_key varchar(512) NOT NULL DEFAULT '',
  target_entity_key varchar(512) NOT NULL DEFAULT '',
  properties        jsonb        NOT NULL DEFAULT '{}'::jsonb,
  source_refs       jsonb        NOT NULL DEFAULT '[]'::jsonb,
  chunk_refs        jsonb        NOT NULL DEFAULT '[]'::jsonb,
  confidence        numeric(5,4) NOT NULL DEFAULT 0,
  created_at        timestamptz  NOT NULL,
  PRIMARY KEY (id)
);

CREATE INDEX IF NOT EXISTS idx_compile_relation_revisions_rev_type
  ON compile_relation_revisions (revision_id, relation_type);
CREATE INDEX IF NOT EXISTS idx_compile_relation_revisions_rev_key
  ON compile_relation_revisions (revision_id, stable_key);
CREATE INDEX IF NOT EXISTS idx_compile_relation_revisions_asset
  ON compile_relation_revisions (tenant_id, asset_id, revision_id);
