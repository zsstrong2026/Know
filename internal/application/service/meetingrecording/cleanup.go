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
// 单条失败不中断整轮：存储删不掉（对象已被运维手工删掉、后端短暂不可用）
// 只记 warning 仍然照常清列 —— 否则一条坏记录会让所有用户的音频永远过期不掉。
// 返回值是「实际清空了多少行的音频列」，与文件是否删成功无关。
func (s *Service) CleanupExpiredAudio(ctx context.Context, now time.Time, batch int) (int, error) {
	// 永久保留：RetentionDays = 0 是运维显式表达的「别清」，此时连查询都不做，
	// 免得给一个只读配置项制造出写入路径。
	if s.cfg.RetentionDays <= 0 {
		return 0, nil
	}
	if s.repo == nil {
		return 0, nil
	}
	if batch <= 0 {
		batch = defaultCleanupBatch
	}

	cleared := 0
	for i := 0; i < cleanupMaxBatches; i++ {
		rows, err := s.repo.ListExpiredAudio(ctx, now, batch)
		if err != nil {
			return cleared, err
		}
		if len(rows) == 0 {
			break
		}
		for _, rec := range rows {
			if rec == nil {
				continue
			}
			if err := s.deleteExpiredAudio(ctx, rec.AudioPath); err != nil {
				// 先删文件再清列：文件删失败也继续清列，理由见函数注释。
				logger.Warnf(ctx, "meeting: delete expired audio %s (rec %s) failed: %v",
					rec.AudioPath, rec.ID, err)
			}
			if err := s.repo.ClearAudio(ctx, rec.ID); err != nil {
				logger.Warnf(ctx, "meeting: clear audio columns of %s failed: %v", rec.ID, err)
				continue
			}
			cleared++
		}
		// 这一批没拿满，说明已经没有更多到期行了。
		if len(rows) < batch {
			break
		}
	}
	return cleared, nil
}

// deleteExpiredAudio 删一个到期音频对象；空路径与未配置存储视为成功。
func (s *Service) deleteExpiredAudio(ctx context.Context, path string) error {
	if s.files == nil || path == "" {
		return nil
	}
	return s.files.DeleteFile(ctx, path)
}
