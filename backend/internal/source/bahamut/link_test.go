package bahamut

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

func testAdapter(t *testing.T, proxy string) *Adapter {
	t.Helper()
	cfg := config.Defaults().Sources.Bahamut
	cfg.Proxy = proxy
	a := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.client.retryDelay = 0
	return a
}

func assertSourceErr(t *testing.T, err error, kind source.Kind, wantMsg string) {
	t.Helper()
	srcErr, ok := errors.AsType[*source.Error](err)
	if !ok {
		t.Fatalf("err = %v, want *source.Error", err)
	}
	if srcErr.Kind != kind {
		t.Errorf("err.Kind = %v, want %v (msg=%q, err=%v)", srcErr.Kind, kind, srcErr.Message, srcErr.Err)
	}
	if wantMsg != "" && !strings.Contains(srcErr.Message, wantMsg) {
		t.Errorf("err.Message = %q, want containing %q", srcErr.Message, wantMsg)
	}
}

func TestAdapterMetadataAndRegistry(t *testing.T) {
	a := testAdapter(t, "")
	if a.ID() != "bahamut" {
		t.Errorf("ID() = %q, want bahamut", a.ID())
	}
	if a.Name() != "动画疯" {
		t.Errorf("Name() = %q, want 动画疯", a.Name())
	}
	descs := source.NewRegistry(a).Descriptors()
	if len(descs) != 1 {
		t.Fatalf("len(Descriptors) = %d, want 1", len(descs))
	}
	d := descs[0]
	if !d.Capabilities.Link || !d.Capabilities.CollectionLink {
		t.Errorf("capabilities = %+v, want link & collectionLink true", d.Capabilities)
	}
	if d.Auth != nil {
		t.Errorf("Auth = %+v, want nil (no login required)", d.Auth)
	}
}

func TestParseLinkAndDescribe(t *testing.T) {
	a := testAdapter(t, "")
	reg := source.NewRegistry(a)

	valid := []struct {
		name      string
		link      string
		wantRef   string
		wantURL   string
		wantLabel string
	}{
		{
			name:      "标准单集链接",
			link:      "https://ani.gamer.com.tw/animeVideo.php?sn=36632",
			wantRef:   `{"videoSn":36632}`,
			wantURL:   "https://ani.gamer.com.tw/animeVideo.php?sn=36632",
			wantLabel: "动画疯 sn36632",
		},
		{
			name:      "http、大写域名、附带参数与空白",
			link:      "  http://ANI.GAMER.COM.TW/animeVideo.php?foo=1&sn=35384#top  ",
			wantRef:   `{"videoSn":35384}`,
			wantURL:   "https://ani.gamer.com.tw/animeVideo.php?sn=35384",
			wantLabel: "动画疯 sn35384",
		},
		{
			name:      "省略协议",
			link:      "ani.gamer.com.tw/animeVideo.php?sn=29686",
			wantRef:   `{"videoSn":29686}`,
			wantURL:   "https://ani.gamer.com.tw/animeVideo.php?sn=29686",
			wantLabel: "动画疯 sn29686",
		},
	}
	for _, tt := range valid {
		t.Run(tt.name, func(t *testing.T) {
			gotAdapter, gotRef, err := reg.ParseLink(t.Context(), tt.link)
			if err != nil {
				t.Fatalf("ParseLink(%q) err = %v", tt.link, err)
			}
			if gotAdapter != a {
				t.Errorf("adapter mismatch")
			}
			if got := source.CanonicalRef(gotRef); got != tt.wantRef {
				t.Errorf("ref = %s, want %s", got, tt.wantRef)
			}
			disp, err := a.Describe(gotRef)
			if err != nil {
				t.Fatalf("Describe() err = %v", err)
			}
			if disp.URL != tt.wantURL || disp.Label != tt.wantLabel {
				t.Errorf("Describe() = %+v, want {URL:%q Label:%q}", disp, tt.wantURL, tt.wantLabel)
			}
		})
	}

	invalid := []struct {
		name    string
		link    string
		wantMsg string
	}{
		{"作品页链接提示去季面板", "https://ani.gamer.com.tw/animeRef.php?sn=113448", "季面板"},
		{"缺少 sn", "https://ani.gamer.com.tw/animeVideo.php", "动画疯"},
		{"sn 非数字", "https://ani.gamer.com.tw/animeVideo.php?sn=abc", "动画疯"},
		{"sn 为 0", "https://ani.gamer.com.tw/animeVideo.php?sn=0", "动画疯"},
		{"sn 为负数", "https://ani.gamer.com.tw/animeVideo.php?sn=-1", "动画疯"},
		{"不支持的动画疯页面", "https://ani.gamer.com.tw/search.php?keyword=abc", "动画疯"},
		{"其他站点无法识别", "https://www.bilibili.com/video/BV1GJ411x7h7", "无法识别的链接"},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := reg.ParseLink(t.Context(), tt.link)
			assertSourceErr(t, err, source.InvalidLink, tt.wantMsg)
		})
	}
}

func TestClientProxyConfiguration(t *testing.T) {
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://api.gamer.com.tw/anime/v1/video.php?videoSn=36632", nil)

	t.Run("配置独立 socks5 代理", func(t *testing.T) {
		a := testAdapter(t, "socks5://127.0.0.1:1080")
		tr, ok := a.client.http.Transport.(*http.Transport)
		if !ok || tr.Proxy == nil {
			t.Fatalf("expected *http.Transport with Proxy configured")
		}
		u, err := tr.Proxy(req)
		if err != nil {
			t.Fatalf("Proxy() err = %v", err)
		}
		want, _ := url.Parse("socks5://127.0.0.1:1080")
		if u == nil || u.String() != want.String() {
			t.Errorf("Proxy() = %v, want %v", u, want)
		}
	})

	t.Run("未配置独立代理时沿用环境变量", func(t *testing.T) {
		t.Setenv("HTTPS_PROXY", "http://127.0.0.1:7890")
		a := testAdapter(t, "")
		tr, ok := a.client.http.Transport.(*http.Transport)
		if !ok || tr.Proxy == nil {
			t.Fatalf("expected *http.Transport with Proxy configured")
		}
		u, err := tr.Proxy(req)
		if err != nil {
			t.Fatalf("Proxy() err = %v", err)
		}
		if u == nil || u.String() != "http://127.0.0.1:7890" {
			t.Errorf("Proxy() = %v, want http://127.0.0.1:7890", u)
		}
	})
}
