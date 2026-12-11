// push_dedupe.go 是主动推送的幂等兜底：同一来源的同一类文案在窗口期内只真正发送一次。
//
// 为什么需要它：推送调用方并不天然幂等——待办提醒每 5 分钟扫一次、SOP 每 2 秒跑一轮、
// 多副本时每个进程都会执行清扫，任何一处逻辑抖动都可能把同一条通知重复发给用户。
// 在这里按「来源 + 文案」占位，命中即视为已送达，是最后一道防线。
//
// 键的组成：租户/平台/用户 + kind + source_type + source_id + 文案摘要。
//   - 只有带来源引用（ref.SourceID 非空）的推送参与去重；无引用的推送（一次性文案）
//     保持原语义，避免误吞调用方有意的重复内容。
//   - 文案摘要参与键：同一来源换了内容（如进度 30%→60%）仍能正常推送。
//
// 存储与 pushBudget 同构：有 Redis 时多副本共享（SETNX + TTL），无 Redis 时退化为
// 进程内 map；Redis 故障时放行（宁可重复，不可丢提醒）。
package im

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Tencent/WeKnora/internal/types"
)

const (
	// pushDedupeKeyPrefix 与其它 im:* Redis 键同前缀，便于排查。
	pushDedupeKeyPrefix = "im:push:dedupe:"
	// pushDedupeTTL 是去重窗口。取 10 分钟而非 24 小时，是因为「同来源 + 同文案」
	// 隔了较长时间再次出现往往属于合法的新事件（如节点被打回后重新待审批、审批
	// 超时提醒），长窗口会把它们静默吞掉；而真正的重复（并发副本、调度器重跑、
	// 调用方重试）都发生在秒级到分钟级，短窗口足够覆盖。
	pushDedupeTTL = 10 * time.Minute
	// pushDedupeMemSweep 是内存实现的清理阈值：过期条目攒到这么多再顺手清一遍。
	pushDedupeMemSweep = 1024
)

// pushDedupeKey 计算一次推送的幂等键；无来源引用的推送返回空串（不参与去重）。
func pushDedupeKey(
	tenantID uint64, platform, imUserID string, kind PushKind, ref types.PushRef, text string,
) string {
	if ref.SourceID == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(text))
	return fmt.Sprintf("%s%d:%s:%s:%s:%s:%s:%s",
		pushDedupeKeyPrefix, tenantID, platform, imUserID, kind,
		ref.SourceType, ref.SourceID, hex.EncodeToString(sum[:8]))
}

// pushDedupe 记录「哪些推送已经发过」。nil 接收者视为不启用。
type pushDedupe struct {
	redis *redis.Client
	ttl   time.Duration

	mu  sync.Mutex
	mem map[string]time.Time // key → 过期时刻
}

func newPushDedupe(rdb *redis.Client) *pushDedupe {
	return &pushDedupe{redis: rdb, ttl: pushDedupeTTL}
}

// claim 尝试占位，true 表示本次调用拿到发送权；key 为空或存储故障时一律放行。
func (d *pushDedupe) claim(ctx context.Context, key string) bool {
	if d == nil || key == "" {
		return true
	}
	if d.redis != nil {
		ok, err := d.redis.SetNX(ctx, key, "1", d.ttl).Result()
		if err != nil {
			return true // 缓存不可用时放行，重复打扰比丢提醒更容易接受
		}
		return ok
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	if d.mem == nil {
		d.mem = map[string]time.Time{}
	}
	now := time.Now()
	if exp, ok := d.mem[key]; ok && exp.After(now) {
		return false
	}
	if len(d.mem) > pushDedupeMemSweep {
		for k, exp := range d.mem {
			if !exp.After(now) {
				delete(d.mem, k)
			}
		}
	}
	d.mem[key] = now.Add(d.ttl)
	return true
}

// release 在发送失败时归还占位：下一轮巡检还能重试同一条推送。
func (d *pushDedupe) release(ctx context.Context, key string) {
	if d == nil || key == "" {
		return
	}
	if d.redis != nil {
		_ = d.redis.Del(ctx, key).Err()
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.mem, key)
}
