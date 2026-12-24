-- 持久化 iLink 消息里的 context_token，主动推送时带回。
-- 口径见 versioned/000218_im_context_token.up.sql。

CREATE TABLE IF NOT EXISTS im_context_tokens (
    tenant_id     INTEGER  NOT NULL,
    platform      TEXT     NOT NULL,
    channel_id    TEXT     NOT NULL DEFAULT '',
    im_user_id    TEXT     NOT NULL,
    context_token TEXT     NOT NULL DEFAULT '',
    updated_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, platform, channel_id, im_user_id)
);
