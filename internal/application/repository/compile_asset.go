package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func (r *compileRepository) CreateAsset(ctx context.Context, asset *types.CompileAsset) error {
	return r.db.WithContext(ctx).Create(asset).Error
}

func (r *compileRepository) GetAsset(ctx context.Context, tenantID uint64, id string) (*types.CompileAsset, error) {
	var asset types.CompileAsset
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&asset).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCompileNotFound
	}
	if err != nil {
		return nil, err
	}
	return &asset, nil
}

func (r *compileRepository) ListAssets(ctx context.Context, tenantID uint64, spaceID string) ([]*types.CompileAsset, error) {
	var assets []*types.CompileAsset
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND space_id = ?", tenantID, spaceID).
		Order("updated_at DESC").
		Find(&assets).Error
	if err != nil {
		return nil, err
	}
	return assets, nil
}

func (r *compileRepository) FindAssetBySchema(
	ctx context.Context, tenantID uint64, spaceID, kind, schemaAssetID string,
) (*types.CompileAsset, error) {
	var asset types.CompileAsset
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND space_id = ? AND kind = ? AND schema_asset_id = ?",
			tenantID, spaceID, kind, schemaAssetID).
		Order("created_at ASC").
		First(&asset).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCompileNotFound
	}
	if err != nil {
		return nil, err
	}
	return &asset, nil
}

func (r *compileRepository) UpdateAsset(ctx context.Context, asset *types.CompileAsset) error {
	return r.db.WithContext(ctx).Save(asset).Error
}

// UpdateAssetStats 只更新统计、来源状态与更新时间，避免后台构建用旧快照覆盖已发布状态。
func (r *compileRepository) UpdateAssetStats(
	ctx context.Context, tenantID uint64, assetID string, stats, sourceState types.JSON, updatedAt time.Time,
) error {
	return r.db.WithContext(ctx).Model(&types.CompileAsset{}).
		Where("tenant_id = ? AND id = ?", tenantID, assetID).
		Updates(map[string]interface{}{
			"stats":        stats,
			"source_state": sourceState,
			"updated_at":   updatedAt,
		}).Error
}

func (r *compileRepository) DeleteAsset(ctx context.Context, tenantID uint64, id string) error {
	return r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).
		Delete(&types.CompileAsset{}).Error
}

func (r *compileRepository) DeleteAssetsBySpace(ctx context.Context, tenantID uint64, spaceID string) error {
	return r.db.WithContext(ctx).Where("tenant_id = ? AND space_id = ?", tenantID, spaceID).
		Delete(&types.CompileAsset{}).Error
}

func (r *compileRepository) CreateAssetRevision(ctx context.Context, revision *types.CompileAssetRevision) error {
	if revision.CreatedAt.IsZero() {
		revision.CreatedAt = time.Now()
	}
	return r.db.WithContext(ctx).Create(revision).Error
}

func (r *compileRepository) ListAssetRevisions(
	ctx context.Context, tenantID uint64, assetID string,
) ([]*types.CompileAssetRevision, error) {
	var revisions []*types.CompileAssetRevision
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND asset_id = ?", tenantID, assetID).
		Order("version DESC").
		Find(&revisions).Error
	if err != nil {
		return nil, err
	}
	return revisions, nil
}

func (r *compileRepository) GetAssetRevision(
	ctx context.Context, tenantID uint64, assetID string, version int,
) (*types.CompileAssetRevision, error) {
	var revision types.CompileAssetRevision
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND asset_id = ? AND version = ?", tenantID, assetID, version).
		First(&revision).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCompileNotFound
	}
	if err != nil {
		return nil, err
	}
	return &revision, nil
}

// PublishAssetSnapshot 在单个事务内更新资产状态、写入版本元数据与不可变实例快照。
func (r *compileRepository) PublishAssetSnapshot(
	ctx context.Context,
	asset *types.CompileAsset,
	revision *types.CompileAssetRevision,
	entities []*types.CompileEntityRevision,
	relations []*types.CompileRelationRevision,
) error {
	now := time.Now()
	if revision.CreatedAt.IsZero() {
		revision.CreatedAt = now
	}
	for _, e := range entities {
		if e.CreatedAt.IsZero() {
			e.CreatedAt = now
		}
	}
	for _, rel := range relations {
		if rel.CreatedAt.IsZero() {
			rel.CreatedAt = now
		}
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		updates := map[string]interface{}{
			"status":          asset.Status,
			"current_version": asset.CurrentVersion,
			"published_at":    asset.PublishedAt,
			"updated_at":      asset.UpdatedAt,
			"stats":           asset.Stats,
			"content":         asset.Content,
			"source_state":    asset.SourceState,
		}
		if err := tx.Model(&types.CompileAsset{}).
			Where("tenant_id = ? AND id = ?", asset.TenantID, asset.ID).
			Updates(updates).Error; err != nil {
			return err
		}
		if err := tx.Create(revision).Error; err != nil {
			return err
		}
		if len(entities) > 0 {
			if err := tx.CreateInBatches(entities, 200).Error; err != nil {
				return err
			}
		}
		if len(relations) > 0 {
			if err := tx.CreateInBatches(relations, 200).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
