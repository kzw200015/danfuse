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

func (a fakeAuthAdapter) ID() string                                  { return a.id }
func (a fakeAuthAdapter) Name() string                                { return a.name }
func (a fakeAuthAdapter) AuthStatus() *source.AuthStatus              { return a.auth }
func (a fakeAuthAdapter) Describe(source.Ref) (source.Display, error) { return source.Display{}, nil }

func (a fakeAuthAdapter) Fetch(context.Context, source.Ref) (source.Fetched, error) {
	return source.Fetched{}, nil
}

func TestSettings(t *testing.T) {
	defaults := config.Defaults()
	const apiKey = "0123456789abcdef-api-key"
	const sessdata = "1a2b3c4d%2C1790000000%2Cabcde*a1"
	const defaultDanmakuFile = `,"danmakuFile":{"extensions":[".xml"]}`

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
				fakeAuthAdapter{id: "authed", name: "已配置凭据源", auth: &source.AuthStatus{Configured: true}},
				fakeAuthAdapter{id: "unauthed", name: "未配置凭据源", auth: &source.AuthStatus{Configured: false, Detail: "可能受限"}},
			),
			wantData: `{"dandanplayToken":null,"catalogSource":null,"syncInterval":0,"sources":[` +
				`{"id":"fake","name":"合集假源","capabilities":{"link":false,"collectionLink":true},"auth":null},` +
				`{"id":"linkonly","name":"仅单集假源","capabilities":{"link":true,"collectionLink":false},"auth":null},` +
				`{"id":"authed","name":"已配置凭据源","capabilities":{"link":false,"collectionLink":false},"auth":{"configured":true}},` +
				`{"id":"unauthed","name":"未配置凭据源","capabilities":{"link":false,"collectionLink":false},"auth":{"configured":false,"detail":"可能受限"}}` +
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
					Sources:        config.Sources{Bilibili: tt.bilibili},
				}, tt.registry),
			}, nil)

			rec := serve(t, srv, http.MethodGet, "/api/settings", "")

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200, body %s", rec.Code, rec.Body)
			}
			body := rec.Body.String()
			// 弹幕文件扩展名、追更与定时拉取的时间规则接在 wantData 字段后面
			const timing = `,"follow":{"scanInterval":60,"checkInterval":43200},"scheduledFetch":{"interval":43200,"window":1209600}`
			want := `{"code":0,"message":"ok","data":` + strings.TrimSuffix(tt.wantData, "}") + defaultDanmakuFile + timing + `}}`
			testutil.AssertJSON(t, rec.Body.Bytes(), want)
			if strings.Contains(body, apiKey) {
				t.Errorf("响应里出现了 API key：%s", body)
			}
			if strings.Contains(body, sessdata) {
				t.Errorf("响应里出现了 SESSDATA：%s", body)
			}
		})
	}
}
