package scheduler

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRunnerRunsJobOnInterval(t *testing.T) {
	var runs int32
	job := NewJob("tick", 10*time.Millisecond, func(context.Context, time.Time) error {
		atomic.AddInt32(&runs, 1)
		return nil
	})
	runner := NewRunner(job)
	runner.Start(context.Background())
	defer runner.Stop()

	require.Eventually(t, func() bool { return atomic.LoadInt32(&runs) >= 2 }, time.Second, 5*time.Millisecond)
}

// TestRunnerRecoversPanicAndKeepsRunning 保证单轮 panic 不会杀掉调度循环。
func TestRunnerRecoversPanicAndKeepsRunning(t *testing.T) {
	var runs int32
	job := NewJob("boom", 10*time.Millisecond, func(context.Context, time.Time) error {
		if atomic.AddInt32(&runs, 1) == 1 {
			panic("boom")
		}
		// 业务错误同样只记日志，不中断调度。
		return errors.New("second round error")
	})
	runner := NewRunner(job)
	runner.Start(context.Background())
	defer runner.Stop()

	require.Eventually(t, func() bool { return atomic.LoadInt32(&runs) >= 3 }, time.Second, 5*time.Millisecond)
}

// TestRunnerStopCancelsInFlightJob 保证 Stop 会取消在途任务并等它退出。
func TestRunnerStopCancelsInFlightJob(t *testing.T) {
	started := make(chan struct{}, 1)
	finished := make(chan struct{})
	job := NewJob("slow", 10*time.Millisecond, func(ctx context.Context, _ time.Time) error {
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		close(finished)
		return ctx.Err()
	})
	runner := NewRunner(job)
	runner.Start(context.Background())
	<-started
	runner.Stop()
	<-finished
}

// TestRunnerSkipsInvalidInterval 覆盖周期非法时的兜底：不启动、不 panic。
func TestRunnerSkipsInvalidInterval(t *testing.T) {
	var runs int32
	job := NewJob("bad", 0, func(context.Context, time.Time) error {
		atomic.AddInt32(&runs, 1)
		return nil
	})
	runner := NewRunner(job)
	runner.Start(context.Background())
	time.Sleep(30 * time.Millisecond)
	runner.Stop()

	require.Zero(t, atomic.LoadInt32(&runs))
}
