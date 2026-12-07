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

	require.NoError(t, repo.UpdateMirrorStatus(ctx, 7, "user-1", "item-1", "row-1", "done"))
	require.NoError(t, db.Where("id = ?", "mir-1").First(&storedMirror).Error)
	require.Equal(t, "done", storedMirror.Status)

	// Another tenant's coordinates must not touch the row.
	require.NoError(t, repo.UpdateMirrorStatus(ctx, 8, "user-1", "item-1", "row-1", "whatever"))
	require.NoError(t, db.Where("id = ?", "mir-1").First(&storedMirror).Error)
	require.Equal(t, "done", storedMirror.Status)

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
