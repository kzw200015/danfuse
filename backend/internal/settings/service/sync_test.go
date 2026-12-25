package service_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestUpdateSync(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := settingssvc.NewService(pool, testenv.Logger(t))
	defaults := config.Defaults()
	if err := svc.Bootstrap(t.Context(), &defaults); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	var notifyCount int
	svc.OnSyncChanged(func() { notifyCount++ })

	// 未配置目录源时也允许保存非零定时同步间隔，并触发变更回调
	want := config.Sync{
		Interval: 6 * time.Hour,
		KeepRuns: 35,
	}
	if err := svc.UpdateSync(t.Context(), want); err != nil {
		t.Fatalf("UpdateSync(%+v) = %v", want, err)
	}
	got, err := svc.Sync(t.Context())
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Sync() (-want +got):\n%s", diff)
	}
	if notifyCount != 1 {
		t.Errorf("OnSyncChanged count = %d, want 1", notifyCount)
	}

	// 支持将 interval 设为 0 关闭定时同步，同时保留独立修改的 keepRuns
	closed := config.Sync{
		Interval: 0,
		KeepRuns: 10,
	}
	if err := svc.UpdateSync(t.Context(), closed); err != nil {
		t.Fatalf("UpdateSync(disable) = %v", err)
	}
	got, err = svc.Sync(t.Context())
	if err != nil {
		t.Fatalf("Sync after disable: %v", err)
	}
	if diff := cmp.Diff(closed, got); diff != "" {
		t.Errorf("Sync() after disable (-want +got):\n%s", diff)
	}
	if notifyCount != 2 {
		t.Errorf("OnSyncChanged count = %d, want 2", notifyCount)
	}

	// 非法入参必须返回 400、不修改库内值、不触发回调
	invalidCases := []struct {
		name string
		cfg  config.Sync
	}{
		{"negative interval", config.Sync{Interval: -time.Second, KeepRuns: 20}},
		{"sub-millisecond interval", config.Sync{Interval: 500 * time.Microsecond, KeepRuns: 20}},
		{"keepRuns=0", config.Sync{Interval: time.Hour, KeepRuns: 0}},
		{"keepRuns<0", config.Sync{Interval: time.Hour, KeepRuns: -5}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			err := svc.UpdateSync(t.Context(), tc.cfg)
			appErr, ok := errors.AsType[*apierr.Error](err)
			if !ok || appErr.HTTPStatus != http.StatusBadRequest {
				t.Errorf("UpdateSync(%+v) err = %v, want 400 apierr", tc.cfg, err)
			}
		})
	}
	if notifyCount != 2 {
		t.Errorf("invalid updates triggered OnSyncChanged: count = %d, want 2", notifyCount)
	}
	after, err := svc.Sync(t.Context())
	if err != nil {
		t.Fatalf("Sync after invalid: %v", err)
	}
	if diff := cmp.Diff(closed, after); diff != "" {
		t.Errorf("invalid updates mutated sync settings (-want +got):\n%s", diff)
	}
}
