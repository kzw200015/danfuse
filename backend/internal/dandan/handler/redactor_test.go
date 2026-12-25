package handler_test

import (
	"sync/atomic"
	"testing"

	dandanhandler "github.com/kzw200015/danfuse/backend/internal/dandan/handler"
)

func TestPathRedactor(t *testing.T) {
	t.Parallel()

	var current atomic.Value
	current.Store("")
	redactor := dandanhandler.NewPathRedactor(func() string {
		return current.Load().(string)
	})

	// 1. 初始无令牌：全部路径保持原样
	if got := redactor.Redact("/dandanplay/api/v2/match"); got != "/dandanplay/api/v2/match" {
		t.Fatalf("no token: got %q", got)
	}
	if got := redactor.Redact("/dandanplay/secret/api/v2/match"); got != "/dandanplay/secret/api/v2/match" {
		t.Fatalf("no token with segment: got %q", got)
	}
	if got := redactor.Redact("/api/settings"); got != "/api/settings" {
		t.Fatalf("non-dandan path: got %q", got)
	}

	// 2. 设置令牌为 "my-token"：非 api 首段被脱敏，/dandanplay/api/... 保持原样
	current.Store("my-token")
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"/dandanplay/my-token/api/v2/match", "/dandanplay/{token}/api/v2/match"},
		{"/dandanplay/wrong-token/api/v2/match", "/dandanplay/{token}/api/v2/match"},
		{"/dandanplay/my-token", "/dandanplay/{token}"},
		{"/dandanplay/api/v2/match", "/dandanplay/api/v2/match"},
		{"/dandanplay/", "/dandanplay/"},
		{"/api/settings", "/api/settings"},
	} {
		if got := redactor.Redact(tc.in); got != tc.want {
			t.Errorf("Redact(%q) with token=my-token = %q, want %q", tc.in, got, tc.want)
		}
	}

	// 3. 令牌字面量为 "api"：首段 "api" 也必须脱敏，防止 /dandanplay/api/api/v2/... 泄露
	current.Store("api")
	if got := redactor.Redact("/dandanplay/api/api/v2/match"); got != "/dandanplay/{token}/api/v2/match" {
		t.Fatalf("token=api: got %q", got)
	}
	if got := redactor.Redact("/dandanplay/api/v2/match"); got != "/dandanplay/{token}/v2/match" {
		t.Fatalf("token=api on legacy path: got %q", got)
	}

	// 4. 清空令牌后立即恢复不脱敏
	current.Store("")
	if got := redactor.Redact("/dandanplay/my-token/api/v2/match"); got != "/dandanplay/my-token/api/v2/match" {
		t.Fatalf("after clear token: got %q", got)
	}
}
