package animeko

import (
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

func testAdapter(t *testing.T, baseURL string) *Adapter {
	t.Helper()
	cfg := config.Defaults().Sources.Animeko
	if baseURL != "" {
		cfg.BaseURL = baseURL
	}
	cfg.RateLimit = time.Nanosecond
	a := New(cfg, slog.New(slog.DiscardHandler))
	a.client.retryDelay = 0
	return a
}

func assertSourceErr(t *testing.T, err error, want source.Kind, wantMsg string) {
	t.Helper()
	srcErr, ok := errors.AsType[*source.Error](err)
	if !ok || srcErr.Kind != want {
		t.Fatalf("err = %v, want %v", err, want)
	}
	if wantMsg != "" && !strings.Contains(srcErr.Message, wantMsg) {
		t.Errorf("err.Message = %q, want containing %q", srcErr.Message, wantMsg)
	}
}
