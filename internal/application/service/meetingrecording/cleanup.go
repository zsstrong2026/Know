package meetingrecording

import (
	"context"
	"errors"
	"io/fs"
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

// audioBackoff 是「整批卡住」时把到期时间往后推的时长。
//
// 必须是清理周期量级（24h）：推得太短等于没推（下一轮又原样站在队头），
// 推得太长会让一块真的恢复了的存储多等好几天才被回收。
const audioBackoff = 24 * time.Hour

// CleanupExpiredAudio 清掉已过保留期的原始音频，保留转写与纪要。
//
// 只清音频列与存储对象，不动 segments/summary/status：用户回看不到原声，
// 但纪要、时间轴、事项都还在，这是「保留期」而不是「删除会议」。
//
// 单条失败不中断整轮，但处理方式分几种，返回值也分开统计：
//   - 文件删成功（或对象本来就不存在）→ 清空音频列，计入 cleared；
//   - 文件删失败 → 保留音频列，计入 skipped，留给下一轮（见下）。
//
// 为什么删除失败不清列：清列等于宣布「这个对象已经没了」，可它还在存储上；
// 行一旦失去 audio_path 就再也不会出现在 ListExpiredAudio 里，那份对象永远
// 无人回收。反过来「不清列」的代价只是这行下一轮再被扫到一次 —— 它仍然满足
// audio_expires_at <= now 且 audio_path 非空，天然就是有界重试，不需要
// audio_cleanup_attempts 这类需要迁移的计数列。
//
// 但「下一轮再扫」有个致命前提：队列必须能往前挪。ListExpiredAudio 按
// audio_expires_at 升序截窗口，一批永远删不掉的行会一直站在每个窗口的队头，
// 把它们后面所有到期音频一起饿死。所以整批都推不动时必须退避（TouchAudioExpiry），
// 见循环里的 progress == 0 分支。
//
// CAS 未命中（行在扫描之后被写入了新音频或已被删除）同样只记日志并计入 skipped：
// 那说明这条录音刚刚重新落盘（或已经不需要清），不是失败，也不再计入清理量。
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
		// progress 是本批真正推进过的行数：清空成功、或确认「这行不该由本轮清」
		// （CAS 未命中 = 刚被刷新/已删）都算推进 —— 两种情况下这一行都不会再以
		// 同一个到期时间出现在下一批里，窗口确实在往前挪。
		progress := 0
		// stalled 记本批「一行都没推进」的 id（删失败 / 清列报错 / 本轮早已放弃），
		// 用于整批卡住时的退避。
		stalled := make([]string, 0, len(rows))
		for _, rec := range rows {
			if rec == nil {
				continue
			}
			if abandoned[rec.ID] {
				// 本轮前面已经失败过的行又出现在窗口里：它依然推不动。
				stalled = append(stalled, rec.ID)
				continue
			}
			if delErr := s.deleteExpiredAudio(ctx, rec.AudioPath); delErr != nil {
				// 保留音频列等下一轮：这是「对象还在」的唯一事实来源。
				logger.Warnf(ctx, "meeting: delete expired audio %s (rec %s) failed, keep row for next sweep: %v",
					rec.AudioPath, rec.ID, delErr)
				abandoned[rec.ID] = true
				stalled = append(stalled, rec.ID)
				skipped++
				continue
			}
			ok, clearErr := s.repo.ClearAudio(ctx, rec.ID, rec.AudioPath)
			if clearErr != nil {
				logger.Warnf(ctx, "meeting: clear audio columns of %s failed: %v", rec.ID, clearErr)
				abandoned[rec.ID] = true
				stalled = append(stalled, rec.ID)
				skipped++
				continue
			}
			if !ok {
				// 行已被刷新（chunk finalize 写入了新的 audio_path，或已经软删/删除）：
				// 文件对象刚才已经按旧路径删掉，新对象仍在行上，本轮到此为止。
				// 这不算卡住：行的到期时间已被续期或被清空，不会再以同样的样子出现。
				logger.Infof(ctx, "meeting: skip clearing %s: audio_path no longer %q (row refreshed)",
					rec.ID, rec.AudioPath)
				abandoned[rec.ID] = true
				skipped++
				progress++
				continue
			}
			cleared++
			progress++
		}
		if progress == 0 {
			// 本批一行都没推进，而且它们全是队头：直接 break 会让下一轮（24 小时后）
			// 选到完全相同的这一批，队头永远不动、后面的到期音频永远扫不到。所以先把
			// 这些行的 audio_expires_at 推到未来（退避），让下一轮的窗口从后面的行
			// 开始 —— 队列头一定会轮换。
			//
			// 退避不是放弃回收：只改到期时间、不动 audio_path，时间一到照样被重扫。
			// 只在「整批都推不动」时才退避：混批里有正常行推进时，窗口自己会往前走，
			// 退避反而延后了真正可清的行。
			if len(stalled) > 0 {
				next := now.Add(audioBackoff)
				if touchErr := s.repo.TouchAudioExpiry(ctx, stalled, next); touchErr != nil {
					logger.Warnf(ctx, "meeting: backoff %d stuck rows failed: %v", len(stalled), touchErr)
				} else {
					logger.Warnf(ctx,
						"meeting: %d expired-audio rows all stuck this batch, backoff their expiry to %s",
						len(stalled), next.UTC().Format(time.RFC3339))
				}
			}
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
//
// 「对象本来就不存在」同样算成功：这是我们想要的结果已经成立，而把它当成失败
// 会让这行永远留在队列里 —— ListExpiredAudio 按 audio_expires_at 升序取批，
// 一条永远删不掉的行会永久占住每个 100 行窗口的头部，把后面所有到期音频饿死。
func (s *Service) deleteExpiredAudio(ctx context.Context, path string) error {
	if s.files == nil || path == "" {
		return nil
	}
	err := s.files.DeleteFile(ctx, path)
	if err != nil && errors.Is(err, fs.ErrNotExist) {
		// 本地存储的 DeleteFile 用 %w 包住 os.Remove 的错误，errors.Is 能穿透。
		logger.Infof(ctx, "meeting: audio %s already absent, treat as deleted", path)
		return nil
	}
	return err
}
