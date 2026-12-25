package background_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/background"
)

func newManager(t *testing.T) *background.Manager {
	t.Helper()
	m := background.NewManager()
	t.Cleanup(m.Shutdown)
	return m
}

func TestManagerAddDuplicateAndReuseAfterExit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := newManager(t)

		release := make(chan struct{})
		if err := m.Add("job", func(context.Context) {
			<-release
		}); err != nil {
			t.Fatalf("first Add: %v", err)
		}

		if err := m.Add("job", func(context.Context) {}); !errors.Is(err, background.ErrTaskExists) {
			t.Fatalf("duplicate Add = %v, want ErrTaskExists", err)
		}

		// 任务自然结束后自动从注册表清理，同 ID 可再次添加
		close(release)
		synctest.Wait()

		ran := false
		if err := m.Add("job", func(context.Context) {
			ran = true
		}); err != nil {
			t.Fatalf("reuse Add after natural exit: %v", err)
		}
		synctest.Wait()
		if !ran {
			t.Fatal("reused task did not run")
		}
	})
}

func TestManagerRemoveWaitsForExitAndAllowsImmediateReuse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := newManager(t)

		cleanupGate := make(chan struct{})
		var cleaned atomic.Bool
		if err := m.Add("worker", func(ctx context.Context) {
			<-ctx.Done()
			<-cleanupGate
			cleaned.Store(true)
		}); err != nil {
			t.Fatalf("Add worker: %v", err)
		}

		// 另一个子任务不应受删除 worker 影响
		var otherCanceled atomic.Bool
		if err := m.Add("other", func(ctx context.Context) {
			<-ctx.Done()
			otherCanceled.Store(true)
		}); err != nil {
			t.Fatalf("Add other: %v", err)
		}

		removeDone := make(chan error, 1)
		go func() {
			removeDone <- m.Remove(t.Context(), "worker")
		}()
		synctest.Wait()

		// worker 尚未真正结束，Remove 必须继续等待，且期间同名 Add 仍报 ErrTaskExists
		select {
		case err := <-removeDone:
			t.Fatalf("Remove returned before task exited: %v", err)
		default:
		}
		if err := m.Add("worker", func(context.Context) {}); !errors.Is(err, background.ErrTaskExists) {
			t.Fatalf("Add while removing = %v, want ErrTaskExists", err)
		}

		// 删除等待期间不阻塞其他任务操作
		if err := m.Add("ping", func(context.Context) {}); err != nil {
			t.Fatalf("Add other task while Remove waiting: %v", err)
		}

		// 放行收尾，Remove 返回时任务已彻底结束且可立即复用同 ID
		close(cleanupGate)
		if err := <-removeDone; err != nil {
			t.Fatalf("Remove: %v", err)
		}
		if !cleaned.Load() {
			t.Fatal("Remove returned before cleanup completed")
		}
		if otherCanceled.Load() {
			t.Fatal("unrelated task was canceled")
		}

		restarted := make(chan struct{})
		if err := m.Add("worker", func(context.Context) {
			close(restarted)
		}); err != nil {
			t.Fatalf("immediate Add after Remove: %v", err)
		}
		<-restarted
	})
}

func TestManagerRemoveTimeoutAndNotFound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := newManager(t)

		if err := m.Remove(t.Context(), "missing"); !errors.Is(err, background.ErrTaskNotFound) {
			t.Fatalf("Remove missing = %v, want ErrTaskNotFound", err)
		}

		release := make(chan struct{})
		canceled := make(chan struct{})
		if err := m.Add("slow", func(ctx context.Context) {
			<-ctx.Done()
			close(canceled)
			<-release
		}); err != nil {
			t.Fatalf("Add slow: %v", err)
		}

		timeoutCtx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		err := m.Remove(timeoutCtx, "slow")
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Remove timeout = %v, want DeadlineExceeded", err)
		}
		// 取消信号已经送达
		<-canceled

		// 并发再次 Remove 等待同一收尾中的任务，放行后正常返回 nil
		removeDone := make(chan error, 1)
		go func() {
			removeDone <- m.Remove(t.Context(), "slow")
		}()
		synctest.Wait()
		close(release)
		if err := <-removeDone; err != nil {
			t.Fatalf("second Remove = %v, want nil", err)
		}
	})
}

func TestManagerTaskCanManageOtherTasksWithoutDeadlock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := newManager(t)

		childDone := make(chan struct{})
		parentDone := make(chan error, 1)
		if err := m.Add("parent", func(ctx context.Context) {
			if err := m.Add("child", func(childCtx context.Context) {
				defer close(childDone)
				<-childCtx.Done()
			}); err != nil {
				parentDone <- err
				return
			}
			parentDone <- m.Remove(ctx, "child")
		}); err != nil {
			t.Fatalf("Add parent: %v", err)
		}

		if err := <-parentDone; err != nil {
			t.Fatalf("parent Remove child: %v", err)
		}
		<-childDone
	})
}

func TestManagerShutdownCancelsAndWaitsAllTasks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := background.NewManager()

		release := make(chan struct{})
		canceled := make(chan struct{})
		if err := m.Add("long", func(ctx context.Context) {
			<-ctx.Done()
			close(canceled)
			<-release
		}); err != nil {
			t.Fatalf("Add: %v", err)
		}

		shutdownDone := make(chan struct{})
		go func() {
			defer close(shutdownDone)
			m.Shutdown()
		}()
		<-canceled

		// 并发重入 Shutdown 也必须等待在途任务彻底结束，不能提前返回
		concurrentDone := make(chan struct{})
		go func() {
			defer close(concurrentDone)
			m.Shutdown()
		}()
		synctest.Wait()

		// 管理器已停止接收新请求，但不必等在途任务结束就拒绝新操作
		if err := m.Add("after", func(context.Context) {}); !errors.Is(err, background.ErrStopped) {
			t.Errorf("Add after shutdown = %v, want ErrStopped", err)
		}
		if err := m.Remove(t.Context(), "long"); !errors.Is(err, background.ErrStopped) {
			t.Errorf("Remove after shutdown = %v, want ErrStopped", err)
		}

		// 在途任务尚未结束，两次 Shutdown 都不能返回
		select {
		case <-shutdownDone:
			t.Fatal("Shutdown returned before inflight task exited")
		case <-concurrentDone:
			t.Fatal("concurrent Shutdown returned before inflight task exited")
		default:
		}

		close(release)
		<-shutdownDone
		<-concurrentDone

		// 重复调用 Shutdown 安全且不阻塞
		m.Shutdown()
	})
}

func TestPeriodicRunsAndStopsCleanly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := newManager(t)

		var ticks atomic.Int32
		task := background.Periodic(10*time.Second, 30*time.Second, func(context.Context) {
			ticks.Add(1)
			// 模拟每轮耗时 5 秒：下一轮应在此之后再等 30 秒
			time.Sleep(5 * time.Second)
		})
		if err := m.Add("ticker", task); err != nil {
			t.Fatalf("Add periodic: %v", err)
		}

		time.Sleep(9 * time.Second)
		synctest.Wait()
		if got := ticks.Load(); got != 0 {
			t.Fatalf("before initial: ticks = %d, want 0", got)
		}

		time.Sleep(1 * time.Second) // t=10s：第 1 轮开始（持续到 t=15s）
		synctest.Wait()
		if got := ticks.Load(); got != 1 {
			t.Fatalf("at initial: ticks = %d, want 1", got)
		}

		time.Sleep(34 * time.Second) // t=44s：距第 1 轮结束 29s，不应开始第 2 轮
		synctest.Wait()
		if got := ticks.Load(); got != 1 {
			t.Fatalf("before interval after first run: ticks = %d, want 1", got)
		}

		time.Sleep(1 * time.Second) // t=45s：第 2 轮开始
		synctest.Wait()
		if got := ticks.Load(); got != 2 {
			t.Fatalf("at second run: ticks = %d, want 2", got)
		}

		if err := m.Remove(t.Context(), "ticker"); err != nil {
			t.Fatalf("Remove periodic: %v", err)
		}
		time.Sleep(time.Hour)
		synctest.Wait()
		if got := ticks.Load(); got != 2 {
			t.Fatalf("after Remove: ticks = %d, want 2", got)
		}
	})
}

func TestPeriodicRunsImmediatelyWhenInitialZero(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := newManager(t)

		var ticks atomic.Int32
		if err := m.Add("immediate", background.Periodic(0, 30*time.Second, func(context.Context) {
			ticks.Add(1)
		})); err != nil {
			t.Fatalf("Add periodic: %v", err)
		}

		synctest.Wait()
		if got := ticks.Load(); got != 1 {
			t.Fatalf("at t=0: ticks = %d, want 1", got)
		}

		time.Sleep(30 * time.Second)
		synctest.Wait()
		if got := ticks.Load(); got != 2 {
			t.Fatalf("at t=30s: ticks = %d, want 2", got)
		}
	})
}
