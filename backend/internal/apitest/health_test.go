package apitest

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/app"
	healthhandler "github.com/kzw200015/danfuse/backend/internal/health/handler"
	healthsvc "github.com/kzw200015/danfuse/backend/internal/health/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
)

func TestHealthProbes(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		dbDown     bool
		wantStatus int
		wantBody   string
	}{
		{"livez 不依赖数据库", "/api/livez", true, http.StatusOK, "ok"},
		{"readyz 数据库正常", "/api/readyz", false, http.StatusOK, "ok"},
		{"readyz 数据库不可用", "/api/readyz", true, http.StatusServiceUnavailable, "database unavailable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			pool := dbtest.Pool(t)
			if tt.dbDown {
				pool.Close()
			}
			srv := newServer(app.Handlers{
				Health: healthhandler.NewHandler(healthsvc.NewService(pool), slog.New(slog.DiscardHandler)),
			}, nil)

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, tt.path, nil)
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tt.wantBody {
				t.Errorf("body = %q, want %q", got, tt.wantBody)
			}
		})
	}
}
