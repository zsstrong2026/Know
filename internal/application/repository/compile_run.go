package repository

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func (r *compileRepository) CreateRun(ctx context.Context, run *types.CompileRun) error {
	return r.db.WithContext(ctx).Create(run).Error
}

func (r *compileRepository) GetRun(ctx context.Context, tenantID uint64, id string) (*types.CompileRun, error) {
	var run types.CompileRun
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCompileNotFound
	}
	if err != nil {
		return nil, err
	}
	return &run, nil
}

func (r *compileRepository) UpdateRun(ctx context.Context, run *types.CompileRun) error {
	return r.db.WithContext(ctx).Save(run).Error
}

func (r *compileRepository) ListRunsBySpace(ctx context.Context, tenantID uint64, spaceID string) ([]*types.CompileRun, error) {
	var runs []*types.CompileRun
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND space_id = ?", tenantID, spaceID).
		Order("created_at DESC").
		Find(&runs).Error
	if err != nil {
		return nil, err
	}
	return runs, nil
}

func (r *compileRepository) DeleteRunsBySpace(ctx context.Context, tenantID uint64, spaceID string) error {
	return r.db.WithContext(ctx).Where("tenant_id = ? AND space_id = ?", tenantID, spaceID).
		Delete(&types.CompileRun{}).Error
}
