-- Migration: 000204_sop_retire_trigger_task (down)
-- 独立触发任务已产品下线，删除的表与模板改造不随回滚恢复。
-- 如需恢复旧功能，请回退到 000203 对应的应用版本并手工重建 sop_trigger_tasks 相关表。

SELECT 1;
