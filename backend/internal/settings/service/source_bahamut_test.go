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

func TestUpdateSourceBahamut(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := settingssvc.NewService(pool, testenv.Logger(t))
	defaults := config.Defaults()
	if err := svc.Bootstrap(t.Context(), &defaults); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	// 1. 首次写入含账密代理（带首尾空白自动 trim）与限流/超时参数
	const initialProxy = "socks5h://bahauser:bahapass@proxy.example.com:1080"
	withSpaces := "  " + initialProxy + "  "
	if err := svc.UpdateSourceBahamut(t.Context(), settingssvc.UpdateSourceBahamutParams{
		RequestsPerSecond: 1.5,
		Burst:             4,
		RequestTimeout:    15 * time.Second,
		Proxy:             &withSpaces,
	}); err != nil {
		t.Fatalf("UpdateSourceBahamut(set) = %v", err)
	}
	got, err := svc.SourceBahamut(t.Context())
	if err != nil {
		t.Fatalf("SourceBahamut: %v", err)
	}
	want := config.Bahamut{
		RequestsPerSecond: 1.5,
		Burst:             4,
		RequestTimeout:    15 * time.Second,
		Proxy:             initialProxy,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("SourceBahamut(set) (-want +got):\n%s", diff)
	}

	// 2. Proxy 为 nil 时保持原值，仅更新其余字段
	if err := svc.UpdateSourceBahamut(t.Context(), settingssvc.UpdateSourceBahamutParams{
		RequestsPerSecond: 2.5,
		Burst:             8,
		RequestTimeout:    2500 * time.Millisecond,
		Proxy:             nil,
	}); err != nil {
		t.Fatalf("UpdateSourceBahamut(keep) = %v", err)
	}
	got, err = svc.SourceBahamut(t.Context())
	if err != nil {
		t.Fatalf("SourceBahamut: %v", err)
	}
	want = config.Bahamut{
		RequestsPerSecond: 2.5,
		Burst:             8,
		RequestTimeout:    2500 * time.Millisecond,
		Proxy:             initialProxy,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("SourceBahamut(keep) (-want +got):\n%s", diff)
	}

	// 3. 四种合法代理协议均可保存（含大写协议头）
	for _, proxyURL := range []string{
		"http://127.0.0.1:7890",
		"https://proxy.example.com:8443",
		"socks5://127.0.0.1:1080",
		"SOCKS5H://user:pass@proxy.example.com:1080",
	} {
		p := proxyURL
		if err := svc.UpdateSourceBahamut(t.Context(), settingssvc.UpdateSourceBahamutParams{
			RequestsPerSecond: want.RequestsPerSecond,
			Burst:             want.Burst,
			RequestTimeout:    want.RequestTimeout,
			Proxy:             &p,
		}); err != nil {
			t.Fatalf("UpdateSourceBahamut(proxy=%q) = %v", proxyURL, err)
		}
		want.Proxy = proxyURL
	}

	// 4. 非法输入返回 400、不泄露代理账密且不改动已存配置
	invalidCases := []struct {
		name   string
		params settingssvc.UpdateSourceBahamutParams
		secret string
	}{
		{
			name: "速率为 0",
			params: settingssvc.UpdateSourceBahamutParams{
				RequestsPerSecond: 0, Burst: 5, RequestTimeout: 10 * time.Second,
			},
		},
		{
			name: "速率为 NaN",
			params: settingssvc.UpdateSourceBahamutParams{
				RequestsPerSecond: math.NaN(), Burst: 5, RequestTimeout: 10 * time.Second,
			},
		},
		{
			name: "速率为 +Inf",
			params: settingssvc.UpdateSourceBahamutParams{
				RequestsPerSecond: math.Inf(1), Burst: 5, RequestTimeout: 10 * time.Second,
			},
		},
		{
			name: "突发小于 1",
			params: settingssvc.UpdateSourceBahamutParams{
				RequestsPerSecond: 2, Burst: 0, RequestTimeout: 10 * time.Second,
			},
		},
		{
			name: "超时为 0",
			params: settingssvc.UpdateSourceBahamutParams{
				RequestsPerSecond: 2, Burst: 5, RequestTimeout: 0,
			},
		},
		{
			name: "超时小于 1ms",
			params: settingssvc.UpdateSourceBahamutParams{
				RequestsPerSecond: 2, Burst: 5, RequestTimeout: 500 * time.Microsecond,
			},
		},
		{
			name: "代理协议不支持且含账密",
			params: settingssvc.UpdateSourceBahamutParams{
				RequestsPerSecond: 2, Burst: 5, RequestTimeout: 10 * time.Second,
				Proxy: new("ftp://secretuser:secretpass@proxy.example.com:21"),
			},
			secret: "secretpass",
		},
		{
			name: "代理 URL 语法非法且含账密",
			params: settingssvc.UpdateSourceBahamutParams{
				RequestsPerSecond: 2, Burst: 5, RequestTimeout: 10 * time.Second,
				Proxy: new("http://secretuser:secretpass@proxy.example.com:badport"),
			},
			secret: "secretpass",
		},
		{
			name: "代理缺少主机",
			params: settingssvc.UpdateSourceBahamutParams{
				RequestsPerSecond: 2, Burst: 5, RequestTimeout: 10 * time.Second,
				Proxy: new("http://secretuser:secretpass@"),
			},
			secret: "secretpass",
		},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			err := svc.UpdateSourceBahamut(t.Context(), tc.params)
			appErr, ok := errors.AsType[*apierr.Error](err)
			if !ok || appErr.HTTPStatus != http.StatusBadRequest {
				t.Fatalf("UpdateSourceBahamut(%s) err = %v, want 400 apierr", tc.name, err)
			}
			if tc.secret != "" && strings.Contains(appErr.Error(), tc.secret) {
				t.Errorf("错误消息泄露了代理敏感值 %q：%s", tc.secret, appErr.Error())
			}
		})
	}
	gotAfterInvalid, err := svc.SourceBahamut(t.Context())
	if err != nil {
		t.Fatalf("SourceBahamut after invalid: %v", err)
	}
	if diff := cmp.Diff(want, gotAfterInvalid); diff != "" {
		t.Fatalf("非法更新不应改动已存配置 (-want +got):\n%s", diff)
	}

	// 5. Proxy 为空串时显式清空
	empty := ""
	if err := svc.UpdateSourceBahamut(t.Context(), settingssvc.UpdateSourceBahamutParams{
		RequestsPerSecond: want.RequestsPerSecond,
		Burst:             want.Burst,
		RequestTimeout:    want.RequestTimeout,
		Proxy:             &empty,
	}); err != nil {
		t.Fatalf("UpdateSourceBahamut(clear) = %v", err)
	}
	got, err = svc.SourceBahamut(t.Context())
	if err != nil {
		t.Fatalf("SourceBahamut(clear): %v", err)
	}
	if got.Proxy != "" {
		t.Errorf("清空后 Proxy = %q, want empty", got.Proxy)
	}
}
