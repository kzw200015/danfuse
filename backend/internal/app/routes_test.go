package app

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/go-chi/chi/v5"

	bindinghandler "github.com/kzw200015/danfuse/backend/internal/binding/handler"
	blockwordhandler "github.com/kzw200015/danfuse/backend/internal/blockword/handler"
	cataloghandler "github.com/kzw200015/danfuse/backend/internal/catalog/handler"
	dandanhandler "github.com/kzw200015/danfuse/backend/internal/dandan/handler"
	healthhandler "github.com/kzw200015/danfuse/backend/internal/health/handler"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/infra/logger"
	"github.com/kzw200015/danfuse/backend/internal/infra/server"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	seasonbindinghandler "github.com/kzw200015/danfuse/backend/internal/seasonbinding/handler"
	settingshandler "github.com/kzw200015/danfuse/backend/internal/settings/handler"
)

func TestRoutesRegistration(t *testing.T) {
	t.Parallel()

	discard := slog.New(slog.DiscardHandler)
	h := Handlers{
		Health:    healthhandler.NewHandler(nil, discard),
		Settings:  settingshandler.NewHandler(&config.Config{}, nil),
		Catalog:   cataloghandler.NewHandler(nil),
		BlockWord: blockwordhandler.NewHandler(nil),
	}
	srv := server.New(config.Server{}, discard, h.Mounts(0), nil, h.ServerOptions())

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/livez", nil))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "ok" {
		t.Fatalf("GET /api/livez = %d %q, want 200 ok", rec.Code, rec.Body.String())
	}

	for _, path := range []string{"/api/missing", "/api/series/1/nonexistent", "/api/blocked-words/1/nonexistent"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s status = %d, want 404", path, rec.Code)
		}
	}

	// 部分装配时未提供的 handler 对应路由跳过注册，返回 404
	partialHandlers := Handlers{
		Health: healthhandler.NewHandler(nil, discard),
	}
	partial := server.New(config.Server{}, discard, partialHandlers.Mounts(0), nil, partialHandlers.ServerOptions())
	for _, path := range []string{"/api/series", "/api/settings", "/api/logs", "/api/blocked-words", "/dandanplay/api/v2/related/1"} {
		rec = httptest.NewRecorder()
		partial.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("partial GET %s status = %d, want 404", path, rec.Code)
		}
	}
}

// TestRouteWithInnerGroupReturns404WithoutMiddleware 验证 chi.Route 划分前缀 + 内层 r.Group 挂中间件的约定：
// 未命中子路径不触发鉴权中间件，直接返回 404。
func TestRouteWithInnerGroupReturns404WithoutMiddleware(t *testing.T) {
	t.Parallel()

	srv := server.New(config.Server{}, slog.New(slog.DiscardHandler), []server.Mount{{
		Prefix: "/api",
		Register: func(api chi.Router, s *server.Server) {
			authMW := func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Header.Get("X-Auth") != "ok" {
						s.Handle(func(http.ResponseWriter, *http.Request) error {
							return apierr.ErrUnauthorized
						})(w, r)
						return
					}
					next.ServeHTTP(w, r)
				})
			}
			api.Route("/protected", func(r chi.Router) {
				r.Group(func(g chi.Router) {
					g.Use(authMW)
					g.Get("/", func(w http.ResponseWriter, _ *http.Request) {
						w.WriteHeader(http.StatusOK)
					})
				})
			})
		},
	}}, nil, server.Options{})

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/protected/nonexistent", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("unmatched subpath status = %d, want 404", rec.Code)
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/protected", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("root without auth status = %d, want 401", rec.Code)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/protected", nil)
	req.Header.Set("X-Auth", "ok")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("root with auth status = %d, want 200", rec.Code)
	}
}

// TestBodyLimitAndUploadBypass 普通 JSON 接口与弹弹 API 受 BodyLimit 限制返回 413，
// 4 个 multipart 上传接口不经过 BodyLimit（由各自 handler 的 FileLimits 限流）。
func TestBodyLimitAndUploadBypass(t *testing.T) {
	t.Parallel()

	discard := slog.New(slog.DiscardHandler)
	h := Handlers{
		BlockWord:     blockwordhandler.NewHandler(nil),
		SeasonBinding: seasonbindinghandler.NewHandler(nil, config.Defaults().DanmakuFile),
		Binding:       bindinghandler.NewHandler(nil, config.Defaults().DanmakuFile),
		Dandan:        dandanhandler.NewHandler(nil, config.Dandanplay{}, discard),
	}
	srv := server.New(config.Server{}, discard, h.Mounts(16), nil, h.ServerOptions())

	oversized := `{"text":"this payload exceeds 16 bytes"}`

	for _, tt := range []struct {
		method, path string
	}{
		{http.MethodPost, "/api/blocked-words"},
		{http.MethodPost, "/api/episodes/1/bindings"},
		{http.MethodPost, "/api/seasons/1/season-bindings/folder/preview"},
		{http.MethodPost, "/api/season-bindings/1/folder/preview"},
		{http.MethodPost, "/dandanplay/api/v2/match"},
	} {
		req := httptest.NewRequestWithContext(t.Context(), tt.method, tt.path, strings.NewReader(oversized))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s %s status = %d, want 413", tt.method, tt.path, rec.Code)
		}
	}

	// 4 个上传接口跳过 BodyLimit：传入超过 16 字节的非 multipart 请求体时进入 handler 返回 400 而非 413
	for _, tt := range []struct {
		method, path string
	}{
		{http.MethodPost, "/api/seasons/1/season-bindings/folder"},
		{http.MethodPut, "/api/season-bindings/1/folder"},
		{http.MethodPost, "/api/episodes/1/file-bindings"},
		{http.MethodPost, "/api/bindings/1/files"},
	} {
		req := httptest.NewRequestWithContext(t.Context(), tt.method, tt.path, strings.NewReader(oversized))
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s %s status = %d, want 400 (bypassed BodyLimit)", tt.method, tt.path, rec.Code)
		}
	}
}

// TestBackendPrefixesAutoDetectedWithFrontend 挂载前端 UI 时，/api 与 /dandanplay 自动识别为后端前缀：
// 未命中子路径返回 404 JSON 而不回退到 index.html，前端路由照常返回 index.html。
func TestBackendPrefixesAutoDetectedWithFrontend(t *testing.T) {
	t.Parallel()

	const indexHTML = `<!doctype html><title>Danfuse</title>`
	ui := fstest.MapFS{"index.html": {Data: []byte(indexHTML)}}
	discard := slog.New(slog.DiscardHandler)
	h := Handlers{
		Health: healthhandler.NewHandler(nil, discard),
		Dandan: dandanhandler.NewHandler(nil, config.Dandanplay{}, discard),
	}
	srv := server.New(config.Server{}, discard, h.Mounts(0), ui, h.ServerOptions())

	for _, path := range []string{"/api", "/api/missing", "/dandanplay", "/dandanplay/api/v2/missing"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s status = %d, want 404", path, rec.Code)
		}
		testutil.AssertJSON(t, rec.Body.Bytes(), `{"code":1,"message":"资源不存在","data":null}`)
	}

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/catalog/1", nil))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != indexHTML {
		t.Errorf("SPA fallback = (%d, %q), want (200, %q)", rec.Code, rec.Body.String(), indexHTML)
	}
}

func TestDandanServerOptionsTokenAndRedaction(t *testing.T) {
	t.Parallel()

	const token = "s3cret"
	var logs bytes.Buffer
	log := slog.New(logger.NewContextHandler(slog.NewJSONHandler(&logs, nil)))
	h := Handlers{
		Dandan: dandanhandler.NewHandler(nil, config.Dandanplay{Token: token}, log),
	}
	srv := server.New(config.Server{}, log, h.Mounts(0), nil, h.ServerOptions())

	// 正确 token 的 OPTIONS 预检返回 204 并带 CORS 头；请求日志脱敏 token
	req := httptest.NewRequestWithContext(t.Context(), http.MethodOptions, "/dandanplay/"+token+"/api/v2/match", nil)
	req.Header.Set("Origin", "https://jellyfin.example.com")
	req.Header.Set("Access-Control-Request-Method", http.MethodPost)
	req.Header.Set("Access-Control-Request-Headers", "content-type")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS status = %d, want 204", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("Access-Control-Allow-Origin = %q, want *", got)
	}

	// 错误 token 返回 404 统一 JSON；HEAD 仅写状态码不写响应体
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/dandanplay/wrong/api/v2/related/1", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("wrong token status = %d, want 404", rec.Code)
	}
	testutil.AssertJSON(t, rec.Body.Bytes(), `{"code":1,"message":"资源不存在","data":null}`)

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodHead, "/dandanplay/wrong/api/v2/related/1", nil))
	if rec.Code != http.StatusNotFound || rec.Body.Len() != 0 {
		t.Errorf("HEAD wrong token = (%d, %q), want (404, empty)", rec.Code, rec.Body.String())
	}

	if strings.Contains(logs.String(), token) {
		t.Errorf("请求日志泄露了 token：%s", logs.String())
	}
	if !strings.Contains(logs.String(), "/dandanplay/{token}/api/v2/match") {
		t.Errorf("请求日志未记录脱敏路径：%s", logs.String())
	}

	// 字面量 token 为 "api" 时同样脱敏首段，防止 /dandanplay/api/api/v2/... 泄露 token
	apiTokenHandler := dandanhandler.NewHandler(nil, config.Dandanplay{Token: "api"}, log)
	if got := apiTokenHandler.RedactPath("/dandanplay/api/api/v2/match"); got != "/dandanplay/{token}/api/v2/match" {
		t.Errorf("RedactPath(token=api) = %q, want /dandanplay/{token}/api/v2/match", got)
	}
	if got := apiTokenHandler.RedactPath("/dandanplay/api"); got != "/dandanplay/{token}" {
		t.Errorf("RedactPath(token=api, bare) = %q, want /dandanplay/{token}", got)
	}
}
