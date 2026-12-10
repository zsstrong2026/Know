-- Migration: 000095_user_profile_tombstones（PostgreSQL 000196 的 SQLite 对应实现）
CREATE TABLE IF NOT EXISTS user_profile_tombstones (
    id          varchar(36) PRIMARY KEY,
    tenant_id   integer     NOT NULL,
    owner_id    varchar(36) NOT NULL,
    facet_key   varchar(64) NOT NULL,
    fingerprint varchar(64) NOT NULL,
    created_at  datetime    NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE UNIQUE INDEX IF NOT EXISTS uniq_profile_tomb
    ON user_profile_tombstones (tenant_id, owner_id, facet_key, fingerprint);
