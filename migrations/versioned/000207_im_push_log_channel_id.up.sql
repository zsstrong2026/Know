-- Migration: 000207_im_push_log_channel_id
-- Description: 主动推送审计记录实际发送渠道（按绑定 channel_id 精确路由后便于排查）

ALTER TABLE im_push_log ADD COLUMN IF NOT EXISTS channel_id varchar(36) NOT NULL DEFAULT '';
