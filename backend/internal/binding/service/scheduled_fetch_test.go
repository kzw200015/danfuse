package service_test

import (
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/binding/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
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
var testScheduledFetch = config.Defaults().ScheduledFetch

// fetchEnv 定时拉取测试的环境：两集（testenv.SeedEpisodes），源适配器只注册了 src，binding.ScheduledFetchService 在后台运行。
type fetchEnv struct {
	t        *testing.T
	pool     *pgxpool.Pool
	bindings *service.Service
	logs     testenv.LockedBuffer // 服务的日志，同时写进测试输出
}

// newFetchEnv 在 synctest 气泡里调用，pool 是气泡里新建的连接池。
func newFetchEnv(t *testing.T, pool *pgxpool.Pool, src *testenv.FakeCollector) *fetchEnv {
	t.Helper()
	testenv.SeedEpisodes(t, pool)
	e := &fetchEnv{t: t, pool: pool}
	logger := testenv.SlogTo(io.MultiWriter(t.Output(), &e.logs))
	e.bindings = service.NewService(pool, source.NewRegistry(src), logger)
	testenv.RunInBackground(t, service.NewScheduledFetchService(pool, e.bindings, testScheduledFetch, logger))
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
			WITH fs AS (INSERT INTO file_sets (file_count, created_at) VALUES (1, $1) RETURNING id),
			     fsf AS (INSERT INTO file_set_files (file_set_id, name, sha256, size, content, uploaded_at)
			             SELECT id, 'f.xml', '\x01'::bytea, 1, 'x'::bytea, $1 FROM fs),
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
		testenv.SeedEpisodes(t, pool)
		e := &fetchEnv{t: t, pool: pool}
		logger := testenv.SlogTo(io.MultiWriter(t.Output(), &e.logs))
		e.bindings = service.NewService(pool, source.NewRegistry(bili, baha), logger)
		testenv.RunInBackground(t, service.NewScheduledFetchService(pool, e.bindings, testScheduledFetch, logger))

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
