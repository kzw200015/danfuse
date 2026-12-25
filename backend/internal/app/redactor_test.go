package app

import (
	"log/slog"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
)

func TestDandanPathRedactor(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	discard := slog.New(slog.DiscardHandler)
	defaults := config.Defaults()
	initial, err := settingssvc.Bootstrap(t.Context(), pool, &defaults, discard)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	settings := settingssvc.NewService(pool, nil, initial, nil, discard)
	redactor := NewDandanPathRedactor(settings)

	// 1. 空令牌时不脱敏任何路径
	for _, p := range []string{"/api/settings", "/dandanplay/api/v2/match", "/dandanplay/s3cret/api/v2/match"} {
		if got := redactor.Redact(p); got != p {
			t.Errorf("empty token Redact(%q) = %q, want unchanged", p, got)
		}
	}

	// 2. 设置普通令牌后：非 /dandanplay/ 与 /dandanplay/api/... 不脱敏，其余首段脱敏为 {token}
	if err := settings.UpdateDandanplay(t.Context(), "s3cret"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		in, want string
	}{
		{"/api/settings", "/api/settings"},
		{"/dandanplay", "/dandanplay"},
		{"/dandanplay/", "/dandanplay/"},
		{"/dandanplay/api/v2/match", "/dandanplay/api/v2/match"},
		{"/dandanplay/api", "/dandanplay/api"},
		{"/dandanplay/s3cret/api/v2/match", "/dandanplay/{token}/api/v2/match"},
		{"/dandanplay/s3cret", "/dandanplay/{token}"},
		{"/dandanplay/wrong/api/v2/related/1", "/dandanplay/{token}/api/v2/related/1"},
	} {
		if got := redactor.Redact(tc.in); got != tc.want {
			t.Errorf("token=s3cret Redact(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// 3. 字面量令牌为 "api" 时同样脱敏首段，防止 /dandanplay/api/api/v2/... 泄露
	if err := settings.UpdateDandanplay(t.Context(), "api"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		in, want string
	}{
		{"/dandanplay/api/api/v2/match", "/dandanplay/{token}/api/v2/match"},
		{"/dandanplay/api", "/dandanplay/{token}"},
		{"/dandanplay/api/v2/match", "/dandanplay/{token}/v2/match"},
	} {
		if got := redactor.Redact(tc.in); got != tc.want {
			t.Errorf("token=api Redact(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// 4. 清空令牌后恢复不脱敏
	if err := settings.UpdateDandanplay(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	if got := redactor.Redact("/dandanplay/s3cret/api/v2/match"); got != "/dandanplay/s3cret/api/v2/match" {
		t.Errorf("cleared token Redact = %q, want unchanged", got)
	}
}
