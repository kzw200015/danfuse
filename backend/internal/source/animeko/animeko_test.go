package animeko

import (
	"net/http"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

func TestFetchMapsDanmakuAndMetadata(t *testing.T) {
	t.Parallel()

	epBody := []byte(`{
		"episodeId": 1227087,
		"subjectId": 400602,
		"sort": "1",
		"ep": "1",
		"type": "MAIN",
		"name": "冒険の終わり",
		"nameCn": "冒险结束",
		"duration": "00:26:00"
	}`)
	dmBody := []byte(`{
		"status": "READY",
		"items": [
			{"id": " 07eae9c6-c2a1-458a-b31f-af08f3010d23 ", "playTime": 213992, "location": "NORMAL", "color": -1, "text": "白色弹幕", "quality": 0},
			{"id": "top-uuid-1", "playTime": 1000, "location": "TOP", "color": 16711680, "text": "顶部\u0000清洗", "quality": 1},
			{"id": "bot-uuid-2", "playTime": 2000, "location": "BOTTOM", "color": -2135228416, "text": "底部ARGB", "quality": 2},
			{"id": "", "playTime": 3000, "location": "NORMAL", "color": 255, "text": "无UUID走指纹", "quality": 1},
			{"id": "bad-neg-time", "playTime": -1, "location": "NORMAL", "color": -1, "text": "负时间丢弃", "quality": 1},
			{"id": "bad-overflow-time", "playTime": 2147483648, "location": "NORMAL", "color": -1, "text": "溢出丢弃", "quality": 1},
			{"id": "bad-loc", "playTime": 4000, "location": "UNKNOWN", "color": -1, "text": "未知位置丢弃", "quality": 1},
			{"id": "bad-empty", "playTime": 5000, "location": "NORMAL", "color": -1, "text": " \u0000\t\n ", "quality": 1}
		]
	}`)

	ft := newFakeTransport(t, map[string][]fakeResponse{
		"/v2/episodes/1227087":             {jsonResp(epBody)},
		"/v2/danmaku/episodes/1227087/ani": {jsonResp(dmBody)},
	})

	fetched, err := ft.adapter().Fetch(t.Context(), source.Ref(`{"episodeId":1227087}`))
	if err != nil {
		t.Fatalf("Fetch error = %v", err)
	}
	if fetched.Title != "冒险结束" {
		t.Errorf("Title = %q, want 冒险结束", fetched.Title)
	}
	if fetched.Duration == nil || *fetched.Duration != 26*60 {
		t.Errorf("Duration = %v, want 1560", fetched.Duration)
	}

	var fp danmaku.Fingerprinter
	wantFP := fp.Next(3000, danmaku.ModeScroll, 255, "无UUID走指纹")
	wantItems := []danmaku.Danmaku{
		{Platform: danmaku.PlatformAnimeko, SourceID: "07eae9c6-c2a1-458a-b31f-af08f3010d23", TimeMs: 213992, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "白色弹幕"},
		{Platform: danmaku.PlatformAnimeko, SourceID: "top-uuid-1", TimeMs: 1000, Mode: danmaku.ModeTop, Color: 0xFF0000, Text: "顶部清洗"},
		// -2135228416 == int32(0x80BB0000), 低 24 位 == 0xBB0000
		{Platform: danmaku.PlatformAnimeko, SourceID: "bot-uuid-2", TimeMs: 2000, Mode: danmaku.ModeBottom, Color: 0xBB0000, Text: "底部ARGB"},
		{Platform: danmaku.PlatformAnimeko, SourceID: wantFP, TimeMs: 3000, Mode: danmaku.ModeScroll, Color: 255, Text: "无UUID走指纹"},
	}
	if diff := cmp.Diff(wantItems, fetched.Danmaku); diff != "" {
		t.Errorf("Danmaku (-want +got):\n%s", diff)
	}
}

func TestFetchTitleFallbackAndDurationParsing(t *testing.T) {
	t.Parallel()

	emptyDM := jsonResp([]byte(`{"status":"READY","items":[]}`))
	tests := []struct {
		name         string
		epJSON       string
		wantTitle    string
		wantDuration *int
	}{
		{
			name:         "中文名优先与 MM:SS 时长",
			epJSON:       `{"episodeId":10,"sort":"1","name":"原名","nameCn":"中文名","duration":"30:15"}`,
			wantTitle:    "中文名",
			wantDuration: new(30*60 + 15),
		},
		{
			name:         "无中文名回退原名与超 24 小时 HH:MM:SS",
			epJSON:       `{"episodeId":10,"sort":"1","name":"冒険の終わり","nameCn":" ","duration":"25:01:02"}`,
			wantTitle:    "冒険の終わり",
			wantDuration: new(25*3600 + 62),
		},
		{
			name:         "无标题回退第 sort 话与零时长为 nil",
			epJSON:       `{"episodeId":10,"sort":"12.5","name":"","nameCn":"","duration":"00:00:00"}`,
			wantTitle:    "第 12.5 话",
			wantDuration: nil,
		},
		{
			name:         "全空回退 ep{id} 与非法时长为 nil",
			epJSON:       `{"episodeId":10,"sort":"","name":"","nameCn":"","duration":"00:99:00"}`,
			wantTitle:    "ep10",
			wantDuration: nil,
		},
		{
			name:         "负号与空字符串时长为 nil",
			epJSON:       `{"episodeId":10,"sort":"3","name":"","nameCn":"","duration":"-01:20"}`,
			wantTitle:    "第 3 话",
			wantDuration: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ft := newFakeTransport(t, map[string][]fakeResponse{
				"/v2/episodes/10":             {jsonResp([]byte(tt.epJSON))},
				"/v2/danmaku/episodes/10/ani": {emptyDM},
			})
			got, err := ft.adapter().Fetch(t.Context(), source.Ref(`{"episodeId":10}`))
			if err != nil {
				t.Fatalf("Fetch error = %v", err)
			}
			if got.Title != tt.wantTitle {
				t.Errorf("Title = %q, want %q", got.Title, tt.wantTitle)
			}
			if diff := cmp.Diff(tt.wantDuration, got.Duration); diff != "" {
				t.Errorf("Duration (-want +got):\n%s", diff)
			}
		})
	}
}

func TestFetchErrorClassificationAndRetry(t *testing.T) {
	t.Parallel()

	t.Run("仅元数据接口 404 返回 NotFound 且不重试也不请求弹幕接口", func(t *testing.T) {
		t.Parallel()
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/v2/episodes/999": {{Status: http.StatusNotFound, Body: []byte("Episode with id 999 not found")}},
		})
		_, err := ft.adapter().Fetch(t.Context(), source.Ref(`{"episodeId":999}`))
		assertSourceErr(t, err, source.NotFound, "")
		if got := ft.count("/v2/episodes/999"); got != 1 {
			t.Errorf("calls = %d, want 1 (NotFound 不应重试)", got)
		}
	})

	t.Run("弹幕接口 404 归为 Upstream 不误标失效", func(t *testing.T) {
		t.Parallel()
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/v2/episodes/12":             {jsonResp([]byte(`{"episodeId":12,"sort":"1","name":"ep1"}`))},
			"/v2/danmaku/episodes/12/ani": {{Status: http.StatusNotFound, Body: []byte("not found")}},
		})
		_, err := ft.adapter().Fetch(t.Context(), source.Ref(`{"episodeId":12}`))
		assertSourceErr(t, err, source.Upstream, "")
	})

	t.Run("弹幕接口 status 非 READY 归为 Upstream", func(t *testing.T) {
		t.Parallel()
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/v2/episodes/13":             {jsonResp([]byte(`{"episodeId":13,"sort":"1","name":"ep1"}`))},
			"/v2/danmaku/episodes/13/ani": {jsonResp([]byte(`{"status":"PROCESSING","items":[]}`))},
		})
		_, err := ft.adapter().Fetch(t.Context(), source.Ref(`{"episodeId":13}`))
		assertSourceErr(t, err, source.Upstream, "")
	})

	t.Run("429 限流重试后成功", func(t *testing.T) {
		t.Parallel()
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/v2/episodes/14": {
				{Status: http.StatusTooManyRequests, Body: []byte("too many requests")},
				jsonResp([]byte(`{"episodeId":14,"sort":"1","nameCn":"恢复成功"}`)),
			},
			"/v2/danmaku/episodes/14/ani": {jsonResp([]byte(`{"status":"READY","items":[]}`))},
		})
		got, err := ft.adapter().Fetch(t.Context(), source.Ref(`{"episodeId":14}`))
		if err != nil {
			t.Fatalf("Fetch error = %v", err)
		}
		if got.Title != "恢复成功" || ft.count("/v2/episodes/14") != 2 {
			t.Errorf("got=%q calls=%d", got.Title, ft.count("/v2/episodes/14"))
		}
	})

	t.Run("连续 429 最终返回 RateLimited", func(t *testing.T) {
		t.Parallel()
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/v2/episodes/15": {{Status: http.StatusTooManyRequests, Body: []byte("rate limited")}},
		})
		_, err := ft.adapter().Fetch(t.Context(), source.Ref(`{"episodeId":15}`))
		assertSourceErr(t, err, source.RateLimited, "")
		if ft.count("/v2/episodes/15") != 4 {
			t.Errorf("calls = %d, want 4 (1 次初始 + 3 次重试)", ft.count("/v2/episodes/15"))
		}
	})

	t.Run("支持自定义 base_url 含子路径", func(t *testing.T) {
		t.Parallel()
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/mirror/v2/episodes/16":             {jsonResp([]byte(`{"episodeId":16,"nameCn":"镜像标题"}`))},
			"/mirror/v2/danmaku/episodes/16/ani": {jsonResp([]byte(`{"status":"READY","items":[]}`))},
		})
		got, err := ft.adapterWithBaseURL("https://mirror.example.com/mirror/").Fetch(t.Context(), source.Ref(`{"episodeId":16}`))
		if err != nil {
			t.Fatalf("Fetch error = %v", err)
		}
		if got.Title != "镜像标题" {
			t.Errorf("Title = %q, want 镜像标题", got.Title)
		}
	})

	t.Run("网络错误或非法 JSON 归为 Upstream", func(t *testing.T) {
		t.Parallel()
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/v2/episodes/17": {jsonResp([]byte("<html>gateway error</html>"))},
		})
		_, err := ft.adapter().Fetch(t.Context(), source.Ref(`{"episodeId":17}`))
		assertSourceErr(t, err, source.Upstream, "Animeko")
	})
}

func TestFetchFixtureReplay(t *testing.T) {
	t.Parallel()
	ft := newFakeTransport(t, map[string][]fakeResponse{
		"/v2/episodes/1227087":             {jsonResp(loadFixture(t, "episode-1227087.json"))},
		"/v2/danmaku/episodes/1227087/ani": {jsonResp(loadFixture(t, "danmaku-1227087.json"))},
	})
	got, err := ft.adapter().Fetch(t.Context(), source.Ref(`{"episodeId":1227087}`))
	if err != nil {
		t.Fatalf("Fetch fixture error = %v", err)
	}
	if got.Title != "冒险结束" {
		t.Errorf("Title = %q, want 冒险结束", got.Title)
	}
	if got.Duration == nil || *got.Duration != 26*60 {
		t.Errorf("Duration = %v, want 1560", got.Duration)
	}
	if len(got.Danmaku) != 20 {
		t.Fatalf("len(Danmaku) = %d, want 20", len(got.Danmaku))
	}
	for i, d := range got.Danmaku {
		if d.Platform != danmaku.PlatformAnimeko || d.Color != 0xFFFFFF || d.SourceID == "" {
			t.Errorf("danmaku[%d] = %+v", i, d)
		}
	}
}

func TestTargetCodec(t *testing.T) {
	t.Parallel()
	a := newFakeTransport(t, nil).adapter()

	wantRef := source.Ref(`{"episodeId":1227087}`)
	gotTarget, err := a.EncodeTarget(wantRef)
	if err != nil {
		t.Fatalf("EncodeTarget error = %v", err)
	}
	if gotTarget != "1227087" {
		t.Errorf("EncodeTarget = %q, want 1227087", gotTarget)
	}
	gotRef, err := a.ResolveTarget(" 1227087 ")
	if err != nil {
		t.Fatalf("ResolveTarget error = %v", err)
	}
	if source.CanonicalRef(gotRef) != source.CanonicalRef(wantRef) {
		t.Errorf("ResolveTarget = %s, want %s", gotRef, wantRef)
	}
	if _, err := a.EncodeTarget(source.Ref(`{"episodeId":0}`)); err == nil {
		t.Errorf("EncodeTarget(invalid ref) = nil, want error")
	}
	for _, bad := range []string{"", "0", "-1", "+1", "ep123", "12:34"} {
		_, err := a.ResolveTarget(bad)
		assertSourceErr(t, err, source.InvalidLink, "Animeko")
	}
}
