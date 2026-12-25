package service_test

import (
	"errors"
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

func TestUpdateSourceDandanplay(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := settingssvc.NewService(pool, testenv.Logger(t))
	defaults := config.Defaults()
	if err := svc.Bootstrap(t.Context(), &defaults); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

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
	got, err := svc.SourceDandanplay(t.Context())
	if err != nil {
		t.Fatalf("SourceDandanplay: %v", err)
	}
	want := config.DandanplaySource{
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
	got, err = svc.SourceDandanplay(t.Context())
	if err != nil {
		t.Fatalf("SourceDandanplay(keep): %v", err)
	}
	want = config.DandanplaySource{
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
	got, err = svc.SourceDandanplay(t.Context())
	if err != nil {
		t.Fatalf("SourceDandanplay(secret only): %v", err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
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
	gotAfterInvalid, err := svc.SourceDandanplay(t.Context())
	if err != nil {
		t.Fatalf("SourceDandanplay after invalid: %v", err)
	}
	if diff := cmp.Diff(want, gotAfterInvalid); diff != "" {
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
	got, err = svc.SourceDandanplay(t.Context())
	if err != nil {
		t.Fatalf("SourceDandanplay(clear): %v", err)
	}
	if got.AppID != "" || got.AppSecret != "" || got.Proxy != "" || got.WithRelated {
		t.Errorf("清空后 got = %+v, want empty creds/proxy and withRelated=false", got)
	}
}
