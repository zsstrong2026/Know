-- Migration: 000116_insight_self_versions (down)
-- SQLite 3.35+ 支持 DROP COLUMN。

DROP INDEX IF EXISTS idx_insight_self_change_messages_thread;
DROP TABLE IF EXISTS insight_self_change_messages;
DROP INDEX IF EXISTS uq_insight_self_change_owner;
DROP TABLE IF EXISTS insight_self_change;
DROP INDEX IF EXISTS idx_insight_self_versions_owner;
DROP INDEX IF EXISTS uq_insight_self_versions_owner_no;
DROP TABLE IF EXISTS insight_self_versions;
DROP INDEX IF EXISTS idx_insight_self_messages_version;
ALTER TABLE insight_self_messages DROP COLUMN version_id;
ALTER TABLE insight_self DROP COLUMN version_seq;
