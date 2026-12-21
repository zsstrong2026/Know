-- Migration: 000210_insight_explore
-- Description: 墨匣「洞察 · 个性探索」：探索方向与探索结果
--
-- 归属口径与洞察其它表一致：tenant_id + owner_id，同 workspace 其他成员（含 Admin）不可见。
-- 方向软删（deleted_at），结果按方向级联硬删；「恢复内置方向」会把软删的内置方向复活。

CREATE TABLE IF NOT EXISTS insight_explore_directions (
  id          varchar(36)  NOT NULL,
  tenant_id   bigint       NOT NULL,
  owner_id    varchar(36)  NOT NULL,
  name        varchar(40)  NOT NULL,
  description text         NOT NULL DEFAULT '',
  intent      varchar(16)  NOT NULL DEFAULT 'interest',
  source      varchar(16)  NOT NULL DEFAULT 'custom',
  created_at  timestamptz  NOT NULL,
  updated_at  timestamptz  NOT NULL,
  deleted_at  timestamptz,
  PRIMARY KEY (tenant_id, owner_id, id)
);

CREATE INDEX IF NOT EXISTS idx_insight_explore_directions_owner
  ON insight_explore_directions (tenant_id, owner_id);

CREATE TABLE IF NOT EXISTS insight_explore_results (
  id           varchar(36)  PRIMARY KEY,
  tenant_id    bigint       NOT NULL,
  owner_id     varchar(36)  NOT NULL,
  direction_id varchar(36)  NOT NULL,
  status       varchar(16)  NOT NULL DEFAULT 'generating',
  stage        varchar(24)  NOT NULL DEFAULT 'queries',
  progress     int          NOT NULL DEFAULT 0,
  web          boolean      NOT NULL DEFAULT false,
  queries_json jsonb        NOT NULL DEFAULT '[]'::jsonb,
  content_json jsonb,
  snapshot_json jsonb       NOT NULL DEFAULT '{}'::jsonb,
  error        text         NOT NULL DEFAULT '',
  model_id     varchar(64)  NOT NULL DEFAULT '',
  created_at   timestamptz  NOT NULL,
  updated_at   timestamptz  NOT NULL,
  finished_at  timestamptz
);

CREATE INDEX IF NOT EXISTS idx_insight_explore_results_owner_direction
  ON insight_explore_results (tenant_id, owner_id, direction_id, created_at DESC);
