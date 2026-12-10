-- Migration: 000196_user_profile_tombstones
-- 画像遗忘指纹：用户删除某 facet 后，同一证据指纹不得被重新推导出来。
CREATE TABLE IF NOT EXISTS user_profile_tombstones (
    id          varchar(36) PRIMARY KEY,
    tenant_id   bigint      NOT NULL,
    owner_id    varchar(36) NOT NULL,
    facet_key   varchar(64) NOT NULL,
    fingerprint varchar(64) NOT NULL,
    created_at  timestamp with time zone NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS uniq_profile_tomb
    ON user_profile_tombstones (tenant_id, owner_id, facet_key, fingerprint);
