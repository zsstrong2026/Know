-- Migration: 000094_user_profile_refresh_state（PostgreSQL 000195 的 SQLite 对应实现）
CREATE TABLE IF NOT EXISTS user_profile_refresh_state (
    id                 varchar(36) PRIMARY KEY,
    tenant_id          integer     NOT NULL,
    owner_id           varchar(36) NOT NULL,
    source             varchar(16) NOT NULL,
    dirty              integer     NOT NULL DEFAULT 0,
    last_refresh_at    datetime,
    last_source_cursor varchar(64) NOT NULL DEFAULT '',
    inflight_at        datetime,
    updated_at         datetime    NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE UNIQUE INDEX IF NOT EXISTS uniq_profile_refresh_state
    ON user_profile_refresh_state (tenant_id, owner_id, source);
CREATE INDEX IF NOT EXISTS idx_profile_refresh_dirty
    ON user_profile_refresh_state (dirty, inflight_at);
