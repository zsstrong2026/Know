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

// newIMBindingRepo builds the schema from the shipped migrations: AutoMigrate
// cannot install the partial unique index on active bindings, so a repo that
// passed against AutoMigrate could still violate the production constraint.
func newIMBindingRepo(t *testing.T) interfaces.IMBindingRepository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "bindings.db")), &gorm.Config{})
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
	return NewIMBindingRepository(db)
}

func activeBinding(id, imUser string) *types.IMUserBinding {
	return &types.IMUserBinding{
		ID:        id,
		TenantID:  7,
		Platform:  "wechat",
		IMUserID:  imUser,
		UserID:    "user-1",
		ChannelID: "chan-1",
		Status:    types.IMBindingStatusActive,
		BoundAt:   time.Now().UTC().Truncate(time.Second),
	}
}

func TestIMBindingRepoBindingLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := newIMBindingRepo(t)

	require.NoError(t, repo.CreateBinding(ctx, activeBinding("b1", "wx-1")))

	got, err := repo.FindActiveBinding(ctx, 7, "wechat", "wx-1")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, "b1", got.ID)
	require.Equal(t, types.IMBindingStatusActive, got.Status)

	// Scoping is strict: another tenant, platform or IM user must not match.
	other, err := repo.FindActiveBinding(ctx, 8, "wechat", "wx-1")
	require.NoError(t, err)
	require.Nil(t, other)
	other, err = repo.FindActiveBinding(ctx, 7, "feishu", "wx-1")
	require.NoError(t, err)
	require.Nil(t, other)
	other, err = repo.FindActiveBinding(ctx, 7, "wechat", "wx-2")
	require.NoError(t, err)
	require.Nil(t, other)

	require.NoError(t, repo.RevokeBinding(ctx, "b1", types.IMBindingRevokeManual, time.Now().UTC()))

	gone, err := repo.FindActiveBinding(ctx, 7, "wechat", "wx-1")
	require.NoError(t, err)
	require.Nil(t, gone)

	var revoked types.IMUserBinding
	require.NoError(t, repo.(*imBindingRepository).db.Where("id = ?", "b1").First(&revoked).Error)
	require.Equal(t, types.IMBindingStatusRevoked, revoked.Status)
	require.NotNil(t, revoked.RevokedAt)
	require.Equal(t, types.IMBindingRevokeManual, revoked.RevokeReason)
}

func TestIMBindingRepoRejectsConcurrentActiveBinding(t *testing.T) {
	ctx := context.Background()
	repo := newIMBindingRepo(t)

	require.NoError(t, repo.CreateBinding(ctx, activeBinding("b1", "wx-1")))

	// The partial unique index from the migration rejects a second active row.
	err := repo.CreateBinding(ctx, activeBinding("b2", "wx-1"))
	require.ErrorContains(t, err, "UNIQUE")

	// Once revoked, the same IM user may bind again.
	require.NoError(t, repo.RevokeBinding(ctx, "b1", types.IMBindingRevokeManual, time.Now().UTC()))
	require.NoError(t, repo.CreateBinding(ctx, activeBinding("b3", "wx-1")))
	got, err := repo.FindActiveBinding(ctx, 7, "wechat", "wx-1")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, "b3", got.ID)
}

func TestIMBindingRepoRevokeByUser(t *testing.T) {
	ctx := context.Background()
	repo := newIMBindingRepo(t)

	first := activeBinding("b1", "wx-1")
	first.Platform = "wechat"
	second := activeBinding("b2", "wx-2")
	second.Platform = "feishu"
	third := activeBinding("b3", "wx-3")
	third.UserID = "user-2"
	require.NoError(t, repo.CreateBinding(ctx, first))
	require.NoError(t, repo.CreateBinding(ctx, second))
	require.NoError(t, repo.CreateBinding(ctx, third))

	n, err := repo.RevokeByUser(ctx, 7, "user-1", types.IMBindingRevokeMembership, time.Now().UTC())
	require.NoError(t, err)
	require.EqualValues(t, 2, n)

	gone, err := repo.FindActiveBinding(ctx, 7, "wechat", "wx-1")
	require.NoError(t, err)
	require.Nil(t, gone)
	kept, err := repo.FindActiveBinding(ctx, 7, "wechat", "wx-3")
	require.NoError(t, err)
	require.NotNil(t, kept, "another user's bindings must survive")

	// Idempotent: nothing left to revoke.
	n, err = repo.RevokeByUser(ctx, 7, "user-1", types.IMBindingRevokeMembership, time.Now().UTC())
	require.NoError(t, err)
	require.Zero(t, n)
}

func TestIMBindingRepoCodeLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := newIMBindingRepo(t)

	code := &types.IMBindingCode{
		ID:        "c1",
		CodeHash:  "hash-1",
		TenantID:  7,
		UserID:    "user-1",
		ExpiresAt: time.Now().UTC().Add(5 * time.Minute),
	}
	require.NoError(t, repo.CreateCode(ctx, code))

	got, err := repo.FindCodeByHash(ctx, 7, "hash-1")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, "c1", got.ID)
	require.Zero(t, got.Attempts)
	require.Nil(t, got.ConsumedAt)

	miss, err := repo.FindCodeByHash(ctx, 7, "hash-missing")
	require.NoError(t, err)
	require.Nil(t, miss)
	miss, err = repo.FindCodeByHash(ctx, 8, "hash-1")
	require.NoError(t, err)
	require.Nil(t, miss, "codes are tenant scoped")

	require.NoError(t, repo.IncrementAttempts(ctx, "c1"))
	require.NoError(t, repo.IncrementAttempts(ctx, "c1"))
	got, err = repo.FindCodeByHash(ctx, 7, "hash-1")
	require.NoError(t, err)
	require.Equal(t, 2, got.Attempts)

	// The atomic gate reports whether this call actually spent the code; a
	// second attempt against the same row must observe a loss.
	won, err := repo.ConsumeCode(ctx, "c1", time.Now().UTC())
	require.NoError(t, err)
	require.True(t, won)
	won, err = repo.ConsumeCode(ctx, "c1", time.Now().UTC())
	require.NoError(t, err)
	require.False(t, won, "a spent code cannot be consumed twice")

	got, err = repo.FindCodeByHash(ctx, 7, "hash-1")
	require.NoError(t, err)
	require.NotNil(t, got.ConsumedAt, "consumed code must record consumed_at")
}

func TestIMBindingRepoInvalidateCodesForUser(t *testing.T) {
	ctx := context.Background()
	repo := newIMBindingRepo(t)

	expiresAt := time.Now().UTC().Add(5 * time.Minute)
	var codes = []*types.IMBindingCode{
		{ID: "c1", CodeHash: "h1", TenantID: 7, UserID: "user-1", ExpiresAt: expiresAt},
		{ID: "c2", CodeHash: "h2", TenantID: 7, UserID: "user-1", ExpiresAt: expiresAt},
		{ID: "c3", CodeHash: "h3", TenantID: 7, UserID: "user-2", ExpiresAt: expiresAt},
	}
	for _, c := range codes {
		require.NoError(t, repo.CreateCode(ctx, c))
	}
	_, err := repo.ConsumeCode(ctx, "c2", time.Now().UTC())
	require.NoError(t, err)

	require.NoError(t, repo.InvalidateCodesForUser(ctx, 7, "user-1"))

	gone, err := repo.FindCodeByHash(ctx, 7, "h1")
	require.NoError(t, err)
	require.Nil(t, gone, "unconsumed code of the user is dropped")

	// Already-consumed codes are audit history and must not be deleted.
	var count int64
	require.NoError(t, repo.(*imBindingRepository).db.
		Model(&types.IMBindingCode{}).Where("id IN ?", []string{"c2", "c3"}).Count(&count).Error)
	require.EqualValues(t, 2, count)
}
