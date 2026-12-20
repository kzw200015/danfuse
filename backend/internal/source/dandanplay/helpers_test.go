package dandanplay

import (
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

const (
	testAppID     = "test-app-id"
	testAppSecret = "test-app-secret"
)

func testAdapter(t *testing.T, mutate func(*config.DandanplaySource)) *Adapter {
	t.Helper()
	cfg := config.Defaults().Sources.Dandanplay
	cfg.AppID = testAppID
	cfg.AppSecret = testAppSecret
	cfg.RateLimit = time.Nanosecond
	if mutate != nil {
		mutate(&cfg)
	}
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
