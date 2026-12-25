package server

import (
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/go-chi/chi/v5"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
)

func TestFrontend(t *testing.T) {
	const (
		indexHTML = `<!doctype html><title>App</title>`
		script    = `console.log("app")`
		notFound  = `{"code":1,"message":"资源不存在","data":null}`
		immutable = "public, max-age=31536000, immutable"
	)
	files := fstest.MapFS{
		"index.html":            {Data: []byte(indexHTML)},
		"favicon.svg":           {Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)},
		"assets/index-abc.js":   {Data: []byte(script)},
		"assets/icons/logo.svg": {Data: []byte(`<svg/>`)},
	}

	tests := []struct {
		name             string
		method           string
		target           string
		wantStatus       int
		wantBody         string
		wantCacheControl string
	}{
		{"首页", http.MethodGet, "/", http.StatusOK, indexHTML, "no-cache"},
		{"直接刷新前端路由", http.MethodGet, "/catalog/1", http.StatusOK, indexHTML, "no-cache"},
		{"带查询串的前端路由", http.MethodGet, "/catalog?page=2", http.StatusOK, indexHTML, "no-cache"},
		{"根目录下的文件", http.MethodGet, "/favicon.svg", http.StatusOK, `<svg xmlns="http://www.w3.org/2000/svg"/>`, "no-cache"},
		{"带哈希的资源", http.MethodGet, "/assets/index-abc.js", http.StatusOK, script, immutable},
		{"HEAD 带哈希的资源", http.MethodHead, "/assets/index-abc.js", http.StatusOK, "", immutable},
		{"不存在的资源不回退到 index.html", http.MethodGet, "/assets/index-old.js", http.StatusNotFound, notFound, ""},
		{"资源目录不标记 immutable 且返回 404", http.MethodGet, "/assets/icons", http.StatusNotFound, notFound, ""},
		{"编码过的资源路径不回退到 index.html", http.MethodGet, "/assets/index%2Dabc.js", http.StatusNotFound, notFound, ""},
		{"非 GET/HEAD 请求不回退到 index.html", http.MethodPost, "/missing", http.StatusNotFound, notFound, ""},
		{"非 /api 的后端路由不注入前端缓存头", http.MethodGet, "/custom", http.StatusOK, `{"code":0,"message":"ok","data":null}`, ""},
		{"API", http.MethodGet, "/api/ping", http.StatusOK, `{"code":0,"message":"ok","data":null}`, ""},
		{"不存在的 API", http.MethodGet, "/api/%E4%B8%8D%E5%AD%98%E5%9C%A8", http.StatusNotFound, notFound, ""},
		{"/api 本身", http.MethodGet, "/api", http.StatusNotFound, notFound, ""},
		{"额外后端前缀本身不回退到 index.html", http.MethodGet, "/dandanplay", http.StatusNotFound, notFound, ""},
		{"额外后端前缀下不存在的路由不回退到 index.html", http.MethodGet, "/dandanplay/api/v2/missing", http.StatusNotFound, notFound, ""},
		{"额外后端前缀已注册路由正常响应", http.MethodGet, "/dandanplay/api/v2/ping", http.StatusOK, `{"code":0,"message":"ok","data":null}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := New(
				config.Server{},
				slog.New(slog.DiscardHandler),
				[]Mount{
					{
						Prefix: "/api",
						Register: func(api chi.Router, s *Server) {
							api.Get("/ping", s.Handle(func(w http.ResponseWriter, _ *http.Request) error { return response.OK(w, nil) }))
						},
					},
					{
						Prefix: "/dandanplay",
						Register: func(r chi.Router, s *Server) {
							r.Get("/api/v2/ping", s.Handle(func(w http.ResponseWriter, _ *http.Request) error { return response.OK(w, nil) }))
						},
					},
					{
						Register: func(r chi.Router, s *Server) {
							r.Get("/custom", s.Handle(func(w http.ResponseWriter, _ *http.Request) error { return response.OK(w, nil) }))
						},
					},
				},
				files,
				Options{},
			)

			rec := serve(t, srv, tt.method, tt.target, "")

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
			if got := rec.Header().Get("Cache-Control"); got != tt.wantCacheControl {
				t.Errorf("Cache-Control = %q, want %q", got, tt.wantCacheControl)
			}
		})
	}
}
