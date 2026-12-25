package service_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
)

func TestUpdateDandanplay(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := newBootstrappedSettings(t, pool)

	for _, token := range []string{"s3cret-._~1", "api", ""} {
		if err := svc.UpdateDandanplay(t.Context(), token); err != nil {
			t.Fatalf("UpdateDandanplay(%q) = %v", token, err)
		}
		if got := svc.DandanplayToken(); got != token {
			t.Errorf("DandanplayToken() = %q, want %q", got, token)
		}
	}

	// 非法令牌必须返回 400 且不修改已存令牌
	if err := svc.UpdateDandanplay(t.Context(), "keep_me"); err != nil {
		t.Fatalf("seed token: %v", err)
	}
	for _, invalid := range []string{".", "..", "a/b", "has space", " s3cret", "中文", "a?b"} {
		err := svc.UpdateDandanplay(t.Context(), invalid)
		appErr, ok := errors.AsType[*apierr.Error](err)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest {
			t.Errorf("UpdateDandanplay(%q) err = %v, want 400 apierr", invalid, err)
		}
	}
	if got := svc.DandanplayToken(); got != "keep_me" {
		t.Errorf("invalid updates mutated token to %q, want keep_me", got)
	}
}
