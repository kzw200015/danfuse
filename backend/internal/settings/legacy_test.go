package settings

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
)

// setEnv 设置一组环境变量（键不带 DANFUSE_ 前缀），测试结束后自动还原。
func setEnv(t *testing.T, env map[string]string) {
	t.Helper()
	for k, v := range env {
		t.Setenv(config.EnvPrefix+"_"+k, v)
	}
}

func TestLoadLegacyCatalogSourceFromEnv(t *testing.T) {
	setEnv(t, map[string]string{
		"CATALOG_SOURCE_KIND":                "jellyfin",
		"CATALOG_SOURCE_JELLYFIN_URL":        "http://192.168.1.10:8096/jellyfin/",
		"CATALOG_SOURCE_JELLYFIN_PUBLIC_URL": " https://media.example.com/jellyfin/ ",
		"CATALOG_SOURCE_JELLYFIN_API_KEY":    "secret",
		"CATALOG_SOURCE_JELLYFIN_LIBRARIES":  "番剧, 电影,,",
		"SYNC_INTERVAL":                      "24h",
	})

	cfg, err := LoadLegacy("")
	if err != nil {
		t.Fatal(err)
	}
	jf := cfg.CatalogSource.Jellyfin
	if cfg.CatalogSource.Kind != KindJellyfin {
		t.Errorf("kind = %q, want jellyfin", cfg.CatalogSource.Kind)
	}
	if jf.URL != "http://192.168.1.10:8096/jellyfin" {
		t.Errorf("url = %q, want trailing / removed", jf.URL)
	}
	if jf.PublicURL != "https://media.example.com/jellyfin" {
		t.Errorf("public_url = %q, want whitespace and trailing / removed", jf.PublicURL)
	}
	if jf.APIKey != "secret" {
		t.Errorf("api_key = %q, want secret", jf.APIKey)
	}
	if want := []string{"番剧", "电影"}; !slices.Equal(jf.Libraries, want) {
		t.Errorf("libraries = %q, want %q", jf.Libraries, want)
	}
	if cfg.Sync.Interval != 24*time.Hour {
		t.Errorf("interval = %v, want 24h", cfg.Sync.Interval)
	}
}

func TestLoadLegacyCatalogSourceFromFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(`
catalog_source:
  kind: jellyfin
  jellyfin:
    url: http://jellyfin:8096
    public_url: https://media.example.com/jellyfin/
    api_key: secret
    libraries: [番剧]
`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, override, want string
	}{
		{"配置文件", "", "https://media.example.com/jellyfin"},
		{"环境变量覆盖", "http://192.168.1.10:8096/", "http://192.168.1.10:8096"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.override != "" {
				setEnv(t, map[string]string{"CATALOG_SOURCE_JELLYFIN_PUBLIC_URL": tt.override})
			}
			cfg, err := LoadLegacy(path)
			if err != nil {
				t.Fatal(err)
			}
			if jf := cfg.CatalogSource.Jellyfin; jf.URL != "http://jellyfin:8096" || jf.PublicURL != tt.want {
				t.Errorf("url = %q, public_url = %q, want 内网地址不变且 public_url = %q", jf.URL, jf.PublicURL, tt.want)
			}
		})
	}
}

func TestLoadLegacyCatalogSourceWithoutPublicURL(t *testing.T) {
	setEnv(t, map[string]string{
		"CATALOG_SOURCE_KIND":               "jellyfin",
		"CATALOG_SOURCE_JELLYFIN_URL":       "http://jellyfin:8096",
		"CATALOG_SOURCE_JELLYFIN_API_KEY":   "secret",
		"CATALOG_SOURCE_JELLYFIN_LIBRARIES": "番剧",
	})
	cfg, err := LoadLegacy("")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.CatalogSource.Jellyfin.PublicURL; got != "" {
		t.Errorf("public_url = %q, want empty by default", got)
	}
}

func TestLoadLegacyDefaultsWithoutCatalogSource(t *testing.T) {
	cfg, err := LoadLegacy("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CatalogSource.Kind != "" || cfg.Sync.Interval != 0 {
		t.Errorf("默认应不启用目录源与定时同步，实际 kind=%q interval=%v", cfg.CatalogSource.Kind, cfg.Sync.Interval)
	}
}

func TestLoadLegacyTunablesFromEnv(t *testing.T) {
	setEnv(t, map[string]string{
		"CATALOG_SOURCE_JELLYFIN_LIST_TIMEOUT":   "10m",
		"CATALOG_SOURCE_JELLYFIN_POSTER_TIMEOUT": "2m",
		"SYNC_KEEP_RUNS":                         "1",
		"FOLLOW_SCAN_INTERVAL":                   "30s",
		"FOLLOW_CHECK_INTERVAL":                  "6h",
		"SCHEDULED_FETCH_INTERVAL":               "1h",
		"SCHEDULED_FETCH_WINDOW":                 "0", // 关闭定时拉取
		"SOURCES_BILIBILI_REQUESTS_PER_SECOND":   "0.5",
		"SOURCES_BILIBILI_BURST":                 "1",
		"SOURCES_BILIBILI_FETCH_CONCURRENCY":     "2",
		"SOURCES_BILIBILI_REQUEST_TIMEOUT":       "20s",
		"SOURCES_BAHAMUT_REQUESTS_PER_SECOND":    "1.5",
		"SOURCES_BAHAMUT_BURST":                  "3",
		"SOURCES_BAHAMUT_REQUEST_TIMEOUT":        "15s",
		"SOURCES_BAHAMUT_PROXY":                  " socks5://127.0.0.1:1080 ",
		"SOURCES_ANIMEKO_BASE_URL":               " https://danmaku-cn.myani.org/ ",
		"SOURCES_ANIMEKO_RATE_LIMIT":             "500ms",
		"SOURCES_ANIMEKO_PROXY":                  " http://127.0.0.1:7890 ",
		"SOURCES_DANDANPLAY_APP_ID":              " demo_app ",
		"SOURCES_DANDANPLAY_APP_SECRET":          " demo_secret ",
		"SOURCES_DANDANPLAY_WITH_RELATED":        "false",
		"SOURCES_DANDANPLAY_BASE_URL":            " https://dandan.example.com/proxy/ ",
		"SOURCES_DANDANPLAY_RATE_LIMIT":          "500ms",
		"SOURCES_DANDANPLAY_PROXY":               " socks5h://127.0.0.1:1080 ",
		"DANMAKU_FILE_MAX_FILES":                 "200",
		"DANMAKU_FILE_MAX_FILE_MB":               "64",
		"DANMAKU_FILE_MAX_UPLOAD_MB":             "256",
		"DANMAKU_FILE_SEASON_MAX_FILES":          "800",
		"DANMAKU_FILE_SEASON_MAX_UPLOAD_MB":      "512",
	})

	cfg, err := LoadLegacy("")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.CatalogSource.Jellyfin.ListTimeout; got != 10*time.Minute {
		t.Errorf("list_timeout = %v, want 10m", got)
	}
	if got := cfg.CatalogSource.Jellyfin.PosterTimeout; got != 2*time.Minute {
		t.Errorf("poster_timeout = %v, want 2m", got)
	}
	if cfg.Sync.KeepRuns != 1 {
		t.Errorf("keep_runs = %d, want 1", cfg.Sync.KeepRuns)
	}
	if want := (Follow{ScanInterval: 30 * time.Second, CheckInterval: 6 * time.Hour}); cfg.Follow != want {
		t.Errorf("follow = %+v, want %+v", cfg.Follow, want)
	}
	if want := (ScheduledFetch{Interval: time.Hour}); cfg.ScheduledFetch != want {
		t.Errorf("scheduled_fetch = %+v, want %+v", cfg.ScheduledFetch, want)
	}
	if want := (Bilibili{RequestsPerSecond: 0.5, Burst: 1, FetchConcurrency: 2, RequestTimeout: 20 * time.Second}); cfg.Sources.Bilibili != want {
		t.Errorf("sources.bilibili = %+v, want %+v", cfg.Sources.Bilibili, want)
	}
	if want := (Bahamut{RequestsPerSecond: 1.5, Burst: 3, RequestTimeout: 15 * time.Second, Proxy: "socks5://127.0.0.1:1080"}); cfg.Sources.Bahamut != want {
		t.Errorf("sources.bahamut = %+v, want %+v", cfg.Sources.Bahamut, want)
	}
	if want := (Animeko{BaseURL: "https://danmaku-cn.myani.org", RateLimit: 500 * time.Millisecond, Proxy: "http://127.0.0.1:7890"}); cfg.Sources.Animeko != want {
		t.Errorf("sources.animeko = %+v, want %+v", cfg.Sources.Animeko, want)
	}
	if want := (DandanplaySource{
		AppID:       "demo_app",
		AppSecret:   "demo_secret",
		WithRelated: false,
		BaseURL:     "https://dandan.example.com/proxy",
		RateLimit:   500 * time.Millisecond,
		Proxy:       "socks5h://127.0.0.1:1080",
	}); cfg.Sources.Dandanplay != want {
		t.Errorf("sources.dandanplay = %+v, want %+v", cfg.Sources.Dandanplay, want)
	}
	if want := (DanmakuFile{MaxFiles: 200, MaxFileMB: 64, MaxUploadMB: 256, SeasonMaxFiles: 800, SeasonMaxUploadMB: 512}); cfg.DanmakuFile != want {
		t.Errorf("danmaku_file = %+v, want %+v", cfg.DanmakuFile, want)
	}
}

// TestLoadLegacyAccepts 边界上合法的取值照常加载；SESSDATA 去掉首尾空白。
func TestLoadLegacyAccepts(t *testing.T) {
	const sessdata = "1a2b3c4d%2C1790000000%2Cabcde*a1" // 浏览器里看到的样子：逗号编码成了 %2C
	tests := []struct {
		key, value string
		got        func(*Config) any
		want       any
	}{
		{"DANDANPLAY_TOKEN", "", func(c *Config) any { return c.Dandanplay.Token }, ""},
		{"DANDANPLAY_TOKEN", "Abc-1.2_3~", func(c *Config) any { return c.Dandanplay.Token }, "Abc-1.2_3~"},
		{"DANDANPLAY_TOKEN", "...", func(c *Config) any { return c.Dandanplay.Token }, "..."},
		{"SOURCES_BILIBILI_SESSDATA", "", func(c *Config) any { return c.Sources.Bilibili.Sessdata }, ""},
		{"SOURCES_BILIBILI_SESSDATA", sessdata, func(c *Config) any { return c.Sources.Bilibili.Sessdata }, sessdata},
		{"SOURCES_BILIBILI_SESSDATA", " " + sessdata + "\n", func(c *Config) any { return c.Sources.Bilibili.Sessdata }, sessdata},
		{"SOURCES_BAHAMUT_PROXY", "", func(c *Config) any { return c.Sources.Bahamut.Proxy }, ""},
		{"SOURCES_BAHAMUT_PROXY", "http://127.0.0.1:7890", func(c *Config) any { return c.Sources.Bahamut.Proxy }, "http://127.0.0.1:7890"},
		{"SOURCES_BAHAMUT_PROXY", "https://user:pass@proxy.example.com:8443", func(c *Config) any { return c.Sources.Bahamut.Proxy }, "https://user:pass@proxy.example.com:8443"},
		{"SOURCES_BAHAMUT_PROXY", "socks5://127.0.0.1:1080", func(c *Config) any { return c.Sources.Bahamut.Proxy }, "socks5://127.0.0.1:1080"},
		{"SOURCES_BAHAMUT_PROXY", "socks5h://127.0.0.1:1080", func(c *Config) any { return c.Sources.Bahamut.Proxy }, "socks5h://127.0.0.1:1080"},
		{"SOURCES_ANIMEKO_BASE_URL", "https://api.animeko.org/", func(c *Config) any { return c.Sources.Animeko.BaseURL }, "https://api.animeko.org"},
		{"SOURCES_ANIMEKO_BASE_URL", " http://127.0.0.1:9000/custom/ ", func(c *Config) any { return c.Sources.Animeko.BaseURL }, "http://127.0.0.1:9000/custom"},
		{"SOURCES_ANIMEKO_PROXY", "", func(c *Config) any { return c.Sources.Animeko.Proxy }, ""},
		{"SOURCES_ANIMEKO_PROXY", "socks5h://127.0.0.1:1080", func(c *Config) any { return c.Sources.Animeko.Proxy }, "socks5h://127.0.0.1:1080"},
		{"SOURCES_DANDANPLAY_APP_ID", " app123 ", func(c *Config) any { return c.Sources.Dandanplay.AppID }, "app123"},
		{"SOURCES_DANDANPLAY_APP_SECRET", " sec456 ", func(c *Config) any { return c.Sources.Dandanplay.AppSecret }, "sec456"},
		{"SOURCES_DANDANPLAY_WITH_RELATED", "true", func(c *Config) any { return c.Sources.Dandanplay.WithRelated }, true},
		{"SOURCES_DANDANPLAY_BASE_URL", " https://api.dandanplay.net/ ", func(c *Config) any { return c.Sources.Dandanplay.BaseURL }, "https://api.dandanplay.net"},
		{"SOURCES_DANDANPLAY_PROXY", "", func(c *Config) any { return c.Sources.Dandanplay.Proxy }, ""},
		{"SOURCES_DANDANPLAY_PROXY", "http://127.0.0.1:7890", func(c *Config) any { return c.Sources.Dandanplay.Proxy }, "http://127.0.0.1:7890"},
	}
	for _, tt := range tests {
		t.Run(tt.key+"="+tt.value, func(t *testing.T) {
			setEnv(t, map[string]string{tt.key: tt.value})
			cfg, err := LoadLegacy("")
			if err != nil {
				t.Fatal(err)
			}
			if got := tt.got(cfg); got != tt.want {
				t.Errorf("%s = %#v, want %#v", tt.key, got, tt.want)
			}
		})
	}
}

// TestLoadLegacyDefersValidation 遗留业务配置即便残缺或非法，也不在 LoadLegacy 阶段阻断启动，
// 改为延迟到按组校验（Bootstrap 首次迁库）时拦截。
func TestLoadLegacyDefersValidation(t *testing.T) {
	jellyfin := map[string]string{
		"CATALOG_SOURCE_KIND":               "jellyfin",
		"CATALOG_SOURCE_JELLYFIN_URL":       "http://jellyfin:8096",
		"CATALOG_SOURCE_JELLYFIN_API_KEY":   "secret",
		"CATALOG_SOURCE_JELLYFIN_LIBRARIES": "番剧",
	}
	with := func(base map[string]string, k, v string) map[string]string {
		env := maps.Clone(base)
		env[k] = v
		return env
	}

	tests := []struct {
		name    string
		group   LegacyGroup
		env     map[string]string
		wantErr string
	}{
		{"缺 url", LegacyGroupCatalogSource, with(jellyfin, "CATALOG_SOURCE_JELLYFIN_URL", ""), "jellyfin.url"},
		{"url 不是 http(s)", LegacyGroupCatalogSource, with(jellyfin, "CATALOG_SOURCE_JELLYFIN_URL", "ftp://jellyfin"), "jellyfin.url"},
		{"url 没有主机", LegacyGroupCatalogSource, with(jellyfin, "CATALOG_SOURCE_JELLYFIN_URL", "http://"), "jellyfin.url"},
		{"url 带查询串", LegacyGroupCatalogSource, with(jellyfin, "CATALOG_SOURCE_JELLYFIN_URL", "http://jellyfin:8096/?api_key=secret"), "query or fragment"},
		{"url 带空查询串", LegacyGroupCatalogSource, with(jellyfin, "CATALOG_SOURCE_JELLYFIN_URL", "http://jellyfin:8096?"), "query or fragment"},
		{"url 带片段", LegacyGroupCatalogSource, with(jellyfin, "CATALOG_SOURCE_JELLYFIN_URL", "http://jellyfin:8096/#web"), "query or fragment"},
		{"public_url 不是 http(s)", LegacyGroupCatalogSource, with(jellyfin, "CATALOG_SOURCE_JELLYFIN_PUBLIC_URL", "ftp://media.example.com"), "jellyfin.public_url must be an http(s) URL"},
		{"public_url 是脚本", LegacyGroupCatalogSource, with(jellyfin, "CATALOG_SOURCE_JELLYFIN_PUBLIC_URL", "javascript:alert(1)"), "jellyfin.public_url must be an http(s) URL"},
		{"public_url 没有协议", LegacyGroupCatalogSource, with(jellyfin, "CATALOG_SOURCE_JELLYFIN_PUBLIC_URL", "//media.example.com"), "jellyfin.public_url must be an http(s) URL"},
		{"public_url 没有主机", LegacyGroupCatalogSource, with(jellyfin, "CATALOG_SOURCE_JELLYFIN_PUBLIC_URL", "https://"), "jellyfin.public_url must be an http(s) URL"},
		{"public_url 带查询串", LegacyGroupCatalogSource, with(jellyfin, "CATALOG_SOURCE_JELLYFIN_PUBLIC_URL", "https://media.example.com/?api_key=secret"), "jellyfin.public_url must not contain a query or fragment"},
		{"public_url 带空查询串", LegacyGroupCatalogSource, with(jellyfin, "CATALOG_SOURCE_JELLYFIN_PUBLIC_URL", "https://media.example.com?"), "jellyfin.public_url must not contain a query or fragment"},
		{"public_url 带片段", LegacyGroupCatalogSource, with(jellyfin, "CATALOG_SOURCE_JELLYFIN_PUBLIC_URL", "https://media.example.com/#web"), "jellyfin.public_url must not contain a query or fragment"},
		{"缺 api_key", LegacyGroupCatalogSource, with(jellyfin, "CATALOG_SOURCE_JELLYFIN_API_KEY", ""), "jellyfin.api_key"},
		{"缺 libraries", LegacyGroupCatalogSource, with(jellyfin, "CATALOG_SOURCE_JELLYFIN_LIBRARIES", ""), "jellyfin.libraries"},
		{"libraries 只有空白", LegacyGroupCatalogSource, with(jellyfin, "CATALOG_SOURCE_JELLYFIN_LIBRARIES", " , "), "jellyfin.libraries"},
		{"list_timeout 为 0", LegacyGroupCatalogSource, with(jellyfin, "CATALOG_SOURCE_JELLYFIN_LIST_TIMEOUT", "0"), "jellyfin.list_timeout"},
		{"poster_timeout 为 0", LegacyGroupCatalogSource, with(jellyfin, "CATALOG_SOURCE_JELLYFIN_POSTER_TIMEOUT", "0"), "jellyfin.poster_timeout"},
		{"interval 为负", LegacyGroupSync, map[string]string{"SYNC_INTERVAL": "-1h"}, "sync.interval"},
		{"interval 语法错误", LegacyGroupSync, map[string]string{"SYNC_INTERVAL": "not-a-duration"}, "sync"},
		{"keep_runs 为 0", LegacyGroupSync, map[string]string{"SYNC_KEEP_RUNS": "0"}, "sync.keep_runs"},
		{"token 含斜杠", LegacyGroupDandanplay, map[string]string{"DANDANPLAY_TOKEN": "a/b"}, "dandanplay.token"},
		{"token 含空格", LegacyGroupDandanplay, map[string]string{"DANDANPLAY_TOKEN": "a b"}, "dandanplay.token"},
		{"token 含百分号编码", LegacyGroupDandanplay, map[string]string{"DANDANPLAY_TOKEN": "a%20b"}, "dandanplay.token"},
		{"token 含问号", LegacyGroupDandanplay, map[string]string{"DANDANPLAY_TOKEN": "a?b"}, "dandanplay.token"},
		{"token 含中文", LegacyGroupDandanplay, map[string]string{"DANDANPLAY_TOKEN": "令牌"}, "dandanplay.token"},
		{"token 为 .", LegacyGroupDandanplay, map[string]string{"DANDANPLAY_TOKEN": "."}, "dandanplay.token"},
		{"token 为 ..", LegacyGroupDandanplay, map[string]string{"DANDANPLAY_TOKEN": ".."}, "dandanplay.token"},
		{"scan_interval 为 0", LegacyGroupFollow, map[string]string{"FOLLOW_SCAN_INTERVAL": "0"}, "follow.scan_interval"},
		{"check_interval 为 0", LegacyGroupFollow, map[string]string{"FOLLOW_CHECK_INTERVAL": "0"}, "follow.check_interval"},
		{"scheduled_fetch.interval 为 0", LegacyGroupScheduledFetch, map[string]string{"SCHEDULED_FETCH_INTERVAL": "0"}, "scheduled_fetch.interval"},
		{"scheduled_fetch.window 为负", LegacyGroupScheduledFetch, map[string]string{"SCHEDULED_FETCH_WINDOW": "-1h"}, "scheduled_fetch.window"},
		{"requests_per_second 为 0", LegacyGroupSourceBilibili, map[string]string{"SOURCES_BILIBILI_REQUESTS_PER_SECOND": "0"}, "sources.bilibili.requests_per_second"},
		{"requests_per_second 为负", LegacyGroupSourceBilibili, map[string]string{"SOURCES_BILIBILI_REQUESTS_PER_SECOND": "-1"}, "sources.bilibili.requests_per_second"},
		{"requests_per_second 为 NaN", LegacyGroupSourceBilibili, map[string]string{"SOURCES_BILIBILI_REQUESTS_PER_SECOND": "NaN"}, "sources.bilibili.requests_per_second"},
		{"requests_per_second 为 +Inf", LegacyGroupSourceBilibili, map[string]string{"SOURCES_BILIBILI_REQUESTS_PER_SECOND": "+Inf"}, "sources.bilibili.requests_per_second"},
		{"burst 为 0", LegacyGroupSourceBilibili, map[string]string{"SOURCES_BILIBILI_BURST": "0"}, "sources.bilibili.burst"},
		{"fetch_concurrency 为 0", LegacyGroupSourceBilibili, map[string]string{"SOURCES_BILIBILI_FETCH_CONCURRENCY": "0"}, "sources.bilibili.fetch_concurrency"},
		{"request_timeout 为 0", LegacyGroupSourceBilibili, map[string]string{"SOURCES_BILIBILI_REQUEST_TIMEOUT": "0"}, "sources.bilibili.request_timeout"},
		{"bahamut requests_per_second 为 0", LegacyGroupSourceBahamut, map[string]string{"SOURCES_BAHAMUT_REQUESTS_PER_SECOND": "0"}, "sources.bahamut.requests_per_second"},
		{"bahamut requests_per_second 为负", LegacyGroupSourceBahamut, map[string]string{"SOURCES_BAHAMUT_REQUESTS_PER_SECOND": "-1"}, "sources.bahamut.requests_per_second"},
		{"bahamut requests_per_second 为 NaN", LegacyGroupSourceBahamut, map[string]string{"SOURCES_BAHAMUT_REQUESTS_PER_SECOND": "NaN"}, "sources.bahamut.requests_per_second"},
		{"bahamut requests_per_second 为 +Inf", LegacyGroupSourceBahamut, map[string]string{"SOURCES_BAHAMUT_REQUESTS_PER_SECOND": "+Inf"}, "sources.bahamut.requests_per_second"},
		{"bahamut burst 为 0", LegacyGroupSourceBahamut, map[string]string{"SOURCES_BAHAMUT_BURST": "0"}, "sources.bahamut.burst"},
		{"bahamut request_timeout 为 0", LegacyGroupSourceBahamut, map[string]string{"SOURCES_BAHAMUT_REQUEST_TIMEOUT": "0"}, "sources.bahamut.request_timeout"},
		{"bahamut proxy 协议不支持", LegacyGroupSourceBahamut, map[string]string{"SOURCES_BAHAMUT_PROXY": "ftp://127.0.0.1:21"}, "sources.bahamut.proxy"},
		{"bahamut proxy 无主机", LegacyGroupSourceBahamut, map[string]string{"SOURCES_BAHAMUT_PROXY": "http://"}, "sources.bahamut.proxy"},
		{"bahamut proxy 无协议", LegacyGroupSourceBahamut, map[string]string{"SOURCES_BAHAMUT_PROXY": "127.0.0.1:7890"}, "sources.bahamut.proxy"},
		{"animeko base_url 为空", LegacyGroupSourceAnimeko, map[string]string{"SOURCES_ANIMEKO_BASE_URL": " "}, "sources.animeko.base_url"},
		{"animeko base_url 不是 http(s)", LegacyGroupSourceAnimeko, map[string]string{"SOURCES_ANIMEKO_BASE_URL": "ftp://api.animeko.org"}, "sources.animeko.base_url"},
		{"animeko base_url 无主机", LegacyGroupSourceAnimeko, map[string]string{"SOURCES_ANIMEKO_BASE_URL": "https://"}, "sources.animeko.base_url"},
		{"animeko base_url 带查询串", LegacyGroupSourceAnimeko, map[string]string{"SOURCES_ANIMEKO_BASE_URL": "https://api.animeko.org/?a=1"}, "query or fragment"},
		{"animeko base_url 带空查询串", LegacyGroupSourceAnimeko, map[string]string{"SOURCES_ANIMEKO_BASE_URL": "https://api.animeko.org?"}, "query or fragment"},
		{"animeko base_url 带片段", LegacyGroupSourceAnimeko, map[string]string{"SOURCES_ANIMEKO_BASE_URL": "https://api.animeko.org/#top"}, "query or fragment"},
		{"animeko rate_limit 为 0", LegacyGroupSourceAnimeko, map[string]string{"SOURCES_ANIMEKO_RATE_LIMIT": "0"}, "sources.animeko.rate_limit"},
		{"animeko rate_limit 为负", LegacyGroupSourceAnimeko, map[string]string{"SOURCES_ANIMEKO_RATE_LIMIT": "-100ms"}, "sources.animeko.rate_limit"},
		{"animeko proxy 协议不支持", LegacyGroupSourceAnimeko, map[string]string{"SOURCES_ANIMEKO_PROXY": "ftp://127.0.0.1:21"}, "sources.animeko.proxy"},
		{"animeko proxy 无主机", LegacyGroupSourceAnimeko, map[string]string{"SOURCES_ANIMEKO_PROXY": "http://"}, "sources.animeko.proxy"},
		{"animeko proxy 无协议", LegacyGroupSourceAnimeko, map[string]string{"SOURCES_ANIMEKO_PROXY": "127.0.0.1:7890"}, "sources.animeko.proxy"},
		{"dandanplay base_url 为空", LegacyGroupSourceDandanplay, map[string]string{"SOURCES_DANDANPLAY_BASE_URL": " "}, "sources.dandanplay.base_url"},
		{"dandanplay base_url 不是 http(s)", LegacyGroupSourceDandanplay, map[string]string{"SOURCES_DANDANPLAY_BASE_URL": "ftp://api.dandanplay.net"}, "sources.dandanplay.base_url"},
		{"dandanplay base_url 无主机", LegacyGroupSourceDandanplay, map[string]string{"SOURCES_DANDANPLAY_BASE_URL": "https://"}, "sources.dandanplay.base_url"},
		{"dandanplay base_url 带查询串", LegacyGroupSourceDandanplay, map[string]string{"SOURCES_DANDANPLAY_BASE_URL": "https://api.dandanplay.net/?a=1"}, "query or fragment"},
		{"dandanplay base_url 带片段", LegacyGroupSourceDandanplay, map[string]string{"SOURCES_DANDANPLAY_BASE_URL": "https://api.dandanplay.net/#top"}, "query or fragment"},
		{"dandanplay rate_limit 为 0", LegacyGroupSourceDandanplay, map[string]string{"SOURCES_DANDANPLAY_RATE_LIMIT": "0"}, "sources.dandanplay.rate_limit"},
		{"dandanplay rate_limit 为负", LegacyGroupSourceDandanplay, map[string]string{"SOURCES_DANDANPLAY_RATE_LIMIT": "-100ms"}, "sources.dandanplay.rate_limit"},
		{"dandanplay proxy 协议不支持", LegacyGroupSourceDandanplay, map[string]string{"SOURCES_DANDANPLAY_PROXY": "ftp://127.0.0.1:21"}, "sources.dandanplay.proxy"},
		{"dandanplay proxy 无主机", LegacyGroupSourceDandanplay, map[string]string{"SOURCES_DANDANPLAY_PROXY": "http://"}, "sources.dandanplay.proxy"},
		{"dandanplay proxy 无协议", LegacyGroupSourceDandanplay, map[string]string{"SOURCES_DANDANPLAY_PROXY": "127.0.0.1:7890"}, "sources.dandanplay.proxy"},
		{"max_files 为 0", LegacyGroupDanmakuFile, map[string]string{"DANMAKU_FILE_MAX_FILES": "0"}, "danmaku_file"},
		{"max_file_mb 为 0", LegacyGroupDanmakuFile, map[string]string{"DANMAKU_FILE_MAX_FILE_MB": "0"}, "danmaku_file"},
		{"max_upload_mb 为 0", LegacyGroupDanmakuFile, map[string]string{"DANMAKU_FILE_MAX_UPLOAD_MB": "0"}, "danmaku_file"},
		{"season_max_files 为 0", LegacyGroupDanmakuFile, map[string]string{"DANMAKU_FILE_SEASON_MAX_FILES": "0"}, "danmaku_file"},
		{"season_max_upload_mb 为 0", LegacyGroupDanmakuFile, map[string]string{"DANMAKU_FILE_SEASON_MAX_UPLOAD_MB": "0"}, "danmaku_file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setEnv(t, tt.env)

			cfg, err := LoadLegacy("")
			if err != nil {
				t.Fatalf("LoadLegacy() unexpected error = %v (legacy errors must not block LoadLegacy)", err)
			}
			err = cfg.ValidateLegacyGroup(tt.group)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("ValidateLegacyGroup(%s) = %v, want containing %q", tt.group, err, tt.wantErr)
			}
		})
	}
}

func TestSyncIntervalAllowedWithoutCatalogSource(t *testing.T) {
	setEnv(t, map[string]string{"SYNC_INTERVAL": "24h"})
	cfg, err := LoadLegacy("")
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.ValidateLegacyGroup(LegacyGroupSync); err != nil {
		t.Errorf("sync.interval > 0 without catalog_source.kind should be valid, got %v", err)
	}
	if err := cfg.ValidateLegacyGroup(LegacyGroupCatalogSource); err != nil {
		t.Errorf("empty catalog_source should be valid, got %v", err)
	}
}

func TestLoadLegacyDetectsResiduals(t *testing.T) {
	t.Run("无遗留配置时无残留", func(t *testing.T) {
		cfg, err := LoadLegacy("")
		if err != nil {
			t.Fatal(err)
		}
		if got := cfg.Legacy.ResidualGroups(); len(got) != 0 {
			t.Errorf("ResidualGroups() = %v, want empty", got)
		}
	})

	t.Run("空字符串环境变量占位不算残留", func(t *testing.T) {
		setEnv(t, map[string]string{
			"DANDANPLAY_TOKEN":                   "",
			"CATALOG_SOURCE_KIND":                "",
			"CATALOG_SOURCE_JELLYFIN_PUBLIC_URL": "",
			"SOURCES_BILIBILI_SESSDATA":          "",
			"SOURCES_BAHAMUT_PROXY":              "",
		})
		cfg, err := LoadLegacy("")
		if err != nil {
			t.Fatal(err)
		}
		if got := cfg.Legacy.ResidualGroups(); len(got) != 0 {
			t.Errorf("ResidualGroups() = %v, want empty", got)
		}
	})

	t.Run("环境变量显式传入非空旧配置精确按组探测", func(t *testing.T) {
		setEnv(t, map[string]string{
			"CATALOG_SOURCE_KIND":             "jellyfin", // 残缺目录源也应探测到
			"SYNC_INTERVAL":                   "0",        // 显式写 "0" 仍算非空残留
			"SOURCES_DANDANPLAY_WITH_RELATED": "false",
		})
		cfg, err := LoadLegacy("")
		if err != nil {
			t.Fatal(err)
		}
		want := []LegacyGroup{
			LegacyGroupCatalogSource,
			LegacyGroupSync,
			LegacyGroupSourceDandanplay,
		}
		if diff := cmp.Diff(want, cfg.Legacy.ResidualGroups()); diff != "" {
			t.Errorf("ResidualGroups (-want +got):\n%s", diff)
		}
	})

	t.Run("YAML 空占位不算残留，非空字段算残留", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.yaml")
		content := `
dandanplay:
  token: ""
catalog_source:
  kind: ""
  jellyfin:
    url: ""
    libraries: []
sync:
  interval: 24h
sources:
  bilibili:
    sessdata: ""
    burst: 10
  bahamut:
    proxy: ""
`
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadLegacy(path)
		if err != nil {
			t.Fatal(err)
		}
		want := []LegacyGroup{
			LegacyGroupSync,
			LegacyGroupSourceBilibili,
		}
		if diff := cmp.Diff(want, cfg.Legacy.ResidualGroups()); diff != "" {
			t.Errorf("ResidualGroups (-want +got):\n%s", diff)
		}
	})

	t.Run("示例配置文件不含遗留业务配置残留", func(t *testing.T) {
		cfg, err := LoadLegacy("../../configs/config.example.yaml")
		if err != nil {
			t.Fatal(err)
		}
		if got := cfg.Legacy.ResidualGroups(); len(got) != 0 {
			t.Errorf("config.example.yaml 不应包含遗留业务配置残留，实际 %v", got)
		}
	})
}

func TestLoadLegacyRejectsUnsupportedKind(t *testing.T) {
	for _, kind := range []string{"plex", "Jellyfin"} {
		t.Run(kind, func(t *testing.T) {
			setEnv(t, map[string]string{"CATALOG_SOURCE_KIND": kind})
			cfg, err := LoadLegacy("")
			if err != nil {
				t.Fatalf("LoadLegacy() unexpected error = %v", err)
			}
			err = cfg.ValidateLegacyGroup(LegacyGroupCatalogSource)
			if err == nil || !strings.Contains(err.Error(), `catalog_source.kind must be empty or "jellyfin"`) || strings.Contains(err.Error(), kind) {
				t.Errorf("err = %v, want 列出允许的取值且不含配置的值", err)
			}
		})
	}
}

func TestLoadLegacyRejectsInvalidSessdata(t *testing.T) {
	for _, sessdata := range []string{"abc,1790000000", "abc def", "abc;def", `"abc"`, `abc\def`, "令牌"} {
		t.Run(sessdata, func(t *testing.T) {
			setEnv(t, map[string]string{"SOURCES_BILIBILI_SESSDATA": sessdata})
			cfg, err := LoadLegacy("")
			if err != nil {
				t.Fatalf("LoadLegacy() unexpected error = %v", err)
			}
			err = cfg.ValidateLegacyGroup(LegacyGroupSourceBilibili)
			if err == nil || !strings.Contains(err.Error(), "sources.bilibili.sessdata") || strings.Contains(err.Error(), sessdata) {
				t.Errorf("err = %v, want 提到 sources.bilibili.sessdata 且不含它的值", err)
			}
		})
	}
}

func TestLoadLegacySourcesBilibiliFromFileAndEnvOverride(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(`
sources:
  bilibili:
    sessdata: " file_cookie%2C123 "
    requests_per_second: 1.5
    burst: 4
    fetch_concurrency: 3
    request_timeout: 15s
`), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadLegacy(path)
	if err != nil {
		t.Fatal(err)
	}
	want := Bilibili{
		Sessdata:          "file_cookie%2C123",
		RequestsPerSecond: 1.5,
		Burst:             4,
		FetchConcurrency:  3,
		RequestTimeout:    15 * time.Second,
	}
	if cfg.Sources.Bilibili != want {
		t.Errorf("sources.bilibili = %+v, want %+v", cfg.Sources.Bilibili, want)
	}

	setEnv(t, map[string]string{
		"SOURCES_BILIBILI_SESSDATA":            "env_cookie%2C456",
		"SOURCES_BILIBILI_REQUESTS_PER_SECOND": "2.5",
	})
	cfg, err = LoadLegacy(path)
	if err != nil {
		t.Fatal(err)
	}
	want.Sessdata = "env_cookie%2C456"
	want.RequestsPerSecond = 2.5
	if cfg.Sources.Bilibili != want {
		t.Errorf("override sources.bilibili = %+v, want %+v", cfg.Sources.Bilibili, want)
	}
}

func TestLoadLegacyRejectsLegacyBilibiliYAMLKey(t *testing.T) {
	tests := []struct {
		name string
		yaml string
	}{
		{"带子键", "bilibili:\n  sessdata: abc\n"},
		{"空字符串子键", "bilibili:\n  sessdata: \"\"\n"},
		{"空映射", "bilibili: {}\n"},
		{"null 值", "bilibili:\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(tt.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := LoadLegacy(path)
			if err == nil || !strings.Contains(err.Error(), "bilibili") || !strings.Contains(err.Error(), "sources.bilibili") {
				t.Errorf("err = %v, want rejecting legacy bilibili key and prompting migration to sources.bilibili", err)
			}
		})
	}
}

func TestLoadLegacyBilibiliEnvGuard(t *testing.T) {
	t.Run("非空旧环境变量直接报错且不泄露值", func(t *testing.T) {
		const secret = "secret_sessdata_value"
		for _, tt := range []struct {
			key, val string
		}{
			{"BILIBILI_SESSDATA", secret},
			{"BILIBILI_REQUESTS_PER_SECOND", "5"},
			{"BILIBILI_BURST", "2"},
		} {
			t.Run(tt.key, func(t *testing.T) {
				setEnv(t, map[string]string{tt.key: tt.val})
				_, err := LoadLegacy("")
				wantKey := config.EnvPrefix + "_" + tt.key
				if err == nil || !strings.Contains(err.Error(), wantKey) || !strings.Contains(err.Error(), "DANFUSE_SOURCES_BILIBILI_") {
					t.Fatalf("err = %v, want naming %s and DANFUSE_SOURCES_BILIBILI_*", err, wantKey)
				}
				if strings.Contains(err.Error(), tt.val) {
					t.Errorf("err = %v must not contain env value %q", err, tt.val)
				}
			})
		}
	})

	t.Run("空字符串旧环境变量放行", func(t *testing.T) {
		setEnv(t, map[string]string{"BILIBILI_SESSDATA": ""})
		cfg, err := LoadLegacy("")
		if err != nil {
			t.Fatalf("LoadLegacy() unexpected error = %v", err)
		}
		if cfg.Sources.Bilibili.Sessdata != "" {
			t.Errorf("sessdata = %q, want empty", cfg.Sources.Bilibili.Sessdata)
		}
	})
}

func TestLoadLegacyRejectsInvalidProxyWithoutLeakingCredentials(t *testing.T) {
	const secret = "s3cr3t_proxy_pass"
	for _, tt := range []struct {
		group   LegacyGroup
		envKey  string
		wantKey string
	}{
		{LegacyGroupSourceBahamut, "SOURCES_BAHAMUT_PROXY", "sources.bahamut.proxy"},
		{LegacyGroupSourceAnimeko, "SOURCES_ANIMEKO_PROXY", "sources.animeko.proxy"},
		{LegacyGroupSourceDandanplay, "SOURCES_DANDANPLAY_PROXY", "sources.dandanplay.proxy"},
	} {
		t.Run(tt.wantKey, func(t *testing.T) {
			setEnv(t, map[string]string{
				tt.envKey: "ftp://user:" + secret + "@proxy.example.com:21",
			})
			cfg, err := LoadLegacy("")
			if err != nil {
				t.Fatalf("LoadLegacy() unexpected error = %v", err)
			}
			err = cfg.ValidateLegacyGroup(tt.group)
			if err == nil || !strings.Contains(err.Error(), tt.wantKey) {
				t.Fatalf("err = %v, want mentioning %s", err, tt.wantKey)
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("err = %v must not leak proxy credentials", err)
			}
		})
	}
}

func TestConfigLoadWithLegacyKeys(t *testing.T) {
	const dsn = "postgres://localhost/danfuse"
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("database:\n  dsn: "+dsn+"\nsync:\n  interval: 24h\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(path, LegacyKeys()...); err != nil {
		t.Fatalf("config.Load with LegacyKeys failed: %v", err)
	}

	badPath := filepath.Join(t.TempDir(), "bad.yaml")
	if err := os.WriteFile(badPath, []byte("database:\n  dsn: "+dsn+"\nsync:\n  unknown_sync: 1h\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(badPath, LegacyKeys()...); err == nil || !strings.Contains(err.Error(), "unknown_sync") {
		t.Errorf("err = %v, want rejecting unknown_sync", err)
	}
}
