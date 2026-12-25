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

func TestUpdateScheduledFetch(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := settingssvc.NewService(pool, testenv.Logger(t))
	defaults := config.Defaults()
	if err := svc.Bootstrap(t.Context(), &defaults); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	var wakes atomic.Int32
	svc.OnScheduledFetchUpdated(func() { wakes.Add(1) })

	for _, next := range []config.ScheduledFetch{
		{Interval: 6 * time.Hour, Window: 30 * 24 * time.Hour},
		{Interval: 2 * time.Hour, Window: 0},
		{Interval: 1500 * time.Millisecond, Window: 500 * time.Millisecond},
	} {
		before := wakes.Load()
		if err := svc.UpdateScheduledFetch(t.Context(), next); err != nil {
			t.Fatalf("UpdateScheduledFetch(%+v) = %v", next, err)
		}
		got, err := svc.ScheduledFetch(t.Context())
		if err != nil {
			t.Fatalf("ScheduledFetch: %v", err)
		}
		if got != next {
			t.Errorf("ScheduledFetch() = %+v, want %+v", got, next)
		}
		if wakes.Load() != before+1 {
			t.Errorf("wakes = %d, want %d", wakes.Load(), before+1)
		}
	}

	// 非法参数返回 400、不修改数据库、也不触发唤醒回调
	wantKeep := config.ScheduledFetch{Interval: 4 * time.Hour, Window: 7 * 24 * time.Hour}
	if err := svc.UpdateScheduledFetch(t.Context(), wantKeep); err != nil {
		t.Fatalf("seed scheduled_fetch: %v", err)
	}
	wakesBeforeInvalid := wakes.Load()
	for _, invalid := range []config.ScheduledFetch{
		{Interval: 0, Window: 24 * time.Hour},
		{Interval: -time.Hour, Window: 24 * time.Hour},
		{Interval: 500 * time.Microsecond, Window: 24 * time.Hour},
		{Interval: time.Hour, Window: -time.Second},
		{Interval: time.Hour, Window: 500 * time.Microsecond},
	} {
		err := svc.UpdateScheduledFetch(t.Context(), invalid)
		appErr, ok := errors.AsType[*apierr.Error](err)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest {
			t.Errorf("UpdateScheduledFetch(%+v) err = %v, want 400 apierr", invalid, err)
		}
	}
	if wakes.Load() != wakesBeforeInvalid {
		t.Errorf("invalid updates triggered wake: got %d, want %d", wakes.Load(), wakesBeforeInvalid)
	}
	got, err := svc.ScheduledFetch(t.Context())
	if err != nil {
		t.Fatalf("ScheduledFetch: %v", err)
	}
	if got != wantKeep {
		t.Errorf("invalid updates mutated scheduled_fetch to %+v, want %+v", got, wantKeep)
	}
}
