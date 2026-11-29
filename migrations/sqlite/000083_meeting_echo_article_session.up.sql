-- Migration: 000083_meeting_echo_article_session（PostgreSQL 000183 的 SQLite 对应实现）
-- Description: 回音壁文章记录后台会话 id（重新生成复用同一条隐藏会话）

ALTER TABLE meeting_echo_articles ADD COLUMN session_id VARCHAR(36) NOT NULL DEFAULT '';
