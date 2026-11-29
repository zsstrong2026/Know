package meetingrecording

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"sort"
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
	partRepoStub
	chunkRepo
	// rows 是全部录音；ListExpiredAudio 按 audio_expires_at 现场筛。
	rows []*types.MeetingRecording
	// listCalls / clearCalls 用来证明批量循环真的在推进，而不是空转。
	listCalls  int
	clearCalls int
	// touchCalls 记 TouchAudioExpiry 被调用了几次（退避只在整批卡住时发生）。
	touchCalls int
	// failClear 里的 id 让 ClearAudio 返回错误（模拟行级失败）。
	failClear map[string]bool
	// onList 在每次 ListExpiredAudio 返回前调用，用来模拟「扫描之后、清理之前
	// 行被 chunk finalize 刷新了 audio_path」的竞态。
	onList func(call int)
	// ignoreCAS 为真时 ClearAudio 忽略 expectedPath 直接清列，用来证明 CAS
	// 守卫本身有效（对照组）。
	ignoreCAS bool
}

func (r *cleanupRepo) ListExpiredAudio(
	_ context.Context, now time.Time, limit int,
) ([]*types.MeetingRecording, error) {
	r.listCalls++
	if limit <= 0 {
		limit = defaultCleanupBatch
	}
	// 复刻真实仓储的排序：按 audio_expires_at 升序。退避（TouchAudioExpiry）之所以
	// 能让队头轮换，靠的就是这个顺序。
	eligible := make([]*types.MeetingRecording, 0, len(r.rows))
	for _, rec := range r.rows {
		if rec.AudioPath == "" || rec.AudioExpiresAt == nil {
			continue
		}
		if !rec.AudioExpiresAt.After(now) {
			eligible = append(eligible, rec)
		}
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		return eligible[i].AudioExpiresAt.Before(*eligible[j].AudioExpiresAt)
	})
	out := make([]*types.MeetingRecording, 0, limit)
	for _, rec := range eligible {
		// 返回副本：真实仓储也从库里读出一份快照，之后库里被改写时
		// 服务层手里的 audio_path 仍是旧值 —— CAS 正是靠这个差异生效。
		snapshot := *rec
		out = append(out, &snapshot)
		if len(out) >= limit {
			break
		}
	}
	// 交回结果之后再模拟「扫描完成后、清理之前」的并发刷新。
	if r.onList != nil {
		r.onList(r.listCalls)
	}
	return out, nil
}

// TouchAudioExpiry 复刻仓储语义：只推到期时间，不动 audio_path。
func (r *cleanupRepo) TouchAudioExpiry(
	_ context.Context, ids []string, next time.Time,
) error {
	r.touchCalls++
	for _, id := range ids {
		for _, rec := range r.rows {
			if rec.ID == id {
				at := next
				rec.AudioExpiresAt = &at
			}
		}
	}
	return nil
}

// ClearAudio 复刻仓储语义：CAS 命中才清四列。
func (r *cleanupRepo) ClearAudio(_ context.Context, id, expectedPath string) (bool, error) {
	r.clearCalls++
	if r.failClear[id] {
		return false, errors.New("clear audio failed")
	}
	for _, rec := range r.rows {
		if rec.ID != id {
			continue
		}
		if !r.ignoreCAS && rec.AudioPath != expectedPath {
			// 路径已被刷新成别的对象：真实仓储的 WHERE 不会命中。
			return false, nil
		}
		rec.AudioPath = ""
		rec.AudioMime = ""
		rec.AudioBytes = 0
		rec.AudioExpiresAt = nil
		return true, nil
	}
	return false, nil
}

// endlessExpiredRepo 每次扫描都返回「一批全新的到期行」，且 ClearAudio 总是成功。
//
// 它存在的唯一目的：让清理循环永远有活干，用来验证 cleanupMaxBatches 这道硬闸
// 真的会终止循环（否则测试会挂到超时）。
type endlessExpiredRepo struct {
	partRepoStub
	chunkRepo
	calls   int
	cleared int
}

func (r *endlessExpiredRepo) ListExpiredAudio(
	_ context.Context, now time.Time, limit int,
) ([]*types.MeetingRecording, error) {
	r.calls++
	if limit <= 0 {
		limit = defaultCleanupBatch
	}
	out := make([]*types.MeetingRecording, 0, limit)
	for i := 0; i < limit; i++ {
		id := fmt.Sprintf("r-%d-%d", r.calls, i)
		rec := expiredRecording(id, "meeting/"+id+"/audio.mp3", now.Add(-time.Hour))
		out = append(out, rec)
	}
	return out, nil
}

func (r *endlessExpiredRepo) ClearAudio(context.Context, string, string) (bool, error) {
	r.cleared++
	return true, nil
}

// failingFiles 让指定路径的 DeleteFile 失败，其余照常删除并记账。
//
// deleted 由内嵌的 countingFiles 提供（chunk_test.go 里同一份实现）：
// DeleteFile 成功即从 objects 里摘掉，测试据此判断「文件真的没了」。
type failingFiles struct {
	*countingFiles
	failOn   map[string]bool
	failures int
	// errOnMissing 为真时，删除一个「本来就不存在」的对象返回 fs.ErrNotExist，
	// 复刻 localFileService.DeleteFile 对 os.Remove 错误用 %w 包装的行为。
	errOnMissing bool
}

func newFailingFiles() *failingFiles {
	return &failingFiles{countingFiles: newCountingFiles(), failOn: map[string]bool{}}
}

func (f *failingFiles) DeleteFile(ctx context.Context, path string) error {
	if f.failOn[path] {
		f.failures++
		return errors.New("storage unavailable")
	}
	if f.errOnMissing {
		if _, ok := f.objects[path]; !ok {
			f.failures++
			// 与 localFileService.DeleteFile 同形：%w 包装，errors.Is 可穿透。
			return fmt.Errorf("failed to delete file: %w", fs.ErrNotExist)
		}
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
	cleared, skipped, err := svc.CleanupExpiredAudio(context.Background(), time.Now(), 10)

	require.NoError(t, err)
	require.Equal(t, 1, cleared)
	require.Zero(t, skipped)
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
	cleared, skipped, err := svc.CleanupExpiredAudio(context.Background(), time.Now(), 10)

	require.NoError(t, err)
	require.Zero(t, cleared)
	require.Zero(t, skipped)
	require.Zero(t, repo.listCalls, "永久保留时连查询都不该发")
	require.False(t, files.deleted("meeting/r1/audio.mp3"), "文件不能被删")
	require.Equal(t, "meeting/r1/audio.mp3", repo.rows[0].AudioPath)
	require.NotEmpty(t, repo.rows[0].Segments)
}

// 断言：存储删不掉时不清列（否则对象永久泄漏），只计入 skipped；
// 下一轮存储恢复后同一行会被重新扫到并成功清理。
func TestCleanupKeepsRowWhenDeleteFailsAndRetriesNextSweep(t *testing.T) {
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
	cleared, skipped, err := svc.CleanupExpiredAudio(context.Background(), time.Now(), 10)

	require.NoError(t, err, "单条失败不应让整轮清理失败")
	require.Equal(t, 1, cleared, "只有删成功的那行算清空")
	require.Equal(t, 1, skipped, "删失败的那行计入 skipped")
	require.Equal(t, 1, files.failures)
	require.True(t, files.deleted("meeting/good/audio.mp3"), "好的那条必须删掉")
	require.False(t, files.deleted("meeting/bad/audio.mp3"), "坏路径的文件仍在")

	// 关键：删失败的行必须完整保留音频列，否则行再也扫不到，对象永久泄漏。
	bad := repo.rows[0]
	require.Equal(t, "meeting/bad/audio.mp3", bad.AudioPath)
	require.NotNil(t, bad.AudioExpiresAt)
	require.Equal(t, int64(1024), bad.AudioBytes)
	require.NotEmpty(t, bad.Segments, "转写不受影响")
	require.Empty(t, repo.rows[1].AudioPath, "成功的那行已清空")

	listCallsAfterFirst := repo.listCalls

	// 下一轮：存储恢复。同一行必须被 ListExpiredAudio 再次返回并清理成功。
	delete(files.failOn, "meeting/bad/audio.mp3")
	cleared, skipped, err = svc.CleanupExpiredAudio(context.Background(), time.Now(), 10)

	require.NoError(t, err)
	require.Equal(t, 1, cleared, "重试轮应清掉上一轮留下的那行")
	require.Zero(t, skipped)
	require.True(t, files.deleted("meeting/bad/audio.mp3"), "重试轮的文件必须删掉")
	require.Empty(t, repo.rows[0].AudioPath)
	require.Nil(t, repo.rows[0].AudioExpiresAt)
	require.Greater(t, repo.listCalls, listCallsAfterFirst, "重试轮必须重新发起扫描")
}

// 断言：ClearAudio 报错（行级写失败）走 skipped 分支、不清列、不打挂整轮。
func TestCleanupSkipsRowWhenClearFails(t *testing.T) {
	repo := &cleanupRepo{failClear: map[string]bool{"bad": true}}
	past := time.Now().Add(-time.Hour)
	repo.rows = append(repo.rows,
		expiredRecording("bad", "meeting/bad/audio.mp3", past),
		expiredRecording("good", "meeting/good/audio.mp3", past),
	)
	files := newFailingFiles()
	files.objects["meeting/bad/audio.mp3"] = []byte("audio")
	files.objects["meeting/good/audio.mp3"] = []byte("audio")

	svc := cleanupService(repo, files, 30)
	cleared, skipped, err := svc.CleanupExpiredAudio(context.Background(), time.Now(), 10)

	require.NoError(t, err, "单行清列失败不应让整轮失败")
	require.Equal(t, 1, cleared)
	require.Equal(t, 1, skipped)
	require.GreaterOrEqual(t, repo.clearCalls, 2, "两行都要尝试清列")
	// 文件已按旧路径删掉，行保留原样等下一轮；下一轮 DeleteFile 对已删对象
	// 返回成功（countingFiles 语义），于是清列成功。
	require.Equal(t, "meeting/bad/audio.mp3", repo.rows[0].AudioPath)
	require.Empty(t, repo.rows[1].AudioPath)
}

// 断言：扫描之后行被刷新（chunk finalize 写入新 audio_path）时，CAS 未命中的
// 行不计入 cleared，也不会被盲清；对照组（ignoreCAS）则会把新指针擦掉，
// 说明守卫真的在起作用。
func TestCleanupDoesNotClearRefreshedRow(t *testing.T) {
	const oldPath = "meeting/r1/audio-v1.mp3"
	const newPath = "meeting/r1/audio-v2.mp3"

	t.Run("CAS loses and row keeps fresh pointer", func(t *testing.T) {
		repo := &cleanupRepo{}
		past := time.Now().Add(-time.Hour)
		repo.rows = append(repo.rows, expiredRecording("r1", oldPath, past))
		// 第一次扫描后模拟 finalize：把 audio_path 换成新对象并续期。
		repo.onList = func(call int) {
			if call == 1 {
				repo.rows[0].AudioPath = newPath
				future := time.Now().Add(24 * time.Hour)
				repo.rows[0].AudioExpiresAt = &future
			}
		}
		files := newFailingFiles()
		files.objects[oldPath] = []byte("v1")
		files.objects[newPath] = []byte("v2")

		svc := cleanupService(repo, files, 30)
		cleared, skipped, err := svc.CleanupExpiredAudio(context.Background(), time.Now(), 10)

		require.NoError(t, err)
		require.Zero(t, cleared, "CAS 未命中不能算清空")
		require.Equal(t, 1, skipped)
		require.Equal(t, newPath, repo.rows[0].AudioPath, "新鲜指针必须保留")
		require.NotNil(t, repo.rows[0].AudioExpiresAt, "续期后的到期时间必须保留")
		require.True(t, files.deleted(oldPath), "旧对象（本轮认定的到期对象）已被删掉")
		require.False(t, files.deleted(newPath), "新对象绝不能被删")
	})

	t.Run("blind clear would wipe the fresh pointer", func(t *testing.T) {
		repo := &cleanupRepo{ignoreCAS: true}
		past := time.Now().Add(-time.Hour)
		repo.rows = append(repo.rows, expiredRecording("r1", oldPath, past))
		repo.onList = func(call int) {
			if call == 1 {
				repo.rows[0].AudioPath = newPath
			}
		}
		files := newFailingFiles()
		files.objects[newPath] = []byte("v2")

		svc := cleanupService(repo, files, 30)
		cleared, _, err := svc.CleanupExpiredAudio(context.Background(), time.Now(), 10)

		require.NoError(t, err)
		require.Equal(t, 1, cleared)
		require.Empty(t, repo.rows[0].AudioPath, "对照组演示：按 id 盲清会擦掉新指针")
	})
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
	cleared, skipped, err := svc.CleanupExpiredAudio(context.Background(), time.Now(), 2)

	require.NoError(t, err)
	require.Equal(t, total, cleared, "分批（batch=2）也要把 7 行全部清掉")
	require.Zero(t, skipped)
	require.Greater(t, repo.listCalls, 1, "必须真的分多批扫描")
	require.Len(t, files.objects, 0, "所有音频对象都应被删")
	for _, row := range repo.rows {
		require.Empty(t, row.AudioPath)
	}
}

// 断言：cleanupMaxBatches 是硬闸 —— 仓储永远返回满批时循环也会终止，
// 且最多只跑 cleanupMaxBatches 批（不能一天一次的定时任务里死循环）。
func TestCleanupStopsAtMaxBatches(t *testing.T) {
	repo := &endlessExpiredRepo{}
	files := newFailingFiles()
	svc := NewService(repo, files, nil, nil, retentionConfig(30))

	const batch = 3
	cleared, skipped, err := svc.CleanupExpiredAudio(context.Background(), time.Now(), batch)

	require.NoError(t, err)
	require.Zero(t, skipped)
	require.Equal(t, cleanupMaxBatches, repo.calls, "必须恰好停在批数上限上")
	require.Equal(t, cleanupMaxBatches*batch, cleared, "每批都必须被处理")
	require.Equal(t, cleared, repo.cleared)
}

// 断言：还没到期的行不动。
func TestCleanupSkipsNotYetExpired(t *testing.T) {
	repo := &cleanupRepo{}
	future := time.Now().Add(24 * time.Hour)
	repo.rows = append(repo.rows, expiredRecording("r1", "meeting/r1/audio.mp3", future))
	files := newFailingFiles()
	files.objects["meeting/r1/audio.mp3"] = []byte("audio")

	svc := cleanupService(repo, files, 30)
	cleared, skipped, err := svc.CleanupExpiredAudio(context.Background(), time.Now(), 10)

	require.NoError(t, err)
	require.Zero(t, cleared)
	require.Zero(t, skipped)
	require.False(t, files.deleted("meeting/r1/audio.mp3"))
	require.Equal(t, "meeting/r1/audio.mp3", repo.rows[0].AudioPath)
}

// 断言：对象已经不存在（存储报 fs.ErrNotExist）按成功处理 —— 行被清空，
// 而不是留在队列里变成永久失败。
//
// 用户手删会议时先软删再删文件，若文件其实早已不在（重试、外部清理），
// 修复前这一行会带着 audio_path 永远站在 ListExpiredAudio 的队头。
func TestCleanupTreatsMissingObjectAsCleared(t *testing.T) {
	repo := &cleanupRepo{}
	past := time.Now().Add(-time.Hour)
	repo.rows = append(repo.rows, expiredRecording("r1", "meeting/r1/audio.mp3", past))
	files := newFailingFiles()
	// 存储里没有这个对象，且删除缺失对象会报 fs.ErrNotExist。
	files.errOnMissing = true

	svc := cleanupService(repo, files, 30)
	cleared, skipped, err := svc.CleanupExpiredAudio(context.Background(), time.Now(), 10)

	require.NoError(t, err)
	require.Equal(t, 1, cleared, "对象已不存在 = 想要的结果已成立，算清空")
	require.Zero(t, skipped)
	require.Empty(t, repo.rows[0].AudioPath, "行必须被清空，不能再成为清理候选")
	require.Nil(t, repo.rows[0].AudioExpiresAt)
	require.Zero(t, repo.touchCalls, "正常推进时不该发生退避")
}

// 断言：整批都删不掉时，队头会通过 TouchAudioExpiry 退避让位，下一轮窗口
// 从后面的行开始 —— 这正是「毒行不能堵死整条队列」的自愈机制。
func TestCleanupBacksOffStuckBatchSoNextSweepAdvances(t *testing.T) {
	repo := &cleanupRepo{}
	now := time.Now()
	// 三条更早到期的「毒行」+ 一条稍晚到期的正常行；batch=3 时第一窗口全是毒行。
	repo.rows = append(repo.rows,
		expiredRecording("poison-1", "meeting/p1/audio.mp3", now.Add(-3*time.Hour)),
		expiredRecording("poison-2", "meeting/p2/audio.mp3", now.Add(-2*time.Hour)),
		expiredRecording("poison-3", "meeting/p3/audio.mp3", now.Add(-time.Hour)),
		expiredRecording("good", "meeting/good/audio.mp3", now.Add(-30*time.Minute)),
	)
	files := newFailingFiles()
	for _, path := range []string{
		"meeting/p1/audio.mp3", "meeting/p2/audio.mp3",
		"meeting/p3/audio.mp3", "meeting/good/audio.mp3",
	} {
		files.objects[path] = []byte("audio")
	}
	files.failOn["meeting/p1/audio.mp3"] = true
	files.failOn["meeting/p2/audio.mp3"] = true
	files.failOn["meeting/p3/audio.mp3"] = true

	svc := cleanupService(repo, files, 30)
	cleared, skipped, err := svc.CleanupExpiredAudio(context.Background(), now, 3)

	require.NoError(t, err)
	require.Zero(t, cleared, "第一窗口全是毒行，一行都清不掉")
	require.Equal(t, 3, skipped)
	require.Equal(t, 1, repo.touchCalls, "整批卡住必须触发一次退避")

	// 退避把三条毒行的到期时间推到未来，且保留 audio_path（仍是回收对象）。
	for _, row := range repo.rows[:3] {
		require.NotEmpty(t, row.AudioPath, "退避不能清掉指针，否则对象永久泄漏")
		require.NotNil(t, row.AudioExpiresAt)
		require.True(t, row.AudioExpiresAt.After(now), "毒行的到期时间必须被推后")
	}

	// 下一轮：毒行已不在窗口里，正常行被清掉。
	cleared, skipped, err = svc.CleanupExpiredAudio(context.Background(), now.Add(time.Minute), 3)

	require.NoError(t, err)
	require.Equal(t, 1, cleared, "退避之后队列头轮换，后面的行必须被扫到")
	require.False(t, files.deleted("meeting/p1/audio.mp3"), "毒行的对象仍在（存储一直失败）")
	require.True(t, files.deleted("meeting/good/audio.mp3"), "正常行这一轮必须被清掉")
}

// 断言：Delete 删掉对象之后顺手把 audio_path 清空，让这行永远不会成为清理候选。
//
// 修复前 Delete 只软删 + 删文件，audio_path 仍留在行上：这份对象已经不存在，
// 而清理任务每轮都会再拿它去删一次（必然失败），最终占据队列头部。
func TestDeleteClearsAudioPointer(t *testing.T) {
	rec := expiredRecording("r1", "meeting/r1/audio.mp3", time.Now().Add(-time.Hour))
	// callerCtx 的属主是 user-a（expiredRecording 默认造的是 u1）。
	rec.OwnerID = "user-a"
	repo := &cleanupRepo{rows: []*types.MeetingRecording{rec}}
	repo.rec = rec // chunkRepo.GetRecording 从 rec 取
	files := newFailingFiles()
	files.objects["meeting/r1/audio.mp3"] = []byte("audio")

	svc := cleanupService(repo, files, 30)
	require.NoError(t, svc.Delete(callerCtx(), "r1"))

	require.True(t, files.deleted("meeting/r1/audio.mp3"), "对象必须被删掉")
	require.Empty(t, rec.AudioPath, "删完之后必须清掉指针，否则这行会被清理任务反复扫到")
	require.Zero(t, rec.AudioBytes)
	require.Nil(t, rec.AudioExpiresAt)
	require.Len(t, repo.rows, 1, "软删是唯一删除方式，行本身还在")

	// 后续清理扫不到它了。
	repo.listCalls = 0
	cleared, _, err := svc.CleanupExpiredAudio(context.Background(), time.Now(), 10)
	require.NoError(t, err)
	require.Zero(t, cleared)
}
