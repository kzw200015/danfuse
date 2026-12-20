package animeko

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
)

func testAdapter(t *testing.T, baseURL, proxy string) *Adapter {
	t.Helper()
	cfg := config.Defaults().Sources.Animeko
	if baseURL != "" {
		cfg.BaseURL = baseURL
	}
	cfg.RateLimit = time.Nanosecond
	cfg.Proxy = proxy
	a := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.client.retryDelay = time.Millisecond
	return a
}
