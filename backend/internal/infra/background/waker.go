package background

import (
	"context"
	"time"
)

// Waker 可唤醒的后台调度等待原语：支持外部并发非阻塞 Wake() 与单调度循环内的 Wait(ctx, d)。
// 零值不可用，须经 NewWaker 构造；Wait 每次返回前均停止内部定时器，调用方无需额外 Stop。
type Waker struct {
	ch    chan struct{}
	timer *time.Timer
}

// NewWaker 构造可唤醒的等待器。
func NewWaker() *Waker {
	return &Waker{ch: make(chan struct{}, 1)}
}

// Wake 非阻塞唤醒等待中的调度循环；连续多次调用合并为一次信号。
func (w *Waker) Wake() {
	select {
	case w.ch <- struct{}{}:
	default:
	}
}

// Wait 等待时长 d 或被 Wake 唤醒，返回 false 表示 ctx 已取消。
// d <= 0 时不启动定时器，无限休眠直到 Wake 或 ctx 取消。
// 仅允许在单个调度循环 goroutine 内串行调用（Wake 可并发调用）。
func (w *Waker) Wait(ctx context.Context, d time.Duration) bool {
	if ctx.Err() != nil {
		return false
	}
	if d <= 0 {
		select {
		case <-ctx.Done():
			return false
		case <-w.ch:
			return ctx.Err() == nil
		}
	}
	if w.timer == nil {
		w.timer = time.NewTimer(d)
	} else {
		w.timer.Reset(d)
	}
	select {
	case <-ctx.Done():
		w.timer.Stop()
		return false
	case <-w.ch:
		w.timer.Stop()
		return ctx.Err() == nil
	case <-w.timer.C:
		return ctx.Err() == nil
	}
}
