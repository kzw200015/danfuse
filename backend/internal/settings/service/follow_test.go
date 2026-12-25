package service_test

import (
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestUpdateFollow(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := settingssvc.NewService(pool, testenv.Logger(t))
	defaults := config.Defaults()
	if err := svc.Bootstrap(t.Context(), &defaults); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	var wakes atomic.Int32
	svc.OnFollowUpdated(func() { wakes.Add(1) })

	for _, next := range []config.Follow{
		{ScanInterval: 30 * time.Second, CheckInterval: 6 * time.Hour},
		{ScanInterval: 5 * time.Minute, CheckInterval: 24 * time.Hour},
		{ScanInterval: 1500 * time.Millisecond, CheckInterval: 2500 * time.Millisecond},
	} {
		before := wakes.Load()
		if err := svc.UpdateFollow(t.Context(), next); err != nil {
			t.Fatalf("UpdateFollow(%+v) = %v", next, err)
		}
		got, err := svc.Follow(t.Context())
		if err != nil {
			t.Fatalf("Follow: %v", err)
		}
		if got != next {
			t.Errorf("Follow() = %+v, want %+v", got, next)
		}
		if wakes.Load() != before+1 {
			t.Errorf("wakes = %d, want %d", wakes.Load(), before+1)
		}
	}

	// 非法参数返回 400、不修改数据库、也不触发唤醒回调
	wantKeep := config.Follow{ScanInterval: 2 * time.Minute, CheckInterval: 8 * time.Hour}
	if err := svc.UpdateFollow(t.Context(), wantKeep); err != nil {
		t.Fatalf("seed follow: %v", err)
	}
	wakesBeforeInvalid := wakes.Load()
	for _, invalid := range []config.Follow{
		{ScanInterval: 0, CheckInterval: time.Hour},
		{ScanInterval: -time.Second, CheckInterval: time.Hour},
		{ScanInterval: 500 * time.Microsecond, CheckInterval: time.Hour},
		{ScanInterval: time.Minute, CheckInterval: 0},
		{ScanInterval: time.Minute, CheckInterval: -time.Hour},
		{ScanInterval: time.Minute, CheckInterval: 500 * time.Microsecond},
	} {
		err := svc.UpdateFollow(t.Context(), invalid)
		appErr, ok := errors.AsType[*apierr.Error](err)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest {
			t.Errorf("UpdateFollow(%+v) err = %v, want 400 apierr", invalid, err)
		}
	}
	if wakes.Load() != wakesBeforeInvalid {
		t.Errorf("invalid updates triggered wake: got %d, want %d", wakes.Load(), wakesBeforeInvalid)
	}
	got, err := svc.Follow(t.Context())
	if err != nil {
		t.Fatalf("Follow: %v", err)
	}
	if got != wantKeep {
		t.Errorf("invalid updates mutated follow to %+v, want %+v", got, wantKeep)
	}
}
