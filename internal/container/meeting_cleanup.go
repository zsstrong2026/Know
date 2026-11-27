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

// meetingAudioCleanupInterval / Delay 与 workbench CleanupRunner 保持同一节奏
// （24h 一轮、启动后延迟 10m 再跑首轮）。两者都是「一天一次、扫一批到期行」的
// 维护任务，节奏一致运维只需记一个数字；启动延迟也照抄，避免把首轮压到启动瞬间。
const (
	meetingAudioCleanupInterval     = 24 * time.Hour
	meetingAudioCleanupStartupDelay = 10 * time.Minute
	// meetingAudioCleanupBatch 是单批清理条数（与仓储默认批量一致）。
	meetingAudioCleanupBatch = 100
)

// meetingAudioCleanupRunner 是会议音频保留期的进程内定时清理器。
//
// 为什么不挂进 workbench 的 CleanupRunner：那会让 workbench 服务 import
// meetingrecording（或反过来把会议仓储塞进 workbench.Service），两个本来
// 无关的模块因为一条定时任务互相认识，代价远大于这里多写 40 行。
// 为什么不做成第二个 asynq 周期任务：Lite 部署没有 Redis，而保留期清理
// 在两种部署下都必须在进程内跑。因此这里复用同样的「goroutine + Ticker +
// ResourceCleaner 停机」形状，也复用 cleanupStepTimeout 的关机等待。
type meetingAudioCleanupRunner struct {
	svc      *meetingrecordingsvc.Service
	interval time.Duration
	// startupDelay 首轮延迟；测试里置 0 以便立刻跑。
	startupDelay time.Duration

	startOnce sync.Once
	stopOnce  sync.Once
	stopCh    chan struct{}
	doneCh    chan struct{}
	started   atomic.Bool
}

// newMeetingAudioCleanupRunner 构造清理器；不启动任何后台协程。
func newMeetingAudioCleanupRunner(svc *meetingrecordingsvc.Service) *meetingAudioCleanupRunner {
	return &meetingAudioCleanupRunner{
		svc:          svc,
		interval:     meetingAudioCleanupInterval,
		startupDelay: meetingAudioCleanupStartupDelay,
		stopCh:       make(chan struct{}),
		doneCh:       make(chan struct{}),
	}
}

// Start 启动后台清理循环。重复调用幂等；svc 为空时保持休眠。
func (r *meetingAudioCleanupRunner) Start(ctx context.Context) {
	if r == nil || r.svc == nil {
		return
	}
	r.startOnce.Do(func() {
		r.started.Store(true)
		logger.Infof(ctx, "[meeting-audio-cleanup] starting: interval=%s startup_delay=%s",
			r.interval, r.startupDelay)
		go r.loop()
	})
}

// StopWithin 是带超时的 Stop：timeout<=0 表示一直等到循环返回。
func (r *meetingAudioCleanupRunner) StopWithin(timeout time.Duration) {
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
			"[meeting-audio-cleanup] still running after %s; continuing shutdown", timeout)
	}
}

// loop 是循环主体。每轮用全新的 context：Start 的入参来自容器初始化，
// 调用方返回后就被取消，不能复用到几分钟后的第一次清理。
func (r *meetingAudioCleanupRunner) loop() {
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

// runOnce 给单轮清理一个上限（与 workbench 的 5 分钟一致），避免卡住循环。
func (r *meetingAudioCleanupRunner) runOnce() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	n, err := r.svc.CleanupExpiredAudio(ctx, time.Now(), meetingAudioCleanupBatch)
	if err != nil {
		logger.Warnf(ctx, "[meeting-audio-cleanup] sweep aborted after %d cleared: %v", n, err)
		return
	}
	logger.Infof(ctx, "[meeting-audio-cleanup] sweep complete: cleared=%d", n)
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
