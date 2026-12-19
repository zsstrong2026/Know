-- 回滚条件路由 route 列（SQLite 3.35+ 支持 DROP COLUMN）。

ALTER TABLE sop_node_runs DROP COLUMN route;
