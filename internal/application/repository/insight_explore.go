package repository

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// 个性探索仓储：每个查询都带 tenant_id + owner_id，不提供只按 id 查的入口。

// CountExploreDirections 统计当前用户未删除的方向数（上限校验用）。
func (r *insightRepository) CountExploreDirections(
	ctx context.Context, tenantID uint64, ownerID string,
) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&types.InsightExploreDirection{}).
		Where("tenant_id = ? AND owner_id = ?", tenantID, ownerID).
		Count(&count).Error
	return count, err
}

// CountExploreDirectionsUnscoped 统计含已删除的全部方向：用于判断是否已经种入过内置方向。
func (r *insightRepository) CountExploreDirectionsUnscoped(
	ctx context.Context, tenantID uint64, ownerID string,
) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Unscoped().Model(&types.InsightExploreDirection{}).
		Where("tenant_id = ? AND owner_id = ?", tenantID, ownerID).
		Count(&count).Error
	return count, err
}

// ListExploreDirections 列出未删除的方向，按创建时间升序（内置在前）。
func (r *insightRepository) ListExploreDirections(
	ctx context.Context, tenantID uint64, ownerID string,
) ([]*types.InsightExploreDirection, error) {
	var dirs []*types.InsightExploreDirection
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ?", tenantID, ownerID).
		Order("created_at ASC").
		Find(&dirs).Error
	if err != nil {
		return nil, err
	}
	return dirs, nil
}

// GetExploreDirection 按 (tenant, owner, id) 取未删除的方向。
func (r *insightRepository) GetExploreDirection(
	ctx context.Context, tenantID uint64, ownerID, id string,
) (*types.InsightExploreDirection, error) {
	var dir types.InsightExploreDirection
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ? AND id = ?", tenantID, ownerID, id).
		First(&dir).Error
	if err != nil {
		return nil, err
	}
	return &dir, nil
}

// FindExploreDirectionByName 按名称找未删除的方向（新建/改名去重）。
func (r *insightRepository) FindExploreDirectionByName(
	ctx context.Context, tenantID uint64, ownerID, name string,
) (*types.InsightExploreDirection, error) {
	var dir types.InsightExploreDirection
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ? AND name = ?", tenantID, ownerID, name).
		First(&dir).Error
	if err != nil {
		return nil, err
	}
	return &dir, nil
}

// FindUnscopedExploreDirection 含已删除方向查找：恢复内置方向时复活旧行，避免重复插入。
func (r *insightRepository) FindUnscopedExploreDirection(
	ctx context.Context, tenantID uint64, ownerID, name string,
) (*types.InsightExploreDirection, error) {
	var dir types.InsightExploreDirection
	err := r.db.WithContext(ctx).Unscoped().
		Where("tenant_id = ? AND owner_id = ? AND name = ? AND source = ?",
			tenantID, ownerID, name, types.InsightExploreSourceBuiltin).
		First(&dir).Error
	if err != nil {
		return nil, err
	}
	return &dir, nil
}

// CreateExploreDirection 插入方向。
func (r *insightRepository) CreateExploreDirection(
	ctx context.Context, tenantID uint64, ownerID string, dir *types.InsightExploreDirection,
) error {
	dir.TenantID = tenantID
	dir.OwnerID = ownerID
	return r.db.WithContext(ctx).Create(dir).Error
}

// UpdateExploreDirection 更新名称、说明、意图；来源与内置标记不随请求变化。
func (r *insightRepository) UpdateExploreDirection(
	ctx context.Context, tenantID uint64, ownerID string, dir *types.InsightExploreDirection,
) error {
	return r.db.WithContext(ctx).
		Model(&types.InsightExploreDirection{}).
		Where("tenant_id = ? AND owner_id = ? AND id = ?", tenantID, ownerID, dir.ID).
		Updates(map[string]interface{}{
			"name":        dir.Name,
			"description": dir.Description,
			"intent":      dir.Intent,
			"updated_at":  time.Now(),
		}).Error
}

// DeleteExploreDirection 软删方向；结果由服务层硬删。
func (r *insightRepository) DeleteExploreDirection(
	ctx context.Context, tenantID uint64, ownerID, id string,
) error {
	return r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ? AND id = ?", tenantID, ownerID, id).
		Delete(&types.InsightExploreDirection{}).Error
}

// RestoreExploreDirection 复活被软删的内置方向。
func (r *insightRepository) RestoreExploreDirection(
	ctx context.Context, tenantID uint64, ownerID, id string,
) error {
	return r.db.WithContext(ctx).Unscoped().
		Model(&types.InsightExploreDirection{}).
		Where("tenant_id = ? AND owner_id = ? AND id = ?", tenantID, ownerID, id).
		Updates(map[string]interface{}{"deleted_at": nil, "updated_at": time.Now()}).Error
}

// CreateExploreResult 插入一次探索结果。
func (r *insightRepository) CreateExploreResult(
	ctx context.Context, tenantID uint64, ownerID string, result *types.InsightExploreResult,
) error {
	result.TenantID = tenantID
	result.OwnerID = ownerID
	return r.db.WithContext(ctx).Create(result).Error
}

// GetExploreResult 按 (tenant, owner, id) 取结果。
func (r *insightRepository) GetExploreResult(
	ctx context.Context, tenantID uint64, ownerID, id string,
) (*types.InsightExploreResult, error) {
	var result types.InsightExploreResult
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ? AND id = ?", tenantID, ownerID, id).
		First(&result).Error
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// ListExploreResultsByDirection 按方向列出结果（倒序）；limit<=0 表示不限制。
func (r *insightRepository) ListExploreResultsByDirection(
	ctx context.Context, tenantID uint64, ownerID, directionID string, limit int,
) ([]*types.InsightExploreResult, error) {
	var items []*types.InsightExploreResult
	q := r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ? AND direction_id = ?", tenantID, ownerID, directionID).
		Order("created_at DESC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	if err := q.Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// UpdateExploreResultFields 局部更新结果；fields 由服务层构造。
func (r *insightRepository) UpdateExploreResultFields(
	ctx context.Context, tenantID uint64, ownerID, id string, fields map[string]interface{},
) error {
	fields["updated_at"] = time.Now()
	return r.db.WithContext(ctx).
		Model(&types.InsightExploreResult{}).
		Where("tenant_id = ? AND owner_id = ? AND id = ?", tenantID, ownerID, id).
		Updates(fields).Error
}

// DeleteExploreResult 硬删单份结果。
func (r *insightRepository) DeleteExploreResult(
	ctx context.Context, tenantID uint64, ownerID, id string,
) error {
	return r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ? AND id = ?", tenantID, ownerID, id).
		Delete(&types.InsightExploreResult{}).Error
}

// DeleteExploreResultsByDirection 删除某方向下全部结果（方向删除时同步调用）。
func (r *insightRepository) DeleteExploreResultsByDirection(
	ctx context.Context, tenantID uint64, ownerID, directionID string,
) error {
	return r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ? AND direction_id = ?", tenantID, ownerID, directionID).
		Delete(&types.InsightExploreResult{}).Error
}
