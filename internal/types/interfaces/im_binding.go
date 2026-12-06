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

	CreateCode(ctx context.Context, c *types.IMBindingCode) error
	FindCodeByHash(ctx context.Context, tenantID uint64, codeHash string) (*types.IMBindingCode, error)
	IncrementAttempts(ctx context.Context, id string) error
	ConsumeCode(ctx context.Context, id string, at time.Time) error
	InvalidateCodesForUser(ctx context.Context, tenantID uint64, userID string) error
}
