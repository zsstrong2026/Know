-- 可逆：down 直接删列，已创建的讨论会话行不受影响（只是不再被房间引用）。
ALTER TABLE meeting_rooms DROP COLUMN IF EXISTS discussion_session_id;
