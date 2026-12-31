package dandanplay

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/settings"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

func TestAdapterIdentityCapabilitiesAndDescribe(t *testing.T) {
	t.Parallel()
	a := testAdapter(t, nil)

	if a.ID() != "dandanplay" || a.Name() != "弹弹play" {
		t.Fatalf("ID/Name = (%q, %q), want (dandanplay, 弹弹play)", a.ID(), a.Name())
	}
	if _, ok := any(a).(source.EpisodeLinker); ok {
		t.Fatal("弹弹play 不应实现 EpisodeLinker")
	}

	d, err := a.Describe(source.Ref(`{"animeId":17617,"episodeId":176170001}`))
	if err != nil {
		t.Fatalf("Describe error = %v", err)
	}
	if d.URL != "" || d.Label != "弹弹play 176170001" {
		t.Errorf("Describe = %+v, want empty URL and label 弹弹play 176170001", d)
	}
	for _, bad := range []string{`{}`, `{"animeId":0,"episodeId":1}`, `{"animeId":1,"episodeId":0}`, `not-json`} {
		if _, err := a.Describe(source.Ref(bad)); err == nil {
			t.Errorf("Describe(%s) should error", bad)
		}
	}
}

func TestSignatureHeadersAndSubpathBaseURL(t *testing.T) {
	t.Parallel()
	fixedTime := time.Unix(1700000000, 0).UTC()
	tr := newFakeTransport(t, map[string][]fakeResponse{
		"/proxy/api/v2/search/anime?keyword=frieren": {jsonResp(loadFixture(t, "search-frieren.json"))},
	})
	a := tr.adapterWith(func(c *settings.DandanplaySource) {
		c.BaseURL = "https://dandan.example.com/proxy/"
		c.AppID = "my_app"
		c.AppSecret = "my_secret"
	})
	a.client.now = func() time.Time { return fixedTime }

	if _, err := a.SearchWorks(t.Context(), "frieren"); err != nil {
		t.Fatalf("SearchWorks error = %v", err)
	}

	req := tr.lastRequest()
	if got := req.Header.Get("X-AppId"); got != "my_app" {
		t.Errorf("X-AppId = %q, want my_app", got)
	}
	if got := req.Header.Get("X-Timestamp"); got != "1700000000" {
		t.Errorf("X-Timestamp = %q, want 1700000000", got)
	}
	// 签名输入不含 base_url 反代子路径与 query，仅用 API 路径 /api/v2/search/anime
	sum := sha256.Sum256([]byte("my_app1700000000/api/v2/search/animemy_secret"))
	wantSig := base64.StdEncoding.EncodeToString(sum[:])
	if got := req.Header.Get("X-Signature"); got != wantSig {
		t.Errorf("X-Signature = %q, want %q", got, wantSig)
	}
}

func TestMissingCredentialsFailFastWithoutNetwork(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name      string
		appID     string
		appSecret string
	}{
		{"都未配置", "", ""},
		{"缺少 AppSecret", "only-id", ""},
		{"缺少 AppId", "", "only-secret"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tr := newFakeTransport(t, nil)
			a := tr.adapterWith(func(c *settings.DandanplaySource) {
				c.AppID = tt.appID
				c.AppSecret = tt.appSecret
			})

			status := a.AuthStatus()
			if status == nil || status.Configured {
				t.Fatalf("AuthStatus = %+v, want Configured=false", status)
			}
			checked, err := a.CheckAuth(t.Context())
			if err != nil || checked == nil || checked.Configured {
				t.Fatalf("CheckAuth = (%+v, %v), want unconfigured without error", checked, err)
			}

			_, err = a.SearchWorks(t.Context(), "frieren")
			assertSourceErr(t, err, source.AuthRequired, "AppId")
			_, err = a.Fetch(t.Context(), ref{AnimeID: 17617, EpisodeID: 176170001}.encode())
			assertSourceErr(t, err, source.AuthRequired, "AppId")

			if tr.totalCalls() != 0 {
				t.Errorf("totalCalls = %d, want 0 when credentials missing", tr.totalCalls())
			}
		})
	}
}

func TestCheckAuthAndRuntime403HealthTracking(t *testing.T) {
	t.Parallel()

	t.Run("CheckAuth 200 置有效，403 置疑似失效，上游 500 不覆写既有状态", func(t *testing.T) {
		t.Parallel()
		tr := newFakeTransport(t, map[string][]fakeResponse{
			"/api/v2/search/adv/config": {
				jsonResp(loadFixture(t, "adv-config.json")),
				{Status: http.StatusInternalServerError},
				{Status: http.StatusInternalServerError},
				{Status: http.StatusInternalServerError},
				{Status: http.StatusInternalServerError},
				{Status: http.StatusForbidden},
			},
		})
		a := tr.adapter()

		s, err := a.CheckAuth(t.Context())
		if err != nil || s.Health != source.AuthHealthValid || s.CheckedAt == nil {
			t.Fatalf("CheckAuth(200) = (%+v, %v), want valid", s, err)
		}

		// 上游 500 重试耗尽返回错误，且不覆写已有的 valid 状态
		if _, err := a.CheckAuth(t.Context()); err == nil {
			t.Fatal("CheckAuth(500) should return error")
		}
		if cur := a.AuthStatus(); cur.Health != source.AuthHealthValid {
			t.Errorf("AuthStatus after 500 = %+v, want preserving valid", cur)
		}

		// 403 不重试并标记 invalid
		s, err = a.CheckAuth(t.Context())
		if err != nil || s.Health != source.AuthHealthInvalid {
			t.Fatalf("CheckAuth(403) = (%+v, %v), want invalid", s, err)
		}
		if cur := a.AuthStatus(); cur.Health != source.AuthHealthInvalid {
			t.Errorf("AuthStatus after 403 = %+v, want invalid", cur)
		}
	})

	t.Run("运行期 403 不重试并自动标记疑似失效，随后 CheckAuth 恢复有效", func(t *testing.T) {
		t.Parallel()
		tr := newFakeTransport(t, map[string][]fakeResponse{
			"/api/v2/bangumi/17617":     {{Status: http.StatusForbidden}},
			"/api/v2/search/adv/config": {jsonResp(loadFixture(t, "adv-config.json"))},
		})
		a := tr.adapter()

		_, err := a.Fetch(t.Context(), ref{AnimeID: 17617, EpisodeID: 176170001}.encode())
		assertSourceErr(t, err, source.AuthRequired, "")
		if got := tr.count("/api/v2/bangumi/17617"); got != 1 {
			t.Errorf("403 request count = %d, want 1 (no retry)", got)
		}
		if cur := a.AuthStatus(); cur.Health != source.AuthHealthInvalid || cur.CheckedAt == nil {
			t.Errorf("AuthStatus after runtime 403 = %+v, want invalid", cur)
		}

		s, err := a.CheckAuth(t.Context())
		if err != nil || s.Health != source.AuthHealthValid {
			t.Fatalf("CheckAuth recovery = (%+v, %v), want valid", s, err)
		}
	})

	t.Run("乱序慢请求 403 不会覆写较新 CheckAuth 的有效状态", func(t *testing.T) {
		t.Parallel()
		fetchStarted := make(chan struct{})
		releaseFetch := make(chan struct{})
		rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case "/api/v2/bangumi/17617":
				close(fetchStarted)
				<-releaseFetch
				return &http.Response{
					StatusCode: http.StatusForbidden,
					Status:     "403 Forbidden",
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(bytes.NewReader(nil)),
					Request:    req,
				}, nil
			case "/api/v2/search/adv/config":
				return &http.Response{
					StatusCode: http.StatusOK,
					Status:     "200 OK",
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(bytes.NewReader(loadFixture(t, "adv-config.json"))),
					Request:    req,
				}, nil
			default:
				t.Fatalf("unexpected path %s", req.URL.Path)
				return nil, nil
			}
		})
		a := testAdapter(t, nil)
		a.client.http.Transport = rt

		done := make(chan error, 1)
		go func() {
			_, err := a.Fetch(t.Context(), ref{AnimeID: 17617, EpisodeID: 176170001}.encode())
			done <- err
		}()
		<-fetchStarted

		// 较晚发起的 CheckAuth 先完成并标记 valid
		if s, err := a.CheckAuth(t.Context()); err != nil || s.Health != source.AuthHealthValid {
			t.Fatalf("CheckAuth = (%+v, %v), want valid", s, err)
		}

		// 较早发起的 Fetch 后返回 403，不应覆写 valid
		close(releaseFetch)
		assertSourceErr(t, <-done, source.AuthRequired, "")
		if cur := a.AuthStatus(); cur.Health != source.AuthHealthValid {
			t.Errorf("AuthStatus = %+v, want still valid after out-of-order 403", cur)
		}
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestFetchFixtureReplayAndWithRelated(t *testing.T) {
	t.Parallel()

	for _, withRelated := range []bool{true, false} {
		name := "withRelated=true"
		wantQuery := "/api/v2/comment/176170001?chConvert=0&withRelated=true"
		if !withRelated {
			name = "withRelated=false"
			wantQuery = "/api/v2/comment/176170001?chConvert=0&withRelated=false"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tr := newFakeTransport(t, map[string][]fakeResponse{
				"/api/v2/bangumi/17617": {jsonResp(loadFixture(t, "bangumi-17617.json"))},
				wantQuery:               {jsonResp(loadFixture(t, "comment-176170001.json"))},
			})
			a := tr.adapterWith(func(c *settings.DandanplaySource) {
				c.WithRelated = withRelated
			})

			fetched, err := a.Fetch(t.Context(), ref{AnimeID: 17617, EpisodeID: 176170001}.encode())
			if err != nil {
				t.Fatalf("Fetch error = %v", err)
			}
			if fetched.Title != "第1话 冒险结束" {
				t.Errorf("Title = %q, want 第1话 冒险结束", fetched.Title)
			}
			if fetched.Duration != nil {
				t.Errorf("Duration = %v, want nil", fetched.Duration)
			}
			if len(fetched.Danmaku) != 20 {
				t.Fatalf("len(Danmaku) = %d, want 20", len(fetched.Danmaku))
			}
			wantFirst := danmaku.Danmaku{
				Platform: danmaku.PlatformDandanplay,
				SourceID: danmaku.Fingerprint(2520, danmaku.ModeTop, 16777215, "弹幕1", 0),
				TimeMs:   2520,
				Mode:     danmaku.ModeTop,
				Color:    16777215,
				Text:     "弹幕1",
			}
			if diff := cmp.Diff(wantFirst, fetched.Danmaku[0]); diff != "" {
				t.Errorf("Danmaku[0] (-want +got):\n%s", diff)
			}
		})
	}
}

func TestFetchTitleFallbackAndDriftingCIDIdempotency(t *testing.T) {
	t.Parallel()
	bangumiJSON := []byte(`{
		"errorCode": 0, "success": true,
		"bangumi": {
			"animeId": 10, "animeTitle": "测试番", "isOnAir": false,
			"episodes": [{"episodeId": 1001, "episodeTitle": "", "episodeNumber": "1"}]
		}
	}`)
	// 模拟两次拉取间隔 48 小时后弹弹play 第三方缓存刷新并整批重新分配 Snowflake cid
	tr := newFakeTransport(t, map[string][]fakeResponse{
		"/api/v2/bangumi/10": {jsonResp(bangumiJSON), jsonResp(bangumiJSON)},
		"/api/v2/comment/1001?chConvert=0&withRelated=true": {
			jsonResp([]byte(`{
				"count": 3,
				"comments": [
					{"cid": 1586393281083998233, "p": "3.00,1,16777215,64b66432", "m": "簽"},
					{"cid": 1586393281083998234, "p": "3.00,1,16777215,e553fab5", "m": "簽"},
					{"cid": 1578832654254328281, "p": "10.50,5,16711680,f86f803a", "m": "本站弹幕"}
				]
			}`)),
			jsonResp([]byte(`{
				"count": 3,
				"comments": [
					{"cid": 1587118999190503449, "p": "3.00,1,16777215,64b66432", "m": "簽"},
					{"cid": 1587118999190503450, "p": "3.00,1,16777215,e553fab5", "m": "簽"},
					{"cid": 1578832654254328281, "p": "10.50,5,16711680,f86f803a", "m": "本站弹幕"}
				]
			}`)),
		},
	})
	a := tr.adapter()
	epRef := ref{AnimeID: 10, EpisodeID: 1001}.encode()

	first, err := a.Fetch(t.Context(), epRef)
	if err != nil {
		t.Fatalf("first Fetch error = %v", err)
	}
	second, err := a.Fetch(t.Context(), epRef)
	if err != nil {
		t.Fatalf("second Fetch error = %v", err)
	}
	if first.Title != "第 1 集" {
		t.Errorf("Title fallback = %q, want 第 1 集", first.Title)
	}

	var fp danmaku.Fingerprinter
	want := []danmaku.Danmaku{
		{Platform: danmaku.PlatformDandanplay, SourceID: fp.Next(3000, danmaku.ModeScroll, 0xFFFFFF, "簽"), TimeMs: 3000, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "簽"},
		{Platform: danmaku.PlatformDandanplay, SourceID: fp.Next(3000, danmaku.ModeScroll, 0xFFFFFF, "簽"), TimeMs: 3000, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "簽"},
		{Platform: danmaku.PlatformDandanplay, SourceID: fp.Next(10500, danmaku.ModeTop, 0xFF0000, "本站弹幕"), TimeMs: 10500, Mode: danmaku.ModeTop, Color: 0xFF0000, Text: "本站弹幕"},
	}
	if diff := cmp.Diff(want, first.Danmaku); diff != "" {
		t.Errorf("first.Danmaku (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(first.Danmaku, second.Danmaku); diff != "" {
		t.Errorf("跨批次 cid 重分配后两次 Fetch 的弹幕应完全一致 (-first +second):\n%s", diff)
	}
}

func TestFetchErrorClassificationAndRetry(t *testing.T) {
	t.Parallel()

	t.Run("作品 errorCode=7 返回 NotFound 且不重试也不请求弹幕", func(t *testing.T) {
		t.Parallel()
		tr := newFakeTransport(t, map[string][]fakeResponse{
			"/api/v2/bangumi/999999999": {jsonResp(loadFixture(t, "bangumi-not-found.json"))},
		})
		a := tr.adapter()

		_, err := a.Fetch(t.Context(), ref{AnimeID: 999999999, EpisodeID: 1}.encode())
		assertSourceErr(t, err, source.NotFound, "弹弹play")
		if got := tr.count("/api/v2/bangumi/999999999"); got != 1 {
			t.Errorf("count = %d, want 1", got)
		}
	})

	t.Run("分集不在作品列表里返回 NotFound 且不请求弹幕", func(t *testing.T) {
		t.Parallel()
		tr := newFakeTransport(t, map[string][]fakeResponse{
			"/api/v2/bangumi/17617": {jsonResp(loadFixture(t, "bangumi-17617.json"))},
		})
		a := tr.adapter()

		_, err := a.Fetch(t.Context(), ref{AnimeID: 17617, EpisodeID: 999999}.encode())
		assertSourceErr(t, err, source.NotFound, "弹弹play")
		if tr.totalCalls() != 1 {
			t.Errorf("totalCalls = %d, want 1", tr.totalCalls())
		}
	})

	t.Run("429 重试后成功；连续 429 最终返回 RateLimited", func(t *testing.T) {
		t.Parallel()
		tr := newFakeTransport(t, map[string][]fakeResponse{
			"/api/v2/bangumi/17617": {
				{Status: http.StatusTooManyRequests},
				jsonResp(loadFixture(t, "bangumi-17617.json")),
			},
			"/api/v2/comment/176170001?chConvert=0&withRelated=true": {
				{Status: http.StatusTooManyRequests},
				{Status: http.StatusTooManyRequests},
				{Status: http.StatusTooManyRequests},
				{Status: http.StatusTooManyRequests},
			},
		})
		a := tr.adapter()

		_, err := a.Fetch(t.Context(), ref{AnimeID: 17617, EpisodeID: 176170001}.encode())
		assertSourceErr(t, err, source.RateLimited, "")
		if got := tr.count("/api/v2/bangumi/17617"); got != 2 {
			t.Errorf("bangumi retries = %d, want 2", got)
		}
		if got := tr.count("/api/v2/comment/176170001?chConvert=0&withRelated=true"); got != 4 {
			t.Errorf("comment attempts = %d, want 4", got)
		}
	})

	t.Run("网络错误与非法 JSON 归为 Upstream", func(t *testing.T) {
		t.Parallel()
		tr := newFakeTransport(t, map[string][]fakeResponse{
			"/api/v2/bangumi/1": {{Err: errors.New("connection reset")}},
			"/api/v2/bangumi/2": {jsonResp([]byte("{bad-json"))},
		})
		a := tr.adapter()

		_, err := a.Fetch(t.Context(), ref{AnimeID: 1, EpisodeID: 1}.encode())
		assertSourceErr(t, err, source.Upstream, "")
		_, err = a.Fetch(t.Context(), ref{AnimeID: 2, EpisodeID: 2}.encode())
		assertSourceErr(t, err, source.Upstream, "")
	})
}
