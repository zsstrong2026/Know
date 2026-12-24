-- Migration: 000217_compile_references
-- Description: 跨模块引用已发布编译资产：SOP 项目绑定与会议室参考资料。

ALTER TABLE sop_projects ADD COLUMN IF NOT EXISTS compile_asset_ids JSONB NOT NULL DEFAULT '[]';
ALTER TABLE meeting_rooms ADD COLUMN IF NOT EXISTS compile_asset_ids JSONB NOT NULL DEFAULT '[]';
