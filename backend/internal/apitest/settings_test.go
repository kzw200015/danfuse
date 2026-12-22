package apitest

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/app"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	settingshandler "github.com/kzw200015/danfuse/backend/internal/settings/handler"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// fakeAuthAdapter 仅用于测试 GET /api/settings 的三态凭据输出。
type fakeAuthAdapter struct {
	id, name string
	auth     *source.AuthStatus
}

var (
	_ source.Adapter      = fakeAuthAdapter{}
	_ source.AuthReporter = fakeAuthAdapter{}
)

func (a fakeAuthAdapter) ID() string                                  { return a.id }
func (a fakeAuthAdapter) Name() string                                { return a.name }
func (a fakeAuthAdapter) AuthStatus() *source.AuthStatus              { return a.auth }
func (a fakeAuthAdapter) Describe(source.Ref) (source.Display, error) { return source.Display{}, nil }
func (a fakeAuthAdapter) EncodeTarget(source.Ref) (string, error)     { return "", nil }
func (a fakeAuthAdapter) ResolveTarget(string) (source.Ref, error)    { return nil, nil }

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

func (a fakeSearchAdapter) ResolveCollectionByWork(context.Context, string) ([]source.CollectionCandidate, error) {
	return nil, nil
}

func (a fakeSearchAdapter) ListWorkEpisodes(context.Context, string) ([]source.WorkEpisode, error) {
	return nil, nil
}

func TestSettings(t *testing.T) {
	defaults := config.Defaults()
	const apiKey = "0123456789abcdef-api-key"
	const sessdata = "1a2b3c4d%2C1790000000%2Cabcde*a1"
	const dandanAppID = "dandan-test-app-id"
	const dandanAppSecret = "dandan-test-app-secret"
	const defaultDanmakuFile = `,"danmakuFile":{"extensions":[".xml",".json"]}`

	tests := []struct {
		name       string
		dandanplay config.Dandanplay
		catalog    config.CatalogSource
		sync       config.Sync
		bilibili   config.Bilibili
		registry   *source.Registry
		wantData   string // 不含 danmakuFile、follow、scheduledFetch
	}{
		{
			name: "kind 为空时不读 Jellyfin 的设置块，空注册表返回空数组",
			catalog: config.CatalogSource{Jellyfin: config.Jellyfin{
				URL: "http://192.168.1.10:8096", PublicURL: "https://media.example.com", APIKey: apiKey, Libraries: []string{"番剧"},
			}},
			registry: source.NewRegistry(),
			wantData: `{"dandanplayToken":null,"catalogSource":null,"syncInterval":0,"sources":[]}`,
		},
		{
			name:       "Jellyfin",
			dandanplay: config.Dandanplay{Token: "s3cret"},
			catalog: config.CatalogSource{Kind: config.KindJellyfin, Jellyfin: config.Jellyfin{
				URL: "http://192.168.1.10:8096/jellyfin", APIKey: apiKey, Libraries: []string{"番剧", "电影"},
			}},
			sync:     config.Sync{Interval: 24 * time.Hour},
			registry: source.NewRegistry(),
			wantData: `{"dandanplayToken":"s3cret","catalogSource":{"kind":"jellyfin","url":"http://192.168.1.10:8096/jellyfin","publicUrl":"","libraries":["番剧","电影"]},"syncInterval":86400,"sources":[]}`,
		},
		{
			name: "Jellyfin 内外网地址不同",
			catalog: config.CatalogSource{Kind: config.KindJellyfin, Jellyfin: config.Jellyfin{
				URL: "http://jellyfin:8096", PublicURL: "https://media.example.com/jellyfin", APIKey: apiKey, Libraries: []string{"番剧"},
			}},
			registry: source.NewRegistry(),
			wantData: `{"dandanplayToken":null,"catalogSource":{"kind":"jellyfin","url":"http://jellyfin:8096","publicUrl":"https://media.example.com/jellyfin","libraries":["番剧"]},"syncInterval":0,"sources":[]}`,
		},
		{
			name: "定时间隔不是整秒",
			catalog: config.CatalogSource{Kind: config.KindJellyfin, Jellyfin: config.Jellyfin{
				URL: "http://jellyfin:8096", APIKey: apiKey, Libraries: []string{"番剧"},
			}},
			sync:     config.Sync{Interval: 1500 * time.Millisecond},
			registry: source.NewRegistry(),
			wantData: `{"dandanplayToken":null,"catalogSource":{"kind":"jellyfin","url":"http://jellyfin:8096","publicUrl":"","libraries":["番剧"]},"syncInterval":1.5,"sources":[]}`,
		},
		{
			name:     "源能力与三态凭据状态",
			bilibili: config.Bilibili{Sessdata: sessdata},
			registry: source.NewRegistry(
				&testenv.FakeCollector{DisplayName: "合集假源"},
				&testenv.FakeLinkAdapter{AdapterID: "linkonly", DisplayName: "仅单集假源"},
				fakeSearchAdapter{id: "searcher", name: "搜索假源", auth: &source.AuthStatus{Configured: true}},
				fakeAuthAdapter{id: "unauthed", name: "未配置凭据源", auth: &source.AuthStatus{Configured: false, Detail: "可能受限"}},
			),
			wantData: `{"dandanplayToken":null,"catalogSource":null,"syncInterval":0,"sources":[` +
				`{"id":"fake","name":"合集假源","capabilities":{"link":false,"collectionLink":true,"search":false},"auth":null},` +
				`{"id":"linkonly","name":"仅单集假源","capabilities":{"link":true,"collectionLink":false,"search":false},"auth":null},` +
				`{"id":"searcher","name":"搜索假源","capabilities":{"link":false,"collectionLink":false,"search":true},"auth":{"configured":true}},` +
				`{"id":"unauthed","name":"未配置凭据源","capabilities":{"link":false,"collectionLink":false,"search":false},"auth":{"configured":false,"detail":"可能受限"}}` +
				`]}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := newServer(app.Handlers{
				Settings: settingshandler.NewHandler(&config.Config{
					Dandanplay:     tt.dandanplay,
					CatalogSource:  tt.catalog,
					Sync:           tt.sync,
					Follow:         defaults.Follow,
					ScheduledFetch: defaults.ScheduledFetch,
					Sources: config.Sources{
						Bilibili: tt.bilibili,
						Dandanplay: config.DandanplaySource{
							AppID:     dandanAppID,
							AppSecret: dandanAppSecret,
						},
					},
				}, tt.registry),
			}, nil)

			rec := serve(t, srv, http.MethodGet, "/api/settings", "")

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200, body %s", rec.Code, rec.Body)
			}
			body := rec.Body.String()
			// 弹幕文件扩展名、追更与定时拉取的时间规则接在 wantData 字段后面
			const timing = `,"follow":{"scanInterval":60,"checkInterval":43200},"scheduledFetch":{"interval":43200,"window":5184000}`
			want := `{"code":0,"message":"ok","data":` + strings.TrimSuffix(tt.wantData, "}") + defaultDanmakuFile + timing + `}}`
			testutil.AssertJSON(t, rec.Body.Bytes(), want)
			if strings.Contains(body, apiKey) {
				t.Errorf("响应里出现了 API key：%s", body)
			}
			if strings.Contains(body, sessdata) {
				t.Errorf("响应里出现了 SESSDATA：%s", body)
			}
			if strings.Contains(body, dandanAppID) || strings.Contains(body, dandanAppSecret) {
				t.Errorf("响应里出现了弹弹play 凭据：%s", body)
			}
		})
	}
}

type fakeCheckableAuthAdapter struct {
	fakeAuthAdapter
	check func(context.Context) (*source.AuthStatus, error)
}

var _ source.AuthChecker = fakeCheckableAuthAdapter{}

func (a fakeCheckableAuthAdapter) CheckAuth(ctx context.Context) (*source.AuthStatus, error) {
	return a.check(ctx)
}

func TestSourceAuthCheck(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	srv := newServer(app.Handlers{
		Settings: settingshandler.NewHandler(&config.Config{}, source.NewRegistry(
			fakeAuthAdapter{id: "plain", name: "不支持检测", auth: &source.AuthStatus{Configured: true}},
			fakeCheckableAuthAdapter{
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
		WorkEpisodes: map[string][]source.WorkEpisode{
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
		Settings: settingshandler.NewHandler(&config.Config{}, source.NewRegistry(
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
		Settings: settingshandler.NewHandler(&config.Config{}, source.NewRegistry(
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
