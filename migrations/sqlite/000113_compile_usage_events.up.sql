-- P4-C：编译资产消费效果事件，口径见 versioned/000216_compile_usage_events.up.sql。
CREATE TABLE IF NOT EXISTS compile_usage_events (
    id            VARCHAR(36)  NOT NULL PRIMARY KEY,
    tenant_id     INTEGER      NOT NULL,
    event_type    VARCHAR(24)  NOT NULL DEFAULT 'query',
    source        VARCHAR(16)  NOT NULL DEFAULT '',
    tool_name     VARCHAR(64)  NOT NULL DEFAULT '',
    space_id      VARCHAR(36)  NOT NULL DEFAULT '',
    asset_id      VARCHAR(36)  NOT NULL DEFAULT '',
    asset_kind    VARCHAR(32)  NOT NULL DEFAULT '',
    session_id    VARCHAR(64)  NOT NULL DEFAULT '',
    success       INTEGER      NOT NULL DEFAULT 0,
    hit_compile   INTEGER      NOT NULL DEFAULT 0,
    has_citation  INTEGER      NOT NULL DEFAULT 0,
    result_count  INTEGER      NOT NULL DEFAULT 0,
    duration_ms   INTEGER      NOT NULL DEFAULT 0,
    created_at    DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_compile_usage_tenant_time
    ON compile_usage_events (tenant_id, created_at);
CREATE INDEX IF NOT EXISTS idx_compile_usage_space_time
    ON compile_usage_events (tenant_id, space_id, created_at);
CREATE INDEX IF NOT EXISTS idx_compile_usage_asset_time
    ON compile_usage_events (tenant_id, asset_id, created_at);
