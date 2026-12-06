package apitest

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/app"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	settingshandler "github.com/kzw200015/danfuse/backend/internal/settings/handler"
)

func TestSettings(t *testing.T) {
	defaults := config.Defaults()
	const apiKey = "0123456789abcdef-api-key"
	const sessdata = "1a2b3c4d%2C1790000000%2Cabcde*a1"
	tests := []struct {
		name       string
		dandanplay config.Dandanplay
		source     config.CatalogSource
		sync       config.Sync
		bilibili   config.Bilibili
		wantData   string // 不含 follow、scheduledFetch
	}{
		{
			"未配置目录源",
			config.Dandanplay{},
			config.CatalogSource{},
			config.Sync{},
			config.Bilibili{},
			`{"dandanplayToken":null,"catalogSource":null,"syncInterval":0,"bilibiliSessdataConfigured":false}`,
		},
		{
			"kind 为空时不读 Jellyfin 的设置块",
			config.Dandanplay{},
			config.CatalogSource{Jellyfin: config.Jellyfin{
				URL: "http://192.168.1.10:8096", PublicURL: "https://media.example.com", APIKey: apiKey, Libraries: []string{"番剧"},
			}},
			config.Sync{},
			config.Bilibili{},
			`{"dandanplayToken":null,"catalogSource":null,"syncInterval":0,"bilibiliSessdataConfigured":false}`,
		},
		{
			"Jellyfin",
			config.Dandanplay{Token: "s3cret"},
			config.CatalogSource{Kind: config.KindJellyfin, Jellyfin: config.Jellyfin{
				URL: "http://192.168.1.10:8096/jellyfin", APIKey: apiKey, Libraries: []string{"番剧", "电影"},
			}},
			config.Sync{Interval: 24 * time.Hour},
			config.Bilibili{},
			`{"dandanplayToken":"s3cret","catalogSource":{"kind":"jellyfin","url":"http://192.168.1.10:8096/jellyfin","publicUrl":"","libraries":["番剧","电影"]},"syncInterval":86400,"bilibiliSessdataConfigured":false}`,
		},
		{
			"Jellyfin 内外网地址不同",
			config.Dandanplay{},
			config.CatalogSource{Kind: config.KindJellyfin, Jellyfin: config.Jellyfin{
				URL: "http://jellyfin:8096", PublicURL: "https://media.example.com/jellyfin", APIKey: apiKey, Libraries: []string{"番剧"},
			}},
			config.Sync{},
			config.Bilibili{},
			`{"dandanplayToken":null,"catalogSource":{"kind":"jellyfin","url":"http://jellyfin:8096","publicUrl":"https://media.example.com/jellyfin","libraries":["番剧"]},"syncInterval":0,"bilibiliSessdataConfigured":false}`,
		},
		{
			"定时间隔不是整秒",
			config.Dandanplay{},
			config.CatalogSource{Kind: config.KindJellyfin, Jellyfin: config.Jellyfin{
				URL: "http://jellyfin:8096", APIKey: apiKey, Libraries: []string{"番剧"},
			}},
			config.Sync{Interval: 1500 * time.Millisecond},
			config.Bilibili{},
			`{"dandanplayToken":null,"catalogSource":{"kind":"jellyfin","url":"http://jellyfin:8096","publicUrl":"","libraries":["番剧"]},"syncInterval":1.5,"bilibiliSessdataConfigured":false}`,
		},
		{
			"配置了 SESSDATA：只给出已配置",
			config.Dandanplay{},
			config.CatalogSource{},
			config.Sync{},
			config.Bilibili{Sessdata: sessdata},
			`{"dandanplayToken":null,"catalogSource":null,"syncInterval":0,"bilibiliSessdataConfigured":true}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := newServer(app.Handlers{
				Settings: settingshandler.NewHandler(&config.Config{
					Dandanplay: tt.dandanplay, CatalogSource: tt.source, Sync: tt.sync, Follow: defaults.Follow, ScheduledFetch: defaults.ScheduledFetch, Bilibili: tt.bilibili,
				}),
			}, nil)

			rec := serve(t, srv, http.MethodGet, "/api/settings", "")

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200, body %s", rec.Code, rec.Body)
			}
			body := rec.Body.String()
			// 追更与定时拉取的时间规则都取默认值，接在 wantData 的字段后面
			const timing = `,"follow":{"scanInterval":60,"checkInterval":43200},"scheduledFetch":{"interval":43200,"window":1209600}`
			want := `{"code":0,"message":"ok","data":` + strings.TrimSuffix(tt.wantData, "}") + timing + `}}`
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
