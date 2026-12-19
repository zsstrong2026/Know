-- Migration: 000205_sop_conditional_routing
-- Description: 条件路由：节点运行记录 route 标签列
--
-- 节点成功时上报 route（agent 经 submit_node_result.route、script 写 SOP_ROUTE_FILE、
-- action 按 route_on_success/route_on_failure），出边 when=route:<标签> 据此选择分支。

ALTER TABLE sop_node_runs ADD COLUMN IF NOT EXISTS route varchar(100) NOT NULL DEFAULT '';
