package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
)

// serve 用完整的中间件与路由处理一个请求，返回记录下的响应。
// body 不为空时作为 JSON 请求体。
func serve(t *testing.T, srv *Server, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func registerAuthAndProbe(api chi.Router, s *Server) {
	api.Group(func(g chi.Router) {
		g.Use(func(http.Handler) http.Handler {
			return s.Handle(func(http.ResponseWriter, *http.Request) error {
				return apierr.ErrUnauthorized
			})
		})
		g.Get("/items", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
	})
	api.Get("/livez", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	api.Get("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
}

// TestProbesSkipAPIMiddleware 鉴权分组不影响探针，也不影响未命中路由的 404。
func TestProbesSkipAPIMiddleware(t *testing.T) {
	t.Parallel()
	srv := New(config.Server{}, slog.New(slog.DiscardHandler), []Mount{
		{Prefix: "/api", Register: registerAuthAndProbe},
	}, nil, Options{})
	if rec := serve(t, srv, http.MethodGet, "/api/items", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("业务 API status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	if rec := serve(t, srv, http.MethodGet, "/api/livez", ""); rec.Code != http.StatusOK {
		t.Errorf("探针 status = %d, want %d", rec.Code, http.StatusOK)
	}
	if rec := serve(t, srv, http.MethodGet, "/api/missing", ""); rec.Code != http.StatusNotFound {
		t.Errorf("不存在的 API status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

// TestBodyLimitGroupIsolation 分组挂 BodyLimit 只限制组内路由；组外上传路由不受限，maxBytes <= 0 为直通。
func TestBodyLimitGroupIsolation(t *testing.T) {
	t.Parallel()
	srv := New(config.Server{}, slog.New(slog.DiscardHandler), []Mount{
		{
			Prefix: "/api",
			Register: func(api chi.Router, s *Server) {
				api.Post("/upload", s.Handle(func(w http.ResponseWriter, r *http.Request) error {
					b, err := io.ReadAll(r.Body)
					if err != nil {
						return err
					}
					return response.OK(w, len(b))
				}))
				api.Group(func(g chi.Router) {
					g.Use(s.BodyLimit(16))
					g.Post("/limited", s.Handle(func(w http.ResponseWriter, _ *http.Request) error {
						return response.OK(w, nil)
					}))
				})
				api.Group(func(g chi.Router) {
					g.Use(s.BodyLimit(0))
					g.Post("/unlimited", s.Handle(func(w http.ResponseWriter, r *http.Request) error {
						b, err := io.ReadAll(r.Body)
						if err != nil {
							return err
						}
						return response.OK(w, len(b))
					}))
				})
			},
		},
		{
			Prefix: "/dandanplay",
			Register: func(r chi.Router, s *Server) {
				r.Get("/api/v2/ping", s.Handle(func(w http.ResponseWriter, _ *http.Request) error {
					return response.Text(w, http.StatusOK, "pong")
				}))
			},
		},
	}, nil, Options{})

	large := strings.Repeat("x", 64)
	if rec := serve(t, srv, http.MethodPost, "/api/upload", large); rec.Code != http.StatusOK {
		t.Errorf("upload status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if rec := serve(t, srv, http.MethodPost, "/api/limited", large); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("limited status = %d, want %d", rec.Code, http.StatusRequestEntityTooLarge)
	}
	if rec := serve(t, srv, http.MethodPost, "/api/unlimited", large); rec.Code != http.StatusOK {
		t.Errorf("unlimited status = %d, want %d", rec.Code, http.StatusOK)
	}
	if rec := serve(t, srv, http.MethodGet, "/dandanplay/api/v2/ping", ""); rec.Code != http.StatusOK || rec.Body.String() != "pong" {
		t.Errorf("extra route = (%d, %q), want (200, pong)", rec.Code, rec.Body.String())
	}
	if rec := serve(t, srv, http.MethodPost, "/dandanplay/api/v2/ping", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("extra route 405 = %d, want %d", rec.Code, http.StatusMethodNotAllowed)
	}
}
