-- Migration: 000181_meeting_echo_articles
-- Description: 回音壁文章（一条回声只保留最新一篇，历史由墨匣文档承载）

CREATE TABLE IF NOT EXISTS meeting_echo_articles (
  id            varchar(36) PRIMARY KEY,
  recording_id  varchar(36) NOT NULL,
  tenant_id     bigint      NOT NULL,
  owner_id      varchar(64) NOT NULL,
  status        varchar(16) NOT NULL,
  agent_id      varchar(36) NOT NULL DEFAULT '',
  agent_name    varchar(128) NOT NULL DEFAULT '',
  skill_names   jsonb,
  markdown      text        NOT NULL DEFAULT '',
  error_message text        NOT NULL DEFAULT '',
  saved_item_id varchar(36) NOT NULL DEFAULT '',
  saved_title   varchar(255) NOT NULL DEFAULT '',
  created_at    timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at    timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- 生成接口按 recording_id 覆盖写，唯一索引同时充当幂等键。
CREATE UNIQUE INDEX IF NOT EXISTS uq_mea_recording
  ON meeting_echo_articles (recording_id);
CREATE INDEX IF NOT EXISTS idx_mea_owner
  ON meeting_echo_articles (tenant_id, owner_id);
