package service_test

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kzw200015/gokit/testutil"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/gokit/database/dbtest"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/settings"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestMain(m *testing.M) {
	testenv.DB.Main(m)
}

func TestMigrationLeavesNewSettingsTablesEmpty(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)

	// 模拟 -migrate-only：只执行数据库结构迁移后，11 张新建系统设置表必须为 0 行，
	// 既有 ch_convert_settings 保留原样（1 行，mode = 'follow'）。
	for _, table := range []string{
		"dandanplay_settings",
		"catalog_source_settings",
		"catalog_source_jellyfin_settings",
		"sync_settings",
		"follow_settings",
		"scheduled_fetch_settings",
		"danmaku_file_settings",
		"source_bilibili_settings",
		"source_bahamut_settings",
		"source_animeko_settings",
		"source_dandanplay_settings",
	} {
		if n := dbtest.QueryInt(t, pool, "SELECT count(*) FROM "+table); n != 0 {
			t.Errorf("freshly migrated table %s has %d rows, want 0", table, n)
		}
	}
	if n := dbtest.QueryInt(t, pool, "SELECT count(*) FROM ch_convert_settings"); n != 1 {
		t.Errorf("ch_convert_settings has %d rows, want 1", n)
	}
	testenv.AssertInvariants(t, pool)
}

func TestBootstrapEmptyDBWritesDefaults(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)
	var logBuf testutil.LockedBuffer
	defaults := settings.Defaults()
	got, err := settingssvc.Bootstrap(t.Context(), pool, &defaults, testutil.SlogTo(&logBuf))
	if err != nil {
		t.Fatalf("Bootstrap() error = %v", err)
	}
	want := settingssvc.Snapshot{
		ChConvert:      chconvert.PolicyFollow,
		Dandanplay:     defaults.Dandanplay,
		CatalogSource:  settings.CatalogSource{}, // 未启用目录源时子表无行
		Sync:           defaults.Sync,
		Follow:         defaults.Follow,
		ScheduledFetch: defaults.ScheduledFetch,
		DanmakuFile:    defaults.DanmakuFile,
		Sources:        defaults.Sources,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Snapshot (-want +got):\n%s", diff)
	}
	if strings.Contains(logBuf.String(), "level=WARN") {
		t.Errorf("unexpected WARN log on clean empty DB bootstrap:\n%s", logBuf.String())
	}
	testenv.AssertInvariants(t, pool)
}

func TestBootstrapMigratesLegacyConfigAndPreservesChConvert(t *testing.T) {
	pool := testenv.DB.Pool(t)

	// 模拟老用户此前已在管理界面修改过简繁转换策略
	if _, err := pool.Exec(t.Context(), `UPDATE ch_convert_settings SET mode = 'simplified' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), "config.yaml")
	yamlContent := `
database:
  dsn: postgres://localhost/danfuse
dandanplay:
  token: "my-legacy-token"
catalog_source:
  kind: jellyfin
  jellyfin:
    url: "http://jellyfin:8096/jf/"
    public_url: "https://media.example.com/jf/"
    api_key: "jf-secret-key"
    libraries: ["番剧", " ", "电影"]
    list_timeout: 3m
    poster_timeout: 45s
sync:
  interval: 6h
  keep_runs: 50
follow:
  scan_interval: 2m
  check_interval: 8h
scheduled_fetch:
  interval: 24h
  window: 0
sources:
  bilibili:
    sessdata: "1a2b%2C1790000000%2Cabc"
    requests_per_second: 1.5
    burst: 4
    fetch_concurrency: 6
    request_timeout: 15s
  bahamut:
    requests_per_second: 0.5
    burst: 2
    request_timeout: 12s
    proxy: "socks5://127.0.0.1:1080"
  animeko:
    base_url: "https://mirror.animeko.example/api/"
    rate_limit: 500ms
    proxy: "http://127.0.0.1:7890"
  dandanplay:
    app_id: "dd-app"
    app_secret: "dd-secret"
    with_related: false
    base_url: "https://dd.example.com/"
    rate_limit: 300ms
    proxy: "socks5h://127.0.0.1:1080"
danmaku_file:
  max_files: 100
  max_file_mb: 20
  max_upload_mb: 80
  season_max_files: 600
  season_max_upload_mb: 300
`
	if err := os.WriteFile(path, []byte(yamlContent), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := settings.LoadLegacy(path)
	if err != nil {
		t.Fatalf("settings.LoadLegacy() error = %v", err)
	}

	var logBuf testutil.LockedBuffer
	got, err := settingssvc.Bootstrap(t.Context(), pool, cfg, testutil.SlogTo(&logBuf))
	if err != nil {
		t.Fatalf("Bootstrap() error = %v", err)
	}
	want := settingssvc.Snapshot{
		ChConvert:  chconvert.PolicySimplified,
		Dandanplay: settings.Dandanplay{Token: "my-legacy-token"},
		CatalogSource: settings.CatalogSource{
			Kind: settings.KindJellyfin,
			Jellyfin: settings.Jellyfin{
				URL:           "http://jellyfin:8096/jf",
				PublicURL:     "https://media.example.com/jf",
				APIKey:        "jf-secret-key",
				Libraries:     []string{"番剧", "电影"},
				ListTimeout:   3 * time.Minute,
				PosterTimeout: 45 * time.Second,
			},
		},
		Sync:           settings.Sync{Interval: 6 * time.Hour, KeepRuns: 50},
		Follow:         settings.Follow{ScanInterval: 2 * time.Minute, CheckInterval: 8 * time.Hour},
		ScheduledFetch: settings.ScheduledFetch{Interval: 24 * time.Hour, Window: 0},
		DanmakuFile: settings.DanmakuFile{
			MaxFiles: 100, MaxFileMB: 20, MaxUploadMB: 80, SeasonMaxFiles: 600, SeasonMaxUploadMB: 300,
		},
		Sources: settings.Sources{
			Bilibili: settings.Bilibili{
				Sessdata: "1a2b%2C1790000000%2Cabc", RequestsPerSecond: 1.5, Burst: 4, FetchConcurrency: 6, RequestTimeout: 15 * time.Second,
			},
			Bahamut: settings.Bahamut{
				RequestsPerSecond: 0.5, Burst: 2, RequestTimeout: 12 * time.Second, Proxy: "socks5://127.0.0.1:1080",
			},
			Animeko: settings.Animeko{
				BaseURL: "https://mirror.animeko.example/api", RateLimit: 500 * time.Millisecond, Proxy: "http://127.0.0.1:7890",
			},
			Dandanplay: settings.DandanplaySource{
				AppID: "dd-app", AppSecret: "dd-secret", WithRelated: false, BaseURL: "https://dd.example.com", RateLimit: 300 * time.Millisecond, Proxy: "socks5h://127.0.0.1:1080",
			},
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Snapshot (-want +got):\n%s", diff)
	}
	if strings.Contains(logBuf.String(), "level=WARN") {
		t.Errorf("first-time migration should not emit WARN log:\n%s", logBuf.String())
	}
	testenv.AssertInvariants(t, pool)
}

func TestBootstrapSyncIntervalDecoupledFromCatalogSource(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)

	cfg := settings.Defaults()
	cfg.CatalogSource.Kind = ""
	cfg.Sync.Interval = 12 * time.Hour

	snap, err := settingssvc.Bootstrap(t.Context(), pool, &cfg, testutil.Logger(t))
	if err != nil {
		t.Fatalf("Bootstrap() error = %v", err)
	}
	if snap.Sync.Interval != 12*time.Hour {
		t.Errorf("sync.interval = %v, want 12h", snap.Sync.Interval)
	}
	if snap.CatalogSource.Kind != "" {
		t.Errorf("catalog_source.kind = %q, want empty", snap.CatalogSource.Kind)
	}
	testenv.AssertInvariants(t, pool)
}

func TestBootstrapFirstRunFailsFastOnInvalidLegacyConfig(t *testing.T) {
	t.Run("残缺 Jellyfin 配置首次迁库 fail-fast", func(t *testing.T) {
		pool := testenv.DB.Pool(t)

		cfg := settings.Defaults()
		cfg.CatalogSource.Kind = settings.KindJellyfin
		// 缺少 url / api_key / libraries

		_, err := settingssvc.Bootstrap(t.Context(), pool, &cfg, testutil.Logger(t))
		if err == nil || !strings.Contains(err.Error(), "catalog_source.jellyfin.url") {
			t.Fatalf("Bootstrap() err = %v, want containing catalog_source.jellyfin.url", err)
		}
		if n := dbtest.QueryInt(t, pool, "SELECT count(*) FROM catalog_source_settings"); n != 0 {
			t.Errorf("catalog_source_settings has %d rows after failed bootstrap, want 0", n)
		}
		testenv.AssertInvariants(t, pool)
	})

	t.Run("环境变量语法错误首次迁库 fail-fast", func(t *testing.T) {
		pool := testenv.DB.Pool(t)
		t.Setenv("DANFUSE_DATABASE_DSN", "postgres://localhost/danfuse")
		t.Setenv("DANFUSE_SYNC_INTERVAL", "not-a-duration")

		cfg, err := settings.LoadLegacy("")
		if err != nil {
			t.Fatalf("Load() unexpected error = %v", err)
		}
		if _, err := settingssvc.Bootstrap(t.Context(), pool, cfg, testutil.Logger(t)); err == nil || !strings.Contains(err.Error(), "sync") {
			t.Fatalf("Bootstrap() err = %v, want sync decode error", err)
		}
	})

	t.Run("非法代理地址首次迁库 fail-fast 且不泄露密码", func(t *testing.T) {
		pool := testenv.DB.Pool(t)
		const secret = "top_secret_proxy_pass"
		t.Setenv("DANFUSE_DATABASE_DSN", "postgres://localhost/danfuse")
		t.Setenv("DANFUSE_SOURCES_BAHAMUT_PROXY", "ftp://user:"+secret+"@proxy.example.com:21")

		cfg, err := settings.LoadLegacy("")
		if err != nil {
			t.Fatalf("Load() unexpected error = %v", err)
		}
		_, err = settingssvc.Bootstrap(t.Context(), pool, cfg, testutil.Logger(t))
		if err == nil || !strings.Contains(err.Error(), "sources.bahamut.proxy") {
			t.Fatalf("Bootstrap() err = %v, want sources.bahamut.proxy error", err)
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("error leaked proxy secret: %v", err)
		}
		// 靠后组校验失败不应留下前面组已写入的半迁移状态
		if n := dbtest.QueryInt(t, pool, "SELECT count(*) FROM dandanplay_settings"); n != 0 {
			t.Errorf("dandanplay_settings has %d rows after failed bootstrap, want 0", n)
		}
	})
}

func TestBootstrapExistingRowsIgnoreBrokenLegacyAndWarnOnceWithoutSecrets(t *testing.T) {
	pool := testenv.DB.Pool(t)

	// 第一次初始化：写入有效初始设置
	initial := settings.Defaults()
	initial.Dandanplay.Token = "original-token"
	initial.CatalogSource = settings.CatalogSource{
		Kind: settings.KindJellyfin,
		Jellyfin: settings.Jellyfin{
			URL:           "http://jf-orig:8096",
			APIKey:        "orig-api-key",
			Libraries:     []string{"番剧"},
			ListTimeout:   2 * time.Minute,
			PosterTimeout: 30 * time.Second,
		},
	}
	initial.Sync = settings.Sync{Interval: 24 * time.Hour, KeepRuns: 20}
	wantSnapshot, err := settingssvc.Bootstrap(t.Context(), pool, &initial, testutil.Logger(t))
	if err != nil {
		t.Fatalf("initial Bootstrap() error = %v", err)
	}

	// 第二次重启：环境变量残留残缺/非法的旧配置及新敏感凭据，以及一个空占位环境变量
	const (
		newToken     = "LEAK_TEST_TOKEN_999"
		newSessdata  = "LEAK_TEST_SESSDATA_999"
		newAppSecret = "LEAK_TEST_APP_SECRET_999"
		newProxyPass = "LEAK_TEST_PROXY_PASS_999"
	)
	t.Setenv("DANFUSE_DATABASE_DSN", "postgres://localhost/danfuse")
	t.Setenv("DANFUSE_DANDANPLAY_TOKEN", newToken)
	t.Setenv("DANFUSE_CATALOG_SOURCE_KIND", "jellyfin") // 残缺：缺 url/api_key/libraries
	t.Setenv("DANFUSE_SYNC_INTERVAL", "not-a-duration") // 语法非法
	t.Setenv("DANFUSE_SOURCES_BILIBILI_SESSDATA", newSessdata)
	t.Setenv("DANFUSE_SOURCES_BAHAMUT_PROXY", "ftp://u:"+newProxyPass+"@bad:21")
	t.Setenv("DANFUSE_SOURCES_DANDANPLAY_APP_SECRET", newAppSecret)
	t.Setenv("DANFUSE_SOURCES_ANIMEKO_PROXY", "") // 空占位不算残留

	reloadedCfg, err := settings.LoadLegacy("")
	if err != nil {
		t.Fatalf("Load() with broken legacy config should succeed, got %v", err)
	}

	var logBuf testutil.LockedBuffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	gotSnapshot, err := settingssvc.Bootstrap(t.Context(), pool, reloadedCfg, logger)
	if err != nil {
		t.Fatalf("second Bootstrap() should ignore residual broken legacy config, got %v", err)
	}

	// 数据库值必须原封不动
	if diff := cmp.Diff(wantSnapshot, gotSnapshot); diff != "" {
		t.Errorf("DB snapshot changed on restart (-want +got):\n%s", diff)
	}

	// 必须输出且仅输出一条汇总 WARN 日志，列出全部非空残留组，不含空占位组，且不含任何敏感值
	logs := logBuf.String()
	warnLines := 0
	for line := range strings.SplitSeq(strings.TrimSpace(logs), "\n") {
		if strings.Contains(line, "level=WARN") {
			warnLines++
		}
	}
	if warnLines != 1 {
		t.Errorf("WARN log count = %d, want 1; full logs:\n%s", warnLines, logs)
	}
	for _, group := range []string{
		"dandanplay",
		"catalog_source",
		"sync",
		"sources.bilibili",
		"sources.bahamut",
		"sources.dandanplay",
	} {
		if !strings.Contains(logs, group) {
			t.Errorf("WARN log missing residual group %q:\n%s", group, logs)
		}
	}
	if strings.Contains(logs, "sources.animeko") {
		t.Errorf("WARN log should not include empty-placeholder group sources.animeko:\n%s", logs)
	}
	for _, secret := range []string{newToken, newSessdata, newAppSecret, newProxyPass} {
		if strings.Contains(logs, secret) {
			t.Errorf("WARN log leaked secret %q:\n%s", secret, logs)
		}
	}
	testenv.AssertInvariants(t, pool)
}

func TestBootstrapPerTableIndependenceAndChConvertFallback(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)

	// 先初始化自定义设置
	custom := settings.Defaults()
	custom.Sync.KeepRuns = 42
	custom.Sources.Animeko.RateLimit = 750 * time.Millisecond
	if _, err := settingssvc.Bootstrap(t.Context(), pool, &custom, testutil.Logger(t)); err != nil {
		t.Fatal(err)
	}

	// 模拟未来新增一张表或 ch_convert_settings 行缺失：仅删掉 source_animeko_settings 与 ch_convert_settings
	if _, err := pool.Exec(t.Context(), `DELETE FROM source_animeko_settings; DELETE FROM ch_convert_settings;`); err != nil {
		t.Fatal(err)
	}

	defaults := settings.Defaults()
	snap, err := settingssvc.Bootstrap(t.Context(), pool, &defaults, testutil.Logger(t))
	if err != nil {
		t.Fatalf("Bootstrap() error = %v", err)
	}

	// 已有表保持原值
	if snap.Sync.KeepRuns != 42 {
		t.Errorf("sync.keep_runs = %d, want 42 (unchanged)", snap.Sync.KeepRuns)
	}
	// 缺失表补写入默认值
	if snap.Sources.Animeko.RateLimit != defaults.Sources.Animeko.RateLimit {
		t.Errorf("animeko.rate_limit = %v, want default %v", snap.Sources.Animeko.RateLimit, defaults.Sources.Animeko.RateLimit)
	}
	if snap.ChConvert != chconvert.PolicyFollow {
		t.Errorf("ch_convert policy = %q, want %q", snap.ChConvert, chconvert.PolicyFollow)
	}
	testenv.AssertInvariants(t, pool)
}

func TestBootstrapConcurrentIdempotent(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)

	// 混合多个并发实例（一部分启用 Jellyfin、一部分不启用），验证咨询锁与 ON CONFLICT DO NOTHING 幂等无冲突
	const workers = 8
	ready := make(chan struct{})
	errs := make(chan error, workers)

	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			cfg := settings.Defaults()
			if idx%2 == 0 {
				cfg.CatalogSource = settings.CatalogSource{
					Kind: settings.KindJellyfin,
					Jellyfin: settings.Jellyfin{
						URL:           "http://jellyfin:8096",
						APIKey:        "secret",
						Libraries:     []string{"番剧"},
						ListTimeout:   2 * time.Minute,
						PosterTimeout: 30 * time.Second,
					},
				}
			}
			cfg.Sync.KeepRuns = int32(10 + idx)

			<-ready
			_, err := settingssvc.Bootstrap(context.Background(), pool, &cfg, testutil.Logger(t))
			errs <- err
		}(i)
	}
	close(ready)
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Errorf("concurrent Bootstrap() returned error: %v", err)
		}
	}

	// 验证最终数据库完整可读且严格满足目录源主子表 1:1 不变量
	defaults := settings.Defaults()
	if _, err := settingssvc.Bootstrap(t.Context(), pool, &defaults, testutil.Logger(t)); err != nil {
		t.Fatalf("Bootstrap() after concurrent bootstrap error = %v", err)
	}
	testenv.AssertInvariants(t, pool)
}

func TestSchemaConstraintsAndCascade(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)
	now := time.Now()

	// 1. 复合外键级联删除：删除 catalog_source_settings 行自动级联删除 catalog_source_jellyfin_settings
	if _, err := pool.Exec(t.Context(), `INSERT INTO catalog_source_settings (id, kind, updated_at) VALUES (1, 'jellyfin', $1)`, now); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO catalog_source_jellyfin_settings
			(catalog_source_id, kind, url, public_url, api_key, libraries, list_timeout_ms, poster_timeout_ms, updated_at)
		VALUES (1, 'jellyfin', 'http://jf:8096', '', 'key', ARRAY['番剧'], 60000, 30000, $1)`, now); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `DELETE FROM catalog_source_settings WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM catalog_source_jellyfin_settings`); n != 0 {
		t.Errorf("cascade delete left %d jellyfin rows, want 0", n)
	}

	// 2. 非法 CHECK 约束被数据库拦截
	for _, tc := range []struct {
		name string
		sql  string
	}{
		{"单行表 id != 1", `INSERT INTO sync_settings (id, interval_ms, keep_runs, updated_at) VALUES (2, 0, 20, now())`},
		{"bilibili NaN rps", `INSERT INTO source_bilibili_settings (id, requests_per_second, burst, fetch_concurrency, request_timeout_ms, updated_at) VALUES (1, 'NaN'::double precision, 1, 1, 1000, now())`},
		{"bahamut Infinity rps", `INSERT INTO source_bahamut_settings (id, requests_per_second, burst, request_timeout_ms, updated_at) VALUES (1, 'Infinity'::double precision, 1, 1000, now())`},
		{"catalog_source 非法 kind", `INSERT INTO catalog_source_settings (id, kind, updated_at) VALUES (1, 'plex', now())`},
		{"kind='' 时禁止插入 jellyfin 子表", `
			WITH m AS (INSERT INTO catalog_source_settings (id, kind, updated_at) VALUES (1, '', now()))
			INSERT INTO catalog_source_jellyfin_settings (catalog_source_id, kind, url, api_key, libraries, list_timeout_ms, poster_timeout_ms, updated_at)
			VALUES (1, 'jellyfin', 'http://jf:8096', 'key', ARRAY['番剧'], 1000, 1000, now())`},
		{"jellyfin 空 libraries", `
			WITH m AS (INSERT INTO catalog_source_settings (id, kind, updated_at) VALUES (1, 'jellyfin', now()) RETURNING id, kind)
			INSERT INTO catalog_source_jellyfin_settings (catalog_source_id, kind, url, api_key, libraries, list_timeout_ms, poster_timeout_ms, updated_at)
			SELECT id, kind, 'http://jf:8096', 'key', ARRAY[]::text[], 1000, 1000, now() FROM m`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx, err := pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(t.Context()) }()
			if _, err := tx.Exec(t.Context(), tc.sql); err == nil {
				t.Errorf("expected DB constraint error for %s, got nil", tc.name)
			}
		})
	}
}
