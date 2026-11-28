package container

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	meetingrecordingsvc "github.com/Tencent/WeKnora/internal/application/service/meetingrecording"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// meetingAudioCleanupInterval / Delay / Timeout 与 workbench 的 CleanupRunner 保持同一
// 节奏（24h 一轮、启动后延迟 10m 再跑首轮、单轮 5m 上限）。
//
// 为什么节奏刻意照抄：两者都是「一天一次、扫一批到期行」的维护任务，节奏一致
// 运维只需要记一个数字；启动延迟也照抄，避免把首轮压到启动瞬间与其它初始化抢资源。
// 为什么仍是两个 runner 而不是合并成一个：合并意味着 workbench 服务 import
// meetingrecording（或反过来把会议仓储塞进 workbench.Service），两个本来无关的
// 模块会因为一条定时任务互相认识，代价远大于这里多写几十行。因此这里只抽出
// periodicRunner 这一层「loop 骨架」，业务动作仍各自注入。
const (
	meetingAudioCleanupInterval     = 24 * time.Hour
	meetingAudioCleanupStartupDelay = 10 * time.Minute
	meetingAudioCleanupStepTimeout  = 5 * time.Minute
	// meetingAudioCleanupBatch 是单批清理条数（与仓储默认批量一致）。
	meetingAudioCleanupBatch = 100
)

// periodicRunner 是「启动延迟 + 周期 Ticker + 可停」的循环骨架。
//
// 它与 workbench 的 CleanupRunner 形状一致（sync.Once 起一次 goroutine、
// stopOnce 关 stopCh、StopWithin 带超时等 doneCh），但这里只留一次实现，
// 会议侧的 runner 是它的一个实例。workbench 那份不在本包、也不在本任务范围，
// 因此不去改它；两边节奏靠上面的常量注释对齐。
type periodicRunner struct {
	// name 只用于日志前缀（这里是 "[meeting-audio-cleanup]"）。
	name string
	// interval 是两轮之间的间隔。
	interval time.Duration
	// startupDelay 是首轮延迟；测试里置 0 以便立刻跑。
	startupDelay time.Duration
	// timeout 是单轮的上限，避免一次卡住让后续轮次无限延后。<=0 表示不限。
	timeout time.Duration
	// run 是单轮业务动作。每轮用全新的 context：Start 的入参来自容器初始化，
	// 调用方返回后就被取消，不能复用到几分钟后的第一轮。
	run func(ctx context.Context)

	startOnce sync.Once
	stopOnce  sync.Once
	stopCh    chan struct{}
	doneCh    chan struct{}
	// started 用于区分「从未启动」与「已启动」，避免 Stop 在未启动时死等 doneCh。
	started atomic.Bool
}

// newPeriodicRunner 构造骨架；不启动任何后台协程。
func newPeriodicRunner(
	name string, interval, startupDelay, timeout time.Duration, run func(context.Context),
) *periodicRunner {
	return &periodicRunner{
		name:         name,
		interval:     interval,
		startupDelay: startupDelay,
		timeout:      timeout,
		run:          run,
		stopCh:       make(chan struct{}),
		doneCh:       make(chan struct{}),
	}
}

// Start 启动后台循环。重复调用幂等；run 为空时保持休眠。
func (r *periodicRunner) Start(ctx context.Context) {
	if r == nil || r.run == nil {
		return
	}
	r.startOnce.Do(func() {
		r.started.Store(true)
		logger.Infof(ctx, "[%s] starting: interval=%s startup_delay=%s",
			r.name, r.interval, r.startupDelay)
		go r.loop()
	})
}

// StopWithin 是带超时的 Stop：timeout<=0 表示一直等到循环返回。
func (r *periodicRunner) StopWithin(timeout time.Duration) {
	if r == nil || !r.started.Load() {
		return
	}
	r.stopOnce.Do(func() { close(r.stopCh) })
	if timeout <= 0 {
		<-r.doneCh
		return
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-r.doneCh:
	case <-timer.C:
		logger.Warnf(context.Background(),
			"[%s] still running after %s; continuing shutdown", r.name, timeout)
	}
}

// loop 是循环主体：先等启动延迟，再跑首轮，之后按 interval 周期执行。
func (r *periodicRunner) loop() {
	defer close(r.doneCh)

	if r.startupDelay > 0 {
		startup := time.NewTimer(r.startupDelay)
		defer startup.Stop()
		select {
		case <-startup.C:
		case <-r.stopCh:
			return
		}
	}

	r.runOnce()

	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			r.runOnce()
		case <-r.stopCh:
			return
		}
	}
}

// runOnce 给单轮一个上限（timeout），避免一次卡住拖垮后续轮次。
func (r *periodicRunner) runOnce() {
	ctx := context.Background()
	if r.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, r.timeout)
		defer cancel()
	}
	r.run(ctx)
}

// newMeetingAudioCleanupRunner 构造会议音频保留期清理器；不启动任何后台协程。
func newMeetingAudioCleanupRunner(svc *meetingrecordingsvc.Service) *periodicRunner {
	return newPeriodicRunner(
		"meeting-audio-cleanup",
		meetingAudioCleanupInterval,
		meetingAudioCleanupStartupDelay,
		meetingAudioCleanupStepTimeout,
		func(ctx context.Context) {
			// 必须用 UTC：audio_expires_at 写入时就是 UTC（service.go 的 expiresAt），
			// 传本地时间会让「刚好到期」的行在东八区永远差 8 小时，表现为清理晚一天。
			cleared, skipped, err := svc.CleanupExpiredAudio(ctx, time.Now().UTC(), meetingAudioCleanupBatch)
			if err != nil {
				logger.Warnf(ctx, "[meeting-audio-cleanup] sweep aborted: cleared=%d skipped=%d: %v",
					cleared, skipped, err)
				return
			}
			// skipped 是「文件删不掉、留到下一轮」与「行在扫描后被刷新」的合计；
			// 两种都正常，但持续偏高说明存储侧有问题，所以单列一个指标。
			logger.Infof(ctx, "[meeting-audio-cleanup] sweep complete: cleared=%d skipped=%d",
				cleared, skipped)
		},
	)
}

// startMeetingAudioCleanup 启动会议音频保留期清理并注册停机清理。
//
// RetentionDays <= 0（永久保留）时整条链路不启动：Service 里还有同样的守卫，
// 但在这里就不起协程、不注册关机钩子，运维改配置后重启即彻底静默。
func startMeetingAudioCleanup(
	svc *meetingrecordingsvc.Service,
	cfgp *config.Config,
	cleaner interfaces.ResourceCleaner,
) {
	if svc == nil || cleaner == nil {
		return
	}
	if cfgp == nil || cfgp.MeetingRecording().RetentionDays <= 0 {
		logger.Infof(context.Background(),
			"[meeting-audio-cleanup] retention disabled (retention_days<=0); sweep never starts")
		return
	}
	runner := newMeetingAudioCleanupRunner(svc)
	runner.Start(context.Background())
	cleaner.RegisterWithName("MeetingAudioCleanupRunner", func() error {
		runner.StopWithin(cleanupStepTimeout)
		return nil
	})
}
