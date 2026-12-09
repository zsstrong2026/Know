// 主动推送的打扰策略：决定「什么时候可以打扰用户」与「一天能打扰几次」。
//
// 口径（对应 IM 超级助手的 Q2 打扰策略）：
//   - 只服务三类推送：用户显式设置的提醒、任务的实质进展、需要用户授权；
//     审批要能穿透夜间（用户不处理会卡住任务），提醒与进展受免打扰约束。
//   - 免打扰时段默认 22:00–08:00，按服务器本地时区判定；可用 push_quiet_hours
//     配置成 "HH:MM-HH:MM"，或填 off 关闭。
//   - 每人每天主动推送条数默认 20 条；审批不计入也不受限。
//
// 被拦下的推送返回哨兵错误，由调用方决定「延后重试」还是「丢弃」：
// 周期任务（如待办提醒）归还认领名额、下一轮再试，比静默吞掉更符合用户预期。
package im

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// PushKind 标注主动推送的目的。新增推送前必须先落到这里的某个 kind，
// 并想清楚它对用户的打扰语义，避免 PushService 演变成群发通道。
type PushKind string

const (
	// PushKindReminder 是用户显式设置的提醒（待办到期等）。
	PushKindReminder PushKind = "reminder"
	// PushKindProgress 是长任务的实质进展或终态回传。
	PushKindProgress PushKind = "progress"
	// PushKindApproval 是需要用户授权的动作，穿透免打扰与每日限额。
	PushKindApproval PushKind = "approval"
)

var (
	// ErrPushQuietHours 表示当前处于免打扰时段，调用方应延后重试。
	ErrPushQuietHours = errors.New("im push: suppressed during quiet hours")
	// ErrPushDailyLimit 表示当日打扰预算已用尽，调用方应丢弃或延后到次日。
	ErrPushDailyLimit = errors.New("im push: daily push budget exhausted")
)

const (
	// 默认免打扰窗口：夜间 22:00 到次日 08:00。
	defaultQuietStart = 22 * time.Hour
	defaultQuietEnd   = 8 * time.Hour
	// defaultPushDailyLimit 是每人每天的主动推送上限。
	defaultPushDailyLimit = 20
	// pushBudgetKeyPrefix 与其它 im:* Redis 键同前缀，便于排查。
	pushBudgetKeyPrefix = "im:push:budget:"
	// pushBudgetTTL 只需覆盖当天，留一天余量避免跨天边界丢计数。
	pushBudgetTTL = 48 * time.Hour
)

// PushPolicy 是一次推送的打扰策略快照。
type PushPolicy struct {
	quiet      bool
	quietStart time.Duration
	quietEnd   time.Duration
	dailyLimit int // <=0 表示不限制
}

// DefaultPushPolicy 返回默认策略：22:00–08:00 免打扰，每人每天 20 条。
func DefaultPushPolicy() PushPolicy {
	p, _ := ParsePushPolicy("", 0)
	return p
}

// ParsePushPolicy 把配置解析成策略；非法值回落到默认并返回错误供启动日志提示。
//
// quietHours 支持 "HH:MM-HH:MM"、"off"/"none"/"disabled"（关闭）与空串（默认）。
// dailyLimit 为 0 时取默认 20，负数表示不限制。
func ParsePushPolicy(quietHours string, dailyLimit int) (PushPolicy, error) {
	p := PushPolicy{
		quiet:      true,
		quietStart: defaultQuietStart,
		quietEnd:   defaultQuietEnd,
		dailyLimit: defaultPushDailyLimit,
	}

	var parseErr error
	switch raw := strings.TrimSpace(quietHours); {
	case raw == "":
		// 空配置走默认夜间窗口。
	case strings.EqualFold(raw, "off"), strings.EqualFold(raw, "none"), strings.EqualFold(raw, "disabled"):
		p.quiet = false
	default:
		start, end, err := parseQuietHours(raw)
		if err != nil {
			parseErr = err // 保留默认窗口，不让一个笔误把夜间保护关掉。
		} else {
			p.quietStart, p.quietEnd = start, end
		}
	}

	switch {
	case dailyLimit == 0:
		p.dailyLimit = defaultPushDailyLimit
	case dailyLimit < 0:
		p.dailyLimit = 0
	default:
		p.dailyLimit = dailyLimit
	}
	return p, parseErr
}

// parseQuietHours 解析 "HH:MM-HH:MM"，起止相同视为关闭免打扰。
func parseQuietHours(raw string) (time.Duration, time.Duration, error) {
	parts := strings.Split(raw, "-")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("免打扰时段格式应为 HH:MM-HH:MM，实际为 %q", raw)
	}
	start, err := time.Parse("15:04", strings.TrimSpace(parts[0]))
	if err != nil {
		return 0, 0, fmt.Errorf("免打扰开始时间非法：%w", err)
	}
	end, err := time.Parse("15:04", strings.TrimSpace(parts[1]))
	if err != nil {
		return 0, 0, fmt.Errorf("免打扰结束时间非法：%w", err)
	}
	return clockDuration(start), clockDuration(end), nil
}

// clockDuration 把 time.Parse 得到的 0 年基准时刻折算成当日偏移。
func clockDuration(t time.Time) time.Duration {
	return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute
}

// suppresses 判断这次推送是否该被免打扰拦下。审批始终放行。
func (p PushPolicy) suppresses(kind PushKind, now time.Time) bool {
	if !p.quiet || kind == PushKindApproval {
		return false
	}
	if p.quietStart == p.quietEnd {
		return false
	}
	cur := time.Duration(now.Hour())*time.Hour + time.Duration(now.Minute())*time.Minute
	if p.quietStart < p.quietEnd {
		return cur >= p.quietStart && cur < p.quietEnd
	}
	// 跨零点的窗口（如 22:00–08:00）：落在起点之后或终点之前都算夜间。
	return cur >= p.quietStart || cur < p.quietEnd
}

// counts 判断这次推送是否占用每日预算。审批不占用。
func (p PushPolicy) counts(kind PushKind) bool {
	return p.dailyLimit > 0 && kind != PushKindApproval
}

// budgetKey 生成按「天 + 租户 + 平台 + 用户」隔离的计数键。
func (p PushPolicy) budgetKey(tenantID uint64, platform, imUserID string, now time.Time) string {
	return fmt.Sprintf("%s%s:%d:%s:%s",
		pushBudgetKeyPrefix, now.Format("20060102"), tenantID, platform, imUserID)
}

// day 返回用于内存预算跨天重置的日期串。
func (p PushPolicy) day(now time.Time) string {
	return now.Format("20060102")
}

// pushBudget 统计每人每天的主动推送条数。
// 有 Redis 时多副本共享计数；没有时退化为进程内计数（单实例部署足够）。
type pushBudget struct {
	redis *redis.Client

	mu  sync.Mutex
	day string
	mem map[string]int
}

func newPushBudget(rdb *redis.Client) *pushBudget {
	return &pushBudget{redis: rdb}
}

// check 在真正发送前校验当日预算。Redis 故障时放行（打扰策略是软约束，
// 不该因为缓存不可用而吞掉用户自己设置的提醒）。
func (b *pushBudget) check(ctx context.Context, day, key string, limit int) error {
	if b == nil || limit <= 0 {
		return nil
	}
	if b.redis != nil {
		n, err := b.redis.Get(ctx, key).Int()
		if err != nil && !errors.Is(err, redis.Nil) {
			return nil
		}
		if n >= limit {
			return ErrPushDailyLimit
		}
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.day != day {
		b.day, b.mem = day, map[string]int{}
	}
	if b.mem[key] >= limit {
		return ErrPushDailyLimit
	}
	return nil
}

// commit 在推送成功后计数。计数失败只影响后续预算判断，不影响已送达的消息。
func (b *pushBudget) commit(ctx context.Context, day, key string) {
	if b == nil {
		return
	}
	if b.redis != nil {
		pipe := b.redis.Pipeline()
		pipe.Incr(ctx, key)
		pipe.Expire(ctx, key, pushBudgetTTL)
		_, _ = pipe.Exec(ctx)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.day != day {
		b.day, b.mem = day, map[string]int{}
	}
	b.mem[key]++
}
