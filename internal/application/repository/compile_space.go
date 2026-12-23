package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// ErrCompileNotFound 表示编译资源不存在或当前租户不可见。
var ErrCompileNotFound = errors.New("compile resource not found")

type compileRepository struct {
	db *gorm.DB
}

// NewCompileRepository 创建知识编译仓储。
func NewCompileRepository(db *gorm.DB) interfaces.CompileRepository {
	return &compileRepository{db: db}
}

func (r *compileRepository) isSQLite() bool {
	return r.db != nil && r.db.Dialector != nil && r.db.Dialector.Name() == "sqlite"
}

func (r *compileRepository) CreateSpace(ctx context.Context, space *types.CompileSpace) error {
	return r.db.WithContext(ctx).Create(space).Error
}

func (r *compileRepository) GetSpace(ctx context.Context, tenantID uint64, id string) (*types.CompileSpace, error) {
	var space types.CompileSpace
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&space).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCompileNotFound
	}
	if err != nil {
		return nil, err
	}
	return &space, nil
}

func (r *compileRepository) ListSpaces(ctx context.Context, tenantID uint64, callerUserID string) ([]*types.CompileSpace, error) {
	var spaces []*types.CompileSpace
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND (visibility = ? OR created_by = ?)",
			tenantID, types.CompileSpaceVisibilityWorkspace, callerUserID).
		Order("updated_at DESC").
		Find(&spaces).Error
	if err != nil {
		return nil, err
	}
	return spaces, nil
}

func (r *compileRepository) UpdateSpace(ctx context.Context, space *types.CompileSpace) error {
	return r.db.WithContext(ctx).Save(space).Error
}

// DeleteSpaceCascade 硬删除空间及其全部编译数据，避免残留孤儿快照。
func (r *compileRepository) DeleteSpaceCascade(ctx context.Context, tenantID uint64, spaceID string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var assetIDs []string
		if err := tx.Unscoped().Model(&types.CompileAsset{}).
			Where("tenant_id = ? AND space_id = ?", tenantID, spaceID).
			Pluck("id", &assetIDs).Error; err != nil {
			return fmt.Errorf("list compile assets for cascade delete: %w", err)
		}
		if len(assetIDs) > 0 {
			for _, model := range []interface{}{
				&types.CompileEntityRevision{},
				&types.CompileRelationRevision{},
				&types.CompileEntity{},
				&types.CompileRelation{},
				&types.CompileAssetRevision{},
			} {
				if err := tx.Unscoped().Where("tenant_id = ? AND asset_id IN ?", tenantID, assetIDs).
					Delete(model).Error; err != nil {
					return err
				}
			}
		}
		for _, model := range []interface{}{
			&types.CompileAsset{},
			&types.CompileRun{},
			&types.CompileSource{},
			&types.CompileSkill{},
			&types.CompileSpaceShare{},
		} {
			if err := tx.Unscoped().Where("tenant_id = ? AND space_id = ?", tenantID, spaceID).
				Delete(model).Error; err != nil {
				return err
			}
		}
		return tx.Unscoped().Where("tenant_id = ? AND id = ?", tenantID, spaceID).
			Delete(&types.CompileSpace{}).Error
	})
}
