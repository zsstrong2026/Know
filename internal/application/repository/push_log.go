package repository

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// pushLog 是 im_push_log 表的 gorm 模型。
type pushLog struct {
	ID         string    `gorm:"type:varchar(36);primaryKey"`
	TenantID   uint64    `gorm:"column:tenant_id;not null;index:idx_im_push_log_owner,priority:1"`
	OwnerID    string    `gorm:"column:owner_id;type:varchar(36);not null;default:'';index:idx_im_push_log_owner,priority:2"`
	Platform   string    `gorm:"column:platform;type:varchar(20);not null;default:''"`
	IMUserID   string    `gorm:"column:im_user_id;type:varchar(128);not null;default:''"`
	Kind       string    `gorm:"column:kind;type:varchar(16);not null;default:''"`
	Outcome    string    `gorm:"column:outcome;type:varchar(24);not null;default:''"`
	Detail     string    `gorm:"column:detail;type:varchar(200);not null;default:''"`
	Text       string    `gorm:"column:text;not null;default:''"`
	SourceType string    `gorm:"column:source_type;type:varchar(32);not null;default:''"`
	SourceID   string    `gorm:"column:source_id;type:varchar(64);not null;default:''"`
	CreatedAt  time.Time `gorm:"column:created_at;index:idx_im_push_log_owner,priority:3"`
}

func (pushLog) TableName() string { return "im_push_log" }

// PushLogRepository 实现 im.PushAudit 并读回审计。
type PushLogRepository struct {
	db *gorm.DB
}

// NewPushLogRepository 构造推送审计仓储。
func NewPushLogRepository(db *gorm.DB) *PushLogRepository {
	return &PushLogRepository{db: db}
}

// WritePushLog 实现 types.PushLogWriter。审计失败只记日志，绝不影响推送。
func (r *PushLogRepository) WritePushLog(ctx context.Context, e types.PushLogEntry) {
	if r == nil || r.db == nil {
		return
	}
	rec := &pushLog{
		ID:         uuid.NewString(),
		TenantID:   e.TenantID,
		OwnerID:    e.OwnerID,
		Platform:   e.Platform,
		IMUserID:   e.IMUserID,
		Kind:       e.Kind,
		Outcome:    e.Outcome,
		Detail:     e.Detail,
		Text:       e.Text,
		SourceType: e.Ref.SourceType,
		SourceID:   e.Ref.SourceID,
		CreatedAt:  e.CreatedAt,
	}
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = time.Now()
	}
	if err := r.db.WithContext(context.WithoutCancel(ctx)).Create(rec).Error; err != nil {
		logger.Warnf(ctx, "[push_log] write audit failed: %v", err)
	}
}

// PushLogView 是读给前端的审计条目。
type PushLogView struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Outcome    string    `json:"outcome"`
	Text       string    `json:"text"`
	SourceType string    `json:"source_type"`
	SourceID   string    `json:"source_id"`
	CreatedAt  time.Time `json:"created_at"`
}

// ListByOwner 读该用户最近 days 天的推送审计，新→旧。
func (r *PushLogRepository) ListByOwner(
	ctx context.Context, tenantID uint64, ownerID string, days, limit int,
) ([]PushLogView, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	if days <= 0 {
		days = 7
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	since := time.Now().AddDate(0, 0, -days)
	var rows []pushLog
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ? AND created_at >= ?", tenantID, ownerID, since).
		Order("created_at DESC").
		Limit(limit).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]PushLogView, 0, len(rows))
	for _, x := range rows {
		out = append(out, PushLogView{
			ID: x.ID, Kind: x.Kind, Outcome: x.Outcome, Text: x.Text,
			SourceType: x.SourceType, SourceID: x.SourceID, CreatedAt: x.CreatedAt,
		})
	}
	return out, nil
}

// PurgeBefore 清理早于 t 的审计（保留窗口外的行）。
func (r *PushLogRepository) PurgeBefore(ctx context.Context, t time.Time) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	res := r.db.WithContext(ctx).Where("created_at < ?", t).Delete(&pushLog{})
	return res.RowsAffected, res.Error
}
