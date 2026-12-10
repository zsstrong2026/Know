-- Migration: 000194_user_profile_facets
-- 画像 facet：结构化投影，只存结论 + 证据指针，不存原文。
CREATE TABLE IF NOT EXISTS user_profile_facets (
    id                   varchar(36) PRIMARY KEY,
    tenant_id            bigint      NOT NULL,
    owner_id             varchar(36) NOT NULL,
    domain               varchar(16) NOT NULL,
    facet_key            varchar(64) NOT NULL,
    value_text           text        NOT NULL DEFAULT '',
    confidence           double precision NOT NULL DEFAULT 0,
    status               varchar(16) NOT NULL DEFAULT 'pending',
    evidence_json        jsonb       NOT NULL DEFAULT '[]',
    evidence_fingerprint varchar(64) NOT NULL DEFAULT '',
    updated_from         varchar(16) NOT NULL DEFAULT '',
    valid_from           timestamp with time zone NOT NULL DEFAULT now(),
    invalid_at           timestamp with time zone,
    created_at           timestamp with time zone NOT NULL DEFAULT now(),
    updated_at           timestamp with time zone NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_profile_owner
    ON user_profile_facets (tenant_id, owner_id, domain, status);
-- 同一 owner 同一 facet 只允许一个非归档行。
CREATE UNIQUE INDEX IF NOT EXISTS uniq_profile_facet_live
    ON user_profile_facets (tenant_id, owner_id, domain, facet_key)
    WHERE status <> 'archived';
