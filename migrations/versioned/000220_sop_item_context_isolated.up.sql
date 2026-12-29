-- Migration: 000220_sop_item_context_isolated
-- Description: 独立事项开关（事项级）与运行创建时冻结的快照（run 级）
--
-- 口径：
--   - context_isolated=false（默认）：沿用现状，任务书注入项目全量「项目现状」与简报；
--   - context_isolated=true：只注入项目概况、置顶决策/风险、本事项自身行与运行结论；
--   - sop_runs.context_isolated 在创建运行时从事项冻结，同一 run 所有节点按它判定。

ALTER TABLE sop_items ADD COLUMN IF NOT EXISTS context_isolated boolean NOT NULL DEFAULT false;
ALTER TABLE sop_runs ADD COLUMN IF NOT EXISTS context_isolated boolean NOT NULL DEFAULT false;
