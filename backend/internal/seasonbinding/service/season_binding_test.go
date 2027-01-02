package service_test

import (
	"encoding/json"
	"errors"
	"maps"
	"math"
	"net/http"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/gokit/database"
	"github.com/kzw200015/gokit/database/dbtest"
	"github.com/kzw200015/gokit/testutil"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding/service"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestEntryPositions(t *testing.T) {
	t.Parallel()
	pool := testenv.DB.Pool(t)
	ctx := t.Context()
	testenv.SeedEpisodes(t, pool)
	id := testenv.InsertCollectionSeasonBinding(t, pool, 1, "s", 1, 1)
	if _, err := pool.Exec(ctx, `
		INSERT INTO season_binding_collection_items (season_binding_id, ref, "position", label)
		VALUES ($1, '{"id":1}', 1, 'A'), ($1, '{"id":2}', 2, 'B')`, id); err != nil {
		t.Fatal(err)
	}
	testenv.InsertFolderSeasonBinding(t, pool, 1, "文件夹", 1, 1,
		testenv.FolderEntry{Label: "A", Files: []danmakufile.File{testenv.Snapshot1("A.xml")}},
		testenv.FolderEntry{Label: "B", Files: []danmakufile.File{testenv.Snapshot1("B.xml")}},
	)
	for _, table := range []string{"season_binding_collection_items", "season_binding_folder_entries"} {
		if _, err := pool.Exec(ctx, `UPDATE `+table+` SET "position" = 3 - "position"`); err != nil {
			t.Fatalf("%s 交换位置失败：%v", table, err)
		}
		if _, err := pool.Exec(ctx, `UPDATE `+table+` SET "position" = 1`); !database.IsUniqueViolation(err) {
			t.Errorf("%s 重复位置应违反唯一约束，实际 %v", table, err)
		}
	}
}

// TestCollectionDetail 合集的季绑定的详情：季绑定的 JSON（合集的字段），各条目按上次列出的结果和现在的表单派生：
// 在起点之前、已建绑定（保留）、集上已有同源绑定、对不上（平台没给出整数集号、集号重复）、目录里没有这一集。
func TestCollectionDetail(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Title: "某番剧", Finished: true, Items: []source.CollectionItem{
				entry("z", 0), entry("a", 1), entry("b", 2), entry("c", 3), odd("sp", "集号「SP」不是整数"),
				entry("d1", 4), entry("d2", 4), entry("e", 5),
			}}},
			Videos: testenv.FakeVideos("z", "a", "b", "c", "e", "other"),
		}
		env := newSeasonEnv(t, pool, src, 1, 2, 3, 4)
		env.bindManually(2, "b")
		env.bindManually(3, "other")
		start := time.Now()

		// 拦住后台补建的 Fetch，避免内存假源在 CreateCollection 读返回详情前就跑完并释放租约
		src.Gate()
		created := env.createAsync("list/s")

		if created.CollectionView == nil || !created.Running || !created.Follow || created.FolderView != nil {
			t.Errorf("创建时的详情 = %+v, want 合集的季绑定、正在补建、追更开着", created.View)
		}
		for range 2 {
			<-src.Started
			src.Release <- struct{}{}
		}
		synctest.Wait()
		assertStrings(t, "绑定", env.bindings(), []string{"1 a 1", "2 b -", "3 other -", "3 c 1"})

		got := env.get(created.ID)
		want := service.View{
			ID: 1, SeasonID: 1, Kind: "collection", Title: "某番剧",
			EpisodePatterns: seasonbinding.DefaultEpisodeRule().Patterns(), MappingFrom: 1, MappingTo: 1,
			Overrides: []service.Override{}, BindingCount: 2,
			CollectionView: &service.CollectionView{
				Adapter: "fake", Link: new("list/s"), SourceURL: new("https://fake.test/list/s"), SourceLabel: "假合集 s",
				Finished: true, Follow: true, Status: "active", LastCheckedAt: &start,
			},
		}
		if got.LastCheckedAt == nil || !got.LastCheckedAt.Equal(start) {
			t.Errorf("lastCheckedAt = %v, want 这一轮的开始时间 %v", got.LastCheckedAt, start)
		}
		got.LastCheckedAt = &start
		if diff := cmp.Diff(want, got.View, cmpopts.IgnoreFields(service.View{}, "CreatedAt")); diff != "" {
			t.Errorf("Get() (-want +got):\n%s", diff)
		}
		assertStrings(t, "条目", states(got), []string{
			"z beforeStart -", "a keep 1", "b alreadyBound 2", "c keep 3", "sp unmatched - 平台没有给出整数集号",
			"d1 unmatched - 集号重复", "d2 unmatched - 集号重复", "e noEpisode 5",
		})
		assertStrings(t, "没有条目的槽位", emptySlots(got), nil)
	})
}

// TestDetailEmptySlotAndReplace 条目从合集里去掉：补建不删它的槽位，详情列在 emptySlots 里；
// 槽位所在的集对到了别的弹幕源而替换失败：原来的绑定保留，条目显示要替换，带着失败原因。
func TestDetailEmptySlotAndReplace(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1), entry("b", 2)}}},
			Videos:      testenv.FakeVideos("a", "b"),
			FetchErrs:   map[string]error{"b2": &source.Error{Kind: source.Upstream, Message: "B 站接口异常", Err: errors.New("HTTP 503")}},
		}
		env := newSeasonEnv(t, pool, src, 1, 2)
		id := env.create().ID

		src.Collections["s"] = source.Collection{Items: []source.CollectionItem{entry("b2", 2)}}
		env.backfill(id)

		assertStrings(t, "绑定", env.bindings(), []string{"1 a 1", "2 b 1"})
		d := env.get(id)
		assertStrings(t, "条目", states(d), []string{"b2 replace 2 替换 弹幕源 b"})
		assertStrings(t, "没有条目的槽位", emptySlots(d), []string{"1 弹幕源 a"})
		if it := d.Items[0]; emptyIfNull(it.LastError) != "B 站接口异常" || it.LastErrorAt == nil {
			t.Errorf("条目的失败原因 = %v、%v", it.LastError, it.LastErrorAt)
		}
	})
}

// TestFolderDetail 文件夹的季绑定的详情：条目名称现拼为"季绑定标题 / 条目名称"再认集号，槽位里是这个条目的为保留，
// 没有槽位的为新建，认不出的对不上；失败原因恒为 null。
func TestFolderDetail(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		env := newSeasonEnv(t, pool, &testenv.FakeCollector{}, 1, 2)
		id := env.folder([]string{"01", "02", "花絮"}, map[int]int{0: 1})

		d := env.get(id)
		if d.Kind != "folder" || d.FolderView == nil || d.EntryCount != 3 || d.BindingCount != 1 || d.CollectionView != nil {
			t.Errorf("Get() = %+v, want 文件夹的季绑定、3 个条目、1 个绑定", d.View)
		}
		assertStrings(t, "条目", states(d), []string{
			"星海旅人 / 01 keep 1", "星海旅人 / 02 create 2", "星海旅人 / 花絮 unmatched - 不符合集号规则",
		})
		testutil.AssertJSON(t, d.Items[0], `{
			"entryKey": "01", "label": "星海旅人 / 01", "number": 1, "episodeNumber": 1, "status": "keep", "matchSource": "auto", "reason": null, "replaces": null,
			"lastError": null, "lastErrorAt": null
		}`)
		testutil.AssertJSON(t, d.EmptySlots, `[]`)
	})
}

// TestListBySeries 剧详情里的季绑定：两种按创建顺序排在一起，各自只带自己那一种的字段。
func TestListBySeries(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Title: "某番剧", Items: []source.CollectionItem{entry("a", 1)}}},
			Videos:      testenv.FakeVideos("a"),
		}
		env := newSeasonEnv(t, pool, src, 1, 2)
		folder := env.folder([]string{"01", "02"}, map[int]int{0: 1, 1: 2})
		env.create()

		views, err := env.svc.ListBySeries(t.Context(), 1)
		if err != nil {
			t.Fatalf("ListBySeries: %v", err)
		}
		if len(views[1]) != 2 || views[1][0].ID != folder {
			t.Fatalf("第 1 季的季绑定 = %+v", views[1])
		}
		common := []string{"bindingCount", "createdAt", "defaultOffset", "episodePatterns", "id", "kind", "mappingFrom", "mappingTo", "overrides", "seasonId", "title"}
		for i, want := range []struct {
			kind, title string
			bindings    int32
			fields      []string
		}{
			{"folder", "星海旅人", 2, []string{"entryCount"}},
			{"collection", "某番剧", 1, []string{
				"adapter", "failedItemCount", "finished", "follow", "lastCheckedAt", "lastError", "link", "numberedByRule", "pendingItemCount", "refetching", "running", "sourceLabel", "sourceUrl", "status",
			}},
		} {
			v := views[1][i]
			if v.Kind != want.kind || v.Title != want.title || v.BindingCount != want.bindings {
				t.Errorf("第 %d 个季绑定 = %+v", i+1, v)
			}
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			var m map[string]json.RawMessage
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatal(err)
			}
			assertStrings(t, want.kind+"的字段", slices.Sorted(maps.Keys(m)), slices.Sorted(slices.Values(append(want.fields, common...))))
		}
		if views[1][0].EntryCount != 2 {
			t.Errorf("entryCount = %d, want 2", views[1][0].EntryCount)
		}
	})
}

// TestSetFollow 开关追更只用于合集的季绑定：文件夹的为 400，不存在为 404；关掉不补建，打开时随即补建一次。
func TestSetFollow(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{Collections: map[string]source.Collection{"s": {}}}
		env := newSeasonEnv(t, pool, src, 1)
		id := env.create().ID
		folder := env.folder([]string{"01"}, nil)
		lists := src.ListCount()

		env.setFollow(id, false)
		synctest.Wait()
		if d := env.get(id); d.Follow || src.ListCount() != lists {
			t.Errorf("关掉追更之后 follow = %v、列出了 %d 次", d.Follow, src.ListCount()-lists)
		}
		env.setFollow(id, true)
		synctest.Wait()
		if d := env.get(id); !d.Follow || src.ListCount() != lists+1 {
			t.Errorf("打开追更之后 follow = %v、列出了 %d 次，want 补建一次", d.Follow, src.ListCount()-lists)
		}

		_, err := env.svc.SetFollow(t.Context(), folder, true)
		testutil.AssertAppError(t, err, http.StatusBadRequest, "这不是合集的季绑定")
		_, err = env.svc.SetFollow(t.Context(), 9, true)
		testutil.AssertAppError(t, err, http.StatusNotFound, "季绑定不存在")
	})
}

// TestDeleteSeasonBinding 删除季绑定：它建出的绑定（连同弹幕）、合集的条目表、文件夹的条目和条目的文件一起删掉；
// 手动建的绑定、别的季绑定建出的绑定不受影响。
func TestDeleteSeasonBinding(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1), entry("b", 2)}}},
			Videos:      testenv.FakeVideos("a", "b"),
		}
		env := newSeasonEnv(t, pool, src, 1, 2)
		env.bindManually(1, "m")
		if _, err := env.bindingSvc.CreateFromFiles(t.Context(), 1, []danmakufile.File{testenv.Snapshot1("手动上传.xml")}); err != nil {
			t.Fatal(err)
		}
		collection := env.create().ID
		folder := env.folder([]string{"01", "02"}, map[int]int{0: 1, 1: 2})

		if err := env.svc.Delete(t.Context(), folder); err != nil {
			t.Fatalf("Delete(folder): %v", err)
		}
		assertStrings(t, "删掉文件夹的季绑定之后的绑定", env.bindings(), []string{"1 m -", "1 手动上传 -", "1 a 1", "2 b 1"})
		if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM season_binding_folder_entries`); n != 0 {
			t.Errorf("season_binding_folder_entries 还有 %d 行", n)
		}
		// 仅剩手动上传的文件绑定那 1 个 file_set 和 1 份文件
		if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM file_sets`); n != 1 {
			t.Errorf("file_sets = %d, want 1", n)
		}
		if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM file_set_files`); n != 1 {
			t.Errorf("file_set_files = %d, want 1", n)
		}

		if err := env.svc.Delete(t.Context(), collection); err != nil {
			t.Fatalf("Delete(collection): %v", err)
		}
		assertStrings(t, "删掉合集的季绑定之后的绑定", env.bindings(), []string{"1 m -", "1 手动上传 -"})
		for _, table := range []string{"season_bindings", "season_binding_collections", "season_binding_collection_items"} {
			if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM `+table); n != 0 {
				t.Errorf("%s 还有 %d 行", table, n)
			}
		}
		if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM danmaku d JOIN bindings b ON b.id = d.binding_id`); n != dbtest.QueryInt(t, pool, `SELECT count(*) FROM danmaku`) {
			t.Error("留下了不属于任何绑定的弹幕")
		}
		testutil.AssertAppError(t, env.svc.Delete(t.Context(), collection), http.StatusNotFound, "季绑定不存在")
	})
}

// TestDeleteSeasonBindingDuringBackfill 补建停在拉取上时删除季绑定：补建随即结束，之前建出的绑定一起删掉，正在建的不会漏下。
func TestDeleteSeasonBindingDuringBackfill(t *testing.T) {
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
		<-src.Started // b：a 已经写入

		if err := env.svc.Delete(t.Context(), d.ID); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		src.Release <- struct{}{}
		synctest.Wait()

		assertStrings(t, "绑定", env.bindings(), nil)
		assertStrings(t, "拉取", src.FetchedNames(), []string{"a", "b"})
	})
}

// TestDeleteSeasonBindingDuringDeleteSeason 删季已持结构排他锁并停在级联删除行锁上时删除季绑定：
// 删除季绑定在结构排他锁上排在删季之后，不死锁；删季做完后季绑定已不存在。
func TestDeleteSeasonBindingDuringDeleteSeason(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1)}}}, Videos: testenv.FakeVideos("a")}
		env := newSeasonEnv(t, pool, src, 1, 2)
		env.bindManually(2, "m")
		id := env.create().ID

		// 第 2 集上手动建的绑定被另一个事务锁住，删季持结构排他锁后停在级联删除该绑定上
		release := env.holdRowLock(`SELECT b.id FROM bindings b JOIN binding_remotes br ON br.binding_id = b.id WHERE br.ref->>'name' = 'm' FOR UPDATE`)
		deletedSeason := goDo(func() error { return env.catalogSvc.DeleteSeason(t.Context(), 1) })
		env.waitLockWaiters(1)
		deletedBinding := goDo(func() error { return env.svc.Delete(t.Context(), id) })
		env.waitLockWaiters(2)
		release()

		if err := <-deletedSeason; err != nil {
			t.Fatalf("删季: %v", err)
		}
		testutil.AssertAppError(t, <-deletedBinding, http.StatusNotFound, "季绑定不存在")
		assertStrings(t, "绑定", env.bindings(), nil)
	})
}

// TestDeleteSeasonBindingDuringRefetchReplace 删除季绑定（级联删 bindings → danmaku）与槽位绑定的
// 清空后重新拉取（删 danmaku → 改 bindings）交错执行：Refetch 已在事务内删改完 danmaku 并停在 bindings 行锁时，
// Delete 在结构排他锁上排队，经由结构读写咨询锁隔离，不死锁且无残留数据。
func TestDeleteSeasonBindingDuringRefetchReplace(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1)}}},
			Videos:      testenv.FakeVideos("a"),
		}
		env := newSeasonEnv(t, pool, src, 1)
		sb := env.create()
		slotBindingID := dbtest.QueryInt(t, pool, `SELECT id FROM bindings WHERE season_binding_id = $1`, sb.ID)

		// 锁住槽位绑定的物理行，使真实 Refetch(replace=true) 持结构共享锁完成 DeleteDanmaku/InsertDanmaku 后停在更新 bindings 上
		release := env.holdRowLock(`SELECT id FROM bindings WHERE id = $1 FOR UPDATE`, slotBindingID)
		refetched := goDo(func() error {
			_, _, err := env.bindingSvc.Refetch(t.Context(), slotBindingID, true)
			return err
		})
		env.waitLockWaiters(1)
		deleted := goDo(func() error {
			return env.svc.Delete(t.Context(), sb.ID)
		})
		env.waitLockWaiters(2)
		release()

		if err := <-refetched; err != nil {
			t.Fatalf("Refetch: %v", err)
		}
		if err := <-deleted; err != nil {
			t.Fatalf("Delete season binding: %v", err)
		}
		assertStrings(t, "绑定", env.bindings(), nil)
	})
}

// TestSameSeasonBindingConcurrentWrites 同一个季绑定上的并发写入（保存文件夹表单与批量改偏移）
// 经季绑定咨询锁有序串行，不死锁且保持全部持久化不变量。
func TestSameSeasonBindingConcurrentWrites(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		env := newSeasonEnv(t, pool, &testenv.FakeCollector{}, 1, 2)
		d, err := env.svc.CreateFolder(t.Context(), 1, []danmakufile.File{
			testenv.Snapshot1("星海旅人/01.xml"),
		}, service.FolderForm{Mapping: seasonbinding.Mapping{From: 1, To: 1}, Rule: seasonbinding.DefaultEpisodeRule()})
		if err != nil {
			t.Fatal(err)
		}

		// 锁住季绑定行，使先进入的 UpdateOffset 持结构共享锁与季绑定锁并停在更新 season_bindings 上，再并发触发 SaveFolder
		release := env.holdRowLock(`SELECT id FROM season_bindings WHERE id = $1 FOR UPDATE`, d.ID)
		offsetDone := goDo(func() error {
			_, err := env.svc.UpdateOffset(t.Context(), d.ID, service.OffsetUpdate{
				Mode:          service.OffsetModeSet,
				ValueMs:       2000,
				UpdateDefault: true,
				ApplyToSlots:  true,
			})
			return err
		})
		env.waitLockWaiters(1)
		saveDone := goDo(func() error {
			_, err := env.svc.SaveFolder(t.Context(), d.ID, []danmakufile.File{
				testenv.Snapshot1("星海旅人/01.xml"),
				testenv.Snapshot2("星海旅人/02.xml"),
			}, service.FolderForm{Mapping: seasonbinding.Mapping{From: 1, To: 1}, Rule: seasonbinding.DefaultEpisodeRule()})
			return err
		})
		env.waitLockWaiters(2)
		release()

		if err := <-offsetDone; err != nil {
			t.Fatalf("UpdateOffset: %v", err)
		}
		if err := <-saveDone; err != nil {
			t.Fatalf("SaveFolder: %v", err)
		}
		if got := env.get(d.ID).DefaultOffset; got != 2 {
			t.Errorf("defaultOffset = %v, want 2", got)
		}
		assertStrings(t, "绑定", env.bindings(), []string{"1 01 1", "2 02 1"})
	})
}

// TestSeasonBindingOutOfRangeIDReturns404 极端大 ID（如 math.MaxInt64）在删除与改偏移时返回 404，而非 500。
func TestSeasonBindingOutOfRangeIDReturns404(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		env := newSeasonEnv(t, pool, &testenv.FakeCollector{}, 1)

		testutil.AssertAppError(t, env.svc.Delete(t.Context(), math.MaxInt64), http.StatusNotFound, "季绑定不存在")
		_, err := env.svc.UpdateOffset(t.Context(), math.MaxInt64, service.OffsetUpdate{
			Mode:          service.OffsetModeSet,
			ValueMs:       1000,
			UpdateDefault: true,
		})
		testutil.AssertAppError(t, err, http.StatusNotFound, "季绑定不存在")
	})
}

// TestUpdateOffsetDeltaConcurrentCheckViolation 批量叠加槽位偏移时，若并发的单集改偏移把槽位推到边界，
// 写库阶段由数据库 CHECK 约束（23514）原子拦截并映射为 400，且整个事务回滚（默认偏移不变）。
func TestUpdateOffsetDeltaConcurrentCheckViolation(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1)}}},
			Videos:      testenv.FakeVideos("a"),
		}
		env := newSeasonEnv(t, pool, src, 1)
		sb := env.create()
		slotBindingID := dbtest.QueryInt(t, pool, `SELECT id FROM bindings WHERE season_binding_id = $1`, sb.ID)

		// 并发事务把该槽位偏移改到正上限但尚未提交：UpdateOffset 在 UPDATE 处等待该行锁，提交后由 CHECK 约束拦截
		tx := dbtest.BeginTx(t, pool)
		if _, err := tx.Exec(t.Context(), `UPDATE bindings SET offset_ms = $1 WHERE id = $2`, danmaku.MaxOffsetMs, slotBindingID); err != nil {
			t.Fatal(err)
		}

		updated := goDo(func() error {
			_, err := env.svc.UpdateOffset(t.Context(), sb.ID, service.OffsetUpdate{
				Mode:          service.OffsetModeDelta,
				ValueMs:       1000,
				UpdateDefault: true,
				ApplyToSlots:  true,
			})
			return err
		})
		env.waitLockWaiters(1)
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}

		testutil.AssertAppError(t, <-updated, http.StatusBadRequest, "批量叠加后部分绑定的偏移超出正负一天范围，未做修改")
		if got := env.get(sb.ID).DefaultOffset; got != 0 {
			t.Errorf("defaultOffset = %v, want 0（越界时整个事务应回滚）", got)
		}
	})
}

// TestDifferentSeasonBindingsDoNotBlockEachOther 不同季绑定的日常写入（共享结构锁 + 各自季绑定对象锁）互不阻塞：
// 当 sb1 的真实 UpdateOffset 停在更新自身行时，sb2 的 UpdateOffset 仍能立即完成。
func TestDifferentSeasonBindingsDoNotBlockEachOther(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{
				"s1": {Items: []source.CollectionItem{entry("a", 1)}},
				"s2": {Items: []source.CollectionItem{entry("b", 1)}},
			},
			Videos: testenv.FakeVideos("a", "b"),
		}
		env := newSeasonEnv(t, pool, src, 1)
		sb1 := env.createWith(collectionForm("list/s1"))
		sb2 := env.createWith(collectionForm("list/s2"))

		release := env.holdRowLock(`SELECT id FROM season_bindings WHERE id = $1 FOR UPDATE`, sb1.ID)
		done1 := goDo(func() error {
			_, err := env.svc.UpdateOffset(t.Context(), sb1.ID, service.OffsetUpdate{
				Mode:          service.OffsetModeSet,
				ValueMs:       3000,
				UpdateDefault: true,
				ApplyToSlots:  true,
			})
			return err
		})
		env.waitLockWaiters(1)

		got, err := env.svc.UpdateOffset(t.Context(), sb2.ID, service.OffsetUpdate{
			Mode:          service.OffsetModeSet,
			ValueMs:       5000,
			UpdateDefault: true,
			ApplyToSlots:  true,
		})
		if err != nil {
			t.Fatalf("UpdateOffset(sb2) blocked or failed: %v", err)
		}
		if got.DefaultOffset != 5 {
			t.Errorf("defaultOffset = %v, want 5", got.DefaultOffset)
		}

		release()
		if err := <-done1; err != nil {
			t.Fatalf("UpdateOffset(sb1): %v", err)
		}
	})
}
