package repository

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func (r *compileRepository) CreateSkill(ctx context.Context, skill *types.CompileSkill) error {
	return r.db.WithContext(ctx).Create(skill).Error
}

func (r *compileRepository) GetSkill(ctx context.Context, tenantID uint64, id string) (*types.CompileSkill, error) {
	var skill types.CompileSkill
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&skill).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCompileNotFound
	}
	if err != nil {
		return nil, err
	}
	return &skill, nil
}

// ListSkillsBySpace 列表不返回 archive 二进制，避免列表接口携带整包内容。
func (r *compileRepository) ListSkillsBySpace(ctx context.Context, tenantID uint64, spaceID string) ([]*types.CompileSkill, error) {
	var skills []*types.CompileSkill
	err := r.db.WithContext(ctx).
		Omit("archive").
		Where("tenant_id = ? AND space_id = ?", tenantID, spaceID).
		Order("created_at DESC").
		Find(&skills).Error
	if err != nil {
		return nil, err
	}
	return skills, nil
}

func (r *compileRepository) FindSkillByAsset(ctx context.Context, tenantID uint64, spaceID, assetID string) (*types.CompileSkill, error) {
	var skill types.CompileSkill
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND space_id = ? AND asset_id = ?", tenantID, spaceID, assetID).
		First(&skill).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &skill, nil
}

func (r *compileRepository) UpdateSkill(ctx context.Context, skill *types.CompileSkill) error {
	return r.db.WithContext(ctx).Save(skill).Error
}

func (r *compileRepository) DeleteSkill(ctx context.Context, tenantID uint64, id string) error {
	return r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).
		Delete(&types.CompileSkill{}).Error
}

func (r *compileRepository) DeleteSkillsBySpace(ctx context.Context, tenantID uint64, spaceID string) error {
	return r.db.WithContext(ctx).Where("tenant_id = ? AND space_id = ?", tenantID, spaceID).
		Delete(&types.CompileSkill{}).Error
}
