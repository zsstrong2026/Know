-- 独立事项开关（sop_items.context_isolated）与运行创建时冻结的快照（sop_runs.context_isolated）。
-- 默认 0/false = 共享项目上下文，存量行为不变；口径见 versioned/000220_sop_item_context_isolated.up.sql。

ALTER TABLE sop_items ADD COLUMN context_isolated BOOLEAN NOT NULL DEFAULT 0;
ALTER TABLE sop_runs ADD COLUMN context_isolated BOOLEAN NOT NULL DEFAULT 0;
