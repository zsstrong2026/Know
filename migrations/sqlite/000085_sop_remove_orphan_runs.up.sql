-- Migration: 000085_sop_remove_orphan_runs（PostgreSQL 000185 的 SQLite 对应实现）
-- 清理「关联事项为空/已删除」的 SOP 运行记录（含节点运行与产物）。
-- sop_node_runs 无软删，必须物理删除；sop_runs / sop_artifacts 的软删行一并清理。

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
