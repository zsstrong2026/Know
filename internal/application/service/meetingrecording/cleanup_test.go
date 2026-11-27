package meetingrecording

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
)

// cleanupRepo 在 chunkRepo 的基础上实现保留期清理所需的两个方法。
//
// 复用 chunkRepo 而不是另起一个完整仓储替身：接口方法一大堆，多一个实现就多
// 一份会随接口演进而漂移的样板。嵌进去只需要覆盖「到期扫描」和「清音频列」。
type cleanupRepo struct {
	chunkRepo
	// rows 是全部录音；ListExpiredAudio 按 audio_expires_at 现场筛。
	rows []*types.MeetingRecording
	// listCalls / clearCalls 用来证明批量循环真的在推进，而不是空转。
	listCalls  int
	clearCalls int
	// failClear 里的 id 让 ClearAudio 返回错误（模拟行级失败）。
	failClear map[string]bool
}

func (r *cleanupRepo) ListExpiredAudio(
	_ context.Context, now time.Time, limit int,
) ([]*types.MeetingRecording, error) {
	r.listCalls++
	if limit <= 0 {
		limit = defaultCleanupBatch
	}
	out := make([]*types.MeetingRecording, 0, limit)
	for _, rec := range r.rows {
		if rec.AudioPath == "" || rec.AudioExpiresAt == nil {
			continue
		}
		if !rec.AudioExpiresAt.After(now) {
			out = append(out, rec)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

// ClearAudio 复刻仓储语义：清四列，只按 id 定位。
func (r *cleanupRepo) ClearAudio(_ context.Context, id string) error {
	r.clearCalls++
	if r.failClear[id] {
		return errors.New("clear audio failed")
	}
	for _, rec := range r.rows {
		if rec.ID != id {
			continue
		}
		rec.AudioPath = ""
		rec.AudioMime = ""
		rec.AudioBytes = 0
		rec.AudioExpiresAt = nil
	}
	return nil
}

// failingFiles 让指定路径的 DeleteFile 失败，其余照常删除并记账。
//
// deleted 由内嵌的 countingFiles 提供（chunk_test.go 里同一份实现）：
// DeleteFile 成功即从 objects 里摘掉，测试据此判断「文件真的没了」。
type failingFiles struct {
	*countingFiles
	failOn   map[string]bool
	failures int
}

func newFailingFiles() *failingFiles {
	return &failingFiles{countingFiles: newCountingFiles(), failOn: map[string]bool{}}
}

func (f *failingFiles) DeleteFile(ctx context.Context, path string) error {
	if f.failOn[path] {
		f.failures++
		return errors.New("storage unavailable")
	}
	return f.countingFiles.DeleteFile(ctx, path)
}

// deleted 报告某个音频对象是否已被删除。
func (f *failingFiles) deleted(path string) bool {
	_, still := f.objects[path]
	return !still
}

// retentionConfig 返回指定保留天数的会议配置。
func retentionConfig(days int) config.MeetingRecordingConfig {
	return config.MeetingRecordingConfig{RetentionDays: days, AudioMaxMB: 500}
}

// cleanupService 装一个带保留期配置的服务（queue/client/models 都用不上）。
func cleanupService(repo *cleanupRepo, files *failingFiles, retentionDays int) *Service {
	return NewService(repo, files, nil, nil, retentionConfig(retentionDays))
}

// expiredRecording 造一条音频已到期的录音（转写与纪要齐全）。
func expiredRecording(id, path string, expiresAt time.Time) *types.MeetingRecording {
	return &types.MeetingRecording{
		ID: id, TenantID: 1, OwnerID: "u1", ItemID: "i1",
		Status:         types.MeetingStatusReady,
		AudioPath:      path,
		AudioBytes:     1024,
		AudioMime:      "audio/mpeg",
		AudioExpiresAt: &expiresAt,
		Segments:       types.JSON(`[{"startMs":0,"endMs":1000,"text":"好","speaker":"spk0"}]`),
		SummaryJSON:    types.JSON(`{"title":"周会","keyPoints":[],"decisions":[],"openQuestions":[],"blockers":[],"actionItems":[]}`),
	}
}

// 断言：到期音频被删、音频列被清空，而转写/纪要/状态原样保留。
func TestCleanupClearsAudioButKeepsSummary(t *testing.T) {
	repo := &cleanupRepo{}
	past := time.Now().Add(-time.Hour)
	repo.rows = append(repo.rows, expiredRecording("r1", "meeting/r1/audio.mp3", past))
	files := newFailingFiles()
	files.objects["meeting/r1/audio.mp3"] = []byte("audio")

	svc := cleanupService(repo, files, 30)
	n, err := svc.CleanupExpiredAudio(context.Background(), time.Now(), 10)

	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.True(t, files.deleted("meeting/r1/audio.mp3"), "存储对象必须删掉")

	row := repo.rows[0]
	require.Empty(t, row.AudioPath)
	require.Empty(t, row.AudioMime)
	require.Zero(t, row.AudioBytes)
	require.Nil(t, row.AudioExpiresAt)
	require.NotEmpty(t, row.Segments, "转写必须保留")
	require.NotEmpty(t, row.SummaryJSON, "纪要必须保留")
	require.Equal(t, types.MeetingStatusReady, row.Status)
}

// 断言：RetentionDays = 0（永久保留）时一行都不碰，文件也不删。
func TestCleanupDisabledWhenRetentionIsZero(t *testing.T) {
	repo := &cleanupRepo{}
	past := time.Now().Add(-time.Hour)
	repo.rows = append(repo.rows, expiredRecording("r1", "meeting/r1/audio.mp3", past))
	files := newFailingFiles()
	files.objects["meeting/r1/audio.mp3"] = []byte("audio")

	svc := cleanupService(repo, files, 0)
	n, err := svc.CleanupExpiredAudio(context.Background(), time.Now(), 10)

	require.NoError(t, err)
	require.Zero(t, n)
	require.Zero(t, repo.listCalls, "永久保留时连查询都不该发")
	require.False(t, files.deleted("meeting/r1/audio.mp3"), "文件不能被删")
	require.Equal(t, "meeting/r1/audio.mp3", repo.rows[0].AudioPath)
	require.NotEmpty(t, repo.rows[0].Segments)
}

// 断言：一条的存储删除失败不影响另一条清理，函数也不因此报错。
func TestCleanupContinuesWhenOneDeleteFails(t *testing.T) {
	repo := &cleanupRepo{}
	past := time.Now().Add(-time.Hour)
	repo.rows = append(repo.rows,
		expiredRecording("bad", "meeting/bad/audio.mp3", past),
		expiredRecording("good", "meeting/good/audio.mp3", past),
	)
	files := newFailingFiles()
	files.objects["meeting/bad/audio.mp3"] = []byte("audio")
	files.objects["meeting/good/audio.mp3"] = []byte("audio")
	files.failOn["meeting/bad/audio.mp3"] = true

	svc := cleanupService(repo, files, 30)
	n, err := svc.CleanupExpiredAudio(context.Background(), time.Now(), 10)

	require.NoError(t, err, "单条失败不应让整轮清理失败")
	require.Equal(t, 2, n, "两行的音频列都应被清空（文件删不掉也要清列）")
	require.Equal(t, 1, files.failures)
	require.False(t, files.deleted("meeting/bad/audio.mp3"), "坏路径的文件仍在")
	require.True(t, files.deleted("meeting/good/audio.mp3"), "好的那条必须删掉")

	for _, row := range repo.rows {
		require.Empty(t, row.AudioPath)
	}
}

// 断言：batch 小于到期行数时，循环会把它们全部清完（而不是只处理第一批）。
func TestCleanupLoopsOverBatches(t *testing.T) {
	repo := &cleanupRepo{}
	past := time.Now().Add(-time.Hour)
	const total = 7
	for i := 0; i < total; i++ {
		id := "r" + string(rune('a'+i))
		repo.rows = append(repo.rows, expiredRecording(id, "meeting/"+id+"/audio.mp3", past))
	}
	files := newFailingFiles()
	for _, row := range repo.rows {
		files.objects[row.AudioPath] = []byte("audio")
	}

	svc := cleanupService(repo, files, 30)
	n, err := svc.CleanupExpiredAudio(context.Background(), time.Now(), 2)

	require.NoError(t, err)
	require.Equal(t, total, n, "分批（batch=2）也要把 7 行全部清掉")
	require.Greater(t, repo.listCalls, 1, "必须真的分多批扫描")
	require.Len(t, files.objects, 0, "所有音频对象都应被删")
	for _, row := range repo.rows {
		require.Empty(t, row.AudioPath)
	}
}

// 断言：还没到期的行不动。
func TestCleanupSkipsNotYetExpired(t *testing.T) {
	repo := &cleanupRepo{}
	future := time.Now().Add(24 * time.Hour)
	repo.rows = append(repo.rows, expiredRecording("r1", "meeting/r1/audio.mp3", future))
	files := newFailingFiles()
	files.objects["meeting/r1/audio.mp3"] = []byte("audio")

	svc := cleanupService(repo, files, 30)
	n, err := svc.CleanupExpiredAudio(context.Background(), time.Now(), 10)

	require.NoError(t, err)
	require.Zero(t, n)
	require.False(t, files.deleted("meeting/r1/audio.mp3"))
	require.Equal(t, "meeting/r1/audio.mp3", repo.rows[0].AudioPath)
}
