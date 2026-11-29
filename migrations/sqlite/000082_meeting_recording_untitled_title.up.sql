-- Migration: 000082_meeting_recording_untitled_title（PostgreSQL 000182 的 SQLite 对应实现）
-- Description: 清空历史回声标题里的硬编码占位名
--
-- 旧实现把空标题写成「未命名会议」，占位名应由前端按界面语言渲染，
-- 库里只存用户真正填过的标题。

UPDATE meeting_recordings SET title = '' WHERE title = '未命名会议';
