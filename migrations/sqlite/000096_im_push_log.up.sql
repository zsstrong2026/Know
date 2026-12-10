-- Migration: 000096_im_push_log（PostgreSQL 000197 的 SQLite 对应实现）
CREATE TABLE IF NOT EXISTS im_push_log (
    id          varchar(36) PRIMARY KEY,
    tenant_id   integer     NOT NULL,
    owner_id    varchar(36) NOT NULL DEFAULT '',
    platform    varchar(20) NOT NULL DEFAULT '',
    im_user_id  varchar(128) NOT NULL DEFAULT '',
    kind        varchar(16) NOT NULL DEFAULT '',
    outcome     varchar(24) NOT NULL DEFAULT '',
    detail      varchar(200) NOT NULL DEFAULT '',
    text        text        NOT NULL DEFAULT '',
    source_type varchar(32) NOT NULL DEFAULT '',
    source_id   varchar(64) NOT NULL DEFAULT '',
    created_at  datetime    NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_im_push_log_owner
    ON im_push_log (tenant_id, owner_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_im_push_log_created
    ON im_push_log (created_at);
