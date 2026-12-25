package service_test

import (
	"errors"
	"math"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/settings"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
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

func TestUpdateChConvert(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := newBootstrappedSettings(t, pool)

	for _, policy := range []chconvert.Policy{
		chconvert.PolicyNone,
		chconvert.PolicySimplified,
		chconvert.PolicyTraditional,
		chconvert.PolicyFollow,
	} {
		if err := svc.UpdateChConvert(t.Context(), policy); err != nil {
			t.Fatalf("UpdateChConvert(%q) = %v", policy, err)
		}
		if got := svc.Current().ChConvert; got != policy {
			t.Errorf("Current().ChConvert = %q, want %q", got, policy)
		}
	}

	for _, invalid := range []chconvert.Policy{"", "invalid", "FOLLOW"} {
		err := svc.UpdateChConvert(t.Context(), invalid)
		appErr, ok := errors.AsType[*apierr.Error](err)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest {
			t.Errorf("UpdateChConvert(%q) err = %v, want 400 apierr", invalid, err)
		}
	}
}

func TestUpdateSync(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := newBootstrappedSettings(t, pool)

	var notifyCount int
	svc.Subscribe(settingssvc.GroupSync, func(settingssvc.Snapshot) { notifyCount++ })

	// 未配置目录源时也允许保存非零定时同步间隔，并触发变更回调
	want := settings.Sync{
		Interval: 6 * time.Hour,
		KeepRuns: 35,
	}
	if err := svc.UpdateSync(t.Context(), want); err != nil {
		t.Fatalf("UpdateSync(%+v) = %v", want, err)
	}
	if diff := cmp.Diff(want, svc.Sync()); diff != "" {
		t.Errorf("Sync() (-want +got):\n%s", diff)
	}
	if notifyCount != 1 {
		t.Errorf("GroupSync notify count = %d, want 1", notifyCount)
	}

	// 支持将 interval 设为 0 关闭定时同步，同时保留独立修改的 keepRuns
	closed := settings.Sync{
		Interval: 0,
		KeepRuns: 10,
	}
	if err := svc.UpdateSync(t.Context(), closed); err != nil {
		t.Fatalf("UpdateSync(disable) = %v", err)
	}
	if diff := cmp.Diff(closed, svc.Sync()); diff != "" {
		t.Errorf("Sync() after disable (-want +got):\n%s", diff)
	}
	if notifyCount != 2 {
		t.Errorf("GroupSync notify count = %d, want 2", notifyCount)
	}

	// 非法入参必须返回 400、不修改库内值、不触发回调
	invalidCases := []struct {
		name string
		cfg  settings.Sync
	}{
		{"negative interval", settings.Sync{Interval: -time.Second, KeepRuns: 20}},
		{"sub-millisecond interval", settings.Sync{Interval: 500 * time.Microsecond, KeepRuns: 20}},
		{"keepRuns=0", settings.Sync{Interval: time.Hour, KeepRuns: 0}},
		{"keepRuns<0", settings.Sync{Interval: time.Hour, KeepRuns: -5}},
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
		t.Errorf("invalid updates triggered GroupSync: count = %d, want 2", notifyCount)
	}
	if diff := cmp.Diff(closed, svc.Sync()); diff != "" {
		t.Errorf("invalid updates mutated sync settings (-want +got):\n%s", diff)
	}
}

func TestUpdateFollow(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := newBootstrappedSettings(t, pool)

	var wakes atomic.Int32
	svc.Subscribe(settingssvc.GroupFollow, func(settingssvc.Snapshot) { wakes.Add(1) })

	for _, next := range []settings.Follow{
		{ScanInterval: 30 * time.Second, CheckInterval: 6 * time.Hour},
		{ScanInterval: 5 * time.Minute, CheckInterval: 24 * time.Hour},
		{ScanInterval: 1500 * time.Millisecond, CheckInterval: 2500 * time.Millisecond},
	} {
		before := wakes.Load()
		if err := svc.UpdateFollow(t.Context(), next); err != nil {
			t.Fatalf("UpdateFollow(%+v) = %v", next, err)
		}
		if got := svc.Follow(); got != next {
			t.Errorf("Follow() = %+v, want %+v", got, next)
		}
		if wakes.Load() != before+1 {
			t.Errorf("wakes = %d, want %d", wakes.Load(), before+1)
		}
	}

	// 非法参数返回 400、不修改数据库、也不触发唤醒回调
	wantKeep := settings.Follow{ScanInterval: 2 * time.Minute, CheckInterval: 8 * time.Hour}
	if err := svc.UpdateFollow(t.Context(), wantKeep); err != nil {
		t.Fatalf("seed follow: %v", err)
	}
	wakesBeforeInvalid := wakes.Load()
	for _, invalid := range []settings.Follow{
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
	if got := svc.Follow(); got != wantKeep {
		t.Errorf("invalid updates mutated follow to %+v, want %+v", got, wantKeep)
	}
}

func TestUpdateScheduledFetch(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := newBootstrappedSettings(t, pool)

	var wakes atomic.Int32
	svc.Subscribe(settingssvc.GroupScheduledFetch, func(settingssvc.Snapshot) { wakes.Add(1) })

	for _, next := range []settings.ScheduledFetch{
		{Interval: 6 * time.Hour, Window: 30 * 24 * time.Hour},
		{Interval: 2 * time.Hour, Window: 0},
		{Interval: 1500 * time.Millisecond, Window: 500 * time.Millisecond},
		{Interval: settings.MaxScheduledFetchInterval, Window: 24 * time.Hour},
	} {
		before := wakes.Load()
		if err := svc.UpdateScheduledFetch(t.Context(), next); err != nil {
			t.Fatalf("UpdateScheduledFetch(%+v) = %v", next, err)
		}
		if got := svc.ScheduledFetch(); got != next {
			t.Errorf("ScheduledFetch() = %+v, want %+v", got, next)
		}
		if wakes.Load() != before+1 {
			t.Errorf("wakes = %d, want %d", wakes.Load(), before+1)
		}
	}

	// 非法参数返回 400、不修改数据库、也不触发唤醒回调
	wantKeep := settings.ScheduledFetch{Interval: 4 * time.Hour, Window: 7 * 24 * time.Hour}
	if err := svc.UpdateScheduledFetch(t.Context(), wantKeep); err != nil {
		t.Fatalf("seed scheduled_fetch: %v", err)
	}
	wakesBeforeInvalid := wakes.Load()
	for _, invalid := range []settings.ScheduledFetch{
		{Interval: 0, Window: 24 * time.Hour},
		{Interval: -time.Hour, Window: 24 * time.Hour},
		{Interval: 500 * time.Microsecond, Window: 24 * time.Hour},
		{Interval: settings.MaxScheduledFetchInterval + time.Millisecond, Window: 24 * time.Hour},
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
	if got := svc.ScheduledFetch(); got != wantKeep {
		t.Errorf("invalid updates mutated scheduled_fetch to %+v, want %+v", got, wantKeep)
	}
}

func TestUpdateDanmakuFile(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := newBootstrappedSettings(t, pool)

	want := settings.DanmakuFile{
		MaxFiles:          12,
		MaxFileMB:         3,
		MaxUploadMB:       25,
		SeasonMaxFiles:    120,
		SeasonMaxUploadMB: 150,
	}
	if err := svc.UpdateDanmakuFile(t.Context(), want); err != nil {
		t.Fatalf("UpdateDanmakuFile(%+v) = %v", want, err)
	}
	if diff := cmp.Diff(want, svc.DanmakuFile()); diff != "" {
		t.Errorf("DanmakuFile() (-want +got):\n%s", diff)
	}

	// 任一项 < 1 或超出可表示安全上限必须返回 400 且不修改已存值
	invalidCases := []struct {
		name string
		cfg  settings.DanmakuFile
	}{
		{"maxFiles=0", settings.DanmakuFile{MaxFiles: 0, MaxFileMB: 1, MaxUploadMB: 1, SeasonMaxFiles: 1, SeasonMaxUploadMB: 1}},
		{"maxFiles<0", settings.DanmakuFile{MaxFiles: -1, MaxFileMB: 1, MaxUploadMB: 1, SeasonMaxFiles: 1, SeasonMaxUploadMB: 1}},
		{"maxFiles>int32", settings.DanmakuFile{MaxFiles: math.MaxInt32 + 1, MaxFileMB: 1, MaxUploadMB: 1, SeasonMaxFiles: 1, SeasonMaxUploadMB: 1}},
		{"maxFileMB=0", settings.DanmakuFile{MaxFiles: 1, MaxFileMB: 0, MaxUploadMB: 1, SeasonMaxFiles: 1, SeasonMaxUploadMB: 1}},
		{"maxUploadMB=0", settings.DanmakuFile{MaxFiles: 1, MaxFileMB: 1, MaxUploadMB: 0, SeasonMaxFiles: 1, SeasonMaxUploadMB: 1}},
		{"maxUploadMB overflow", settings.DanmakuFile{MaxFiles: 1, MaxFileMB: 1, MaxUploadMB: math.MaxInt64 >> 20, SeasonMaxFiles: 1, SeasonMaxUploadMB: 1}},
		{"seasonMaxFiles=0", settings.DanmakuFile{MaxFiles: 1, MaxFileMB: 1, MaxUploadMB: 1, SeasonMaxFiles: 0, SeasonMaxUploadMB: 1}},
		{"seasonMaxFiles>int32", settings.DanmakuFile{MaxFiles: 1, MaxFileMB: 1, MaxUploadMB: 1, SeasonMaxFiles: math.MaxInt32 + 1, SeasonMaxUploadMB: 1}},
		{"seasonMaxUploadMB=0", settings.DanmakuFile{MaxFiles: 1, MaxFileMB: 1, MaxUploadMB: 1, SeasonMaxFiles: 1, SeasonMaxUploadMB: 0}},
		{"seasonMaxUploadMB overflow", settings.DanmakuFile{MaxFiles: 1, MaxFileMB: 1, MaxUploadMB: 1, SeasonMaxFiles: 1, SeasonMaxUploadMB: math.MaxInt64 >> 20}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			err := svc.UpdateDanmakuFile(t.Context(), tc.cfg)
			appErr, ok := errors.AsType[*apierr.Error](err)
			if !ok || appErr.HTTPStatus != http.StatusBadRequest {
				t.Errorf("UpdateDanmakuFile(%+v) err = %v, want 400 apierr", tc.cfg, err)
			}
		})
	}
	if diff := cmp.Diff(want, svc.DanmakuFile()); diff != "" {
		t.Errorf("invalid updates mutated danmaku_file settings (-want +got):\n%s", diff)
	}
}
