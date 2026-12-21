-- 会议室 → SOP 工作台联动（SQLite / lite 模式）。
--
-- 对应 migrations/versioned/000193_meeting_item_drafts.up.sql。
-- JSONB→TEXT、TIMESTAMPTZ→DATETIME 的降级在本表不涉及（无 JSON 列、时间列用 DATETIME）。

CREATE TABLE IF NOT EXISTS meeting_item_drafts (
  id              TEXT PRIMARY KEY,
  tenant_id       INTEGER NOT NULL,
  meeting_room_id TEXT    NOT NULL,
  batch_no        INTEGER NOT NULL DEFAULT 1,
  seq             INTEGER NOT NULL DEFAULT 0,
  title           TEXT    NOT NULL,
  description     TEXT,
  kind            TEXT    NOT NULL DEFAULT 'requirement',
  priority        TEXT    NOT NULL DEFAULT 'P2',
  owner           TEXT,
  acceptance      TEXT,
  parent_seq      INTEGER NOT NULL DEFAULT 0,
  status          TEXT    NOT NULL DEFAULT 'draft',
  project_id      TEXT,
  item_id         TEXT,
  synced_by       TEXT,
  synced_at       DATETIME,
  created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_meeting_item_drafts_room_batch_seq
  ON meeting_item_drafts (meeting_room_id, batch_no, seq);

CREATE INDEX IF NOT EXISTS idx_meeting_item_drafts_room
  ON meeting_item_drafts (meeting_room_id);

-- 说明：SQLite 迁移链不创建 meeting_rooms（会议室完整能力仅标准版 PG 路径），
-- 因此这里不执行 versioned/000193 中对 meeting_rooms 的两条 ADD COLUMN，
-- 否则全量 SQLite 迁移会在「no such table: meeting_rooms」处中断。
