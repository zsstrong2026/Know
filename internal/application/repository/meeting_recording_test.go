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

// 在途计数只看真正占用 ASR 的状态，且跨用户统计、不含软删。
func TestMeetingRecordingCountActiveTranscriptions(t *testing.T) {
	repo := NewMeetingRecordingRepository(newMeetingDB(t))
	ctx := context.Background()

	add := func(id, owner, status string) {
		row := newMeetingRow(id)
		row.OwnerID = owner
		row.Status = status
		require.NoError(t, repo.CreateRecording(ctx, row))
	}
	add("q", "u1", types.MeetingStatusQueued)
	add("t", "u2", types.MeetingStatusTranscribing) // 别人的任务同样占用服务
	add("s", "u1", types.MeetingStatusSummarizing)
	add("r", "u1", types.MeetingStatusReady)   // 已完成，不占服务
	add("d", "u1", types.MeetingStatusDraft)   // 草稿还没进流水线
	add("f", "u1", types.MeetingStatusFailed)  // 已失败

	count, err := repo.CountActiveTranscriptions(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 3, count)

	// 软删后的行不会再被 worker 处理，不应计入。
	require.NoError(t, repo.SoftDelete(ctx, 1, "u1", "q"))
	count, err = repo.CountActiveTranscriptions(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 2, count)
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

func TestMeetingRecordingListExpiredAudioIncludesSoftDeleted(t *testing.T) {
	repo := NewMeetingRecordingRepository(newMeetingDB(t))
	ctx := context.Background()

	// 软删不动 audio_path / audio_expires_at：Delete 是先软删再删文件，文件删失败时
	// 只有保留期任务这一条兜底。若这里把软删行过滤掉，那份对象就永远无人回收。
	gone := newMeetingRow("r-gone")
	past := time.Now().Add(-time.Hour)
	gone.AudioExpiresAt = &past
	gone.AudioPath = "meeting/r-gone"
	require.NoError(t, repo.CreateRecording(ctx, gone))
	require.NoError(t, repo.SoftDelete(ctx, 1, "u1", "r-gone"))

	rows, err := repo.ListExpiredAudio(ctx, time.Now(), 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "r-gone", rows[0].ID)

	// 清列同样要能命中软删行，否则对象删掉了、行却永远带着 audio_path。
	cleared, err := repo.ClearAudio(ctx, "r-gone", "meeting/r-gone")
	require.NoError(t, err)
	require.True(t, cleared)
	rows, err = repo.ListExpiredAudio(ctx, time.Now(), 10)
	require.NoError(t, err)
	require.Len(t, rows, 0)
}

func TestMeetingRecordingClearAudioIsCASOnPath(t *testing.T) {
	repo := NewMeetingRecordingRepository(newMeetingDB(t))
	ctx := context.Background()

	rec := newMeetingRow("r1")
	past := time.Now().Add(-time.Hour)
	rec.AudioExpiresAt = &past
	rec.AudioPath = "meeting/r1-v1.webm"
	rec.AudioMime = "audio/webm"
	rec.AudioBytes = 4096
	require.NoError(t, repo.CreateRecording(ctx, rec))

	// 扫描之后、清理之前被 chunk finalize 刷新成新对象：旧路径的 CAS 必须落空。
	next := time.Now().Add(24 * time.Hour)
	require.NoError(t, repo.UpdateFields(ctx, 1, "u1", "r1", map[string]any{
		"audio_path":       "meeting/r1-v2.webm",
		"audio_expires_at": next,
	}))

	cleared, err := repo.ClearAudio(ctx, "r1", "meeting/r1-v1.webm")
	require.NoError(t, err)
	require.False(t, cleared, "路径已变，CAS 不能命中")

	got, err := repo.GetRecording(ctx, 1, "u1", "r1")
	require.NoError(t, err)
	require.Equal(t, "meeting/r1-v2.webm", got.AudioPath, "新指针必须原样保留")
	require.NotNil(t, got.AudioExpiresAt)
	require.Equal(t, "audio/webm", got.AudioMime)
	require.EqualValues(t, 4096, got.AudioBytes)

	// 用当前路径再清一次才命中。
	cleared, err = repo.ClearAudio(ctx, "r1", "meeting/r1-v2.webm")
	require.NoError(t, err)
	require.True(t, cleared)

	got, err = repo.GetRecording(ctx, 1, "u1", "r1")
	require.NoError(t, err)
	require.Empty(t, got.AudioPath)
	require.Empty(t, got.AudioMime)
	require.Zero(t, got.AudioBytes)
	require.Nil(t, got.AudioExpiresAt)
}

func TestMeetingRecordingClearAudioRejectsEmptyExpectedPath(t *testing.T) {
	repo := NewMeetingRecordingRepository(newMeetingDB(t))
	ctx := context.Background()

	rec := newMeetingRow("r1")
	rec.AudioPath = "meeting/r1.webm"
	past := time.Now().Add(-time.Hour)
	rec.AudioExpiresAt = &past
	require.NoError(t, repo.CreateRecording(ctx, rec))

	// 空路径会让 WHERE 退化成「按 id 盲清」，正是 CAS 要挡掉的情形。
	cleared, err := repo.ClearAudio(ctx, "r1", "")
	require.NoError(t, err)
	require.False(t, cleared)

	got, err := repo.GetRecording(ctx, 1, "u1", "r1")
	require.NoError(t, err)
	require.Equal(t, "meeting/r1.webm", got.AudioPath)
}

func TestMeetingRecordingListRecordingsSkipsSoftDeletedAndOtherTenant(t *testing.T) {
	repo := NewMeetingRecordingRepository(newMeetingDB(t))
	ctx := context.Background()

	require.NoError(t, repo.CreateRecording(ctx, newMeetingRow("r-live")))
	require.NoError(t, repo.CreateRecording(ctx, newMeetingRow("r-deleted")))
	require.NoError(t, repo.SoftDelete(ctx, 1, "u1", "r-deleted"))

	other := newMeetingRow("r-other-tenant")
	other.TenantID = 2
	require.NoError(t, repo.CreateRecording(ctx, other))

	rows, err := repo.ListRecordings(ctx, 1, "u1", 50)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "r-live", rows[0].ID)

	otherTenant, err := repo.ListRecordings(ctx, 2, "u1", 50)
	require.NoError(t, err)
	require.Len(t, otherTenant, 1)
	require.Equal(t, "r-other-tenant", otherTenant[0].ID)

	missing, err := repo.ListRecordings(ctx, 3, "u1", 50)
	require.NoError(t, err)
	require.Len(t, missing, 0)
}

// 断言：状态谓词命中才写，未命中一个字都不改（取消不能被并发 worker 覆盖）。
func TestMeetingRecordingUpdateFieldsIfStatusPredicate(t *testing.T) {
	repo := NewMeetingRecordingRepository(newMeetingDB(t))
	ctx := context.Background()
	require.NoError(t, repo.CreateRecording(ctx, newMeetingRow("r1")))

	// 行是 queued，只允许写 transcribing/summarizing → 命中。
	written, err := repo.UpdateFieldsIfStatus(ctx, 1, "u1", "r1",
		[]string{types.MeetingStatusQueued, types.MeetingStatusTranscribing},
		map[string]any{"status": types.MeetingStatusTranscribing})
	require.NoError(t, err)
	require.True(t, written)

	got, err := repo.GetRecording(ctx, 1, "u1", "r1")
	require.NoError(t, err)
	require.Equal(t, types.MeetingStatusTranscribing, got.Status)

	// 用户并发取消：再想让行回到 ready 必须落空（这就是 TOCTOU 的那一步）。
	require.NoError(t, repo.UpdateFields(ctx, 1, "u1", "r1",
		map[string]any{"status": types.MeetingStatusCancelled}))
	written, err = repo.UpdateFieldsIfStatus(ctx, 1, "u1", "r1",
		[]string{types.MeetingStatusTranscribing},
		map[string]any{"status": types.MeetingStatusReady})
	require.NoError(t, err)
	require.False(t, written, "cancelled 之后不再满足谓词，写入必须被拒绝")

	got, err = repo.GetRecording(ctx, 1, "u1", "r1")
	require.NoError(t, err)
	require.Equal(t, types.MeetingStatusCancelled, got.Status, "取消不能被覆盖")

	// 白名单之外的列同样被丢弃。
	written, err = repo.UpdateFieldsIfStatus(ctx, 1, "u1", "r1",
		[]string{types.MeetingStatusCancelled}, map[string]any{"owner_id": "attacker"})
	require.NoError(t, err)
	require.True(t, written, "谓词命中即算写入（只是没有合法列可改）")
	got, err = repo.GetRecording(ctx, 1, "u1", "r1")
	require.NoError(t, err)
	require.Equal(t, "u1", got.OwnerID)

	// allowed 为空表示什么都不写；行不存在同样是 false + 无错误。
	written, err = repo.UpdateFieldsIfStatus(ctx, 1, "u1", "r1", nil,
		map[string]any{"status": types.MeetingStatusReady})
	require.NoError(t, err)
	require.False(t, written)
	written, err = repo.UpdateFieldsIfStatus(ctx, 1, "u1", "missing",
		[]string{types.MeetingStatusQueued}, map[string]any{"status": types.MeetingStatusReady})
	require.NoError(t, err)
	require.False(t, written)
}

// 断言：谓词未命中时返回 false 而不是 gorm.ErrRecordNotFound —— 对状态机而言
// 「轮不到我写」与「行没了」是同一件事，调用方只有一条分支要处理。
func TestMeetingRecordingUpdateFieldsIfStatusNoRowIsFalseNotError(t *testing.T) {
	repo := NewMeetingRecordingRepository(newMeetingDB(t))
	written, err := repo.UpdateFieldsIfStatus(context.Background(), 1, "u1", "nope",
		[]string{types.MeetingStatusQueued}, map[string]any{"status": types.MeetingStatusReady})
	require.NoError(t, err)
	require.False(t, written)
}

// 从后面的行开始 —— 毒行不能再永久占据队头（这是清理自愈的仓储侧保证）。
func TestMeetingRecordingTouchAudioExpiryRotatesQueueHead(t *testing.T) {
	db := newMeetingDB(t)
	repo := NewMeetingRecordingRepository(db)
	ctx := context.Background()

	past := time.Now().Add(-time.Hour).UTC()
	stuckIDs := []string{"stuck-1", "stuck-2", "stuck-3"}
	for i, id := range stuckIDs {
		row := newMeetingRow(id)
		at := past.Add(time.Duration(i) * time.Minute)
		row.AudioExpiresAt = &at
		row.AudioPath = "meeting/" + id + "/audio.mp3"
		require.NoError(t, repo.CreateRecording(ctx, row))
	}
	good := newMeetingRow("good")
	goodAt := past.Add(10 * time.Minute)
	good.AudioExpiresAt = &goodAt
	good.AudioPath = "meeting/good/audio.mp3"
	require.NoError(t, repo.CreateRecording(ctx, good))

	rows, err := repo.ListExpiredAudio(ctx, time.Now(), 3)
	require.NoError(t, err)
	require.Len(t, rows, 3)
	require.Equal(t, "stuck-1", rows[0].ID, "毒行本来占据队头")

	next := time.Now().Add(24 * time.Hour).UTC()
	require.NoError(t, repo.TouchAudioExpiry(ctx, stuckIDs, next))

	rows, err = repo.ListExpiredAudio(ctx, time.Now(), 3)
	require.NoError(t, err)
	require.Len(t, rows, 1, "退避之后只剩下正常行到期")
	require.Equal(t, "good", rows[0].ID)

	// 退避只改到期时间：对象指针必须原样保留，否则那份对象再也没人回收。
	var touched types.MeetingRecording
	require.NoError(t, db.Where("id = ?", "stuck-1").Take(&touched).Error)
	require.Equal(t, "meeting/stuck-1/audio.mp3", touched.AudioPath)
	require.NotNil(t, touched.AudioExpiresAt)
	require.True(t, touched.AudioExpiresAt.After(time.Now()), "到期时间必须被推到未来")

	// 空 ids 是 no-op（GORM 的 IN () 会生成非法 SQL）。
	require.NoError(t, repo.TouchAudioExpiry(ctx, nil, next))
}
