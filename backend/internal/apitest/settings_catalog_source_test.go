package apitest

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/app"
	cataloghandler "github.com/kzw200015/danfuse/backend/internal/catalog/handler"
	"github.com/kzw200015/danfuse/backend/internal/catalog/jellyfin"
	catalogsvc "github.com/kzw200015/danfuse/backend/internal/catalog/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/background"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	"github.com/kzw200015/danfuse/backend/internal/settings"
	settingshandler "github.com/kzw200015/danfuse/backend/internal/settings/handler"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// TestSettingsCatalogSourceAPI 验证 PUT /api/settings/catalog-source 的启停、校验、apiKey 三态与凭据不泄露。
func TestSettingsCatalogSourceAPI(t *testing.T) {
	t.Parallel()
	const apiKey1 = "jf-api-key-secret-001"
	const apiKey2 = "jf-api-key-secret-002"

	pool := dbtest.Pool(t)
	var logs testenv.LockedBuffer
	log := newJSONLogger(&logs)
	defaults := settings.Defaults()
	initial, err := settingssvc.Bootstrap(t.Context(), pool, &defaults, log)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	svc := settingssvc.NewService(pool, nil, initial, jellyfin.ListLibraries, log)

	srv := newServer(app.Handlers{
		Settings: settingshandler.NewHandler(svc, source.NewRegistry()),
	}, log)

	// 1. 首次启用 Jellyfin，返回完整最新设置且不泄露 apiKey
	_, _, data := call(t, srv, http.MethodPut, "/api/settings/catalog-source", fmt.Sprintf(`{
		"kind": "jellyfin",
		"url": "http://jellyfin:8096/",
		"publicUrl": "https://media.example.com/jf/",
		"apiKey": %q,
		"libraries": ["番剧", "电影", "番剧"],
		"listTimeoutMs": 90000,
		"posterTimeoutMs": 15000
	}`, apiKey1), http.StatusOK)
	testutil.AssertJSON(t, decodeObject(t, data)["catalogSource"], `{
		"kind": "jellyfin",
		"url": "http://jellyfin:8096",
		"publicUrl": "https://media.example.com/jf",
		"libraries": ["番剧", "电影"],
		"listTimeoutMs": 90000,
		"posterTimeoutMs": 15000,
		"apiKeyConfigured": true
	}`)
	if strings.Contains(string(data), apiKey1) {
		t.Errorf("PUT 响应泄露了 apiKey1：%s", data)
	}
	testenv.AssertInvariants(t, pool)

	// 2. 省略 apiKey 更新地址与超时：保留原密钥
	_, _, data = call(t, srv, http.MethodPut, "/api/settings/catalog-source", `{
		"kind": "jellyfin",
		"url": "http://jellyfin-2:8096",
		"publicUrl": "",
		"libraries": ["番剧"],
		"listTimeoutMs": 120000,
		"posterTimeoutMs": 30000
	}`, http.StatusOK)
	testutil.AssertJSON(t, decodeObject(t, data)["catalogSource"], `{
		"kind": "jellyfin",
		"url": "http://jellyfin-2:8096",
		"publicUrl": "",
		"libraries": ["番剧"],
		"listTimeoutMs": 120000,
		"posterTimeoutMs": 30000,
		"apiKeyConfigured": true
	}`)
	stored := svc.Current().CatalogSource
	if stored.Jellyfin.APIKey != apiKey1 {
		t.Errorf("stored apiKey = %q, want kept %q", stored.Jellyfin.APIKey, apiKey1)
	}

	// 3. 传 apiKey: null 同样保持原值；传非空 apiKey 覆盖原值
	call(t, srv, http.MethodPut, "/api/settings/catalog-source", `{
		"kind": "jellyfin",
		"url": "http://jellyfin-2:8096",
		"publicUrl": "",
		"apiKey": null,
		"libraries": ["番剧"],
		"listTimeoutMs": 60000,
		"posterTimeoutMs": 20000
	}`, http.StatusOK)
	stored = svc.Current().CatalogSource
	if stored.Jellyfin.APIKey != apiKey1 {
		t.Errorf("stored apiKey after null = %q, want kept %q", stored.Jellyfin.APIKey, apiKey1)
	}

	_, _, data = call(t, srv, http.MethodPut, "/api/settings/catalog-source", fmt.Sprintf(`{
		"kind": "jellyfin",
		"url": "http://jellyfin-2:8096",
		"publicUrl": "",
		"apiKey": %q,
		"libraries": ["番剧"],
		"listTimeoutMs": 60000,
		"posterTimeoutMs": 20000
	}`, apiKey2), http.StatusOK)
	if strings.Contains(string(data), apiKey2) {
		t.Errorf("PUT 响应泄露了 apiKey2：%s", data)
	}
	stored = svc.Current().CatalogSource
	if stored.Jellyfin.APIKey != apiKey2 {
		t.Errorf("stored apiKey after overwrite = %q, want %q", stored.Jellyfin.APIKey, apiKey2)
	}

	// 4. 校验错误：启用传空 apiKey、非法 URL、空媒体库、非正超时、不支持的种类
	assertAPIErrors(t, srv, []apiError{
		{http.MethodPut, "/api/settings/catalog-source", `{"kind":"plex"}`, http.StatusBadRequest, "不支持的目录源种类"},
		{http.MethodPut, "/api/settings/catalog-source", `{"kind":"jellyfin","url":"http://jf:8096","apiKey":"","libraries":["番剧"],"listTimeoutMs":60000,"posterTimeoutMs":30000}`, http.StatusBadRequest, "请填写 Jellyfin API Key"},
		{http.MethodPut, "/api/settings/catalog-source", `{"kind":"jellyfin","url":"ftp://jf:8096","libraries":["番剧"],"listTimeoutMs":60000,"posterTimeoutMs":30000}`, http.StatusBadRequest, "接口地址必须是有效的 http:// 或 https:// 地址，且不能包含查询参数或锚点"},
		{http.MethodPut, "/api/settings/catalog-source", `{"kind":"jellyfin","url":"http://jf:8096","publicUrl":"http://pub:8096?x=1","libraries":["番剧"],"listTimeoutMs":60000,"posterTimeoutMs":30000}`, http.StatusBadRequest, "公网地址必须是有效的 http:// 或 https:// 地址，且不能包含查询参数或锚点"},
		{http.MethodPut, "/api/settings/catalog-source", `{"kind":"jellyfin","url":"http://jf:8096","libraries":[],"listTimeoutMs":60000,"posterTimeoutMs":30000}`, http.StatusBadRequest, "请至少配置一个媒体库"},
		{http.MethodPut, "/api/settings/catalog-source", `{"kind":"jellyfin","url":"http://jf:8096","libraries":["番剧"],"listTimeoutMs":0,"posterTimeoutMs":30000}`, http.StatusBadRequest, "列表超时必须大于 0"},
		{http.MethodPut, "/api/settings/catalog-source", `{"kind":"jellyfin","url":"http://jf:8096","libraries":["番剧"],"listTimeoutMs":60000,"posterTimeoutMs":-1}`, http.StatusBadRequest, "海报超时必须大于 0"},
	})

	// 5. 停用目录源：返回 catalogSource: null，主子表满足不变量
	_, _, data = call(t, srv, http.MethodPut, "/api/settings/catalog-source", `{"kind":""}`, http.StatusOK)
	testutil.AssertJSON(t, decodeObject(t, data)["catalogSource"], `null`)
	testenv.AssertInvariants(t, pool)

	// 停用后再次启用不带 apiKey 返回 400
	assertAPIErrors(t, srv, []apiError{
		{http.MethodPut, "/api/settings/catalog-source", `{"kind":"jellyfin","url":"http://jf:8096","libraries":["番剧"],"listTimeoutMs":60000,"posterTimeoutMs":30000}`, http.StatusBadRequest, "首次启用 Jellyfin 时必须填写 API Key"},
	})

	// 日志中绝不泄露任何 API Key 明文
	for _, secret := range []string{apiKey1, apiKey2} {
		if strings.Contains(logs.String(), secret) {
			t.Errorf("请求日志泄露了 API Key %q：\n%s", secret, logs.String())
		}
	}
}

// TestSettingsCatalogSourceTestAPI 通过真实 Jellyfin 探测适配器 + 本地 httptest 假 Jellyfin，
// 验证未保存凭据、复用库内已保存密钥、鉴权失败（401/403 → 400）与连接/上游失败（502）。
func TestSettingsCatalogSourceTestAPI(t *testing.T) {
	t.Parallel()
	const validKey = "real-jf-secret-token"

	var mu sync.Mutex
	mode := "ok"
	fakeJF := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Library/VirtualFolders" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		curMode := mode
		mu.Unlock()
		if curMode == "500" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if curMode == "403" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.Header.Get("Authorization") != `MediaBrowser Token="`+validKey+`"` {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{"Name":"音乐","ItemId":"m1","CollectionType":"music"},
			{"Name":"番剧","ItemId":"t1","CollectionType":"tvshows"},
			{"Name":"电影","ItemId":"v1","CollectionType":"movies"},
			{"Name":"混合","ItemId":"x1","CollectionType":""}
		]`))
	}))
	t.Cleanup(fakeJF.Close)

	unreachable := httptest.NewServer(http.NotFoundHandler())
	unreachableURL := unreachable.URL
	unreachable.Close()

	pool := dbtest.Pool(t)
	var logs testenv.LockedBuffer
	log := newJSONLogger(&logs)
	defaults := settings.Defaults()
	initial, err := settingssvc.Bootstrap(t.Context(), pool, &defaults, log)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	svc := settingssvc.NewService(pool, nil, initial, jellyfin.ListLibraries, log)

	srv := newServer(app.Handlers{
		Settings: settingshandler.NewHandler(svc, source.NewRegistry()),
	}, log)

	// 1. 库里未配置且省略 apiKey：400
	assertAPIErrors(t, srv, []apiError{
		{http.MethodPost, "/api/settings/catalog-source/test", fmt.Sprintf(`{"url":%q}`, fakeJF.URL), http.StatusBadRequest, "请填写 Jellyfin API Key"},
	})

	// 2. 使用未保存表单凭据：200 并返回排序后的媒体库及适用性
	_, _, data := call(t, srv, http.MethodPost, "/api/settings/catalog-source/test", fmt.Sprintf(`{
		"url": %q,
		"apiKey": %q,
		"listTimeoutMs": 30000
	}`, fakeJF.URL+"/", validKey), http.StatusOK)
	testutil.AssertJSON(t, data, `{
		"libraries": [
			{"name": "混合", "collectionType": "", "supported": true},
			{"name": "电影", "collectionType": "movies", "supported": true},
			{"name": "番剧", "collectionType": "tvshows", "supported": true},
			{"name": "音乐", "collectionType": "music", "supported": false}
		]
	}`)

	// 3. 错误 API Key（401）与无权限（403）映射为 400
	assertAPIErrors(t, srv, []apiError{
		{http.MethodPost, "/api/settings/catalog-source/test", fmt.Sprintf(`{"url":%q,"apiKey":"wrong-key"}`, fakeJF.URL), http.StatusBadRequest, "连接 Jellyfin 失败：Jellyfin 拒绝了请求，请检查 API Key（HTTP 401）"},
	})
	mu.Lock()
	mode = "403"
	mu.Unlock()
	assertAPIErrors(t, srv, []apiError{
		{http.MethodPost, "/api/settings/catalog-source/test", fmt.Sprintf(`{"url":%q,"apiKey":%q}`, fakeJF.URL, validKey), http.StatusBadRequest, "连接 Jellyfin 失败：Jellyfin 拒绝了请求，请检查 API Key（HTTP 403）"},
	})

	// 4. 上游 500 与无法连接映射为 502
	mu.Lock()
	mode = "500"
	mu.Unlock()
	assertAPIErrors(t, srv, []apiError{
		{http.MethodPost, "/api/settings/catalog-source/test", fmt.Sprintf(`{"url":%q,"apiKey":%q}`, fakeJF.URL, validKey), http.StatusBadGateway, "连接 Jellyfin 失败：Jellyfin 返回 HTTP 500"},
		{http.MethodPost, "/api/settings/catalog-source/test", fmt.Sprintf(`{"url":%q,"apiKey":%q}`, unreachableURL, validKey), http.StatusBadGateway, "连接 Jellyfin 失败：无法连接 Jellyfin"},
	})

	// 5. 保存配置后，省略 apiKey 复用数据库已保存密钥连接成功
	mu.Lock()
	mode = "ok"
	mu.Unlock()
	call(t, srv, http.MethodPut, "/api/settings/catalog-source", fmt.Sprintf(`{
		"kind": "jellyfin",
		"url": %q,
		"publicUrl": "",
		"apiKey": %q,
		"libraries": ["番剧"],
		"listTimeoutMs": 60000,
		"posterTimeoutMs": 15000
	}`, fakeJF.URL, validKey), http.StatusOK)

	_, _, data = call(t, srv, http.MethodPost, "/api/settings/catalog-source/test", fmt.Sprintf(`{
		"url": %q
	}`, fakeJF.URL), http.StatusOK)
	if !strings.Contains(string(data), `"番剧"`) {
		t.Errorf("reusing saved key response = %s, want libraries", data)
	}

	if strings.Contains(logs.String(), validKey) {
		t.Errorf("日志泄露了 API Key：\n%s", logs.String())
	}
}

// TestCatalogSourceHotReloadOnSeriesLinkAndSync 验证保存或停用目录源后：
//  1. 启用并修改接口地址 / 公网地址后，GET /api/series/{id} 的 sourceLink 实时更新；
//  2. 停用目录源后，已同步的目录、绑定与弹幕完好无损，sourceLink 变为 null，且手动触发同步立即返回 409。
func TestCatalogSourceHotReloadOnSeriesLinkAndSync(t *testing.T) {
	t.Parallel()
	const apiKey = "hot-reload-jf-key"

	fakeJF := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != `MediaBrowser Token="`+apiKey+`"` {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/Library/VirtualFolders":
			_, _ = w.Write([]byte(`[{"Name":"番剧","ItemId":"lib1","CollectionType":"tvshows"}]`))
		case "/Items":
			if r.URL.Query().Get("ParentId") == "lib1" {
				_, _ = w.Write([]byte(`{"Items":[{"Id":"jf-1","Type":"Series","Name":"星海旅人","ProviderIds":{"Tmdb":"60735"}}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"Items":[{"Id":"ep-1","Type":"Episode","SeriesId":"jf-1","Name":"第1集","ParentIndexNumber":1,"IndexNumber":1}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fakeJF.Close)

	pool := dbtest.Pool(t)
	env := testenv.NewWithPool(t, pool, &fakeAdapter{})
	seedCatalog(t, pool)

	provider := app.NewCatalogSourceProvider(env.Settings)
	catSvc := catalogsvc.NewService(pool, provider, env.Bindings, env.SeasonBindings)
	bg := background.NewManager()
	t.Cleanup(bg.Shutdown)
	syncSvc := catalogsvc.NewSyncService(pool, provider, env.Settings.Sync, bg, testenv.Logger(t))
	if err := syncSvc.Start(); err != nil {
		t.Fatalf("syncSvc.Start: %v", err)
	}

	srv := newServer(app.Handlers{
		Settings: settingshandler.NewHandler(env.Settings, source.NewRegistry()),
		Catalog:  cataloghandler.NewHandler(catSvc),
		Sync:     cataloghandler.NewSyncHandler(syncSvc),
	}, nil)

	// 初始未配置目录源：sourceLink 为 null，触发同步返回 409
	_, _, data := call(t, srv, http.MethodGet, "/api/series/1", "", http.StatusOK)
	testutil.AssertJSON(t, decodeObject(t, data)["sourceLink"], `null`)
	code, msg, _ := call(t, srv, http.MethodPost, "/api/sync-runs", "", http.StatusConflict)
	if code != 1 || msg != "未配置目录源" {
		t.Fatalf("未配置目录源触发同步 = (%d, %q), want (1, 未配置目录源)", code, msg)
	}

	// 1. 启用 Jellyfin（不填 publicUrl）：剧详情外链立即指向接口地址
	call(t, srv, http.MethodPut, "/api/settings/catalog-source", fmt.Sprintf(`{
		"kind": "jellyfin",
		"url": %q,
		"publicUrl": "",
		"apiKey": %q,
		"libraries": ["番剧"],
		"listTimeoutMs": 60000,
		"posterTimeoutMs": 15000
	}`, fakeJF.URL, apiKey), http.StatusOK)

	_, _, data = call(t, srv, http.MethodGet, "/api/series/1", "", http.StatusOK)
	testutil.AssertJSON(t, decodeObject(t, data)["sourceLink"], fmt.Sprintf(`{
		"url": %q,
		"label": "Jellyfin"
	}`, fakeJF.URL+"/web/#/details?id=jf-1"))

	// 2. 修改公网地址并省略 apiKey：剧详情外链立即切到新公网地址
	call(t, srv, http.MethodPut, "/api/settings/catalog-source", fmt.Sprintf(`{
		"kind": "jellyfin",
		"url": %q,
		"publicUrl": "https://media.example.com/jellyfin/",
		"libraries": ["番剧"],
		"listTimeoutMs": 60000,
		"posterTimeoutMs": 15000
	}`, fakeJF.URL), http.StatusOK)

	_, _, data = call(t, srv, http.MethodGet, "/api/series/1", "", http.StatusOK)
	testutil.AssertJSON(t, decodeObject(t, data)["sourceLink"], `{
		"url": "https://media.example.com/jellyfin/web/#/details?id=jf-1",
		"label": "Jellyfin"
	}`)

	// 3. 启用状态下手动触发同步返回 202 并成功完成
	call(t, srv, http.MethodPost, "/api/sync-runs", "", http.StatusAccepted)
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, _, latestData := call(t, srv, http.MethodGet, "/api/sync-runs/latest", "", http.StatusOK)
		if string(latestData) != "null" && string(decodeObject(t, latestData)["status"]) == `"succeeded"` {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("同步超时未完成，最新记录：%s", latestData)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// 4. 停用目录源：已同步目录、绑定与弹幕不受影响，sourceLink 立即变 null，手动同步立即返回 409
	call(t, srv, http.MethodPut, "/api/settings/catalog-source", `{"kind":""}`, http.StatusOK)

	_, _, data = call(t, srv, http.MethodGet, "/api/series/1", "", http.StatusOK)
	seriesObj := decodeObject(t, data)
	testutil.AssertJSON(t, seriesObj["sourceLink"], `null`)
	testutil.AssertJSON(t, seriesObj["title"], `"星海旅人"`)
	if got := testenv.QueryInt(t, pool, `SELECT count(*) FROM danmaku`); got != 2 {
		t.Errorf("停用目录源后弹幕条数 = %d, want 2", got)
	}

	code, msg, _ = call(t, srv, http.MethodPost, "/api/sync-runs", "", http.StatusConflict)
	if code != 1 || msg != "未配置目录源" {
		t.Fatalf("停用目录源后触发同步 = (%d, %q), want (1, 未配置目录源)", code, msg)
	}
	testenv.AssertInvariants(t, pool)
}
