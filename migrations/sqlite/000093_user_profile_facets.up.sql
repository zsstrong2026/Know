-- Migration: 000093_user_profile_facets（PostgreSQL 000194 的 SQLite 对应实现）
CREATE TABLE IF NOT EXISTS user_profile_facets (
    id                   varchar(36) PRIMARY KEY,
    tenant_id            integer     NOT NULL,
    owner_id             varchar(36) NOT NULL,
    domain               varchar(16) NOT NULL,
    facet_key            varchar(64) NOT NULL,
    value_text           text        NOT NULL DEFAULT '',
    confidence           REAL        NOT NULL DEFAULT 0,
    status               varchar(16) NOT NULL DEFAULT 'pending',
    evidence_json        TEXT        NOT NULL DEFAULT '[]',
    evidence_fingerprint varchar(64) NOT NULL DEFAULT '',
    updated_from         varchar(16) NOT NULL DEFAULT '',
    valid_from           datetime    NOT NULL DEFAULT CURRENT_TIMESTAMP,
    invalid_at           datetime,
    created_at           datetime    NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at           datetime    NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_profile_owner
    ON user_profile_facets (tenant_id, owner_id, domain, status);
CREATE UNIQUE INDEX IF NOT EXISTS uniq_profile_facet_live
    ON user_profile_facets (tenant_id, owner_id, domain, facet_key)
    WHERE status <> 'archived';
