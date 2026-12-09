-- Migration: 000193_meeting_item_drafts
-- Description: 会议室 → SOP 工作台联动。
--
-- 1) meeting_item_drafts：会议室把讨论结果整理成结构化事项草稿，确认后同步到 SOP 项目事项。
--    同一房间可多次整理，每次一个 batch；已同步的行保留作为回链与幂等依据。
-- 2) meeting_rooms 增加来源锚点：从 SOP 事项发起会议时记录，讨论结果可回填到该事项。

CREATE TABLE IF NOT EXISTS meeting_item_drafts (
  id              varchar(36) PRIMARY KEY,
  tenant_id       bigint       NOT NULL,
  meeting_room_id varchar(36)  NOT NULL,
  batch_no        integer      NOT NULL DEFAULT 1,
  seq             integer      NOT NULL DEFAULT 0,
  title           varchar(500) NOT NULL,
  description     text,
  kind            varchar(16)  NOT NULL DEFAULT 'requirement',
  priority        varchar(4)   NOT NULL DEFAULT 'P2',
  owner           varchar(200),
  acceptance      text,
  parent_seq      integer      NOT NULL DEFAULT 0,
  status          varchar(16)  NOT NULL DEFAULT 'draft',
  project_id      varchar(36),
  item_id         varchar(36),
  synced_by       varchar(36),
  synced_at       timestamp with time zone,
  created_at      timestamp with time zone NOT NULL DEFAULT now(),
  updated_at      timestamp with time zone NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_meeting_item_drafts_room_batch_seq
  ON meeting_item_drafts (meeting_room_id, batch_no, seq);

CREATE INDEX IF NOT EXISTS idx_meeting_item_drafts_room
  ON meeting_item_drafts (meeting_room_id);

ALTER TABLE meeting_rooms ADD COLUMN IF NOT EXISTS source_kind varchar(16) NOT NULL DEFAULT '';
ALTER TABLE meeting_rooms ADD COLUMN IF NOT EXISTS source_id varchar(36) NOT NULL DEFAULT '';
