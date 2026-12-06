// Package background 管理进程内后台任务的启动与退出，不负责持久化、重试或业务互斥。
// 定时任务和手动准备出的任务都由 Loop 启动，使用应用级 ctx；循环停止接收后，等任务收尾才返回。
package background

import (
	"context"
	"errors"
	"sync"
	"time"
)

// ErrStopped 循环停止接收新任务时，Start 返回它；给用户看的错误（例如 503）由调用方的 service 转换。
var ErrStopped = errors.New("background loop stopped")

// Task 后台执行的工作，使用 Run 的 ctx；应用关闭时应响应取消并收尾。
type Task func(context.Context)

// Prepare 在循环中串行执行的短准备工作，使用 Run 的 ctx。
// 返回 nil Task 表示不启动任务；返回错误时也不启动。耗时工作放在返回的 Task 中。
type Prepare func(context.Context) (Task, error)

// Loop 后台任务的交接点：Run 在应用 ctx 下串行接收定时触发与 Start 交来的准备函数，
// 任务本身并发执行。零值不可用，由 NewLoop 构造。
type Loop struct {
	starts  chan startRequest
	stopped chan struct{}  // 停止接收时关闭，不等后台任务收尾
	wg      sync.WaitGroup // 进行中的后台任务
}

type startRequest struct {
	prepare Prepare
	reply   chan error
}

// NewLoop 创建一个还没运行的循环，需要调用 Run 才会接收任务。
func NewLoop() *Loop {
	return &Loop{starts: make(chan startRequest), stopped: make(chan struct{})}
}

// RunPeriodic 首轮等待 initial，之后每轮任务结束再等待 interval；取消后等当前任务收尾。
func RunPeriodic(ctx context.Context, initial, interval time.Duration, task Task) {
	timer := time.NewTimer(initial)
	defer timer.Stop()
	NewLoop().Run(ctx, timer.C, func(ctx context.Context) {
		task(ctx)
		timer.Reset(interval)
	})
}

// Run 阻塞到 ctx 取消，停止接收后等所有任务收尾。只能调用一次。
// tick 每来一次启动一个 periodicTask，tick 为 nil 时没有定时触发。定时任务可以重叠：需要串行执行时，
// 调用方用单次定时器在任务结束后安排下一轮；跨实例的互斥由业务负责。
func (l *Loop) Run(ctx context.Context, tick <-chan time.Time, periodicTask Task) {
	defer l.wg.Wait()
	defer close(l.stopped)
	for {
		if ctx.Err() != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-tick:
			if ctx.Err() != nil {
				return
			}
			l.wg.Go(func() { periodicTask(ctx) })
		case s := <-l.starts:
			if ctx.Err() != nil {
				s.reply <- ErrStopped
				return
			}
			preparedTask, err := s.prepare(ctx)
			if err == nil && preparedTask != nil {
				l.wg.Go(func() { preparedTask(ctx) })
			}
			s.reply <- err
		}
	}
}

// Start 把准备工作交给循环，等准备完成和任务启动登记后返回，不等 Task 完成。
// ctx（请求的）只控制交接前的等待；已接收后总是等待准备结果，取消请求不会取消准备或任务。
// 循环停止接收时返回 ErrStopped，不等待进行中的任务收尾。
func (l *Loop) Start(ctx context.Context, prepare Prepare) error {
	s := startRequest{prepare: prepare, reply: make(chan error, 1)}
	select {
	case l.starts <- s:
	case <-l.stopped:
		return ErrStopped
	case <-ctx.Done():
		return ctx.Err()
	}
	return <-s.reply
}
