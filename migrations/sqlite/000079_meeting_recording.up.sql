-- Migration: 000079_meeting_recording（PostgreSQL 000179 的 SQLite 对应实现）
-- Description: 会议记录（录音转写 / 纪要 / 事项候选）
-- 类型映射：timestamptz→datetime、jsonb→TEXT。
-- 部分索引（WHERE deleted_at IS NULL / WHERE audio_expires_at IS NOT NULL）在
-- SQLite 下改为普通索引：去掉 WHERE 子句，覆盖范围更大但结果集不变。
--
-- 归属口径：tenant_id 贯穿且所有查询强制过滤；会议记录软删 deleted_at，
-- 音频路径到期由 audio_expires_at 驱动清理（Task 17 的保留期任务）。
-- segments/speaker_map/summary_json/slice_state 存 JSON 原文：结构随模型版本演进，
-- 不建列、不做库内查询，读取侧解析到 types.MeetingSegment 等结构。
-- meeting_recording_chunks 是边录边传的旁挂表，(recording_id, seq) 唯一，
-- 重传同一片在唯一索引上冲突即幂等返回，不会产生两行。

CREATE TABLE IF NOT EXISTS meeting_recordings (
  id                varchar(36)  PRIMARY KEY,
  tenant_id         bigint       NOT NULL,
  owner_id          varchar(36)  NOT NULL,
  item_id           varchar(36)  NOT NULL,
  source            varchar(16)  NOT NULL,
  status            varchar(24)  NOT NULL,
  title             text         NOT NULL DEFAULT '',
  audio_path        text         NOT NULL DEFAULT '',
  audio_mime        varchar(64)  NOT NULL DEFAULT '',
  audio_bytes       bigint       NOT NULL DEFAULT 0,
  duration_ms       bigint       NOT NULL DEFAULT 0,
  audio_expires_at  datetime     NULL,
  language          varchar(16)  NOT NULL DEFAULT 'zh',
  asr_model_id      varchar(64)  NOT NULL DEFAULT '',
  chat_model_id     varchar(64)  NOT NULL DEFAULT '',
  hotwords          text         NOT NULL DEFAULT '',
  segments          TEXT         NULL,
  speaker_map       TEXT         NULL,
  summary_json      TEXT         NULL,
  slice_state       TEXT         NULL,
  error_code        varchar(32)  NOT NULL DEFAULT '',
  error_message     text         NOT NULL DEFAULT '',
  created_at        datetime     NOT NULL,
  updated_at        datetime     NOT NULL,
  deleted_at        datetime     NULL
);

-- 列表页热路径：本租户本人的记录按创建时间倒序。
CREATE INDEX IF NOT EXISTS idx_mr_owner_created
  ON meeting_recordings (tenant_id, owner_id, created_at DESC);
-- 详情页按 item_id 反查。
CREATE INDEX IF NOT EXISTS idx_mr_item
  ON meeting_recordings (item_id);
-- 保留期清理只扫有到期时间的行。
CREATE INDEX IF NOT EXISTS idx_mr_expiry
  ON meeting_recordings (audio_expires_at);

CREATE TABLE IF NOT EXISTS meeting_recording_chunks (
  id            varchar(36) PRIMARY KEY,
  recording_id  varchar(36) NOT NULL,
  seq           int         NOT NULL,
  start_ms      bigint      NOT NULL,
  bytes         bigint      NOT NULL,
  storage_path  text        NOT NULL,
  created_at    datetime    NOT NULL,
  CONSTRAINT uq_mrc_recording_seq UNIQUE (recording_id, seq)
);

CREATE INDEX IF NOT EXISTS idx_mrc_recording
  ON meeting_recording_chunks (recording_id, seq);
