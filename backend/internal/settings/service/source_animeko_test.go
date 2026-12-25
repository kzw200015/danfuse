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

func TestUpdateSourceAnimeko(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := settingssvc.NewService(pool, testenv.Logger(t))
	defaults := config.Defaults()
	if err := svc.Bootstrap(t.Context(), &defaults); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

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
	got, err := svc.SourceAnimeko(t.Context())
	if err != nil {
		t.Fatalf("SourceAnimeko: %v", err)
	}
	want := config.Animeko{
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
	got, err = svc.SourceAnimeko(t.Context())
	if err != nil {
		t.Fatalf("SourceAnimeko(keep): %v", err)
	}
	want = config.Animeko{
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
	gotAfterInvalid, err := svc.SourceAnimeko(t.Context())
	if err != nil {
		t.Fatalf("SourceAnimeko after invalid: %v", err)
	}
	if diff := cmp.Diff(want, gotAfterInvalid); diff != "" {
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
	got, err = svc.SourceAnimeko(t.Context())
	if err != nil {
		t.Fatalf("SourceAnimeko(clear): %v", err)
	}
	if got.Proxy != "" {
		t.Errorf("清空后 Proxy = %q, want empty", got.Proxy)
	}
}
