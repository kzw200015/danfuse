package app

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/infra/background"
)

type fakeServer struct {
	start func(ctx context.Context) error
}

func (s fakeServer) Start(ctx context.Context) error { return s.start(ctx) }

// TestRunDrainsHTTPBeforeStoppingBackground 收到停止信号后，先等 HTTP 服务排空在途请求（期间后台循环仍可受理 Start），
// HTTP 服务返回后才停止后台循环。
func TestRunDrainsHTTPBeforeStoppingBackground(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		loop := background.NewLoop()
		var order []string

		a := &App{
			startup: []func(context.Context) error{func(context.Context) error {
				order = append(order, "startup")
				return nil
			}},
			server: fakeServer{start: func(ctx context.Context) error {
				<-ctx.Done()
				// 模拟优雅关闭期间仍在处理的 HTTP 请求调用后台循环
				if err := loop.Start(context.Background(), func(loopCtx context.Context) (background.Task, error) {
					if loopCtx.Err() != nil {
						return nil, errors.New("background loop already canceled")
					}
					order = append(order, "inflight-start")
					return nil, nil
				}); err != nil {
					return err
				}
				order = append(order, "http-stopped")
				return nil
			}},
			background: []func(context.Context){func(ctx context.Context) {
				loop.Run(ctx, nil, nil)
				order = append(order, "bg-stopped")
			}},
		}

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- a.Run(ctx) }()

		synctest.Wait()
		cancel()
		if err := <-done; err != nil {
			t.Fatalf("Run = %v, want nil", err)
		}

		want := []string{"startup", "inflight-start", "http-stopped", "bg-stopped"}
		if diff := cmp.Diff(want, order); diff != "" {
			t.Errorf("lifecycle order (-want +got):\n%s", diff)
		}
	})
}

// TestRunAbortsOnStartupError 准备工作失败时直接返回错误，不启动 HTTP 服务与后台循环。
func TestRunAbortsOnStartupError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		wantErr := errors.New("startup failed")
		serverStarted := false
		bgStarted := false

		a := &App{
			startup: []func(context.Context) error{func(context.Context) error { return wantErr }},
			server: fakeServer{start: func(context.Context) error {
				serverStarted = true
				return nil
			}},
			background: []func(context.Context){func(context.Context) {
				bgStarted = true
			}},
		}

		if err := a.Run(t.Context()); !errors.Is(err, wantErr) {
			t.Fatalf("Run = %v, want %v", err, wantErr)
		}
		if serverStarted || bgStarted {
			t.Errorf("serverStarted=%v bgStarted=%v, want both false", serverStarted, bgStarted)
		}
	})
}

// TestRunStopsBackgroundWhenServerFails HTTP 服务启动失败时，后台循环也随之退出并把原错误返回。
func TestRunStopsBackgroundWhenServerFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		wantErr := errors.New("address already in use")
		bgStopped := false

		a := &App{
			server: fakeServer{start: func(context.Context) error { return wantErr }},
			background: []func(context.Context){func(ctx context.Context) {
				<-ctx.Done()
				bgStopped = true
			}},
		}

		if err := a.Run(t.Context()); !errors.Is(err, wantErr) {
			t.Fatalf("Run = %v, want %v", err, wantErr)
		}
		if !bgStopped {
			t.Error("HTTP 服务失败后后台循环未退出")
		}
	})
}
