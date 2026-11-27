package meetingrecording

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
)

// cleanupMaxBatches 是单次清理最多跑几批。
//
// 循环的退出条件依赖「ClearAudio 真的把 audio_path 清空了」，否则
// ListExpiredAudio 会一直返回同一批行。仓储实现出错（静默 no-op）、或者
// 有人给 audio_expires_at 写了个永远 <= now 的值时，这里必须有一道硬闸，
// 不能让一个 24 小时才跑一次的定时任务卡在死循环里。
const cleanupMaxBatches = 20

// defaultCleanupBatch 是调用方没指定批量时的默认值（与仓储默认一致）。
const defaultCleanupBatch = 100

// CleanupExpiredAudio 清掉已过保留期的原始音频，保留转写与纪要。
//
// 只清音频列与存储对象，不动 segments/summary/status：用户回看不到原声，
// 但纪要、时间轴、事项都还在，这是「保留期」而不是「删除会议」。
//
// 单条失败不中断整轮，但处理方式分两种，返回值也分开统计：
//   - 文件删成功 → 清空音频列，计入 cleared；
//   - 文件删失败 → 保留音频列，计入 skipped，留给下一轮（见下）。
//
// 为什么删除失败不清列：清列等于宣布「这个对象已经没了」，可它还在存储上；
// 行一旦失去 audio_path 就再也不会出现在 ListExpiredAudio 里，那份对象永远
// 无人回收。反过来「不清列」的代价只是这行下一轮再被扫到一次 —— 它仍然满足
// audio_expires_at <= now 且 audio_path 非空，天然就是有界重试，不需要
// audio_cleanup_attempts 这类需要迁移的计数列。
//
// CAS 未命中（行在扫描之后被写入了新音频）同样只记日志并计入 skipped：那说明
// 这条录音刚刚重新落盘，本来就不该清，不是失败也不再计入清理量。
func (s *Service) CleanupExpiredAudio(
	ctx context.Context, now time.Time, batch int,
) (cleared, skipped int, err error) {
	// 永久保留：RetentionDays = 0 是运维显式表达的「别清」，此时连查询都不做，
	// 免得给一个只读配置项制造出写入路径。
	if s.cfg.RetentionDays <= 0 {
		return 0, 0, nil
	}
	if s.repo == nil {
		return 0, 0, nil
	}
	if batch <= 0 {
		batch = defaultCleanupBatch
	}

	// abandoned 记本轮已放弃的行。删文件失败的行不会被清列，下一批查询还会
	// 把它原样返回；不记下来就会在 20 批里对它重复调用 DeleteFile，既浪费
	// 存储侧的调用也把日志刷满。
	abandoned := make(map[string]bool)
	for i := 0; i < cleanupMaxBatches; i++ {
		rows, listErr := s.repo.ListExpiredAudio(ctx, now, batch)
		if listErr != nil {
			return cleared, skipped, listErr
		}
		if len(rows) == 0 {
			break
		}
		// handled 是本批真正推进过的行数；为 0 说明这一批全是本轮已放弃的行，
		// 再扫下去只是同一批数据的原地打转。
		handled := 0
		for _, rec := range rows {
			if rec == nil || abandoned[rec.ID] {
				continue
			}
			if delErr := s.deleteExpiredAudio(ctx, rec.AudioPath); delErr != nil {
				// 保留音频列等下一轮：这是「对象还在」的唯一事实来源。
				logger.Warnf(ctx, "meeting: delete expired audio %s (rec %s) failed, keep row for next sweep: %v",
					rec.AudioPath, rec.ID, delErr)
				abandoned[rec.ID] = true
				skipped++
				handled++
				continue
			}
			ok, clearErr := s.repo.ClearAudio(ctx, rec.ID, rec.AudioPath)
			if clearErr != nil {
				logger.Warnf(ctx, "meeting: clear audio columns of %s failed: %v", rec.ID, clearErr)
				abandoned[rec.ID] = true
				skipped++
				handled++
				continue
			}
			if !ok {
				// 行已被刷新（chunk finalize 写入了新的 audio_path，或已经软删/删除）：
				// 文件对象刚才已经按旧路径删掉，新对象仍在行上，本轮到此为止。
				logger.Infof(ctx, "meeting: skip clearing %s: audio_path no longer %q (row refreshed)",
					rec.ID, rec.AudioPath)
				abandoned[rec.ID] = true
				skipped++
				handled++
				continue
			}
			cleared++
			handled++
		}
		if handled == 0 {
			break
		}
		// 这一批没拿满，说明已经没有更多到期行了。
		if len(rows) < batch {
			break
		}
	}
	return cleared, skipped, nil
}

// deleteExpiredAudio 删一个到期音频对象；空路径与未配置存储视为成功。
func (s *Service) deleteExpiredAudio(ctx context.Context, path string) error {
	if s.files == nil || path == "" {
		return nil
	}
	return s.files.DeleteFile(ctx, path)
}
