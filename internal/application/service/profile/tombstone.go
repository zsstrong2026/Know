package profile

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// profileTombstone 记录被用户遗忘/拒绝的 facet 指纹，防止被重新推导出来。
// 只存指纹不存原文，与记忆 tombstone 同口径。
type profileTombstone struct {
	db *gorm.DB
}

// NewTombstoneRecorder 构造遗忘指纹记录器。
func NewTombstoneRecorder(db *gorm.DB) TombstoneRecorder {
	return &profileTombstone{db: db}
}

// Remember 记录一条被遗忘的 facet（唯一索引冲突视为已记录）。
func (t *profileTombstone) Remember(
	ctx context.Context, tenantID uint64, ownerID, facetKey, fingerprint string,
) error {
	if t == nil || t.db == nil || fingerprint == "" {
		return nil
	}
	rec := &memProfileTombstone{
		ID:          uuid.NewString(),
		TenantID:    tenantID,
		OwnerID:     ownerID,
		FacetKey:    facetKey,
		Fingerprint: fingerprint,
		CreatedAt:   time.Now(),
	}
	return t.db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(rec).Error
}

// Forgotten 报告某 facet 的某指纹是否已被遗忘。
func (t *profileTombstone) Forgotten(
	ctx context.Context, tenantID uint64, ownerID, facetKey, fingerprint string,
) (bool, error) {
	if t == nil || t.db == nil || fingerprint == "" {
		return false, nil
	}
	var n int64
	err := t.db.WithContext(ctx).Model(&memProfileTombstone{}).
		Where("tenant_id = ? AND owner_id = ? AND facet_key = ? AND fingerprint = ?",
			tenantID, ownerID, facetKey, fingerprint).
		Count(&n).Error
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// memProfileTombstone 是 tombstone 表模型。
type memProfileTombstone struct {
	ID          string    `gorm:"type:varchar(36);primaryKey"`
	TenantID    uint64    `gorm:"column:tenant_id;not null;uniqueIndex:uniq_profile_tomb,priority:1"`
	OwnerID     string    `gorm:"column:owner_id;type:varchar(36);not null;uniqueIndex:uniq_profile_tomb,priority:2"`
	FacetKey    string    `gorm:"column:facet_key;type:varchar(64);not null;uniqueIndex:uniq_profile_tomb,priority:3"`
	Fingerprint string    `gorm:"column:fingerprint;type:varchar(64);not null;uniqueIndex:uniq_profile_tomb,priority:4"`
	CreatedAt   time.Time `gorm:"column:created_at"`
}

func (memProfileTombstone) TableName() string { return "user_profile_tombstones" }
