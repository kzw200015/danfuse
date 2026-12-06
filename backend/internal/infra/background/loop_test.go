package background_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/background"
)

// start 在后台运行循环；测试结束时先停循环，再等待任务收尾。
func start(t *testing.T, l *background.Loop, tick <-chan time.Time, task background.Task) (context.CancelFunc, <-chan struct{}) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		l.Run(ctx, tick, task)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return cancel, done
}

func TestStartUsesApplicationContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := background.NewLoop()
		stop, done := start(t, l, nil, nil)
		reqCtx, cancelReq := context.WithCancel(t.Context())
		defer cancelReq()
		finished := false
		err := l.Start(reqCtx, func(ctx context.Context) (background.Task, error) {
			cancelReq()
			if ctx.Err() != nil {
				t.Error("请求取消不应取消准备工作")
			}
			return func(taskCtx context.Context) {
				if taskCtx != ctx {
					t.Error("准备与任务应使用同一个应用 ctx")
				}
				<-taskCtx.Done()
				time.Sleep(time.Second) // 模拟取消后的收尾
				finished = true
			}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if finished {
			t.Error("请求取消不应结束后台任务")
		}
		stop()
		<-done
		if !finished {
			t.Error("Run 应等手动任务收尾才返回")
		}
	})
}

func TestRunWaitsForScheduledTask(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := background.NewLoop()
		timer := time.NewTimer(time.Minute)
		defer timer.Stop()
		finished := false
		stop, done := start(t, l, timer.C, func(ctx context.Context) {
			<-ctx.Done()
			time.Sleep(time.Second)
			finished = true
		})
		time.Sleep(time.Minute)
		synctest.Wait()
		// 定时任务尚未结束时，循环仍能受理手动请求。
		if err := l.Start(t.Context(), func(context.Context) (background.Task, error) {
			return nil, nil
		}); err != nil {
			t.Fatal(err)
		}
		stop()
		<-done
		if !finished {
			t.Error("Run 应等定时任务收尾才返回")
		}
	})
}

func TestStartBeforeRunAndAfterStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := background.NewLoop()
		prepare := func(context.Context) (background.Task, error) {
			t.Error("未运行或已停止时不应执行准备工作")
			return nil, nil
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := l.Start(ctx, prepare); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("循环未运行时 Start = %v, want DeadlineExceeded", err)
		}
		stop, done := start(t, l, nil, nil)
		stop()
		<-done
		if err := l.Start(t.Context(), prepare); !errors.Is(err, background.ErrStopped) {
			t.Errorf("循环停止后 Start = %v, want ErrStopped", err)
		}
	})
}
