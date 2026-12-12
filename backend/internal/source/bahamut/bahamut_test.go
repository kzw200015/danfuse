package bahamut

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

func TestFetchReplayFixture(t *testing.T) {
	ft := newFakeTransport(t, map[string][]fakeResponse{
		"/anime/v1/video.php?videoSn=36632":             {jsonResp(loadFixture(t, "video-36632.json"))},
		"/anime/v1/danmu.php?videoSn=36632&geo=TW%2CHK": {jsonResp(loadFixture(t, "danmu-36632.json"))},
	})
	a := ft.adapter()

	got, err := a.Fetch(t.Context(), ref{VideoSN: 36632}.encode())
	if err != nil {
		t.Fatalf("Fetch() err = %v", err)
	}
	if got.Title != "吉伊卡哇 第一、二季 [1]" {
		t.Errorf("Title = %q, want 吉伊卡哇 第一、二季 [1]", got.Title)
	}
	if got.Duration != nil {
		t.Errorf("Duration = %v, want nil", *got.Duration)
	}
	if len(got.Danmaku) != 20 {
		t.Fatalf("len(Danmaku) = %d, want 20", len(got.Danmaku))
	}
	first := got.Danmaku[0]
	if first.Platform != danmaku.PlatformBahamut {
		t.Errorf("first.Platform = %q, want %q", first.Platform, danmaku.PlatformBahamut)
	}
	if first.SourceID == "" || strings.HasPrefix(first.SourceID, "fp:") {
		t.Errorf("first.SourceID = %q, want native numeric sn", first.SourceID)
	}
	if first.Mode != danmaku.ModeScroll || first.Color != 0xFFFFFF || first.TimeMs != 0 {
		t.Errorf("first = %+v", first)
	}
}

func TestFetchFieldMappingAndFingerprintFallback(t *testing.T) {
	danmuJSON := []byte(`{"data":{"danmu":[
		{"sn":1001,"time":15,"position":0,"color":"#FF00AA","text":"滚动弹幕"},
		{"sn":1002,"time":20,"position":1,"color":"#00FF00","text":"顶部\u0000\u0008弹幕"},
		{"sn":0,"time":30,"position":2,"color":"0000ff","text":"无ID底部"},
		{"sn":0,"time":30,"position":2,"color":"0000ff","text":"无ID底部"},
		{"sn":1003,"time":40,"position":0,"color":"bad","text":"非法颜色回退白色"},
		{"sn":1004,"time":-5,"position":0,"color":"#FFFFFF","text":"负时间丢弃"},
		{"sn":1005,"time":50,"position":9,"color":"#FFFFFF","text":"未知模式丢弃"},
		{"sn":1006,"time":60,"position":0,"color":"#FFFFFF","text":" \u0000\u0001 "}
	]}}`)

	ft := newFakeTransport(t, map[string][]fakeResponse{
		"/anime/v1/video.php?videoSn=36632":             {jsonResp(loadFixture(t, "video-36632.json"))},
		"/anime/v1/danmu.php?videoSn=36632&geo=TW%2CHK": {jsonResp(danmuJSON)},
	})
	got, err := ft.adapter().Fetch(t.Context(), ref{VideoSN: 36632}.encode())
	if err != nil {
		t.Fatalf("Fetch() err = %v", err)
	}

	want := []danmaku.Danmaku{
		{Platform: danmaku.PlatformBahamut, SourceID: "1001", TimeMs: 1500, Mode: danmaku.ModeScroll, Color: 0xFF00AA, Text: "滚动弹幕"},
		{Platform: danmaku.PlatformBahamut, SourceID: "1002", TimeMs: 2000, Mode: danmaku.ModeTop, Color: 0x00FF00, Text: "顶部弹幕"},
		{
			Platform: danmaku.PlatformBahamut,
			SourceID: danmaku.Fingerprint(3000, danmaku.ModeBottom, 0x0000FF, "无ID底部", 0),
			TimeMs:   3000, Mode: danmaku.ModeBottom, Color: 0x0000FF, Text: "无ID底部",
		},
		{
			Platform: danmaku.PlatformBahamut,
			SourceID: danmaku.Fingerprint(3000, danmaku.ModeBottom, 0x0000FF, "无ID底部", 1),
			TimeMs:   3000, Mode: danmaku.ModeBottom, Color: 0x0000FF, Text: "无ID底部",
		},
		{Platform: danmaku.PlatformBahamut, SourceID: "1003", TimeMs: 4000, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "非法颜色回退白色"},
	}
	if diff := cmp.Diff(want, got.Danmaku); diff != "" {
		t.Errorf("Danmaku (-want +got):\n%s", diff)
	}
}

func TestFetchErrorClassificationAndRetries(t *testing.T) {
	const (
		videoURI = "/anime/v1/video.php?videoSn=36632"
		danmuURI = "/anime/v1/danmu.php?videoSn=36632&geo=TW%2CHK"
	)

	tests := []struct {
		name         string
		responses    map[string][]fakeResponse
		wantKind     source.Kind
		wantVideoTry int
		wantDanmuTry int
	}{
		{
			name: "元数据明确无此动画返回 NotFound 且不重试",
			responses: map[string][]fakeResponse{
				videoURI: {jsonResp(loadFixture(t, "video-not-found.json"))},
			},
			wantKind:     source.NotFound,
			wantVideoTry: 1,
		},
		{
			name: "弹幕接口即便返回无此动画文案也绝不归为 NotFound",
			responses: map[string][]fakeResponse{
				videoURI: {jsonResp(loadFixture(t, "video-36632.json"))},
				danmuURI: {jsonResp(loadFixture(t, "video-not-found.json"))},
			},
			wantKind:     source.Upstream,
			wantVideoTry: 1,
			wantDanmuTry: 4,
		},
		{
			name: "HTTP 403 Cloudflare 拦截页归为 Upstream 不误标失效",
			responses: map[string][]fakeResponse{
				videoURI: {{status: http.StatusForbidden, contentType: "text/html", body: []byte("<html>Just a moment...</html>")}},
			},
			wantKind:     source.Upstream,
			wantVideoTry: 4,
		},
		{
			name: "HTTP 200 非 JSON 页面归为 Upstream",
			responses: map[string][]fakeResponse{
				videoURI: {{status: http.StatusOK, contentType: "text/html", body: []byte("<html>challenge</html>")}},
			},
			wantKind:     source.Upstream,
			wantVideoTry: 4,
		},
		{
			name: "HTTP 429 归为 RateLimited 并重试",
			responses: map[string][]fakeResponse{
				videoURI: {{status: http.StatusTooManyRequests, body: []byte("rate limited")}},
			},
			wantKind:     source.RateLimited,
			wantVideoTry: 4,
		},
		{
			name: "地区限制业务错误归为 Upstream 不误标失效",
			responses: map[string][]fakeResponse{
				videoURI: {jsonResp([]byte(`{"error":{"code":0,"message":"很抱歉，無法於您的所在地區提供本服務！"}}`))},
			},
			wantKind:     source.Upstream,
			wantVideoTry: 4,
		},
		{
			name: "网络错误归为 Upstream",
			responses: map[string][]fakeResponse{
				videoURI: {{err: errors.New("connection reset")}},
			},
			wantKind:     source.Upstream,
			wantVideoTry: 4,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ft := newFakeTransport(t, tt.responses)
			_, err := ft.adapter().Fetch(t.Context(), ref{VideoSN: 36632}.encode())
			assertSourceErr(t, err, tt.wantKind, "")
			if got := ft.count(videoURI); got != tt.wantVideoTry {
				t.Errorf("video attempts = %d, want %d", got, tt.wantVideoTry)
			}
			if got := ft.count(danmuURI); got != tt.wantDanmuTry {
				t.Errorf("danmu attempts = %d, want %d", got, tt.wantDanmuTry)
			}
		})
	}
}
