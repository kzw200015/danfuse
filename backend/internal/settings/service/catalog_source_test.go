package service_test

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kzw200015/gokit/testutil"

	"github.com/kzw200015/danfuse/backend/internal/locks"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/gokit/database"
	"github.com/kzw200015/gokit/database/dbtest"
	"github.com/kzw200015/gokit/httpx/apierr"

	"github.com/kzw200015/danfuse/backend/internal/catalog"
	"github.com/kzw200015/danfuse/backend/internal/settings"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestUpdateCatalogSource(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)
	svc := newBootstrappedSettings(t, pool)

	var changed atomic.Int32
	svc.Subscribe(settingssvc.GroupCatalogSource, func(settingssvc.Snapshot) { changed.Add(1) })

	// 1. 首次启用 Jellyfin：省略 apiKey 必须返回 400，且不触发变更回调
	err := svc.UpdateCatalogSource(t.Context(), settingssvc.UpdateCatalogSourceInput{
		Kind: settings.KindJellyfin,
		Jellyfin: &settingssvc.UpdateJellyfinInput{
			URL:           "http://jellyfin:8096/",
			Libraries:     []string{"番剧"},
			ListTimeout:   2 * time.Minute,
			PosterTimeout: 30 * time.Second,
		},
	})
	if appErr, ok := errors.AsType[*apierr.Error](err); !ok || appErr.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("first enable without apiKey err = %v, want 400 apierr", err)
	}
	if changed.Load() != 0 {
		t.Fatalf("failed update should not invoke callback, got %d", changed.Load())
	}

	// 2. 首次启用 Jellyfin：规范化地址末尾斜杠、媒体库去空白与去重
	apiKey1 := "  jf-secret-key-1  "
	if err := svc.UpdateCatalogSource(t.Context(), settingssvc.UpdateCatalogSourceInput{
		Kind: settings.KindJellyfin,
		Jellyfin: &settingssvc.UpdateJellyfinInput{
			URL:           " http://jellyfin:8096/// ",
			PublicURL:     " https://media.example.com/jf/ ",
			APIKey:        &apiKey1,
			Libraries:     []string{" 番剧 ", "", "电影", "番剧"},
			ListTimeout:   90 * time.Second,
			PosterTimeout: 15 * time.Second,
		},
	}); err != nil {
		t.Fatalf("enable jellyfin: %v", err)
	}
	if changed.Load() != 1 {
		t.Errorf("callback count = %d, want 1", changed.Load())
	}

	got := svc.Current().CatalogSource
	want := settings.CatalogSource{
		Kind: settings.KindJellyfin,
		Jellyfin: settings.Jellyfin{
			URL:           "http://jellyfin:8096",
			PublicURL:     "https://media.example.com/jf",
			APIKey:        "jf-secret-key-1",
			Libraries:     []string{"番剧", "电影"},
			ListTimeout:   90 * time.Second,
			PosterTimeout: 15 * time.Second,
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("CatalogSource mismatch (-want +got):\n%s", diff)
	}
	testenv.AssertInvariants(t, pool)

	// 3. 更新非凭据字段并省略 apiKey（nil）：保持数据库原值不变
	if err := svc.UpdateCatalogSource(t.Context(), settingssvc.UpdateCatalogSourceInput{
		Kind: settings.KindJellyfin,
		Jellyfin: &settingssvc.UpdateJellyfinInput{
			URL:           "http://jellyfin-new:8096",
			PublicURL:     "",
			APIKey:        nil,
			Libraries:     []string{"动画"},
			ListTimeout:   120 * time.Second,
			PosterTimeout: 20 * time.Second,
		},
	}); err != nil {
		t.Fatalf("update keeping apiKey: %v", err)
	}
	got = svc.Current().CatalogSource
	if got.Jellyfin.APIKey != "jf-secret-key-1" {
		t.Errorf("APIKey = %q, want kept %q", got.Jellyfin.APIKey, "jf-secret-key-1")
	}
	if got.Jellyfin.URL != "http://jellyfin-new:8096" || got.Jellyfin.PublicURL != "" {
		t.Errorf("URL/PublicURL = (%q, %q)", got.Jellyfin.URL, got.Jellyfin.PublicURL)
	}

	// 4. 启用状态传空串 apiKey：校验返回 400 且不破坏已有数据
	emptyKey := "   "
	err = svc.UpdateCatalogSource(t.Context(), settingssvc.UpdateCatalogSourceInput{
		Kind: settings.KindJellyfin,
		Jellyfin: &settingssvc.UpdateJellyfinInput{
			URL:           "http://jellyfin-new:8096",
			APIKey:        &emptyKey,
			Libraries:     []string{"动画"},
			ListTimeout:   120 * time.Second,
			PosterTimeout: 20 * time.Second,
		},
	})
	if appErr, ok := errors.AsType[*apierr.Error](err); !ok || appErr.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("empty apiKey err = %v, want 400 apierr", err)
	}

	// 5. 非空 apiKey 覆盖原值
	apiKey2 := "jf-secret-key-2"
	if err := svc.UpdateCatalogSource(t.Context(), settingssvc.UpdateCatalogSourceInput{
		Kind: settings.KindJellyfin,
		Jellyfin: &settingssvc.UpdateJellyfinInput{
			URL:           "http://jellyfin-new:8096",
			APIKey:        &apiKey2,
			Libraries:     []string{"动画"},
			ListTimeout:   60 * time.Second,
			PosterTimeout: 10 * time.Second,
		},
	}); err != nil {
		t.Fatalf("overwrite apiKey: %v", err)
	}
	got = svc.Current().CatalogSource
	if got.Jellyfin.APIKey != "jf-secret-key-2" {
		t.Errorf("APIKey = %q, want %q", got.Jellyfin.APIKey, "jf-secret-key-2")
	}

	// 6. 停用目录源：先删子表再设主表 kind = ''，之后重新启用若不传 apiKey 应报 400
	if err := svc.UpdateCatalogSource(t.Context(), settingssvc.UpdateCatalogSourceInput{Kind: ""}); err != nil {
		t.Fatalf("disable catalog source: %v", err)
	}
	got = svc.Current().CatalogSource
	if got.Kind != "" {
		t.Errorf("Kind after disable = %q, want empty", got.Kind)
	}
	if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM catalog_source_jellyfin_settings`); n != 0 {
		t.Errorf("jellyfin child rows after disable = %d, want 0", n)
	}
	testenv.AssertInvariants(t, pool)

	err = svc.UpdateCatalogSource(t.Context(), settingssvc.UpdateCatalogSourceInput{
		Kind: settings.KindJellyfin,
		Jellyfin: &settingssvc.UpdateJellyfinInput{
			URL:           "http://jellyfin:8096",
			APIKey:        nil,
			Libraries:     []string{"番剧"},
			ListTimeout:   60 * time.Second,
			PosterTimeout: 10 * time.Second,
		},
	})
	if appErr, ok := errors.AsType[*apierr.Error](err); !ok || appErr.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("re-enable without apiKey after disable err = %v, want 400 apierr", err)
	}
}

func TestUpdateCatalogSourceValidationErrors(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)
	svc := newBootstrappedSettings(t, pool)

	validKey := "valid-key"
	valid := func() settingssvc.UpdateJellyfinInput {
		return settingssvc.UpdateJellyfinInput{
			URL:           "http://jellyfin:8096",
			APIKey:        &validKey,
			Libraries:     []string{"番剧"},
			ListTimeout:   60 * time.Second,
			PosterTimeout: 15 * time.Second,
		}
	}

	cases := []struct {
		name  string
		input settingssvc.UpdateCatalogSourceInput
	}{
		{
			name:  "不支持的种类",
			input: settingssvc.UpdateCatalogSourceInput{Kind: "plex"},
		},
		{
			name:  "启用 Jellyfin 但缺少配置块",
			input: settingssvc.UpdateCatalogSourceInput{Kind: settings.KindJellyfin},
		},
		{
			name: "接口地址非法",
			input: func() settingssvc.UpdateCatalogSourceInput {
				jf := valid()
				jf.URL = "ftp://jellyfin:8096"
				return settingssvc.UpdateCatalogSourceInput{Kind: settings.KindJellyfin, Jellyfin: &jf}
			}(),
		},
		{
			name: "接口地址含查询串",
			input: func() settingssvc.UpdateCatalogSourceInput {
				jf := valid()
				jf.URL = "http://jellyfin:8096?a=1"
				return settingssvc.UpdateCatalogSourceInput{Kind: settings.KindJellyfin, Jellyfin: &jf}
			}(),
		},
		{
			name: "公网地址非法",
			input: func() settingssvc.UpdateCatalogSourceInput {
				jf := valid()
				jf.PublicURL = "not-a-url"
				return settingssvc.UpdateCatalogSourceInput{Kind: settings.KindJellyfin, Jellyfin: &jf}
			}(),
		},
		{
			name: "媒体库为空",
			input: func() settingssvc.UpdateCatalogSourceInput {
				jf := valid()
				jf.Libraries = []string{" ", ""}
				return settingssvc.UpdateCatalogSourceInput{Kind: settings.KindJellyfin, Jellyfin: &jf}
			}(),
		},
		{
			name: "列表超时非正",
			input: func() settingssvc.UpdateCatalogSourceInput {
				jf := valid()
				jf.ListTimeout = 0
				return settingssvc.UpdateCatalogSourceInput{Kind: settings.KindJellyfin, Jellyfin: &jf}
			}(),
		},
		{
			name: "海报超时不足 1ms",
			input: func() settingssvc.UpdateCatalogSourceInput {
				jf := valid()
				jf.PosterTimeout = 500 * time.Microsecond
				return settingssvc.UpdateCatalogSourceInput{Kind: settings.KindJellyfin, Jellyfin: &jf}
			}(),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := svc.UpdateCatalogSource(t.Context(), tc.input)
			appErr, ok := errors.AsType[*apierr.Error](err)
			if !ok || appErr.HTTPStatus != http.StatusBadRequest {
				t.Errorf("err = %v, want 400 apierr", err)
			}
		})
	}
}

// TestUpdateCatalogSourceConcurrentToggle 验证跨实例并发启用与停用经 LockCatalogSource 咨询锁串行化，
// 同实例经 updateMu 串行化，不发生死锁或外键冲突，且结束时严格满足主子表 1:1 不变量。
func TestUpdateCatalogSourceConcurrentToggle(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)
	svc1 := newBootstrappedSettings(t, pool)
	svc2 := settingssvc.NewService(pool, nil, svc1.Current(), nil, testutil.Logger(t))

	key := "concurrent-key"
	enableInput := settingssvc.UpdateCatalogSourceInput{
		Kind: settings.KindJellyfin,
		Jellyfin: &settingssvc.UpdateJellyfinInput{
			URL:           "http://jellyfin:8096",
			APIKey:        &key,
			Libraries:     []string{"番剧"},
			ListTimeout:   60 * time.Second,
			PosterTimeout: 15 * time.Second,
		},
	}
	disableInput := settingssvc.UpdateCatalogSourceInput{Kind: ""}

	// 1. 先持 LockCatalogSource 排他锁让两个实例的启用和停用同时在数据库锁上排队，释放后两者均成功且满足不变量
	tx := dbtest.BeginTx(t, pool)
	if err := database.AdvisoryLock(t.Context(), tx, database.LockExclusive, database.NewLockKey(locks.LockCatalogSource)); err != nil {
		t.Fatalf("acquire LockCatalogSource: %v", err)
	}
	errCh := make(chan error, 2)
	go func() { errCh <- svc1.UpdateCatalogSource(t.Context(), enableInput) }()
	go func() { errCh <- svc2.UpdateCatalogSource(t.Context(), disableInput) }()
	dbtest.WaitLockWaiters(t, pool, 2)
	_ = tx.Rollback(context.Background())

	for range 2 {
		if err := <-errCh; err != nil {
			t.Fatalf("queued concurrent toggle failed: %v", err)
		}
	}
	testenv.AssertInvariants(t, pool)

	// 2. 多轮同实例 + 跨实例并发交错启停压力测试
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := range 16 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			target := svc1
			if i%4 >= 2 {
				target = svc2
			}
			if i%2 == 0 {
				errs <- target.UpdateCatalogSource(t.Context(), enableInput)
			} else {
				errs <- target.UpdateCatalogSource(t.Context(), disableInput)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent toggle error: %v", err)
		}
	}
	testenv.AssertInvariants(t, pool)
}

func TestTestCatalogSource(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)

	var lastCfg settings.Jellyfin
	var testerErr error
	var testerLibs []catalog.Library
	defaults := settings.Defaults()
	snap, err := settingssvc.Bootstrap(t.Context(), pool, &defaults, testutil.Logger(t))
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	svc := settingssvc.NewService(pool, nil, snap,
		func(_ context.Context, cfg settings.Jellyfin) ([]catalog.Library, error) {
			lastCfg = cfg
			if testerErr != nil {
				return nil, testerErr
			}
			return testerLibs, nil
		},
		testutil.Logger(t),
	)

	// 1. 库里未配置且未传 apiKey：400
	_, err = svc.TestCatalogSource(t.Context(), settingssvc.TestCatalogSourceInput{
		URL: "http://jellyfin:8096",
	})
	if appErr, ok := errors.AsType[*apierr.Error](err); !ok || appErr.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("missing both apiKey err = %v, want 400 apierr", err)
	}

	// 2. 使用未保存表单里的凭据和地址，未传 listTimeout 时使用默认值
	unsavedKey := "  unsaved-key  "
	testerLibs = []catalog.Library{
		{Name: "番剧", CollectionType: "tvshows", Supported: true},
		{Name: "音乐", CollectionType: "music", Supported: false},
	}
	libs, err := svc.TestCatalogSource(t.Context(), settingssvc.TestCatalogSourceInput{
		URL:    " http://jellyfin-unsaved:8096/ ",
		APIKey: &unsavedKey,
	})
	if err != nil {
		t.Fatalf("TestCatalogSource with unsaved key: %v", err)
	}
	if lastCfg.URL != "http://jellyfin-unsaved:8096" || lastCfg.APIKey != "unsaved-key" ||
		lastCfg.ListTimeout != settings.Defaults().CatalogSource.Jellyfin.ListTimeout {
		t.Errorf("tester received cfg = %+v", lastCfg)
	}
	if diff := cmp.Diff(testerLibs, libs); diff != "" {
		t.Errorf("libraries mismatch (-want +got):\n%s", diff)
	}

	// 3. 保存目录源后，省略 apiKey 复用库内密钥，且支持自定义 listTimeout
	savedKey := "saved-db-key"
	if err := svc.UpdateCatalogSource(t.Context(), settingssvc.UpdateCatalogSourceInput{
		Kind: settings.KindJellyfin,
		Jellyfin: &settingssvc.UpdateJellyfinInput{
			URL:           "http://jellyfin:8096",
			APIKey:        &savedKey,
			Libraries:     []string{"番剧"},
			ListTimeout:   90 * time.Second,
			PosterTimeout: 15 * time.Second,
		},
	}); err != nil {
		t.Fatalf("save catalog source: %v", err)
	}
	customTimeout := 12 * time.Second
	testerLibs = nil
	libs, err = svc.TestCatalogSource(t.Context(), settingssvc.TestCatalogSourceInput{
		URL:         "http://jellyfin-preview:8096",
		APIKey:      nil,
		ListTimeout: &customTimeout,
	})
	if err != nil {
		t.Fatalf("TestCatalogSource reusing saved key: %v", err)
	}
	if lastCfg.APIKey != savedKey || lastCfg.ListTimeout != customTimeout {
		t.Errorf("tester cfg = %+v, want apiKey=%q listTimeout=%v", lastCfg, savedKey, customTimeout)
	}
	if libs == nil || len(libs) != 0 {
		t.Errorf("empty libraries should be non-nil slice, got %#v", libs)
	}

	// 4. 鉴权失败（401/403）映射 400，连接/上游失败映射 502
	testerErr = &catalog.Error{
		Message: "连接 Jellyfin 失败：Jellyfin 拒绝了请求，请检查 API Key（HTTP 401）",
		Err:     catalog.ErrUnauthorized,
	}
	_, err = svc.TestCatalogSource(t.Context(), settingssvc.TestCatalogSourceInput{URL: "http://jellyfin:8096"})
	if appErr, ok := errors.AsType[*apierr.Error](err); !ok || appErr.HTTPStatus != http.StatusBadRequest {
		t.Errorf("unauthorized err = %v, want 400 apierr", err)
	}

	testerErr = &catalog.Error{
		Message: "连接 Jellyfin 失败：无法连接 Jellyfin",
		Err:     errors.New("dial tcp refused"),
	}
	_, err = svc.TestCatalogSource(t.Context(), settingssvc.TestCatalogSourceInput{URL: "http://jellyfin:8096"})
	if appErr, ok := errors.AsType[*apierr.Error](err); !ok || appErr.HTTPStatus != http.StatusBadGateway {
		t.Errorf("unreachable err = %v, want 502 apierr", err)
	}
}
