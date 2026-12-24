package repository

import (
	"context"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type imContextTokenRepository struct {
	db *gorm.DB
}

// NewIMContextTokenRepository 构造 IM 上下文令牌仓储（实现 interfaces.IMContextTokenStore）。
func NewIMContextTokenRepository(db *gorm.DB) interfaces.IMContextTokenStore {
	return &imContextTokenRepository{db: db}
}

// SaveContextToken 按唯一键 Upsert 最新 token；空 token 直接忽略。
func (r *imContextTokenRepository) SaveContextToken(
	ctx context.Context, tenantID uint64, platform, channelID, imUserID, token string,
) error {
	if r == nil || r.db == nil {
		return nil
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return nil
	}
	rec := &types.IMContextToken{
		TenantID:     tenantID,
		Platform:     strings.TrimSpace(platform),
		ChannelID:    strings.TrimSpace(channelID),
		IMUserID:     strings.TrimSpace(imUserID),
		ContextToken: token,
		UpdatedAt:    time.Now(),
	}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "tenant_id"}, {Name: "platform"}, {Name: "channel_id"}, {Name: "im_user_id"},
		},
		DoUpdates: clause.AssignmentColumns([]string{"context_token", "updated_at"}),
	}).Create(rec).Error
}

// FindContextToken 读取 token：优先精确匹配渠道，历史数据没有渠道时回落该用户最新一条。
func (r *imContextTokenRepository) FindContextToken(
	ctx context.Context, tenantID uint64, platform, channelID, imUserID string,
) (string, error) {
	if r == nil || r.db == nil {
		return "", nil
	}
	platform = strings.TrimSpace(platform)
	channelID = strings.TrimSpace(channelID)
	imUserID = strings.TrimSpace(imUserID)
	if platform == "" || imUserID == "" {
		return "", nil
	}
	query := r.db.WithContext(ctx).
		Where("tenant_id = ? AND platform = ? AND im_user_id = ?", tenantID, platform, imUserID)
	if channelID != "" {
		var row types.IMContextToken
		err := query.Session(&gorm.Session{}).
			Where("channel_id = ?", channelID).First(&row).Error
		if err == nil && row.ContextToken != "" {
			return row.ContextToken, nil
		}
		if err != nil && err != gorm.ErrRecordNotFound {
			return "", err
		}
	}
	var latest types.IMContextToken
	err := query.Order("updated_at DESC").First(&latest).Error
	if err == gorm.ErrRecordNotFound {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return latest.ContextToken, nil
}
