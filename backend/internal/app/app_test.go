package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/infra/background"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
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

// TestNewRegistersBilibiliWithoutSessdata 未配置 SESSDATA 时 app.New 仍正常注册 B 站适配器，
// 并通过 GET /api/settings 下发其能力与未配置凭据状态。
func TestNewRegistersBilibiliWithoutSessdata(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name     string
		sessdata string
		wantAuth string
	}{
		{
			name:     "未配置 SESSDATA",
			sessdata: "",
			wantAuth: `{"configured":false,"detail":"以未登录的身份拉取，弹幕可能不全"}`,
		},
		{
			name:     "已配置 SESSDATA",
			sessdata: "1a2b3c4d",
			wantAuth: `{"configured":true}`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.Defaults()
			cfg.Sources.Bilibili.Sessdata = tt.sessdata
			a := New(&cfg, slog.New(slog.DiscardHandler), nil)
			h, ok := a.server.(http.Handler)
			if !ok {
				t.Fatalf("a.server (%T) does not implement http.Handler", a.server)
			}

			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/settings", nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("GET /api/settings status = %d, body = %s", rec.Code, rec.Body)
			}
			want := `{
				"code": 0,
				"message": "ok",
				"data": {
					"dandanplayToken": null,
					"catalogSource": null,
					"syncInterval": 0,
					"sources": [{
						"id": "bilibili",
						"name": "B 站",
						"capabilities": {"link": true, "collectionLink": true},
						"auth": ` + tt.wantAuth + `
					}, {
						"id": "bahamut",
						"name": "动画疯",
						"capabilities": {"link": true, "collectionLink": true},
						"auth": null
					}],
					"danmakuFile": {"extensions": [".xml"]},
					"follow": {"scanInterval": 60, "checkInterval": 43200},
					"scheduledFetch": {"interval": 43200, "window": 1209600}
				}
			}`
			testutil.AssertJSON(t, rec.Body.Bytes(), want)
		})
	}
}
