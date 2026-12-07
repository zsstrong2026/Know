-- Migration: 000187_im_binding
-- Description: IM 用户 ↔ 账号绑定，按工作区；附带一次性绑定码
--
-- 唯一索引只覆盖 status='active' 且未软删除的行：解绑后同一 IM 用户可重新绑定，
-- 也允许绑定历史保留多行。绑定码只落库哈希，明文仅在生成响应里出现一次。

CREATE TABLE IF NOT EXISTS im_user_bindings (
    id            varchar(36)  PRIMARY KEY,
    tenant_id     bigint       NOT NULL,
    platform      varchar(20)  NOT NULL,
    im_user_id    varchar(128) NOT NULL,
    user_id       varchar(36)  NOT NULL,
    channel_id    varchar(36)  NOT NULL DEFAULT '',
    status        varchar(16)  NOT NULL DEFAULT 'active',
    bound_at      timestamp with time zone NOT NULL DEFAULT now(),
    revoked_at    timestamp with time zone,
    revoke_reason varchar(32)  NOT NULL DEFAULT '',
    created_at    timestamp with time zone NOT NULL DEFAULT now(),
    updated_at    timestamp with time zone NOT NULL DEFAULT now(),
    deleted_at    timestamp with time zone
);
CREATE UNIQUE INDEX IF NOT EXISTS uniq_im_binding_active
    ON im_user_bindings (tenant_id, platform, im_user_id)
    WHERE status = 'active' AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_im_binding_user ON im_user_bindings (user_id);

CREATE TABLE IF NOT EXISTS im_binding_codes (
    id          varchar(36) PRIMARY KEY,
    code_hash   varchar(64) NOT NULL,
    tenant_id   bigint      NOT NULL,
    user_id     varchar(36) NOT NULL,
    expires_at  timestamp with time zone NOT NULL,
    attempts    int         NOT NULL DEFAULT 0,
    consumed_at timestamp with time zone,
    created_at  timestamp with time zone NOT NULL DEFAULT now()
);
-- 绑定码唯一性：同一工作区内 code_hash 不可重复，避免两行相同哈希让
-- FindCodeByHash 命中歧义行。生成端在冲突时会重试新码（见 GenerateCode）。
CREATE UNIQUE INDEX IF NOT EXISTS idx_im_binding_code_lookup
    ON im_binding_codes (tenant_id, code_hash);
