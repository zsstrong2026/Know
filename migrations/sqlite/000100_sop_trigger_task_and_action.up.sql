-- SOP 通用自动化阶段一：独立触发任务、连接凭据、节点结构化证据。
-- 口径见 versioned/000202_sop_trigger_task_and_action.up.sql。

ALTER TABLE sop_node_runs ADD COLUMN evidence TEXT;

CREATE TABLE IF NOT EXISTS sop_trigger_tasks (
    id               varchar(36) PRIMARY KEY,
    tenant_id        BIGINT      NOT NULL DEFAULT 0,
    name             varchar(200) NOT NULL DEFAULT '',
    template_id      varchar(36) NOT NULL DEFAULT '',
    enabled          BOOLEAN     NOT NULL DEFAULT 0,
    mode             varchar(16) NOT NULL DEFAULT 'cron',
    interval_key     varchar(16) NOT NULL DEFAULT '',
    cron             varchar(100) NOT NULL DEFAULT '',
    timezone         varchar(64) NOT NULL DEFAULT 'Asia/Shanghai',
    once_at          DATETIME,
    input            TEXT        NOT NULL DEFAULT '{}',
    owner_user_id    varchar(36) NOT NULL DEFAULT '',
    webhook_token    varchar(80) NOT NULL DEFAULT '',
    next_run_at      DATETIME,
    last_run_at      DATETIME,
    last_skip_at     DATETIME,
    last_skip_reason varchar(32) NOT NULL DEFAULT '',
    created_at       DATETIME    NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at       DATETIME    NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at       DATETIME
);

CREATE INDEX IF NOT EXISTS ix_sop_trigger_tasks_tenant ON sop_trigger_tasks(tenant_id);
CREATE INDEX IF NOT EXISTS ix_sop_trigger_tasks_due ON sop_trigger_tasks(enabled, next_run_at);
CREATE UNIQUE INDEX IF NOT EXISTS ux_sop_trigger_tasks_webhook_token
    ON sop_trigger_tasks(webhook_token) WHERE webhook_token <> '' AND deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS sop_trigger_task_logs (
    id         varchar(36) PRIMARY KEY,
    tenant_id  BIGINT      NOT NULL DEFAULT 0,
    task_id    varchar(36) NOT NULL DEFAULT '',
    slot_at    DATETIME    NOT NULL DEFAULT CURRENT_TIMESTAMP,
    result     varchar(16) NOT NULL DEFAULT '',
    run_id     varchar(36) NOT NULL DEFAULT '',
    reason     TEXT        NOT NULL DEFAULT '',
    created_at DATETIME    NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS ix_sop_trigger_task_logs_task ON sop_trigger_task_logs(task_id, created_at);

CREATE TABLE IF NOT EXISTS sop_connection_credentials (
    id          varchar(36) PRIMARY KEY,
    tenant_id   BIGINT       NOT NULL DEFAULT 0,
    name        varchar(200) NOT NULL DEFAULT '',
    kind        varchar(16)  NOT NULL DEFAULT '',
    header_name varchar(100) NOT NULL DEFAULT '',
    username    varchar(200) NOT NULL DEFAULT '',
    base_url    varchar(500) NOT NULL DEFAULT '',
    secret      TEXT         NOT NULL DEFAULT '',
    created_at  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at  DATETIME
);

CREATE INDEX IF NOT EXISTS ix_sop_connection_credentials_tenant ON sop_connection_credentials(tenant_id);
