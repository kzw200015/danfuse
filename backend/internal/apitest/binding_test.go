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

	"github.com/kzw200015/danfuse/backend/internal/app"
	bindinghandler "github.com/kzw200015/danfuse/backend/internal/binding/handler"
	dandanhandler "github.com/kzw200015/danfuse/backend/internal/dandan/handler"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestCreateBinding(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	seedCatalog(t, pool)
	srv := catalogServer(t, pool)

	// 201 和绑定：不含 ref 和 contentVersion
	_, _, data := call(t, srv, http.MethodPost, "/api/episodes/2/bindings", `{"url": " fake/x "}`, http.StatusCreated)
	binding := decodeObject(t, data)
	popTime(t, binding, "lastFetchedAt") // 这次拉取的时间
	popTime(t, binding, "fetchAttemptedAt")
	testutil.AssertJSON(t, binding, `{
		"id": 5, "kind": "remote", "adapter": "fake", "sourceUrl": "https://fake.test/x", "sourceLabel": "假弹幕源 x",
		"title": "弹幕源 x", "duration": 1418, "offset": 0, "status": "active", "contentVersion": 1, "danmakuCount": 2, "maxTimeMs": 1500, "lastError": null, "seasonBindingId": null
	}`)

	assertAPIErrors(t, srv, []apiError{
		{http.MethodPost, "/api/episodes/2/bindings", `{"url": "fake/x"}`, http.StatusConflict, "这一集已经绑定过这个弹幕源"},
		{http.MethodPost, "/api/episodes/2/bindings", `{"url": "https://example.com/v/1"}`, http.StatusBadRequest, "无法识别的链接"},
		{http.MethodPost, "/api/episodes/2/bindings", `{"url": "  "}`, http.StatusBadRequest, "请粘贴弹幕源的链接"},
		{http.MethodPost, "/api/episodes/2/bindings", `{"url": `, http.StatusBadRequest, "请求参数错误"},
		{http.MethodPost, "/api/episodes/0/bindings", `{"url": "fake/x"}`, http.StatusBadRequest, "集 ID 不合法"},
		{http.MethodPost, "/api/episodes/99/bindings", `{"url": "fake/x"}`, http.StatusNotFound, "集不存在"},
		{http.MethodPost, "/api/episodes/2/bindings", `{"url": "fake/gone"}`, http.StatusUnprocessableEntity, "视频不存在、已删除或不可见"},
		{http.MethodPost, "/api/episodes/2/bindings", `{"url": "fake/down"}`, http.StatusBadGateway, "B 站接口异常"},
	})
}

// TestCreateBindingNullableDurationAndSourceURL 验证远端绑定允许 duration=null 与 sourceUrl=null。
func TestCreateBindingNullableDurationAndSourceURL(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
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
	srv := newServer(app.Handlers{Binding: bindinghandler.NewHandler(env.Bindings, bindinghandler.StaticUploadLimits(uploadLimits))}, nil)

	_, _, data := call(t, srv, http.MethodPost, "/api/episodes/2/bindings", `{"url": "nodur/x"}`, http.StatusCreated)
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
	pool := dbtest.Pool(t)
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
	srv := newServer(app.Handlers{Binding: bindinghandler.NewHandler(env.Bindings, bindinghandler.StaticUploadLimits(uploadLimits))}, nil)

	_, _, data := call(t, srv, http.MethodPost, "/api/episodes/2/bindings", `{"adapter":"dandanplay","target":"ep:ep1"}`, http.StatusCreated)
	binding := decodeObject(t, data)
	popTime(t, binding, "lastFetchedAt")
	popTime(t, binding, "fetchAttemptedAt")
	testutil.AssertJSON(t, binding, `{
		"id": 5, "kind": "remote", "adapter": "dandanplay", "sourceUrl": null, "sourceLabel": "弹弹play ep1",
		"title": "第1话 冒险的终点", "duration": null, "offset": 0, "status": "active", "contentVersion": 1, "danmakuCount": 1, "maxTimeMs": 800, "lastError": null, "seasonBindingId": null
	}`)

	// 非搜索源（如 Animeko、B 站）同样支持经 {adapter, target} 创建普通绑定
	_, _, aniData := call(t, srv, http.MethodPost, "/api/episodes/2/bindings", `{"adapter":"animeko","target":"ep:ep1"}`, http.StatusCreated)
	aniBinding := decodeObject(t, aniData)
	popTime(t, aniBinding, "lastFetchedAt")
	popTime(t, aniBinding, "fetchAttemptedAt")
	testutil.AssertJSON(t, aniBinding, `{
		"id": 6, "kind": "remote", "adapter": "animeko", "sourceUrl": null, "sourceLabel": "假弹幕源 ep1",
		"title": "正片", "duration": 5400, "offset": 0, "status": "active", "contentVersion": 1, "danmakuCount": 1, "maxTimeMs": 1000, "lastError": null, "seasonBindingId": null
	}`)

	assertAPIErrors(t, srv, []apiError{
		{http.MethodPost, "/api/episodes/2/bindings", `{"adapter":"dandanplay","target":"ep:ep1"}`, http.StatusConflict, "这一集已经绑定过这个弹幕源"},
		{http.MethodPost, "/api/episodes/2/bindings", `{"adapter":"animeko","target":"ep:ep1"}`, http.StatusConflict, "这一集已经绑定过这个弹幕源"},
		{http.MethodPost, "/api/episodes/2/bindings", `{"url":"https://bgm.tv/ep/1","adapter":"dandanplay","target":"ep:ep1"}`, http.StatusBadRequest, "不能同时提供链接和目标弹幕源"},
		{http.MethodPost, "/api/episodes/2/bindings", `{"adapter":"dandanplay"}`, http.StatusBadRequest, "请同时指定弹幕源和分集目标"},
		{http.MethodPost, "/api/episodes/2/bindings", `{"target":"ep:ep1"}`, http.StatusBadRequest, "请同时指定弹幕源和分集目标"},
		{http.MethodPost, "/api/episodes/2/bindings", `{}`, http.StatusBadRequest, "请粘贴弹幕源的链接"},
		{http.MethodPost, "/api/episodes/2/bindings", `{"adapter":"dandanplay","target":"invalid"}`, http.StatusBadRequest, "无效的分集目标"},
		{http.MethodPost, "/api/episodes/2/bindings", `{"adapter":"animeko","target":"invalid"}`, http.StatusBadRequest, "无效的分集目标"},
		{http.MethodPost, "/api/episodes/2/bindings", `{"adapter":"missing","target":"ep:ep1"}`, http.StatusBadRequest, "找不到指定的弹幕源"},
	})
	testenv.AssertInvariants(t, pool)
}

func TestRefetchBinding(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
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
	pool := dbtest.Pool(t)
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
	pool := dbtest.Pool(t)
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
	pool := dbtest.Pool(t)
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
	pool := dbtest.Pool(t)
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

// TestRefetchSeasonAPI 验证 POST /api/seasons/{id}/refetch 的限流按源中止与单季租约并发 409。
func TestRefetchSeasonAPI(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Videos: testenv.FakeVideos("v1", "v2"),
		}
		env := testenv.NewWithPool(t, pool, src)
		testenv.SeedEpisodes(t, pool)
		_, err := pool.Exec(t.Context(), `
			WITH ins AS (
				INSERT INTO bindings (episode_id, kind, title) VALUES
					(1, 'remote', '弹幕源 v1'),
					(2, 'remote', '弹幕源 v2')
				RETURNING id, episode_id, title, created_at
			)
			INSERT INTO binding_remotes (binding_id, episode_id, kind, adapter, ref, duration, last_fetched_at, fetch_attempted_at)
			SELECT id, episode_id, 'remote', 'fake',
				CASE WHEN episode_id = 1 THEN '{"name":"v1"}'::jsonb ELSE '{"name":"v2"}'::jsonb END,
				1420, created_at, created_at
			FROM ins;`)
		if err != nil {
			t.Fatal(err)
		}
		srv := newServer(app.Handlers{
			Binding: bindinghandler.NewHandler(env.Bindings, bindinghandler.StaticUploadLimits(uploadLimits)),
		}, nil)

		// 第 1 条限流后中止同平台剩余绑定，不拉 v2
		src.SetFetchErrs(map[string]error{"v1": &source.Error{Kind: source.RateLimited, Message: "限流"}})
		_, _, refetchData := call(t, srv, http.MethodPost, "/api/seasons/1/refetch", `{"scope":"all"}`, http.StatusAccepted)
		var refetchResp struct {
			Queued  int  `json:"queued"`
			Running bool `json:"running"`
		}
		if err := json.Unmarshal(refetchData, &refetchResp); err != nil || refetchResp.Queued != 2 || !refetchResp.Running {
			t.Fatalf("season refetch response = %s (%v)", refetchData, err)
		}
		synctest.Wait()
		if got := src.FetchedNames(); len(got) != 1 {
			t.Errorf("遇限流后应中止该平台剩余绑定，实际拉取了 %v，want 1 次", got)
		}

		// 单季租约仍被占用时再次触发返回 409
		src.SetFetchErrs(nil)
		src.Gate()
		call(t, srv, http.MethodPost, "/api/seasons/1/refetch", `{"scope":"all"}`, http.StatusAccepted)
		<-src.Started
		call(t, srv, http.MethodPost, "/api/seasons/1/refetch", `{"scope":"all"}`, http.StatusConflict)
		close(src.Release)
		<-src.Started
		synctest.Wait()
	})
}

// TestCreateAnimekoBindingAndDandanPrefix 通过单集绑定接口落库 Animeko 弹幕后，
// 经弹弹 API 读取同一集弹幕时输出 [Animeko] 来源前缀与稳定的 UTF-8 UUID cid。
func TestCreateAnimekoBindingAndDandanPrefix(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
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
		Binding: bindinghandler.NewHandler(env.Bindings, bindinghandler.StaticUploadLimits(uploadLimits)),
		Dandan:  dandanhandler.NewHandler(env.Dandan, env.Settings.DandanplayToken, slog.New(slog.DiscardHandler)),
	}, nil)

	call(t, srv, http.MethodPost, "/api/episodes/2/bindings", `{"url": "https://bgm.tv/ep/1227087"}`, http.StatusCreated)

	rec, body := pluginGet(t, srv, "/dandanplay/api/v2/comment/2?withRelated=true", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, body)
	}
	testutil.AssertJSON(t, body, `{"count": 1, "comments": [
		{"cid": 8285726924729985, "p": "12.50,1,16777215,[Animeko]", "m": "Animeko自有弹幕"}
	]}`)
}
