-- Migration: 000089_workbench_summary（PostgreSQL 000190 的 SQLite 对应实现）
-- Description: 墨匣「总结」：总结方案与总结记录；模板补 text_content 列。

ALTER TABLE workbench_templates ADD COLUMN text_content TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS workbench_summary_plans (
    id              varchar(36) PRIMARY KEY,
    tenant_id       integer     NOT NULL,
    owner_id        varchar(36) NOT NULL,
    name            varchar(60) NOT NULL,
    template_source varchar(16) NOT NULL DEFAULT 'builtin',
    template_id     varchar(36),
    template_name   varchar(60) NOT NULL DEFAULT '',
    template_text   text        NOT NULL DEFAULT '',
    date_field      varchar(16) NOT NULL DEFAULT 'updated_at',
    default_range   varchar(16) NOT NULL DEFAULT 'week',
    tag_mode        varchar(8)  NOT NULL DEFAULT 'any',
    tag_ids         text        NOT NULL DEFAULT '[]',
    instruction     text        NOT NULL DEFAULT '',
    output_language varchar(16) NOT NULL DEFAULT 'zh-CN',
    model_id        varchar(36) NOT NULL DEFAULT '',
    created_at      datetime    NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      datetime    NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_wsp_owner_updated
    ON workbench_summary_plans (tenant_id, owner_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS workbench_summary_runs (
    id           varchar(36) PRIMARY KEY,
    tenant_id    integer     NOT NULL,
    owner_id     varchar(36) NOT NULL,
    plan_id      varchar(36),
    plan_name    varchar(60) NOT NULL DEFAULT '',
    title        text        NOT NULL DEFAULT '',
    status       varchar(16) NOT NULL DEFAULT 'running',
    content      text        NOT NULL DEFAULT '',
    message      text        NOT NULL DEFAULT '',
    error        text        NOT NULL DEFAULT '',
    date_field   varchar(16) NOT NULL DEFAULT 'updated_at',
    range_start  varchar(10) NOT NULL DEFAULT '',
    range_end    varchar(10) NOT NULL DEFAULT '',
    timezone     varchar(64) NOT NULL DEFAULT '',
    docs_total   integer     NOT NULL DEFAULT 0,
    docs_used    integer     NOT NULL DEFAULT 0,
    model_id     varchar(36) NOT NULL DEFAULT '',
    created_at   datetime    NOT NULL DEFAULT CURRENT_TIMESTAMP,
    finished_at  datetime
);

CREATE INDEX IF NOT EXISTS idx_wsr_owner_created
    ON workbench_summary_runs (tenant_id, owner_id, created_at DESC);
