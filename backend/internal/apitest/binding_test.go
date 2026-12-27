package apitest

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"testing"
	"testing/synctest"

	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/gokit/database/dbtest"
	"github.com/kzw200015/gokit/testutil"

	"github.com/kzw200015/danfuse/backend/internal/app"
	bindinghandler "github.com/kzw200015/danfuse/backend/internal/binding/handler"
	cataloghandler "github.com/kzw200015/danfuse/backend/internal/catalog/handler"
	dandanhandler "github.com/kzw200015/danfuse/backend/internal/dandan/handler"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding"
	seasonbindinghandler "github.com/kzw200015/danfuse/backend/internal/seasonbinding/handler"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestCreateBinding(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)
	seedCatalog(t, pool)
	srv := catalogServer(t, pool)

	// 201 和绑定：不含 ref 和 contentVersion
	_, _, data := call(t, srv, http.MethodPost, "/api/episodes/2/bindings/remote", `{"url": " fake/x "}`, http.StatusCreated)
	binding := decodeObject(t, data)
	popTime(t, binding, "lastFetchedAt") // 这次拉取的时间
	popTime(t, binding, "fetchAttemptedAt")
	testutil.AssertJSON(t, binding, `{
		"id": 5, "kind": "remote", "adapter": "fake", "sourceUrl": "https://fake.test/x", "sourceLabel": "假弹幕源 x",
		"title": "弹幕源 x", "duration": 1418, "offset": 0, "status": "active", "contentVersion": 1, "danmakuCount": 2, "maxTimeMs": 1500, "lastError": null, "seasonBindingId": null
	}`)

	assertAPIErrors(t, srv, []apiError{
		{http.MethodPost, "/api/episodes/2/bindings/remote", `{"url": "fake/x"}`, http.StatusConflict, "这一集已经绑定过这个弹幕源"},
		{http.MethodPost, "/api/episodes/2/bindings/remote", `{"url": "https://example.com/v/1"}`, http.StatusBadRequest, "无法识别的链接"},
		{http.MethodPost, "/api/episodes/2/bindings/remote", `{"url": "  "}`, http.StatusBadRequest, "请粘贴弹幕源的链接"},
		{http.MethodPost, "/api/episodes/2/bindings/remote", `{"url": `, http.StatusBadRequest, "请求参数错误"},
		{http.MethodPost, "/api/episodes/0/bindings/remote", `{"url": "fake/x"}`, http.StatusBadRequest, "集 ID 不合法"},
		{http.MethodPost, "/api/episodes/99/bindings/remote", `{"url": "fake/x"}`, http.StatusNotFound, "集不存在"},
		{http.MethodPost, "/api/episodes/2/bindings/remote", `{"url": "fake/gone"}`, http.StatusUnprocessableEntity, "视频不存在、已删除或不可见"},
		{http.MethodPost, "/api/episodes/2/bindings/remote", `{"url": "fake/down"}`, http.StatusBadGateway, "B 站接口异常"},
	})
}

// TestCreateBindingNullableDurationAndSourceURL 验证远端绑定允许 duration=null 与 sourceUrl=null。
func TestCreateBindingNullableDurationAndSourceURL(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)
	seedCatalog(t, pool)
	adapter := &testenv.FakeLinkAdapter{
		AdapterID: "nodur",
		Prefix:    "nodur/",
		EmptyURL:  true,
		Videos: map[string]source.Fetched{
			"x": {
				Title:    "无时长无网页源",
				Duration: nil,
				Danmaku: []danmaku.Danmaku{
					{Platform: "nodur", SourceID: "fp:abc", TimeMs: 500, Mode: danmaku.ModeScroll, Text: "测试"},
				},
			},
		},
	}
	env := testenv.NewWithPool(t, pool, adapter)
	srv := newServer(app.Handlers{Binding: bindinghandler.NewHandler(env.Bindings, testutil.Static(uploadLimits))}, nil)

	_, _, data := call(t, srv, http.MethodPost, "/api/episodes/2/bindings/remote", `{"url": "nodur/x"}`, http.StatusCreated)
	binding := decodeObject(t, data)
	popTime(t, binding, "lastFetchedAt")
	popTime(t, binding, "fetchAttemptedAt")
	testutil.AssertJSON(t, binding, `{
		"id": 5, "kind": "remote", "adapter": "nodur", "sourceUrl": null, "sourceLabel": "假弹幕源 x",
		"title": "无时长无网页源", "duration": null, "offset": 0, "status": "active", "contentVersion": 1, "danmakuCount": 1, "maxTimeMs": 500, "lastError": null, "seasonBindingId": null
	}`)
}

func TestCreateBindingFromTarget(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)
	seedCatalog(t, pool)
	searcher := &testenv.FakeSearcher{
		AdapterID:   "dandanplay",
		DisplayName: "弹弹play",
		Auth:        &source.AuthStatus{Configured: true},
		Videos: map[string]source.Fetched{
			"ep1": {
				Title:    "第1话 冒险的终点",
				Duration: nil,
				Danmaku: []danmaku.Danmaku{
					{Platform: danmaku.PlatformDandanplay, SourceID: "9001", TimeMs: 800, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "你好"},
				},
			},
		},
	}
	nonSearcher := &testenv.FakeLinkAdapter{
		AdapterID:   "animeko",
		DisplayName: "Animeko",
		Prefix:      "https://bgm.tv/ep/",
		EmptyURL:    true,
		Videos: map[string]source.Fetched{
			"ep1": {
				Title:    "正片",
				Duration: new(5400),
				Danmaku: []danmaku.Danmaku{
					{Platform: danmaku.PlatformAnimeko, SourceID: "a-1", TimeMs: 1000, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "Animeko 弹幕"},
				},
			},
		},
	}
	env := testenv.NewWithPool(t, pool, nonSearcher, searcher)
	srv := newServer(app.Handlers{Binding: bindinghandler.NewHandler(env.Bindings, testutil.Static(uploadLimits))}, nil)

	_, _, data := call(t, srv, http.MethodPost, "/api/episodes/2/bindings/remote", `{"adapter":"dandanplay","target":"ep:ep1"}`, http.StatusCreated)
	binding := decodeObject(t, data)
	popTime(t, binding, "lastFetchedAt")
	popTime(t, binding, "fetchAttemptedAt")
	testutil.AssertJSON(t, binding, `{
		"id": 5, "kind": "remote", "adapter": "dandanplay", "sourceUrl": null, "sourceLabel": "弹弹play ep1",
		"title": "第1话 冒险的终点", "duration": null, "offset": 0, "status": "active", "contentVersion": 1, "danmakuCount": 1, "maxTimeMs": 800, "lastError": null, "seasonBindingId": null
	}`)

	// 非搜索源（如 Animeko、B 站）同样支持经 {adapter, target} 创建普通绑定
	_, _, aniData := call(t, srv, http.MethodPost, "/api/episodes/2/bindings/remote", `{"adapter":"animeko","target":"ep:ep1"}`, http.StatusCreated)
	aniBinding := decodeObject(t, aniData)
	popTime(t, aniBinding, "lastFetchedAt")
	popTime(t, aniBinding, "fetchAttemptedAt")
	testutil.AssertJSON(t, aniBinding, `{
		"id": 6, "kind": "remote", "adapter": "animeko", "sourceUrl": null, "sourceLabel": "假弹幕源 ep1",
		"title": "正片", "duration": 5400, "offset": 0, "status": "active", "contentVersion": 1, "danmakuCount": 1, "maxTimeMs": 1000, "lastError": null, "seasonBindingId": null
	}`)

	assertAPIErrors(t, srv, []apiError{
		{http.MethodPost, "/api/episodes/2/bindings/remote", `{"adapter":"dandanplay","target":"ep:ep1"}`, http.StatusConflict, "这一集已经绑定过这个弹幕源"},
		{http.MethodPost, "/api/episodes/2/bindings/remote", `{"adapter":"animeko","target":"ep:ep1"}`, http.StatusConflict, "这一集已经绑定过这个弹幕源"},
		{http.MethodPost, "/api/episodes/2/bindings/remote", `{"url":"https://bgm.tv/ep/1","adapter":"dandanplay","target":"ep:ep1"}`, http.StatusBadRequest, "不能同时提供链接和目标弹幕源"},
		{http.MethodPost, "/api/episodes/2/bindings/remote", `{"adapter":"dandanplay"}`, http.StatusBadRequest, "请同时指定弹幕源和分集目标"},
		{http.MethodPost, "/api/episodes/2/bindings/remote", `{"target":"ep:ep1"}`, http.StatusBadRequest, "请同时指定弹幕源和分集目标"},
		{http.MethodPost, "/api/episodes/2/bindings/remote", `{}`, http.StatusBadRequest, "请粘贴弹幕源的链接"},
		{http.MethodPost, "/api/episodes/2/bindings/remote", `{"adapter":"dandanplay","target":"invalid"}`, http.StatusBadRequest, "无效的分集目标"},
		{http.MethodPost, "/api/episodes/2/bindings/remote", `{"adapter":"animeko","target":"invalid"}`, http.StatusBadRequest, "无效的分集目标"},
		{http.MethodPost, "/api/episodes/2/bindings/remote", `{"adapter":"missing","target":"ep:ep1"}`, http.StatusBadRequest, "找不到指定的弹幕源"},
	})
	testenv.AssertInvariants(t, pool)
}

func TestRefetchBinding(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)
	seedCatalog(t, pool)
	_, err := pool.Exec(t.Context(), `
		INSERT INTO bindings (episode_id, kind, title) VALUES
			(2, 'remote', '弹幕源 gone'), -- 绑定 5：弹幕源已不存在
			(2, 'remote', '弹幕源 down'); -- 绑定 6：拉取时接口异常
		INSERT INTO binding_remotes (binding_id, episode_id, kind, adapter, ref, duration, last_fetched_at, fetch_attempted_at)
		SELECT b.id, b.episode_id, 'remote', 'fake', v.ref, 1420, b.created_at, b.created_at
		FROM bindings b
		JOIN (VALUES
			(5::bigint, '{"name": "gone"}'::jsonb),
			(6::bigint, '{"name": "down"}'::jsonb)
		) AS v(id, ref) ON v.id = b.id;`)
	if err != nil {
		t.Fatal(err)
	}
	srv := catalogServer(t, pool)

	for _, tt := range []struct {
		target      string
		body        string
		wantAdded   string
		wantBinding string // 不含 lastFetchedAt
	}{
		// 没传 clear 时为重新拉取：绑定 1 已有原始 ID 为 1、2 的两条弹幕，没有新弹幕；偏移不变
		{"/api/bindings/1/refetch", `{}`, "0", `{
			"id": 1, "kind": "remote", "adapter": "fake", "sourceUrl": "https://fake.test/a", "sourceLabel": "假弹幕源 a",
			"title": "弹幕源 a", "duration": 1418, "offset": 1.5, "status": "active", "contentVersion": 0, "danmakuCount": 2, "maxTimeMs": 1500, "lastError": null, "seasonBindingId": null}`},
		// 失效的绑定 2 清空后重新拉取：新增条数为总条数，恢复正常
		{"/api/bindings/2/refetch", `{"clear": true}`, "2", `{
			"id": 2, "kind": "remote", "adapter": "fake", "sourceUrl": "https://fake.test/b", "sourceLabel": "假弹幕源 b",
			"title": "弹幕源 b", "duration": 1418, "offset": 0, "status": "active", "contentVersion": 1, "danmakuCount": 2, "maxTimeMs": 1500, "lastError": null, "seasonBindingId": null}`},
	} {
		_, _, data := call(t, srv, http.MethodPost, tt.target, tt.body, http.StatusOK)
		result := decodeObject(t, data)
		if got := string(result["added"]); got != tt.wantAdded || len(result) != 2 {
			t.Errorf("%s: result = %s, want added=%s with 2 fields", tt.target, data, tt.wantAdded)
		}
		binding := decodeObject(t, result["binding"])
		popTime(t, binding, "lastFetchedAt") // 这次拉取的时间
		popTime(t, binding, "fetchAttemptedAt")
		testutil.AssertJSON(t, binding, tt.wantBinding)
	}

	// 弹幕源不存在时标为失效、接口异常时状态不变，见 service 的 TestRefetchDeadAndRecover
	assertAPIErrors(t, srv, []apiError{
		{http.MethodPost, "/api/bindings/5/refetch", `{"clear": true}`, http.StatusUnprocessableEntity, "视频不存在、已删除或不可见"},
		{http.MethodPost, "/api/bindings/6/refetch", `{"clear": true}`, http.StatusBadGateway, "B 站接口异常"},
		{http.MethodPost, "/api/bindings/99/refetch", `{}`, http.StatusNotFound, "绑定不存在"},
		{http.MethodPost, "/api/bindings/0/refetch", `{}`, http.StatusBadRequest, "绑定 ID 不合法"},
		{http.MethodPost, "/api/bindings/1/refetch", `{"clear": "yes"}`, http.StatusBadRequest, "请求参数错误"},
	})
}

func TestUpdateBinding(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)
	seedCatalog(t, pool)
	srv := catalogServer(t, pool)

	_, _, data := call(t, srv, http.MethodPatch, "/api/bindings/1", `{"offset": -12.5}`, http.StatusOK)
	testutil.AssertJSON(t, data, `{
		"id": 1, "kind": "remote", "adapter": "fake", "sourceUrl": "https://fake.test/a", "sourceLabel": "假弹幕源 a",
		"title": "弹幕源 a", "duration": 1440, "offset": -12.5, "status": "active", "contentVersion": 0, "danmakuCount": 2, "maxTimeMs": 1500, "seasonBindingId": null,
		"lastFetchedAt": "2026-01-01T00:00:00Z", "fetchAttemptedAt": "2026-01-01T00:00:00Z", "lastError": null
	}`)
	// 上下限本身是合法的
	for _, offset := range []string{"86400", "-86400"} {
		_, _, data := call(t, srv, http.MethodPatch, "/api/bindings/1", `{"offset": `+offset+`}`, http.StatusOK)
		if got := string(decodeObject(t, data)["offset"]); got != offset {
			t.Errorf("offset = %s, want %s", got, offset)
		}
	}

	const invalidOffset = "偏移必须是 -86400 到 86400 之间的秒数"
	assertAPIErrors(t, srv, []apiError{
		{http.MethodPatch, "/api/bindings/1", `{"offset": 86400.5}`, http.StatusBadRequest, invalidOffset},
		{http.MethodPatch, "/api/bindings/1", `{"offset": -86401}`, http.StatusBadRequest, invalidOffset},
		{http.MethodPatch, "/api/bindings/1", `{}`, http.StatusBadRequest, "没有要修改的内容"},
		{http.MethodPatch, "/api/bindings/1", `{"offset": null}`, http.StatusBadRequest, "没有要修改的内容"},
		// JSON 写不出 NaN 和无穷大；超出 float64 范围的数解析失败
		{http.MethodPatch, "/api/bindings/1", `{"offset": 1e999}`, http.StatusBadRequest, "请求参数错误"},
		{http.MethodPatch, "/api/bindings/1", `{"offset": "1"}`, http.StatusBadRequest, "请求参数错误"},
		{http.MethodPatch, "/api/bindings/0", `{"offset": 1}`, http.StatusBadRequest, "绑定 ID 不合法"},
		{http.MethodPatch, "/api/bindings/99", `{"offset": 1}`, http.StatusNotFound, "绑定不存在"},
	})
}

func TestDeleteBinding(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)
	seedCatalog(t, pool)
	srv := catalogServer(t, pool)

	if code, _, data := call(t, srv, http.MethodDelete, "/api/bindings/1", "", http.StatusOK); code != 0 || string(data) != "null" {
		t.Errorf("code=%d data=%s, want 0 null", code, data)
	}
	// 它的弹幕一起删除，见 service 的 TestDeleteBinding
	assertAPIErrors(t, srv, []apiError{
		{http.MethodDelete, "/api/bindings/1", "", http.StatusNotFound, "绑定不存在"},
		{http.MethodDelete, "/api/bindings/0", "", http.StatusBadRequest, "绑定 ID 不合法"},
		{http.MethodDelete, "/api/bindings/abc", "", http.StatusBadRequest, "绑定 ID 不合法"},
	})
}

// TestListDanmakuPaginationAndCursorValidation 验证 GET /api/bindings/{id}/danmaku 的分页游标：
// 覆盖 platform/source_id 含下划线、Unicode 等特殊字符时的多页翻页不重不漏，以及非法游标严格返回 400。
func TestListDanmakuPaginationAndCursorValidation(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)
	seedCatalog(t, pool)
	_, err := pool.Exec(t.Context(), `
		INSERT INTO bindings (episode_id, kind, title, danmaku_count, max_time_ms)
		VALUES (2, 'remote', '多平台分页', 205, 5000); -- 绑定 5
		INSERT INTO binding_remotes (binding_id, episode_id, kind, adapter, ref, last_fetched_at, fetch_attempted_at)
		SELECT 5, 2, 'remote', 'fake', '{"name":"page"}'::jsonb, created_at, created_at FROM bindings WHERE id = 5;
		INSERT INTO danmaku (binding_id, platform, source_id, time_ms, mode, color, text)
		SELECT 5,
			CASE WHEN g % 2 = 0 THEN 'plat_特殊:1' ELSE 'bilibili' END,
			CASE WHEN g % 2 = 0 THEN '弹幕_' || g || '_a/b+c=?' ELSE 'fp:' || lpad(g::text, 3, '0') END,
			CASE WHEN g <= 200 THEN 1000 ELSE 5000 END,
			1, 16777215, '内容_' || g
		FROM generate_series(1, 205) g;`)
	if err != nil {
		t.Fatal(err)
	}
	srv := catalogServer(t, pool)

	type danmakuItem struct {
		TimeMs int32  `json:"timeMs"`
		Text   string `json:"text"`
	}
	type danmakuPage struct {
		Items []danmakuItem `json:"items"`
		Next  *string       `json:"next"`
	}

	var all []danmakuItem
	after := ""
	var pages int
	for {
		target := "/api/bindings/5/danmaku"
		if after != "" {
			target += "?after=" + url.QueryEscape(after)
		}
		_, _, data := call(t, srv, http.MethodGet, target, "", http.StatusOK)
		var page danmakuPage
		if err := json.Unmarshal(data, &page); err != nil {
			t.Fatal(err)
		}
		pages++
		all = append(all, page.Items...)
		if page.Next == nil {
			break
		}
		after = *page.Next
	}
	if pages != 2 || len(all) != 205 {
		t.Fatalf("pages=%d total=%d, want 2 pages and 205 items", pages, len(all))
	}
	if diff := cmp.Diff(danmakuItem{TimeMs: 5000, Text: "内容_201"}, all[200]); diff != "" {
		t.Errorf("page 2 first item (-want +got):\n%s", diff)
	}

	// fromMs 跳转结合分页
	_, _, data := call(t, srv, http.MethodGet, "/api/bindings/5/danmaku?fromMs=5000", "", http.StatusOK)
	var jumped danmakuPage
	if err := json.Unmarshal(data, &jumped); err != nil {
		t.Fatal(err)
	}
	if len(jumped.Items) != 5 || jumped.Next != nil {
		t.Errorf("fromMs=5000: len=%d next=%v, want 5 items and nil next", len(jumped.Items), jumped.Next)
	}

	// q 关键词检索
	_, _, searchData := call(t, srv, http.MethodGet, "/api/bindings/5/danmaku?q="+url.QueryEscape("内容_205"), "", http.StatusOK)
	var searched danmakuPage
	if err := json.Unmarshal(searchData, &searched); err != nil || len(searched.Items) != 1 || searched.Items[0].Text != "内容_205" {
		t.Errorf("?q=内容_205 got %s (%v)", searchData, err)
	}

	b64 := base64.RawURLEncoding.EncodeToString
	invalidCursors := []string{
		"1_1",
		"not-valid-base64!!!",
		base64.URLEncoding.EncodeToString([]byte(`{"t":0,"p":"","s":"1"}`)),
		b64([]byte(`{`)),
		b64([]byte(`{"t":0,"p":"","s":"1"}{}`)),
		b64([]byte(`{"t":0,"p":"","s":"1","extra":1}`)),
		b64([]byte(`{"t":0,"p":""}`)),
		b64([]byte(`{"t":0,"p":"","s":""}`)),
		b64([]byte(`{"t":0,"p":null,"s":"1"}`)),
	}
	var errCases []apiError
	for _, cur := range invalidCursors {
		errCases = append(errCases, apiError{
			method:      http.MethodGet,
			target:      "/api/bindings/5/danmaku?after=" + url.QueryEscape(cur),
			wantStatus:  http.StatusBadRequest,
			wantMessage: "游标不合法",
		})
	}
	errCases = append(errCases,
		apiError{http.MethodGet, "/api/bindings/5/danmaku?fromMs=abc", "", http.StatusBadRequest, "请求参数错误"},
		apiError{http.MethodGet, "/api/bindings/99/danmaku", "", http.StatusNotFound, "绑定不存在"},
	)
	assertAPIErrors(t, srv, errCases)
}

// TestBuiltBinding 季绑定建出的绑定：不能单独删除、追加文件（409，提示写明季绑定）；偏移照常能改；
// 建出的文件绑定的文件列表是条目的文件，没有加入时间。
func TestBuiltBinding(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)
	seedCatalog(t, pool)
	testenv.InsertCollectionSeasonBinding(t, pool, 1, "s", 1, 1) // 季绑定 1
	file := testenv.Snapshot1("01.xml")
	_, fileSetIDs := testenv.InsertFolderSeasonBinding(t, pool, 1, "星海旅人", 1, 1, testenv.FolderEntry{Label: "01", Files: []danmakufile.File{file}}) // 季绑定 2，条目 1
	_, err := pool.Exec(t.Context(), `
		WITH ins AS (
			INSERT INTO bindings (episode_id, kind, title, season_binding_id) VALUES
				(2, 'remote', '弹幕源 s1', 1), -- 绑定 5
				(2, 'file', '01', 2)           -- 绑定 6
			RETURNING id, episode_id, kind, created_at
		),
		ins_remote AS (
			INSERT INTO binding_remotes (binding_id, episode_id, kind, adapter, ref, duration, last_fetched_at, fetch_attempted_at)
			SELECT id, episode_id, 'remote', 'fake', '{"name": "s1"}'::jsonb, 1420, created_at, created_at
			FROM ins WHERE kind = 'remote'
		)
		INSERT INTO binding_file_sources (binding_id, kind, file_set_id)
		SELECT id, 'file', $1
		FROM ins WHERE kind = 'file';`, fileSetIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	srv := catalogServer(t, pool)

	_, _, data := call(t, srv, http.MethodPatch, "/api/bindings/5", `{"offset": 2}`, http.StatusOK)
	if got := decodeObject(t, data); string(got["offset"]) != "2" || string(got["seasonBindingId"]) != "1" {
		t.Errorf("改偏移之后 = %s", data)
	}
	_, _, data = call(t, srv, http.MethodGet, "/api/bindings/6/files", "", http.StatusOK)
	testutil.AssertJSON(t, data, fmt.Sprintf(`[{"id": 1, "name": "01.xml", "size": %d, "uploadedAt": null}]`, len(file.Data)))

	const collectionMessage = "这个绑定由季绑定「合集 s」建出，不能单独删除或追加文件；要改，去季面板编辑季绑定"
	const folderMessage = "这个绑定由季绑定「星海旅人」建出，不能单独删除或追加文件；要改，去季面板编辑季绑定"
	assertAPIErrors(t, srv, []apiError{
		{http.MethodDelete, "/api/bindings/5", "", http.StatusConflict, collectionMessage},
		{http.MethodDelete, "/api/bindings/6", "", http.StatusConflict, folderMessage},
	})
	if message, _ := upload(t, srv, "/api/bindings/6/files", []danmakufile.File{danmakuXML("02.xml", "9")}, http.StatusConflict); message != folderMessage {
		t.Errorf("追加文件：%q, want %q", message, folderMessage)
	}
}

// TestRefetchSeasonBindingAPI 验证 POST /api/season-bindings/{id}/refetch 的全部契约、
// 精准归属（含空槽位隔离其他季绑定与单集手动绑定）、增量与清空后重新拉取落库语义、
// 局部失败/失效容错、限流中止、跨领域 refetching 运行态、并发隔离与中途删除安全跳过。
func TestRefetchSeasonBindingAPI(t *testing.T) {
	t.Parallel()

	makeVideo := func(title string, ids ...string) source.Fetched {
		list := make([]danmaku.Danmaku, len(ids))
		for i, id := range ids {
			list[i] = danmaku.Danmaku{
				SourceID: id,
				TimeMs:   int32((i + 1) * 1000),
				Mode:     danmaku.ModeScroll,
				Color:    0xFFFFFF,
				Text:     "text-" + id,
			}
		}
		return source.Fetched{Title: title, Duration: new(1420), Danmaku: list}
	}

	insertSlot := func(t *testing.T, pool *pgxpool.Pool, episodeID int64, sbID *int64, adapter, name string, offsetMs int, dmIDs ...string) int64 {
		t.Helper()
		var bindingID int64
		err := pool.QueryRow(t.Context(), `
			WITH ins AS (
				INSERT INTO bindings (episode_id, season_binding_id, kind, title, offset_ms, danmaku_count, max_time_ms, content_version)
				VALUES ($1, $2, 'remote', $3, $4, $5, $6, 1)
				RETURNING id, episode_id, created_at
			),
			rem AS (
				INSERT INTO binding_remotes (binding_id, episode_id, kind, adapter, ref, duration, last_fetched_at, fetch_attempted_at)
				SELECT id, episode_id, 'remote', $7, $8::jsonb, 1420, created_at, created_at FROM ins
			)
			SELECT id FROM ins`,
			episodeID, sbID, "标题 "+name, offsetMs, len(dmIDs), len(dmIDs)*1000, adapter, fmt.Sprintf(`{"name":%q}`, name),
		).Scan(&bindingID)
		if err != nil {
			t.Fatalf("insert remote binding %s: %v", name, err)
		}
		for i, id := range dmIDs {
			if _, err := pool.Exec(t.Context(), `
				INSERT INTO danmaku (binding_id, platform, source_id, time_ms, mode, color, text)
				VALUES ($1, '', $2, $3, 1, 16777215, $4)`,
				bindingID, id, (i+1)*1000, "old-"+id); err != nil {
				t.Fatalf("insert danmaku %s: %v", id, err)
			}
		}
		return bindingID
	}

	readIDs := func(t *testing.T, pool *pgxpool.Pool, bindingID int64) []string {
		t.Helper()
		rows, err := pool.Query(t.Context(), `SELECT source_id FROM danmaku WHERE binding_id = $1 ORDER BY source_id`, bindingID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}

	t.Run("契约、范围隔离、增量与清空后重新拉取、局部失败与限流", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			src := &testenv.FakeCollector{
				Videos: map[string]source.Fetched{
					"a1":     makeVideo("A1", "10", "20"),
					"a2":     makeVideo("A2", "10", "20"),
					"a3":     makeVideo("A3", "10", "20"),
					"b1":     makeVideo("B1", "99"),
					"manual": makeVideo("M1", "99"),
				},
			}
			env := testenv.NewWithPool(t, pool, src)
			t.Cleanup(func() { testenv.AssertInvariants(t, pool) })
			testenv.SeedEpisodes(t, pool)
			// 追加第 3 集作为空槽位所在集
			var ep3 int64
			if err := pool.QueryRow(t.Context(), `INSERT INTO episodes (season_id, number, title, duration) VALUES (1, 3, '第三集', 1420) RETURNING id`).Scan(&ep3); err != nil {
				t.Fatal(err)
			}

			sbA := testenv.InsertCollectionSeasonBinding(t, pool, 1, "colA", 1, 1)
			sbEmpty := testenv.InsertCollectionSeasonBinding(t, pool, 1, "colEmpty", 1, 1)
			sbB := testenv.InsertCollectionSeasonBinding(t, pool, 1, "colB", 1, 1)
			sbFolder, _ := testenv.InsertFolderSeasonBinding(t, pool, 1, "dir", 1, 1, testenv.FolderEntry{
				Label: "01",
				Files: []danmakufile.File{danmakuXML("01.xml", "1")},
			})

			// sbA 建出 3 个绑定（含 ep3 的空槽位：collection_items 不含 ep3，但 binding 仍归属 sbA）
			bA1 := insertSlot(t, pool, 1, &sbA, "fake", "a1", 1500, "10")
			bA2 := insertSlot(t, pool, 2, &sbA, "fake", "a2", -500, "10")
			bA3 := insertSlot(t, pool, ep3, &sbA, "fake", "a3", 0, "10")
			// 同季另一季绑定 sbB 与单集手动绑定
			bB1 := insertSlot(t, pool, 1, &sbB, "fake", "b1", 0, "1")
			bManual := insertSlot(t, pool, 2, nil, "fake", "manual", 0, "1")

			srv := newServer(app.Handlers{
				Catalog:       cataloghandler.NewHandler(env.Catalog),
				SeasonBinding: seasonbindinghandler.NewHandler(env.SeasonBindings, testutil.Static(uploadLimits)),
				Binding:       bindinghandler.NewHandler(env.Bindings, testutil.Static(uploadLimits)),
			}, nil)

			// 1. 旧接口彻底下线返回 404
			call(t, srv, http.MethodPost, "/api/seasons/1/refetch", `{"scope":"all"}`, http.StatusNotFound)

			// 2. 非法参数、文件夹季绑定、不存在季绑定
			assertAPIErrors(t, srv, []apiError{
				{http.MethodPost, "/api/season-bindings/abc/refetch", `{}`, http.StatusBadRequest, "季绑定 ID 不合法"},
				{http.MethodPost, fmt.Sprintf("/api/season-bindings/%d/refetch", sbA), `{"scope":"invalid"}`, http.StatusBadRequest, "scope 只能为 all 或 dead"},
				{http.MethodPost, fmt.Sprintf("/api/season-bindings/%d/refetch", sbFolder), `{}`, http.StatusBadRequest, "文件夹的季绑定不能重新拉取"},
				{http.MethodPost, "/api/season-bindings/9999/refetch", `{}`, http.StatusNotFound, "季绑定不存在"},
			})

			// 3. 无符合条件绑定：返回 200 queued=0 running=false，不占租约
			_, _, data := call(t, srv, http.MethodPost, fmt.Sprintf("/api/season-bindings/%d/refetch", sbEmpty), `{}`, http.StatusOK)
			testutil.AssertJSON(t, data, `{"queued": 0, "running": false}`)
			_, _, data = call(t, srv, http.MethodPost, fmt.Sprintf("/api/season-bindings/%d/refetch", sbA), `{"scope":"dead"}`, http.StatusOK)
			testutil.AssertJSON(t, data, `{"queued": 0, "running": false}`)
			if leases := dbtest.QueryInt(t, pool, `SELECT count(*) FROM leases`); leases != 0 {
				t.Fatalf("无待拉取绑定不应占用租约，leases = %d", leases)
			}

			// 4. 增量重新拉取（{} 默认 scope=all, clear=false）：只覆盖 sbA 的 3 个绑定（含空槽位），只增不删
			before := len(src.FetchedNames())
			_, _, data = call(t, srv, http.MethodPost, fmt.Sprintf("/api/season-bindings/%d/refetch", sbA), `{}`, http.StatusAccepted)
			testutil.AssertJSON(t, data, `{"queued": 3, "running": true}`)
			synctest.Wait()

			if diff := cmp.Diff([]string{"a1", "a2", "a3"}, src.FetchedNames()[before:]); diff != "" {
				t.Errorf("增量重拉目标 (-want +got):\n%s", diff)
			}
			for _, id := range []int64{bA1, bA2, bA3} {
				if diff := cmp.Diff([]string{"10", "20"}, readIDs(t, pool, id)); diff != "" {
					t.Errorf("增量重拉绑定 %d 弹幕 (-want +got):\n%s", id, diff)
				}
			}
			// sbB 与手动绑定未受影响
			if diff := cmp.Diff([]string{"1"}, readIDs(t, pool, bB1)); diff != "" {
				t.Errorf("同季其他季绑定 bB1 不应被修改:\n%s", diff)
			}
			if diff := cmp.Diff([]string{"1"}, readIDs(t, pool, bManual)); diff != "" {
				t.Errorf("同季手动绑定 bManual 不应被修改:\n%s", diff)
			}

			// 5. 清空后重新拉取（clear=true）：a1 替换并递增版本且保留偏移，a2 NotFound 标失效且保留旧弹幕，a3 临时错误保留旧弹幕
			src.SetVideo("a1", makeVideo("A1 新版", "30", "40"))
			src.SetFetchErrs(map[string]error{
				"a2": &source.Error{Kind: source.NotFound, Message: "源已失效"},
				"a3": &source.Error{Kind: source.Upstream, Message: "上游超时"},
			})
			before = len(src.FetchedNames())
			_, _, data = call(t, srv, http.MethodPost, fmt.Sprintf("/api/season-bindings/%d/refetch", sbA), `{"scope":"all","clear":true}`, http.StatusAccepted)
			testutil.AssertJSON(t, data, `{"queued": 3, "running": true}`)
			synctest.Wait()

			if diff := cmp.Diff([]string{"a1", "a2", "a3"}, src.FetchedNames()[before:]); diff != "" {
				t.Errorf("清空后重新拉取遇局部失败应继续处理其余绑定 (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff([]string{"30", "40"}, readIDs(t, pool, bA1)); diff != "" {
				t.Errorf("a1 应被清空并替换为新弹幕 (-want +got):\n%s", diff)
			}
			var offsetMs, version int
			if err := pool.QueryRow(t.Context(), `SELECT offset_ms, content_version FROM bindings WHERE id = $1`, bA1).Scan(&offsetMs, &version); err != nil {
				t.Fatal(err)
			}
			if offsetMs != 1500 || version != 3 {
				t.Errorf("a1 offset_ms=%d content_version=%d, want 1500 and 3", offsetMs, version)
			}
			if diff := cmp.Diff([]string{"10", "20"}, readIDs(t, pool, bA2)); diff != "" {
				t.Errorf("a2 失效时原弹幕应保留 (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff([]string{"10", "20"}, readIDs(t, pool, bA3)); diff != "" {
				t.Errorf("a3 临时失败时原弹幕应保留 (-want +got):\n%s", diff)
			}
			var a2Status string
			if err := pool.QueryRow(t.Context(), `SELECT status FROM binding_remotes WHERE binding_id = $1`, bA2).Scan(&a2Status); err != nil {
				t.Fatal(err)
			}
			if a2Status != "dead" {
				t.Errorf("a2 status = %q, want dead", a2Status)
			}

			// 6. 仅重试失效绑定（scope=dead）：仅拉 a2 且成功后恢复 active
			src.SetFetchErrs(nil)
			src.SetVideo("a2", makeVideo("A2 恢复", "20", "50"))
			before = len(src.FetchedNames())
			_, _, data = call(t, srv, http.MethodPost, fmt.Sprintf("/api/season-bindings/%d/refetch", sbA), `{"scope":"dead"}`, http.StatusAccepted)
			testutil.AssertJSON(t, data, `{"queued": 1, "running": true}`)
			synctest.Wait()

			if diff := cmp.Diff([]string{"a2"}, src.FetchedNames()[before:]); diff != "" {
				t.Errorf("scope=dead 应仅拉取失效绑定 (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff([]string{"10", "20", "50"}, readIDs(t, pool, bA2)); diff != "" {
				t.Errorf("a2 增量恢复后弹幕 (-want +got):\n%s", diff)
			}
			if err := pool.QueryRow(t.Context(), `SELECT status FROM binding_remotes WHERE binding_id = $1`, bA2).Scan(&a2Status); err != nil {
				t.Fatal(err)
			}
			if a2Status != "active" {
				t.Errorf("a2 恢复后 status = %q, want active", a2Status)
			}

			// 7. 限流中止：a1 限流后不再拉 a2/a3，且记录 retry_after
			src.SetFetchErrs(map[string]error{"a1": &source.Error{Kind: source.RateLimited, Message: "限流"}})
			before = len(src.FetchedNames())
			call(t, srv, http.MethodPost, fmt.Sprintf("/api/season-bindings/%d/refetch", sbA), `{"scope":"all"}`, http.StatusAccepted)
			synctest.Wait()

			if diff := cmp.Diff([]string{"a1"}, src.FetchedNames()[before:]); diff != "" {
				t.Errorf("遇限流后应中止剩余绑定 (-want +got):\n%s", diff)
			}
			var hasRetryAfter bool
			if err := pool.QueryRow(t.Context(), `SELECT retry_after IS NOT NULL FROM binding_remotes WHERE binding_id = $1`, bA1).Scan(&hasRetryAfter); err != nil {
				t.Fatal(err)
			}
			if !hasRetryAfter {
				t.Errorf("a1 限流后应记录 retry_after")
			}
		})
	})

	t.Run("运行态轮询、409 冲突、不同季绑定并发互不阻塞、重拉中不阻塞偏移/补建/删除", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			src := &testenv.FakeCollector{
				Collections: map[string]source.Collection{
					"colA": {Title: "合集 A", Items: []source.CollectionItem{
						{Ref: source.Ref(`{"name":"a1"}`), Label: "a1", Number: 1},
						{Ref: source.Ref(`{"name":"a2"}`), Label: "a2", Number: 2},
					}},
				},
				Videos: map[string]source.Fetched{
					"a1": makeVideo("A1", "10"),
					"a2": makeVideo("A2", "20"),
					"b1": makeVideo("B1", "30"),
				},
			}
			env := testenv.NewWithPool(t, pool, src)
			t.Cleanup(func() { testenv.AssertInvariants(t, pool) })
			testenv.SeedEpisodes(t, pool)

			sbA := testenv.InsertCollectionSeasonBinding(t, pool, 1, "colA", 1, 1)
			sbB := testenv.InsertCollectionSeasonBinding(t, pool, 1, "colB", 1, 1)
			sbFolder, _ := testenv.InsertFolderSeasonBinding(t, pool, 1, "dir", 1, 1, testenv.FolderEntry{
				Label: "01",
				Files: []danmakufile.File{danmakuXML("01.xml", "1")},
			})
			insertSlot(t, pool, 1, &sbA, "fake", "a1", 0, "1")
			insertSlot(t, pool, 2, &sbA, "fake", "a2", 0, "1")
			insertSlot(t, pool, 1, &sbB, "fake", "b1", 0, "1")

			srv := newServer(app.Handlers{
				Catalog:       cataloghandler.NewHandler(env.Catalog),
				SeasonBinding: seasonbindinghandler.NewHandler(env.SeasonBindings, testutil.Static(uploadLimits)),
				Binding:       bindinghandler.NewHandler(env.Bindings, testutil.Static(uploadLimits)),
			}, nil)

			// 门控 Fetch，触发 sbA 批量重拉并停在第一条 a1
			src.Gate()
			call(t, srv, http.MethodPost, fmt.Sprintf("/api/season-bindings/%d/refetch", sbA), `{}`, http.StatusAccepted)
			if got := <-src.Started; got != "a1" {
				t.Fatalf("first fetched = %q, want a1", got)
			}

			// 1. 阻塞期间 GET /api/season-bindings/{sbA} 与 GET /api/series/1 均返回 refetching: true；文件夹不含 refetching
			_, _, sbDetail := call(t, srv, http.MethodGet, fmt.Sprintf("/api/season-bindings/%d", sbA), "", http.StatusOK)
			if string(decodeObject(t, sbDetail)["refetching"]) != "true" {
				t.Errorf("进行中详情 refetching = %s, want true", decodeObject(t, sbDetail)["refetching"])
			}
			_, _, folderDetail := call(t, srv, http.MethodGet, fmt.Sprintf("/api/season-bindings/%d", sbFolder), "", http.StatusOK)
			if _, ok := decodeObject(t, folderDetail)["refetching"]; ok {
				t.Errorf("文件夹季绑定不应包含 refetching 字段: %s", folderDetail)
			}
			_, _, seriesData := call(t, srv, http.MethodGet, "/api/series/1", "", http.StatusOK)
			var series struct {
				Seasons []struct {
					SeasonBindings []map[string]json.RawMessage `json:"seasonBindings"`
				} `json:"seasons"`
			}
			if err := json.Unmarshal(seriesData, &series); err != nil {
				t.Fatal(err)
			}
			gotRefetching := make(map[string]string)
			for _, sb := range series.Seasons[0].SeasonBindings {
				if v, ok := sb["refetching"]; ok {
					gotRefetching[string(sb["id"])] = string(v)
				}
			}
			if gotRefetching[fmt.Sprint(sbA)] != "true" || gotRefetching[fmt.Sprint(sbB)] != "false" {
				t.Errorf("剧详情 refetching = %v, want sbA=true sbB=false", gotRefetching)
			}
			if _, hasFolder := gotRefetching[fmt.Sprint(sbFolder)]; hasFolder {
				t.Errorf("剧详情中文件夹季绑定不应包含 refetching 字段")
			}

			// 2. 同季绑定再次触发返回 409；同季另一季绑定 sbB 独立并发返回 202
			call(t, srv, http.MethodPost, fmt.Sprintf("/api/season-bindings/%d/refetch", sbA), `{}`, http.StatusConflict)
			call(t, srv, http.MethodPost, fmt.Sprintf("/api/season-bindings/%d/refetch", sbB), `{}`, http.StatusAccepted)
			if got := <-src.Started; got != "b1" {
				t.Fatalf("second concurrent fetched = %q, want b1", got)
			}

			// 3. 重拉阻塞期间：sbA 批量调整偏移与触发立即补建均不被阻塞
			call(t, srv, http.MethodPatch, fmt.Sprintf("/api/season-bindings/%d/offset", sbA), `{"mode":"set","value":2.5,"updateDefault":true,"applyToSlots":true}`, http.StatusOK)
			call(t, srv, http.MethodPost, fmt.Sprintf("/api/season-bindings/%d/backfill", sbA), "", http.StatusAccepted)

			// 4. 放行，等待 sbA（含 a2）与 sbB 全部完成
			close(src.Release)
			if got := <-src.Started; got != "a2" {
				t.Fatalf("third fetched = %q, want a2", got)
			}
			synctest.Wait()

			// 完成后 refetching 回到 false
			_, _, sbDetail = call(t, srv, http.MethodGet, fmt.Sprintf("/api/season-bindings/%d", sbA), "", http.StatusOK)
			if string(decodeObject(t, sbDetail)["refetching"]) != "false" {
				t.Errorf("完成后详情 refetching = %s, want false", decodeObject(t, sbDetail)["refetching"])
			}

			// 5. 重拉中途保存合集表单删除部分槽位（移除了第 2 集条目）：保存不被阻塞，放行后安全跳过已删除槽位绑定
			src.Collections["colA"] = source.Collection{
				Title: "合集 A",
				Items: []source.CollectionItem{
					{Ref: source.Ref(`{"name":"a1"}`), Label: "a1", Number: 1},
				},
			}
			src.Gate()
			call(t, srv, http.MethodPost, fmt.Sprintf("/api/season-bindings/%d/refetch", sbA), `{}`, http.StatusAccepted)
			if got := <-src.Started; got != "a1" {
				t.Fatalf("fetched before save = %q, want a1", got)
			}
			call(t, srv, http.MethodPut, fmt.Sprintf("/api/season-bindings/%d/collection", sbA),
				`{"link":"list/colA","collectionKind":"list","mappingFrom":1,"mappingTo":1,"episodePatterns":`+jsonString(seasonbinding.DefaultEpisodeRule().Patterns())+`}`, http.StatusOK)
			close(src.Release)
			synctest.Wait()
			if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM bindings WHERE season_binding_id = $1`, sbA); n != 1 {
				t.Errorf("保存表单删除槽位后应仅剩 1 个绑定，got %d", n)
			}

			// 6. 重拉中途删除季绑定：删除不被阻塞，放行后剩余绑定静默跳过，不留孤儿数据
			src.Gate()
			call(t, srv, http.MethodPost, fmt.Sprintf("/api/season-bindings/%d/refetch", sbA), `{}`, http.StatusAccepted)
			if got := <-src.Started; got != "a1" {
				t.Fatalf("fetched before delete = %q, want a1", got)
			}
			call(t, srv, http.MethodDelete, fmt.Sprintf("/api/season-bindings/%d", sbA), "", http.StatusOK)
			close(src.Release)
			synctest.Wait()

			if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM bindings WHERE season_binding_id = $1`, sbA); n != 0 {
				t.Errorf("删除季绑定后不应残留绑定，got %d", n)
			}
			if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM leases`); n != 0 {
				t.Errorf("重拉结束后不应残留租约，got %d", n)
			}
		})
	})
}

// TestCreateAnimekoBindingAndDandanPrefix 通过单集绑定接口落库 Animeko 弹幕后，
// 经弹弹 API 读取同一集弹幕时输出 [Animeko] 来源前缀与稳定的 UTF-8 UUID cid。
func TestCreateAnimekoBindingAndDandanPrefix(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)
	seedCatalog(t, pool)
	adapter := &testenv.FakeLinkAdapter{
		AdapterID:   "animeko",
		DisplayName: "Animeko",
		Prefix:      "https://bgm.tv/ep/",
		Videos: map[string]source.Fetched{
			"1227087": {
				Title:    "冒险结束",
				Duration: new(1560),
				Danmaku: []danmaku.Danmaku{
					{
						Platform: danmaku.PlatformAnimeko,
						SourceID: "07eae9c6-c2a1-458a-b31f-af08f3010d23",
						TimeMs:   12500,
						Mode:     danmaku.ModeScroll,
						Color:    0xFFFFFF,
						Text:     "Animeko自有弹幕",
					},
				},
			},
		},
	}
	env := testenv.NewWithPool(t, pool, adapter)
	srv := newServer(app.Handlers{
		Binding: bindinghandler.NewHandler(env.Bindings, testutil.Static(uploadLimits)),
		Dandan:  dandanhandler.NewHandler(env.Dandan, env.Settings.DandanplayToken, slog.New(slog.DiscardHandler)),
	}, nil)

	call(t, srv, http.MethodPost, "/api/episodes/2/bindings/remote", `{"url": "https://bgm.tv/ep/1227087"}`, http.StatusCreated)

	rec, body := pluginGet(t, srv, "/dandanplay/api/v2/comment/2?withRelated=true", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, body)
	}
	testutil.AssertJSON(t, body, `{"count": 1, "comments": [
		{"cid": 8285726924729985, "p": "12.50,1,16777215,[Animeko]", "m": "Animeko自有弹幕"}
	]}`)
}
