package interfaces

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// WorkbenchTodoRepository persists the three IM workbench to-do tables:
// candidates recognised from IM conversations, the structured reminder mirrors
// the frontend reports, and the row patches waiting to be applied.
type WorkbenchTodoRepository interface {
	CreateCandidate(ctx context.Context, c *types.WorkbenchTodoCandidate) error
	ListCandidates(
		ctx context.Context, tenantID uint64, ownerID string, status string, limit int,
	) ([]*types.WorkbenchTodoCandidate, error)
	MarkCandidate(ctx context.Context, id, status string, at time.Time) error

	UpsertMirror(ctx context.Context, m *types.WorkbenchTodoMirror) error
	// FindOpenMirrors lists the owner's unfinished mirrors (earliest remind_at
	// first) so feedback like "交了" can be matched against a concrete row.
	FindOpenMirrors(
		ctx context.Context, tenantID uint64, ownerID string, limit int,
	) ([]*types.WorkbenchTodoMirror, error)
	DueMirrors(ctx context.Context, now time.Time, limit int) ([]*types.WorkbenchTodoMirror, error)
	// ListMirrors 全量列出本人镜像（不限状态），最新优先，供记录页展示。
	ListMirrors(ctx context.Context, tenantID uint64, ownerID string, limit int) ([]*types.WorkbenchTodoMirror, error)
	BumpRemindersSent(ctx context.Context, id string) error
	// ClaimReminder atomically reserves one reminder slot for id, succeeding only
	// when the stored counter still equals expected. It is the multi-replica
	// guard: the winner pushes, every other replica skips the row.
	ClaimReminder(ctx context.Context, id string, expected int) (bool, error)
	// ReleaseReminder returns a claimed slot after a failed push so the reminder
	// can be retried instead of being counted.
	ReleaseReminder(ctx context.Context, id string) error
	UpdateMirrorStatus(ctx context.Context, tenantID uint64, ownerID, itemID, rowID, status string) error

	CreateUpdate(ctx context.Context, u *types.WorkbenchTodoUpdate) error
	ListUpdates(
		ctx context.Context, tenantID uint64, ownerID, itemID, status string,
	) ([]*types.WorkbenchTodoUpdate, error)
	MarkUpdate(ctx context.Context, id, status string, at time.Time) error
	// ListUpdatesByOwner 跨表列出本人某状态的变更（最新优先），供记录页展示。
	ListUpdatesByOwner(ctx context.Context, tenantID uint64, ownerID, status string, limit int) ([]*types.WorkbenchTodoUpdate, error)
}
