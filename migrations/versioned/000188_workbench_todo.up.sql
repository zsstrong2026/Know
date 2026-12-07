-- Migration: 000188_workbench_todo
-- Description: IM 待办：候选 / 提醒镜像 / 待应用变更（服务端不解析 Y.Doc）
--
-- 三张表都按 (tenant_id, owner_id) 收敛到同一个人：候选是 IM 对话里识别出的
-- 待确认 To-do，镜像供提醒定时任务按 remind_at 扫描，变更是待前端落库的
-- set_cell 补丁。item_id 允许空串：服务端没有默认 To-do 库，落哪张库由前端
-- 在确认时决定并回填。

CREATE TABLE IF NOT EXISTS workbench_todo_candidates (
    id                  varchar(36) PRIMARY KEY,
    tenant_id           bigint      NOT NULL,
    owner_id            varchar(36) NOT NULL,
    source_platform     varchar(20) NOT NULL,
    source_conversation varchar(64) NOT NULL DEFAULT '',
    item_id             varchar(36) NOT NULL DEFAULT '',
    raw_text            text        NOT NULL DEFAULT '',
    patch_json          jsonb       NOT NULL,
    confidence          double precision NOT NULL DEFAULT 0,
    status              varchar(16) NOT NULL DEFAULT 'pending',
    created_at          timestamp with time zone NOT NULL DEFAULT now(),
    consumed_at         timestamp with time zone
);
CREATE INDEX IF NOT EXISTS idx_wb_todo_candidate
    ON workbench_todo_candidates (tenant_id, owner_id, status);

CREATE TABLE IF NOT EXISTS workbench_todo_mirror (
    id             varchar(36) PRIMARY KEY,
    tenant_id      bigint      NOT NULL,
    owner_id       varchar(36) NOT NULL,
    item_id        varchar(36) NOT NULL,
    row_id         varchar(36) NOT NULL,
    title          text        NOT NULL,
    status         varchar(32) NOT NULL DEFAULT '',
    priority       varchar(16) NOT NULL DEFAULT '',
    due_date       varchar(16) NOT NULL DEFAULT '',
    remind_at      timestamp with time zone NOT NULL,
    reminders_sent int         NOT NULL DEFAULT 0,
    synced_at      timestamp with time zone NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_wb_todo_mirror_due
    ON workbench_todo_mirror (tenant_id, owner_id, remind_at);
-- 同一行重复「同步到提醒」必须落到同一行，否则提醒会重复推送。
CREATE UNIQUE INDEX IF NOT EXISTS uniq_wb_todo_mirror_row
    ON workbench_todo_mirror (tenant_id, owner_id, item_id, row_id);

CREATE TABLE IF NOT EXISTS workbench_todo_updates (
    id         varchar(36) PRIMARY KEY,
    tenant_id  bigint      NOT NULL,
    owner_id   varchar(36) NOT NULL,
    item_id    varchar(36) NOT NULL DEFAULT '',
    row_id     varchar(36) NOT NULL,
    patch_json jsonb       NOT NULL,
    status     varchar(16) NOT NULL DEFAULT 'pending',
    created_at timestamp with time zone NOT NULL DEFAULT now(),
    applied_at timestamp with time zone
);
CREATE INDEX IF NOT EXISTS idx_wb_todo_update
    ON workbench_todo_updates (tenant_id, owner_id, status);
