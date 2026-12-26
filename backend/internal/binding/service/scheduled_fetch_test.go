package service_test

import (
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kzw200015/gokit/testutil"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/gokit/background"

	"github.com/kzw200015/danfuse/backend/internal/binding/service"
	"github.com/kzw200015/danfuse/backend/internal/settings"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func assertFetched(t *testing.T, what string, src *testenv.FakeCollector, want ...string) {
	t.Helper()
	if diff := cmp.Diff(want, src.FetchedNames(), cmpopts.EquateEmpty()); diff != "" {
		t.Errorf("%s (-want +got):\n%s", what, diff)
	}
}

// testScheduledFetch 定时拉取的时间规则，取配置项的默认值。
var testScheduledFetch = settings.Defaults().ScheduledFetch

// fetchEnv 定时拉取测试的环境：两集（testenv.SeedEpisodes），源适配器只注册了 src，binding.ScheduledFetchService 在后台运行。
type fetchEnv struct {
	t              *testing.T
	pool           *pgxpool.Pool
	settings       *settingssvc.Service
	bindings       *service.Service
	scheduledFetch *service.ScheduledFetchService
	logs           testutil.LockedBuffer // 服务的日志，同时写进测试输出
}

// newFetchEnv 在 synctest 气泡里调用，pool 是气泡里新建的连接池。
func newFetchEnv(t *testing.T, pool *pgxpool.Pool, adapters ...source.Adapter) *fetchEnv {
	t.Helper()
	return newFetchEnvWithRule(t, pool, testScheduledFetch, adapters...)
}

func newFetchEnvWithRule(t *testing.T, pool *pgxpool.Pool, initial settings.ScheduledFetch, adapters ...source.Adapter) *fetchEnv {
	t.Helper()
	testenv.SeedEpisodes(t, pool)
	e := &fetchEnv{t: t, pool: pool}
	logger := testutil.SlogTo(io.MultiWriter(t.Output(), &e.logs))
	cfg := settings.Defaults()
	cfg.ScheduledFetch = initial
	initialSnap, err := settingssvc.Bootstrap(t.Context(), pool, &cfg, logger)
	if err != nil {
		t.Fatalf("Bootstrap settings: %v", err)
	}
	bg := background.NewManager()
	e.settings = settingssvc.NewService(pool, bg, initialSnap, nil, logger)
	e.bindings = service.NewService(pool, source.NewRegistry(adapters...), bg, logger)
	e.scheduledFetch = service.NewScheduledFetchService(pool, e.bindings, bg, e.settings.ScheduledFetch, logger)
	e.settings.Subscribe(settingssvc.GroupScheduledFetch, func(settingssvc.Snapshot) { e.scheduledFetch.Wake() })
	testutil.StartBackground(t, bg, e.settings, e.scheduledFetch)
	return e
}

// bind 在第 1 集上建出弹幕源 name 的远端绑定（还没有弹幕），建出时间为 createdAt，上次拉取与尝试拉取的时间为 attemptedAt，返回绑定 ID。
func (e *fetchEnv) bind(name string, createdAt, attemptedAt time.Time) int64 {
	return e.bindAdapter("fake", name, createdAt, attemptedAt)
}

func (e *fetchEnv) bindAdapter(adapter, name string, createdAt, attemptedAt time.Time) int64 {
	e.t.Helper()
	var id int64
	err := e.pool.QueryRow(e.t.Context(), `
		INSERT INTO bindings (episode_id, kind, title, created_at)
		VALUES (1, 'remote', '弹幕源 ' || $1, $2)
		RETURNING id`, name, createdAt).Scan(&id)
	if err != nil {
		e.t.Fatal(err)
	}
	_, err = e.pool.Exec(e.t.Context(), `
		INSERT INTO binding_remotes (binding_id, episode_id, kind, adapter, ref, duration, last_fetched_at, fetch_attempted_at)
		VALUES ($1, 1, 'remote', $2, jsonb_build_object('name', $3::text), 1420, $4, $4)`,
		id, adapter, name, attemptedAt)
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

// TestScheduledFetch 绑定距上次尝试拉取满 12 小时就定时拉取一次，不论它是怎么建出的；手动重新拉取也把下一次推后。
func TestScheduledFetch(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{Videos: testenv.FakeVideos("a", "b")}
		env := newFetchEnv(t, pool, src)
		start := time.Now()
		a := env.bind("a", start, start)
		b := env.bind("b", start, start)

		time.Sleep(testScheduledFetch.Interval / 2)
		synctest.Wait()
		if _, _, err := env.bindings.Refetch(t.Context(), b, false); err != nil {
			t.Fatalf("Refetch: %v", err)
		}
		assertFetched(t, "6 小时后的拉取", src, "b")

		time.Sleep(testScheduledFetch.Interval / 2)
		synctest.Wait()
		assertFetched(t, "12 小时后的拉取", src, "b", "a")
		got := getBinding(t, pool, a)
		if want := start.Add(testScheduledFetch.Interval); !got.LastFetchedAt.Equal(want) || !got.FetchAttemptedAt.Equal(want) {
			t.Errorf("上次拉取 %v、尝试拉取 %v，want 都是 %v", got.LastFetchedAt, got.FetchAttemptedAt, want)
		}
		if got.Binding.DanmakuCount != 2 {
			t.Errorf("弹幕 %d 条，want 2", got.Binding.DanmakuCount)
		}

		time.Sleep(testScheduledFetch.Interval / 2)
		synctest.Wait()
		assertFetched(t, "18 小时后的拉取", src, "b", "a", "b")

		time.Sleep(testScheduledFetch.Interval / 2)
		synctest.Wait()
		assertFetched(t, "24 小时后的拉取", src, "b", "a", "b", "a")
	})
}

// TestScheduledFetchWindow 只拉取窗口内到期且能重新拉取的绑定；弹幕源不存在时标为失效。
func TestScheduledFetchWindow(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{Videos: testenv.FakeVideos("a", "b", "c")}
		env := newFetchEnv(t, pool, src)
		now := time.Now()
		// 建出 2 天内属于第一阶梯（1x = 12h）；建出满窗口（60 天）的不再拉取
		days2, overdue := now.Add(-2*24*time.Hour), now.Add(-testScheduledFetch.Interval-time.Hour)
		env.bind("a", now.Add(-testScheduledFetch.Window), overdue)           // 建出满窗口
		env.bind("b", days2, overdue)                                         // 到期
		env.bind("c", days2, now.Add(-testScheduledFetch.Interval+time.Hour)) // 还差一小时满 12 小时
		d := env.bind("d", days2, overdue)                                    // 到期，但弹幕源已不存在
		// 用弹幕文件建的绑定不能重新拉取，没有 binding_remotes 行
		if _, err := pool.Exec(t.Context(), `
			WITH fs AS (INSERT INTO file_sets DEFAULT VALUES RETURNING id),
			     fsf AS (INSERT INTO file_set_files (file_set_id, name, sha256, size, content, uploaded_at)
			             SELECT id, 'f.xml', sha256('x'::bytea), 1, 'x'::bytea, $1 FROM fs),
			     b AS (INSERT INTO bindings (episode_id, kind, title, created_at) VALUES (1, 'file', '弹幕文件', $1) RETURNING id)
			INSERT INTO binding_file_sources (binding_id, kind, file_set_id)
			SELECT b.id, 'file', fs.id FROM b, fs`, days2); err != nil {
			t.Fatal(err)
		}

		time.Sleep(service.ScheduledFetchScanInterval)
		synctest.Wait()
		assertFetched(t, "拉取", src, "b", "d")
		if b := getBinding(t, pool, d); b.Status == nil || *b.Status != "dead" {
			t.Errorf("d 的状态 = %v, want dead", b.Status)
		}
	})
}

// TestScheduledFetchFailed 上游错误的绑定按当前阶梯间隔再试，不每次扫描都重试；限流时跳过同适配器剩余绑定并对限流项走短退避。
func TestScheduledFetchFailed(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Videos: testenv.FakeVideos("a", "b", "c"),
			FetchErrs: map[string]error{
				"a": &source.Error{Kind: source.Upstream, Message: "B 站接口异常"},
				"b": &source.Error{Kind: source.RateLimited, Message: "B 站限流，请稍后再试"},
			},
		}
		env := newFetchEnv(t, pool, src)
		now := time.Now()
		// 建出 1 天内属于第一阶梯（1x = 12h）
		created := now.Add(-24 * time.Hour)
		env.bind("a", created, now.Add(-20*time.Hour))
		env.bind("b", created, now.Add(-18*time.Hour))
		env.bind("c", created, now.Add(-15*time.Hour))

		time.Sleep(service.ScheduledFetchScanInterval)
		synctest.Wait()
		assertFetched(t, "第一轮", src, "a", "b")
		if want := `level=WARN msg="scheduled fetch finished"`; !strings.Contains(env.logs.String(), want) {
			t.Errorf("日志 = %s\nwant 含 %s", env.logs.String(), want)
		}

		time.Sleep(service.ScheduledFetchScanInterval)
		synctest.Wait()
		assertFetched(t, "第二轮", src, "a", "b", "c")

		// 解除错误：限流的 b 在短退避（20 分钟）后尽快重试，上游错误的 a 与成功的 c 等满 12 小时再拉
		src.SetFetchErrs(nil)
		time.Sleep(25 * time.Minute)
		synctest.Wait()
		assertFetched(t, "短退避后 b 重试", src, "a", "b", "c", "b")

		time.Sleep(testScheduledFetch.Interval)
		synctest.Wait()
		assertFetched(t, "12 小时后全部再次拉取", src, "a", "b", "c", "b", "a", "c", "b")
	})
}

// TestScheduledFetchRateLimitIsolatedByAdapter 单个平台触发限流时，只跳过该平台本轮剩余绑定，另一平台的到期绑定照常拉完。
func TestScheduledFetchRateLimitIsolatedByAdapter(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		bili := &testenv.FakeCollector{
			AdapterID: "bilibili",
			Videos:    testenv.FakeVideos("b1", "b2"),
			FetchErrs: map[string]error{
				"b1": &source.Error{Kind: source.RateLimited, Message: "B 站限流，请稍后再试"},
			},
		}
		baha := &testenv.FakeCollector{
			AdapterID: "bahamut",
			Videos:    testenv.FakeVideos("g1", "g2"),
		}
		e := newFetchEnv(t, pool, bili, baha)

		now := time.Now()
		created := now.Add(-5 * 24 * time.Hour)
		e.bindAdapter("bilibili", "b1", created, now.Add(-4*24*time.Hour))
		e.bindAdapter("bilibili", "b2", created, now.Add(-3*24*time.Hour))
		e.bindAdapter("bahamut", "g1", created, now.Add(-2*24*time.Hour))
		e.bindAdapter("bahamut", "g2", created, now.Add(-24*time.Hour))

		time.Sleep(service.ScheduledFetchScanInterval)
		synctest.Wait()
		// bilibili 在 b1 限流后跳过 b2，但 bahamut 的 g1、g2 都在同一轮完成拉取
		assertFetched(t, "第一轮 bilibili", bili, "b1")
		assertFetched(t, "第一轮 bahamut", baha, "g1", "g2")

		// 下一轮继续拉 bilibili 剩下的 b2
		time.Sleep(service.ScheduledFetchScanInterval)
		synctest.Wait()
		assertFetched(t, "第二轮 bilibili", bili, "b1", "b2")
		assertFetched(t, "第二轮 bahamut 不重复拉取", baha, "g1", "g2")
	})
}

// TestScheduledFetchHotReloadWindowAndInterval 验证：
//  1. window=0 启动时安全休眠不拉取；经本机 wake 热开启后无需等待 1 分钟立即拉取；再热关闭后停止拉取；
//  2. 多实例路径（不触发本机 wake，由另一实例直接改库）最迟 1 分钟兜底感知新窗口与新间隔并拉取。
func TestScheduledFetchHotReloadWindowAndInterval(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{Videos: testenv.FakeVideos("a")}
		env := newFetchEnvWithRule(t, pool, settings.ScheduledFetch{
			Interval: 12 * time.Hour,
			Window:   0,
		}, src)

		now := time.Now()
		// 已过 13 小时，若定时拉取开启则已到期
		env.bind("a", now.Add(-24*time.Hour), now.Add(-13*time.Hour))

		// window=0 时安全休眠，推进多轮扫描也不拉取
		time.Sleep(3 * service.ScheduledFetchScanInterval)
		synctest.Wait()
		assertFetched(t, "window=0 时不拉取", src)

		// 本机热开启（触发 wake）：不推进时间即刻拉取
		if err := env.settings.UpdateScheduledFetch(t.Context(), settings.ScheduledFetch{
			Interval: 12 * time.Hour,
			Window:   60 * 24 * time.Hour,
		}); err != nil {
			t.Fatalf("enable scheduled fetch: %v", err)
		}
		synctest.Wait()
		assertFetched(t, "本机 wake 热开启后立即拉取", src, "a")

		// 本机热关闭后，即使超过 12 小时也不再拉取
		if err := env.settings.UpdateScheduledFetch(t.Context(), settings.ScheduledFetch{
			Interval: 12 * time.Hour,
			Window:   0,
		}); err != nil {
			t.Fatalf("disable scheduled fetch: %v", err)
		}
		synctest.Wait()
		time.Sleep(13 * time.Hour)
		synctest.Wait()
		assertFetched(t, "热关闭后超过原间隔也不拉取", src, "a")

		// 多实例场景：另一实例直接 SQL 改库（无本机 PUT），缩短 interval 为 2h 并重新开启 window，经 settings:refresh 最迟 1 分钟自动收敛
		if _, err := pool.Exec(t.Context(), `
			UPDATE scheduled_fetch_settings
			SET interval_ms = $1, window_ms = $2, updated_at = now()
			WHERE id = 1`,
			(2 * time.Hour).Milliseconds(), (60 * 24 * time.Hour).Milliseconds(),
		); err != nil {
			t.Fatalf("peer sql update scheduled fetch: %v", err)
		}
		time.Sleep(settingssvc.RefreshInterval)
		synctest.Wait()
		assertFetched(t, "多实例改库后 1 分钟收敛拉取", src, "a", "a")

		// 按新间隔 2 小时（此时绑定建出不到 3 天，属 1x 阶梯）再次拉取
		time.Sleep(2 * time.Hour)
		synctest.Wait()
		assertFetched(t, "按缩短后的 2 小时新间隔再次拉取", src, "a", "a", "a")
	})
}

// TestScheduledFetchNonOverlappingAndHotReloadSafe 验证：
//  1. 上一轮拉取仍在途时，无论本机 wake 还是跨过 1 分钟定时扫描均跳过，同实例绝不重叠并发拉取；
//  2. 在途期间热关闭（window=0）触发调度重读，不打断正在进行的单轮拉取，且本轮结束后后续不再触发新拉取。
func TestScheduledFetchNonOverlappingAndHotReloadSafe(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{Videos: testenv.FakeVideos("a", "b", "c", "d")}
		src.Gate()
		env := newFetchEnv(t, pool, src)

		now := time.Now()
		a := env.bind("a", now.Add(-24*time.Hour), now.Add(-16*time.Hour))
		b := env.bind("b", now.Add(-24*time.Hour), now.Add(-15*time.Hour))
		c := env.bind("c", now.Add(-24*time.Hour), now.Add(-14*time.Hour))
		d := env.bind("d", now.Add(-24*time.Hour), now.Add(-13*time.Hour))

		assertNoExtraFetch := func(phase string) {
			t.Helper()
			select {
			case extra := <-src.Started:
				t.Fatalf("%s：上一轮未结束却并发启动了新拉取：%q", phase, extra)
			default:
			}
		}

		// t=1m：触发第一轮，停在拉取 a 上
		time.Sleep(service.ScheduledFetchScanInterval)
		if name := <-src.Started; name != "a" {
			t.Fatalf("first fetch = %q, want a", name)
		}

		// 在途期间触发本机 wake（保持 window > 0），同实例防重入跳过，不启动第二轮
		if err := env.settings.UpdateScheduledFetch(t.Context(), settings.ScheduledFetch{
			Interval: 6 * time.Hour,
			Window:   60 * 24 * time.Hour,
		}); err != nil {
			t.Fatalf("update during in-flight fetch: %v", err)
		}
		synctest.Wait()
		assertNoExtraFetch("本机 wake 期间")

		// 逐项推进每次 20s（低于 25s 单次 FetchTimeout），使总耗时跨过下一次 1 分钟定时扫描（t=2m）
		time.Sleep(20 * time.Second)
		src.Release <- struct{}{}
		if name := <-src.Started; name != "b" {
			t.Fatalf("second fetch = %q, want b", name)
		}
		time.Sleep(20 * time.Second)
		src.Release <- struct{}{}
		if name := <-src.Started; name != "c" {
			t.Fatalf("third fetch = %q, want c", name)
		}
		// 此时 t=1m40s，再推进 20s 到达 t=2m00s 触发新一轮 1 分钟扫描，但 c 仍在途 -> 必须跳过不重叠
		time.Sleep(20 * time.Second)
		synctest.Wait()
		assertNoExtraFetch("跨过 1 分钟定时扫描期间")

		// 在途期间将 window 改为 0 并触发 wake，不打断正在进行的这一轮
		if err := env.settings.UpdateScheduledFetch(t.Context(), settings.ScheduledFetch{
			Interval: testScheduledFetch.Interval,
			Window:   0,
		}); err != nil {
			t.Fatalf("disable during in-flight fetch: %v", err)
		}
		synctest.Wait()

		// 放行 c 与 d，整轮平稳完成
		src.Release <- struct{}{}
		if name := <-src.Started; name != "d" {
			t.Fatalf("fourth fetch = %q, want d", name)
		}
		src.Release <- struct{}{}
		synctest.Wait()

		assertFetched(t, "在途拉取平稳完成", src, "a", "b", "c", "d")
		for _, id := range []int64{a, b, c, d} {
			if got := getBinding(t, pool, id); got.Binding.DanmakuCount != 2 {
				t.Errorf("binding %d 弹幕数 = %d, want 2", id, got.Binding.DanmakuCount)
			}
		}
		if logs := env.logs.String(); strings.Contains(logs, "interrupted") || strings.Contains(logs, "level=ERROR") {
			t.Errorf("在途拉取不应被中断或报错：\n%s", logs)
		}

		// 之后推进超过原间隔，已关闭的定时拉取不再发起新轮次
		time.Sleep(testScheduledFetch.Interval + 2*service.ScheduledFetchScanInterval)
		synctest.Wait()
		assertFetched(t, "热关闭后不再拉取", src, "a", "b", "c", "d")
	})
}
