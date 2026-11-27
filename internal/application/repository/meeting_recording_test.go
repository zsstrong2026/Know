package repository

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/types"
)

func newMeetingDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.MeetingRecording{}, &types.MeetingRecordingChunk{}))
	return db
}

func newMeetingRow(id string) *types.MeetingRecording {
	now := time.Now().UTC()
	return &types.MeetingRecording{
		ID: id, TenantID: 1, OwnerID: "u1", ItemID: "item-1",
		Source: types.MeetingSourceUpload, Status: types.MeetingStatusQueued,
		Title: "周会", CreatedAt: now, UpdatedAt: now,
	}
}

func TestMeetingRecordingCreateAndGetIsScopedByOwner(t *testing.T) {
	repo := NewMeetingRecordingRepository(newMeetingDB(t))
	ctx := context.Background()

	require.NoError(t, repo.CreateRecording(ctx, newMeetingRow("r1")))

	got, err := repo.GetRecording(ctx, 1, "u1", "r1")
	require.NoError(t, err)
	require.Equal(t, "周会", got.Title)

	_, err = repo.GetRecording(ctx, 1, "u2", "r1")
	require.Error(t, err)
}

func TestMeetingRecordingUpdateFieldsDropsUnknownColumns(t *testing.T) {
	repo := NewMeetingRecordingRepository(newMeetingDB(t))
	ctx := context.Background()
	require.NoError(t, repo.CreateRecording(ctx, newMeetingRow("r1")))

	require.NoError(t, repo.UpdateFields(ctx, 1, "u1", "r1", map[string]any{
		"status":   types.MeetingStatusTranscribing,
		"owner_id": "attacker",
	}))

	got, err := repo.GetRecording(ctx, 1, "u1", "r1")
	require.NoError(t, err)
	require.Equal(t, types.MeetingStatusTranscribing, got.Status)
	require.Equal(t, "u1", got.OwnerID)
}

func TestMeetingRecordingChunkUpsertIsIdempotent(t *testing.T) {
	repo := NewMeetingRecordingRepository(newMeetingDB(t))
	ctx := context.Background()
	require.NoError(t, repo.CreateRecording(ctx, newMeetingRow("r1")))

	require.NoError(t, repo.UpsertChunk(ctx, &types.MeetingRecordingChunk{
		ID: "c1", RecordingID: "r1", Seq: 0, StartMs: 0, Bytes: 100,
		StoragePath: "p1", CreatedAt: time.Now().UTC(),
	}))
	require.NoError(t, repo.UpsertChunk(ctx, &types.MeetingRecordingChunk{
		ID: "c2", RecordingID: "r1", Seq: 0, StartMs: 0, Bytes: 200,
		StoragePath: "p2", CreatedAt: time.Now().UTC(),
	}))

	chunks, err := repo.ListChunks(ctx, "r1")
	require.NoError(t, err)
	require.Len(t, chunks, 1)
	require.EqualValues(t, 200, chunks[0].Bytes)
}

func TestMeetingRecordingListExpiredAudio(t *testing.T) {
	repo := NewMeetingRecordingRepository(newMeetingDB(t))
	ctx := context.Background()

	expired := newMeetingRow("r-expired")
	past := time.Now().Add(-time.Hour)
	expired.AudioExpiresAt = &past
	expired.AudioPath = "meeting/r-expired"
	require.NoError(t, repo.CreateRecording(ctx, expired))

	future := newMeetingRow("r-future")
	next := time.Now().Add(24 * time.Hour)
	future.AudioExpiresAt = &next
	require.NoError(t, repo.CreateRecording(ctx, future))

	rows, err := repo.ListExpiredAudio(ctx, time.Now(), 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "r-expired", rows[0].ID)
}
