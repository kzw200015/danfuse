package service_test

import (
	"errors"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/settings"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
)

func TestUpdateSourceBilibili(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := newBootstrappedSettings(t, pool)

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
	got := svc.Current().Sources.Bilibili
	want := settings.Bilibili{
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
	got = svc.Current().Sources.Bilibili
	want = settings.Bilibili{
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
	if diff := cmp.Diff(want, svc.Current().Sources.Bilibili); diff != "" {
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
	got = svc.Current().Sources.Bilibili
	if got.Sessdata != "" {
		t.Errorf("清空后 Sessdata = %q, want empty", got.Sessdata)
	}
}

func TestUpdateSourceBahamut(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := newBootstrappedSettings(t, pool)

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
	got := svc.Current().Sources.Bahamut
	want := settings.Bahamut{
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
	got = svc.Current().Sources.Bahamut
	want = settings.Bahamut{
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
	if diff := cmp.Diff(want, svc.Current().Sources.Bahamut); diff != "" {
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
	got = svc.Current().Sources.Bahamut
	if got.Proxy != "" {
		t.Errorf("清空后 Proxy = %q, want empty", got.Proxy)
	}
}

func TestUpdateSourceAnimeko(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := newBootstrappedSettings(t, pool)

	// 1. 写入新基地址（去首尾空白与末尾斜杠）、毫秒间隔与含账密代理
	const initialProxy = "socks5://aniuser:anipass@proxy.example.com:1080"
	proxyWithSpaces := "  " + initialProxy + "  "
	if err := svc.UpdateSourceAnimeko(t.Context(), settingssvc.UpdateSourceAnimekoParams{
		BaseURL:   "  https://mirror.animeko.org/api///  ",
		RateLimit: 350 * time.Millisecond,
		Proxy:     &proxyWithSpaces,
	}); err != nil {
		t.Fatalf("UpdateSourceAnimeko(set) = %v", err)
	}
	got := svc.Current().Sources.Animeko
	want := settings.Animeko{
		BaseURL:   "https://mirror.animeko.org/api",
		RateLimit: 350 * time.Millisecond,
		Proxy:     initialProxy,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("SourceAnimeko(set) (-want +got):\n%s", diff)
	}

	// 2. Proxy 为 nil 时保持原值
	if err := svc.UpdateSourceAnimeko(t.Context(), settingssvc.UpdateSourceAnimekoParams{
		BaseURL:   "http://127.0.0.1:9000",
		RateLimit: 500 * time.Millisecond,
		Proxy:     nil,
	}); err != nil {
		t.Fatalf("UpdateSourceAnimeko(keep) = %v", err)
	}
	got = svc.Current().Sources.Animeko
	want = settings.Animeko{
		BaseURL:   "http://127.0.0.1:9000",
		RateLimit: 500 * time.Millisecond,
		Proxy:     initialProxy,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("SourceAnimeko(keep) (-want +got):\n%s", diff)
	}

	// 3. 非法输入返回 400、不泄露代理账密且不改动已存配置
	invalidCases := []struct {
		name   string
		params settingssvc.UpdateSourceAnimekoParams
		secret string
	}{
		{
			name:   "空基地址",
			params: settingssvc.UpdateSourceAnimekoParams{BaseURL: "   ", RateLimit: 200 * time.Millisecond},
		},
		{
			name:   "基地址非 http(s)",
			params: settingssvc.UpdateSourceAnimekoParams{BaseURL: "ftp://api.animeko.org", RateLimit: 200 * time.Millisecond},
		},
		{
			name:   "基地址缺少主机",
			params: settingssvc.UpdateSourceAnimekoParams{BaseURL: "https://", RateLimit: 200 * time.Millisecond},
		},
		{
			name:   "基地址含查询参数",
			params: settingssvc.UpdateSourceAnimekoParams{BaseURL: "https://api.animeko.org?foo=1", RateLimit: 200 * time.Millisecond},
		},
		{
			name:   "基地址含空查询符",
			params: settingssvc.UpdateSourceAnimekoParams{BaseURL: "https://api.animeko.org?", RateLimit: 200 * time.Millisecond},
		},
		{
			name:   "基地址含片段",
			params: settingssvc.UpdateSourceAnimekoParams{BaseURL: "https://api.animeko.org#frag", RateLimit: 200 * time.Millisecond},
		},
		{
			name:   "最小间隔为 0",
			params: settingssvc.UpdateSourceAnimekoParams{BaseURL: "https://api.animeko.org", RateLimit: 0},
		},
		{
			name:   "最小间隔小于 1ms",
			params: settingssvc.UpdateSourceAnimekoParams{BaseURL: "https://api.animeko.org", RateLimit: 500 * time.Microsecond},
		},
		{
			name: "代理协议非法且含账密",
			params: settingssvc.UpdateSourceAnimekoParams{
				BaseURL:   "https://api.animeko.org",
				RateLimit: 200 * time.Millisecond,
				Proxy:     new("socks4://secretuser:secretpass@proxy.example.com:1080"),
			},
			secret: "secretpass",
		},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			err := svc.UpdateSourceAnimeko(t.Context(), tc.params)
			appErr, ok := errors.AsType[*apierr.Error](err)
			if !ok || appErr.HTTPStatus != http.StatusBadRequest {
				t.Fatalf("UpdateSourceAnimeko(%s) err = %v, want 400 apierr", tc.name, err)
			}
			if tc.secret != "" && strings.Contains(appErr.Error(), tc.secret) {
				t.Errorf("错误消息泄露了代理敏感值 %q：%s", tc.secret, appErr.Error())
			}
		})
	}
	if diff := cmp.Diff(want, svc.Current().Sources.Animeko); diff != "" {
		t.Fatalf("非法更新不应改动已存配置 (-want +got):\n%s", diff)
	}

	// 4. Proxy 为空串时显式清空
	empty := ""
	if err := svc.UpdateSourceAnimeko(t.Context(), settingssvc.UpdateSourceAnimekoParams{
		BaseURL:   want.BaseURL,
		RateLimit: want.RateLimit,
		Proxy:     &empty,
	}); err != nil {
		t.Fatalf("UpdateSourceAnimeko(clear) = %v", err)
	}
	got = svc.Current().Sources.Animeko
	if got.Proxy != "" {
		t.Errorf("清空后 Proxy = %q, want empty", got.Proxy)
	}
}

func TestUpdateSourceDandanplay(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := newBootstrappedSettings(t, pool)

	// 1. 首次写入 AppId、AppSecret、withRelated=false、自定义基地址、间隔与含账密代理
	const (
		initialID     = "dd-app-id-1"
		initialSecret = "dd-app-secret-1"
		initialProxy  = "http://dduser:ddpass@proxy.example.com:8080"
	)
	if err := svc.UpdateSourceDandanplay(t.Context(), settingssvc.UpdateSourceDandanplayParams{
		AppID:       new("  " + initialID + "  "),
		AppSecret:   new("  " + initialSecret + "  "),
		WithRelated: false,
		BaseURL:     " https://proxy.dandanplay.example/api/ ",
		RateLimit:   400 * time.Millisecond,
		Proxy:       new("  " + initialProxy + "  "),
	}); err != nil {
		t.Fatalf("UpdateSourceDandanplay(set) = %v", err)
	}
	got := svc.Current().Sources.Dandanplay
	want := settings.DandanplaySource{
		AppID:       initialID,
		AppSecret:   initialSecret,
		WithRelated: false,
		BaseURL:     "https://proxy.dandanplay.example/api",
		RateLimit:   400 * time.Millisecond,
		Proxy:       initialProxy,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("SourceDandanplay(set) (-want +got):\n%s", diff)
	}

	// 2. AppID / AppSecret / Proxy 均为 nil 时全部保持原值，仅更新非敏感字段
	if err := svc.UpdateSourceDandanplay(t.Context(), settingssvc.UpdateSourceDandanplayParams{
		AppID:       nil,
		AppSecret:   nil,
		WithRelated: true,
		BaseURL:     "https://api.dandanplay.net",
		RateLimit:   250 * time.Millisecond,
		Proxy:       nil,
	}); err != nil {
		t.Fatalf("UpdateSourceDandanplay(keep) = %v", err)
	}
	got = svc.Current().Sources.Dandanplay
	want = settings.DandanplaySource{
		AppID:       initialID,
		AppSecret:   initialSecret,
		WithRelated: true,
		BaseURL:     "https://api.dandanplay.net",
		RateLimit:   250 * time.Millisecond,
		Proxy:       initialProxy,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("SourceDandanplay(keep) (-want +got):\n%s", diff)
	}

	// 3. 单独修改 AppSecret 时保留 AppID 与 Proxy
	if err := svc.UpdateSourceDandanplay(t.Context(), settingssvc.UpdateSourceDandanplayParams{
		AppSecret:   new("dd-app-secret-2"),
		WithRelated: want.WithRelated,
		BaseURL:     want.BaseURL,
		RateLimit:   want.RateLimit,
	}); err != nil {
		t.Fatalf("UpdateSourceDandanplay(update secret only) = %v", err)
	}
	want.AppSecret = "dd-app-secret-2"
	if diff := cmp.Diff(want, svc.Current().Sources.Dandanplay); diff != "" {
		t.Fatalf("SourceDandanplay(secret only) (-want +got):\n%s", diff)
	}

	// 4. 非法输入返回 400、不泄露代理账密且不改动已存配置
	invalidCases := []struct {
		name   string
		params settingssvc.UpdateSourceDandanplayParams
		secret string
	}{
		{
			name:   "空基地址",
			params: settingssvc.UpdateSourceDandanplayParams{BaseURL: "", RateLimit: 200 * time.Millisecond},
		},
		{
			name:   "基地址含查询串",
			params: settingssvc.UpdateSourceDandanplayParams{BaseURL: "https://api.dandanplay.net?k=v", RateLimit: 200 * time.Millisecond},
		},
		{
			name:   "基地址含片段",
			params: settingssvc.UpdateSourceDandanplayParams{BaseURL: "https://api.dandanplay.net#x", RateLimit: 200 * time.Millisecond},
		},
		{
			name:   "基地址非法协议",
			params: settingssvc.UpdateSourceDandanplayParams{BaseURL: "ws://api.dandanplay.net", RateLimit: 200 * time.Millisecond},
		},
		{
			name:   "最小间隔为 0",
			params: settingssvc.UpdateSourceDandanplayParams{BaseURL: "https://api.dandanplay.net", RateLimit: 0},
		},
		{
			name:   "最小间隔小于 1ms",
			params: settingssvc.UpdateSourceDandanplayParams{BaseURL: "https://api.dandanplay.net", RateLimit: 999 * time.Microsecond},
		},
		{
			name: "代理协议非法且含账密",
			params: settingssvc.UpdateSourceDandanplayParams{
				BaseURL:   "https://api.dandanplay.net",
				RateLimit: 200 * time.Millisecond,
				Proxy:     new("ftp://secretuser:secretpass@dd-proxy.example.com:21"),
			},
			secret: "secretpass",
		},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			err := svc.UpdateSourceDandanplay(t.Context(), tc.params)
			appErr, ok := errors.AsType[*apierr.Error](err)
			if !ok || appErr.HTTPStatus != http.StatusBadRequest {
				t.Fatalf("UpdateSourceDandanplay(%s) err = %v, want 400 apierr", tc.name, err)
			}
			if tc.secret != "" && strings.Contains(appErr.Error(), tc.secret) {
				t.Errorf("错误消息泄露了代理敏感值 %q：%s", tc.secret, appErr.Error())
			}
		})
	}
	if diff := cmp.Diff(want, svc.Current().Sources.Dandanplay); diff != "" {
		t.Fatalf("非法更新不应改动已存配置 (-want +got):\n%s", diff)
	}

	// 5. 分别用空串显式清空 AppID、AppSecret 与 Proxy
	if err := svc.UpdateSourceDandanplay(t.Context(), settingssvc.UpdateSourceDandanplayParams{
		AppID:       new(""),
		AppSecret:   new(""),
		WithRelated: false,
		BaseURL:     want.BaseURL,
		RateLimit:   want.RateLimit,
		Proxy:       new(""),
	}); err != nil {
		t.Fatalf("UpdateSourceDandanplay(clear) = %v", err)
	}
	got = svc.Current().Sources.Dandanplay
	if got.AppID != "" || got.AppSecret != "" || got.Proxy != "" || got.WithRelated {
		t.Errorf("清空后 got = %+v, want empty creds/proxy and withRelated=false", got)
	}
}
