package interfaces

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// MeetingEchoArticleRepository 负责回音壁文章的持久化。
//
// 一条回声一行（recording_id 唯一），重新生成即覆盖；归属校验由服务层先做，
// 仓储方法本身不再重复判定 tenant/owner。
type MeetingEchoArticleRepository interface {
	// GetByRecording 按回声取当前文章；没有记录时返回 gorm.ErrRecordNotFound。
	GetByRecording(ctx context.Context, recordingID string) (*types.MeetingEchoArticle, error)
	// Upsert 插入或按 recording_id 覆盖一行。
	Upsert(ctx context.Context, article *types.MeetingEchoArticle) error
	// UpdateStatusIf 条件更新状态：只有当前状态在 from 里才写入 fields。
	// 返回 false 表示状态已被别的请求推进，调用方应重新读取。
	UpdateStatusIf(
		ctx context.Context, articleID string, from []string, fields map[string]any,
	) (bool, error)
	// MarkSaved 记录「已保存为墨匣文档」的回指信息。
	MarkSaved(ctx context.Context, recordingID, itemID, title string) error
	// SetSessionID 记录（或更新）回音壁后台会话 id，供重新生成时复用。
	SetSessionID(ctx context.Context, articleID, sessionID string) error
}
