-- Migration: 000200_sop_item_schedule
-- Description: 事项级定时调度字段组（两阶段挂载：加入定时清单 → 待配置 → 启用/暂停）
--
-- 口径：
--   schedule_status = ''           未加入定时清单（普通事项，行为完全不变）
--   schedule_status = 'unconfigured' 已加入但还没配频率（列表里显示「待配置」）
--   schedule_status = 'enabled'    已配置且在跑
--   schedule_status = 'paused'     手动暂停，或连败 3 次自动暂停，或事项进终态自动暂停
-- 复用项目级批量触发（sop_trigger_configs）同构的频率字段，前端同一套 7 档控件 + 5 段 cron。
-- schedule_success_count 只统计 trigger_kind='item_schedule' 且 status='succeeded' 的轮次，
-- 手动立即运行、API、子流程都不计入，避免「成功次数」虚高。

ALTER TABLE sop_items ADD COLUMN IF NOT EXISTS schedule_status varchar(16) NOT NULL DEFAULT '';
ALTER TABLE sop_items ADD COLUMN IF NOT EXISTS schedule_mode varchar(16) NOT NULL DEFAULT '';
ALTER TABLE sop_items ADD COLUMN IF NOT EXISTS schedule_interval_key varchar(16) NOT NULL DEFAULT '';
ALTER TABLE sop_items ADD COLUMN IF NOT EXISTS schedule_cron varchar(100) NOT NULL DEFAULT '';
ALTER TABLE sop_items ADD COLUMN IF NOT EXISTS schedule_timezone varchar(64) NOT NULL DEFAULT 'Asia/Shanghai';
ALTER TABLE sop_items ADD COLUMN IF NOT EXISTS schedule_once_at timestamptz;
ALTER TABLE sop_items ADD COLUMN IF NOT EXISTS schedule_last_run_at timestamptz;
ALTER TABLE sop_items ADD COLUMN IF NOT EXISTS schedule_next_run_at timestamptz;
ALTER TABLE sop_items ADD COLUMN IF NOT EXISTS schedule_consecutive_fails integer NOT NULL DEFAULT 0;
ALTER TABLE sop_items ADD COLUMN IF NOT EXISTS schedule_success_count bigint NOT NULL DEFAULT 0;
ALTER TABLE sop_items ADD COLUMN IF NOT EXISTS schedule_owner varchar(200) NOT NULL DEFAULT '';
ALTER TABLE sop_items ADD COLUMN IF NOT EXISTS schedule_added_at timestamptz;
-- 跳过留痕：重叠不补跑、事项闭环自动暂停都只记最近一次，不落 run 记录。
-- 运行记录页顶部的「跳过提示条」按 24h 内 schedule_skip_at 计数并列出原因。
ALTER TABLE sop_items ADD COLUMN IF NOT EXISTS schedule_skip_at timestamptz;
ALTER TABLE sop_items ADD COLUMN IF NOT EXISTS schedule_skip_reason varchar(32) NOT NULL DEFAULT '';

-- 调度器每 30s 扫到期项：WHERE schedule_status='enabled' AND schedule_next_run_at <= now()
CREATE INDEX IF NOT EXISTS ix_sop_items_schedule_due
    ON sop_items(schedule_status, schedule_next_run_at);
