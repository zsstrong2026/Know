-- Migration: 000180_meeting_recording_parts
-- Description: 回声草稿下的录音段（一次记录可含多次麦克风录音）
--
-- 一段录音对应一个独立音频对象：同一路 MediaRecorder 的分片拼出来仍是完整
-- webm，但两次开麦各有独立文件头，字节直接相接会得到坏音频，因此段与段之间
-- 只能在「结束并转写」时用 ffmpeg 重新拼接。
-- part_no 从 1 递增且不唯一：删除中间段后不重排，避免唯一索引冲突；
-- start_ms 在拼装时按顺序重算。

CREATE TABLE IF NOT EXISTS meeting_recording_parts (
  id            varchar(36) PRIMARY KEY,
  recording_id  varchar(36) NOT NULL,
  part_no       int         NOT NULL,
  start_ms      bigint      NOT NULL DEFAULT 0,
  duration_ms   bigint      NOT NULL DEFAULT 0,
  bytes         bigint      NOT NULL DEFAULT 0,
  storage_path  text        NOT NULL,
  created_at    timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- 详情页与拼装都按记录取全部段并按段号排序。
CREATE INDEX IF NOT EXISTS idx_mrp_recording_part
  ON meeting_recording_parts (recording_id, part_no);
