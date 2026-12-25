package apitest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/app"
	bindinghandler "github.com/kzw200015/danfuse/backend/internal/binding/handler"
	blockwordhandler "github.com/kzw200015/danfuse/backend/internal/blockword/handler"
	dandanhandler "github.com/kzw200015/danfuse/backend/internal/dandan/handler"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	exporthandler "github.com/kzw200015/danfuse/backend/internal/export/handler"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/server"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	seasonbindinghandler "github.com/kzw200015/danfuse/backend/internal/seasonbinding/handler"
	"github.com/kzw200015/danfuse/backend/internal/settings"
	settingshandler "github.com/kzw200015/danfuse/backend/internal/settings/handler"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/source"
	sourcehandler "github.com/kzw200015/danfuse/backend/internal/source/handler"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// fakeAuthAdapter 仅用于测试 GET /api/settings 的三态凭据输出与 POST /api/sources/{id}/auth-check。
type fakeAuthAdapter struct {
	id, name string
	auth     *source.AuthStatus
	check    func(context.Context) (*source.AuthStatus, error)
}

var (
	_ source.Adapter       = fakeAuthAdapter{}
	_ source.Authenticator = fakeAuthAdapter{}
)

func (a fakeAuthAdapter) ID() string                                  { return a.id }
func (a fakeAuthAdapter) Name() string                                { return a.name }
func (a fakeAuthAdapter) AuthStatus() *source.AuthStatus              { return a.auth }
func (a fakeAuthAdapter) Describe(source.Ref) (source.Display, error) { return source.Display{}, nil }
func (a fakeAuthAdapter) EncodeTarget(source.Ref) (string, error)     { return "", nil }
func (a fakeAuthAdapter) ResolveTarget(string) (source.Ref, error)    { return nil, nil }

func (a fakeAuthAdapter) CheckAuth(ctx context.Context) (*source.AuthStatus, error) {
	if a.check != nil {
		return a.check(ctx)
	}
	return a.auth, nil
}

func (a fakeAuthAdapter) Fetch(context.Context, source.Ref) (source.Fetched, error) {
	return source.Fetched{}, nil
}

// fakeSearchAdapter 仅用于测试 GET /api/settings 的 capabilities.search 输出。
type fakeSearchAdapter struct {
	fakeAuthAdapter
}

var _ source.Searcher = fakeSearchAdapter{}

func (a fakeSearchAdapter) SearchWorks(context.Context, string) ([]source.SearchWork, error) {
	return nil, nil
}

func (a fakeSearchAdapter) WorkCollections(context.Context, string) ([]source.CollectionCandidate, error) {
	return nil, nil
}

func (a fakeSearchAdapter) WorkEpisodes(context.Context, string) ([]source.WorkEpisode, error) {
	return nil, nil
}

func TestSettingsGetAndRedaction(t *testing.T) {
	t.Parallel()
	const apiKey = "0123456789abcdef-api-key"
	const sessdata = "1a2b3c4d%2C1790000000%2Cabcde*a1"
	const dandanAppID = "dandan-test-app-id"
	const dandanAppSecret = "dandan-test-app-secret"
	const proxyUser = "proxyuser"
	const proxyPass = "proxypass-secret"

	t.Run("默认空库完整结构化返回与源配置字段对齐", func(t *testing.T) {
		t.Parallel()
		pool := dbtest.Pool(t)
		cfg := settings.Defaults()
		cfg.Sources.Bilibili.Sessdata = sessdata
		cfg.Sources.Bahamut.Proxy = "http://127.0.0.1:7890"
		cfg.Sources.Animeko.Proxy = "socks5://" + proxyUser + ":" + proxyPass + "@proxy.example.com:1080"
		cfg.Sources.Dandanplay.AppID = dandanAppID
		cfg.Sources.Dandanplay.AppSecret = dandanAppSecret
		cfg.Sources.Dandanplay.Proxy = "http://" + proxyUser + ":" + proxyPass + "@dd-proxy.example.com:8080"
		initial, err := settingssvc.Bootstrap(t.Context(), pool, &cfg, testenv.Logger(t))
		if err != nil {
			t.Fatalf("Bootstrap: %v", err)
		}
		svc := settingssvc.NewService(pool, nil, initial, nil, testenv.Logger(t))

		srv := newServer(app.Handlers{
			Settings: settingshandler.NewHandler(svc, source.NewRegistry(
				fakeAuthAdapter{id: "bilibili", name: "B 站", auth: &source.AuthStatus{Configured: true}},
				&testenv.FakeCollector{AdapterID: "bahamut", DisplayName: "动画疯"},
				&testenv.FakeLinkAdapter{AdapterID: "animeko", DisplayName: "Animeko"},
				fakeSearchAdapter{fakeAuthAdapter{id: "dandanplay", name: "弹弹play", auth: &source.AuthStatus{Configured: true}}},
			)),
		}, nil)

		rec := serve(t, srv, http.MethodGet, "/api/settings", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body)
		}
		want := `{
			"code": 0,
			"message": "ok",
			"data": {
				"dandanplayToken": null,
				"chConvert": "follow",
				"catalogSource": null,
				"sync": {"intervalMs": 0, "keepRuns": 20},
				"follow": {"scanIntervalMs": 60000, "checkIntervalMs": 43200000},
				"scheduledFetch": {"intervalMs": 43200000, "windowMs": 5184000000},
				"danmakuFile": {
					"extensions": [".xml", ".json"],
					"maxFiles": 50,
					"maxFileMb": 10,
					"maxUploadMb": 50,
					"seasonMaxFiles": 500,
					"seasonMaxUploadMb": 200
				},
				"sources": [
					{
						"id": "bilibili",
						"name": "B 站",
						"capabilities": {"link": false, "collectionLink": false, "search": false},
						"auth": {"configured": true, "checkable": true},
						"bilibili": {
							"sessdataConfigured": true,
							"requestsPerSecond": 3,
							"burst": 10,
							"fetchConcurrency": 10,
							"requestTimeoutMs": 10000
						}
					},
					{
						"id": "bahamut",
						"name": "动画疯",
						"capabilities": {"link": false, "collectionLink": true, "search": false},
						"auth": null,
						"bahamut": {
							"requestsPerSecond": 2,
							"burst": 5,
							"requestTimeoutMs": 10000,
							"proxy": "http://127.0.0.1:7890",
							"proxyHasCredentials": false
						}
					},
					{
						"id": "animeko",
						"name": "Animeko",
						"capabilities": {"link": true, "collectionLink": false, "search": false},
						"auth": null,
						"animeko": {
							"baseUrl": "https://api.animeko.org",
							"rateLimitMs": 200,
							"proxy": "socks5://***@proxy.example.com:1080",
							"proxyHasCredentials": true
						}
					},
					{
						"id": "dandanplay",
						"name": "弹弹play",
						"capabilities": {"link": false, "collectionLink": false, "search": true},
						"auth": {"configured": true, "checkable": true},
						"dandanplay": {
							"appIdConfigured": true,
							"appSecretConfigured": true,
							"withRelated": true,
							"baseUrl": "https://api.dandanplay.net",
							"rateLimitMs": 200,
							"proxy": "http://***@dd-proxy.example.com:8080",
							"proxyHasCredentials": true
						}
					}
				]
			}
		}`
		testutil.AssertJSON(t, rec.Body.Bytes(), want)

		body := rec.Body.String()
		for _, secret := range []string{sessdata, dandanAppID, dandanAppSecret, proxyUser, proxyPass} {
			if strings.Contains(body, secret) {
				t.Errorf("GET /api/settings 泄露了敏感值 %q：%s", secret, body)
			}
		}
	})

	t.Run("启用 Jellyfin 目录源与非整秒同步间隔时不泄露 API Key", func(t *testing.T) {
		t.Parallel()
		pool := dbtest.Pool(t)
		cfg := settings.Defaults()
		cfg.Dandanplay.Token = "s3cret"
		cfg.CatalogSource = settings.CatalogSource{
			Kind: settings.KindJellyfin,
			Jellyfin: settings.Jellyfin{
				URL:           "http://jellyfin:8096",
				PublicURL:     "https://media.example.com/jellyfin",
				APIKey:        apiKey,
				Libraries:     []string{"番剧", "电影"},
				ListTimeout:   90 * time.Second,
				PosterTimeout: 15 * time.Second,
			},
		}
		cfg.Sync = settings.Sync{Interval: 1500 * time.Millisecond, KeepRuns: 35}
		initial, err := settingssvc.Bootstrap(t.Context(), pool, &cfg, testenv.Logger(t))
		if err != nil {
			t.Fatalf("Bootstrap: %v", err)
		}
		svc := settingssvc.NewService(pool, nil, initial, nil, testenv.Logger(t))

		srv := newServer(app.Handlers{
			Settings: settingshandler.NewHandler(svc, source.NewRegistry()),
		}, nil)

		rec := serve(t, srv, http.MethodGet, "/api/settings", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body)
		}
		want := `{
			"code": 0,
			"message": "ok",
			"data": {
				"dandanplayToken": "s3cret",
				"chConvert": "follow",
				"catalogSource": {
					"kind": "jellyfin",
					"url": "http://jellyfin:8096",
					"publicUrl": "https://media.example.com/jellyfin",
					"libraries": ["番剧", "电影"],
					"listTimeoutMs": 90000,
					"posterTimeoutMs": 15000,
					"apiKeyConfigured": true
				},
				"sync": {"intervalMs": 1500, "keepRuns": 35},
				"follow": {"scanIntervalMs": 60000, "checkIntervalMs": 43200000},
				"scheduledFetch": {"intervalMs": 43200000, "windowMs": 5184000000},
				"danmakuFile": {
					"extensions": [".xml", ".json"],
					"maxFiles": 50,
					"maxFileMb": 10,
					"maxUploadMb": 50,
					"seasonMaxFiles": 500,
					"seasonMaxUploadMb": 200
				},
				"sources": []
			}
		}`
		testutil.AssertJSON(t, rec.Body.Bytes(), want)
		if strings.Contains(rec.Body.String(), apiKey) {
			t.Errorf("GET /api/settings 泄露了 API Key：%s", rec.Body.String())
		}
	})
}

func TestSettingsDandanplayAndChConvertAPI(t *testing.T) {
	t.Parallel()
	env := testenv.New(t)
	srv := newServer(app.Handlers{
		Settings: settingshandler.NewHandler(env.Settings, source.NewRegistry()),
	}, nil)

	// 旧的 /api/ch-convert 独立端点已下线，返回 404
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		rec := serve(t, srv, method, "/api/ch-convert", `{"mode":"simplified"}`)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s /api/ch-convert status = %d, want 404", method, rec.Code)
		}
	}

	// PUT /api/settings/dandanplay：设置、修改、清空，均返回完整最新设置
	_, _, data := call(t, srv, http.MethodPut, "/api/settings/dandanplay", `{"token":"s3cret-._~1"}`, http.StatusOK)
	obj := decodeObject(t, data)
	testutil.AssertJSON(t, obj["dandanplayToken"], `"s3cret-._~1"`)
	testutil.AssertJSON(t, obj["chConvert"], `"follow"`)

	_, _, data = call(t, srv, http.MethodPut, "/api/settings/dandanplay", `{"token":""}`, http.StatusOK)
	testutil.AssertJSON(t, decodeObject(t, data)["dandanplayToken"], `null`)

	_, _, data = call(t, srv, http.MethodPut, "/api/settings/dandanplay", `{"token":"temp"}`, http.StatusOK)
	testutil.AssertJSON(t, decodeObject(t, data)["dandanplayToken"], `"temp"`)
	_, _, data = call(t, srv, http.MethodPut, "/api/settings/dandanplay", `{"token":null}`, http.StatusOK)
	testutil.AssertJSON(t, decodeObject(t, data)["dandanplayToken"], `null`)

	// PUT /api/settings/ch-convert：切换全部 4 种策略并返回完整设置
	for _, mode := range []string{"none", "simplified", "traditional", "follow"} {
		_, _, data = call(t, srv, http.MethodPut, "/api/settings/ch-convert", `{"mode":"`+mode+`"}`, http.StatusOK)
		testutil.AssertJSON(t, decodeObject(t, data)["chConvert"], `"`+mode+`"`)
	}

	assertAPIErrors(t, srv, []apiError{
		{http.MethodPut, "/api/settings/dandanplay", `{"token":"."}`, http.StatusBadRequest, settingssvc.ErrInvalidDandanplayTokenMessage},
		{http.MethodPut, "/api/settings/dandanplay", `{"token":".."}`, http.StatusBadRequest, settingssvc.ErrInvalidDandanplayTokenMessage},
		{http.MethodPut, "/api/settings/dandanplay", `{"token":"bad token"}`, http.StatusBadRequest, settingssvc.ErrInvalidDandanplayTokenMessage},
		{http.MethodPut, "/api/settings/dandanplay", `{"token":"a/b"}`, http.StatusBadRequest, settingssvc.ErrInvalidDandanplayTokenMessage},
		{http.MethodPut, "/api/settings/dandanplay", `{"token":123}`, http.StatusBadRequest, "请求参数错误"},
		{http.MethodPut, "/api/settings/ch-convert", `{}`, http.StatusBadRequest, "缺少 mode 参数"},
		{http.MethodPut, "/api/settings/ch-convert", `{"mode":""}`, http.StatusBadRequest, settingssvc.ErrInvalidChConvertModeMessage},
		{http.MethodPut, "/api/settings/ch-convert", `{"mode":"invalid"}`, http.StatusBadRequest, settingssvc.ErrInvalidChConvertModeMessage},
		{http.MethodPut, "/api/settings/ch-convert", `{"mode":1}`, http.StatusBadRequest, "请求参数错误"},
		{http.MethodPut, "/api/settings/ch-convert", `{`, http.StatusBadRequest, "请求参数错误"},
	})
}

// TestDandanTokenHotSwitchAndLogRedaction 验证：
//  1. 令牌无 → 有 → 换 → "api" → 清空免重启实时切换，不匹配路径一律返回 404 且携带 CORS 头；
//  2. 独立路径脱敏组件无锁读取内存快照，请求日志实时脱敏且绝不泄露真实令牌（含未经过前置中间件的 /dandanplay/* 路径）。
func TestDandanTokenHotSwitchAndLogRedaction(t *testing.T) {
	t.Parallel()
	env := testenv.New(t)
	testenv.SeedEpisodes(t, env.Pool)

	var logs testenv.LockedBuffer
	log := newJSONLogger(&logs)
	srv := newServerWithOptions(app.Handlers{
		Settings: settingshandler.NewHandler(env.Settings, source.NewRegistry()),
		Dandan:   dandanhandler.NewHandler(env.Dandan, env.Settings.DandanplayToken, log),
	}, log, server.Options{
		PathRedactor: dandanhandler.NewPathRedactor(env.Settings.DandanplayToken).Redact,
	})

	assertStatusAndCORS := func(target string, wantStatus int) {
		t.Helper()
		rec, _ := pluginGet(t, srv, target, nil)
		if rec.Code != wantStatus {
			t.Errorf("GET %s status = %d, want %d, body = %s", target, rec.Code, wantStatus, rec.Body)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
			t.Errorf("GET %s Access-Control-Allow-Origin = %q, want *", target, got)
		}
	}

	// 1. 初始空令牌：无令牌路径 200，带令牌路径 404 + CORS
	assertStatusAndCORS("/dandanplay/api/v2/related/1", http.StatusOK)
	assertStatusAndCORS("/dandanplay/unused/api/v2/related/1", http.StatusNotFound)

	// 2. 在线设置令牌 "s3cret"：新路径 200，无令牌与错令牌路径均 404 + CORS
	call(t, srv, http.MethodPut, "/api/settings/dandanplay", `{"token":"s3cret"}`, http.StatusOK)
	assertStatusAndCORS("/dandanplay/s3cret/api/v2/related/1", http.StatusOK)
	assertStatusAndCORS("/dandanplay/api/v2/related/1", http.StatusNotFound)
	assertStatusAndCORS("/dandanplay/wrong/api/v2/related/1", http.StatusNotFound)
	// 未经过 /api/v2 前置中间件的 /dandanplay/* 路径同样 404 + CORS 且正确脱敏
	assertStatusAndCORS("/dandanplay/s3cret/unregistered", http.StatusNotFound)

	// 3. 在线更换令牌为 "n3w_tok"：旧路径立即 404 + CORS，新路径 200
	call(t, srv, http.MethodPut, "/api/settings/dandanplay", `{"token":"n3w_tok"}`, http.StatusOK)
	assertStatusAndCORS("/dandanplay/s3cret/api/v2/related/1", http.StatusNotFound)
	assertStatusAndCORS("/dandanplay/n3w_tok/api/v2/related/1", http.StatusOK)

	// 4. 在线更换令牌为字面量 "api"：/dandanplay/api/api/v2/* 放行，/dandanplay/api/v2/* 404
	call(t, srv, http.MethodPut, "/api/settings/dandanplay", `{"token":"api"}`, http.StatusOK)
	assertStatusAndCORS("/dandanplay/api/api/v2/related/1", http.StatusOK)
	assertStatusAndCORS("/dandanplay/api/v2/related/1", http.StatusNotFound)

	// 5. 在线清空令牌：无令牌路径恢复 200，带令牌路径 404 + CORS
	call(t, srv, http.MethodPut, "/api/settings/dandanplay", `{"token":""}`, http.StatusOK)
	assertStatusAndCORS("/dandanplay/api/v2/related/1", http.StatusOK)
	assertStatusAndCORS("/dandanplay/unused/api/v2/related/1", http.StatusNotFound)

	// 日志中绝不泄露任何有效期间的真实令牌值
	rawLogs := logs.String()
	for _, secret := range []string{"s3cret", "n3w_tok"} {
		if strings.Contains(rawLogs, secret) {
			t.Errorf("请求日志泄露了令牌 %q：\n%s", secret, rawLogs)
		}
	}
	if !strings.Contains(rawLogs, `"/dandanplay/{token}/api/v2/related/1"`) {
		t.Errorf("请求日志缺少脱敏后的有效路径：\n%s", rawLogs)
	}
	if !strings.Contains(rawLogs, `"/dandanplay/{token}/unregistered"`) {
		t.Errorf("请求日志缺少未匹配路径的脱敏记录：\n%s", rawLogs)
	}
}

// TestDandanTokenAndRedactionSurviveDBOutage 验证令牌校验与日志脱敏均直接读内存快照：
// 即使数据库临时不可用，鉴权拦截与路径脱敏仍正常工作且绝不泄露真实令牌。
func TestDandanTokenAndRedactionSurviveDBOutage(t *testing.T) {
	t.Parallel()
	const token = "db_down_secret"
	env := testenv.New(t)
	if err := env.Settings.UpdateDandanplay(t.Context(), token); err != nil {
		t.Fatal(err)
	}
	env.Pool.Close()

	var logs testenv.LockedBuffer
	log := newJSONLogger(&logs)
	srv := newServerWithOptions(app.Handlers{
		Dandan: dandanhandler.NewHandler(env.Dandan, env.Settings.DandanplayToken, log),
	}, log, server.Options{
		PathRedactor: dandanhandler.NewPathRedactor(env.Settings.DandanplayToken).Redact,
	})

	// 错令牌与无令牌仍按内存快照正常返回 404 + CORS，不因 DB 宕机触发 500
	if rec, _ := pluginGet(t, srv, "/dandanplay/wrong/api/v2/related/1", nil); rec.Code != http.StatusNotFound || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("wrong token during DB outage = (%d, cors=%q), want (404, *)", rec.Code, rec.Header().Get("Access-Control-Allow-Origin"))
	}
	// 正确令牌的纯内存接口 related 照常 200，访问 DB 的 comment 返回 500 + CORS，日志全程脱敏
	if rec, _ := pluginGet(t, srv, "/dandanplay/"+token+"/api/v2/related/1", nil); rec.Code != http.StatusOK {
		t.Errorf("related during DB outage status = %d, want 200", rec.Code)
	}
	if rec, _ := pluginGet(t, srv, "/dandanplay/"+token+"/api/v2/comment/1", nil); rec.Code != http.StatusInternalServerError || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("comment during DB outage = (%d, cors=%q), want (500, *)", rec.Code, rec.Header().Get("Access-Control-Allow-Origin"))
	}
	if strings.Contains(logs.String(), token) {
		t.Errorf("数据库故障期间日志泄露了令牌：%s", logs.String())
	}
	if !strings.Contains(logs.String(), `"/dandanplay/{token}/api/v2/comment/1"`) {
		t.Errorf("数据库故障期间日志未脱敏路径：%s", logs.String())
	}
}

// TestChConvertHotEffectOnDandanAndMergedExport 验证通过 PUT /api/settings/ch-convert 切换策略后：
//  1. 弹弹 API 输出（含动画疯 [Gamer] 前缀、跨源去重后转换）立即按新策略生效；
//  2. 合并导出（?merged=true）立即按新策略生效；
//  3. 管理界面查看弹幕与原始导出始终保留原字形。
func TestChConvertHotEffectOnDandanAndMergedExport(t *testing.T) {
	t.Parallel()
	bahaAdapter := &testenv.FakeLinkAdapter{
		AdapterID:   "bahamut",
		DisplayName: "动画疯",
		Prefix:      "bahamut://",
		Videos: map[string]source.Fetched{
			"ep1": {
				Title: "動畫瘋 [1]",
				Danmaku: []danmaku.Danmaku{
					{Platform: danmaku.PlatformBahamut, SourceID: "101", TimeMs: 1000, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "動畫瘋簽到"},
					{Platform: danmaku.PlatformBahamut, SourceID: "102", TimeMs: 2000, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "劇透警告"},
				},
			},
		},
	}
	biliAdapter := &testenv.FakeLinkAdapter{
		AdapterID:   "bilibili",
		DisplayName: "B 站",
		Prefix:      "bilibili://",
		Videos: map[string]source.Fetched{
			"ep1": {
				Title: "B 站 [1]",
				Danmaku: []danmaku.Danmaku{
					{Platform: danmaku.PlatformBilibili, SourceID: "201", TimeMs: 1000, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "动画疯签到"},
					{Platform: danmaku.PlatformBilibili, SourceID: "202", TimeMs: 1500, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "B站弹幕"},
					{Platform: danmaku.PlatformBilibili, SourceID: "203", TimeMs: 3000, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "剧透警告"},
				},
			},
		},
	}
	env := testenv.New(t, bahaAdapter, biliAdapter)
	testenv.SeedEpisodes(t, env.Pool)

	bahaBinding, err := env.Bindings.Create(t.Context(), 1, "bahamut://ep1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.Bindings.Create(t.Context(), 1, "bilibili://ep1"); err != nil {
		t.Fatal(err)
	}

	srv := newServer(app.Handlers{
		Settings:  settingshandler.NewHandler(env.Settings, source.NewRegistry(bahaAdapter, biliAdapter)),
		Binding:   bindinghandler.NewHandler(env.Bindings, env.Settings.DanmakuFile),
		BlockWord: blockwordhandler.NewHandler(env.BlockedWords),
		Export:    exporthandler.NewHandler(env.Export),
		Dandan:    dandanhandler.NewHandler(env.Dandan, env.Settings.DandanplayToken, slog.New(slog.DiscardHandler)),
	}, nil)

	call(t, srv, http.MethodPost, "/api/blocked-words", `{"kind":"keyword","pattern":"剧透"}`, http.StatusCreated)

	fetchComments := func(query string) ([]string, []string) {
		t.Helper()
		rec, body := pluginGet(t, srv, "/dandanplay/api/v2/comment/1"+query, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET comment%s: status %d, body %s", query, rec.Code, body)
		}
		var resp struct {
			Count    int `json:"count"`
			Comments []struct {
				P string `json:"p"`
				M string `json:"m"`
			} `json:"comments"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Count != len(resp.Comments) {
			t.Errorf("count = %d, len = %d", resp.Count, len(resp.Comments))
		}
		ms := make([]string, len(resp.Comments))
		prefixes := make([]string, len(resp.Comments))
		for i, c := range resp.Comments {
			ms[i] = c.M
			prefixes[i] = strings.Split(c.P, ",")[3]
		}
		return ms, prefixes
	}

	orig := []string{"動畫瘋簽到", "B站弹幕", "劇透警告"}
	simp := []string{"动画疯签到", "B站弹幕", "剧透警告"}
	trad := []string{"動畫瘋簽到", "B站彈幕", "劇透警告"}

	// 1. 默认 follow
	gotM, gotP := fetchComments("")
	if diff := cmp.Diff(orig, gotM); diff != "" {
		t.Errorf("follow + empty texts (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"[Gamer]", "[BiliBili]", "[Gamer]"}, gotP); diff != "" {
		t.Errorf("prefixes (-want +got):\n%s", diff)
	}
	for _, q := range []string{"?chConvert=0", "?chConvert=", "?chConvert=abc"} {
		gotM, _ = fetchComments(q)
		if diff := cmp.Diff(orig, gotM); diff != "" {
			t.Errorf("follow query=%q texts (-want +got):\n%s", q, diff)
		}
	}
	gotM, _ = fetchComments("?chConvert=1")
	if diff := cmp.Diff(simp, gotM); diff != "" {
		t.Errorf("follow + chConvert=1 texts (-want +got):\n%s", diff)
	}
	gotM, _ = fetchComments("?chConvert=2")
	if diff := cmp.Diff(trad, gotM); diff != "" {
		t.Errorf("follow + chConvert=2 texts (-want +got):\n%s", diff)
	}

	// 2. simplified：弹弹 API 与合并导出均立即转简体
	call(t, srv, http.MethodPut, "/api/settings/ch-convert", `{"mode":"simplified"}`, http.StatusOK)
	for _, q := range []string{"", "?chConvert=0", "?chConvert=1", "?chConvert=2", "?chConvert=", "?chConvert=abc"} {
		gotM, _ = fetchComments(q)
		if diff := cmp.Diff(simp, gotM); diff != "" {
			t.Errorf("simplified query=%q texts (-want +got):\n%s", q, diff)
		}
	}
	mergedSimp := serve(t, srv, http.MethodGet, "/api/episodes/1/export?merged=true", "")
	if mergedSimp.Code != http.StatusOK || !strings.Contains(mergedSimp.Body.String(), "动画疯签到") {
		t.Errorf("merged export under simplified = (%d, %s), want 简体", mergedSimp.Code, mergedSimp.Body)
	}

	// 3. none：一律原文
	call(t, srv, http.MethodPut, "/api/settings/ch-convert", `{"mode":"none"}`, http.StatusOK)
	for _, q := range []string{"", "?chConvert=0", "?chConvert=1", "?chConvert=2"} {
		gotM, _ = fetchComments(q)
		if diff := cmp.Diff(orig, gotM); diff != "" {
			t.Errorf("none query=%q texts (-want +got):\n%s", q, diff)
		}
	}

	// 4. traditional：弹弹 API 与合并导出均立即转繁体
	call(t, srv, http.MethodPut, "/api/settings/ch-convert", `{"mode":"traditional"}`, http.StatusOK)
	for _, q := range []string{"", "?chConvert=0", "?chConvert=1", "?chConvert=2"} {
		gotM, _ = fetchComments(q)
		if diff := cmp.Diff(trad, gotM); diff != "" {
			t.Errorf("traditional query=%q texts (-want +got):\n%s", q, diff)
		}
	}
	mergedTrad := serve(t, srv, http.MethodGet, "/api/episodes/1/export?merged=true", "")
	if mergedTrad.Code != http.StatusOK || !strings.Contains(mergedTrad.Body.String(), "B站彈幕") {
		t.Errorf("merged export under traditional = (%d, %s), want 繁体", mergedTrad.Code, mergedTrad.Body)
	}

	// 5. 管理界面查看弹幕与原始导出保留原文
	call(t, srv, http.MethodPut, "/api/settings/ch-convert", `{"mode":"simplified"}`, http.StatusOK)
	_, _, viewData := call(t, srv, http.MethodGet, "/api/bindings/1/danmaku", "", http.StatusOK)
	if !strings.Contains(string(viewData), "動畫瘋簽到") {
		t.Errorf("GET /api/bindings/%d/danmaku should keep original Traditional text, got: %s", bahaBinding.ID, viewData)
	}
	rec := serve(t, srv, http.MethodGet, "/api/bindings/1/export", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "動畫瘋簽到") {
		t.Errorf("GET /api/bindings/1/export status=%d body=%s, want original Traditional text", rec.Code, rec.Body.String())
	}
}

func TestSourceAuthCheck(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	srv := newServer(app.Handlers{
		Sources: sourcehandler.NewHandler(source.NewRegistry(
			&testenv.FakeCollector{AdapterID: "plain", DisplayName: "不支持检测"},
			fakeAuthAdapter{
				id: "bili", name: "B 站", auth: &source.AuthStatus{Configured: true},
				check: func(context.Context) (*source.AuthStatus, error) {
					return &source.AuthStatus{Configured: true, Health: "valid", Detail: "登录态有效", CheckedAt: &now}, nil
				},
			},
		)),
	}, nil)

	rec := serve(t, srv, http.MethodPost, "/api/sources/bili/auth-check", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body)
	}
	testutil.AssertJSON(t, rec.Body.Bytes(), `{"code":0,"message":"ok","data":{"configured":true,"detail":"登录态有效","health":"valid","checkedAt":"2026-12-16T12:00:00Z","checkable":true}}`)

	if rec := serve(t, srv, http.MethodPost, "/api/sources/plain/auth-check", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("unsupported status = %d, want 400", rec.Code)
	}
	if rec := serve(t, srv, http.MethodPost, "/api/sources/missing/auth-check", ""); rec.Code != http.StatusNotFound {
		t.Errorf("missing status = %d, want 404", rec.Code)
	}
}

func TestSourceSearch(t *testing.T) {
	t.Parallel()
	searcher := &testenv.FakeSearcher{
		AdapterID:   "dandanplay",
		DisplayName: "弹弹play",
		Auth:        &source.AuthStatus{Configured: true},
		Works: []source.SearchWork{
			{WorkID: "17617", Title: "葬送的芙莉莲", Type: "TV动画", EpisodeCount: 28, StartDate: "2023-09-29"},
			{WorkID: "18000", Title: "葬送的芙莉莲 特别篇"},
		},
		EpisodesByWork: map[string][]source.WorkEpisode{
			"17617": {
				{Group: "MAIN", GroupLabel: "本篇", EpisodeNumber: "1", Title: "第1话 冒险的终点", Target: "ep:frieren-1"},
				{Group: "SPECIAL", GroupLabel: "特别篇", EpisodeNumber: "S1", Title: "番外篇", Target: "ep:frieren-s1"},
			},
		},
	}
	errSearcher := &testenv.FakeSearcher{
		AdapterID:   "broken",
		DisplayName: "故障源",
		SearchErr:   &source.Error{Kind: source.AuthRequired, Message: "凭据无效"},
		EpisodesErr: &source.Error{Kind: source.Upstream, Message: "上游异常"},
	}

	srv := newServer(app.Handlers{
		Sources: sourcehandler.NewHandler(source.NewRegistry(
			&testenv.FakeCollector{AdapterID: "nosearch", DisplayName: "不支持搜索"},
			searcher,
			errSearcher,
		)),
	}, nil)

	t.Run("搜索作品返回结构化结果与空数组", func(t *testing.T) {
		rec := serve(t, srv, http.MethodGet, "/api/sources/dandanplay/search?q=芙莉莲", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body)
		}
		testutil.AssertJSON(t, rec.Body.Bytes(), `{"code":0,"message":"ok","data":{"items":[`+
			`{"workId":"17617","title":"葬送的芙莉莲","type":"TV动画","episodeCount":28,"startDate":"2023-09-29"},`+
			`{"workId":"18000","title":"葬送的芙莉莲 特别篇"}`+
			`]}}`)

		recEmpty := serve(t, srv, http.MethodGet, "/api/sources/dandanplay/search?q=不存在的作品", "")
		if recEmpty.Code != http.StatusOK {
			t.Fatalf("empty status = %d, want 200, body = %s", recEmpty.Code, recEmpty.Body)
		}
		testutil.AssertJSON(t, recEmpty.Body.Bytes(), `{"code":0,"message":"ok","data":{"items":[]}}`)
	})

	t.Run("搜索参数校验与错误映射", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			path string
			want int
		}{
			{"空关键词 400", "/api/sources/dandanplay/search?q=%20%20", http.StatusBadRequest},
			{"缺少关键词 400", "/api/sources/dandanplay/search", http.StatusBadRequest},
			{"源不存在 404", "/api/sources/missing/search?q=test", http.StatusNotFound},
			{"源不支持搜索 400", "/api/sources/nosearch/search?q=test", http.StatusBadRequest},
			{"鉴权失败 502", "/api/sources/broken/search?q=test", http.StatusBadGateway},
		} {
			t.Run(tc.name, func(t *testing.T) {
				rec := serve(t, srv, http.MethodGet, tc.path, "")
				if rec.Code != tc.want {
					t.Errorf("GET %s status = %d, want %d, body = %s", tc.path, rec.Code, tc.want, rec.Body)
				}
			})
		}
	})

	t.Run("展开作品分集列表与错误映射", func(t *testing.T) {
		rec := serve(t, srv, http.MethodGet, "/api/sources/dandanplay/search/17617/episodes", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body)
		}
		testutil.AssertJSON(t, rec.Body.Bytes(), `{"code":0,"message":"ok","data":{"items":[`+
			`{"group":"MAIN","groupLabel":"本篇","episodeNumber":"1","title":"第1话 冒险的终点","target":"ep:frieren-1"},`+
			`{"group":"SPECIAL","groupLabel":"特别篇","episodeNumber":"S1","title":"番外篇","target":"ep:frieren-s1"}`+
			`]}}`)

		for _, tc := range []struct {
			name string
			path string
			want int
		}{
			{"作品不存在 422", "/api/sources/dandanplay/search/99999/episodes", http.StatusUnprocessableEntity},
			{"作品 ID 非法 400", "/api/sources/dandanplay/search/bad/episodes", http.StatusBadRequest},
			{"源不存在 404", "/api/sources/missing/search/17617/episodes", http.StatusNotFound},
			{"源不支持搜索 400", "/api/sources/nosearch/search/17617/episodes", http.StatusBadRequest},
			{"上游失败 502", "/api/sources/broken/search/17617/episodes", http.StatusBadGateway},
		} {
			t.Run(tc.name, func(t *testing.T) {
				rec := serve(t, srv, http.MethodGet, tc.path, "")
				if rec.Code != tc.want {
					t.Errorf("GET %s status = %d, want %d, body = %s", tc.path, rec.Code, tc.want, rec.Body)
				}
			})
		}
	})
}

func TestResolveSourceLink(t *testing.T) {
	t.Parallel()
	const bgmLink = "https://bgm.tv/subject/400602"
	animekoRef := testenv.FakeSearchCollectionRef("400602", "MAIN")
	dandanRef := testenv.FakeSearchCollectionRef("17617", "MAIN")

	linkOnly := &testenv.FakeLinkAdapter{AdapterID: "linkonly", DisplayName: "仅单集源", Prefix: "ep-only/"}
	animeko := &testenv.FakeSearcher{
		AdapterID:      "animeko",
		DisplayName:    "Animeko",
		SharedPrefixes: []string{"https://bgm.tv/subject/"},
		LinkCollections: map[string][]source.CollectionCandidate{
			bgmLink: {{Kind: "MAIN", Ref: animekoRef}},
		},
		Collections: map[string]source.Collection{
			"400602:MAIN": {
				Title: "剧场版 铃芽之旅",
				Items: []source.CollectionItem{
					{Ref: source.Ref(`{"name":"ani-1"}`), Number: 1, Label: "剧场版 铃芽之旅 / 正片"},
				},
			},
		},
	}
	dandan := &testenv.FakeSearcher{
		AdapterID:      "dandanplay",
		DisplayName:    "弹弹play",
		Auth:           &source.AuthStatus{Configured: true},
		SharedPrefixes: []string{"https://bgm.tv/subject/"},
		LinkCollections: map[string][]source.CollectionCandidate{
			bgmLink: {{Kind: "MAIN", Ref: dandanRef}},
		},
		Collections: map[string]source.Collection{
			"17617:MAIN": {
				Title: "铃芽之旅",
				Items: []source.CollectionItem{
					{Ref: source.Ref(`{"name":"dd-1"}`), Number: 1, Label: "铃芽之旅 / 剧场版"},
				},
			},
		},
	}
	broken := &testenv.FakeCollector{
		AdapterID:   "broken",
		DisplayName: "故障源",
		ListErr:     &source.Error{Kind: source.Upstream, Message: "上游异常"},
	}

	srv := newServer(app.Handlers{
		Sources: sourcehandler.NewHandler(source.NewRegistry(
			linkOnly,
			&fakeAdapter{},
			animeko,
			dandan,
			broken,
		)),
	}, nil)

	t.Run("单集链接返回 episode", func(t *testing.T) {
		rec := serve(t, srv, http.MethodPost, "/api/sources/resolve-link", `{"link":" ep-only/mv1 "}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body)
		}
		testutil.AssertJSON(t, rec.Body.Bytes(), `{"code":0,"message":"ok","data":{"kind":"episode","adapter":"linkonly","target":"ep:mv1"}}`)
	})

	t.Run("单源合集链接展开分组列表", func(t *testing.T) {
		rec := serve(t, srv, http.MethodPost, "/api/sources/resolve-link", `{"link":"fakelist/movie"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body)
		}
		testutil.AssertJSON(t, rec.Body.Bytes(), `{"code":0,"message":"ok","data":{`+
			`"kind":"collection","adapter":"fake","adapterName":"假源","title":"合集 movie",`+
			`"groups":[{"group":"list","groupLabel":"假合集 movie","items":[`+
			`{"episodeNumber":"1","title":"movie1","target":"ep:movie1"},`+
			`{"episodeNumber":"2","title":"movie2","target":"ep:movie2"},`+
			`{"episodeNumber":"SP","title":"moviesp","target":"ep:moviesp"}`+
			`]}]}}`)
	})

	t.Run("多源共享链接零上游请求返回 adapters，显式指定 adapter 直达展开", func(t *testing.T) {
		rec := serve(t, srv, http.MethodPost, "/api/sources/resolve-link", `{"link":"`+bgmLink+`"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body)
		}
		testutil.AssertJSON(t, rec.Body.Bytes(), `{"code":0,"message":"ok","data":{`+
			`"kind":"adapters","adapters":[{"id":"animeko","name":"Animeko"},{"id":"dandanplay","name":"弹弹play"}]}}`)
		if animeko.ParseCount() != 0 || dandan.ParseCount() != 0 {
			t.Errorf("ambiguous link must not call upstream, got parses=(%d, %d)", animeko.ParseCount(), dandan.ParseCount())
		}

		recAni := serve(t, srv, http.MethodPost, "/api/sources/resolve-link", `{"link":"`+bgmLink+`","adapter":"animeko"}`)
		if recAni.Code != http.StatusOK {
			t.Fatalf("explicit animeko status = %d, want 200, body = %s", recAni.Code, recAni.Body)
		}
		testutil.AssertJSON(t, recAni.Body.Bytes(), `{"code":0,"message":"ok","data":{`+
			`"kind":"collection","adapter":"animeko","adapterName":"Animeko","title":"剧场版 铃芽之旅",`+
			`"groups":[{"group":"MAIN","groupLabel":"本篇","items":[{"episodeNumber":"1","title":"正片","target":"ep:ani-1"}]}]}}`)
	})

	t.Run("参数校验与错误状态码映射", func(t *testing.T) {
		assertAPIErrors(t, srv, []apiError{
			{http.MethodPost, "/api/sources/resolve-link", `{"link":"  "}`, http.StatusBadRequest, "请粘贴链接"},
			{http.MethodPost, "/api/sources/resolve-link", `{"link":"https://example.com/unknown"}`, http.StatusBadRequest, "无法识别的链接"},
			{http.MethodPost, "/api/sources/resolve-link", `{"link":"` + bgmLink + `","adapter":"missing"}`, http.StatusNotFound, "找不到这个弹幕源"},
			{http.MethodPost, "/api/sources/resolve-link", `{"link":"` + bgmLink + `","adapter":"linkonly"}`, http.StatusBadRequest, "该弹幕源不支持合集链接解析"},
			{http.MethodPost, "/api/sources/resolve-link", `{"link":"fakelist/gone"}`, http.StatusUnprocessableEntity, "合集不存在或已删除"},
			{http.MethodPost, "/api/sources/resolve-link", `{"link":"list/x","adapter":"broken"}`, http.StatusBadGateway, "上游异常"},
		})
	})
}

func TestSettingsScheduledFetchAndFollowAPI(t *testing.T) {
	t.Parallel()
	env := testenv.New(t)
	var sfWakes, followWakes atomic.Int32
	env.Settings.Subscribe(settingssvc.GroupScheduledFetch, func(settingssvc.Snapshot) { sfWakes.Add(1) })
	env.Settings.Subscribe(settingssvc.GroupFollow, func(settingssvc.Snapshot) { followWakes.Add(1) })

	srv := newServer(app.Handlers{
		Settings: settingshandler.NewHandler(env.Settings, source.NewRegistry()),
	}, nil)

	// PUT /api/settings/scheduled-fetch：修改间隔与窗口、设为 0 关闭、毫秒精度均返回最新完整系统设置并触发本机唤醒
	_, _, data := call(t, srv, http.MethodPut, "/api/settings/scheduled-fetch", `{"intervalMs":21600000,"windowMs":2592000000}`, http.StatusOK)
	obj := decodeObject(t, data)
	testutil.AssertJSON(t, obj["scheduledFetch"], `{"intervalMs":21600000,"windowMs":2592000000}`)
	testutil.AssertJSON(t, obj["follow"], `{"scanIntervalMs":60000,"checkIntervalMs":43200000}`)
	if got := sfWakes.Load(); got != 1 {
		t.Errorf("scheduled_fetch wakes = %d, want 1", got)
	}

	_, _, data = call(t, srv, http.MethodPut, "/api/settings/scheduled-fetch", `{"intervalMs":1500,"windowMs":0}`, http.StatusOK)
	testutil.AssertJSON(t, decodeObject(t, data)["scheduledFetch"], `{"intervalMs":1500,"windowMs":0}`)
	if got := sfWakes.Load(); got != 2 {
		t.Errorf("scheduled_fetch wakes = %d, want 2", got)
	}

	// PUT /api/settings/follow：修改扫描间隔与检查周期，返回最新完整系统设置并触发本机唤醒
	_, _, data = call(t, srv, http.MethodPut, "/api/settings/follow", `{"scanIntervalMs":120000,"checkIntervalMs":21600000}`, http.StatusOK)
	obj = decodeObject(t, data)
	testutil.AssertJSON(t, obj["follow"], `{"scanIntervalMs":120000,"checkIntervalMs":21600000}`)
	testutil.AssertJSON(t, obj["scheduledFetch"], `{"intervalMs":1500,"windowMs":0}`)
	if got := followWakes.Load(); got != 1 {
		t.Errorf("follow wakes = %d, want 1", got)
	}

	_, _, data = call(t, srv, http.MethodPut, "/api/settings/follow", `{"scanIntervalMs":500,"checkIntervalMs":3600250}`, http.StatusOK)
	testutil.AssertJSON(t, decodeObject(t, data)["follow"], `{"scanIntervalMs":500,"checkIntervalMs":3600250}`)
	if got := followWakes.Load(); got != 2 {
		t.Errorf("follow wakes = %d, want 2", got)
	}

	// 边界校验：缺字段、<= 0、负数、溢出、非整数均返回 400 且不触发唤醒
	assertAPIErrors(t, srv, []apiError{
		{http.MethodPut, "/api/settings/scheduled-fetch", `{"windowMs":86400000}`, http.StatusBadRequest, "缺少 intervalMs 参数"},
		{http.MethodPut, "/api/settings/scheduled-fetch", `{"intervalMs":3600000}`, http.StatusBadRequest, "缺少 windowMs 参数"},
		{http.MethodPut, "/api/settings/scheduled-fetch", `{"intervalMs":0,"windowMs":86400000}`, http.StatusBadRequest, settingssvc.ErrInvalidScheduledFetchIntervalMessage},
		{http.MethodPut, "/api/settings/scheduled-fetch", `{"intervalMs":-1,"windowMs":86400000}`, http.StatusBadRequest, settingssvc.ErrInvalidScheduledFetchIntervalMessage},
		{http.MethodPut, "/api/settings/scheduled-fetch", `{"intervalMs":2000000000000,"windowMs":86400000}`, http.StatusBadRequest, settingssvc.ErrInvalidScheduledFetchIntervalMessage},
		{http.MethodPut, "/api/settings/scheduled-fetch", `{"intervalMs":9223372036855,"windowMs":86400000}`, http.StatusBadRequest, settingssvc.ErrInvalidScheduledFetchIntervalMessage},
		{http.MethodPut, "/api/settings/scheduled-fetch", `{"intervalMs":3600000,"windowMs":-1}`, http.StatusBadRequest, settingssvc.ErrInvalidScheduledFetchWindowMessage},
		{http.MethodPut, "/api/settings/scheduled-fetch", `{"intervalMs":3600000,"windowMs":9223372036855}`, http.StatusBadRequest, settingssvc.ErrInvalidScheduledFetchWindowMessage},
		{http.MethodPut, "/api/settings/scheduled-fetch", `{"intervalMs":1.5,"windowMs":0}`, http.StatusBadRequest, "请求参数错误"},
		{http.MethodPut, "/api/settings/scheduled-fetch", `{"intervalMs":"bad","windowMs":0}`, http.StatusBadRequest, "请求参数错误"},
		{http.MethodPut, "/api/settings/follow", `{"checkIntervalMs":3600000}`, http.StatusBadRequest, "缺少 scanIntervalMs 参数"},
		{http.MethodPut, "/api/settings/follow", `{"scanIntervalMs":60000}`, http.StatusBadRequest, "缺少 checkIntervalMs 参数"},
		{http.MethodPut, "/api/settings/follow", `{"scanIntervalMs":0,"checkIntervalMs":3600000}`, http.StatusBadRequest, settingssvc.ErrInvalidFollowScanIntervalMessage},
		{http.MethodPut, "/api/settings/follow", `{"scanIntervalMs":-5,"checkIntervalMs":3600000}`, http.StatusBadRequest, settingssvc.ErrInvalidFollowScanIntervalMessage},
		{http.MethodPut, "/api/settings/follow", `{"scanIntervalMs":9223372036855,"checkIntervalMs":3600000}`, http.StatusBadRequest, settingssvc.ErrInvalidFollowScanIntervalMessage},
		{http.MethodPut, "/api/settings/follow", `{"scanIntervalMs":60000,"checkIntervalMs":0}`, http.StatusBadRequest, settingssvc.ErrInvalidFollowCheckIntervalMessage},
		{http.MethodPut, "/api/settings/follow", `{"scanIntervalMs":60000,"checkIntervalMs":-1}`, http.StatusBadRequest, settingssvc.ErrInvalidFollowCheckIntervalMessage},
		{http.MethodPut, "/api/settings/follow", `{"scanIntervalMs":60000,"checkIntervalMs":9223372036855}`, http.StatusBadRequest, settingssvc.ErrInvalidFollowCheckIntervalMessage},
		{http.MethodPut, "/api/settings/follow", `{`, http.StatusBadRequest, "请求参数错误"},
	})
	if sfWakes.Load() != 2 || followWakes.Load() != 2 {
		t.Errorf("invalid requests triggered wakes: got (%d, %d), want (2, 2)", sfWakes.Load(), followWakes.Load())
	}
}

func TestSettingsSourceBilibiliAPI(t *testing.T) {
	t.Parallel()
	const secretCookie = "9f8e7d6c%2C1799999999%2C12345*b2"
	env := testenv.New(t)
	srv := newServer(app.Handlers{
		Settings: settingshandler.NewHandler(env.Settings, source.NewRegistry(
			fakeAuthAdapter{id: "bilibili", name: "B 站", auth: &source.AuthStatus{Configured: false}},
		)),
	}, nil)

	// 1. 设置新 SESSDATA 与参数：返回完整最新系统设置且绝不回传明文
	_, _, data := call(t, srv, http.MethodPut, "/api/settings/sources/bilibili",
		`{"sessdata":"`+secretCookie+`","requestsPerSecond":1.5,"burst":4,"fetchConcurrency":6,"requestTimeoutMs":12500}`,
		http.StatusOK)
	if strings.Contains(string(data), secretCookie) {
		t.Fatalf("PUT /api/settings/sources/bilibili 响应泄露了 SESSDATA：%s", string(data))
	}
	wantBili := `[{
		"id": "bilibili",
		"name": "B 站",
		"capabilities": {"link": false, "collectionLink": false, "search": false},
		"auth": {"configured": false, "checkable": true},
		"bilibili": {
			"sessdataConfigured": true,
			"requestsPerSecond": 1.5,
			"burst": 4,
			"fetchConcurrency": 6,
			"requestTimeoutMs": 12500
		}
	}]`
	testutil.AssertJSON(t, decodeObject(t, data)["sources"], wantBili)

	// 2. 省略 sessdata 与传 sessdata: null 均保持已保存的 SESSDATA 不变
	for _, body := range []string{
		`{"requestsPerSecond":2,"burst":5,"fetchConcurrency":8,"requestTimeoutMs":15000}`,
		`{"sessdata":null,"requestsPerSecond":2.5,"burst":6,"fetchConcurrency":9,"requestTimeoutMs":20000}`,
	} {
		_, _, data = call(t, srv, http.MethodPut, "/api/settings/sources/bilibili", body, http.StatusOK)
		if !strings.Contains(string(decodeObject(t, data)["sources"]), `"sessdataConfigured":true`) {
			t.Fatalf("保持原值更新后 sessdataConfigured 不为 true：%s", data)
		}
	}
	stored := env.Settings.Current().Sources.Bilibili
	if stored.Sessdata != secretCookie {
		t.Fatalf("省略/null 更新不应改动库内 sessdata，got %q", stored.Sessdata)
	}

	// 3. 传空串显式清空 SESSDATA
	_, _, data = call(t, srv, http.MethodPut, "/api/settings/sources/bilibili",
		`{"sessdata":"","requestsPerSecond":3,"burst":10,"fetchConcurrency":10,"requestTimeoutMs":10000}`,
		http.StatusOK)
	if !strings.Contains(string(decodeObject(t, data)["sources"]), `"sessdataConfigured":false`) {
		t.Fatalf("清空后 sessdataConfigured 不为 false：%s", data)
	}
	stored = env.Settings.Current().Sources.Bilibili
	if stored.Sessdata != "" {
		t.Fatalf("清空后库内 sessdata 应为空，got %q", stored.Sessdata)
	}

	// 4. 参数边界校验返回 400 且错误消息绝不回显非法 SESSDATA 值
	const badSecret = "bad-secret;value=1"
	badRec := serve(t, srv, http.MethodPut, "/api/settings/sources/bilibili",
		`{"sessdata":"`+badSecret+`","requestsPerSecond":3,"burst":10,"fetchConcurrency":10,"requestTimeoutMs":10000}`)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("bad sessdata status = %d, want 400, body = %s", badRec.Code, badRec.Body)
	}
	if strings.Contains(badRec.Body.String(), badSecret) {
		t.Errorf("错误响应泄露了非法 SESSDATA：%s", badRec.Body.String())
	}

	assertAPIErrors(t, srv, []apiError{
		{http.MethodPut, "/api/settings/sources/bilibili", `{"sessdata":"a b","requestsPerSecond":3,"burst":10,"fetchConcurrency":10,"requestTimeoutMs":10000}`, http.StatusBadRequest, settingssvc.ErrInvalidBilibiliSessdataMessage},
		{http.MethodPut, "/api/settings/sources/bilibili", `{"burst":10,"fetchConcurrency":10,"requestTimeoutMs":10000}`, http.StatusBadRequest, "缺少 requestsPerSecond 参数"},
		{http.MethodPut, "/api/settings/sources/bilibili", `{"requestsPerSecond":0,"burst":10,"fetchConcurrency":10,"requestTimeoutMs":10000}`, http.StatusBadRequest, settingssvc.ErrInvalidRequestsPerSecondMessage},
		{http.MethodPut, "/api/settings/sources/bilibili", `{"requestsPerSecond":-1,"burst":10,"fetchConcurrency":10,"requestTimeoutMs":10000}`, http.StatusBadRequest, settingssvc.ErrInvalidRequestsPerSecondMessage},
		{http.MethodPut, "/api/settings/sources/bilibili", `{"requestsPerSecond":3,"fetchConcurrency":10,"requestTimeoutMs":10000}`, http.StatusBadRequest, "缺少 burst 参数"},
		{http.MethodPut, "/api/settings/sources/bilibili", `{"requestsPerSecond":3,"burst":0,"fetchConcurrency":10,"requestTimeoutMs":10000}`, http.StatusBadRequest, settingssvc.ErrInvalidBurstMessage},
		{http.MethodPut, "/api/settings/sources/bilibili", `{"requestsPerSecond":3,"burst":10,"requestTimeoutMs":10000}`, http.StatusBadRequest, "缺少 fetchConcurrency 参数"},
		{http.MethodPut, "/api/settings/sources/bilibili", `{"requestsPerSecond":3,"burst":10,"fetchConcurrency":0,"requestTimeoutMs":10000}`, http.StatusBadRequest, settingssvc.ErrInvalidFetchConcurrencyMessage},
		{http.MethodPut, "/api/settings/sources/bilibili", `{"requestsPerSecond":3,"burst":10,"fetchConcurrency":10}`, http.StatusBadRequest, "缺少 requestTimeoutMs 参数"},
		{http.MethodPut, "/api/settings/sources/bilibili", `{"requestsPerSecond":3,"burst":10,"fetchConcurrency":10,"requestTimeoutMs":0}`, http.StatusBadRequest, settingssvc.ErrInvalidRequestTimeoutMessage},
		{http.MethodPut, "/api/settings/sources/bilibili", `{"requestsPerSecond":3,"burst":10,"fetchConcurrency":10,"requestTimeoutMs":-5}`, http.StatusBadRequest, settingssvc.ErrInvalidRequestTimeoutMessage},
		{http.MethodPut, "/api/settings/sources/bilibili", `{"requestsPerSecond":3,"burst":10,"fetchConcurrency":10,"requestTimeoutMs":1.5}`, http.StatusBadRequest, "请求参数错误"},
		{http.MethodPut, "/api/settings/sources/bilibili", `{"requestsPerSecond":"fast"}`, http.StatusBadRequest, "请求参数错误"},
	})
}

func TestSettingsSourceBahamutAPI(t *testing.T) {
	t.Parallel()
	const (
		proxyUser = "bahauser"
		proxyPass = "bahapass-secret"
		credProxy = "socks5h://" + proxyUser + ":" + proxyPass + "@proxy.example.com:1080"
	)
	env := testenv.New(t)
	var logs testenv.LockedBuffer
	log := newJSONLogger(&logs)
	srv := newServer(app.Handlers{
		Settings: settingshandler.NewHandler(env.Settings, source.NewRegistry(
			&testenv.FakeCollector{AdapterID: "bahamut", DisplayName: "动画疯"},
		)),
	}, log)

	// 1. 写入含账密代理与限流/超时参数：响应仅回显脱敏占位，不泄露账密
	_, _, data := call(t, srv, http.MethodPut, "/api/settings/sources/bahamut",
		`{"requestsPerSecond":1.5,"burst":4,"requestTimeoutMs":12500,"proxy":"`+credProxy+`"}`,
		http.StatusOK)
	for _, secret := range []string{proxyUser, proxyPass} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("PUT /api/settings/sources/bahamut 响应泄露了代理凭据 %q：%s", secret, string(data))
		}
	}
	testutil.AssertJSON(t, decodeObject(t, data)["sources"], `[{
		"id": "bahamut",
		"name": "动画疯",
		"capabilities": {"link": false, "collectionLink": true, "search": false},
		"auth": null,
		"bahamut": {
			"requestsPerSecond": 1.5,
			"burst": 4,
			"requestTimeoutMs": 12500,
			"proxy": "socks5h://***@proxy.example.com:1080",
			"proxyHasCredentials": true
		}
	}]`)

	// 2. 省略 proxy 与 proxy: null 均保留原含账密代理，不被脱敏占位覆写
	for _, body := range []string{
		`{"requestsPerSecond":2,"burst":6,"requestTimeoutMs":15000}`,
		`{"requestsPerSecond":2.5,"burst":7,"requestTimeoutMs":20000,"proxy":null}`,
	} {
		_, _, data = call(t, srv, http.MethodPut, "/api/settings/sources/bahamut", body, http.StatusOK)
		if !strings.Contains(string(decodeObject(t, data)["sources"]), `"proxyHasCredentials":true`) {
			t.Fatalf("省略/null 更新不应清除代理：%s", data)
		}
	}
	stored := env.Settings.Current().Sources.Bahamut
	if stored.Proxy != credProxy {
		t.Fatalf("省略/null 更新不应改动库内代理，got %q", stored.Proxy)
	}

	// 3. 写入不含账密代理时原样回显且 proxyHasCredentials=false
	_, _, data = call(t, srv, http.MethodPut, "/api/settings/sources/bahamut",
		`{"requestsPerSecond":2,"burst":5,"requestTimeoutMs":10000,"proxy":"http://127.0.0.1:7890"}`,
		http.StatusOK)
	testutil.AssertJSON(t, decodeObject(t, data)["sources"], `[{
		"id": "bahamut",
		"name": "动画疯",
		"capabilities": {"link": false, "collectionLink": true, "search": false},
		"auth": null,
		"bahamut": {
			"requestsPerSecond": 2,
			"burst": 5,
			"requestTimeoutMs": 10000,
			"proxy": "http://127.0.0.1:7890",
			"proxyHasCredentials": false
		}
	}]`)

	// 4. 传空串显式清空代理
	_, _, data = call(t, srv, http.MethodPut, "/api/settings/sources/bahamut",
		`{"requestsPerSecond":2,"burst":5,"requestTimeoutMs":10000,"proxy":""}`,
		http.StatusOK)
	if !strings.Contains(string(decodeObject(t, data)["sources"]), `"proxy":""`) {
		t.Fatalf("清空后 proxy 应为空串：%s", data)
	}
	stored = env.Settings.Current().Sources.Bahamut
	if stored.Proxy != "" {
		t.Fatalf("清空后库内 proxy 应为空，got %q", stored.Proxy)
	}

	// 5. 非法代理报错与日志绝不泄露账密
	const badPass = "bad-baha-pass-999"
	badRec := serve(t, srv, http.MethodPut, "/api/settings/sources/bahamut",
		`{"requestsPerSecond":2,"burst":5,"requestTimeoutMs":10000,"proxy":"ftp://u:`+badPass+`@proxy.example.com:21"}`)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("bad proxy status = %d, want 400, body = %s", badRec.Code, badRec.Body)
	}
	if strings.Contains(badRec.Body.String(), badPass) || strings.Contains(logs.String(), badPass) {
		t.Errorf("错误响应或日志泄露了代理账密：body=%s logs=%s", badRec.Body.String(), logs.String())
	}

	assertAPIErrors(t, srv, []apiError{
		{http.MethodPut, "/api/settings/sources/bahamut", `{"burst":5,"requestTimeoutMs":10000}`, http.StatusBadRequest, "缺少 requestsPerSecond 参数"},
		{http.MethodPut, "/api/settings/sources/bahamut", `{"requestsPerSecond":0,"burst":5,"requestTimeoutMs":10000}`, http.StatusBadRequest, settingssvc.ErrInvalidRequestsPerSecondMessage},
		{http.MethodPut, "/api/settings/sources/bahamut", `{"requestsPerSecond":2,"requestTimeoutMs":10000}`, http.StatusBadRequest, "缺少 burst 参数"},
		{http.MethodPut, "/api/settings/sources/bahamut", `{"requestsPerSecond":2,"burst":0,"requestTimeoutMs":10000}`, http.StatusBadRequest, settingssvc.ErrInvalidBurstMessage},
		{http.MethodPut, "/api/settings/sources/bahamut", `{"requestsPerSecond":2,"burst":5}`, http.StatusBadRequest, "缺少 requestTimeoutMs 参数"},
		{http.MethodPut, "/api/settings/sources/bahamut", `{"requestsPerSecond":2,"burst":5,"requestTimeoutMs":0}`, http.StatusBadRequest, settingssvc.ErrInvalidRequestTimeoutMessage},
		{http.MethodPut, "/api/settings/sources/bahamut", `{"requestsPerSecond":2,"burst":5,"requestTimeoutMs":1.5}`, http.StatusBadRequest, "请求参数错误"},
		{http.MethodPut, "/api/settings/sources/bahamut", `{"requestsPerSecond":2,"burst":5,"requestTimeoutMs":10000,"proxy":"ftp://proxy.example.com:21"}`, http.StatusBadRequest, settingssvc.ErrInvalidProxyMessage},
	})
}

func TestSettingsSourceAnimekoAPI(t *testing.T) {
	t.Parallel()
	const (
		proxyUser = "aniuser"
		proxyPass = "anipass-secret"
		credProxy = "socks5://" + proxyUser + ":" + proxyPass + "@proxy.example.com:1080"
	)
	env := testenv.New(t)
	var logs testenv.LockedBuffer
	log := newJSONLogger(&logs)
	srv := newServer(app.Handlers{
		Settings: settingshandler.NewHandler(env.Settings, source.NewRegistry(
			&testenv.FakeLinkAdapter{AdapterID: "animeko", DisplayName: "Animeko"},
		)),
	}, log)

	// 1. 写入新基地址（去末尾斜杠）、毫秒间隔与含账密代理
	_, _, data := call(t, srv, http.MethodPut, "/api/settings/sources/animeko",
		`{"baseUrl":"https://mirror.animeko.org/api/","rateLimitMs":350,"proxy":"`+credProxy+`"}`,
		http.StatusOK)
	for _, secret := range []string{proxyUser, proxyPass} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("PUT /api/settings/sources/animeko 响应泄露了代理凭据 %q：%s", secret, string(data))
		}
	}
	testutil.AssertJSON(t, decodeObject(t, data)["sources"], `[{
		"id": "animeko",
		"name": "Animeko",
		"capabilities": {"link": true, "collectionLink": false, "search": false},
		"auth": null,
		"animeko": {
			"baseUrl": "https://mirror.animeko.org/api",
			"rateLimitMs": 350,
			"proxy": "socks5://***@proxy.example.com:1080",
			"proxyHasCredentials": true
		}
	}]`)

	// 2. 省略 proxy 与 proxy: null 均保留原含账密代理
	for _, body := range []string{
		`{"baseUrl":"https://api.animeko.org","rateLimitMs":500}`,
		`{"baseUrl":"https://api.animeko.org","rateLimitMs":600,"proxy":null}`,
	} {
		call(t, srv, http.MethodPut, "/api/settings/sources/animeko", body, http.StatusOK)
	}
	stored := env.Settings.Current().Sources.Animeko
	if stored.Proxy != credProxy {
		t.Fatalf("省略/null 更新不应改动库内代理，got %q", stored.Proxy)
	}

	// 3. 传空串显式清空代理
	_, _, data = call(t, srv, http.MethodPut, "/api/settings/sources/animeko",
		`{"baseUrl":"https://api.animeko.org","rateLimitMs":200,"proxy":""}`,
		http.StatusOK)
	if !strings.Contains(string(decodeObject(t, data)["sources"]), `"proxyHasCredentials":false`) {
		t.Fatalf("清空后 proxyHasCredentials 应为 false：%s", data)
	}

	// 4. 非法输入校验与账密防泄露
	const badPass = "bad-ani-pass-888"
	badRec := serve(t, srv, http.MethodPut, "/api/settings/sources/animeko",
		`{"baseUrl":"https://api.animeko.org","rateLimitMs":200,"proxy":"socks4://u:`+badPass+`@proxy.example.com:1080"}`)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("bad proxy status = %d, want 400, body = %s", badRec.Code, badRec.Body)
	}
	if strings.Contains(badRec.Body.String(), badPass) || strings.Contains(logs.String(), badPass) {
		t.Errorf("错误响应或日志泄露了代理账密：body=%s logs=%s", badRec.Body.String(), logs.String())
	}

	assertAPIErrors(t, srv, []apiError{
		{http.MethodPut, "/api/settings/sources/animeko", `{"rateLimitMs":200}`, http.StatusBadRequest, "缺少 baseUrl 参数"},
		{http.MethodPut, "/api/settings/sources/animeko", `{"baseUrl":"","rateLimitMs":200}`, http.StatusBadRequest, settingssvc.ErrInvalidBaseURLMessage},
		{http.MethodPut, "/api/settings/sources/animeko", `{"baseUrl":"ftp://api.animeko.org","rateLimitMs":200}`, http.StatusBadRequest, settingssvc.ErrInvalidBaseURLMessage},
		{http.MethodPut, "/api/settings/sources/animeko", `{"baseUrl":"https://api.animeko.org?a=1","rateLimitMs":200}`, http.StatusBadRequest, settingssvc.ErrInvalidBaseURLMessage},
		{http.MethodPut, "/api/settings/sources/animeko", `{"baseUrl":"https://api.animeko.org#x","rateLimitMs":200}`, http.StatusBadRequest, settingssvc.ErrInvalidBaseURLMessage},
		{http.MethodPut, "/api/settings/sources/animeko", `{"baseUrl":"https://api.animeko.org"}`, http.StatusBadRequest, "缺少 rateLimitMs 参数"},
		{http.MethodPut, "/api/settings/sources/animeko", `{"baseUrl":"https://api.animeko.org","rateLimitMs":0}`, http.StatusBadRequest, settingssvc.ErrInvalidRateLimitMessage},
		{http.MethodPut, "/api/settings/sources/animeko", `{"baseUrl":"https://api.animeko.org","rateLimitMs":-10}`, http.StatusBadRequest, settingssvc.ErrInvalidRateLimitMessage},
		{http.MethodPut, "/api/settings/sources/animeko", `{"baseUrl":"https://api.animeko.org","rateLimitMs":1.5}`, http.StatusBadRequest, "请求参数错误"},
		{http.MethodPut, "/api/settings/sources/animeko", `{"baseUrl":"https://api.animeko.org","rateLimitMs":200,"proxy":"not-a-url"}`, http.StatusBadRequest, settingssvc.ErrInvalidProxyMessage},
	})
}

func TestSettingsSourceDandanplayAPI(t *testing.T) {
	t.Parallel()
	const (
		secretAppID  = "dd-secret-app-id"
		secretAppKey = "dd-secret-app-key"
		proxyUser    = "dduser"
		proxyPass    = "ddpass-secret"
		credProxy    = "http://" + proxyUser + ":" + proxyPass + "@dd-proxy.example.com:8080"
	)
	env := testenv.New(t)
	var logs testenv.LockedBuffer
	log := newJSONLogger(&logs)
	srv := newServer(app.Handlers{
		Settings: settingshandler.NewHandler(env.Settings, source.NewRegistry(
			fakeSearchAdapter{fakeAuthAdapter{id: "dandanplay", name: "弹弹play", auth: &source.AuthStatus{Configured: false}}},
		)),
	}, log)

	// 1. 写入 AppId、AppSecret、withRelated=false、自定义基地址、毫秒间隔与含账密代理：绝不回传明文
	_, _, data := call(t, srv, http.MethodPut, "/api/settings/sources/dandanplay",
		`{"appId":"`+secretAppID+`","appSecret":"`+secretAppKey+`","withRelated":false,"baseUrl":"https://dd.example.com/api/","rateLimitMs":450,"proxy":"`+credProxy+`"}`,
		http.StatusOK)
	for _, secret := range []string{secretAppID, secretAppKey, proxyUser, proxyPass} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("PUT /api/settings/sources/dandanplay 响应泄露了敏感值 %q：%s", secret, string(data))
		}
	}
	testutil.AssertJSON(t, decodeObject(t, data)["sources"], `[{
		"id": "dandanplay",
		"name": "弹弹play",
		"capabilities": {"link": false, "collectionLink": false, "search": true},
		"auth": {"configured": false, "checkable": true},
		"dandanplay": {
			"appIdConfigured": true,
			"appSecretConfigured": true,
			"withRelated": false,
			"baseUrl": "https://dd.example.com/api",
			"rateLimitMs": 450,
			"proxy": "http://***@dd-proxy.example.com:8080",
			"proxyHasCredentials": true
		}
	}]`)

	// 2. 省略与 null 均保持原 AppId、AppSecret 与含账密 Proxy 不变
	for _, body := range []string{
		`{"withRelated":true,"baseUrl":"https://api.dandanplay.net","rateLimitMs":200}`,
		`{"appId":null,"appSecret":null,"withRelated":true,"baseUrl":"https://api.dandanplay.net","rateLimitMs":300,"proxy":null}`,
	} {
		call(t, srv, http.MethodPut, "/api/settings/sources/dandanplay", body, http.StatusOK)
	}
	stored := env.Settings.Current().Sources.Dandanplay
	if stored.AppID != secretAppID || stored.AppSecret != secretAppKey || stored.Proxy != credProxy {
		t.Fatalf("省略/null 更新不应改动库内敏感字段，got %+v", stored)
	}

	// 3. 显式空串清空 AppId、AppSecret 与 Proxy
	_, _, data = call(t, srv, http.MethodPut, "/api/settings/sources/dandanplay",
		`{"appId":"","appSecret":"","withRelated":false,"baseUrl":"https://api.dandanplay.net","rateLimitMs":200,"proxy":""}`,
		http.StatusOK)
	testutil.AssertJSON(t, decodeObject(t, data)["sources"], `[{
		"id": "dandanplay",
		"name": "弹弹play",
		"capabilities": {"link": false, "collectionLink": false, "search": true},
		"auth": {"configured": false, "checkable": true},
		"dandanplay": {
			"appIdConfigured": false,
			"appSecretConfigured": false,
			"withRelated": false,
			"baseUrl": "https://api.dandanplay.net",
			"rateLimitMs": 200,
			"proxy": "",
			"proxyHasCredentials": false
		}
	}]`)

	// 4. 参数边界校验与代理账密防泄露
	const badPass = "bad-dd-pass-777"
	badRec := serve(t, srv, http.MethodPut, "/api/settings/sources/dandanplay",
		`{"withRelated":true,"baseUrl":"https://api.dandanplay.net","rateLimitMs":200,"proxy":"ftp://u:`+badPass+`@proxy.example.com:21"}`)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("bad proxy status = %d, want 400, body = %s", badRec.Code, badRec.Body)
	}
	if strings.Contains(badRec.Body.String(), badPass) || strings.Contains(logs.String(), badPass) {
		t.Errorf("错误响应或日志泄露了代理账密：body=%s logs=%s", badRec.Body.String(), logs.String())
	}

	assertAPIErrors(t, srv, []apiError{
		{http.MethodPut, "/api/settings/sources/dandanplay", `{"baseUrl":"https://api.dandanplay.net","rateLimitMs":200}`, http.StatusBadRequest, "缺少 withRelated 参数"},
		{http.MethodPut, "/api/settings/sources/dandanplay", `{"withRelated":true,"rateLimitMs":200}`, http.StatusBadRequest, "缺少 baseUrl 参数"},
		{http.MethodPut, "/api/settings/sources/dandanplay", `{"withRelated":true,"baseUrl":"https://api.dandanplay.net?q=1","rateLimitMs":200}`, http.StatusBadRequest, settingssvc.ErrInvalidBaseURLMessage},
		{http.MethodPut, "/api/settings/sources/dandanplay", `{"withRelated":true,"baseUrl":"https://api.dandanplay.net#f","rateLimitMs":200}`, http.StatusBadRequest, settingssvc.ErrInvalidBaseURLMessage},
		{http.MethodPut, "/api/settings/sources/dandanplay", `{"withRelated":true,"baseUrl":"https://api.dandanplay.net"}`, http.StatusBadRequest, "缺少 rateLimitMs 参数"},
		{http.MethodPut, "/api/settings/sources/dandanplay", `{"withRelated":true,"baseUrl":"https://api.dandanplay.net","rateLimitMs":0}`, http.StatusBadRequest, settingssvc.ErrInvalidRateLimitMessage},
		{http.MethodPut, "/api/settings/sources/dandanplay", `{"withRelated":true,"baseUrl":"https://api.dandanplay.net","rateLimitMs":200,"proxy":"invalid"}`, http.StatusBadRequest, settingssvc.ErrInvalidProxyMessage},
	})
}

func TestSettingsDanmakuFileAPI(t *testing.T) {
	t.Parallel()
	env := testenv.New(t)
	srv := newServer(app.Handlers{
		Settings: settingshandler.NewHandler(env.Settings, source.NewRegistry()),
	}, nil)

	// 正常保存返回最新完整 Settings
	_, _, data := call(t, srv, http.MethodPut, "/api/settings/danmaku-file", `{
		"maxFiles": 12,
		"maxFileMb": 3,
		"maxUploadMb": 24,
		"seasonMaxFiles": 120,
		"seasonMaxUploadMb": 180
	}`, http.StatusOK)
	obj := decodeObject(t, data)
	testutil.AssertJSON(t, obj["danmakuFile"], `{
		"extensions": [".xml", ".json"],
		"maxFiles": 12,
		"maxFileMb": 3,
		"maxUploadMb": 24,
		"seasonMaxFiles": 120,
		"seasonMaxUploadMb": 180
	}`)
	testutil.AssertJSON(t, obj["chConvert"], `"follow"`)

	// GET /api/settings 同样读到最新落库值
	_, _, got := call(t, srv, http.MethodGet, "/api/settings", "", http.StatusOK)
	testutil.AssertJSON(t, decodeObject(t, got)["danmakuFile"], `{
		"extensions": [".xml", ".json"],
		"maxFiles": 12,
		"maxFileMb": 3,
		"maxUploadMb": 24,
		"seasonMaxFiles": 120,
		"seasonMaxUploadMb": 180
	}`)

	// 校验边界：缺字段、0、负数、小数、字符串、超大值、非法 JSON 均返回 400
	assertAPIErrors(t, srv, []apiError{
		{http.MethodPut, "/api/settings/danmaku-file", `{}`, http.StatusBadRequest, settingssvc.ErrInvalidDanmakuFileMessage},
		{http.MethodPut, "/api/settings/danmaku-file", `{"maxFiles":1,"maxFileMb":1,"maxUploadMb":1,"seasonMaxFiles":1}`, http.StatusBadRequest, settingssvc.ErrInvalidDanmakuFileMessage},
		{http.MethodPut, "/api/settings/danmaku-file", `{"maxFiles":0,"maxFileMb":1,"maxUploadMb":1,"seasonMaxFiles":1,"seasonMaxUploadMb":1}`, http.StatusBadRequest, settingssvc.ErrInvalidDanmakuFileMessage},
		{http.MethodPut, "/api/settings/danmaku-file", `{"maxFiles":1,"maxFileMb":0,"maxUploadMb":1,"seasonMaxFiles":1,"seasonMaxUploadMb":1}`, http.StatusBadRequest, settingssvc.ErrInvalidDanmakuFileMessage},
		{http.MethodPut, "/api/settings/danmaku-file", `{"maxFiles":1,"maxFileMb":1,"maxUploadMb":0,"seasonMaxFiles":1,"seasonMaxUploadMb":1}`, http.StatusBadRequest, settingssvc.ErrInvalidDanmakuFileMessage},
		{http.MethodPut, "/api/settings/danmaku-file", `{"maxFiles":1,"maxFileMb":1,"maxUploadMb":1,"seasonMaxFiles":0,"seasonMaxUploadMb":1}`, http.StatusBadRequest, settingssvc.ErrInvalidDanmakuFileMessage},
		{http.MethodPut, "/api/settings/danmaku-file", `{"maxFiles":1,"maxFileMb":1,"maxUploadMb":1,"seasonMaxFiles":1,"seasonMaxUploadMb":-5}`, http.StatusBadRequest, settingssvc.ErrInvalidDanmakuFileMessage},
		{http.MethodPut, "/api/settings/danmaku-file", `{"maxFiles":2147483648,"maxFileMb":1,"maxUploadMb":1,"seasonMaxFiles":1,"seasonMaxUploadMb":1}`, http.StatusBadRequest, settingssvc.ErrInvalidDanmakuFileMessage},
		{http.MethodPut, "/api/settings/danmaku-file", `{"maxFiles":1.5,"maxFileMb":1,"maxUploadMb":1,"seasonMaxFiles":1,"seasonMaxUploadMb":1}`, http.StatusBadRequest, "请求参数错误"},
		{http.MethodPut, "/api/settings/danmaku-file", `{"maxFiles":"1","maxFileMb":1,"maxUploadMb":1,"seasonMaxFiles":1,"seasonMaxUploadMb":1}`, http.StatusBadRequest, "请求参数错误"},
		{http.MethodPut, "/api/settings/danmaku-file", `{`, http.StatusBadRequest, "请求参数错误"},
	})
}

// TestDanmakuFileLimitsHotEffect 验证通过 PUT /api/settings/danmaku-file 修改上传上限后，
// 单集上传（CreateFromFiles）、追加文件（AppendFiles）、新建文件夹季绑定（CreateFolder）
// 与保存文件夹季绑定（SaveFolder）四个接口无需重启即刻按最新上限放行或拒绝。
func TestDanmakuFileLimitsHotEffect(t *testing.T) {
	t.Parallel()
	env := testenv.New(t)
	seedCatalog(t, env.Pool)

	srv := newServer(app.Handlers{
		Settings:      settingshandler.NewHandler(env.Settings, source.NewRegistry()),
		Binding:       bindinghandler.NewHandler(env.Bindings, env.Settings.DanmakuFile),
		SeasonBinding: seasonbindinghandler.NewHandler(env.SeasonBindings, env.Settings.DanmakuFile),
	}, nil)

	setLimits := func(maxFiles int, maxFileMB, maxUploadMB int64, seasonMaxFiles int, seasonMaxUploadMB int64) {
		t.Helper()
		body := fmt.Sprintf(
			`{"maxFiles":%d,"maxFileMb":%d,"maxUploadMb":%d,"seasonMaxFiles":%d,"seasonMaxUploadMb":%d}`,
			maxFiles, maxFileMB, maxUploadMB, seasonMaxFiles, seasonMaxUploadMB,
		)
		call(t, srv, http.MethodPut, "/api/settings/danmaku-file", body, http.StatusOK)
	}

	// 约 700 KiB 的合法 XML 文件：单份 <= 1 MB，2 份合计 > 1 MB（约 1.4 MB）
	xmlOfSize := func(name string, approxBytes int, dmid string) danmakufile.File {
		base := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?><i><d p="1.5,1,25,16777215,1700000000,0,u1,%s">`, dmid)
		tail := `</d></i>`
		padLen := max(approxBytes-len(base)-len(tail), 1)
		return danmakufile.File{
			Name: name,
			Data: append(append([]byte(base), bytes.Repeat([]byte("a"), padLen)...), []byte(tail)...),
		}
	}

	// 1. 单集上传（CreateFromFiles）：调小为最多 1 份 / 单份 1 MB / 合计 1 MB
	setLimits(1, 1, 1, 1, 1)
	if msg, _ := upload(t, srv, "/api/episodes/2/file-bindings",
		[]danmakufile.File{danmakuXML("a.xml", "1"), danmakuXML("b.xml", "2")},
		http.StatusBadRequest); msg != "一次最多上传 1 份文件" {
		t.Errorf("CreateFromFiles 份数超限 message = %q", msg)
	}
	over1MB := xmlOfSize("over1mb.xml", 1<<20+128, "10")
	if msg, _ := upload(t, srv, "/api/episodes/2/file-bindings",
		[]danmakufile.File{over1MB},
		http.StatusBadRequest); msg != "「over1mb.xml」超过 1 MB" {
		t.Errorf("CreateFromFiles 单份超限 message = %q", msg)
	}

	// 调大份数到 2 份但合计仍 1 MB：两份各 700 KiB 触发 413 合计超限
	setLimits(2, 1, 1, 2, 1)
	partA := xmlOfSize("partA.xml", 700<<10, "11")
	partB := xmlOfSize("partB.xml", 700<<10, "12")
	if msg, _ := upload(t, srv, "/api/episodes/2/file-bindings",
		[]danmakufile.File{partA, partB},
		http.StatusRequestEntityTooLarge); msg != "一次上传的文件合计不能超过 1 MB" {
		t.Errorf("CreateFromFiles 合计超限 message = %q", msg)
	}

	// 调大合计到 2 MB：同一批两份 700 KiB 文件立即放行 201
	setLimits(2, 1, 2, 2, 1)
	_, createdData := upload(t, srv, "/api/episodes/2/file-bindings",
		[]danmakufile.File{partA, partB},
		http.StatusCreated)
	var createdBinding struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(createdData, &createdBinding); err != nil || createdBinding.ID == 0 {
		t.Fatalf("CreateFromFiles decode: %s (%v)", createdData, err)
	}
	appendURL := fmt.Sprintf("/api/bindings/%d/files", createdBinding.ID)

	// 2. 追加文件（AppendFiles）：再次调小为 1 份 / 1 MB，立即拒绝 2 份和超 1 MB 合计
	setLimits(1, 1, 1, 1, 1)
	if msg, _ := upload(t, srv, appendURL,
		[]danmakufile.File{danmakuXML("c.xml", "13"), danmakuXML("d.xml", "14")},
		http.StatusBadRequest); msg != "一次最多上传 1 份文件" {
		t.Errorf("AppendFiles 份数超限 message = %q", msg)
	}
	setLimits(2, 1, 1, 1, 1)
	if msg, _ := upload(t, srv, appendURL,
		[]danmakufile.File{xmlOfSize("c.xml", 700<<10, "15"), xmlOfSize("d.xml", 700<<10, "16")},
		http.StatusRequestEntityTooLarge); msg != "一次上传的文件合计不能超过 1 MB" {
		t.Errorf("AppendFiles 合计超限 message = %q", msg)
	}
	// 调大合计到 2 MB：追加放行 200
	setLimits(2, 1, 2, 1, 1)
	upload(t, srv, appendURL,
		[]danmakufile.File{xmlOfSize("c.xml", 700<<10, "15"), xmlOfSize("d.xml", 700<<10, "16")},
		http.StatusOK)

	// 3. 新建文件夹季绑定（CreateFolder）：按季上限 1 份 / 单份 1 MB / 合计 1 MB
	form := map[string]string{"form": `{` + folderRules(1) + `}`}
	setLimits(50, 1, 50, 1, 1)
	if msg, _ := sendMultipart(t, srv, http.MethodPost, "/api/seasons/1/season-bindings/folder",
		[]danmakufile.File{danmakuXML("星海旅人/01.xml", "21"), danmakuXML("星海旅人/02.xml", "22")},
		form, http.StatusBadRequest); msg != "一次最多上传 1 份文件" {
		t.Errorf("CreateFolder 份数超限 message = %q", msg)
	}
	if msg, _ := sendMultipart(t, srv, http.MethodPost, "/api/seasons/1/season-bindings/folder",
		[]danmakufile.File{xmlOfSize("星海旅人/01.xml", 1<<20+128, "23")},
		form, http.StatusBadRequest); msg != "「星海旅人/01.xml」超过 1 MB" {
		t.Errorf("CreateFolder 单份超限 message = %q", msg)
	}

	setLimits(50, 1, 50, 2, 1)
	folderA := xmlOfSize("星海旅人/01.xml", 700<<10, "24")
	folderB := xmlOfSize("星海旅人/02.xml", 700<<10, "25")
	if msg, _ := sendMultipart(t, srv, http.MethodPost, "/api/seasons/1/season-bindings/folder",
		[]danmakufile.File{folderA, folderB},
		form, http.StatusRequestEntityTooLarge); msg != "一次上传的文件合计不能超过 1 MB" {
		t.Errorf("CreateFolder 合计超限 message = %q", msg)
	}

	// 调大按季合计到 2 MB：新建文件夹季绑定立即放行 201
	setLimits(50, 1, 50, 2, 2)
	_, folderCreated := sendMultipart(t, srv, http.MethodPost, "/api/seasons/1/season-bindings/folder",
		[]danmakufile.File{folderA, folderB},
		form, http.StatusCreated)
	var createdSB struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(folderCreated, &createdSB); err != nil || createdSB.ID == 0 {
		t.Fatalf("CreateFolder decode: %s (%v)", folderCreated, err)
	}
	saveFolderURL := fmt.Sprintf("/api/season-bindings/%d/folder", createdSB.ID)

	// 4. 保存文件夹季绑定（SaveFolder）：调小按季上限后立即拒绝，调大后放行 200
	setLimits(50, 1, 50, 1, 1)
	if msg, _ := sendMultipart(t, srv, http.MethodPut, saveFolderURL,
		[]danmakufile.File{danmakuXML("星海旅人 BD/01.xml", "31"), danmakuXML("星海旅人 BD/02.xml", "32")},
		form, http.StatusBadRequest); msg != "一次最多上传 1 份文件" {
		t.Errorf("SaveFolder 份数超限 message = %q", msg)
	}
	setLimits(50, 1, 50, 2, 1)
	bdA := xmlOfSize("星海旅人 BD/01.xml", 700<<10, "33")
	bdB := xmlOfSize("星海旅人 BD/02.xml", 700<<10, "34")
	if msg, _ := sendMultipart(t, srv, http.MethodPut, saveFolderURL,
		[]danmakufile.File{bdA, bdB},
		form, http.StatusRequestEntityTooLarge); msg != "一次上传的文件合计不能超过 1 MB" {
		t.Errorf("SaveFolder 合计超限 message = %q", msg)
	}
	setLimits(50, 1, 50, 2, 2)
	sendMultipart(t, srv, http.MethodPut, saveFolderURL,
		[]danmakufile.File{bdA, bdB},
		form, http.StatusOK)
}
