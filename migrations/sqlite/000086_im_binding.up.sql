-- Migration: 000086_im_binding（PostgreSQL 000187 的 SQLite 对应实现）
-- Description: IM 用户 ↔ 账号绑定，按工作区；附带一次性绑定码
-- 类型映射：timestamptz→datetime。
--
-- SQLite 支持带 WHERE 的部分索引，唯一约束语义与 PostgreSQL 侧保持一致。

CREATE TABLE IF NOT EXISTS im_user_bindings (
    id            varchar(36)  PRIMARY KEY,
    tenant_id     integer      NOT NULL,
    platform      varchar(20)  NOT NULL,
    im_user_id    varchar(128) NOT NULL,
    user_id       varchar(36)  NOT NULL,
    channel_id    varchar(36)  NOT NULL DEFAULT '',
    status        varchar(16)  NOT NULL DEFAULT 'active',
    bound_at      datetime     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    revoked_at    datetime,
    revoke_reason varchar(32)  NOT NULL DEFAULT '',
    created_at    datetime     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at    datetime     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at    datetime
);
CREATE UNIQUE INDEX IF NOT EXISTS uniq_im_binding_active
    ON im_user_bindings (tenant_id, platform, im_user_id)
    WHERE status = 'active' AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_im_binding_user ON im_user_bindings (user_id);

CREATE TABLE IF NOT EXISTS im_binding_codes (
    id          varchar(36) PRIMARY KEY,
    code_hash   varchar(64) NOT NULL,
    tenant_id   integer     NOT NULL,
    user_id     varchar(36) NOT NULL,
    expires_at  datetime    NOT NULL,
    attempts    int         NOT NULL DEFAULT 0,
    consumed_at datetime,
    created_at  datetime    NOT NULL DEFAULT CURRENT_TIMESTAMP
);
-- 绑定码唯一性：同一工作区内 code_hash 不可重复，避免两行相同哈希让
-- FindCodeByHash 命中歧义行。生成端在冲突时会重试新码（见 GenerateCode）。
CREATE UNIQUE INDEX IF NOT EXISTS idx_im_binding_code_lookup
    ON im_binding_codes (tenant_id, code_hash);
