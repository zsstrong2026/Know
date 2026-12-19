-- Migration: 000202_sop_trigger_task_and_action
-- Description: SOP 通用自动化阶段一：独立触发任务、连接凭据、节点结构化证据
--
-- 口径：
--   - sop_node_runs.evidence 记录 action 节点的脱敏动作证据（请求摘要/状态/响应摘录/外部单号）；
--   - sop_trigger_tasks 是脱离事项/项目的独立触发入口（模板 + 输入参数 + 调度/Webhook）；
--   - sop_trigger_task_logs 每次触发留一条日志（fired / skipped / failed），重叠跳过可追溯；
--   - sop_connection_credentials 是租户级外部动作凭据（secret 加密落库）。

ALTER TABLE sop_node_runs ADD COLUMN IF NOT EXISTS evidence jsonb;

CREATE TABLE IF NOT EXISTS sop_trigger_tasks (
    id                 varchar(36) PRIMARY KEY,
    tenant_id          BIGINT      NOT NULL DEFAULT 0,
    name               varchar(200) NOT NULL DEFAULT '',
    template_id        varchar(36) NOT NULL DEFAULT '',
    enabled            BOOLEAN     NOT NULL DEFAULT FALSE,
    mode               varchar(16) NOT NULL DEFAULT 'cron',
    interval_key       varchar(16) NOT NULL DEFAULT '',
    cron               varchar(100) NOT NULL DEFAULT '',
    timezone           varchar(64) NOT NULL DEFAULT 'Asia/Shanghai',
    once_at            timestamptz,
    input              jsonb       NOT NULL DEFAULT '{}',
    owner_user_id      varchar(36) NOT NULL DEFAULT '',
    webhook_token      varchar(80) NOT NULL DEFAULT '',
    next_run_at        timestamptz,
    last_run_at        timestamptz,
    last_skip_at       timestamptz,
    last_skip_reason   varchar(32) NOT NULL DEFAULT '',
    created_at         timestamptz NOT NULL DEFAULT NOW(),
    updated_at         timestamptz NOT NULL DEFAULT NOW(),
    deleted_at         timestamptz
);

CREATE INDEX IF NOT EXISTS ix_sop_trigger_tasks_tenant ON sop_trigger_tasks(tenant_id);
CREATE INDEX IF NOT EXISTS ix_sop_trigger_tasks_due ON sop_trigger_tasks(enabled, next_run_at);
CREATE UNIQUE INDEX IF NOT EXISTS ux_sop_trigger_tasks_webhook_token
    ON sop_trigger_tasks(webhook_token) WHERE webhook_token <> '' AND deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS sop_trigger_task_logs (
    id         varchar(36) PRIMARY KEY,
    tenant_id  BIGINT      NOT NULL DEFAULT 0,
    task_id    varchar(36) NOT NULL DEFAULT '',
    slot_at    timestamptz NOT NULL DEFAULT NOW(),
    result     varchar(16) NOT NULL DEFAULT '',
    run_id     varchar(36) NOT NULL DEFAULT '',
    reason     text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT NOW()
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
    secret      text         NOT NULL DEFAULT '',
    created_at  timestamptz  NOT NULL DEFAULT NOW(),
    updated_at  timestamptz  NOT NULL DEFAULT NOW(),
    deleted_at  timestamptz
);

CREATE INDEX IF NOT EXISTS ix_sop_connection_credentials_tenant ON sop_connection_credentials(tenant_id);
