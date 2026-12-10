-- Migration: 000197_im_push_log
-- 主动推送审计：每次推送尝试一行（含被免打扰/超预算/未绑定拦下的），
-- 供「助手 · 记录」页回答「它说过什么、为什么没收到」。
CREATE TABLE IF NOT EXISTS im_push_log (
    id          varchar(36) PRIMARY KEY,
    tenant_id   bigint      NOT NULL,
    owner_id    varchar(36) NOT NULL DEFAULT '',
    platform    varchar(20) NOT NULL DEFAULT '',
    im_user_id  varchar(128) NOT NULL DEFAULT '',
    kind        varchar(16) NOT NULL DEFAULT '',
    outcome     varchar(24) NOT NULL DEFAULT '',
    detail      varchar(200) NOT NULL DEFAULT '',
    text        text        NOT NULL DEFAULT '',
    source_type varchar(32) NOT NULL DEFAULT '',
    source_id   varchar(64) NOT NULL DEFAULT '',
    created_at  timestamp with time zone NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_im_push_log_owner
    ON im_push_log (tenant_id, owner_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_im_push_log_created
    ON im_push_log (created_at);
