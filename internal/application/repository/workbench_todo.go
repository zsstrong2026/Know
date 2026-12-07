package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// maxWorkbenchReminders caps how often a single mirror row is reminded. The
// scheduler stops picking a row once it reaches the cap.
const maxWorkbenchReminders = 3

type workbenchTodoRepository struct {
	db *gorm.DB
}

// NewWorkbenchTodoRepository builds the IM workbench to-do repository on db.
func NewWorkbenchTodoRepository(db *gorm.DB) interfaces.WorkbenchTodoRepository {
	return &workbenchTodoRepository{db: db}
}

func (r *workbenchTodoRepository) CreateCandidate(
	ctx context.Context, c *types.WorkbenchTodoCandidate,
) error {
	return r.db.WithContext(ctx).Create(c).Error
}

// ListCandidates returns the owner's candidates in the given status, newest
// first. A non-positive limit means "no limit".
func (r *workbenchTodoRepository) ListCandidates(
	ctx context.Context, tenantID uint64, ownerID string, status string, limit int,
) ([]*types.WorkbenchTodoCandidate, error) {
	q := r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ? AND status = ?", tenantID, ownerID, status).
		Order("created_at DESC, id DESC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	var rows []*types.WorkbenchTodoCandidate
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// MarkCandidate moves a candidate to status. Only a consumed candidate records
// consumed_at; a dismissed one keeps it nil so the audit trail stays honest.
func (r *workbenchTodoRepository) MarkCandidate(
	ctx context.Context, id, status string, at time.Time,
) error {
	updates := map[string]interface{}{"status": status}
	if status == types.WorkbenchTodoConsumed {
		updates["consumed_at"] = at
	}
	return r.db.WithContext(ctx).
		Model(&types.WorkbenchTodoCandidate{}).
		Where("id = ?", id).
		Updates(updates).Error
}

// UpsertMirror keeps exactly one mirror row per (tenant, owner, item, row): the
// unique index in the migrations demands it, and a plain query-then-write avoids
// the ON CONFLICT dialect split. m.ID is rewritten to the stored row's id so the
// caller never ends up holding an id that does not exist.
func (r *workbenchTodoRepository) UpsertMirror(
	ctx context.Context, m *types.WorkbenchTodoMirror,
) error {
	var existing types.WorkbenchTodoMirror
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ? AND item_id = ? AND row_id = ?",
			m.TenantID, m.OwnerID, m.ItemID, m.RowID).
		First(&existing).Error
	if err == nil {
		m.ID = existing.ID
		return r.db.WithContext(ctx).
			Model(&types.WorkbenchTodoMirror{}).
			Where("tenant_id = ? AND owner_id = ? AND item_id = ? AND row_id = ?",
				m.TenantID, m.OwnerID, m.ItemID, m.RowID).
			Updates(map[string]interface{}{
				"title":     m.Title,
				"status":    m.Status,
				"priority":  m.Priority,
				"due_date":  m.DueDate,
				"remind_at": m.RemindAt,
				"synced_at": m.SyncedAt,
			}).Error
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("lookup workbench mirror: %w", err)
	}
	return r.db.WithContext(ctx).Create(m).Error
}

// FindOpenMirrors lists the owner's unfinished mirrors, earliest remind_at
// first, so IM feedback ("交了" / "推迟到下周") can be matched to a real row.
//
// The status comparison is lower-cased because the mirror stores whatever the
// frontend reported; the Task 3 contract says lowercase (todo/doing/done), but
// historical rows may differ in case. All three "finished" spellings are
// excluded — reminders use the same set (see todo_reminder.go).
func (r *workbenchTodoRepository) FindOpenMirrors(
	ctx context.Context, tenantID uint64, ownerID string, limit int,
) ([]*types.WorkbenchTodoMirror, error) {
	q := r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ? AND LOWER(status) NOT IN (?, ?, ?)",
			tenantID, ownerID, "done", "cancelled", "canceled").
		Order("remind_at ASC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	var rows []*types.WorkbenchTodoMirror
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// DueMirrors lists mirrors whose remind_at has passed and that still have
// reminder budget left, earliest first.
func (r *workbenchTodoRepository) DueMirrors(
	ctx context.Context, now time.Time, limit int,
) ([]*types.WorkbenchTodoMirror, error) {
	q := r.db.WithContext(ctx).
		Where("remind_at <= ? AND reminders_sent < ?", now, maxWorkbenchReminders).
		Order("remind_at ASC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	var rows []*types.WorkbenchTodoMirror
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *workbenchTodoRepository) BumpRemindersSent(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).
		Model(&types.WorkbenchTodoMirror{}).
		Where("id = ?", id).
		UpdateColumn("reminders_sent", gorm.Expr("reminders_sent + 1")).Error
}

func (r *workbenchTodoRepository) UpdateMirrorStatus(
	ctx context.Context, tenantID uint64, ownerID, itemID, rowID, status string,
) error {
	return r.db.WithContext(ctx).
		Model(&types.WorkbenchTodoMirror{}).
		Where("tenant_id = ? AND owner_id = ? AND item_id = ? AND row_id = ?",
			tenantID, ownerID, itemID, rowID).
		Update("status", status).Error
}

func (r *workbenchTodoRepository) CreateUpdate(
	ctx context.Context, u *types.WorkbenchTodoUpdate,
) error {
	return r.db.WithContext(ctx).Create(u).Error
}

// ListUpdates returns the patches waiting on the frontend for one table
// (item), newest first. The scope is the full key: a caller asking for item ""
// means the rows stored without an item, not "every item".
func (r *workbenchTodoRepository) ListUpdates(
	ctx context.Context, tenantID uint64, ownerID, itemID, status string,
) ([]*types.WorkbenchTodoUpdate, error) {
	var rows []*types.WorkbenchTodoUpdate
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ? AND item_id = ? AND status = ?",
			tenantID, ownerID, itemID, status).
		Order("created_at DESC, id DESC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// MarkUpdate moves a patch to status, stamping applied_at only on apply.
func (r *workbenchTodoRepository) MarkUpdate(
	ctx context.Context, id, status string, at time.Time,
) error {
	updates := map[string]interface{}{"status": status}
	if status == types.WorkbenchTodoApplied {
		updates["applied_at"] = at
	}
	return r.db.WithContext(ctx).
		Model(&types.WorkbenchTodoUpdate{}).
		Where("id = ?", id).
		Updates(updates).Error
}
