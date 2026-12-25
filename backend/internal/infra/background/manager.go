// Package background 中心化管理进程内后台任务的生命周期，不负责持久化、重试或业务互斥。
// Manager 用互斥锁保护任务注册表，按 ID 添加、删除独立生命周期的子任务；
// 定时任务只需写作内部自带循环的普通后台任务（见 Periodic）。
package background

import (
	"context"
	"errors"
	"sync"
	"time"
)

var (
	// ErrStopped 管理器已关闭，不再接收新操作；给用户的错误（例如 503）由调用方的 service 转换。
	ErrStopped = errors.New("background manager stopped")
	// ErrTaskExists 相同 ID 的任务仍在运行。
	ErrTaskExists = errors.New("background task already exists")
	// ErrTaskNotFound 指定 ID 的任务不在运行。
	ErrTaskNotFound = errors.New("background task not found")
)

// Task 后台执行的工作，使用该子任务独立的 ctx；任务被删除或管理器关闭时应响应取消并收尾。
type Task func(context.Context)

// Periodic 将单轮工作包装成内部自带循环的普通后台任务：首轮等待 initial（<= 0 时立即执行），
// 之后每轮结束再等待 interval；ctx 取消后停止调度并等待当前轮次收尾。
func Periodic(initial, interval time.Duration, fn Task) Task {
	if interval <= 0 {
		panic("background: non-positive periodic interval")
	}
	if fn == nil {
		panic("background: nil periodic task")
	}
	return func(ctx context.Context) {
		timer := time.NewTimer(initial)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			if ctx.Err() != nil {
				return
			}
			fn(ctx)
			if ctx.Err() != nil {
				return
			}
			timer.Reset(interval)
		}
	}
}

// Manager 进程内后台任务的中心管理器：管理所有子任务的注册、独立取消与停机收尾。
// 零值不可用，由 NewManager 构造，关闭时调用 Shutdown。
type Manager struct {
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	tasks   map[string]*taskEntry
	stopped bool
	wg      sync.WaitGroup
}

type taskEntry struct {
	cancel context.CancelFunc
	done   chan struct{} // 子任务退出并从注册表移除后关闭
}

// NewManager 创建一个可直接使用的后台任务管理器。
func NewManager() *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{
		ctx:    ctx,
		cancel: cancel,
		tasks:  make(map[string]*taskEntry),
	}
}

// Add 注册并启动由 id 标识的后台子任务，子任务拥有从管理器根 ctx 派生的独立生命周期。
// 相同 id 仍在运行时返回 ErrTaskExists；管理器已关闭时返回 ErrStopped。
func (m *Manager) Add(id string, task Task) error {
	if id == "" {
		panic("background: empty task id")
	}
	if task == nil {
		panic("background: nil task")
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return ErrStopped
	}
	if _, exists := m.tasks[id]; exists {
		return ErrTaskExists
	}

	taskCtx, cancel := context.WithCancel(m.ctx)
	entry := &taskEntry{cancel: cancel, done: make(chan struct{})}
	m.tasks[id] = entry
	// 在持锁且 !stopped 期间通过 wg.Go 同步递增计数，保证不与 Shutdown 里的 wg.Wait 竞态。
	m.wg.Go(func() {
		defer func() {
			cancel()
			// 先删除注册表项再 close(entry.done)，保证 Remove 返回后立即可复用同 ID。
			m.mu.Lock()
			delete(m.tasks, id)
			m.mu.Unlock()
			close(entry.done)
		}()
		task(taskCtx)
	})
	return nil
}

// Remove 取消由 id 标识的子任务，并等待它真正结束（完成收尾并从注册表移除）后返回。
// 任务不在运行时返回 ErrTaskNotFound；管理器已关闭时返回 ErrStopped；
// 等待期间 ctx 超时或取消时提前返回 ctx.Err()（取消信号已发出，子任务仍会继续收尾）。
func (m *Manager) Remove(ctx context.Context, id string) error {
	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		return ErrStopped
	}
	entry, exists := m.tasks[id]
	if !exists {
		m.mu.Unlock()
		return ErrTaskNotFound
	}
	m.mu.Unlock()
	entry.cancel()

	select {
	case <-entry.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Shutdown 停止接收新操作，取消全部在途子任务并等待它们彻底结束。可安全并发、重复调用。
func (m *Manager) Shutdown() {
	m.mu.Lock()
	first := !m.stopped
	m.stopped = true
	m.mu.Unlock()
	if first {
		m.cancel()
	}
	m.wg.Wait()
}
