-- 主动推送审计记录实际发送渠道。口径见 versioned/000207_im_push_log_channel_id.up.sql。

ALTER TABLE im_push_log ADD COLUMN channel_id varchar(36) NOT NULL DEFAULT '';
