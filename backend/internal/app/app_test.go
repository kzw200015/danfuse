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
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
)

func TestMain(m *testing.M) {
	dbtest.Main(m)
}

type fakeServer struct {
	start func(ctx context.Context) error
}

func (s fakeServer) Start(ctx context.Context) error { return s.start(ctx) }

// TestRunDrainsHTTPBeforeStoppingBackground 收到停止信号后，先等 HTTP 服务排空在途请求（期间后台管理器仍可受理 Add），
// HTTP 服务返回后才停止后台管理器并等待所有子任务收尾。
func TestRunDrainsHTTPBeforeStoppingBackground(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bg := background.NewManager()
		var order []string
		started := make(chan struct{})

		a := &App{
			server: fakeServer{start: func(ctx context.Context) error {
				<-ctx.Done()
				// 模拟优雅关闭期间仍在处理的 HTTP 请求向后台管理器提交子任务
				if err := bg.Add("inflight", func(taskCtx context.Context) {
					order = append(order, "inflight-start")
					close(started)
					<-taskCtx.Done()
					order = append(order, "bg-stopped")
				}); err != nil {
					return err
				}
				<-started
				order = append(order, "http-stopped")
				return nil
			}},
			bg: bg,
		}

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- a.Run(ctx) }()

		synctest.Wait()
		cancel()
		if err := <-done; err != nil {
			t.Fatalf("Run = %v, want nil", err)
		}

		want := []string{"inflight-start", "http-stopped", "bg-stopped"}
		if diff := cmp.Diff(want, order); diff != "" {
			t.Errorf("lifecycle order (-want +got):\n%s", diff)
		}
	})
}

// TestRunStopsBackgroundWhenServerFails HTTP 服务启动失败时，后台任务也随之退出并把原错误返回。
func TestRunStopsBackgroundWhenServerFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		wantErr := errors.New("address already in use")
		bg := background.NewManager()
		bgStopped := false

		a := &App{
			server: fakeServer{start: func(context.Context) error { return wantErr }},
			bg:     bg,
			startTasks: []func() error{
				func() error {
					return bg.Add("permanent", func(taskCtx context.Context) {
						<-taskCtx.Done()
						bgStopped = true
					})
				},
			},
		}

		if err := a.Run(t.Context()); !errors.Is(err, wantErr) {
			t.Fatalf("Run = %v, want %v", err, wantErr)
		}
		if !bgStopped {
			t.Error("HTTP 服务失败后后台任务未退出")
		}
	})
}

// TestNewRegistersBilibiliWithoutSessdata 未配置凭据时 app.New 仍正常注册全部远端源适配器（含 B 站与弹弹play），
// 并通过 GET /api/settings 下发其能力（含 search）与凭据状态，绝不泄露凭据原值。
func TestNewRegistersBilibiliWithoutSessdata(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name           string
		sessdata       string
		dandanAppID    string
		dandanSecret   string
		wantBiliAuth   string
		wantDandanAuth string
	}{
		{
			name:           "未配置凭据",
			sessdata:       "",
			dandanAppID:    "",
			dandanSecret:   "",
			wantBiliAuth:   `{"configured":false,"detail":"以未登录的身份拉取，弹幕可能不全","checkable":true}`,
			wantDandanAuth: `{"configured":false,"detail":"需要配置 AppId 和 AppSecret","checkable":true}`,
		},
		{
			name:           "已配置凭据",
			sessdata:       "1a2b3c4d",
			dandanAppID:    "demo_app_id",
			dandanSecret:   "demo_app_secret",
			wantBiliAuth:   `{"configured":true,"checkable":true}`,
			wantDandanAuth: `{"configured":true,"checkable":true}`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			pool := dbtest.Pool(t)
			discard := slog.New(slog.DiscardHandler)
			cfg := config.Defaults()
			cfg.Sources.Bilibili.Sessdata = tt.sessdata
			cfg.Sources.Dandanplay.AppID = tt.dandanAppID
			cfg.Sources.Dandanplay.AppSecret = tt.dandanSecret
			initial, err := settingssvc.Bootstrap(t.Context(), pool, &cfg, discard)
			if err != nil {
				t.Fatalf("Bootstrap: %v", err)
			}
			a := New(&cfg, discard, nil, pool, initial)
			h, ok := a.server.(http.Handler)
			if !ok {
				t.Fatalf("a.server (%T) does not implement http.Handler", a.server)
			}

			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/settings", nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("GET /api/settings status = %d, body = %s", rec.Code, rec.Body)
			}
			wantBiliConfigured := tt.sessdata != ""
			wantDandanConfigured := tt.dandanAppID != ""
			wantBiliCfg := `{"sessdataConfigured":false,"requestsPerSecond":3,"burst":10,"fetchConcurrency":10,"requestTimeoutMs":10000}`
			if wantBiliConfigured {
				wantBiliCfg = `{"sessdataConfigured":true,"requestsPerSecond":3,"burst":10,"fetchConcurrency":10,"requestTimeoutMs":10000}`
			}
			wantDandanCfg := `{"appIdConfigured":false,"appSecretConfigured":false,"withRelated":true,"baseUrl":"https://api.dandanplay.net","rateLimitMs":200,"proxy":"","proxyHasCredentials":false}`
			if wantDandanConfigured {
				wantDandanCfg = `{"appIdConfigured":true,"appSecretConfigured":true,"withRelated":true,"baseUrl":"https://api.dandanplay.net","rateLimitMs":200,"proxy":"","proxyHasCredentials":false}`
			}
			want := `{
				"code": 0,
				"message": "ok",
				"data": {
					"dandanplayToken": null,
					"chConvert": "follow",
					"catalogSource": null,
					"sync": {"intervalMs": 0, "keepRuns": 20},
					"sources": [{
						"id": "bilibili",
						"name": "B 站",
						"capabilities": {"link": true, "collectionLink": true, "search": false},
						"auth": ` + tt.wantBiliAuth + `,
						"bilibili": ` + wantBiliCfg + `
					}, {
						"id": "bahamut",
						"name": "动画疯",
						"capabilities": {"link": true, "collectionLink": true, "search": true},
						"auth": null,
						"bahamut": {"requestsPerSecond": 2, "burst": 5, "requestTimeoutMs": 10000, "proxy": "", "proxyHasCredentials": false}
					}, {
						"id": "animeko",
						"name": "Animeko",
						"capabilities": {"link": true, "collectionLink": true, "search": false},
						"auth": null,
						"animeko": {"baseUrl": "https://api.animeko.org", "rateLimitMs": 200, "proxy": "", "proxyHasCredentials": false}
					}, {
						"id": "dandanplay",
						"name": "弹弹play",
						"capabilities": {"link": false, "collectionLink": true, "search": true},
						"auth": ` + tt.wantDandanAuth + `,
						"dandanplay": ` + wantDandanCfg + `
					}],
					"danmakuFile": {
						"extensions": [".xml", ".json"],
						"maxFiles": 50,
						"maxFileMb": 10,
						"maxUploadMb": 50,
						"seasonMaxFiles": 500,
						"seasonMaxUploadMb": 200
					},
					"follow": {"scanIntervalMs": 60000, "checkIntervalMs": 43200000},
					"scheduledFetch": {"intervalMs": 43200000, "windowMs": 5184000000}
				}
			}`
			testutil.AssertJSON(t, rec.Body.Bytes(), want)

			authRec := httptest.NewRecorder()
			h.ServeHTTP(authRec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/sources/animeko/auth-check", nil))
			if authRec.Code != http.StatusBadRequest {
				t.Errorf("POST /api/sources/animeko/auth-check status = %d, want 400, body = %s", authRec.Code, authRec.Body)
			}

			if tt.dandanAppID == "" {
				dandanCheckRec := httptest.NewRecorder()
				h.ServeHTTP(dandanCheckRec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/sources/dandanplay/auth-check", nil))
				if dandanCheckRec.Code != http.StatusOK {
					t.Errorf("POST /api/sources/dandanplay/auth-check status = %d, want 200, body = %s", dandanCheckRec.Code, dandanCheckRec.Body)
				}
				testutil.AssertJSON(t, dandanCheckRec.Body.Bytes(), `{"code":0,"message":"ok","data":`+tt.wantDandanAuth+`}`)
			}
		})
	}
}
