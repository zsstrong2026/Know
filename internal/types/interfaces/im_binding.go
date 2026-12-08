package interfaces

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// IMBindingRepository persists IM user ↔ account bindings and one-time codes.
type IMBindingRepository interface {
	FindActiveBinding(ctx context.Context, tenantID uint64, platform, imUserID string) (*types.IMUserBinding, error)
	CreateBinding(ctx context.Context, b *types.IMUserBinding) error
	RevokeBinding(ctx context.Context, id, reason string, at time.Time) error
	RevokeByUser(ctx context.Context, tenantID uint64, userID, reason string, at time.Time) (int64, error)
	// ListActiveByUser returns every active binding the account holds in the
	// tenant, newest first. Used by the web-side status view.
	ListActiveByUser(ctx context.Context, tenantID uint64, userID string) ([]*types.IMUserBinding, error)
	// FindActiveBindingByUser resolves the account's newest live binding in the
	// tenant, so outbound jobs (reminders) can turn an owner id into a
	// platform/im_user_id to push to. Returns (nil, nil) when unbound.
	FindActiveBindingByUser(ctx context.Context, tenantID uint64, userID string) (*types.IMUserBinding, error)

	CreateCode(ctx context.Context, c *types.IMBindingCode) error
	FindCodeByHash(ctx context.Context, tenantID uint64, codeHash string) (*types.IMBindingCode, error)
	IncrementAttempts(ctx context.Context, id string) error
	// ConsumeCode atomically stamps consumed_at on a still-unconsumed code. It
	// reports whether this call won the race (true) or the code was already
	// spent (false), which is the authoritative one-time gate for redemption.
	ConsumeCode(ctx context.Context, id string, at time.Time) (bool, error)
	InvalidateCodesForUser(ctx context.Context, tenantID uint64, userID string) error
	// PurgeExpiredCodes deletes codes whose expires_at passed before the given
	// time, so the one-time-code table does not grow unbounded. Returns the
	// number of rows removed.
	PurgeExpiredCodes(ctx context.Context, before time.Time) (int64, error)
}
