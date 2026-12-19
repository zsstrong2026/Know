-- 条件路由：节点运行记录 route 标签列。口径见 versioned/000205_sop_conditional_routing.up.sql。

ALTER TABLE sop_node_runs ADD COLUMN route varchar(100) NOT NULL DEFAULT '';
