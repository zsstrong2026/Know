-- Migration: 000195_user_profile_refresh_state
-- 增量刷新状态：dirty 合并多源变化，inflight 防并发，cursor 记录来源水位。
CREATE TABLE IF NOT EXISTS user_profile_refresh_state (
    id                 varchar(36) PRIMARY KEY,
    tenant_id          bigint      NOT NULL,
    owner_id           varchar(36) NOT NULL,
    source             varchar(16) NOT NULL,
    dirty              boolean     NOT NULL DEFAULT false,
    last_refresh_at    timestamp with time zone,
    last_source_cursor varchar(64) NOT NULL DEFAULT '',
    inflight_at        timestamp with time zone,
    updated_at         timestamp with time zone NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS uniq_profile_refresh_state
    ON user_profile_refresh_state (tenant_id, owner_id, source);
CREATE INDEX IF NOT EXISTS idx_profile_refresh_dirty
    ON user_profile_refresh_state (dirty, inflight_at);
