package repository

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newProfileTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "profile.db")
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.ProfileFacet{}, &types.ProfileRefreshState{}))
	return db
}

func TestUpsertFacetSupersedesPrevious(t *testing.T) {
	repo := NewUserProfileRepository(newProfileTestDB(t))
	ctx := context.Background()

	first, err := repo.UpsertFacet(ctx, &types.ProfileFacet{
		TenantID: 1, OwnerID: "u1", Domain: types.ProfileDomainPerson,
		Key: "habit.schedule", Value: types.JSON(`"09:00-12:00"`),
		Confidence: 0.8, Status: types.ProfileStatusActive,
		EvidenceFingerprint: "fp1", UpdatedFrom: types.ProfileOriginMemory,
	})
	require.NoError(t, err)

	second, err := repo.UpsertFacet(ctx, &types.ProfileFacet{
		TenantID: 1, OwnerID: "u1", Domain: types.ProfileDomainPerson,
		Key: "habit.schedule", Value: types.JSON(`"10:00-12:00"`),
		Confidence: 0.85, Status: types.ProfileStatusActive,
		EvidenceFingerprint: "fp2", UpdatedFrom: types.ProfileOriginBehavior,
	})
	require.NoError(t, err)
	require.NotEqual(t, first.ID, second.ID, "new value must be a new row")

	live, err := repo.ListFacets(ctx, 1, "u1", types.ProfileDomainPerson, "")
	require.NoError(t, err)
	require.Len(t, live, 1)
	require.Equal(t, second.ID, live[0].ID)

	old, err := repo.GetFacet(ctx, 1, "u1", first.ID)
	require.NoError(t, err)
	require.NotNil(t, old)
	require.Equal(t, types.ProfileStatusArchived, old.Status)
	require.NotNil(t, old.InvalidAt)
}

func TestUpsertFacetKeepsManualValue(t *testing.T) {
	repo := NewUserProfileRepository(newProfileTestDB(t))
	ctx := context.Background()

	_, err := repo.UpsertFacet(ctx, &types.ProfileFacet{
		TenantID: 1, OwnerID: "u1", Domain: types.ProfileDomainPerson,
		Key: "trait.communication", Value: types.JSON(`"我喜欢展开"`),
		Confidence: 0.6, Status: types.ProfileStatusActive,
		EvidenceFingerprint: "fp1", UpdatedFrom: types.ProfileOriginManual,
	})
	require.NoError(t, err)

	// 自动刷新尝试写新值：手改值必须保留。
	updated, err := repo.UpsertFacet(ctx, &types.ProfileFacet{
		TenantID: 1, OwnerID: "u1", Domain: types.ProfileDomainPerson,
		Key: "trait.communication", Value: types.JSON(`"结论先行"`),
		Confidence: 0.9, Status: types.ProfileStatusActive,
		EvidenceFingerprint: "fp2", UpdatedFrom: types.ProfileOriginMemory,
	})
	require.NoError(t, err)
	require.JSONEq(t, `"我喜欢展开"`, string(updated.Value))
	require.Equal(t, "fp2", updated.EvidenceFingerprint)
}

func TestUpdateFacetValueKeepsEvidence(t *testing.T) {
	repo := NewUserProfileRepository(newProfileTestDB(t))
	ctx := context.Background()
	f, err := repo.UpsertFacet(ctx, &types.ProfileFacet{
		TenantID: 1, OwnerID: "u1", Domain: types.ProfileDomainPerson,
		Key: "trait.communication", Value: types.JSON(`"结论先行"`),
		Confidence: 0.6, Status: types.ProfileStatusPending,
		EvidenceFingerprint: "fp", UpdatedFrom: types.ProfileOriginMemory,
	})
	require.NoError(t, err)

	require.NoError(t, repo.UpdateFacetValue(ctx, 1, "u1", f.ID, "", `"喜欢展开细节"`))
	got, err := repo.GetFacet(ctx, 1, "u1", f.ID)
	require.NoError(t, err)
	require.Equal(t, "fp", got.EvidenceFingerprint, "manual edit must not wipe evidence")
	require.Equal(t, types.ProfileOriginManual, got.UpdatedFrom)
	require.Equal(t, types.ProfileStatusActive, got.Status)
}

func TestClaimRefreshRespectsLease(t *testing.T) {
	repo := NewUserProfileRepository(newProfileTestDB(t))
	ctx := context.Background()
	require.NoError(t, repo.MarkDirty(ctx, 1, "u1", types.ProfileOriginMemory))

	now := time.Now()
	got, err := repo.ClaimRefresh(ctx, now, 5*time.Minute, 10)
	require.NoError(t, err)
	require.Len(t, got, 1)

	again, err := repo.ClaimRefresh(ctx, now.Add(time.Minute), 5*time.Minute, 10)
	require.NoError(t, err)
	require.Len(t, again, 0, "leased row must not be claimed twice")

	// 租约过期后可再次认领。
	later, err := repo.ClaimRefresh(ctx, now.Add(10*time.Minute), 5*time.Minute, 10)
	require.NoError(t, err)
	require.Len(t, later, 1)
}

func TestReleaseRefreshKeepsDirtyOnFailure(t *testing.T) {
	repo := NewUserProfileRepository(newProfileTestDB(t))
	ctx := context.Background()
	require.NoError(t, repo.MarkDirty(ctx, 1, "u1", types.ProfileOriginInsight))
	claimed, err := repo.ClaimRefresh(ctx, time.Now(), time.Minute, 10)
	require.NoError(t, err)
	require.Len(t, claimed, 1)

	// 失败路径：只清 inflight，dirty 保留。
	require.NoError(t, repo.ReleaseRefresh(ctx, []string{claimed[0].ID}, nil, ""))
	st, err := repo.GetRefreshState(ctx, 1, "u1", types.ProfileOriginInsight)
	require.NoError(t, err)
	require.True(t, st.Dirty)
	require.Nil(t, st.InflightAt)

	// 成功路径：清 dirty 并写 last_refresh_at。
	claimed2, err := repo.ClaimRefresh(ctx, time.Now(), time.Minute, 10)
	require.NoError(t, err)
	require.Len(t, claimed2, 1)
	now := time.Now()
	require.NoError(t, repo.ReleaseRefresh(ctx, []string{claimed2[0].ID}, &now, "cursor-1"))
	st2, err := repo.GetRefreshState(ctx, 1, "u1", types.ProfileOriginInsight)
	require.NoError(t, err)
	require.False(t, st2.Dirty)
	require.NotNil(t, st2.LastRefreshAt)
}
