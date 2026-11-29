-- Migration: 000183_meeting_echo_article_session
-- Description: 回音壁文章记录其后台会话 id（重新生成时复用同一条隐藏会话）
--
-- 回音壁执行 AgentQA 时必须传一个库里真实存在的会话：沙箱分配会按 session id
-- 回读会话行，临时造的 uuid 会直接失败在「session not found」。
-- 会话在首次生成时懒创建，之后重新生成复用，避免每次重试都留一条孤儿会话。

ALTER TABLE meeting_echo_articles ADD COLUMN IF NOT EXISTS session_id varchar(36) NOT NULL DEFAULT '';
