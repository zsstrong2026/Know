package repository

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func (r *compileRepository) CreateSource(ctx context.Context, source *types.CompileSource) error {
	return r.db.WithContext(ctx).Create(source).Error
}

func (r *compileRepository) GetSource(ctx context.Context, tenantID uint64, id string) (*types.CompileSource, error) {
	var source types.CompileSource
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&source).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCompileNotFound
	}
	if err != nil {
		return nil, err
	}
	return &source, nil
}

func (r *compileRepository) ListSources(ctx context.Context, tenantID uint64, spaceID string) ([]*types.CompileSource, error) {
	var sources []*types.CompileSource
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND space_id = ?", tenantID, spaceID).
		Order("created_at ASC").
		Find(&sources).Error
	if err != nil {
		return nil, err
	}
	return sources, nil
}

func (r *compileRepository) UpdateSource(ctx context.Context, source *types.CompileSource) error {
	return r.db.WithContext(ctx).Save(source).Error
}

// ListContinuousSources 跨租户列出 continuous 模式来源，仅供后台水位扫描使用。
func (r *compileRepository) ListContinuousSources(ctx context.Context) ([]*types.CompileSource, error) {
	var sources []*types.CompileSource
	err := r.db.WithContext(ctx).
		Where("mode = ? AND status = ?", types.CompileSourceModeContinuous, "active").
		Order("updated_at ASC").
		Find(&sources).Error
	if err != nil {
		return nil, err
	}
	return sources, nil
}

func (r *compileRepository) DeleteSource(ctx context.Context, tenantID uint64, id string) error {
	return r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).
		Delete(&types.CompileSource{}).Error
}

func (r *compileRepository) DeleteSourcesBySpace(ctx context.Context, tenantID uint64, spaceID string) error {
	return r.db.WithContext(ctx).Where("tenant_id = ? AND space_id = ?", tenantID, spaceID).
		Delete(&types.CompileSource{}).Error
}
