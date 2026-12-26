package service_test

import (
	"math"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kzw200015/gokit/testutil"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/gokit/background"

	"github.com/kzw200015/danfuse/backend/internal/binding/service"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/settings"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestScheduledFetchTieredAndConvergenceAndRateLimitBackoff(t *testing.T) {
	t.Parallel()

	t.Run("4 段阶梯间隔与 60 天窗口：0-3 天 1x、3-7 天 2x、7-14 天 4x、14-60 天 8x", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			src := &testenv.FakeCollector{Videos: testenv.FakeVideos("t1", "t2", "t3", "t4", "expired")}
			env := newFetchEnv(t, pool, src)
			now := time.Now()
			base := testScheduledFetch.Interval // 12h

			// 0-3 天：12h 到期
			env.bind("t1", now.Add(-24*time.Hour), now.Add(-base))
			// 3-7 天：刚过 12h 不到期，满 24h 才到期
			env.bind("t2", now.Add(-4*24*time.Hour), now.Add(-base-time.Hour))
			// 7-14 天：满 48h 到期
			env.bind("t3", now.Add(-10*24*time.Hour), now.Add(-4*base))
			// 14-60 天：满 96h 到期
			env.bind("t4", now.Add(-40*24*time.Hour), now.Add(-8*base))
			// 超 60 天：永不拉取
			env.bind("expired", now.Add(-61*24*time.Hour), now.Add(-10*base))

			time.Sleep(service.ScheduledFetchScanInterval)
			synctest.Wait()

			assertFetched(t, "首批按阶梯到期拉取", src, "t4", "t3", "t1")
		})
	})

	t.Run("连续 3 次定时拉取无新增自动收敛退出，手动重拉有新增后恢复", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			src := &testenv.FakeCollector{Videos: testenv.FakeVideos("quiet")}
			env := newFetchEnv(t, pool, src)
			now := time.Now()
			id := env.bind("quiet", now, now)

			// 首次手动拉入已有弹幕，使后续 3 次定时拉取全部新增 0 条
			if _, _, err := env.bindings.Refetch(t.Context(), id, false); err != nil {
				t.Fatalf("seed refetch: %v", err)
			}

			for range 3 {
				time.Sleep(testScheduledFetch.Interval + service.ScheduledFetchScanInterval)
				synctest.Wait()
			}
			// 1 次手动 + 3 次定时（每次新增 0，第 3 次后 consecutive_empty_fetches = 3）
			if got := len(src.FetchedNames()); got != 4 {
				t.Fatalf("3 轮空拉后总拉取次数 = %d, want 4", got)
			}

			// 再过 24 小时不再拉取（已收敛）
			time.Sleep(24 * time.Hour)
			synctest.Wait()
			if got := len(src.FetchedNames()); got != 4 {
				t.Errorf("收敛后不应再拉取，总次数 = %d, want 4", got)
			}

			// 远端出现新弹幕，手动重拉命中新增 -> 归零计数，恢复定时拉取
			v := src.Videos["quiet"]
			v.Danmaku = append(v.Danmaku, danmaku.Danmaku{SourceID: "99", TimeMs: 3000, Mode: danmaku.ModeScroll, Text: "新弹幕"})
			src.SetVideo("quiet", v)
			if _, added, err := env.bindings.Refetch(t.Context(), id, false); err != nil || added != 1 {
				t.Fatalf("manual refetch = (%d, %v), want (1, nil)", added, err)
			}

			// 此时绑定已建出超过 3 天（进入 2x = 24h 阶梯），满 24 小时后恢复定时拉取
			time.Sleep(2*testScheduledFetch.Interval + service.ScheduledFetchScanInterval)
			synctest.Wait()
			if got := len(src.FetchedNames()); got != 6 {
				t.Errorf("手动重拉有新增后应恢复定时拉取，总次数 = %d, want 6", got)
			}
		})
	})

	t.Run("定时拉取遇限流走短退避并在解除后尽快重试", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			src := &testenv.FakeCollector{
				Videos: testenv.FakeVideos("rl"),
				FetchErrs: map[string]error{
					"rl": &source.Error{Kind: source.RateLimited, Message: "B 站限流"},
				},
			}
			env := newFetchEnv(t, pool, src)
			now := time.Now()
			initialAttempted := now.Add(-testScheduledFetch.Interval).UTC().Truncate(time.Microsecond)
			id := env.bind("rl", now.Add(-time.Hour), initialAttempted)

			time.Sleep(service.ScheduledFetchScanInterval)
			synctest.Wait()
			assertFetched(t, "首次触发限流", src, "rl")

			// 验证 last_error 与 retry_after 已落库，且 fetch_attempted_at 未被限流污染
			var (
				lastErr     *string
				attemptedAt time.Time
				retryAfter  *time.Time
			)
			if err := pool.QueryRow(t.Context(), `SELECT last_error, fetch_attempted_at, retry_after FROM binding_remotes WHERE binding_id = $1`, id).Scan(&lastErr, &attemptedAt, &retryAfter); err != nil {
				t.Fatalf("query rate limit columns: %v", err)
			}
			if lastErr == nil || *lastErr != "B 站限流" {
				t.Errorf("last_error = %v, want B 站限流", lastErr)
			}
			if retryAfter == nil {
				t.Errorf("retry_after = nil, want non-nil short backoff")
			}
			if !attemptedAt.UTC().Equal(initialAttempted) {
				t.Errorf("限流不应覆盖 fetch_attempted_at：got %v, want %v", attemptedAt.UTC(), initialAttempted)
			}

			// 解除限流，推进 25 分钟（远小于 12 小时）即可重试并清空 last_error
			src.SetFetchErrs(nil)
			time.Sleep(25 * time.Minute)
			synctest.Wait()
			assertFetched(t, "短退避后成功重试", src, "rl", "rl")

			if err := pool.QueryRow(t.Context(), `SELECT last_error FROM binding_remotes WHERE binding_id = $1`, id).Scan(&lastErr); err != nil {
				t.Fatalf("query last_error after recovery: %v", err)
			}
			if lastErr != nil {
				t.Errorf("恢复后 last_error = %q, want nil", *lastErr)
			}
		})
	})

	t.Run("超大 interval 在 2x/4x/8x 阶梯计算中饱和不溢出，不误判近期绑定为到期", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			testenv.SeedEpisodes(t, pool)
			src := &testenv.FakeCollector{Videos: testenv.FakeVideos("tier2", "tier3", "tier4")}
			logger := testutil.Logger(t)
			bg := background.NewManager()
			bindings := service.NewService(pool, source.NewRegistry(src), bg, logger)
			hugeRule := settings.ScheduledFetch{
				// 乘以 2/4/8 均会超出 int64 上限；若未做饱和钳位会回绕为负，导致 Due2/Due3/Due4 落到未来并立刻误触发拉取
				Interval: time.Duration(math.MaxInt64 / 2),
				Window:   60 * 24 * time.Hour,
			}
			sf := service.NewScheduledFetchService(pool, bindings, bg, func() settings.ScheduledFetch { return hugeRule }, logger)
			testutil.StartBackground(t, bg, sf)

			now := time.Now()
			env := &fetchEnv{t: t, pool: pool}
			env.bind("tier2", now.Add(-4*24*time.Hour), now.Add(-time.Minute))
			env.bind("tier3", now.Add(-10*24*time.Hour), now.Add(-time.Minute))
			env.bind("tier4", now.Add(-20*24*time.Hour), now.Add(-time.Minute))

			time.Sleep(service.ScheduledFetchScanInterval)
			synctest.Wait()

			assertFetched(t, "超大 interval 下近期绑定不应被误判为到期", src)
		})
	})
}
