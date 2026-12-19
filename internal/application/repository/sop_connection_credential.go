package repository

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

var _ interfaces.SopConnectionCredentialRepository = (*SopConnectionCredentialRepo)(nil)

// SopConnectionCredentialRepo 连接凭据仓储（加解密由模型钩子承担）。
type SopConnectionCredentialRepo struct{ db *gorm.DB }

// NewSopConnectionCredentialRepo 构造连接凭据仓储。
func NewSopConnectionCredentialRepo(db *gorm.DB) *SopConnectionCredentialRepo {
	return &SopConnectionCredentialRepo{db: db}
}

func (r *SopConnectionCredentialRepo) Create(
	ctx context.Context, c *types.SopConnectionCredential,
) error {
	return r.db.WithContext(ctx).Create(c).Error
}

var sopConnectionCredentialUpdateColumns = []string{
	"name", "kind", "header_name", "username", "base_url", "secret", "updated_at",
}

func (r *SopConnectionCredentialRepo) Update(
	ctx context.Context, c *types.SopConnectionCredential,
) error {
	if c == nil {
		return gorm.ErrRecordNotFound
	}
	c.UpdatedAt = time.Now()
	cols := sopConnectionCredentialUpdateColumns
	if c.Secret == "" {
		cols = []string{"name", "kind", "header_name", "username", "base_url", "updated_at"}
	}
	res := r.db.WithContext(ctx).Model(c).
		Where("id = ? AND tenant_id = ?", c.ID, c.TenantID).
		Select(cols).Updates(c)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *SopConnectionCredentialRepo) GetByID(
	ctx context.Context, tenantID uint64, id string,
) (*types.SopConnectionCredential, error) {
	var c types.SopConnectionCredential
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, id).First(&c).Error
	return &c, err
}

func (r *SopConnectionCredentialRepo) ListByTenant(
	ctx context.Context, tenantID uint64,
) ([]types.SopConnectionCredential, error) {
	var list []types.SopConnectionCredential
	err := r.db.WithContext(ctx).
		Where("tenant_id = ?", tenantID).Order("name ASC, created_at ASC").Find(&list).Error
	return list, err
}

func (r *SopConnectionCredentialRepo) Delete(
	ctx context.Context, tenantID uint64, id string,
) error {
	res := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, id).Delete(&types.SopConnectionCredential{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
