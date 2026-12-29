-- Migration: 000219_insight_self_versions
-- Description: 自我洞悉历史版本（不可变快照）、按版本隔离的追问，以及「我的改变」最新分析
--
-- 口径：同一用户每次生成成功保存一版不可变快照，版本号单调递增；
-- 追问消息挂到具体版本；「我的改变」每人只保留最新一份（覆盖更新）。

-- 版本号计数器：删除版本不回退，避免版本号被复用。
ALTER TABLE insight_self ADD COLUMN IF NOT EXISTS version_seq int NOT NULL DEFAULT 0;

-- 追问消息归属到具体版本；旧消息由服务层迁移到第 1 版。
ALTER TABLE insight_self_messages ADD COLUMN IF NOT EXISTS version_id varchar(36) NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_insight_self_messages_version
  ON insight_self_messages (tenant_id, owner_id, version_id, created_at);

CREATE TABLE IF NOT EXISTS insight_self_versions (
  id           varchar(36) PRIMARY KEY,
  tenant_id    bigint      NOT NULL,
  owner_id     varchar(36) NOT NULL,
  version_no   int         NOT NULL,
  content_json jsonb,
  meta_json    jsonb,
  model_id     varchar(64) NOT NULL DEFAULT '',
  created_at   timestamptz NOT NULL
);

-- 同一用户版本号唯一；列表按版本号倒序取最近 20 版。
CREATE UNIQUE INDEX IF NOT EXISTS uq_insight_self_versions_owner_no
  ON insight_self_versions (tenant_id, owner_id, version_no);
CREATE INDEX IF NOT EXISTS idx_insight_self_versions_owner
  ON insight_self_versions (tenant_id, owner_id, version_no DESC);

CREATE TABLE IF NOT EXISTS insight_self_change (
  id            varchar(36) PRIMARY KEY,
  tenant_id     bigint      NOT NULL,
  owner_id      varchar(36) NOT NULL,
  status        varchar(24) NOT NULL DEFAULT 'idle',
  content_json  jsonb,
  model_id      varchar(64) NOT NULL DEFAULT '',
  versions_json jsonb,
  error         text        NOT NULL DEFAULT '',
  created_at    timestamptz NOT NULL,
  updated_at    timestamptz NOT NULL
);

-- 每人只保留最新一份「我的改变」分析报告。
CREATE UNIQUE INDEX IF NOT EXISTS uq_insight_self_change_owner
  ON insight_self_change (tenant_id, owner_id);

CREATE TABLE IF NOT EXISTS insight_self_change_messages (
  id         varchar(36) PRIMARY KEY,
  tenant_id  bigint      NOT NULL,
  owner_id   varchar(36) NOT NULL,
  role       varchar(16) NOT NULL,
  content    text        NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_insight_self_change_messages_thread
  ON insight_self_change_messages (tenant_id, owner_id, created_at);
