package service_test

import (
	"cmp"
	"encoding/base64"
	"net/http"
	"slices"
	"strconv"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/binding/service"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/infra/background"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// TestListDanmaku 按游标翻完一个绑定的全部弹幕：每页 200 条，按 (time_ms, platform, source_id) 升序，
// 不重不漏，最后一页没有游标；跳转时从那个时间开始翻；覆盖同时间多平台与字符串 source_id。
func TestListDanmaku(t *testing.T) {
	t.Parallel()
	const n = 401
	items := make([]danmaku.Danmaku, n)
	for i := range items {
		id := i + 1
		platform := danmaku.PlatformBilibili
		sourceID := strconv.Itoa(id)
		switch i % 3 {
		case 0:
			platform = danmaku.PlatformNone
			sourceID = "fp:" + strconv.Itoa(id)
		case 1:
			platform = danmaku.Platform("other")
			sourceID = "ext-" + strconv.Itoa(id)
		}
		items[i] = danmaku.Danmaku{
			Platform: platform,
			SourceID: sourceID,
			TimeMs:   int32((n - id) / 3 * 1000),
			Mode:     danmaku.ModeScroll,
			Color:    0xFFFFFF,
			Text:     "弹幕 " + sourceID,
		}
	}
	adapter := &fakeAdapter{sources: map[string]source.Fetched{"many": {Title: "很多弹幕", Duration: new(600), Danmaku: items}}}
	svc, _ := newBindingService(t, adapter, testenv.Logger(t))
	b, err := svc.Create(t.Context(), 1, "fake/many")
	if err != nil {
		t.Fatal(err)
	}
	if b.MaxTimeMs != 133_000 {
		t.Errorf("MaxTimeMs = %d, want 133000", b.MaxTimeMs)
	}

	slices.SortFunc(items, func(a, b danmaku.Danmaku) int {
		return cmp.Or(
			cmp.Compare(a.TimeMs, b.TimeMs),
			cmp.Compare(a.Platform, b.Platform),
			cmp.Compare(a.SourceID, b.SourceID),
		)
	})
	views := make([]service.DanmakuView, n)
	for i, d := range items {
		views[i] = service.DanmakuView{TimeMs: d.TimeMs, Mode: int16(d.Mode), Color: int32(d.Color), Text: d.Text}
	}

	got, sizes, cursors := listAllDanmaku(t, svc, b.ID, nil)
	if !slices.Equal(sizes, []int{200, 200, 1}) {
		t.Errorf("每页条数 = %v, want [200 200 1]", sizes)
	}
	if !slices.Equal(got, views) {
		t.Errorf("翻完的弹幕与按 (time_ms, platform, source_id) 排序的不一致：got %d 条", len(got))
	}
	for _, cur := range cursors {
		if _, err := base64.RawURLEncoding.Strict().DecodeString(cur); err != nil {
			t.Errorf("游标 %q 不是合法的无填充 RawURLEncoding base64：%v", cur, err)
		}
	}

	// 跳到 60 秒：从这个时间的第一条开始，翻页时照传
	from := int32(60_000)
	got, sizes, _ = listAllDanmaku(t, svc, b.ID, &from)
	start := slices.IndexFunc(views, func(v service.DanmakuView) bool { return v.TimeMs >= from })
	if !slices.Equal(sizes, []int{200, 21}) {
		t.Errorf("跳转后每页条数 = %v, want [200 21]", sizes)
	}
	if !slices.Equal(got, views[start:]) {
		t.Errorf("跳转后翻完的弹幕与 60 秒及以后的不一致：got %d 条", len(got))
	}
}

// listAllDanmaku 按游标翻完一个绑定的弹幕，返回全部弹幕、每页的条数以及非空游标。
func listAllDanmaku(t *testing.T, svc *service.Service, id int64, fromMs *int32) ([]service.DanmakuView, []int, []string) {
	t.Helper()
	var got []service.DanmakuView
	var sizes []int
	var cursors []string
	after := ""
	for {
		page, err := svc.ListDanmaku(t.Context(), id, fromMs, after, "")
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, page.Items...)
		sizes = append(sizes, len(page.Items))
		if page.Next == nil {
			return got, sizes, cursors
		}
		cursors = append(cursors, *page.Next)
		after = *page.Next
	}
}

func TestListDanmakuErrors(t *testing.T) {
	t.Parallel()
	svc, _ := newBindingService(t, &fakeAdapter{sources: map[string]source.Fetched{"s1": video}}, testenv.Logger(t))
	id := createS1(t, svc)

	_, err := svc.ListDanmaku(t.Context(), 99, nil, "", "")
	testutil.AssertAppError(t, err, http.StatusNotFound, "绑定不存在")

	// 过滤命中 0 条时：存在的绑定返回空页，不存在的绑定返回 404
	emptyPage, err := svc.ListDanmaku(t.Context(), id, nil, "", "根本不存在的关键字")
	if err != nil {
		t.Fatalf("空结果过滤报错：%v", err)
	}
	if len(emptyPage.Items) != 0 || emptyPage.Next != nil {
		t.Errorf("emptyPage = %+v, want 空页", emptyPage)
	}
	_, err = svc.ListDanmaku(t.Context(), 99, nil, "", "根本不存在的关键字")
	testutil.AssertAppError(t, err, http.StatusNotFound, "绑定不存在")

	b64 := base64.RawURLEncoding.EncodeToString
	invalidCursors := []string{
		"not-valid-base64!!!",
		base64.URLEncoding.EncodeToString([]byte(`{"t":0,"p":"","s":"1"}`)), // 带 = 填充
		b64([]byte(`{`)),                                // 非法 JSON
		b64([]byte(`{"t":0,"p":"","s":"1"}{}`)),         // 尾随 JSON
		b64([]byte(`{"t":0,"p":"","s":"1","extra":1}`)), // 未知字段
		b64([]byte(`{"t":0,"p":""}`)),                   // 缺失 s
		b64([]byte(`{"t":0,"s":"1"}`)),                  // 缺失 p
		b64([]byte(`{"p":"","s":"1"}`)),                 // 缺失 t
		b64([]byte(`{"t":null,"p":"","s":"1"}`)),        // null t
		b64([]byte(`{"t":0,"p":null,"s":"1"}`)),         // null p
		b64([]byte(`{"t":0,"p":"","s":null}`)),          // null s
		b64([]byte(`{"t":0,"p":"","s":""}`)),            // 空 s
		b64([]byte(`{"t":0,"p":"a\u0000b","s":"1"}`)),   // p 含 NUL 字节
		b64([]byte(`{"t":0,"p":"","s":"1\u00002"}`)),    // s 含 NUL 字节
		b64([]byte(`{"t":2147483648,"p":"","s":"1"}`)),  // 超出 int32
		"1_1", // 旧格式游标
	}
	for _, cursor := range invalidCursors {
		_, err := svc.ListDanmaku(t.Context(), id, nil, cursor, "")
		testutil.AssertAppError(t, err, http.StatusBadRequest, "游标不合法")
	}

	// t=0, p="" 是合法游标（从该位置之后继续，剩 SourceID "20", "30"）
	validZero := b64([]byte(`{"t":0,"p":"","s":"10"}`))
	page, err := svc.ListDanmaku(t.Context(), id, nil, validZero, "")
	if err != nil {
		t.Fatalf("合法游标 t=0, p=\"\" 报错：%v", err)
	}
	if len(page.Items) != 2 {
		t.Errorf("got %d items, want 2", len(page.Items))
	}
}

// newDanmakuService 新库里写入两集（testenv.SeedEpisodes）和 sql 里的绑定与弹幕，构造只注册空注册表的 binding.Service。
// EpisodeTracks 直接读取弹幕表上的 platform，不查源适配器注册表。
func newDanmakuService(t *testing.T, sql string) *service.Service {
	t.Helper()
	pool := dbtest.Pool(t)
	testenv.SeedEpisodes(t, pool)
	if _, err := pool.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
	bg := background.NewManager()
	t.Cleanup(bg.Shutdown)
	return service.NewService(pool, source.NewRegistry(), bg, testenv.Logger(t))
}

// TestEpisodeTracks 一集各绑定的弹幕，合并后就是弹弹 API 的 comment（屏蔽词由 danmaku 的测试覆盖）。
// 验证 EpisodeTracks 直接读取每条弹幕的 platform，即使适配器未注册也能正常读取。
func TestEpisodeTracks(t *testing.T) {
	t.Parallel()
	svc := newDanmakuService(t, `
		INSERT INTO bindings (episode_id, kind, title, offset_ms, danmaku_count) VALUES
			(1, 'remote', 'B 站投稿', 0, 3),             -- 绑定 1
			(1, 'remote', 'B 站番剧', 10000, 3),         -- 绑定 2：失效
			(1, 'remote', '没有注册的适配器', -2500, 2),  -- 绑定 3：未知适配器、无平台与字符串 ID
			(1, 'file', '弹幕文件', 0, 1);               -- 绑定 4
		INSERT INTO binding_remotes (binding_id, episode_id, kind, adapter, ref, duration, status, last_fetched_at, fetch_attempted_at) VALUES
			(1, 1, 'remote', 'bilibili', '{"aid": 1}', 1420, 'active', now(), now()),
			(2, 1, 'remote', 'bilibili', '{"epId": 2}', 1422, 'dead', now(), now()),
			(3, 1, 'remote', 'gone', '{"id": "local"}', NULL, 'active', now(), now());
		INSERT INTO file_sets DEFAULT VALUES;
		INSERT INTO file_set_files (file_set_id, name, sha256, size, content, uploaded_at)
			VALUES (1, '1.xml', sha256('<i></i>'::bytea), 7, '<i></i>'::bytea, now());
		INSERT INTO binding_file_sources (binding_id, kind, file_set_id) VALUES (4, 'file', 1);
		INSERT INTO danmaku (binding_id, platform, source_id, time_ms, mode, color, text) VALUES
			(1, 'bilibili', '101', 1000, 1, 16777215, '前排'),
			(1, 'bilibili', '102', 61000, 6, 15138834, '逆向'),
			(1, 'bilibili', '103', 120000, 4, 0, '底部'),
			(2, 'bilibili', '101', 1000, 1, 16777215, '前排'), -- (platform, source_id) 与绑定 1 相同；校正后相差 10 秒，只靠按 ID 去掉
			(2, 'bilibili', '201', 51500, 1, 0, '逆向'),       -- 校正后 61.5 秒，与绑定 1 相差 0.5 秒，按文本去掉
			(2, 'bilibili', '202', 300000, 5, 255, '失效绑定的弹幕'),
			(3, '', 'fp:early', 2000, 1, 0, '太早了'),        -- 2 - 2.5 = -0.5 秒
			(3, '', 'fp:local', 10000, 1, 0, '没有平台'),
			(4, '', '103', 200000, 1, 0, '弹幕文件里的');       -- source_id 与绑定 1 相同，但 platform 为空，不按 ID 去掉`)

	const bili = danmaku.PlatformBilibili
	tests := []struct {
		name      string
		episodeID int64
		want      []danmaku.Danmaku
	}{
		{
			"多个绑定按 offset 校正、跨源去重后按时间合并；失效绑定的弹幕照常输出，不依赖适配器注册表", 1, []danmaku.Danmaku{
				{TimeMs: 1000, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "前排", SourceID: "101", Platform: bili},
				{TimeMs: 7500, Mode: danmaku.ModeScroll, Text: "没有平台", SourceID: "fp:local", Platform: danmaku.PlatformNone},
				{TimeMs: 61000, Mode: danmaku.ModeReverse, Color: 0xE70012, Text: "逆向", SourceID: "102", Platform: bili},
				{TimeMs: 120000, Mode: danmaku.ModeBottom, Text: "底部", SourceID: "103", Platform: bili},
				{TimeMs: 200000, Mode: danmaku.ModeScroll, Text: "弹幕文件里的", SourceID: "103", Platform: danmaku.PlatformNone},
				{TimeMs: 310000, Mode: danmaku.ModeTop, Color: 0xFF, Text: "失效绑定的弹幕", SourceID: "202", Platform: bili},
			},
		},
		{"没有绑定", 2, nil},
		{"集不存在", 99, nil},
	}
	for _, tt := range tests {
		tracks, err := svc.EpisodeTracks(t.Context(), tt.episodeID)
		if err != nil {
			t.Fatalf("%s：EpisodeTracks(%d): %v", tt.name, tt.episodeID, err)
		}
		if got := danmaku.Merge(tracks, danmaku.Blocklist{}); !slices.Equal(got, tt.want) {
			t.Errorf("%s：合并 EpisodeTracks(%d) = %+v\nwant %+v", tt.name, tt.episodeID, got, tt.want)
		}
	}
}
