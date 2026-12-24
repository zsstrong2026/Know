-- Migration: 000218_im_context_token
-- Description: 持久化 iLink 消息里的 context_token，主动推送时带回，避免 prepare failed

CREATE TABLE IF NOT EXISTS im_context_tokens (
    tenant_id     bigint       NOT NULL,
    platform      varchar(20)  NOT NULL,
    channel_id    varchar(36)  NOT NULL DEFAULT '',
    im_user_id    varchar(128) NOT NULL,
    context_token text         NOT NULL DEFAULT '',
    updated_at    timestamptz  NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, platform, channel_id, im_user_id)
);
