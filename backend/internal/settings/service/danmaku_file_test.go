package service_test

import (
	"errors"
	"math"
	"net/http"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestUpdateDanmakuFile(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := settingssvc.NewService(pool, testenv.Logger(t))
	defaults := config.Defaults()
	if err := svc.Bootstrap(t.Context(), &defaults); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	want := config.DanmakuFile{
		MaxFiles:          12,
		MaxFileMB:         3,
		MaxUploadMB:       25,
		SeasonMaxFiles:    120,
		SeasonMaxUploadMB: 150,
	}
	if err := svc.UpdateDanmakuFile(t.Context(), want); err != nil {
		t.Fatalf("UpdateDanmakuFile(%+v) = %v", want, err)
	}
	got, err := svc.DanmakuFile(t.Context())
	if err != nil {
		t.Fatalf("DanmakuFile: %v", err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("DanmakuFile() (-want +got):\n%s", diff)
	}

	// 任一项 < 1 或超出可表示安全上限必须返回 400 且不修改已存值
	invalidCases := []struct {
		name string
		cfg  config.DanmakuFile
	}{
		{"maxFiles=0", config.DanmakuFile{MaxFiles: 0, MaxFileMB: 1, MaxUploadMB: 1, SeasonMaxFiles: 1, SeasonMaxUploadMB: 1}},
		{"maxFiles<0", config.DanmakuFile{MaxFiles: -1, MaxFileMB: 1, MaxUploadMB: 1, SeasonMaxFiles: 1, SeasonMaxUploadMB: 1}},
		{"maxFiles>int32", config.DanmakuFile{MaxFiles: math.MaxInt32 + 1, MaxFileMB: 1, MaxUploadMB: 1, SeasonMaxFiles: 1, SeasonMaxUploadMB: 1}},
		{"maxFileMB=0", config.DanmakuFile{MaxFiles: 1, MaxFileMB: 0, MaxUploadMB: 1, SeasonMaxFiles: 1, SeasonMaxUploadMB: 1}},
		{"maxUploadMB=0", config.DanmakuFile{MaxFiles: 1, MaxFileMB: 1, MaxUploadMB: 0, SeasonMaxFiles: 1, SeasonMaxUploadMB: 1}},
		{"maxUploadMB overflow", config.DanmakuFile{MaxFiles: 1, MaxFileMB: 1, MaxUploadMB: math.MaxInt64 >> 20, SeasonMaxFiles: 1, SeasonMaxUploadMB: 1}},
		{"seasonMaxFiles=0", config.DanmakuFile{MaxFiles: 1, MaxFileMB: 1, MaxUploadMB: 1, SeasonMaxFiles: 0, SeasonMaxUploadMB: 1}},
		{"seasonMaxFiles>int32", config.DanmakuFile{MaxFiles: 1, MaxFileMB: 1, MaxUploadMB: 1, SeasonMaxFiles: math.MaxInt32 + 1, SeasonMaxUploadMB: 1}},
		{"seasonMaxUploadMB=0", config.DanmakuFile{MaxFiles: 1, MaxFileMB: 1, MaxUploadMB: 1, SeasonMaxFiles: 1, SeasonMaxUploadMB: 0}},
		{"seasonMaxUploadMB overflow", config.DanmakuFile{MaxFiles: 1, MaxFileMB: 1, MaxUploadMB: 1, SeasonMaxFiles: 1, SeasonMaxUploadMB: math.MaxInt64 >> 20}},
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
	after, err := svc.DanmakuFile(t.Context())
	if err != nil {
		t.Fatalf("DanmakuFile after invalid: %v", err)
	}
	if diff := cmp.Diff(want, after); diff != "" {
		t.Errorf("invalid updates mutated danmaku_file settings (-want +got):\n%s", diff)
	}
}
