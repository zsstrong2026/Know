-- Migration: 000185_meeting_discussion_session
-- Description: 会议室记录讨论后台会话 id（技能/沙箱需要库中真实存在的会话行）
--
-- 会议发言默认运行在内存态会话上；一旦参会智能体启用技能，沙箱分配会按
-- session id 回读会话行，临时造的 uuid 会直接失败在「session not found」。
-- 会话在首次需要带沙箱的发言时懒创建，之后复用，避免每轮发言留下孤儿会话。

ALTER TABLE meeting_rooms ADD COLUMN IF NOT EXISTS discussion_session_id varchar(36) NOT NULL DEFAULT '';
