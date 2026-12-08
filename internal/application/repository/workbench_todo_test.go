package repository

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/golang-migrate/migrate/v4"
	sqlitemigrate "github.com/golang-migrate/migrate/v4/database/sqlite3"
	_ "github.com/golang-migrate/migrate/v4/source/file"
)

// newWorkbenchTodoTestDB builds the schema from the shipped SQLite migrations.
// AutoMigrate cannot reproduce them faithfully (jsonb / partial unique index /
// column defaults), so a repository that only passed against AutoMigrate could
// still fail in production.
func newWorkbenchTodoTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "workbench_todo.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	driver, err := sqlitemigrate.WithInstance(sqlDB, &sqlitemigrate.Config{})
	require.NoError(t, err)
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "migrations", "sqlite"))
	require.NoError(t, err)
	m, err := migrate.NewWithDatabaseInstance("file://"+root, "sqlite3", driver)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Up())
	return db
}

func newWorkbenchTodoRepo(t *testing.T) (interfaces.WorkbenchTodoRepository, *gorm.DB) {
	t.Helper()
	db := newWorkbenchTodoTestDB(t)
	return NewWorkbenchTodoRepository(db), db
}

func TestWorkbenchTodoRepoCandidateLifecycle(t *testing.T) {
	ctx := context.Background()
	repo, db := newWorkbenchTodoRepo(t)

	now := time.Now().UTC().Truncate(time.Second)
	c := &types.WorkbenchTodoCandidate{
		ID:                 "cand-1",
		TenantID:           7,
		OwnerID:            "user-1",
		SourcePlatform:     "wechat",
		SourceConversation: "conv-1",
		RawText:            "明天下午三点跟张总对一下预算",
		PatchJSON:          types.JSON(`{"title":"跟张总对预算","due_date":"2026-12-06"}`),
		Confidence:         0.82,
		Status:             types.WorkbenchTodoPending,
		CreatedAt:          now,
	}
	require.NoError(t, repo.CreateCandidate(ctx, c))

	pending, err := repo.ListCandidates(ctx, 7, "user-1", types.WorkbenchTodoPending, 10)
	require.NoError(t, err)
	require.Len(t, pending, 1)
	require.Equal(t, "cand-1", pending[0].ID)
	require.Nil(t, pending[0].ConsumedAt)
	require.JSONEq(t, `{"title":"跟张总对预算","due_date":"2026-12-06"}`, string(pending[0].PatchJSON))

	// Scoping is strict: another tenant or owner sees nothing.
	other, err := repo.ListCandidates(ctx, 8, "user-1", types.WorkbenchTodoPending, 10)
	require.NoError(t, err)
	require.Empty(t, other)
	other, err = repo.ListCandidates(ctx, 7, "user-2", types.WorkbenchTodoPending, 10)
	require.NoError(t, err)
	require.Empty(t, other)

	// limit is honoured.
	require.NoError(t, repo.CreateCandidate(ctx, &types.WorkbenchTodoCandidate{
		ID: "cand-2", TenantID: 7, OwnerID: "user-1", SourcePlatform: "wechat",
		PatchJSON: types.JSON(`{}`), Status: types.WorkbenchTodoPending,
		CreatedAt: now.Add(time.Second),
	}))
	pending, err = repo.ListCandidates(ctx, 7, "user-1", types.WorkbenchTodoPending, 1)
	require.NoError(t, err)
	require.Len(t, pending, 1)
	require.Equal(t, "cand-2", pending[0].ID, "newest first")

	consumedAt := now.Add(time.Minute)
	require.NoError(t, repo.MarkCandidate(ctx, "cand-1", types.WorkbenchTodoConsumed, consumedAt))

	pending, err = repo.ListCandidates(ctx, 7, "user-1", types.WorkbenchTodoPending, 10)
	require.NoError(t, err)
	require.Len(t, pending, 1)
	require.Equal(t, "cand-2", pending[0].ID, "a consumed candidate leaves the pending list")

	var consumed types.WorkbenchTodoCandidate
	require.NoError(t, db.Where("id = ?", "cand-1").First(&consumed).Error)
	require.Equal(t, types.WorkbenchTodoConsumed, consumed.Status)
	require.NotNil(t, consumed.ConsumedAt)

	// Dismissing must not fabricate a consumption timestamp.
	require.NoError(t, repo.MarkCandidate(ctx, "cand-2", types.WorkbenchTodoDismissed, consumedAt))
	var dismissed types.WorkbenchTodoCandidate
	require.NoError(t, db.Where("id = ?", "cand-2").First(&dismissed).Error)
	require.Equal(t, types.WorkbenchTodoDismissed, dismissed.Status)
	require.Nil(t, dismissed.ConsumedAt)
}

func TestWorkbenchTodoRepoMirrorLifecycle(t *testing.T) {
	ctx := context.Background()
	repo, db := newWorkbenchTodoRepo(t)

	now := time.Now().UTC().Truncate(time.Second)
	due := &types.WorkbenchTodoMirror{
		ID:       "mir-1",
		TenantID: 7,
		OwnerID:  "user-1",
		ItemID:   "item-1",
		RowID:    "row-1",
		Title:    "跟张总对预算",
		Status:   "todo",
		Priority: "high",
		DueDate:  "2026-12-06",
		RemindAt: now.Add(-time.Minute),
		SyncedAt: now,
	}
	require.NoError(t, repo.UpsertMirror(ctx, due))
	require.Equal(t, "mir-1", due.ID)

	got, err := repo.DueMirrors(ctx, now, 10)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, "mir-1", got[0].ID)
	require.Equal(t, 0, got[0].RemindersSent)

	// A second sync of the same row lands on the same row instead of inserting.
	again := &types.WorkbenchTodoMirror{
		ID:       "mir-ignored",
		TenantID: 7, OwnerID: "user-1", ItemID: "item-1", RowID: "row-1",
		Title: "跟张总对预算（改）", Status: "doing", Priority: "medium",
		DueDate: "2026-12-07", RemindAt: now.Add(-30 * time.Second), SyncedAt: now,
	}
	require.NoError(t, repo.UpsertMirror(ctx, again))
	require.Equal(t, "mir-1", again.ID, "upsert reuses the stored row id")

	var count int64
	require.NoError(t, db.Model(&types.WorkbenchTodoMirror{}).Count(&count).Error)
	require.EqualValues(t, 1, count)

	var storedMirror types.WorkbenchTodoMirror
	require.NoError(t, db.Where("id = ?", "mir-1").First(&storedMirror).Error)
	require.Equal(t, "跟张总对预算（改）", storedMirror.Title)
	require.Equal(t, "doing", storedMirror.Status)

	require.NoError(t, repo.BumpRemindersSent(ctx, "mir-1"))
	require.NoError(t, db.Where("id = ?", "mir-1").First(&storedMirror).Error)
	require.Equal(t, 1, storedMirror.RemindersSent, "bump increments by one")

	require.NoError(t, repo.BumpRemindersSent(ctx, "mir-1"))
	require.NoError(t, db.Where("id = ?", "mir-1").First(&storedMirror).Error)
	require.Equal(t, 2, storedMirror.RemindersSent)

	// A non-terminal status change keeps the row due (terminal ones are covered by
	// TestWorkbenchTodoRepoDueMirrorsSkipsTerminal).
	require.NoError(t, repo.UpdateMirrorStatus(ctx, 7, "user-1", "item-1", "row-1", "blocked"))
	require.NoError(t, db.Where("id = ?", "mir-1").First(&storedMirror).Error)
	require.Equal(t, "blocked", storedMirror.Status)

	// Another tenant's coordinates must not touch the row.
	require.NoError(t, repo.UpdateMirrorStatus(ctx, 8, "user-1", "item-1", "row-1", "whatever"))
	require.NoError(t, db.Where("id = ?", "mir-1").First(&storedMirror).Error)
	require.Equal(t, "blocked", storedMirror.Status)

	// A future reminder is not due yet.
	future := &types.WorkbenchTodoMirror{
		ID: "mir-2", TenantID: 7, OwnerID: "user-1", ItemID: "item-1", RowID: "row-2",
		Title: "下周的事", RemindAt: now.Add(24 * time.Hour), SyncedAt: now,
	}
	require.NoError(t, repo.UpsertMirror(ctx, future))
	got, err = repo.DueMirrors(ctx, now, 10)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, "mir-1", got[0].ID)

	// Once the reminder budget is spent the row stops being due.
	for i := 0; i < 2; i++ {
		require.NoError(t, repo.BumpRemindersSent(ctx, "mir-1"))
	}
	got, err = repo.DueMirrors(ctx, now, 10)
	require.NoError(t, err)
	require.Empty(t, got, "three reminders is the cap")
}

// TestWorkbenchTodoRepoDueMirrorsSkipsTerminal is the batch-starvation guard:
// a done/cancelled row sorts first by remind_at, so leaving it in the batch would
// let it eat a slot in every tick until its reminder budget was gone.
func TestWorkbenchTodoRepoDueMirrorsSkipsTerminal(t *testing.T) {
	ctx := context.Background()
	repo, _ := newWorkbenchTodoRepo(t)

	now := time.Now().UTC().Truncate(time.Second)
	mk := func(id, status string, remindAt time.Time) *types.WorkbenchTodoMirror {
		return &types.WorkbenchTodoMirror{
			ID: id, TenantID: 7, OwnerID: "user-1", ItemID: "item-1", RowID: "row-" + id,
			Title: "待办-" + id, Status: status, RemindAt: remindAt, SyncedAt: now,
		}
	}
	// Terminal rows are older (earlier remind_at) than the live one, which is the
	// exact shape that caused starvation.
	require.NoError(t, repo.UpsertMirror(ctx, mk("m-done", "done", now.Add(-3*time.Hour))))
	require.NoError(t, repo.UpsertMirror(ctx, mk("m-cancelled", "cancelled", now.Add(-2*time.Hour))))
	require.NoError(t, repo.UpsertMirror(ctx, mk("m-canceled", "CANCELED", now.Add(-90*time.Minute))))
	require.NoError(t, repo.UpsertMirror(ctx, mk("m-open", "todo", now.Add(-time.Hour))))

	got, err := repo.DueMirrors(ctx, now, 1)
	require.NoError(t, err)
	require.Len(t, got, 1, "terminal rows must not occupy the batch")
	require.Equal(t, "m-open", got[0].ID)

	got, err = repo.DueMirrors(ctx, now, 10)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, "m-open", got[0].ID)
}

// TestWorkbenchTodoRepoClaimReminder covers the CAS: only the expected counter
// wins, a stale expectation loses, and a release gives the slot back.
func TestWorkbenchTodoRepoClaimReminder(t *testing.T) {
	ctx := context.Background()
	repo, db := newWorkbenchTodoRepo(t)

	now := time.Now().UTC().Truncate(time.Second)
	require.NoError(t, repo.UpsertMirror(ctx, &types.WorkbenchTodoMirror{
		ID: "mir-c", TenantID: 7, OwnerID: "user-1", ItemID: "item-1", RowID: "row-c",
		Title: "认领", Status: "todo", RemindAt: now.Add(-time.Minute), SyncedAt: now,
	}))

	read := func() int {
		var m types.WorkbenchTodoMirror
		require.NoError(t, db.Where("id = ?", "mir-c").First(&m).Error)
		return m.RemindersSent
	}

	won, err := repo.ClaimReminder(ctx, "mir-c", 0)
	require.NoError(t, err)
	require.True(t, won)
	require.Equal(t, 1, read())

	// The same expected value is now stale: a second replica must lose.
	won, err = repo.ClaimReminder(ctx, "mir-c", 0)
	require.NoError(t, err)
	require.False(t, won, "only one replica may claim a given counter value")
	require.Equal(t, 1, read())

	// Unknown id claims nothing.
	won, err = repo.ClaimReminder(ctx, "mir-missing", 0)
	require.NoError(t, err)
	require.False(t, won)

	// A failed push gives the slot back.
	require.NoError(t, repo.ReleaseReminder(ctx, "mir-c"))
	require.Equal(t, 0, read())

	// Releasing below zero is a no-op.
	require.NoError(t, repo.ReleaseReminder(ctx, "mir-c"))
	require.Equal(t, 0, read(), "release never goes negative")

	// And the slot is claimable again.
	won, err = repo.ClaimReminder(ctx, "mir-c", 0)
	require.NoError(t, err)
	require.True(t, won)
	require.Equal(t, 1, read())
}

func TestWorkbenchTodoRepoUpdateLifecycle(t *testing.T) {
	ctx := context.Background()
	repo, db := newWorkbenchTodoRepo(t)

	now := time.Now().UTC().Truncate(time.Second)
	u := &types.WorkbenchTodoUpdate{
		ID:        "upd-1",
		TenantID:  7,
		OwnerID:   "user-1",
		ItemID:    "item-1",
		RowID:     "row-1",
		PatchJSON: types.JSON(`{"set_cell":{"field":"status","value":"done"}}`),
		Status:    types.WorkbenchTodoPending,
		CreatedAt: now,
	}
	require.NoError(t, repo.CreateUpdate(ctx, u))

	pending, err := repo.ListUpdates(ctx, 7, "user-1", "item-1", types.WorkbenchTodoPending)
	require.NoError(t, err)
	require.Len(t, pending, 1)
	require.Equal(t, "upd-1", pending[0].ID)
	require.Nil(t, pending[0].AppliedAt)

	// Wrong item or tenant yields nothing.
	none, err := repo.ListUpdates(ctx, 7, "user-1", "item-2", types.WorkbenchTodoPending)
	require.NoError(t, err)
	require.Empty(t, none)
	none, err = repo.ListUpdates(ctx, 8, "user-1", "item-1", types.WorkbenchTodoPending)
	require.NoError(t, err)
	require.Empty(t, none)

	appliedAt := now.Add(time.Minute)
	require.NoError(t, repo.MarkUpdate(ctx, "upd-1", types.WorkbenchTodoApplied, appliedAt))

	pending, err = repo.ListUpdates(ctx, 7, "user-1", "item-1", types.WorkbenchTodoPending)
	require.NoError(t, err)
	require.Empty(t, pending, "an applied patch leaves the pending list")

	var stored types.WorkbenchTodoUpdate
	require.NoError(t, db.Where("id = ?", "upd-1").First(&stored).Error)
	require.Equal(t, types.WorkbenchTodoApplied, stored.Status)
	require.NotNil(t, stored.AppliedAt)

	applied, err := repo.ListUpdates(ctx, 7, "user-1", "item-1", types.WorkbenchTodoApplied)
	require.NoError(t, err)
	require.Len(t, applied, 1)
	require.Equal(t, "upd-1", applied[0].ID)
}

// TestWorkbenchTodoRepoUpsertResetsRemindersOnReschedule is B4: a rescheduled
// row (remind_at changes) must get its reminder budget back, or an item that
// already spent its 3 reminders would never remind again after being moved.
func TestWorkbenchTodoRepoUpsertResetsRemindersOnReschedule(t *testing.T) {
	db := newWorkbenchTodoTestDB(t)
	repo := NewWorkbenchTodoRepository(db)
	ctx := context.Background()
	now := time.Now()

	m := &types.WorkbenchTodoMirror{
		ID: "mir-r", TenantID: 7, OwnerID: "user-1", ItemID: "item-1", RowID: "row-r",
		Title: "改期前", Status: "todo", RemindAt: now.Add(time.Hour), SyncedAt: now,
	}
	require.NoError(t, repo.UpsertMirror(ctx, m))
	for i := 0; i < 3; i++ {
		require.NoError(t, repo.BumpRemindersSent(ctx, "mir-r"))
	}
	var got types.WorkbenchTodoMirror
	require.NoError(t, db.Where("id = ?", "mir-r").First(&got).Error)
	require.Equal(t, 3, got.RemindersSent)

	// Same remind_at (a metadata-only resync) keeps the spent budget.
	same := &types.WorkbenchTodoMirror{
		TenantID: 7, OwnerID: "user-1", ItemID: "item-1", RowID: "row-r",
		Title: "改期前", Status: "todo", RemindAt: now.Add(time.Hour), SyncedAt: now.Add(time.Minute),
	}
	require.NoError(t, repo.UpsertMirror(ctx, same))
	require.NoError(t, db.Where("id = ?", "mir-r").First(&got).Error)
	require.Equal(t, 3, got.RemindersSent, "a same-schedule resync must not reset the budget")

	// A genuinely new remind_at resets the budget so the moved item reminds again.
	resched := &types.WorkbenchTodoMirror{
		TenantID: 7, OwnerID: "user-1", ItemID: "item-1", RowID: "row-r",
		Title: "改期后", Status: "todo", RemindAt: now.Add(48 * time.Hour), SyncedAt: now.Add(2 * time.Minute),
	}
	require.NoError(t, repo.UpsertMirror(ctx, resched))
	require.NoError(t, db.Where("id = ?", "mir-r").First(&got).Error)
	require.Equal(t, 0, got.RemindersSent, "reschedule resets the reminder budget")
	require.Equal(t, "改期后", got.Title)
}
