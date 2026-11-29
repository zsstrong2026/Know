-- 可逆：down 直接删列，已生成的会话行不受影响（只是不再被文章引用）。
ALTER TABLE meeting_echo_articles DROP COLUMN IF EXISTS session_id;
