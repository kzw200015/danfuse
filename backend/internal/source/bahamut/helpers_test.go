package bahamut

import (
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

func testAdapter(t *testing.T, proxy string) *Adapter {
	t.Helper()
	cfg := config.Defaults().Sources.Bahamut
	cfg.Proxy = proxy
	a := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.client.retryDelay = 0
	return a
}

func assertSourceErr(t *testing.T, err error, kind source.Kind, wantMsg string) {
	t.Helper()
	srcErr, ok := errors.AsType[*source.Error](err)
	if !ok {
		t.Fatalf("err = %v, want *source.Error", err)
	}
	if srcErr.Kind != kind {
		t.Errorf("err.Kind = %v, want %v (msg=%q, err=%v)", srcErr.Kind, kind, srcErr.Message, srcErr.Err)
	}
	if wantMsg != "" && !strings.Contains(srcErr.Message, wantMsg) {
		t.Errorf("err.Message = %q, want containing %q", srcErr.Message, wantMsg)
	}
}
