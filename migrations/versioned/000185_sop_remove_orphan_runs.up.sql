-- Migration: 000185_sop_remove_orphan_runs
-- Description: 清理「关联事项为空/已删除」的 SOP 运行记录（含节点运行与产物）
--
-- 事项未关联（item_id = ''）或事项已被删除（软删/不存在）的运行，在运行记录页
-- 只能显示「关联事项 —」，既无法回看事项，也继续占用运行统计。这里按存量数据
-- 做一次性清理；后续由删除事项接口（DeleteRunsByItem）级联清理，不再沉淀孤儿。
--
-- sop_node_runs 无软删（运行历史不可变），必须物理删除；sop_runs / sop_artifacts
-- 的既有软删行同样一并物理清理，避免留下仍指向已删运行的附属数据。

DELETE FROM sop_artifacts
WHERE run_id IN (
    SELECT r.id FROM sop_runs r
    LEFT JOIN sop_items i ON i.id = r.item_id
    WHERE r.item_id = '' OR i.id IS NULL OR i.deleted_at IS NOT NULL
);

DELETE FROM sop_node_runs
WHERE run_id IN (
    SELECT r.id FROM sop_runs r
    LEFT JOIN sop_items i ON i.id = r.item_id
    WHERE r.item_id = '' OR i.id IS NULL OR i.deleted_at IS NOT NULL
);

DELETE FROM sop_runs
WHERE id IN (
    SELECT r.id FROM sop_runs r
    LEFT JOIN sop_items i ON i.id = r.item_id
    WHERE r.item_id = '' OR i.id IS NULL OR i.deleted_at IS NOT NULL
);
