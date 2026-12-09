package im

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// at 构造当天某个时刻，用于免打扰窗口判定。
func at(hour, minute int) time.Time {
	return time.Date(2026, 12, 9, hour, minute, 0, 0, time.Local)
}

func TestParsePushPolicyDefaults(t *testing.T) {
	p, err := ParsePushPolicy("", 0)
	require.NoError(t, err)
	require.True(t, p.quiet)
	require.Equal(t, defaultPushDailyLimit, p.dailyLimit)
	require.True(t, p.suppresses(PushKindReminder, at(23, 0)))
	require.False(t, p.suppresses(PushKindReminder, at(12, 0)))
}

func TestParsePushPolicyOff(t *testing.T) {
	for _, raw := range []string{"off", "OFF", "none", "disabled"} {
		p, err := ParsePushPolicy(raw, 5)
		require.NoError(t, err)
		require.False(t, p.quiet, raw)
		require.Equal(t, 5, p.dailyLimit)
	}
}

func TestParsePushPolicyInvalidFallsBack(t *testing.T) {
	p, err := ParsePushPolicy("25:00-08:00", 0)
	require.Error(t, err)
	// 非法值保留默认夜间保护，不能因笔误把免打扰关掉。
	require.True(t, p.quiet)
	require.True(t, p.suppresses(PushKindProgress, at(23, 0)))
}

func TestParsePushPolicyNegativeLimit(t *testing.T) {
	p, _ := ParsePushPolicy("", -1)
	require.Equal(t, 0, p.dailyLimit)
	require.False(t, p.counts(PushKindReminder))
}

func TestQuietHoursCrossMidnight(t *testing.T) {
	p, err := ParsePushPolicy("22:00-08:00", 20)
	require.NoError(t, err)

	require.True(t, p.suppresses(PushKindReminder, at(22, 0)))
	require.True(t, p.suppresses(PushKindReminder, at(23, 59)))
	require.True(t, p.suppresses(PushKindReminder, at(0, 0)))
	require.True(t, p.suppresses(PushKindReminder, at(7, 59)))
	require.False(t, p.suppresses(PushKindReminder, at(8, 0)))
	require.False(t, p.suppresses(PushKindReminder, at(12, 0)))
}

func TestQuietHoursSameDayWindow(t *testing.T) {
	p, err := ParsePushPolicy("12:00-14:00", 20)
	require.NoError(t, err)

	require.True(t, p.suppresses(PushKindProgress, at(12, 30)))
	require.False(t, p.suppresses(PushKindProgress, at(14, 0)))
	require.False(t, p.suppresses(PushKindProgress, at(11, 59)))
}

// 审批穿透免打扰，也不占每日预算。
func TestApprovalBypassesPolicy(t *testing.T) {
	p, _ := ParsePushPolicy("", 1)
	require.False(t, p.suppresses(PushKindApproval, at(23, 0)))
	require.False(t, p.counts(PushKindApproval))
}

// 免打扰起止相同视为关闭，避免 "00:00-00:00" 被误读成全天静音。
func TestQuietHoursZeroLengthDisabled(t *testing.T) {
	p, err := ParsePushPolicy("00:00-00:00", 20)
	require.NoError(t, err)
	require.False(t, p.suppresses(PushKindReminder, at(0, 0)))
}

func TestMemoryBudgetResetsNextDay(t *testing.T) {
	ctx := context.Background()
	b := newPushBudget(nil)
	day1 := budgetDay(0)
	day2 := budgetDay(1)

	require.NoError(t, b.check(ctx, day1, "k", 1))
	b.commit(ctx, day1, "k")
	require.ErrorIs(t, b.check(ctx, day1, "k", 1), ErrPushDailyLimit)

	// 次日计数从头开始。
	require.NoError(t, b.check(ctx, day2, "k", 1))
}

// budgetDay 返回相对今天的日期串，避免测试跨天运行时误判。
func budgetDay(offset int) string {
	return time.Now().AddDate(0, 0, offset).Format("20060102")
}
