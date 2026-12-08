package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

type imBindingRepository struct {
	db *gorm.DB
}

// NewIMBindingRepository builds the IM binding repository backed by db.
func NewIMBindingRepository(db *gorm.DB) interfaces.IMBindingRepository {
	return &imBindingRepository{db: db}
}

func (r *imBindingRepository) FindActiveBinding(
	ctx context.Context, tenantID uint64, platform, imUserID string,
) (*types.IMUserBinding, error) {
	var b types.IMUserBinding
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND platform = ? AND im_user_id = ? AND status = ?",
			tenantID, platform, imUserID, types.IMBindingStatusActive).
		First(&b).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func (r *imBindingRepository) CreateBinding(ctx context.Context, b *types.IMUserBinding) error {
	return r.db.WithContext(ctx).Create(b).Error
}

func (r *imBindingRepository) RevokeBinding(ctx context.Context, id, reason string, at time.Time) error {
	return r.db.WithContext(ctx).
		Model(&types.IMUserBinding{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"status":        types.IMBindingStatusRevoked,
			"revoked_at":    at,
			"revoke_reason": reason,
			"updated_at":    at,
		}).Error
}

func (r *imBindingRepository) RevokeByUser(
	ctx context.Context, tenantID uint64, userID, reason string, at time.Time,
) (int64, error) {
	res := r.db.WithContext(ctx).
		Model(&types.IMUserBinding{}).
		Where("tenant_id = ? AND user_id = ? AND status = ?",
			tenantID, userID, types.IMBindingStatusActive).
		Updates(map[string]interface{}{
			"status":        types.IMBindingStatusRevoked,
			"revoked_at":    at,
			"revoke_reason": reason,
			"updated_at":    at,
		})
	return res.RowsAffected, res.Error
}

// ListActiveByUser lists the caller's live bindings, most recently bound
// first, so the web status view can show "bound to <platform>".
func (r *imBindingRepository) ListActiveByUser(
	ctx context.Context, tenantID uint64, userID string,
) ([]*types.IMUserBinding, error) {
	var out []*types.IMUserBinding
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND user_id = ? AND status = ?",
			tenantID, userID, types.IMBindingStatusActive).
		Order("bound_at DESC").
		Find(&out).Error
	if err != nil {
		return nil, err
	}
	return out, nil
}

// FindActiveBindingByUser reverse-looks a binding up by account, newest first:
// a user may hold several platforms, and the most recently bound one is the
// inbox they are actually reachable on.
func (r *imBindingRepository) FindActiveBindingByUser(
	ctx context.Context, tenantID uint64, userID string,
) (*types.IMUserBinding, error) {
	var b types.IMUserBinding
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND user_id = ? AND status = ?",
			tenantID, userID, types.IMBindingStatusActive).
		Order("bound_at DESC").
		First(&b).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func (r *imBindingRepository) CreateCode(ctx context.Context, c *types.IMBindingCode) error {
	return r.db.WithContext(ctx).Create(c).Error
}

func (r *imBindingRepository) FindCodeByHash(
	ctx context.Context, tenantID uint64, codeHash string,
) (*types.IMBindingCode, error) {
	var c types.IMBindingCode
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND code_hash = ?", tenantID, codeHash).
		First(&c).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *imBindingRepository) IncrementAttempts(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).
		Model(&types.IMBindingCode{}).
		Where("id = ?", id).
		Update("attempts", gorm.Expr("attempts + 1")).Error
}

// ConsumeCode flips consumed_at only for a code that is still unconsumed and
// reports whether this call actually flipped it. RowsAffected is the one-time
// gate: under concurrent redemptions exactly one caller observes true, so only
// that caller may go on to create a binding.
func (r *imBindingRepository) ConsumeCode(ctx context.Context, id string, at time.Time) (bool, error) {
	res := r.db.WithContext(ctx).
		Model(&types.IMBindingCode{}).
		Where("id = ? AND consumed_at IS NULL", id).
		Update("consumed_at", at)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (r *imBindingRepository) InvalidateCodesForUser(
	ctx context.Context, tenantID uint64, userID string,
) error {
	return r.db.WithContext(ctx).
		Where("tenant_id = ? AND user_id = ? AND consumed_at IS NULL", tenantID, userID).
		Delete(&types.IMBindingCode{}).Error
}

// PurgeExpiredCodes deletes codes whose expiry passed before `before`. Context
// is detached so a cancelled caller does not abort the sweep mid-run.
func (r *imBindingRepository) PurgeExpiredCodes(ctx context.Context, before time.Time) (int64, error) {
	res := r.db.WithContext(context.WithoutCancel(ctx)).
		Where("expires_at < ?", before).
		Delete(&types.IMBindingCode{})
	return res.RowsAffected, res.Error
}
