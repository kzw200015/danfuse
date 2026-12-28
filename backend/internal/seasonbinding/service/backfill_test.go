package service_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kzw200015/gokit/database/dbtest"
	"github.com/kzw200015/gokit/httpx/apierr"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/gokit/testutil"

	"github.com/kzw200015/danfuse/backend/internal/settings"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// TestBackfillSkipsBoundSource 集上已有同一个弹幕源的绑定、不是这个季绑定建出的：跳过，不拉取，条目为"已有同源绑定"；
// 那个绑定被删掉后，下一次补建补上。
func TestBackfillSkipsBoundSource(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1), entry("b", 2)}}},
			Videos:      testenv.FakeVideos("a", "b"),
		}
		env := newSeasonEnv(t, pool, src, 1, 2)
		env.bindManually(2, "b")
		id := env.create().ID

		assertStrings(t, "绑定", env.bindings(), []string{"1 a 1", "2 b -"})
		assertStrings(t, "拉取", src.FetchedNames(), []string{"a"})
		assertStrings(t, "条目", states(env.get(id)), []string{"a keep 1", "b alreadyBound 2"})

		env.exec(`DELETE FROM bindings WHERE season_binding_id IS NULL`)
		assertStrings(t, "删掉手动绑定之后的条目", states(env.get(id)), []string{"a keep 1", "b create 2"})
		env.backfill(id)
		assertStrings(t, "再补建之后的绑定", env.bindings(), []string{"1 a 1", "2 b 1"})
	})
}

// TestBackfillSourceBoundDuringFetch 补建停在拉取上时有人手动绑定了同一个弹幕源：不建绑定，条目为"已有同源绑定"。
func TestBackfillSourceBoundDuringFetch(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1)}}}, Videos: testenv.FakeVideos("a")}
		env := newSeasonEnv(t, pool, src, 1)
		src.Gate()
		d := env.createAsync("list/s")
		<-src.Started
		env.bindManually(1, "a")
		src.Release <- struct{}{}
		synctest.Wait()

		assertStrings(t, "绑定", env.bindings(), []string{"1 a -"})
		assertStrings(t, "条目", states(env.get(d.ID)), []string{"a alreadyBound 1"})
	})
}

// TestBackfillSourceBoundClearsItemError 上次拉取失败的条目，这一轮拉取期间有人手动绑定了同一个弹幕源：
// 跳过它，条目上次失败的原因随之清掉。
func TestBackfillSourceBoundClearsItemError(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1)}}},
			Videos:      testenv.FakeVideos("a"),
			FetchErrs:   map[string]error{"a": &source.Error{Kind: source.Upstream, Message: "B 站接口异常", Err: errors.New("HTTP 503")}},
		}
		env := newSeasonEnv(t, pool, src, 1)
		id := env.create().ID
		if got := env.get(id).Items[0].LastError; emptyIfNull(got) != "B 站接口异常" {
			t.Fatalf("lastError = %v, want B 站接口异常", got)
		}

		delete(src.FetchErrs, "a")
		src.Gate()
		if _, err := env.svc.Backfill(t.Context(), id); err != nil {
			t.Fatalf("Backfill: %v", err)
		}
		<-src.Started
		env.bindManually(1, "a")
		src.Release <- struct{}{}
		synctest.Wait()

		d := env.get(id)
		assertStrings(t, "条目", states(d), []string{"a alreadyBound 1"})
		if it := d.Items[0]; it.LastError != nil || it.LastErrorAt != nil {
			t.Errorf("lastError = %v、lastErrorAt = %v, want 都清掉", it.LastError, it.LastErrorAt)
		}
	})
}

// TestBackfillSharedSource 两个季绑定对到同一集的同一个弹幕源：先建出的占着，后来的跳过；
// 先建出的那个季绑定被删除（连同它建出的绑定）之后，由后来的补上。
func TestBackfillSharedSource(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{
				"s": {Items: []source.CollectionItem{entry("a", 1)}},
				"t": {Items: []source.CollectionItem{entry("a", 1)}},
			},
			Videos: testenv.FakeVideos("a"),
		}
		env := newSeasonEnv(t, pool, src, 1)
		first := env.create().ID
		second := env.createAsync("list/t").ID
		synctest.Wait()

		assertStrings(t, "绑定", env.bindings(), []string{"1 a 1"})
		assertStrings(t, "后来的季绑定的条目", states(env.get(second)), []string{"a alreadyBound 1"})

		if err := env.svc.Delete(t.Context(), first); err != nil {
			t.Fatal(err)
		}
		env.backfill(second)

		assertStrings(t, "删掉之后的绑定", env.bindings(), []string{"1 a 2"})
		assertStrings(t, "后来的季绑定的条目", states(env.get(second)), []string{"a keep 1"})
	})
}

// TestBackfillRecreatedEpisode 删掉的集被同步用新 ID 建回来：算作新集，照常补建。
func TestBackfillRecreatedEpisode(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1)}}},
			Videos:      testenv.FakeVideos("a"),
		}
		env := newSeasonEnv(t, pool, src, 1)
		id := env.create().ID
		env.exec(`DELETE FROM episodes WHERE id = 1`)
		assertStrings(t, "删掉集之后的条目", states(env.get(id)), []string{"a noEpisode 1"})
		newID := env.addEpisode(1)

		env.backfill(id)

		assertStrings(t, "绑定", env.bindings(), []string{"1 a 1"})
		if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM bindings WHERE episode_id = $1`, newID); n != 1 {
			t.Errorf("新的集上有 %d 个绑定，want 1", n)
		}
		assertStrings(t, "拉取", src.FetchedNames(), []string{"a", "a"})
	})
}

// TestBackfillNewItemsAndEpisodes 合集新增条目、目录新增集：下一轮只拉取新对上的；合集里去掉的条目，它的槽位留着。
func TestBackfillNewItemsAndEpisodes(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1), entry("b", 2), entry("c", 3)}}},
			Videos:      testenv.FakeVideos("a", "b", "c", "d"),
		}
		env := newSeasonEnv(t, pool, src, 1, 2)
		id := env.create().ID
		assertStrings(t, "第一轮的拉取", src.FetchedNames(), []string{"a", "b"})

		src.Collections["s"] = source.Collection{Items: []source.CollectionItem{entry("a", 1), entry("b", 2), entry("c", 3), entry("d", 4)}}
		env.addEpisode(3)
		env.backfill(id)

		assertStrings(t, "拉取", src.FetchedNames(), []string{"a", "b", "c"})
		assertStrings(t, "绑定", env.bindings(), []string{"1 a 1", "2 b 1", "3 c 1"})
		assertStrings(t, "条目", states(env.get(id)), []string{"a keep 1", "b keep 2", "c keep 3", "d noEpisode 4"})

		src.Collections["s"] = source.Collection{Items: []source.CollectionItem{entry("b", 2), entry("c", 3)}}
		env.backfill(id)
		d := env.get(id)
		assertStrings(t, "去掉条目之后", states(d), []string{"b keep 2", "c keep 3"})
		assertStrings(t, "去掉条目之后的绑定", env.bindings(), []string{"1 a 1", "2 b 1", "3 c 1"})
		assertStrings(t, "没有条目的槽位", emptySlots(d), []string{"1 弹幕源 a"})
	})
}

// TestBackfillReplace 槽位里的弹幕源与对到这一集的条目不同：拉取成功时删旧建新，新绑定的偏移归零；
// 拉取失败时旧的绑定保留，失败原因记在条目上。
func TestBackfillReplace(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1), entry("b", 2), entry("c", 3)}}},
			Videos:      testenv.FakeVideos("a", "b", "c", "x", "y"),
			FetchErrs:   map[string]error{"y": &source.Error{Kind: source.Upstream, Message: "B 站接口异常", Err: errors.New("HTTP 503")}},
		}
		env := newSeasonEnv(t, pool, src, 1, 2, 3)
		id := env.create().ID
		env.exec(`UPDATE bindings b SET offset_ms = 1500000 FROM binding_remotes br WHERE br.binding_id = b.id AND br.ref->>'name' = 'b'`)

		src.Collections["s"] = source.Collection{Items: []source.CollectionItem{entry("a", 1), entry("x", 2), entry("y", 3)}}
		env.backfill(id)

		assertStrings(t, "绑定", env.bindings(), []string{"1 a 1", "2 x 1", "3 c 1"})
		if n := dbtest.QueryInt(t, pool, `SELECT b.offset_ms FROM bindings b JOIN binding_remotes br ON br.binding_id = b.id WHERE br.ref->>'name' = 'x'`); n != 0 {
			t.Errorf("新绑定的偏移 = %d, want 0", n)
		}
		d := env.get(id)
		assertStrings(t, "条目", states(d), []string{"a keep 1", "x keep 2", "y replace 3 替换 弹幕源 c"})
		if it := d.Items[2]; emptyIfNull(it.LastError) != "B 站接口异常" {
			t.Errorf("替换失败的条目 lastError = %v", it.LastError)
		}
	})
}

// TestBackfillReplaceSourceBound 替换停在拉取上时，有人在那一集手动绑定了同一个弹幕源：事务回滚，旧的绑定保留，
// 条目为"已有同源绑定"。
func TestBackfillReplaceSourceBound(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1)}}},
			Videos:      testenv.FakeVideos("a", "x"),
		}
		env := newSeasonEnv(t, pool, src, 1)
		id := env.create().ID
		src.Collections["s"] = source.Collection{Items: []source.CollectionItem{entry("x", 1)}}
		src.Gate()

		env.backfill(id)
		<-src.Started
		env.bindManually(1, "x")
		src.Release <- struct{}{}
		synctest.Wait()

		assertStrings(t, "绑定", env.bindings(), []string{"1 a 1", "1 x -"})
		assertStrings(t, "条目", states(env.get(id)), []string{"x alreadyBound 1"})
	})
}

// TestBackfillKeepsEmptySlots 补建不删除没有条目的槽位：条目在平台上改了集号、对到另一集时，新的那一集按替换建出，
// 原来那一集的绑定留着，列在没有条目的槽位里，保存表单时才删掉。
func TestBackfillKeepsEmptySlots(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1), entry("b", 2)}}},
			Videos:      testenv.FakeVideos("a", "b"),
		}
		env := newSeasonEnv(t, pool, src, 1, 2)
		id := env.create().ID

		src.Collections["s"] = source.Collection{Items: []source.CollectionItem{entry("a", 2)}}
		env.backfill(id)

		assertStrings(t, "绑定", env.bindings(), []string{"1 a 1", "2 a 1"})
		d := env.get(id)
		assertStrings(t, "条目", states(d), []string{"a keep 2"})
		assertStrings(t, "没有条目的槽位", emptySlots(d), []string{"1 弹幕源 a"})

		if _, err := env.svc.SaveCollection(t.Context(), id, collectionForm("list/s")); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		assertStrings(t, "保存之后的绑定", env.bindings(), []string{"2 a 1"})
	})
}

// TestBackfillItemError 单个条目上游错误：其他条目照建，失败原因记在条目上；下一轮再试，成功后清掉。
func TestBackfillItemError(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1), entry("b", 2), entry("c", 3)}}},
			Videos:      testenv.FakeVideos("a", "b", "c"),
			FetchErrs:   map[string]error{"b": &source.Error{Kind: source.Upstream, Message: "B 站接口异常", Err: errors.New("HTTP 503")}},
		}
		env := newSeasonEnv(t, pool, src, 1, 2, 3)
		failedAt := time.Now()
		id := env.create().ID

		d := env.get(id)
		assertStrings(t, "条目", states(d), []string{"a keep 1", "b create 2", "c keep 3"})
		if it := d.Items[1]; emptyIfNull(it.LastError) != "B 站接口异常" || it.LastErrorAt == nil || !it.LastErrorAt.Equal(failedAt) {
			t.Errorf("lastError = %v、lastErrorAt = %v, want B 站接口异常、%v", it.LastError, it.LastErrorAt, failedAt)
		}
		if d.LastError != nil {
			t.Errorf("lastError = %q, want 条目的失败不算这一轮的错误", *d.LastError)
		}

		delete(src.FetchErrs, "b")
		env.backfill(id)

		d = env.get(id)
		assertStrings(t, "再补建一次之后的条目", states(d), []string{"a keep 1", "b keep 2", "c keep 3"})
		if d.Items[1].LastErrorAt != nil {
			t.Error("成功之后 lastErrorAt 应清掉")
		}
		assertStrings(t, "拉取", src.FetchedNames(), []string{"a", "b", "c", "b"})
	})
}

// TestBackfillRateLimited 限流：这一轮立即结束，后面的条目没有请求，上次检查时间照常更新、记下原因；下一轮接着做。
func TestBackfillRateLimited(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1), entry("b", 2), entry("c", 3)}}},
			Videos:      testenv.FakeVideos("a", "b", "c"),
			FetchErrs:   map[string]error{"b": &source.Error{Kind: source.RateLimited, Message: "B 站限流，请稍后再试"}},
		}
		env := newSeasonEnv(t, pool, src, 1, 2, 3)
		start := time.Now()
		id := env.create().ID

		assertStrings(t, "拉取", src.FetchedNames(), []string{"a", "b"})
		d := env.get(id)
		if emptyIfNull(d.LastError) != "B 站限流，请稍后再试" || d.LastCheckedAt == nil || !d.LastCheckedAt.Equal(start) {
			t.Errorf("lastError = %v, lastCheckedAt = %v, want 限流的原因、这一轮的开始时间", d.LastError, d.LastCheckedAt)
		}
		assertStrings(t, "条目", states(d), []string{"a keep 1", "b create 2", "c create 3"})

		delete(src.FetchErrs, "b")
		env.backfill(id)
		assertStrings(t, "绑定", env.bindings(), []string{"1 a 1", "2 b 1", "3 c 1"})
		if d := env.get(id); d.LastError != nil {
			t.Errorf("lastError = %q, want 成功后清掉", *d.LastError)
		}
	})
}

// TestBackfillCollectionGone 列出合集返回 NotFound：季绑定失效，建出的绑定不受影响；之后列出成功时恢复正常。
// 其他上游错误只记下原因，状态不变。
func TestBackfillCollectionGone(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1)}}},
			Videos:      testenv.FakeVideos("a"),
		}
		env := newSeasonEnv(t, pool, src, 1)
		id := env.create().ID

		for _, step := range []struct {
			name       string
			listErr    error
			wantStatus string
			wantError  string
		}{
			{"合集被删除", &source.Error{Kind: source.NotFound, Message: "合集不存在或已删除"}, "dead", "合集不存在或已删除"},
			{"失效期间接口异常：仍然失效", &source.Error{Kind: source.Upstream, Message: "B 站接口异常"}, "dead", "B 站接口异常"},
			{"合集恢复", nil, "active", ""},
		} {
			src.ListErr = step.listErr
			env.backfill(id)
			d := env.get(id)
			if d.Status != step.wantStatus || emptyIfNull(d.LastError) != step.wantError {
				t.Errorf("%s：状态 %s、错误 %q，want %s、%q", step.name, d.Status, emptyIfNull(d.LastError), step.wantStatus, step.wantError)
			}
			assertStrings(t, step.name+"：绑定", env.bindings(), []string{"1 a 1"})
		}
	})
}

// TestBackfillWriteDuringDeleteSeason 删季已持结构排他锁并停在集行锁上时，补建开始写入第 1 集：
// 补建写入在结构共享锁上排队，不死锁，等删季做完后发现季绑定已被删除。
func TestBackfillWriteDuringDeleteSeason(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1)}}}, Videos: testenv.FakeVideos("a")}
		env := newSeasonEnv(t, pool, src, 1, 2)
		src.Gate()
		env.createAsync("list/s")
		<-src.Started // a：还没开始写入

		// 第 2 集被另一个事务锁住，真实删季事务持结构排他锁后停在级联删除第 2 集上
		release := env.holdRowLock(`SELECT id FROM episodes WHERE number = 2 FOR UPDATE`)
		deleted := goDo(func() error { return env.catalogSvc.DeleteSeason(t.Context(), 1) })
		env.waitLockWaiters(1)
		src.Release <- struct{}{}
		env.waitLockWaiters(2) // 补建的写入事务也在等结构锁
		release()

		if err := <-deleted; err != nil {
			t.Fatalf("删季: %v", err)
		}
		synctest.Wait()
		if logs := env.logs.String(); strings.Contains(logs, "level=ERROR") {
			t.Errorf("补建出错：\n%s", logs)
		}
		assertStrings(t, "绑定", env.bindings(), nil)
	})
}

// TestBackfillTwice 同一个季绑定正在补建时再触发：409"正在补建"，不排队；详情的 running 为 true。
func TestBackfillTwice(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1)}}}, Videos: testenv.FakeVideos("a")}
		env := newSeasonEnv(t, pool, src, 1)
		src.Gate()
		d := env.createAsync("list/s")
		<-src.Started

		_, err := env.svc.Backfill(t.Context(), d.ID)
		testutil.AssertAppError(t, err, http.StatusConflict, "正在补建")
		if got := env.get(d.ID); !got.Running {
			t.Error("running = false, want 正在补建")
		}
		// 打开追更时正在补建：不另起一轮，也不报错
		env.setFollow(d.ID, true)

		src.Release <- struct{}{}
		synctest.Wait()
		if got := env.get(d.ID); got.Running {
			t.Error("补建结束后 running = true")
		}
		assertStrings(t, "拉取", src.FetchedNames(), []string{"a"})
		_, err = env.svc.Backfill(t.Context(), 9)
		testutil.AssertAppError(t, err, http.StatusNotFound, "季绑定不存在")
	})
}

// TestBackfillEpisodeDeletedDuringFetch 补建停在拉取上时删除目标集：这个条目被跳过，补建继续。
func TestBackfillEpisodeDeletedDuringFetch(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1), entry("b", 2)}}},
			Videos:      testenv.FakeVideos("a", "b"),
		}
		env := newSeasonEnv(t, pool, src, 1, 2)
		src.Gate()
		d := env.createAsync("list/s")
		<-src.Started // a
		env.exec(`DELETE FROM episodes WHERE number = 1`)
		src.Release <- struct{}{}
		<-src.Started // b
		src.Release <- struct{}{}
		synctest.Wait()

		assertStrings(t, "绑定", env.bindings(), []string{"2 b 1"})
		assertStrings(t, "条目", states(env.get(d.ID)), []string{"a noEpisode 1", "b keep 2"})
	})
}

// TestFollowChecksPeriodically 追更开着时按上次检查时间每满 12 小时检查一次（每分钟扫描）；关掉后不再检查。
func TestFollowChecksPeriodically(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{Collections: map[string]source.Collection{"s": {}}}
		env := newSeasonEnv(t, pool, src)
		id := env.create().ID
		checks := func() int { return src.ListCount() - 1 } // 创建时列出一次，紧接着的补建直接复用快照

		time.Sleep(testFollow.CheckInterval - testFollow.ScanInterval)
		synctest.Wait()
		if n := checks(); n != 0 {
			t.Fatalf("不到 12 小时又检查了 %d 次", n)
		}
		time.Sleep(2 * testFollow.ScanInterval)
		synctest.Wait()
		if n := checks(); n != 1 {
			t.Fatalf("满 12 小时后检查了 %d 次，want 1", n)
		}

		env.setFollow(id, false)
		time.Sleep(3 * testFollow.CheckInterval)
		synctest.Wait()
		if n := checks(); n != 1 {
			t.Errorf("关掉追更后又检查了 %d 次", n-1)
		}
	})
}

// TestFollowNewEpisode 目录同步进来新的集后一分钟内，追更开着的季绑定会去合集里找这一集；追更关着时不找。
func TestFollowNewEpisode(t *testing.T) {
	t.Parallel()
	for _, follow := range []bool{true, false} {
		name := "follow=true"
		if !follow {
			name = "follow=false"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
				src := &testenv.FakeCollector{
					Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1), entry("b", 2)}}},
					Videos:      testenv.FakeVideos("a", "b"),
				}
				env := newSeasonEnv(t, pool, src, 1)
				id := env.create().ID
				if !follow {
					env.setFollow(id, false)
				}
				time.Sleep(time.Hour)
				synctest.Wait()

				env.addEpisode(2)
				time.Sleep(testFollow.ScanInterval)
				synctest.Wait()

				want := []string{"1 a 1"}
				if follow {
					want = append(want, "2 b 1")
				}
				assertStrings(t, "绑定", env.bindings(), want)
			})
		})
	}
}

// TestFollowRechecksDue 扫描列出到期的季绑定之后，排在后面的被手动补建检查过：轮到它时已不再到期，不重复检查。
func TestFollowRechecksDue(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{Collections: map[string]source.Collection{"s": {}, "t": {}}, Videos: testenv.FakeVideos("a")}
		env := newSeasonEnv(t, pool, src, 1)
		env.create()
		second := env.createAsync("list/t")
		synctest.Wait()
		// 合集 s 新出了一集：定期的检查里，第一个季绑定停在拉取上
		src.Collections["s"] = source.Collection{Items: []source.CollectionItem{entry("a", 1)}}
		src.Gate()

		time.Sleep(testFollow.CheckInterval)
		<-src.Started // 扫描列出了两个季绑定，第一个停在拉取 a 上
		lists := src.ListCount()
		env.backfill(second.ID)
		src.Release <- struct{}{}
		synctest.Wait()

		if n := src.ListCount() - lists; n != 1 {
			t.Errorf("第二个季绑定检查了 %d 次，want 只有手动补建的 1 次", n)
		}
		assertStrings(t, "绑定", env.bindings(), []string{"1 a 1"})
	})
}

// TestFollowResumesAfterRestart 补建到一半时关闭服务：不写上次检查时间，重启后一分钟内从没做完的地方接着做。
func TestFollowResumesAfterRestart(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1), entry("b", 2), entry("c", 3)}}},
			Videos:      testenv.FakeVideos("a", "b", "c"),
		}
		env := newSeasonEnv(t, pool, src, 1, 2, 3)
		src.Gate()
		d := env.createAsync("list/s")
		<-src.Started // a
		src.Release <- struct{}{}
		<-src.Started // b

		env.stop() // 关闭服务：b 的拉取被取消
		if got := env.get(d.ID); got.LastCheckedAt != nil || got.Running {
			t.Errorf("关闭后 lastCheckedAt = %v、running = %v，want 不写、不在补建", got.LastCheckedAt, got.Running)
		}
		assertStrings(t, "关闭时的绑定", env.bindings(), []string{"1 a 1"})

		src.Started = nil
		env.start()
		time.Sleep(testFollow.ScanInterval)
		synctest.Wait()

		assertStrings(t, "重启后的绑定", env.bindings(), []string{"1 a 1", "2 b 1", "3 c 1"})
		assertStrings(t, "拉取", src.FetchedNames(), []string{"a", "b", "b", "c"})
	})
}

// TestManualBackfillConcurrent 不同季绑定的手动补建各自立即开始，互不等待。
func TestManualBackfillConcurrent(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{
				"s": {Items: []source.CollectionItem{entry("a", 1)}},
				"t": {Items: []source.CollectionItem{entry("b", 2)}},
			},
			Videos: testenv.FakeVideos("a", "b"),
		}
		env := newSeasonEnv(t, pool, src, 1, 2)
		src.Gate()
		env.createAsync("list/s")
		if name := <-src.Started; name != "a" {
			t.Fatalf("第一个季绑定拉取的是 %s", name)
		}

		second := env.createAsync("list/t")
		if !second.Running {
			t.Error("第二个季绑定 running = false, want 立即开始")
		}
		if name := <-src.Started; name != "b" {
			t.Fatalf("第一轮还停着时拉取的是 %s, want b", name)
		}
		src.Release <- struct{}{}
		src.Release <- struct{}{}
		synctest.Wait()

		assertStrings(t, "绑定", env.bindings(), []string{"1 a 1", "2 b 2"})
		assertStrings(t, "拉取", src.FetchedNames(), []string{"a", "b"})
	})
}

// TestFollowSkipsFolderSeasonBinding 追更的扫描不碰文件夹的季绑定：满了检查周期、季里有了新的集也不检查。
func TestFollowSkipsFolderSeasonBinding(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{}
		env := newSeasonEnv(t, pool, src, 1)
		env.folder([]string{"01"}, map[int]int{0: 1})

		time.Sleep(2 * testFollow.CheckInterval)
		env.addEpisode(2)
		time.Sleep(testFollow.ScanInterval)
		synctest.Wait()

		if n := src.ListCount(); n != 0 {
			t.Errorf("列出了 %d 次合集", n)
		}
		if logs := env.logs.String(); strings.Contains(logs, "level=ERROR") {
			t.Errorf("扫描出错：\n%s", logs)
		}
	})
}

// TestBackfillStaleSlotRejectedAfterTakeover 旧补建拉取旧弹幕源期间租约过期、用户 SaveCollection 换了新合集：
// 即使旧补建的续约尚未取消 Context，放行后其 saveSlot 必须因 fencing token 校验失败而回滚，绝不把旧弹幕源写回新季绑定。
func TestBackfillStaleSlotRejectedAfterTakeover(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{
				"old": {Title: "旧合集", Items: []source.CollectionItem{entry("old-ep1", 1)}},
				"new": {Title: "新合集", Items: []source.CollectionItem{entry("new-ep1", 1)}},
			},
			Videos: testenv.FakeVideos("old-ep1", "new-ep1"),
		}
		src.Gate()
		env := newSeasonEnv(t, pool, src, 1)

		d := env.createAsync("list/old")
		if name := <-src.Started; name != "old-ep1" {
			t.Fatalf("旧补建拉取的是 %s，want old-ep1", name)
		}

		// 租约过期（假时间未到 10s 续约点），用户保存表单切换为新合集并触发新一轮补建。
		env.exec(`UPDATE leases SET expires_at = now() - interval '1 second'`)
		if _, err := env.svc.SaveCollection(t.Context(), d.ID, collectionForm("list/new")); err != nil {
			t.Fatalf("SaveCollection: %v", err)
		}
		if name := <-src.Started; name != "new-ep1" {
			t.Fatalf("新补建拉取的是 %s，want new-ep1", name)
		}

		// 同时放行新旧两轮补建：旧补建必须被 token 校验拦下，最终只落库新合集的绑定。
		close(src.Release)
		synctest.Wait()

		assertStrings(t, "最终绑定", env.bindings(), []string{"1 new-ep1 1"})
	})
}

// TestFollowHotReloadScanAndCheckInterval 验证追更的 scan_interval 与 check_interval 免重启热生效：
//  1. 本机 wake 路径：缩短/拉长 scan_interval 立即按新节拍重调度；缩短 check_interval 立即触发到期检查；
//  2. 多实例 1 分钟兜底路径：另一实例直接改库（无本机 wake），最迟 1 分钟感知新 scan_interval 与 check_interval。
func TestFollowHotReloadScanAndCheckInterval(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{
				"s": {Items: []source.CollectionItem{entry("a", 1), entry("b", 2), entry("c", 3), entry("d", 4), entry("e", 5)}},
			},
			Videos: testenv.FakeVideos("a", "b", "c", "d", "e"),
		}
		env := newSeasonEnvWithFollow(t, pool, settings.Follow{
			ScanInterval:  10 * time.Minute,
			CheckInterval: 12 * time.Hour,
		}, []source.Adapter{src}, 1)
		env.create()
		assertStrings(t, "初始绑定", env.bindings(), []string{"1 a 1"})

		// 1. 本机 wake 缩短 scan_interval（10m -> 30s）：t=20s 新增第 2 集，t=40s 改配置后立刻补建，无需等满 10m
		time.Sleep(20 * time.Second)
		env.addEpisode(2)
		time.Sleep(20 * time.Second)
		synctest.Wait()
		assertStrings(t, "10m 扫描未到时未补建第 2 集", env.bindings(), []string{"1 a 1"})

		if err := env.settings.UpdateFollow(t.Context(), settings.Follow{
			ScanInterval:  30 * time.Second,
			CheckInterval: 12 * time.Hour,
		}); err != nil {
			t.Fatalf("shorten scan_interval: %v", err)
		}
		synctest.Wait()
		assertStrings(t, "缩短 scan_interval 后经 wake 立即补建第 2 集", env.bindings(), []string{"1 a 1", "2 b 1"})

		// 后续按新的 30s 扫描间隔发现第 3 集（推进 1s 使新集创建时间严格晚于上次检查，再推进 29s 凑满 30s 扫描间隔）
		time.Sleep(time.Second)
		env.addEpisode(3)
		time.Sleep(29 * time.Second)
		synctest.Wait()
		assertStrings(t, "按新 30s 间隔补建第 3 集", env.bindings(), []string{"1 a 1", "2 b 1", "3 c 1"})

		// 2. 拉长 scan_interval（30s -> 5m）：2m 时不扫描，满 5m 才补建第 4 集
		if err := env.settings.UpdateFollow(t.Context(), settings.Follow{
			ScanInterval:  5 * time.Minute,
			CheckInterval: 12 * time.Hour,
		}); err != nil {
			t.Fatalf("lengthen scan_interval: %v", err)
		}
		synctest.Wait()
		time.Sleep(time.Second)
		env.addEpisode(4)
		time.Sleep(2*time.Minute - time.Second)
		synctest.Wait()
		assertStrings(t, "拉长到 5m 后 2m 内不扫描第 4 集", env.bindings(), []string{"1 a 1", "2 b 1", "3 c 1"})
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		assertStrings(t, "满 5m 后补建第 4 集", env.bindings(), []string{"1 a 1", "2 b 1", "3 c 1", "4 d 1"})

		// 3. 本机 wake 缩短 check_interval（12h -> 2h）：推进 3h 后仍未到期，改短后立刻检查合集
		listsBefore := src.ListCount()
		time.Sleep(3 * time.Hour)
		synctest.Wait()
		if got := src.ListCount(); got != listsBefore {
			t.Fatalf("3h < 12h 不应检查合集：got %d, want %d", got, listsBefore)
		}
		if err := env.settings.UpdateFollow(t.Context(), settings.Follow{
			ScanInterval:  5 * time.Minute,
			CheckInterval: 2 * time.Hour,
		}); err != nil {
			t.Fatalf("shorten check_interval: %v", err)
		}
		synctest.Wait()
		if got := src.ListCount(); got != listsBefore+1 {
			t.Fatalf("本机 wake 缩短 check_interval 后应立刻检查合集：got %d, want %d", got, listsBefore+1)
		}

		// 4. 多实例 1 分钟兜底：先设为较长周期，推进 2h，由另一实例改库（无本机 wake）缩短为 scan=30s/check=1h
		if err := env.settings.UpdateFollow(t.Context(), settings.Follow{
			ScanInterval:  10 * time.Minute,
			CheckInterval: 12 * time.Hour,
		}); err != nil {
			t.Fatalf("reset to long follow intervals: %v", err)
		}
		synctest.Wait()
		listsBeforePeer := src.ListCount()
		time.Sleep(2 * time.Hour)
		synctest.Wait()
		if got := src.ListCount(); got != listsBeforePeer {
			t.Fatalf("2h < 12h 不应检查合集：got %d, want %d", got, listsBeforePeer)
		}

		if _, err := pool.Exec(t.Context(), `
			UPDATE follow_settings
			SET scan_interval_ms = $1, check_interval_ms = $2, updated_at = now()
			WHERE id = 1`,
			(30 * time.Second).Milliseconds(), time.Hour.Milliseconds(),
		); err != nil {
			t.Fatalf("peer sql update follow: %v", err)
		}
		// 经 settings:refresh 最迟 1 分钟自动感知新配置并检查合集
		time.Sleep(settingssvc.RefreshInterval)
		synctest.Wait()
		if got := src.ListCount(); got != listsBeforePeer+1 {
			t.Fatalf("多实例改库后 1 分钟收敛应触发检查：got %d, want %d", got, listsBeforePeer+1)
		}

		// 兜底切换为 30s 扫描间隔后，新集在 30s 内补建
		time.Sleep(time.Second)
		env.addEpisode(5)
		time.Sleep(29 * time.Second)
		synctest.Wait()
		assertStrings(t, "多实例收敛后按新 30s 间隔补建第 5 集", env.bindings(), []string{"1 a 1", "2 b 1", "3 c 1", "4 d 1", "5 e 1"})
	})
}

// TestFollowHotReloadDoesNotInterruptInFlightBackfill 验证更新追更配置并重调度时，
// 已投递的追更扫描（follow-scan）与手动补建执行体均不受影响、平稳完成。
func TestFollowHotReloadDoesNotInterruptInFlightBackfill(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{
				"s": {Items: []source.CollectionItem{entry("s1", 1), entry("s2", 2)}},
				"t": {Items: []source.CollectionItem{entry("t1", 1), entry("t3", 3)}},
			},
			Videos: testenv.FakeVideos("s1", "s2", "t1", "t3"),
		}
		src.Gate()
		env := newSeasonEnv(t, pool, src, 1)

		// 创建两个季绑定，放行各自第 1 集初始化补建
		env.createAsync("list/s")
		if name := <-src.Started; name != "s1" {
			t.Fatalf("initial s = %q, want s1", name)
		}
		src.Release <- struct{}{}
		synctest.Wait()

		second := env.createAsync("list/t")
		if name := <-src.Started; name != "t1" {
			t.Fatalf("initial t = %q, want t1", name)
		}
		src.Release <- struct{}{}
		synctest.Wait()
		// 关掉 t 的追更，只让 s 走追更扫描、t 走手动补建
		env.setFollow(second.ID, false)

		// 新增第 2 集，触发追更扫描（follow-scan），停在拉取 s2 上
		env.addEpisode(2)
		time.Sleep(testFollow.ScanInterval)
		if name := <-src.Started; name != "s2" {
			t.Fatalf("follow-scan fetch = %q, want s2", name)
		}

		// 同时新增第 3 集并手动触发 t 的补建，停在拉取 t3 上
		env.addEpisode(3)
		if _, err := env.svc.Backfill(t.Context(), second.ID); err != nil {
			t.Fatalf("manual Backfill: %v", err)
		}
		if name := <-src.Started; name != "t3" {
			t.Fatalf("manual backfill fetch = %q, want t3", name)
		}

		// 两者均在途时多次修改追更配置触发重调度，不应打断任何在途执行体
		for _, next := range []settings.Follow{
			{ScanInterval: 30 * time.Second, CheckInterval: 2 * time.Hour},
			{ScanInterval: 5 * time.Minute, CheckInterval: 6 * time.Hour},
		} {
			if err := env.settings.UpdateFollow(t.Context(), next); err != nil {
				t.Fatalf("UpdateFollow(%+v): %v", next, err)
			}
		}
		synctest.Wait()

		// 放行在途的追更扫描与手动补建，两者均平稳落库
		src.Release <- struct{}{}
		src.Release <- struct{}{}
		synctest.Wait()

		assertStrings(t, "最终绑定", env.bindings(), []string{"1 s1 1", "1 t1 2", "2 s2 1", "3 t3 2"})
		if logs := env.logs.String(); strings.Contains(logs, "interrupted") || strings.Contains(logs, "level=ERROR") {
			t.Errorf("重调度不应中断在途补建或报错：\n%s", logs)
		}
	})
}

func TestBackfillShutdownReturns503AndRespectsCanceledCtx(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{
				"s": {Items: []source.CollectionItem{entry("s1", 1)}},
			},
			Videos: testenv.FakeVideos("s1"),
		}
		env := newSeasonEnv(t, pool, src, 1)
		sb := env.create()

		// 调用方 ctx 已取消时直接返回取消错误，不启动补建
		canceledCtx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := env.svc.Backfill(canceledCtx, sb.ID); !errors.Is(err, context.Canceled) {
			t.Fatalf("Backfill with canceled ctx = %v, want context.Canceled", err)
		}

		// 后台管理器停机后手动补建返回 503
		env.stop()
		_, err := env.svc.Backfill(t.Context(), sb.ID)
		apiErr, ok := errors.AsType[*apierr.Error](err)
		if !ok || apiErr.HTTPStatus != http.StatusServiceUnavailable {
			t.Fatalf("Backfill after shutdown = %v, want 503", err)
		}
	})
}
