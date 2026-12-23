-- P4-C：编译资产消费效果事件（仅元数据，不记录用户原文与敏感属性值）。
CREATE TABLE IF NOT EXISTS compile_usage_events (
    id            varchar(36)  NOT NULL,
    tenant_id     bigint       NOT NULL,
    event_type    varchar(24)  NOT NULL DEFAULT 'query',
    source        varchar(16)  NOT NULL DEFAULT '',
    tool_name     varchar(64)  NOT NULL DEFAULT '',
    space_id      varchar(36)  NOT NULL DEFAULT '',
    asset_id      varchar(36)  NOT NULL DEFAULT '',
    asset_kind    varchar(32)  NOT NULL DEFAULT '',
    session_id    varchar(64)  NOT NULL DEFAULT '',
    success       boolean      NOT NULL DEFAULT false,
    hit_compile   boolean      NOT NULL DEFAULT false,
    has_citation  boolean      NOT NULL DEFAULT false,
    result_count  integer      NOT NULL DEFAULT 0,
    duration_ms   integer      NOT NULL DEFAULT 0,
    created_at    timestamptz  NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (id)
);

CREATE INDEX IF NOT EXISTS idx_compile_usage_tenant_time
    ON compile_usage_events (tenant_id, created_at);
CREATE INDEX IF NOT EXISTS idx_compile_usage_space_time
    ON compile_usage_events (tenant_id, space_id, created_at);
CREATE INDEX IF NOT EXISTS idx_compile_usage_asset_time
    ON compile_usage_events (tenant_id, asset_id, created_at);
