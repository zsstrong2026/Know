// Package scheduler 提供进程内的周期性任务调度：注册一组 Job，各自按自己的
// 周期重复执行，停机时统一取消并等待退出。
//
// 设计口径与项目里既有的各类 ticker 循环保持一致：
//   - 首轮延迟一个周期，避免启动阶段依赖（IM 通道、数据库）尚未就绪时白跑；
//   - 单轮 panic 只记录不扩散，循环继续等下一个周期；
//   - Run 的 ctx 在 Stop 时取消，长任务有机会自行收尾。
package scheduler

import (
	"context"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
)

// Job 是一个可在进程内按固定周期重复执行的任务。
// Run 返回的错误只用于记录日志，不改变后续调度。
type Job interface {
	Name() string
	Interval() time.Duration
	Run(ctx context.Context, now time.Time) error
}

// jobFunc 用「名称 + 周期 + 执行函数」适配 Job，避免为每个任务单独定义类型。
type jobFunc struct {
	name     string
	interval time.Duration
	run      func(ctx context.Context, now time.Time) error
}

// NewJob 用函数组装一个 Job。
func NewJob(name string, interval time.Duration, run func(ctx context.Context, now time.Time) error) Job {
	return &jobFunc{name: name, interval: interval, run: run}
}

func (j *jobFunc) Name() string            { return j.name }
func (j *jobFunc) Interval() time.Duration { return j.interval }
func (j *jobFunc) Run(ctx context.Context, now time.Time) error {
	return j.run(ctx, now)
}

// stopTimeout 是 Stop 等待在途任务收尾的上限，超时后交给进程结束。
const stopTimeout = 30 * time.Second

// Runner 串起一组 Job：每个 Job 一条调度协程，互不阻塞。
type Runner struct {
	jobs   []Job
	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

// NewRunner 构造调度器；nil 的 Job 会被丢弃。
func NewRunner(jobs ...Job) *Runner {
	valid := make([]Job, 0, len(jobs))
	for _, job := range jobs {
		if job != nil {
			valid = append(valid, job)
		}
	}
	return &Runner{jobs: valid}
}

// Start 启动所有 Job 的调度循环（幂等）。
func (r *Runner) Start(ctx context.Context) {
	if r == nil || len(r.jobs) == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel != nil {
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	r.cancel = cancel
	done := make(chan struct{})
	r.done = done

	jobs := r.jobs
	go func() {
		defer close(done)
		var wg sync.WaitGroup
		wg.Add(len(jobs))
		for _, job := range jobs {
			go func(job Job) {
				defer wg.Done()
				r.loop(runCtx, job)
			}(job)
		}
		wg.Wait()
	}()
}

// Stop 取消所有调度并等待在途任务收尾（最多 stopTimeout）。
func (r *Runner) Stop() {
	if r == nil {
		return
	}
	r.mu.Lock()
	cancel, done := r.cancel, r.done
	r.cancel, r.done = nil, nil
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(stopTimeout):
			logger.Warnf(context.Background(), "[scheduler] 任务在 %s 内未退出，交由进程结束", stopTimeout)
		}
	}
}

// loop 是单个 Job 的调度循环：首轮延迟一个周期，之后按周期执行。
func (r *Runner) loop(ctx context.Context, job Job) {
	interval := job.Interval()
	if interval <= 0 {
		logger.Warnf(ctx, "[scheduler] 任务 %s 周期非法(%s)，已跳过", job.Name(), interval)
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runOnce(ctx, job)
		}
	}
}

// runOnce 跑一轮任务：panic 与业务错误都只记录，不杀调度循环。
func runOnce(ctx context.Context, job Job) {
	defer func() {
		if rec := recover(); rec != nil {
			logger.Warnf(ctx, "[scheduler] 任务 %s 执行 panic: %v", job.Name(), rec)
		}
	}()
	if err := job.Run(ctx, time.Now()); err != nil {
		logger.Warnf(ctx, "[scheduler] 任务 %s 执行失败: %v", job.Name(), err)
	}
}
