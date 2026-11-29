-- Migration: 000182_meeting_recording_untitled_title
-- Description: 清空历史回声标题里的硬编码占位名
--
-- 旧实现新建记录时把空标题写成「未命名会议」，于是中文占位名会出现在英文
-- 等其它语言的界面里，且用户点开标题时看到的是这个假名字而不是空。
-- 现在占位名由前端按界面语言渲染（workbench.meeting.untitled = 未命名回声），
-- 库里只应存用户真正填过的标题，所以把历史占位名回填成空串。

UPDATE meeting_recordings SET title = '' WHERE title = '未命名会议';
