package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// userProfileRepository 实现画像 facet 与刷新状态的持久化。
type userProfileRepository struct {
	db *gorm.DB
}

// NewUserProfileRepository builds the profile repository on db.
func NewUserProfileRepository(db *gorm.DB) interfaces.UserProfileRepository {
	return &userProfileRepository{db: db}
}

// ListFacets 列出某域的 facet；status 为空时只返回非 archived，按 facet_key 升序。
func (r *userProfileRepository) ListFacets(
	ctx context.Context, tenantID uint64, ownerID, domain, status string,
) ([]*types.ProfileFacet, error) {
	q := r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ?", tenantID, ownerID)
	if domain != "" {
		q = q.Where("domain = ?", domain)
	}
	if status != "" {
		q = q.Where("status = ?", status)
	} else {
		q = q.Where("status <> ?", types.ProfileStatusArchived)
	}
	var rows []*types.ProfileFacet
	if err := q.Order("domain ASC, facet_key ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// GetFacet 按 (tenant, owner, id) 取单条；不存在返回 (nil, nil)。
func (r *userProfileRepository) GetFacet(
	ctx context.Context, tenantID uint64, ownerID, id string,
) (*types.ProfileFacet, error) {
	var f types.ProfileFacet
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ? AND id = ?", tenantID, ownerID, id).
		First(&f).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// UpsertFacet 在同一 (tenant,owner,domain,key) 上 supersede。
func (r *userProfileRepository) UpsertFacet(
	ctx context.Context, f *types.ProfileFacet,
) (*types.ProfileFacet, error) {
	if f == nil {
		return nil, fmt.Errorf("nil facet")
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var live types.ProfileFacet
		err := tx.Where(
			"tenant_id = ? AND owner_id = ? AND domain = ? AND facet_key = ? AND status <> ?",
			f.TenantID, f.OwnerID, f.Domain, f.Key, types.ProfileStatusArchived).
			First(&live).Error
		switch {
		case err == nil:
			now := time.Now()
			// 用户手改/确认过，或新草稿置信度未提升：不覆盖已沉淀内容，只合并证据。
			// 否则每轮刷新都会把 active 降级成低置信 pending，画像永远沉淀不下来。
			if live.UpdatedFrom == types.ProfileOriginManual || f.Confidence <= live.Confidence {
				live.Evidence = f.Evidence
				live.EvidenceFingerprint = f.EvidenceFingerprint
				live.UpdatedAt = now
				if err := tx.Save(&live).Error; err != nil {
					return err
				}
				*f = live
				return nil
			}
			if err := tx.Model(&types.ProfileFacet{}).
				Where("id = ?", live.ID).
				Updates(map[string]interface{}{
					"status":     types.ProfileStatusArchived,
					"invalid_at": now,
					"updated_at": now,
				}).Error; err != nil {
				return err
			}
		case !errors.Is(err, gorm.ErrRecordNotFound):
			return err
		}

		if f.ID == "" {
			f.ID = uuid.NewString()
		}
		if f.ValidFrom.IsZero() {
			f.ValidFrom = time.Now()
		}
		if f.Status == "" {
			f.Status = types.ProfileStatusPending
		}
		return tx.Create(f).Error
	})
	if err != nil {
		return nil, err
	}
	return f, nil
}

// UpdateFacetValue 用户手改：value + confidence + 状态置 active，不动证据与指纹。
// label 非空时一并更新名称（仅自定义条目会传）。
func (r *userProfileRepository) UpdateFacetValue(
	ctx context.Context, tenantID uint64, ownerID, id, label, valueJSON string,
) error {
	updates := map[string]interface{}{
		"value_text":   valueJSON,
		"confidence":   1.0,
		"status":       types.ProfileStatusActive,
		"updated_from": types.ProfileOriginManual,
		"updated_at":   time.Now(),
	}
	if label != "" {
		updates["label"] = label
	}
	res := r.db.WithContext(ctx).
		Model(&types.ProfileFacet{}).
		Where("tenant_id = ? AND owner_id = ? AND id = ?", tenantID, ownerID, id).
		Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// ArchiveFacet 归档一条。
func (r *userProfileRepository) ArchiveFacet(
	ctx context.Context, tenantID uint64, ownerID, id string, at time.Time,
) error {
	return r.db.WithContext(ctx).
		Model(&types.ProfileFacet{}).
		Where("tenant_id = ? AND owner_id = ? AND id = ?", tenantID, ownerID, id).
		Updates(map[string]interface{}{
			"status":     types.ProfileStatusArchived,
			"invalid_at": at,
			"updated_at": at,
		}).Error
}

// ConfirmFacet 用户确认：置 active 并标记为手动维护，后续刷新不会降级或覆盖措辞。
func (r *userProfileRepository) ConfirmFacet(
	ctx context.Context, tenantID uint64, ownerID, id string,
) error {
	res := r.db.WithContext(ctx).
		Model(&types.ProfileFacet{}).
		Where("tenant_id = ? AND owner_id = ? AND id = ?", tenantID, ownerID, id).
		Updates(map[string]interface{}{
			"status":       types.ProfileStatusActive,
			"updated_from": types.ProfileOriginManual,
			"updated_at":   time.Now(),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// GetRefreshState 取刷新状态；不存在返回 (nil, nil)。
func (r *userProfileRepository) GetRefreshState(
	ctx context.Context, tenantID uint64, ownerID, source string,
) (*types.ProfileRefreshState, error) {
	var s types.ProfileRefreshState
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ? AND source = ?", tenantID, ownerID, source).
		First(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// EnsureRefreshState 取或创建。
func (r *userProfileRepository) EnsureRefreshState(
	ctx context.Context, tenantID uint64, ownerID, source string,
) (*types.ProfileRefreshState, error) {
	existing, err := r.GetRefreshState(ctx, tenantID, ownerID, source)
	if err != nil || existing != nil {
		return existing, err
	}
	s := &types.ProfileRefreshState{
		ID:       uuid.NewString(),
		TenantID: tenantID,
		OwnerID:  ownerID,
		Source:   source,
	}
	if err := r.db.WithContext(ctx).Create(s).Error; err != nil {
		// 唯一索引竞争：重查。
		if again, e2 := r.GetRefreshState(ctx, tenantID, ownerID, source); e2 == nil && again != nil {
			return again, nil
		}
		return nil, err
	}
	return s, nil
}

// MarkDirty 只置 dirty 标记。
func (r *userProfileRepository) MarkDirty(
	ctx context.Context, tenantID uint64, ownerID, source string,
) error {
	if _, err := r.EnsureRefreshState(ctx, tenantID, ownerID, source); err != nil {
		return err
	}
	return r.db.WithContext(ctx).
		Model(&types.ProfileRefreshState{}).
		Where("tenant_id = ? AND owner_id = ? AND source = ?", tenantID, ownerID, source).
		Updates(map[string]interface{}{"dirty": true, "updated_at": time.Now()}).Error
}

// ClaimRefresh 认领一批 dirty 且租约过期的行（两步 CAS，PG/SQLite 共用）。
func (r *userProfileRepository) ClaimRefresh(
	ctx context.Context, now time.Time, leaseTTL time.Duration, limit int,
) ([]*types.ProfileRefreshState, error) {
	if limit <= 0 {
		limit = 20
	}
	leaseBefore := now.Add(-leaseTTL)

	var candidates []*types.ProfileRefreshState
	if err := r.db.WithContext(ctx).
		Where("dirty = ? AND (inflight_at IS NULL OR inflight_at < ?)", true, leaseBefore).
		Order("updated_at ASC").
		Limit(limit).
		Find(&candidates).Error; err != nil {
		return nil, err
	}

	claimed := make([]*types.ProfileRefreshState, 0, len(candidates))
	for _, c := range candidates {
		res := r.db.WithContext(ctx).
			Model(&types.ProfileRefreshState{}).
			Where("id = ? AND dirty = ? AND (inflight_at IS NULL OR inflight_at < ?)", c.ID, true, leaseBefore).
			Updates(map[string]interface{}{"inflight_at": now, "updated_at": now})
		if res.Error != nil {
			return nil, res.Error
		}
		if res.RowsAffected == 1 {
			c.InflightAt = &now
			claimed = append(claimed, c)
		}
	}
	return claimed, nil
}

// ReleaseRefresh 刷新结束：refreshAt 非空则清 dirty + 写 last_refresh_at；为空只清 inflight。
func (r *userProfileRepository) ReleaseRefresh(
	ctx context.Context, ids []string, refreshAt *time.Time, cursor string,
) error {
	if len(ids) == 0 {
		return nil
	}
	updates := map[string]interface{}{"inflight_at": nil, "updated_at": time.Now()}
	if refreshAt != nil {
		updates["dirty"] = false
		updates["last_refresh_at"] = *refreshAt
		updates["last_source_cursor"] = cursor
	}
	return r.db.WithContext(ctx).
		Model(&types.ProfileRefreshState{}).
		Where("id IN ?", ids).
		Updates(updates).Error
}
