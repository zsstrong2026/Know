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

// maxWorkbenchReminders 是单个提醒计划的推送次数上限。取 1 表示“一个提醒只响一次”：
// 推送成功后 reminders_sent 即为 1，DueMirrors 不会再扫到该行，避免调度器每 5 分钟
// 把同一条提醒重复推给用户；用户改期（remind_at 变化）时计数器清零，新计划重新提醒。
const maxWorkbenchReminders = 1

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
		updates := map[string]interface{}{
			"title":     m.Title,
			"status":    m.Status,
			"priority":  m.Priority,
			"due_date":  m.DueDate,
			"remind_at": m.RemindAt,
			"synced_at": m.SyncedAt,
		}
		// 改期后重新提醒：remind_at 变了意味着这是一次新的提醒计划，前端重新
		// 上报的新截止日不该被上一次「已推满 3 次」的计数挡住。仅在时间确实
		// 变化时清零，避免每次同步都重置（否则未改期的行会被无限提醒）。
		if !m.RemindAt.Equal(existing.RemindAt) {
			updates["reminders_sent"] = 0
		}
		return r.db.WithContext(ctx).
			Model(&types.WorkbenchTodoMirror{}).
			Where("tenant_id = ? AND owner_id = ? AND item_id = ? AND row_id = ?",
				m.TenantID, m.OwnerID, m.ItemID, m.RowID).
			Updates(updates).Error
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

// ListMirrors 全量列出本人镜像，最新同步优先。
func (r *workbenchTodoRepository) ListMirrors(
	ctx context.Context, tenantID uint64, ownerID string, limit int,
) ([]*types.WorkbenchTodoMirror, error) {
	q := r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ?", tenantID, ownerID).
		Order("synced_at DESC")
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
//
// Terminal statuses (done / cancelled) are excluded in SQL, not only in the
// reminder loop: a finished row would otherwise sit at the head of every batch
// (earliest remind_at first) and starve the live rows behind it. The loop keeps
// its own status skip as a second line of defence for case/spelling drift.
func (r *workbenchTodoRepository) DueMirrors(
	ctx context.Context, now time.Time, limit int,
) ([]*types.WorkbenchTodoMirror, error) {
	q := r.db.WithContext(ctx).
		Where("remind_at <= ? AND reminders_sent < ? AND LOWER(status) NOT IN ?",
			now, maxWorkbenchReminders, []string{"done", "cancelled", "canceled"}).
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

// ClaimReminder atomically takes one reminder slot for id. The compare-and-swap
// on reminders_sent is what keeps N replicas from pushing the same row N times:
// only the replica that read the current count wins the increment, the rest see
// zero rows affected and skip. expected is the value DueMirrors scanned.
func (r *workbenchTodoRepository) ClaimReminder(
	ctx context.Context, id string, expected int,
) (bool, error) {
	res := r.db.WithContext(ctx).
		Model(&types.WorkbenchTodoMirror{}).
		Where("id = ? AND reminders_sent = ?", id, expected).
		UpdateColumn("reminders_sent", gorm.Expr("reminders_sent + 1"))
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// ReleaseReminder gives a claimed slot back when the push failed. Without it a
// flaky platform call would silently burn the row's reminder budget.
func (r *workbenchTodoRepository) ReleaseReminder(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).
		Model(&types.WorkbenchTodoMirror{}).
		Where("id = ? AND reminders_sent > 0", id).
		UpdateColumn("reminders_sent", gorm.Expr("reminders_sent - 1")).Error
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

// ListUpdatesByOwner 跨表列出本人某状态的变更，最新优先（记录页用）。
func (r *workbenchTodoRepository) ListUpdatesByOwner(
	ctx context.Context, tenantID uint64, ownerID, status string, limit int,
) ([]*types.WorkbenchTodoUpdate, error) {
	q := r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ?", tenantID, ownerID)
	if status != "" {
		q = q.Where("status = ?", status)
	}
	q = q.Order("created_at DESC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	var rows []*types.WorkbenchTodoUpdate
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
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
