package service_test

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kzw200015/gokit/testutil"

	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/gokit/background"
	"github.com/kzw200015/gokit/database/dbtest"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/settings"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// TestCacheCurrentImmutability 验证 Current() 返回切片副本，外部修改不污染内存快照。
func TestCacheCurrentImmutability(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)
	svc := newBootstrappedSettings(t, pool)

	key := "k1"
	if err := svc.UpdateCatalogSource(t.Context(), settingssvc.UpdateCatalogSourceInput{
		Kind: settings.KindJellyfin,
		Jellyfin: &settingssvc.UpdateJellyfinInput{
			URL:           "http://jf:8096",
			APIKey:        &key,
			Libraries:     []string{"番剧", "电影"},
			ListTimeout:   time.Minute,
			PosterTimeout: 30 * time.Second,
		},
	}); err != nil {
		t.Fatalf("UpdateCatalogSource: %v", err)
	}

	snap := svc.Current()
	snap.CatalogSource.Jellyfin.Libraries[0] = "MUTATED"
	snap2 := svc.Current()
	snap2.CatalogSource.Jellyfin.Libraries[1] = "MUTATED2"

	again := svc.Current()
	want := []string{"番剧", "电影"}
	if diff := cmp.Diff(want, again.CatalogSource.Jellyfin.Libraries); diff != "" {
		t.Errorf("cached Libraries mutated (-want +got):\n%s", diff)
	}
}

// TestSubscribeDiffsPerGroupAndLibrariesSlice 验证按组精准 diff 通知：
//   - 仅发生变化的组收到同步通知，未变组不触发；
//   - 保存与当前值完全一致的配置时不重复触发；
//   - CatalogSource.Jellyfin.Libraries 切片内容或顺序变化能准确触发通知。
func TestSubscribeDiffsPerGroupAndLibrariesSlice(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)
	svc := newBootstrappedSettings(t, pool)

	var (
		syncCalls   int
		catCalls    int
		biliCalls   int
		lastCatLibs []string
	)
	svc.Subscribe(settingssvc.GroupSync, func(settingssvc.Snapshot) { syncCalls++ })
	svc.Subscribe(settingssvc.GroupCatalogSource, func(snap settingssvc.Snapshot) {
		catCalls++
		lastCatLibs = snap.CatalogSource.Jellyfin.Libraries
	})
	svc.Subscribe(settingssvc.GroupSourceBilibili, func(settingssvc.Snapshot) { biliCalls++ })

	// 1. 修改 Sync：只通知 GroupSync
	if err := svc.UpdateSync(t.Context(), settings.Sync{Interval: time.Hour, KeepRuns: 20}); err != nil {
		t.Fatal(err)
	}
	if syncCalls != 1 || catCalls != 0 || biliCalls != 0 {
		t.Fatalf("after UpdateSync: calls=(%d,%d,%d), want (1,0,0)", syncCalls, catCalls, biliCalls)
	}

	// 2. 再次保存完全相同的 Sync：不重复通知
	if err := svc.UpdateSync(t.Context(), settings.Sync{Interval: time.Hour, KeepRuns: 20}); err != nil {
		t.Fatal(err)
	}
	if syncCalls != 1 {
		t.Fatalf("unchanged UpdateSync triggered notification: syncCalls=%d, want 1", syncCalls)
	}

	// 3. 启用 Jellyfin 并仅改 Libraries 切片内容：每次变化均准确触发 GroupCatalogSource
	key := "secret"
	saveLibs := func(libs []string) {
		t.Helper()
		if err := svc.UpdateCatalogSource(t.Context(), settingssvc.UpdateCatalogSourceInput{
			Kind: settings.KindJellyfin,
			Jellyfin: &settingssvc.UpdateJellyfinInput{
				URL:           "http://jf:8096",
				APIKey:        &key,
				Libraries:     libs,
				ListTimeout:   time.Minute,
				PosterTimeout: 30 * time.Second,
			},
		}); err != nil {
			t.Fatalf("UpdateCatalogSource(%v): %v", libs, err)
		}
	}
	saveLibs([]string{"番剧", "电影"})
	if catCalls != 1 || !cmp.Equal(lastCatLibs, []string{"番剧", "电影"}) {
		t.Fatalf("after first save: catCalls=%d libs=%v", catCalls, lastCatLibs)
	}
	// 相同配置与媒体库不重复通知
	saveLibs([]string{"番剧", "电影"})
	if catCalls != 1 {
		t.Fatalf("unchanged Libraries triggered notification: catCalls=%d, want 1", catCalls)
	}
	// 仅改变媒体库顺序/内容必须触发通知
	saveLibs([]string{"电影", "番剧"})
	if catCalls != 2 || !cmp.Equal(lastCatLibs, []string{"电影", "番剧"}) {
		t.Fatalf("reordered Libraries should notify: catCalls=%d libs=%v", catCalls, lastCatLibs)
	}
	if syncCalls != 1 || biliCalls != 0 {
		t.Fatalf("unrelated groups notified: sync=%d bili=%d", syncCalls, biliCalls)
	}
}

// TestPeriodicRefreshConvergesAndPreservesCacheOnError 验证进程内唯一 settings:refresh 定时任务：
//   - 其他实例直接修改数据库后，1 分钟自动刷新同步内存快照并仅通知变化组；
//   - GET 路径 Snapshot() 同样顺手同步内存缓存并触发通知；
//   - 查库失败时记 ERROR 日志并保留上次成功快照继续服务。
func TestPeriodicRefreshConvergesAndPreservesCacheOnError(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		var logs testutil.LockedBuffer
		logger := testutil.SlogTo(&logs)
		defaults := settings.Defaults()
		initial, err := settingssvc.Bootstrap(t.Context(), pool, &defaults, logger)
		if err != nil {
			t.Fatalf("Bootstrap: %v", err)
		}
		bg := background.NewManager()
		svc := settingssvc.NewService(pool, bg, initial, nil, logger)

		var tokenNotifies, chNotifies, syncNotifies atomic.Int32
		svc.Subscribe(settingssvc.GroupDandanplay, func(settingssvc.Snapshot) { tokenNotifies.Add(1) })
		svc.Subscribe(settingssvc.GroupChConvert, func(settingssvc.Snapshot) { chNotifies.Add(1) })
		svc.Subscribe(settingssvc.GroupSync, func(settingssvc.Snapshot) { syncNotifies.Add(1) })

		testutil.StartBackground(t, bg, svc)

		// 1. 模拟另一实例直接 SQL 修改 token 与 ch_convert
		if _, err := pool.Exec(t.Context(), `
			UPDATE dandanplay_settings SET token = 'peer-tok', updated_at = now() WHERE id = 1;
			UPDATE ch_convert_settings SET mode = 'simplified', updated_at = now() WHERE id = 1;
		`); err != nil {
			t.Fatal(err)
		}
		// 尚未到 1 分钟刷新点：本机缓存仍是旧值
		if got := svc.DandanplayToken(); got != "" {
			t.Fatalf("before refresh: token = %q, want empty", got)
		}

		// 推进 1 分钟触发 settings:refresh：仅变化的两组收到通知，Sync 未变不触发
		time.Sleep(settingssvc.RefreshInterval)
		synctest.Wait()
		if got := svc.DandanplayToken(); got != "peer-tok" {
			t.Errorf("after 1m refresh: token = %q, want peer-tok", got)
		}
		if got := svc.Current().ChConvert; got != chconvert.PolicySimplified {
			t.Errorf("after 1m refresh: chConvert = %q, want simplified", got)
		}
		if tokenNotifies.Load() != 1 || chNotifies.Load() != 1 || syncNotifies.Load() != 0 {
			t.Errorf("notifies = (token=%d, ch=%d, sync=%d), want (1, 1, 0)",
				tokenNotifies.Load(), chNotifies.Load(), syncNotifies.Load())
		}

		// 2. 再过 1 分钟无新变化：不再重复通知
		time.Sleep(settingssvc.RefreshInterval)
		synctest.Wait()
		if tokenNotifies.Load() != 1 || chNotifies.Load() != 1 {
			t.Errorf("second refresh without change re-notified: (%d, %d)", tokenNotifies.Load(), chNotifies.Load())
		}

		// 3. 另一实例修改 sync_settings，经 Snapshot()（对应 GET /api/settings）顺手同步缓存并通知
		if _, err := pool.Exec(t.Context(), `UPDATE sync_settings SET keep_runs = 42, updated_at = now() WHERE id = 1`); err != nil {
			t.Fatal(err)
		}
		snap, err := svc.Snapshot(t.Context())
		if err != nil {
			t.Fatalf("Snapshot: %v", err)
		}
		if snap.Sync.KeepRuns != 42 || svc.Sync().KeepRuns != 42 || syncNotifies.Load() != 1 {
			t.Errorf("Snapshot sync failed: snap=%d cached=%d notifies=%d",
				snap.Sync.KeepRuns, svc.Sync().KeepRuns, syncNotifies.Load())
		}

		// 4. 模拟查库失败（传入已取消/损坏场景：用另一指向已关闭连接池的 Service 测试 Refresh 容错）
		closedPool := dbtest.Open(t, pool.Config())
		errSvc := settingssvc.NewService(closedPool, nil, svc.Current(), nil, logger)
		closedPool.Close()

		bg2 := background.NewManager()
		errSvc2 := settingssvc.NewService(closedPool, bg2, svc.Current(), nil, logger)
		testutil.StartBackground(t, bg2, errSvc2)

		time.Sleep(settingssvc.RefreshInterval)
		synctest.Wait()
		if got := errSvc2.DandanplayToken(); got != "peer-tok" {
			t.Errorf("failed refresh corrupted cached token = %q, want peer-tok", got)
		}
		if got := errSvc2.Sync().KeepRuns; got != 42 {
			t.Errorf("failed refresh corrupted cached keepRuns = %d, want 42", got)
		}
		if !strings.Contains(logs.String(), "refresh settings failed") {
			t.Errorf("expected ERROR log on failed refresh, got:\n%s", logs.String())
		}
		if err := errSvc.Refresh(t.Context()); err == nil {
			t.Error("Refresh on closed pool = nil, want error")
		}
	})
}

// TestConcurrentUpdateAndRefreshLinearizable 验证并发 Update* 与 Refresh 在 -race 下严格串行更新快照，
// 最终内存快照与数据库真值完全一致。
func TestConcurrentUpdateAndRefreshLinearizable(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)
	svc := newBootstrappedSettings(t, pool)

	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for j := range 5 {
				_ = svc.UpdateSync(context.Background(), settings.Sync{
					Interval: time.Duration(i*10+j+1) * time.Second,
					KeepRuns: int32(10 + i + j),
				})
				_ = svc.Current()
			}
		})
	}
	for range 4 {
		wg.Go(func() {
			for range 10 {
				_ = svc.Refresh(context.Background())
				_ = svc.Sync()
			}
		})
	}
	wg.Wait()

	// 最终缓存快照必须与数据库严格一致
	cached := svc.Current()
	fromDB, err := svc.Snapshot(t.Context())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if diff := cmp.Diff(fromDB, cached); diff != "" {
		t.Errorf("final cached snapshot differs from DB (-db +cached):\n%s", diff)
	}
}

// TestSubscribeCallbackReentryDoesNotDeadlock 验证订阅通知在锁外派发：
// 回调内调用 Current() / Snapshot() 不会与写锁或缓存锁发生死锁。
func TestSubscribeCallbackReentryDoesNotDeadlock(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)
	svc := newBootstrappedSettings(t, pool)

	var seenToken string
	var snapshotErr error
	svc.Subscribe(settingssvc.GroupDandanplay, func(snap settingssvc.Snapshot) {
		seenToken = svc.Current().Dandanplay.Token
		var fresh settingssvc.Snapshot
		fresh, snapshotErr = svc.Snapshot(t.Context())
		if fresh.Dandanplay.Token != snap.Dandanplay.Token {
			t.Errorf("reentrant Snapshot token = %q, want %q", fresh.Dandanplay.Token, snap.Dandanplay.Token)
		}
	})

	if err := svc.UpdateDandanplay(t.Context(), "reentry-ok"); err != nil {
		t.Fatalf("UpdateDandanplay: %v", err)
	}
	if snapshotErr != nil {
		t.Fatalf("reentrant Snapshot error: %v", snapshotErr)
	}
	if seenToken != "reentry-ok" {
		t.Errorf("seenToken = %q, want reentry-ok", seenToken)
	}
}
