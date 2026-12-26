package service_test

import (
	"net/http"
	"testing"
	"testing/synctest"

	"github.com/kzw200015/gokit/database/dbtest"

	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/gokit/testutil"

	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding/service"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// TestCreateCollection 创建后在后台补建：对得上、目录里有的集建出绑定，季绑定 ID 指向它；
// 集上已有同一个弹幕源的手动绑定时跳过、不拉取；集上有别的绑定时照建。
func TestCreateCollection(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Title: "某番剧", Items: []source.CollectionItem{
				entry("z", 0), entry("a", 1), entry("b", 2), entry("c", 3), entry("e", 5),
			}}},
			Videos: testenv.FakeVideos("z", "a", "b", "c", "e", "other"),
		}
		env := newSeasonEnv(t, pool, src, 1, 2, 3, 4)
		env.bindManually(2, "b")
		env.bindManually(3, "other")

		env.create()

		assertStrings(t, "绑定", env.bindings(), []string{"1 a 1", "2 b -", "3 other -", "3 c 1"})
		assertStrings(t, "拉取", src.FetchedNames(), []string{"a", "c"})
	})
}

func TestCreateCollectionFailed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		seasonID    int64
		link, kind  string
		listErr     error
		wantStatus  int
		wantMessage string
	}{
		{name: "季不存在", seasonID: 9, link: "list/s", wantStatus: http.StatusNotFound, wantMessage: "季不存在"},
		{name: "无法识别的链接", seasonID: 1, link: "bad", wantStatus: http.StatusBadRequest, wantMessage: "无法识别的链接"},
		{name: "多个候选而没给种类", seasonID: 1, link: "both/s", wantStatus: http.StatusBadRequest, wantMessage: "链接对应多个合集，请选择一个"},
		{name: "种类不在候选里", seasonID: 1, link: "list/s", kind: "pages", wantStatus: http.StatusBadRequest, wantMessage: "链接里没有这种合集，请重新预览"},
		{name: "合集不存在", seasonID: 1, link: "list/gone", wantStatus: http.StatusUnprocessableEntity, wantMessage: "合集不存在或已删除"},
		{
			name: "上游故障", seasonID: 1, link: "list/s", listErr: &source.Error{Kind: source.Upstream, Message: "B 站接口异常"},
			wantStatus: http.StatusBadGateway, wantMessage: "B 站接口异常",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
				src := &testenv.FakeCollector{Collections: map[string]source.Collection{"s": {Title: "合集"}}, ListErr: tt.listErr}
				env := newSeasonEnv(t, pool, src, 1)

				f := collectionForm(tt.link)
				f.CollectionKind = tt.kind
				_, err := env.svc.CreateCollection(t.Context(), tt.seasonID, f)

				testutil.AssertAppError(t, err, tt.wantStatus, tt.wantMessage)
				if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM season_bindings`); n != 0 {
					t.Errorf("写入了 %d 个季绑定", n)
				}
			})
		})
	}
}

// TestCreateCollectionSameCollectionTwice 同一季可以多次绑定同一个合集（ADR 0011）：合集里装着两个来源季、
// 本地合成一季时，每个来源季一个季绑定，各用自己的集号规则和集号对应，建出的槽位互不重叠；
// 规则与已有的季绑定重叠时，重叠的条目按已有同源绑定跳过，不会在一集上建出两个同源的绑定。
func TestCreateCollectionSameCollectionTwice(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Title: "合集 s", NumberedByRule: true, Items: []source.CollectionItem{
				labeled("a1", "第一季01"), labeled("a2", "第一季02"), labeled("b1", "第二季01"), labeled("b2", "第二季02"),
			}}},
			Videos: testenv.FakeVideos("a1", "a2", "b1", "b2"),
		}
		env := newSeasonEnv(t, pool, src, 1, 2, 3, 4)
		first := collectionForm("list/s")
		first.Rule = parseRule(t, `第一季(\d+)`)
		second := collectionForm("list/s")
		second.Rule = parseRule(t, `第二季(\d+)`)
		second.Mapping = seasonbinding.Mapping{From: 1, To: 3}

		env.createWith(first)
		b := env.createWith(second).ID
		want := []string{"1 a1 1", "2 a2 1", "3 b1 2", "4 b2 2"}

		assertStrings(t, "绑定", env.bindings(), want)
		assertStrings(t, "第二季的季绑定的条目", states(env.get(b)), []string{
			"第一季01 unmatched - 不符合集号规则", "第一季02 unmatched - 不符合集号规则", "第二季01 keep 3", "第二季02 keep 4",
		})

		overlap := env.createWith(first).ID
		assertStrings(t, "规则重叠之后的绑定", env.bindings(), want)
		assertStrings(t, "规则重叠的季绑定的条目", states(env.get(overlap)), []string{
			"第一季01 alreadyBound 1", "第一季02 alreadyBound 2", "第二季01 unmatched - 不符合集号规则", "第二季02 unmatched - 不符合集号规则",
		})
	})
}

// TestCreateCollectionChoosesKind 链接对应多个候选时按 collectionKind 选：both/t 选 list，存的是 list 的合集。
func TestCreateCollectionChoosesKind(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{Collections: map[string]source.Collection{"t": {Title: "合集 t"}}}
		env := newSeasonEnv(t, pool, src)

		f := collectionForm("both/t")
		f.CollectionKind = "list"
		d := env.createWith(f)

		if d.Link == nil || *d.Link != "both/t" || d.SourceLabel != "假合集 t" {
			t.Errorf("创建之后 link = %v、sourceLabel = %q, want both/t、假合集 t", d.Link, d.SourceLabel)
		}
	})
}

// TestCreateCollectionSeasonDeleted 列出合集期间这一季被删除：404"这一季已被删除"，什么都不写。
func TestCreateCollectionSeasonDeleted(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{Collections: map[string]source.Collection{"s": {Title: "合集"}}}
		env := newSeasonEnv(t, pool, src, 1)
		src.ListStarted, src.ListRelease = make(chan struct{}), make(chan struct{})

		errc := make(chan error, 1)
		go func() {
			_, err := env.svc.CreateCollection(t.Context(), 1, collectionForm("list/s"))
			errc <- err
		}()
		<-src.ListStarted
		env.exec(`DELETE FROM seasons WHERE id = 1`)
		close(src.ListRelease)

		testutil.AssertAppError(t, <-errc, http.StatusNotFound, "这一季已被删除")
		if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM season_bindings`); n != 0 {
			t.Errorf("写入了 %d 个季绑定", n)
		}
	})
}

// candidateStates 预览的一组里的条目，写法同 states。
func candidateStates(c service.Candidate) []string {
	return states(service.Detail{Items: c.Items})
}

// TestPreviewNewCollection 新建的预览：每个候选各一组，按请求里的集号规则、集号对应派生；集上已有同一个弹幕源的手动绑定为"已有同源绑定"。
// 不写库，季不存在为 404。
func TestPreviewNewCollection(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{Collections: map[string]source.Collection{"s": {Title: "某番剧", Finished: true, Items: []source.CollectionItem{
			entry("z", 0), entry("a", 1), entry("b", 2), odd("sp", "集号「SP」不是整数"), entry("e", 5),
		}}}}
		env := newSeasonEnv(t, pool, src, 1, 2, 3)
		env.bindManually(2, "b")

		p, err := env.svc.PreviewNewCollection(t.Context(), 1, collectionForm("both/s"))
		if err != nil {
			t.Fatal(err)
		}

		if len(p.Candidates) != 2 {
			t.Fatalf("候选 %d 个，want 2", len(p.Candidates))
		}
		for i, want := range []struct{ kind, label string }{{"pages", "假多 P s"}, {"list", "假合集 s"}} {
			c := p.Candidates[i]
			if *c.CollectionKind != want.kind || *c.SourceLabel != want.label || c.Title != "某番剧" || !c.Finished || c.Current {
				t.Errorf("候选 %d = %s %s %q finished=%v current=%v", i, *c.CollectionKind, *c.SourceLabel, c.Title, c.Finished, c.Current)
			}
			assertStrings(t, "条目", candidateStates(c), []string{
				"z beforeStart -", "a create 1", "b alreadyBound 2", "sp unmatched - 集号「SP」不是整数", "e noEpisode 5",
			})
			if want := (service.Summary{Create: 1}); c.Summary != want {
				t.Errorf("汇总 = %+v, want %+v", c.Summary, want)
			}
		}
		if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM season_bindings`); n != 0 {
			t.Errorf("写入了 %d 个季绑定", n)
		}

		_, err = env.svc.PreviewNewCollection(t.Context(), 9, collectionForm("list/s"))
		testutil.AssertAppError(t, err, http.StatusNotFound, "季不存在")
	})
}

// removedSlots 预览的一组里保存后删除的槽位，写法同 emptySlots。
func removedSlots(c service.Candidate) []string {
	return emptySlots(service.Detail{EmptySlots: c.Removed})
}

// TestPreviewCollectionEdit 编辑的预览：按这次列出的结果与季绑定的槽位比较，标出保存的候选；
// 槽位里是别的弹幕源的为替换，没有条目对到的槽位列为保存后删除。不写库。季绑定不存在为 404，文件夹的为 400。
func TestPreviewCollectionEdit(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Title: "某番剧", Items: []source.CollectionItem{entry("a", 1), entry("b", 2), entry("c", 3)}}},
			Videos:      testenv.FakeVideos("a", "b", "c", "x"),
		}
		env := newSeasonEnv(t, pool, src, 1, 2, 3)
		id := env.create().ID
		folder := env.folder([]string{"01"}, nil)
		src.Collections["s"] = source.Collection{Title: "某番剧", Items: []source.CollectionItem{entry("a", 1), entry("x", 2)}}

		p, err := env.svc.PreviewCollectionEdit(t.Context(), id, collectionForm("both/s"))
		if err != nil {
			t.Fatal(err)
		}

		if len(p.Candidates) != 2 || p.Candidates[0].Current || !p.Candidates[1].Current {
			t.Fatalf("候选 = %+v，want 第二个（list）是保存的", p.Candidates)
		}
		c := p.Candidates[1]
		assertStrings(t, "条目", candidateStates(c), []string{"a keep 1", "x replace 2 替换 弹幕源 b"})
		assertStrings(t, "保存后删除", removedSlots(c), []string{"3 弹幕源 c"})
		if want := (service.Summary{Replace: 1, Remove: 1, Keep: 1}); c.Summary != want {
			t.Errorf("汇总 = %+v, want %+v", c.Summary, want)
		}
		assertStrings(t, "绑定", env.bindings(), []string{"1 a 1", "2 b 1", "3 c 1"})

		_, err = env.svc.PreviewCollectionEdit(t.Context(), 99, collectionForm("list/s"))
		testutil.AssertAppError(t, err, http.StatusNotFound, "季绑定不存在")
		_, err = env.svc.PreviewCollectionEdit(t.Context(), folder, collectionForm("list/s"))
		testutil.AssertAppError(t, err, http.StatusBadRequest, "这不是合集的季绑定")
	})
}

// bindingIDs 季绑定 id 建出的绑定："集号 绑定 ID"，按集号排序。
func (e *seasonEnv) bindingIDs(id int64) []string {
	e.t.Helper()
	rows, err := e.pool.Query(e.t.Context(), `
		SELECT format('%s %s', e.number, b.id)
		FROM bindings b
		JOIN episodes e ON e.id = b.episode_id
		WHERE b.season_binding_id = $1
		ORDER BY e.number`, id)
	if err != nil {
		e.t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		e.t.Fatal(err)
	}
	return got
}

// TestSaveCollection 保存表单：以这次列出的结果为准（不和预览核对），事务里删掉没有条目的槽位，保留的绑定不动；
// 替换和新建交给随后的后台补建。没改表单也照样保存。
func TestSaveCollection(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Title: "某番剧", Items: []source.CollectionItem{entry("a", 1), entry("b", 2), entry("c", 3)}}},
			Videos:      testenv.FakeVideos("a", "b", "c", "x"),
		}
		env := newSeasonEnv(t, pool, src, 1, 2, 3)
		id := env.create().ID
		before := env.bindingIDs(id)
		p, err := env.svc.PreviewCollectionEdit(t.Context(), id, collectionForm("list/s"))
		if err != nil {
			t.Fatal(err)
		}
		assertStrings(t, "预览里保存后删除的", removedSlots(p.Candidates[0]), nil)

		// 预览之后合集又变了：保存以这次列出的为准
		src.Collections["s"] = source.Collection{Title: "某番剧（新）", Items: []source.CollectionItem{entry("a", 1), entry("x", 2)}}
		src.Gate()
		d, err := env.svc.SaveCollection(t.Context(), id, collectionForm("list/s"))
		if err != nil {
			t.Fatal(err)
		}

		if d.Title != "某番剧（新）" {
			t.Errorf("title = %q", d.Title)
		}
		assertStrings(t, "保存之后、补建之前的绑定", env.bindings(), []string{"1 a 1", "2 b 1"})
		assertStrings(t, "保存返回的条目", states(d), []string{"a keep 1", "x replace 2 替换 弹幕源 b"})
		assertStrings(t, "没有条目的槽位", emptySlots(d), nil)
		<-src.Started
		src.Release <- struct{}{}
		synctest.Wait()

		assertStrings(t, "补建之后的绑定", env.bindings(), []string{"1 a 1", "2 x 1"})
		if got := env.bindingIDs(id); got[0] != before[0] {
			t.Errorf("保留的绑定 = %s, want %s：不动", got[0], before[0])
		}
	})
}

// TestSaveCollectionSwitch 换成另一个合集：条目表换成新合集的，上次检查时间清掉，弹幕源相同的槽位保留，
// 其余没有条目的槽位删掉；改过的集号对应、集号规则一起保存。
func TestSaveCollectionSwitch(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{
				"s": {Title: "合集 s", Items: []source.CollectionItem{entry("a", 1), entry("b", 2)}},
				"t": {Title: "合集 t", Items: []source.CollectionItem{entry("b", 1), entry("y", 2)}},
			},
			Videos: testenv.FakeVideos("a", "b", "y"),
		}
		env := newSeasonEnv(t, pool, src, 1, 2, 3)
		id := env.create().ID
		before := env.bindingIDs(id)

		f := collectionForm("both/t")
		f.CollectionKind = "list"
		f.Mapping = seasonbinding.Mapping{From: 1, To: 2}
		f.Rule = parseRule(t, `(\d+)`)
		src.Gate()
		d, err := env.svc.SaveCollection(t.Context(), id, f)
		if err != nil {
			t.Fatal(err)
		}

		if d.Link == nil || *d.Link != "both/t" || d.Title != "合集 t" || d.SourceLabel != "假合集 t" || d.LastCheckedAt != nil ||
			d.MappingFrom != 1 || d.MappingTo != 2 || len(d.EpisodePatterns) != 1 {
			t.Errorf("保存之后 = %+v %+v", d.View, d.CollectionView)
		}
		assertStrings(t, "条目", states(d), []string{"b keep 2", "y create 3"})
		assertStrings(t, "保存之后的绑定", env.bindings(), []string{"2 b 1"})
		if got := env.bindingIDs(id); got[0] != before[1] {
			t.Errorf("弹幕源相同的槽位 = %s, want %s", got[0], before[1])
		}
		<-src.Started
		src.Release <- struct{}{}
		synctest.Wait()

		assertStrings(t, "补建之后的绑定", env.bindings(), []string{"2 b 1", "3 y 1"})
		if d := env.get(id); d.LastCheckedAt == nil {
			t.Error("补建之后应写上次检查时间")
		}
	})
}

// TestSaveCollectionFailed 补建中保存为 409，什么都不改；不存在为 404，文件夹的季绑定为 400。
func TestSaveCollectionFailed(t *testing.T) {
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
		folder := env.folder([]string{"01"}, nil)

		src.Gate()
		tID := env.createAsync("list/t").ID
		<-src.Started
		_, err := env.svc.SaveCollection(t.Context(), tID, collectionForm("list/s"))
		testutil.AssertAppError(t, err, http.StatusConflict, "正在补建或保存，稍后再试")
		src.Release <- struct{}{}
		synctest.Wait()
		src.Started = nil
		if d := env.get(tID); d.Link == nil || *d.Link != "list/t" {
			t.Errorf("link = %v, want 不变", d.Link)
		}

		_, err = env.svc.SaveCollection(t.Context(), 99, collectionForm("list/s"))
		testutil.AssertAppError(t, err, http.StatusNotFound, "季绑定不存在")
		_, err = env.svc.SaveCollection(t.Context(), folder, collectionForm("list/s"))
		testutil.AssertAppError(t, err, http.StatusBadRequest, "这不是合集的季绑定")
	})
}

// TestSetFollowKeepsBindings 开关追更不删绑定：合集里去掉的条目，它的槽位在关掉、打开追更（随即补建）之后都留着。
func TestSetFollowKeepsBindings(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Items: []source.CollectionItem{entry("a", 1), entry("b", 2)}}},
			Videos:      testenv.FakeVideos("a", "b"),
		}
		env := newSeasonEnv(t, pool, src, 1, 2)
		id := env.create().ID
		src.Collections["s"] = source.Collection{Items: []source.CollectionItem{entry("a", 1)}}

		env.setFollow(id, false)
		env.setFollow(id, true)
		synctest.Wait()

		assertStrings(t, "绑定", env.bindings(), []string{"1 a 1", "2 b 1"})
		assertStrings(t, "没有条目的槽位", emptySlots(env.get(id)), []string{"2 弹幕源 b"})
	})
}

// TestCollectionNullableLinkAndSourceURL 合集季绑定视图与预览候选的 link / sourceUrl 可空：
// 无链接定位（adapter + workId）落库 link = NULL，DescribeCollection 返回空 URL 时 sourceUrl 输出 null。
func TestCollectionNullableLinkAndSourceURL(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		mainRef := testenv.FakeSearchCollectionRef("17617", "MAIN")
		col := source.Collection{Title: "无链合集", Items: []source.CollectionItem{entry("a", 1)}}
		src := &testenv.FakeSearcher{
			AdapterID:      "dandanplay",
			DisplayName:    "弹弹play",
			Auth:           &source.AuthStatus{Configured: true},
			SharedPrefixes: []string{"https://bgm.tv/subject/"},
			CollectionsByWork: map[string][]source.CollectionCandidate{
				"17617": {{Kind: "MAIN", Ref: mainRef}},
			},
			LinkCollections: map[string][]source.CollectionCandidate{
				"https://bgm.tv/subject/400602": {{Kind: "MAIN", Ref: mainRef}},
			},
			Collections: map[string]source.Collection{
				"17617:MAIN": col,
			},
			Videos: testenv.FakeVideos("a"),
		}
		env := newSeasonEnv(t, pool, src, 1)

		workForm := collectionForm("")
		workForm.Adapter = "dandanplay"
		workForm.WorkID = "17617"

		p, err := env.svc.PreviewNewCollection(t.Context(), 1, workForm)
		if err != nil {
			t.Fatalf("PreviewNewCollection: %v", err)
		}
		if p.Candidates[0].SourceURL != nil {
			t.Errorf("Candidate.SourceURL = %v, want nil", p.Candidates[0].SourceURL)
		}

		// CreateCollection 使用 adapter + workId，link 存为 NULL
		d := env.createWith(workForm)
		if d.Link != nil || d.SourceURL != nil {
			t.Errorf(`CreateCollection(workId) link=%v sourceUrl=%v, want nil, nil`, d.Link, d.SourceURL)
		}

		// SaveCollection 从无链接切到带链接，再切回无链接（通过 workId）
		linkForm := collectionForm("https://bgm.tv/subject/400602")
		linkForm.Adapter = "dandanplay"
		if _, err := env.svc.SaveCollection(t.Context(), d.ID, linkForm); err != nil {
			t.Fatalf("SaveCollection(link): %v", err)
		}
		synctest.Wait()
		if got := env.get(d.ID); got.Link == nil || *got.Link != "https://bgm.tv/subject/400602" {
			t.Fatalf("SaveCollection(link) link = %v, want https://bgm.tv/subject/400602", got.Link)
		}
		saved, err := env.svc.SaveCollection(t.Context(), d.ID, workForm)
		if err != nil {
			t.Fatalf("SaveCollection(workId): %v", err)
		}
		synctest.Wait()
		if saved.Link != nil || saved.SourceURL != nil {
			t.Errorf("SaveCollection(workId) link=%v sourceUrl=%v, want nil, nil", saved.Link, saved.SourceURL)
		}

		bySeries, err := env.svc.ListBySeries(t.Context(), 1)
		if err != nil {
			t.Fatalf("ListBySeries: %v", err)
		}
		if v := bySeries[1][0]; v.Link != nil || v.SourceURL != nil {
			t.Errorf("ListBySeries() link=%v sourceUrl=%v, want nil, nil", v.Link, v.SourceURL)
		}
	})
}

func TestCollectionDisambiguationAndCacheIsolation(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		const bgmLink = "https://bgm.tv/subject/400602"
		animekoRef := testenv.FakeSearchCollectionRef("sub400602", "MAIN")
		dandanRef := testenv.FakeSearchCollectionRef("17617", "MAIN")

		animeko := &testenv.FakeSearcher{
			AdapterID:      "animeko",
			DisplayName:    "Animeko",
			SharedPrefixes: []string{"https://bgm.tv/subject/"},
			LinkCollections: map[string][]source.CollectionCandidate{
				bgmLink: {{Kind: "MAIN", Ref: animekoRef}},
			},
			Collections: map[string]source.Collection{
				"sub400602:MAIN": {Title: "Animeko 芙莉莲", Items: []source.CollectionItem{entry("ani1", 1)}},
			},
			Videos: testenv.FakeVideos("ani1"),
		}
		dandan := &testenv.FakeSearcher{
			AdapterID:      "dandanplay",
			DisplayName:    "弹弹play",
			Auth:           &source.AuthStatus{Configured: true},
			SharedPrefixes: []string{"https://bgm.tv/subject/"},
			LinkCollections: map[string][]source.CollectionCandidate{
				bgmLink: {{Kind: "MAIN", Ref: dandanRef}},
			},
			Collections: map[string]source.Collection{
				"17617:MAIN": {Title: "弹弹play 芙莉莲", Items: []source.CollectionItem{entry("dd1", 1), entry("dd2", 2)}},
			},
			Videos: testenv.FakeVideos("dd1", "dd2"),
		}
		env := newSeasonEnvWithAdapters(t, pool, []source.Adapter{animeko, dandan}, 1, 2)

		// 1. 未指定 adapter 预览共享链接：返回候选适配器列表，candidates 为空数组，零上游请求
		ambig, err := env.svc.PreviewNewCollection(t.Context(), 1, collectionForm(bgmLink))
		if err != nil {
			t.Fatalf("PreviewNewCollection ambiguous: %v", err)
		}
		if len(ambig.Candidates) != 0 || ambig.Candidates == nil {
			t.Fatalf("ambiguous Candidates = %#v, want non-nil empty", ambig.Candidates)
		}
		if len(ambig.Adapters) != 2 || ambig.Adapters[0].ID != "animeko" || ambig.Adapters[1].ID != "dandanplay" {
			t.Fatalf("ambiguous Adapters = %+v", ambig.Adapters)
		}
		if animeko.ParseCount() != 0 || dandan.ParseCount() != 0 {
			t.Fatalf("ambiguous preview called upstream: animeko=%d dandan=%d", animeko.ParseCount(), dandan.ParseCount())
		}

		// 2. 未指定 adapter 创建返回 400
		_, err = env.svc.CreateCollection(t.Context(), 1, collectionForm(bgmLink))
		testutil.AssertAppError(t, err, http.StatusBadRequest, "该链接对应多个弹幕源，请先选择来源")

		// 3. 切源预览不串缓存
		fAni := collectionForm(bgmLink)
		fAni.Adapter = "animeko"
		pAni, err := env.svc.PreviewNewCollection(t.Context(), 1, fAni)
		if err != nil {
			t.Fatalf("PreviewNewCollection(animeko): %v", err)
		}
		if len(pAni.Candidates) != 1 || pAni.Candidates[0].Title != "Animeko 芙莉莲" {
			t.Fatalf("animeko preview = %+v", pAni)
		}

		fDD := collectionForm(bgmLink)
		fDD.Adapter = "dandanplay"
		pDD, err := env.svc.PreviewNewCollection(t.Context(), 1, fDD)
		if err != nil {
			t.Fatalf("PreviewNewCollection(dandanplay): %v", err)
		}
		if len(pDD.Candidates) != 1 || pDD.Candidates[0].Title != "弹弹play 芙莉莲" {
			t.Fatalf("dandanplay preview = %+v (cross-adapter cache leak?)", pDD)
		}

		// 4. 指定 dandanplay 创建成功并补建
		created := env.createWith(fDD)
		if created.Adapter != "dandanplay" || created.Link == nil || *created.Link != bgmLink {
			t.Fatalf("created = %+v", created)
		}
		assertStrings(t, "绑定", env.bindings(), []string{"1 dd1 1", "2 dd2 1"})

		// 5. 编辑未改链接且不传 adapter 时：默认使用本地已保存条目；Refresh 时默认沿用已保存 adapter 不触发歧义
		beforeParse := dandan.ParseCount()
		localPrev, err := env.svc.PreviewCollectionEdit(t.Context(), created.ID, collectionForm(bgmLink))
		if err != nil {
			t.Fatalf("PreviewCollectionEdit(local): %v", err)
		}
		if !localPrev.FromSavedItems || dandan.ParseCount() != beforeParse {
			t.Fatalf("expected local preview, got fromSaved=%v parseCount=%d->%d", localPrev.FromSavedItems, beforeParse, dandan.ParseCount())
		}

		refreshForm := collectionForm(bgmLink)
		refreshForm.Refresh = true
		refreshed, err := env.svc.PreviewCollectionEdit(t.Context(), created.ID, refreshForm)
		if err != nil {
			t.Fatalf("PreviewCollectionEdit(refresh same link no adapter): %v", err)
		}
		if refreshed.FromSavedItems || len(refreshed.Adapters) != 0 || refreshed.Candidates[0].Title != "弹弹play 芙莉莲" {
			t.Fatalf("refreshed = %+v", refreshed)
		}

		// 6. 编辑同链接切换到 animeko 时不命中本地预览也不串缓存
		switchPrev, err := env.svc.PreviewCollectionEdit(t.Context(), created.ID, fAni)
		if err != nil {
			t.Fatalf("PreviewCollectionEdit(switch adapter): %v", err)
		}
		if switchPrev.FromSavedItems || switchPrev.Candidates[0].Title != "Animeko 芙莉莲" {
			t.Fatalf("switchPrev = %+v", switchPrev)
		}

		// 7. 编辑保存同链接且未传 adapter 时默认沿用 dandanplay，不报歧义 400
		if _, err := env.svc.SaveCollection(t.Context(), created.ID, collectionForm(bgmLink)); err != nil {
			t.Fatalf("SaveCollection(same link no adapter): %v", err)
		}
		synctest.Wait()
	})
}

func TestLinklessCollectionLifecycle(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		ref1 := testenv.FakeSearchCollectionRef("17617", "MAIN")
		ref2 := testenv.FakeSearchCollectionRef("18000", "MAIN")
		dandan := &testenv.FakeSearcher{
			AdapterID:   "dandanplay",
			DisplayName: "弹弹play",
			Auth:        &source.AuthStatus{Configured: true},
			CollectionsByWork: map[string][]source.CollectionCandidate{
				"17617": {{Kind: "MAIN", Ref: ref1}},
				"18000": {{Kind: "MAIN", Ref: ref2}},
			},
			Collections: map[string]source.Collection{
				"17617:MAIN": {Title: "作品A", Items: []source.CollectionItem{entry("a1", 1), entry("a2", 2)}},
				"18000:MAIN": {Title: "作品B", Items: []source.CollectionItem{entry("b1", 1), entry("b2", 2)}},
			},
			Videos: testenv.FakeVideos("a1", "a2", "b1", "b2"),
		}
		env := newSeasonEnv(t, pool, dandan, 1, 2)

		// 1. 搜索作品预览两次，第二次命中 workId 预览缓存
		w1 := collectionForm("")
		w1.Adapter = "dandanplay"
		w1.WorkID = "17617"
		p1, err := env.svc.PreviewNewCollection(t.Context(), 1, w1)
		if err != nil || len(p1.Candidates) != 1 || p1.Candidates[0].Title != "作品A" {
			t.Fatalf("PreviewNewCollection(w1) = (%+v, %v)", p1, err)
		}
		parsesAfterFirst := dandan.ParseCount()
		if _, err := env.svc.PreviewNewCollection(t.Context(), 1, w1); err != nil {
			t.Fatalf("PreviewNewCollection(w1 cached): %v", err)
		}
		if dandan.ParseCount() != parsesAfterFirst {
			t.Errorf("expected work preview cache hit, parseCount %d -> %d", parsesAfterFirst, dandan.ParseCount())
		}

		// 2. 创建无链接季绑定并补建
		created := env.createWith(w1)
		if created.Link != nil || created.SourceURL != nil || created.Adapter != "dandanplay" {
			t.Fatalf("created = %+v", created)
		}
		assertStrings(t, "绑定", env.bindings(), []string{"1 a1 1", "2 a2 1"})

		// 3. 编辑保持当前无链接合集（link="" workId=""）：离线使用已保存条目
		listsBefore := dandan.ListCount()
		keepForm := collectionForm("")
		keepPrev, err := env.svc.PreviewCollectionEdit(t.Context(), created.ID, keepForm)
		if err != nil {
			t.Fatalf("PreviewCollectionEdit(keep linkless): %v", err)
		}
		if !keepPrev.FromSavedItems || dandan.ListCount() != listsBefore || keepPrev.Candidates[0].Title != "作品A" {
			t.Fatalf("keepPrev = %+v, listCount %d->%d", keepPrev, listsBefore, dandan.ListCount())
		}

		// 4. 点刷新：直接按已保存 adapter + ref 调 ListCollection 并写入 ref 缓存
		refreshKeep := collectionForm("")
		refreshKeep.Refresh = true
		refreshed, err := env.svc.PreviewCollectionEdit(t.Context(), created.ID, refreshKeep)
		if err != nil {
			t.Fatalf("PreviewCollectionEdit(refresh linkless): %v", err)
		}
		if refreshed.FromSavedItems || dandan.ListCount() != listsBefore+1 {
			t.Fatalf("refreshed = %+v, listCount %d->%d", refreshed, listsBefore, dandan.ListCount())
		}
		// 刷新后再改映射（不传 Refresh）命中 ref 缓存，零 ListCollection 调用
		shiftKeep := collectionForm("")
		shiftKeep.Mapping = seasonbinding.Mapping{From: 1, To: 2}
		cachedAfterRefresh, err := env.svc.PreviewCollectionEdit(t.Context(), created.ID, shiftKeep)
		if err != nil {
			t.Fatalf("PreviewCollectionEdit(cached after refresh): %v", err)
		}
		if cachedAfterRefresh.FromSavedItems || dandan.ListCount() != listsBefore+1 {
			t.Fatalf("expected ref cache hit, got fromSaved=%v listCount=%d", cachedAfterRefresh.FromSavedItems, dandan.ListCount())
		}

		// 5. 保存保持当前无链接合集（调整映射，删空槽位并补建）
		savedKeep, err := env.svc.SaveCollection(t.Context(), created.ID, shiftKeep)
		if err != nil {
			t.Fatalf("SaveCollection(keep linkless): %v", err)
		}
		synctest.Wait()
		if savedKeep.Link != nil {
			t.Fatalf("savedKeep.Link = %v, want nil", savedKeep.Link)
		}
		assertStrings(t, "移位后绑定", env.bindings(), []string{"2 a1 1"})

		// 6. 编辑更换为作品B 并保存
		w2 := collectionForm("")
		w2.Adapter = "dandanplay"
		w2.WorkID = "18000"
		switchPrev, err := env.svc.PreviewCollectionEdit(t.Context(), created.ID, w2)
		if err != nil {
			t.Fatalf("PreviewCollectionEdit(switch work): %v", err)
		}
		if switchPrev.FromSavedItems || switchPrev.Candidates[0].Title != "作品B" {
			t.Fatalf("switchPrev = %+v", switchPrev)
		}
		savedW2, err := env.svc.SaveCollection(t.Context(), created.ID, w2)
		if err != nil {
			t.Fatalf("SaveCollection(switch work): %v", err)
		}
		synctest.Wait()
		if savedW2.Link != nil || savedW2.Title != "作品B" {
			t.Fatalf("savedW2 = %+v", savedW2)
		}
		assertStrings(t, "更换作品后绑定", env.bindings(), []string{"1 b1 1", "2 b2 1"})
	})
}

func TestPreviewDefaultSelected(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		mainRef := testenv.FakeSearchCollectionRef("w1", "main")
		spRef := testenv.FakeSearchCollectionRef("w1", "sp")
		dubRef := testenv.FakeSearchCollectionRef("w1", "dub")
		p1Ref := testenv.FakeSearchCollectionRef("bili", "multiPage")
		p2Ref := testenv.FakeSearchCollectionRef("bili", "ugcSeason")
		src := &testenv.FakeSearcher{
			AdapterID:   "multi",
			DisplayName: "多分组源",
			LinkCollections: map[string][]source.CollectionCandidate{
				"work/grouped": {
					{Kind: "main", Ref: mainRef, Group: source.CollectionGroupMain},
					{Kind: "sp", Ref: spRef, Group: source.CollectionGroupSpecial},
				},
				"ep/dub": {
					{Kind: "dub", Ref: dubRef, Group: source.CollectionGroupOther, Preferred: true},
					{Kind: "sp", Ref: spRef, Group: source.CollectionGroupSpecial},
				},
				"work/other-only": {
					{Kind: "dub", Ref: dubRef, Group: source.CollectionGroupOther},
					{Kind: "dub2", Ref: mainRef, Group: source.CollectionGroupOther},
				},
				"work/ungrouped": {
					{Kind: "multiPage", Ref: p1Ref},
					{Kind: "ugcSeason", Ref: p2Ref},
				},
			},
			Collections: map[string]source.Collection{
				"w1:main":        {Title: "本篇", Items: []source.CollectionItem{entry("m1", 1)}},
				"w1:sp":          {Title: "特别篇", Items: []source.CollectionItem{entry("s1", 1)}},
				"w1:dub":         {Title: "中文配音", Items: []source.CollectionItem{entry("d1", 1)}},
				"bili:multiPage": {Title: "多P", Items: []source.CollectionItem{entry("p1", 1)}},
				"bili:ugcSeason": {Title: "合集", Items: []source.CollectionItem{entry("u1", 1)}},
			},
			Videos: testenv.FakeVideos("m1", "s1", "d1", "p1", "u1"),
		}
		env := newSeasonEnv(t, pool, src, 1)

		// 追加第 0 季（season_id = 3）验证特别篇默认选中逻辑
		var specialSeasonID int64
		if err := pool.QueryRow(t.Context(), `INSERT INTO seasons (series_id, number) VALUES (1, 0) RETURNING id`).Scan(&specialSeasonID); err != nil {
			t.Fatal(err)
		}

		selectedKinds := func(p service.Preview) []string {
			var got []string
			for _, c := range p.Candidates {
				if c.DefaultSelected && c.CollectionKind != nil {
					got = append(got, *c.CollectionKind)
				}
			}
			return got
		}

		for _, tt := range []struct {
			name     string
			seasonID int64
			link     string
			want     []string
		}{
			{"第 0 季多分组默认选 Special", specialSeasonID, "work/grouped", []string{"sp"}},
			{"第 1 季复用预览缓存仍按本季号默认选 Main", 1, "work/grouped", []string{"main"}},
			{"单集 Preferred 压过第 0 季 Special 偏好", specialSeasonID, "ep/dub", []string{"dub"}},
			{"多分组无 Main/Special 兜底首位", 1, "work/other-only", []string{"dub"}},
			{"无分组多候选不自动选中", 1, "work/ungrouped", nil},
		} {
			p, err := env.svc.PreviewNewCollection(t.Context(), tt.seasonID, collectionForm(tt.link))
			if err != nil {
				t.Fatalf("%s: PreviewNewCollection error = %v", tt.name, err)
			}
			if diff := cmp.Diff(tt.want, selectedKinds(p)); diff != "" {
				t.Errorf("%s: defaultSelected (-want +got):\n%s", tt.name, diff)
			}
		}
		// 4 个不同链接共发 4 次解析：第 2 条复用第 1 条的 work/grouped 预览缓存
		if got := src.ParseCount(); got != 4 {
			t.Errorf("ParseCount = %d, want 4 (cross-season preview cache hit)", got)
		}

		// 编辑刷新预览时优先默认选中当前已保存候选（即使第 1 季保存了 Special）
		f := collectionForm("work/grouped")
		f.CollectionKind = "sp"
		created := env.createWith(f)
		rf := collectionForm("work/grouped")
		rf.Refresh = true
		editPrev, err := env.svc.PreviewCollectionEdit(t.Context(), created.ID, rf)
		if err != nil {
			t.Fatalf("PreviewCollectionEdit error = %v", err)
		}
		if diff := cmp.Diff([]string{"sp"}, selectedKinds(editPrev)); diff != "" {
			t.Errorf("edit refresh defaultSelected (-want +got):\n%s", diff)
		}
	})
}

func TestMovieSeasonBindingRejected(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Title: "合集 s", Items: []source.CollectionItem{entry("s1", 1)}}},
			Videos:      testenv.FakeVideos("s1"),
		}
		env := newSeasonEnv(t, pool, src, 1)

		var movieSeasonID int64
		err := pool.QueryRow(t.Context(), `
			WITH s AS (
				INSERT INTO series (type, title) VALUES ('movie', '长夜灯塔') RETURNING id
			), se AS (
				INSERT INTO seasons (series_id, number) SELECT id, 1 FROM s RETURNING id
			), ep AS (
				INSERT INTO episodes (season_id, number) SELECT id, 1 FROM se RETURNING season_id
			)
			SELECT season_id FROM ep`).Scan(&movieSeasonID)
		if err != nil {
			t.Fatal(err)
		}

		const wantMsg = "电影不支持季绑定，请在正片直接绑定"
		if _, err := env.svc.PreviewNewCollection(t.Context(), movieSeasonID, collectionForm("list/s")); err == nil {
			t.Fatalf("PreviewNewCollection(movie) = nil, want 400")
		} else {
			testutil.AssertAppError(t, err, http.StatusBadRequest, wantMsg)
		}
		if _, err := env.svc.CreateCollection(t.Context(), movieSeasonID, collectionForm("list/s")); err == nil {
			t.Fatalf("CreateCollection(movie) = nil, want 400")
		} else {
			testutil.AssertAppError(t, err, http.StatusBadRequest, wantMsg)
		}

		folderForm := service.FolderForm{Mapping: seasonbinding.Mapping{From: 1, To: 1}, Rule: seasonbinding.DefaultEpisodeRule()}
		picked := service.PickedFolder{Folder: "长夜灯塔", Entries: []service.EntryHashes{{Label: "1"}}}
		if _, err := env.svc.PreviewNewFolder(t.Context(), movieSeasonID, picked, folderForm); err == nil {
			t.Fatalf("PreviewNewFolder(movie) = nil, want 400")
		} else {
			testutil.AssertAppError(t, err, http.StatusBadRequest, wantMsg)
		}
		if _, err := env.svc.CreateFolder(t.Context(), movieSeasonID, []danmakufile.File{testenv.Snapshot1("长夜灯塔/1.xml")}, folderForm); err == nil {
			t.Fatalf("CreateFolder(movie) = nil, want 400")
		} else {
			testutil.AssertAppError(t, err, http.StatusBadRequest, wantMsg)
		}
		if src.ListCount() != 0 {
			t.Errorf("ListCount = %d, want 0 (movie rejected before calling source)", src.ListCount())
		}
		if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM season_bindings`); n != 0 {
			t.Errorf("season_bindings count = %d, want 0", n)
		}
	})
}
