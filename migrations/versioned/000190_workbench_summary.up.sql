-- Migration: 000190_workbench_summary
-- Description: 墨匣「总结」：总结方案（可复用配置）与总结记录（不可变快照）。
--
-- 复用 workbench_templates 作为模板来源：给模板补一列纯文本，
-- 总结生成时不需要解析 Y.Doc；存量行空串，由前端保存模板时懒回填。
-- 两张新表与其它工作台资源一致，按 tenant_id + owner_id 隔离。

ALTER TABLE workbench_templates
  ADD COLUMN IF NOT EXISTS text_content text NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS workbench_summary_plans (
  id              varchar(36) PRIMARY KEY,
  tenant_id       bigint      NOT NULL,
  owner_id        varchar(36) NOT NULL,
  name            varchar(60) NOT NULL,
  -- builtin：内置模板快照随创建请求提交；user：运行时读取模板最新正文
  template_source varchar(16) NOT NULL DEFAULT 'builtin',
  template_id     varchar(36),
  template_name   varchar(60) NOT NULL DEFAULT '',
  template_text   text        NOT NULL DEFAULT '',
  -- updated_at / created_at：按哪个时间字段圈定文档
  date_field      varchar(16) NOT NULL DEFAULT 'updated_at',
  default_range   varchar(16) NOT NULL DEFAULT 'week',
  tag_mode        varchar(8)  NOT NULL DEFAULT 'any',
  -- JSON 数组字符串，如 ["tag-uuid1","tag-uuid2"]；空数组表示不按标签过滤
  tag_ids         text        NOT NULL DEFAULT '[]',
  instruction     text        NOT NULL DEFAULT '',
  output_language varchar(16) NOT NULL DEFAULT 'zh-CN',
  model_id        varchar(36) NOT NULL DEFAULT '',
  created_at      timestamp with time zone NOT NULL DEFAULT now(),
  updated_at      timestamp with time zone NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_wsp_owner_updated
  ON workbench_summary_plans (tenant_id, owner_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS workbench_summary_runs (
  id           varchar(36) PRIMARY KEY,
  tenant_id    bigint      NOT NULL,
  owner_id     varchar(36) NOT NULL,
  -- 方案删除后历史记录仍然可读，因此只做溯源、不建外键
  plan_id      varchar(36),
  plan_name    varchar(60) NOT NULL DEFAULT '',
  title        text        NOT NULL DEFAULT '',
  -- running / done / partial / cancelled / failed
  status       varchar(16) NOT NULL DEFAULT 'running',
  -- 生成的 Markdown 快照；失败或取消时保留已生成的部分
  content      text        NOT NULL DEFAULT '',
  message      text        NOT NULL DEFAULT '',
  error        text        NOT NULL DEFAULT '',
  date_field   varchar(16) NOT NULL DEFAULT 'updated_at',
  range_start  varchar(10) NOT NULL DEFAULT '',
  range_end    varchar(10) NOT NULL DEFAULT '',
  timezone     varchar(64) NOT NULL DEFAULT '',
  docs_total   integer     NOT NULL DEFAULT 0,
  docs_used    integer     NOT NULL DEFAULT 0,
  model_id     varchar(36) NOT NULL DEFAULT '',
  created_at   timestamp with time zone NOT NULL DEFAULT now(),
  finished_at  timestamp with time zone
);

-- 历史列表按创建时间倒序取最近 100 条
CREATE INDEX IF NOT EXISTS idx_wsr_owner_created
  ON workbench_summary_runs (tenant_id, owner_id, created_at DESC);
