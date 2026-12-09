-- Migration: 000088_workbench_item_candidates（PostgreSQL 000189 的 SQLite 对应实现）
-- Description: 归档识别事项候选池：归档后先落候选，用户在事项模块确认后才写事项表。
-- 类型映射：timestamptz→datetime、double precision→REAL。
--
-- 与 IM 待办候选（workbench_todo_candidates）分表：IM 消费端按 status 拉取，
-- 混入归档候选会被误捞。唯一索引保证同来源同一件事只有一条记录。

CREATE TABLE IF NOT EXISTS workbench_item_candidates (
    id              varchar(36) PRIMARY KEY,
    tenant_id       integer     NOT NULL,
    owner_id        varchar(36) NOT NULL,
    source_type     varchar(16) NOT NULL,
    source_id       varchar(36) NOT NULL,
    source_version  integer     NOT NULL DEFAULT 0,
    source_title    text        NOT NULL DEFAULT '',
    fingerprint     varchar(300) NOT NULL,
    title           text        NOT NULL,
    due_date        varchar(16) NOT NULL DEFAULT '',
    owner_name      varchar(60) NOT NULL DEFAULT '',
    priority        varchar(16) NOT NULL DEFAULT '',
    relation        text        NOT NULL DEFAULT '',
    relation_href   text        NOT NULL DEFAULT '',
    evidence        text        NOT NULL DEFAULT '',
    confidence      REAL        NOT NULL DEFAULT 0,
    status          varchar(16) NOT NULL DEFAULT 'pending',
    consumed_row_id varchar(36) NOT NULL DEFAULT '',
    created_at      datetime    NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      datetime    NOT NULL DEFAULT CURRENT_TIMESTAMP,
    consumed_at     datetime,
    dismissed_at    datetime
);
-- 同来源同一指纹只保留一行：重复归档走 upsert，不产生重复候选。
CREATE UNIQUE INDEX IF NOT EXISTS uniq_wb_item_candidate
    ON workbench_item_candidates (tenant_id, owner_id, source_type, source_id, fingerprint);
-- 角标计数与 pending 列表查询。
CREATE INDEX IF NOT EXISTS idx_wb_item_candidate_status
    ON workbench_item_candidates (tenant_id, owner_id, status, created_at);
