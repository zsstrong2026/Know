-- 回滚推送审计渠道列（SQLite 3.35+ 支持 DROP COLUMN）。

ALTER TABLE im_push_log DROP COLUMN channel_id;
