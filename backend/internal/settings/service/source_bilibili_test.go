package service_test

import (
	"errors"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestUpdateSourceBilibili(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := settingssvc.NewService(pool, testenv.Logger(t))
	defaults := config.Defaults()
	if err := svc.Bootstrap(t.Context(), &defaults); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	// 1. 首次写入非空 SESSDATA（带首尾空白时自动 trim）与新限流/超时参数
	const initialCookie = "1a2b3c4d%2C1790000000%2Cabcde*a1"
	withSpaces := "  " + initialCookie + "  "
	if err := svc.UpdateSourceBilibili(t.Context(), settingssvc.UpdateSourceBilibiliParams{
		Sessdata:          &withSpaces,
		RequestsPerSecond: 1.5,
		Burst:             4,
		FetchConcurrency:  6,
		RequestTimeout:    15 * time.Second,
	}); err != nil {
		t.Fatalf("UpdateSourceBilibili(set) = %v", err)
	}
	got, err := svc.SourceBilibili(t.Context())
	if err != nil {
		t.Fatalf("SourceBilibili: %v", err)
	}
	want := config.Bilibili{
		Sessdata:          initialCookie,
		RequestsPerSecond: 1.5,
		Burst:             4,
		FetchConcurrency:  6,
		RequestTimeout:    15 * time.Second,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("SourceBilibili(set) (-want +got):\n%s", diff)
	}

	// 2. Sessdata 为 nil 时保持原值，仅更新其余字段
	if err := svc.UpdateSourceBilibili(t.Context(), settingssvc.UpdateSourceBilibiliParams{
		Sessdata:          nil,
		RequestsPerSecond: 2.5,
		Burst:             8,
		FetchConcurrency:  12,
		RequestTimeout:    2500 * time.Millisecond,
	}); err != nil {
		t.Fatalf("UpdateSourceBilibili(keep) = %v", err)
	}
	got, err = svc.SourceBilibili(t.Context())
	if err != nil {
		t.Fatalf("SourceBilibili: %v", err)
	}
	want = config.Bilibili{
		Sessdata:          initialCookie,
		RequestsPerSecond: 2.5,
		Burst:             8,
		FetchConcurrency:  12,
		RequestTimeout:    2500 * time.Millisecond,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("SourceBilibili(keep) (-want +got):\n%s", diff)
	}

	// 3. 非法输入必须返回 400、不回显敏感值且不修改已存配置
	invalidCookie := "secret-with-bad;char"
	invalidCases := []struct {
		name   string
		params settingssvc.UpdateSourceBilibiliParams
		secret string
	}{
		{
			name: "SESSDATA 含分号",
			params: settingssvc.UpdateSourceBilibiliParams{
				Sessdata: &invalidCookie, RequestsPerSecond: 3, Burst: 10, FetchConcurrency: 10, RequestTimeout: 10 * time.Second,
			},
			secret: invalidCookie,
		},
		{
			name: "SESSDATA 含中间空格",
			params: settingssvc.UpdateSourceBilibiliParams{
				Sessdata: new("abc def"), RequestsPerSecond: 3, Burst: 10, FetchConcurrency: 10, RequestTimeout: 10 * time.Second,
			},
			secret: "abc def",
		},
		{
			name: "SESSDATA 含逗号",
			params: settingssvc.UpdateSourceBilibiliParams{
				Sessdata: new("1a2b,3c4d"), RequestsPerSecond: 3, Burst: 10, FetchConcurrency: 10, RequestTimeout: 10 * time.Second,
			},
			secret: "1a2b,3c4d",
		},
		{
			name: "速率为 0",
			params: settingssvc.UpdateSourceBilibiliParams{
				RequestsPerSecond: 0, Burst: 10, FetchConcurrency: 10, RequestTimeout: 10 * time.Second,
			},
		},
		{
			name: "速率为 NaN",
			params: settingssvc.UpdateSourceBilibiliParams{
				RequestsPerSecond: math.NaN(), Burst: 10, FetchConcurrency: 10, RequestTimeout: 10 * time.Second,
			},
		},
		{
			name: "速率为 +Inf",
			params: settingssvc.UpdateSourceBilibiliParams{
				RequestsPerSecond: math.Inf(1), Burst: 10, FetchConcurrency: 10, RequestTimeout: 10 * time.Second,
			},
		},
		{
			name: "突发小于 1",
			params: settingssvc.UpdateSourceBilibiliParams{
				RequestsPerSecond: 3, Burst: 0, FetchConcurrency: 10, RequestTimeout: 10 * time.Second,
			},
		},
		{
			name: "并发小于 1",
			params: settingssvc.UpdateSourceBilibiliParams{
				RequestsPerSecond: 3, Burst: 10, FetchConcurrency: 0, RequestTimeout: 10 * time.Second,
			},
		},
		{
			name: "超时为 0",
			params: settingssvc.UpdateSourceBilibiliParams{
				RequestsPerSecond: 3, Burst: 10, FetchConcurrency: 10, RequestTimeout: 0,
			},
		},
		{
			name: "超时小于 1ms",
			params: settingssvc.UpdateSourceBilibiliParams{
				RequestsPerSecond: 3, Burst: 10, FetchConcurrency: 10, RequestTimeout: 500 * time.Microsecond,
			},
		},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			err := svc.UpdateSourceBilibili(t.Context(), tc.params)
			appErr, ok := errors.AsType[*apierr.Error](err)
			if !ok || appErr.HTTPStatus != http.StatusBadRequest {
				t.Fatalf("UpdateSourceBilibili(%s) err = %v, want 400 apierr", tc.name, err)
			}
			if tc.secret != "" && strings.Contains(appErr.Error(), tc.secret) {
				t.Errorf("错误消息泄露了敏感值 %q：%s", tc.secret, appErr.Error())
			}
		})
	}
	gotAfterInvalid, err := svc.SourceBilibili(t.Context())
	if err != nil {
		t.Fatalf("SourceBilibili after invalid: %v", err)
	}
	if diff := cmp.Diff(want, gotAfterInvalid); diff != "" {
		t.Fatalf("非法更新不应改动已存配置 (-want +got):\n%s", diff)
	}

	// 4. Sessdata 为空串时显式清空
	empty := ""
	if err := svc.UpdateSourceBilibili(t.Context(), settingssvc.UpdateSourceBilibiliParams{
		Sessdata:          &empty,
		RequestsPerSecond: 2.5,
		Burst:             8,
		FetchConcurrency:  12,
		RequestTimeout:    2500 * time.Millisecond,
	}); err != nil {
		t.Fatalf("UpdateSourceBilibili(clear) = %v", err)
	}
	got, err = svc.SourceBilibili(t.Context())
	if err != nil {
		t.Fatalf("SourceBilibili(clear): %v", err)
	}
	if got.Sessdata != "" {
		t.Errorf("清空后 Sessdata = %q, want empty", got.Sessdata)
	}
}
