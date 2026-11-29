package repository

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type meetingEchoArticleRepository struct {
	db *gorm.DB
}

// NewMeetingEchoArticleRepository 构造回音壁文章仓储。
func NewMeetingEchoArticleRepository(db *gorm.DB) interfaces.MeetingEchoArticleRepository {
	return &meetingEchoArticleRepository{db: db}
}

func (r *meetingEchoArticleRepository) GetByRecording(
	ctx context.Context, recordingID string,
) (*types.MeetingEchoArticle, error) {
	var article types.MeetingEchoArticle
	err := r.db.WithContext(ctx).
		Where("recording_id = ?", recordingID).
		First(&article).Error
	if err != nil {
		return nil, err
	}
	return &article, nil
}

// Upsert 按 recording_id 覆盖：一条回声只保留最新一篇。
func (r *meetingEchoArticleRepository) Upsert(
	ctx context.Context, article *types.MeetingEchoArticle,
) error {
	// 冲突时保留原 id（外部可能已经拿到它），其余字段整行刷新。
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "recording_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"tenant_id", "owner_id", "status", "agent_id", "agent_name",
			"skill_names", "markdown", "error_message",
			"saved_item_id", "saved_title", "session_id", "updated_at",
		}),
	}).Create(article).Error
}

func (r *meetingEchoArticleRepository) UpdateStatusIf(
	ctx context.Context, articleID string, from []string, fields map[string]any,
) (bool, error) {
	res := r.db.WithContext(ctx).
		Model(&types.MeetingEchoArticle{}).
		Where("id = ? AND status IN ?", articleID, from).
		Updates(fields)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (r *meetingEchoArticleRepository) MarkSaved(
	ctx context.Context, recordingID, itemID, title string,
) error {
	return r.db.WithContext(ctx).
		Model(&types.MeetingEchoArticle{}).
		Where("recording_id = ?", recordingID).
		Updates(map[string]any{
			"saved_item_id": itemID,
			"saved_title":   title,
		}).Error
}

func (r *meetingEchoArticleRepository) SetSessionID(
	ctx context.Context, articleID, sessionID string,
) error {
	return r.db.WithContext(ctx).
		Model(&types.MeetingEchoArticle{}).
		Where("id = ?", articleID).
		Update("session_id", sessionID).Error
}
