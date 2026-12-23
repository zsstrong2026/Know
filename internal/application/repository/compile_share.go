package repository

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func (r *compileRepository) CreateSpaceShare(ctx context.Context, share *types.CompileSpaceShare) error {
	return r.db.WithContext(ctx).Create(share).Error
}

func (r *compileRepository) GetSpaceShare(ctx context.Context, tenantID uint64, id string) (*types.CompileSpaceShare, error) {
	var share types.CompileSpaceShare
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&share).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCompileNotFound
	}
	if err != nil {
		return nil, err
	}
	return &share, nil
}

func (r *compileRepository) GetSpaceShareBySpaceOrg(
	ctx context.Context, tenantID uint64, spaceID, orgID string,
) (*types.CompileSpaceShare, error) {
	var share types.CompileSpaceShare
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND space_id = ? AND organization_id = ?", tenantID, spaceID, orgID).
		First(&share).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCompileNotFound
	}
	if err != nil {
		return nil, err
	}
	return &share, nil
}

func (r *compileRepository) ListSpaceSharesBySpace(
	ctx context.Context, tenantID uint64, spaceID string,
) ([]*types.CompileSpaceShare, error) {
	var shares []*types.CompileSpaceShare
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND space_id = ?", tenantID, spaceID).
		Order("created_at ASC").
		Find(&shares).Error
	if err != nil {
		return nil, err
	}
	return shares, nil
}

func (r *compileRepository) UpdateSpaceShare(ctx context.Context, share *types.CompileSpaceShare) error {
	return r.db.WithContext(ctx).Save(share).Error
}

func (r *compileRepository) DeleteSpaceShare(ctx context.Context, tenantID uint64, id string) error {
	return r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Delete(&types.CompileSpaceShare{}).Error
}

// sharedSpaceAccessQuery 查询调用者租户通过组织成员关系可读的空间共享记录。
// 同时要求共享来源租户仍是该组织成员，避免组织退出后共享继续生效。
func (r *compileRepository) sharedSpaceAccessQuery(callerTenantID uint64) *gorm.DB {
	return r.db.Table("compile_space_shares AS s").
		Select(`s.id AS share_id, s.tenant_id, s.space_id, s.organization_id,
			s.shared_by_user_id, s.permission, s.created_at, s.updated_at,
			o.name AS organization_name, m.role AS member_role`).
		Joins("JOIN organizations o ON o.id = s.organization_id AND o.deleted_at IS NULL").
		Joins("JOIN organization_tenant_members m ON m.organization_id = s.organization_id AND m.tenant_id = ?", callerTenantID).
		Joins("JOIN organization_tenant_members sm ON sm.organization_id = s.organization_id AND sm.tenant_id = s.tenant_id").
		Where("s.deleted_at IS NULL").
		Where("s.tenant_id <> ?", callerTenantID)
}

func (r *compileRepository) ListSharedSpaceAccess(
	ctx context.Context, callerTenantID uint64, spaceID string,
) ([]*types.CompileSpaceShareAccess, error) {
	q := r.sharedSpaceAccessQuery(callerTenantID)
	if spaceID != "" {
		q = q.Where("s.space_id = ?", spaceID)
	}
	var rows []*types.CompileSpaceShareAccess
	if err := q.Order("s.updated_at DESC").Scan(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *compileRepository) ListSharedSpaceAccessByAsset(
	ctx context.Context, callerTenantID uint64, assetID string,
) ([]*types.CompileSpaceShareAccess, error) {
	var rows []*types.CompileSpaceShareAccess
	err := r.sharedSpaceAccessQuery(callerTenantID).
		Joins("JOIN compile_assets a ON a.id = ? AND a.space_id = s.space_id AND a.tenant_id = s.tenant_id AND a.deleted_at IS NULL", assetID).
		Where("a.id = ?", assetID).
		Order("s.updated_at DESC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}
