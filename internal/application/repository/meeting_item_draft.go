package repository

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

var ErrMeetingItemDraftNotFound = errors.New("meeting item draft not found")

type meetingItemDraftRepository struct{ db *gorm.DB }

func NewMeetingItemDraftRepository(db *gorm.DB) interfaces.MeetingItemDraftRepository {
	return &meetingItemDraftRepository{db: db}
}

func (r *meetingItemDraftRepository) CreateBatch(ctx context.Context, drafts []*types.MeetingItemDraft) error {
	if len(drafts) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Create(drafts).Error
}

func (r *meetingItemDraftRepository) ListByRoom(ctx context.Context, roomID string) ([]*types.MeetingItemDraft, error) {
	// 初始化为空切片而非 nil：JSON 序列化为 []，避免前端对 null 做 filter 报错
	rows := make([]*types.MeetingItemDraft, 0)
	err := r.db.WithContext(ctx).
		Where("meeting_room_id = ?", roomID).
		Order("batch_no ASC, seq ASC").Find(&rows).Error
	return rows, err
}

// ListLatestBatch 取最新批次：先求房间内最大 batch_no，再按 seq 升序取该批。
func (r *meetingItemDraftRepository) ListLatestBatch(ctx context.Context, roomID string) ([]*types.MeetingItemDraft, error) {
	maxBatch, err := r.MaxBatchNo(ctx, roomID)
	if err != nil {
		return nil, err
	}
	if maxBatch == 0 {
		return make([]*types.MeetingItemDraft, 0), nil
	}
	rows := make([]*types.MeetingItemDraft, 0)
	err = r.db.WithContext(ctx).
		Where("meeting_room_id = ? AND batch_no = ?", roomID, maxBatch).
		Order("seq ASC").Find(&rows).Error
	return rows, err
}

func (r *meetingItemDraftRepository) GetByID(ctx context.Context, id string, roomID string) (*types.MeetingItemDraft, error) {
	var d types.MeetingItemDraft
	err := r.db.WithContext(ctx).Where("id = ? AND meeting_room_id = ?", id, roomID).First(&d).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrMeetingItemDraftNotFound
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (r *meetingItemDraftRepository) Update(ctx context.Context, d *types.MeetingItemDraft) error {
	return r.db.WithContext(ctx).Save(d).Error
}

// DiscardDrafts 只作废仍未同步的草稿：已同步行保留，作为回链与幂等依据。
func (r *meetingItemDraftRepository) DiscardDrafts(ctx context.Context, roomID string) error {
	return r.db.WithContext(ctx).Model(&types.MeetingItemDraft{}).
		Where("meeting_room_id = ? AND status = ?", roomID, types.MeetingItemDraftStatusDraft).
		Updates(map[string]any{
			"status":     types.MeetingItemDraftStatusDiscarded,
			"updated_at": gorm.Expr("CURRENT_TIMESTAMP"),
		}).Error
}

func (r *meetingItemDraftRepository) MaxBatchNo(ctx context.Context, roomID string) (int, error) {
	var maxBatch int
	err := r.db.WithContext(ctx).Model(&types.MeetingItemDraft{}).
		Where("meeting_room_id = ?", roomID).
		Select("COALESCE(MAX(batch_no), 0)").Scan(&maxBatch).Error
	return maxBatch, err
}
