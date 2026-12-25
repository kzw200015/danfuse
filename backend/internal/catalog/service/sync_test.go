package service_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/catalog"
	"github.com/kzw200015/danfuse/backend/internal/catalog/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/background"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	"github.com/kzw200015/danfuse/backend/internal/naming"
	"github.com/kzw200015/danfuse/backend/internal/settings"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestSyncTwiceKeepsIDs(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCatalog{Items: []catalog.Item{
			testenv.Item(testenv.TV("星海旅人", new(2019),
				testenv.Season(0, "Specials", testenv.Episode(1, "特别篇", 20)),
				testenv.Season(1, "第 1 季", testenv.Episode(1, "第1集", 1440), catalog.Episode{Number: 2}),
			)),
			testenv.Item(testenv.Movie("长夜灯塔", new(2020), 5400)),
		}}
		svc := testenv.StartSync(t, pool, src)

		first := testenv.SyncOnce(t, svc)
		if got, want := runCounts(first), "succeeded 2/2 新增剧 2 季 3 集 4"; got != want {
			t.Errorf("第一次同步：%s, want %s", got, want)
		}
		before := readCatalog(t, pool)
		want := []string{
			"tv|星海旅人|-|2019 / 0|Specials / 1|特别篇|20",
			"tv|星海旅人|-|2019 / 1|第 1 季 / 1|第1集|1440",
			"tv|星海旅人|-|2019 / 1|第 1 季 / 2|-|-", // 空标题、没有时长存为 null
			"movie|长夜灯塔|-|2020 / 1|- / 1|-|5400",
		}
		if got := texts(before); !slices.Equal(got, want) {
			t.Errorf("目录 = %q\nwant %q", got, want)
		}

		second := testenv.SyncOnce(t, svc)
		if got, want := runCounts(second), "succeeded 2/2 新增剧 0 季 0 集 0"; got != want {
			t.Errorf("第二次同步：%s, want %s", got, want)
		}
		if diff := cmp.Diff(before, readCatalog(t, pool), cmp.AllowUnexported(catalogRow{})); diff != "" {
			t.Errorf("重复同步后目录变了 (-before +after):\n%s", diff)
		}
	})
}

// TestSyncMatchesNaturalKeys 没有 TMDB ID 的剧按（类型、标题、年份）对应；有 TMDB ID 的见 TestSyncMatchesTMDBID。
func TestSyncMatchesNaturalKeys(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCatalog{}
		svc := testenv.StartSync(t, pool, src)

		starSea := testenv.TV("星海旅人", new(2019), testenv.Season(1, "第 1 季", testenv.Episode(1, "旧标题", 100)))
		starSea.OriginalTitle = "Star Sea"
		src.Items = []catalog.Item{testenv.Item(starSea), testenv.Item(testenv.TV("无年份", nil, testenv.Season(1, "", testenv.Episode(1, "第1集", 30))))}
		testenv.SyncOnce(t, svc)
		original := readCatalog(t, pool)

		// 键以外的字段用目录源的数据覆盖；年份都为空的同名同类型剧是同一部
		starSea = testenv.TV("星海旅人", new(2019), testenv.Season(1, "第一季", testenv.Episode(1, "新标题", 101)))
		starSea.OriginalTitle = "Star Sea 2"
		src.Items = []catalog.Item{testenv.Item(starSea), testenv.Item(testenv.TV("无年份", nil, testenv.Season(1, "", testenv.Episode(1, "改过的标题", 30))))}
		run := testenv.SyncOnce(t, svc)
		if got, want := runCounts(run), "succeeded 2/2 新增剧 0 季 0 集 0"; got != want {
			t.Errorf("覆盖字段：%s, want %s", got, want)
		}
		updated := readCatalog(t, pool)
		wantTexts := []string{
			"tv|星海旅人|Star Sea 2|2019 / 1|第一季 / 1|新标题|101",
			"tv|无年份|-|- / 1|- / 1|改过的标题|30",
		}
		if got := texts(updated); !slices.Equal(got, wantTexts) {
			t.Errorf("目录 = %q\nwant %q", got, wantTexts)
		}
		for i := range updated {
			if updated[i].ids != original[i].ids {
				t.Errorf("%s 的 ID 变了：%v → %v", updated[i].text, original[i].ids, updated[i].ids)
			}
		}

		// 年份或标题变化：新增一部剧，旧剧连同绑定保留。给旧剧的那一集（集 1）绑定一个弹幕源
		_, err := pool.Exec(t.Context(), `
			WITH ins AS (
				INSERT INTO bindings (episode_id, kind, title, danmaku_count, max_time_ms)
				VALUES (1, 'remote', 'a', 2, 1500)
				RETURNING id, episode_id, created_at
			)
			INSERT INTO binding_remotes (binding_id, episode_id, kind, adapter, ref, duration, last_fetched_at, fetch_attempted_at)
			SELECT id, episode_id, 'remote', 'fake', '{"name": "a"}', 101, created_at, created_at FROM ins;
			INSERT INTO danmaku (binding_id, platform, source_id, time_ms, mode, color, text)
			VALUES (1, '', '1', 0, 1, 0, '前排'), (1, '', '2', 1500, 1, 0, '来了');`)
		if err != nil {
			t.Fatal(err)
		}
		src.Items = []catalog.Item{
			testenv.Item(testenv.TV("星海旅人", new(2020), testenv.Season(1, "第 1 季", testenv.Episode(1, "新标题", 101)))),
			testenv.Item(testenv.TV("改了名", nil, testenv.Season(1, "", testenv.Episode(1, "第1集", 30)))),
		}
		run = testenv.SyncOnce(t, svc)
		if got, want := runCounts(run), "succeeded 2/2 新增剧 2 季 2 集 2"; got != want {
			t.Errorf("年份或标题变化：%s, want %s", got, want)
		}
		wantTexts = append(wantTexts,
			"tv|星海旅人|-|2020 / 1|第 1 季 / 1|新标题|101",
			"tv|改了名|-|- / 1|- / 1|第1集|30",
		)
		if got := texts(readCatalog(t, pool)); !slices.Equal(got, wantTexts) {
			t.Errorf("目录 = %q\nwant %q", got, wantTexts)
		}
		wantContents := []string{
			"星海旅人 S1E1 绑定 1 弹幕 2", // 旧剧
			"无年份 S1E1 绑定 0 弹幕 0",
			"星海旅人 S1E1 绑定 0 弹幕 0", // 新增的剧
			"改了名 S1E1 绑定 0 弹幕 0",
		}
		if got := readContents(t, pool); !slices.Equal(got, wantContents) {
			t.Errorf("各集的绑定 = %q\nwant %q", got, wantContents)
		}
	})
}

// TestSyncMatchesTMDBID 剧的身份（docs/adr/0007）：有 TMDB ID 的剧按（类型，TMDB ID）对应，标题和年份随目录源覆盖；
// 没有 TMDB ID 的剧按自然键对应，之后目录源给出 TMDB ID 时补上；自然键只在没有 TMDB ID 的剧里找，
// 所以在 Jellyfin 里重新识别成另一个条目按新剧处理，标题年份相同、一个有 TMDB ID 一个没有的也是两部。
// 首播日期、目录源 ID 不参与身份，不论按哪种方式对上都随目录源覆盖。
func TestSyncMatchesTMDBID(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCatalog{}
		svc := testenv.StartSync(t, pool, src)
		ep1 := func() catalog.Season { return testenv.Season(1, "", testenv.Episode(1, "第1集", 30)) }

		// 星海旅人带 TMDB ID；雾港谜案没有（只用 AniDB 刮削）
		src.Items = []catalog.Item{
			testenv.Item(withPremiereDate(withSourceID(withTMDB(testenv.TV("星海旅人", new(2019), ep1()), 1), "a"), "2019-04-06")),
			testenv.Item(withSourceID(testenv.TV("雾港谜案", new(2021), ep1()), "b")),
		}
		testenv.SyncOnce(t, svc)
		if diff := cmp.Diff([]string{"1|tv|星海旅人|2019|2019-04-06|1|a", "2|tv|雾港谜案|2021|-|-|b"}, readSeries(t, pool), cmpopts.EquateEmpty()); diff != "" {
			t.Errorf("第一次同步：剧 (-want +got):\n%s", diff)
		}

		// 星海旅人改了标题和年份（换元数据语言、重新识别成同一个条目）仍是同一部；雾港谜案刮上了 TMDB，按自然键对上并补上 TMDB ID。
		// 两部在目录源里都换了 ID（例如移到了另一个媒体库），目录源 ID 跟着换；首播日期也都换成目录源新给的
		src.Items = []catalog.Item{
			testenv.Item(withPremiereDate(withSourceID(withTMDB(testenv.TV("Star Sea", new(2020), ep1()), 1), "c"), "2020-01-10")),
			testenv.Item(withPremiereDate(withSourceID(withTMDB(testenv.TV("雾港谜案", new(2021), ep1()), 2), "d"), "2021-07-01")),
		}
		run := testenv.SyncOnce(t, svc)
		if got, want := runCounts(run), "succeeded 2/2 新增剧 0 季 0 集 0"; got != want {
			t.Errorf("标题年份变化、补上 TMDB ID：%s, want %s", got, want)
		}
		if diff := cmp.Diff([]string{"1|tv|Star Sea|2020|2020-01-10|1|c", "2|tv|雾港谜案|2021|2021-07-01|2|d"}, readSeries(t, pool), cmpopts.EquateEmpty()); diff != "" {
			t.Errorf("标题年份变化、补上 TMDB ID：剧 (-want +got):\n%s", diff)
		}

		// 雾港谜案重新识别成了另一个条目（TMDB 3，标题年份没变）：新剧，旧的保留；
		// 另一个媒体库里没刮上 TMDB 的「Star Sea (2020)」与有 TMDB ID 的那部标题年份相同，也是另一部；
		// 电影的 TMDB 1 与剧集的 TMDB 1 是两套编号
		src.Items = []catalog.Item{
			testenv.Item(withTMDB(testenv.TV("雾港谜案", new(2021), ep1()), 3)),
			testenv.Item(testenv.TV("Star Sea", new(2020), ep1())),
			testenv.Item(withTMDB(testenv.Movie("长夜灯塔", new(2020), 5400), 1)),
		}
		run = testenv.SyncOnce(t, svc)
		if got, want := runCounts(run), "succeeded 3/3 新增剧 3 季 3 集 3"; got != want {
			t.Errorf("重新识别、同名无 TMDB ID、电影同号：%s, want %s", got, want)
		}
		wantSeries := []string{
			"1|tv|Star Sea|2020|2020-01-10|1|c", "2|tv|雾港谜案|2021|2021-07-01|2|d", "3|tv|雾港谜案|2021|-|3|-", "4|tv|Star Sea|2020|-|-|-", "5|movie|长夜灯塔|2020|-|1|-",
		}
		if diff := cmp.Diff(wantSeries, readSeries(t, pool), cmpopts.EquateEmpty()); diff != "" {
			t.Errorf("重新识别、同名无 TMDB ID、电影同号：剧 (-want +got):\n%s", diff)
		}
	})
}

// TestSyncBangumiIDs 季与集的 Bangumi ID 单向同步覆盖：
//   - 首次同步写入季与集的 Bangumi ID（空值存为 null，同季同集号后写覆盖先写）；
//   - 再次同步字段未变化时不重写集行（updated_at 不变）；
//   - 再次同步变化或置空时单向覆盖两列，剧/季/集 ID 保持不变。
func TestSyncBangumiIDs(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		readBangumi := func() ([]string, map[int32]time.Time) {
			t.Helper()
			rows, err := pool.Query(t.Context(), `
				SELECT format('%s S%s(%s) E%s(%s)', s.title, se.number, coalesce(se.bangumi_subject_id::text, '-'),
				              e.number, coalesce(e.bangumi_episode_id::text, '-')),
				       e.number, e.updated_at
				FROM series s
				JOIN seasons se ON se.series_id = s.id
				JOIN episodes e ON e.season_id = se.id
				ORDER BY s.id, se.number, e.number`)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var summary []string
			updatedAt := map[int32]time.Time{}
			for rows.Next() {
				var line string
				var num int32
				var ts time.Time
				if err := rows.Scan(&line, &num, &ts); err != nil {
					t.Fatal(err)
				}
				summary = append(summary, line)
				updatedAt[num] = ts
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			return summary, updatedAt
		}

		s1 := catalog.Season{
			Number:           1,
			Title:            "第 1 季",
			BangumiSubjectID: new(int64(1001)),
			Episodes: []catalog.Episode{
				{Number: 1, Title: "第1集", Duration: new(1420), BangumiEpisodeID: new(int64(9001))},
				{Number: 2, Title: "第2集-旧", Duration: new(1420), BangumiEpisodeID: new(int64(9999))},
				{Number: 2, Title: "第2集", Duration: new(1420), BangumiEpisodeID: new(int64(9002))}, // 同集号后写覆盖先写
				{Number: 3, Title: "第3集", Duration: new(1420)},
			},
		}
		movie := testenv.Movie("长夜灯塔", new(2020), 5400)
		movie.Seasons[0].BangumiSubjectID = new(int64(2001))

		src := &testenv.FakeCatalog{Items: []catalog.Item{
			testenv.Item(testenv.TV("星海旅人", new(2019), s1)),
			testenv.Item(movie),
		}}
		svc := testenv.StartSync(t, pool, src)

		testenv.SyncOnce(t, svc)
		beforeIDs := readCatalog(t, pool)
		got, ts1 := readBangumi()
		want1 := []string{
			"星海旅人 S1(1001) E1(9001)",
			"星海旅人 S1(1001) E2(9002)",
			"星海旅人 S1(1001) E3(-)",
			"长夜灯塔 S1(2001) E1(-)",
		}
		if diff := cmp.Diff(want1, got); diff != "" {
			t.Errorf("首次同步 Bangumi ID (-want +got):\n%s", diff)
		}

		// 推进时间后以完全相同的数据再次同步：集未变化不重写（updated_at 不变）
		time.Sleep(time.Minute)
		testenv.SyncOnce(t, svc)
		_, ts2 := readBangumi()
		for _, num := range []int32{1, 2, 3} {
			if !ts2[num].Equal(ts1[num]) {
				t.Errorf("未变化的第 %d 集被重写：updated_at %v → %v", num, ts1[num], ts2[num])
			}
		}

		// 单向覆盖：改季 ID、改第 1 集 ID、清第 2 集 ID、第 3 集不变、清电影第 1 季 ID
		time.Sleep(time.Minute)
		s1Updated := catalog.Season{
			Number:           1,
			Title:            "第 1 季",
			BangumiSubjectID: new(int64(1002)),
			Episodes: []catalog.Episode{
				{Number: 1, Title: "第1集", Duration: new(1420), BangumiEpisodeID: new(int64(9101))},
				{Number: 2, Title: "第2集", Duration: new(1420), BangumiEpisodeID: nil},
				{Number: 3, Title: "第3集", Duration: new(1420)},
			},
		}
		movieUpdated := testenv.Movie("长夜灯塔", new(2020), 5400)
		src.Items = []catalog.Item{
			testenv.Item(testenv.TV("星海旅人", new(2019), s1Updated)),
			testenv.Item(movieUpdated),
		}
		run := testenv.SyncOnce(t, svc)
		if got, want := runCounts(run), "succeeded 2/2 新增剧 0 季 0 集 0"; got != want {
			t.Errorf("单向覆盖同步：%s, want %s", got, want)
		}
		got, ts3 := readBangumi()
		want3 := []string{
			"星海旅人 S1(1002) E1(9101)",
			"星海旅人 S1(1002) E2(-)",
			"星海旅人 S1(1002) E3(-)",
			"长夜灯塔 S1(-) E1(-)",
		}
		if diff := cmp.Diff(want3, got); diff != "" {
			t.Errorf("单向覆盖后 Bangumi ID (-want +got):\n%s", diff)
		}
		if ts3[2].Equal(ts1[2]) {
			t.Errorf("清空第 2 集 Bangumi ID 后 updated_at 未更新")
		}
		if !ts3[3].Equal(ts1[3]) {
			t.Errorf("第 3 集未变化却被重写：updated_at %v → %v", ts1[3], ts3[3])
		}
		afterIDs := readCatalog(t, pool)
		for i := range afterIDs {
			if afterIDs[i].ids != beforeIDs[i].ids {
				t.Errorf("单向覆盖后 ID 变了：%v → %v", beforeIDs[i].ids, afterIDs[i].ids)
			}
		}
	})
}

func TestSyncDuplicateKeysLastWins(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		// 同一部剧分在两个文件夹、同一集有两个版本、多集文件与单集文件重叠：都按普通 upsert，后写的覆盖先写的，
		// 目录源 ID 也是（链接指向最后写入的那个文件夹）
		src := &testenv.FakeCatalog{Items: []catalog.Item{
			testenv.Item(withSourceID(testenv.TV("星海旅人", new(2019), testenv.Season(1, "第 1 季", testenv.Episode(1, "1080p", 34), testenv.Episode(1, "720p", 33))), "a")),
			testenv.Item(withSourceID(testenv.TV("星海旅人", new(2019),
				testenv.Season(1, "Season 1", testenv.Episode(2, "S01E01-E02", 50)),
				testenv.Season(2, "第 2 季", testenv.Episode(1, "S02E01", 30)),
			), "b")),
			testenv.Item(withSourceID(testenv.TV("星海旅人", new(2019), testenv.Season(1, "Season 1", testenv.Episode(1, "S01E01-E02", 50))), "c")),
		}}
		svc := testenv.StartSync(t, pool, src)
		want := []string{
			"tv|星海旅人|-|2019 / 1|Season 1 / 1|S01E01-E02|50",
			"tv|星海旅人|-|2019 / 1|Season 1 / 2|S01E01-E02|50",
			"tv|星海旅人|-|2019 / 2|第 2 季 / 1|S02E01|30",
		}

		for i, wantCounts := range []string{"succeeded 3/3 新增剧 1 季 2 集 3", "succeeded 3/3 新增剧 0 季 0 集 0"} {
			run := testenv.SyncOnce(t, svc)
			if got := runCounts(run); got != wantCounts {
				t.Errorf("第 %d 次同步：%s, want %s", i+1, got, wantCounts)
			}
			if got := texts(readCatalog(t, pool)); !slices.Equal(got, want) {
				t.Errorf("第 %d 次同步后目录 = %q\nwant %q", i+1, got, want)
			}
			if diff := cmp.Diff([]string{"1|tv|星海旅人|2019|-|-|c"}, readSeries(t, pool), cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("第 %d 次同步后剧 (-want +got):\n%s", i+1, diff)
			}
		}
	})
}

func TestSyncPoster(t *testing.T) {
	t.Parallel()
	image := func(contentType, data string) *catalog.Image {
		return &catalog.Image{ContentType: contentType, Data: []byte(data)}
	}
	text := func(img *catalog.Image) string { // 与 readPoster 的 text 同样格式
		if img == nil {
			return ""
		}
		return img.ContentType + "|" + string(img.Data)
	}
	errDownload := &catalog.Error{Message: "Jellyfin 返回 HTTP 500", Err: errors.New("GET /Items/x/Images/Primary: 500 Internal Server Error")}
	tests := []struct {
		name         string
		before       *catalog.Image // 第一次同步时目录源给的海报
		poster       *catalog.Image // 第二次同步时目录源给的海报，与 posterErr 都为 nil 表示没有图
		posterErr    error
		wantText     string // 第二次同步后剧的海报："content-type|内容"，没有海报时为空
		wantSameHash bool   // 海报版本哈希与第一次同步后相同
		wantWarnings []string
	}{
		{
			name:         "没变：不写新图", // 内容相同但 content-type 不同，跳过覆写故保留原 image/png
			before:       image("image/png", "海报"),
			poster:       image("image/jpeg", "海报"),
			wantText:     "image/png|海报",
			wantSameHash: true,
		},
		{
			name:     "变了：覆盖新图", // content-type 不变，只有内容变了：按 sha256 比较
			before:   image("image/png", "旧海报"),
			poster:   image("image/png", "新海报"),
			wantText: "image/png|新海报",
		},
		{
			name:     "原来没有海报：写入新图",
			poster:   image("image/png", "海报"),
			wantText: "image/png|海报",
		},
		{
			name:   "没有图：清空海报",
			before: image("image/png", "海报"),
		},
		{
			name:         "下载失败：保留旧图并记警告",
			before:       image("image/png", "海报"),
			posterErr:    errDownload,
			wantText:     "image/png|海报",
			wantSameHash: true,
			wantWarnings: []string{"甲：下载海报失败：Jellyfin 返回 HTTP 500"}, // 只有适配写的提示，底层原因进日志
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
				series := testenv.TV("甲", nil, testenv.Season(1, "", testenv.Episode(1, "", 30)))
				series.Poster = tt.before
				src := &testenv.FakeCatalog{Items: []catalog.Item{testenv.Item(series)}}
				svc := testenv.StartSync(t, pool, src)
				testenv.SyncOnce(t, svc)
				before := readPoster(t, pool, "甲")
				if before.text != text(tt.before) {
					t.Fatalf("第一次同步后海报 = %q, want %q", before.text, text(tt.before))
				}

				series = testenv.TV("甲", nil, testenv.Season(1, "", testenv.Episode(1, "", 30)))
				series.Poster, series.PosterErr = tt.poster, tt.posterErr
				src.Items = []catalog.Item{testenv.Item(series)}
				run := testenv.SyncOnce(t, svc)

				if run.Status != "succeeded" {
					t.Errorf("海报只影响这部剧，同步应成功，实际 %s：%v", run.Status, run.Error)
				}
				after := readPoster(t, pool, "甲")
				if after.text != tt.wantText {
					t.Errorf("海报 = %q, want %q", after.text, tt.wantText)
				}
				if sameHash := after.hash == before.hash; sameHash != tt.wantSameHash {
					t.Errorf("海报哈希 %q → %q，want 相同 = %v", before.hash, after.hash, tt.wantSameHash)
				}
				if !slices.Equal(run.Warnings, tt.wantWarnings) {
					t.Errorf("警告 = %q, want %q", run.Warnings, tt.wantWarnings)
				}
			})
		})
	}
}

func TestSyncSkipsUnchangedPosterByTag(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		s := testenv.TV("星海旅人", new(2023), testenv.Season(1, "", testenv.Episode(1, "启程", 1420)))
		s.SourceID = "jf-series-1"
		s.PosterTag = "tag-v1"
		s.Poster = &catalog.Image{ContentType: "image/jpeg", Data: []byte("poster-bytes-v1")}

		fc := &testenv.FakeCatalog{Items: []catalog.Item{testenv.Item(s)}}
		syncSvc := testenv.StartSync(t, pool, fc)

		// 第一次同步：下载海报
		testenv.SyncOnce(t, syncSvc)
		if fc.PosterDownloads != 1 {
			t.Fatalf("首次同步 PosterDownloads = %d, want 1", fc.PosterDownloads)
		}

		// 第二次同步：tag 未变，应跳过下载且保留原图
		testenv.SyncOnce(t, syncSvc)
		if fc.PosterDownloads != 1 {
			t.Errorf("tag 未变时应跳过海报下载，PosterDownloads = %d, want 1", fc.PosterDownloads)
		}

		// 第三次同步：tag 变更且图变更，应重新下载并回收旧图（不留孤儿图）
		s.PosterTag = "tag-v2"
		s.Poster = &catalog.Image{ContentType: "image/jpeg", Data: []byte("poster-bytes-v2")}
		testenv.SyncOnce(t, syncSvc)
		if fc.PosterDownloads != 2 {
			t.Errorf("tag 变更后应重新下载海报，PosterDownloads = %d, want 2", fc.PosterDownloads)
		}
		if got := readPoster(t, pool, "星海旅人").text; got != "image/jpeg|poster-bytes-v2" {
			t.Errorf("换图后海报 = %q, want image/jpeg|poster-bytes-v2", got)
		}
	})
}

func TestSyncSkipsInvalidSeries(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCatalog{
			Warnings: []string{"找不到媒体库「动画」，已跳过"},
			Items: []catalog.Item{
				{Name: "雾港谜案", Warnings: []string{"集「雾港谜案」（第1季，第 1 集）没有季号，已跳过", "没有有效的集，整部跳过"}},
				{Name: "标题空白", Series: testenv.TV(" ", nil, testenv.Season(1, "", testenv.Episode(1, "", 30)))},
				testenv.Item(testenv.Movie("长夜灯塔", nil, 5400), "集号范围异常"),
				{Name: "两集的电影", Series: &catalog.Series{Type: naming.TypeMovie, Title: "两集的电影", Seasons: []catalog.Season{
					testenv.Season(1, "", testenv.Episode(1, "", 30), testenv.Episode(2, "", 30)),
				}}},
			},
		}
		svc := testenv.StartSync(t, pool, src)

		run := testenv.SyncOnce(t, svc)

		if got, want := runCounts(run), "succeeded 4/4 新增剧 1 季 1 集 1"; got != want {
			t.Errorf("%s, want %s（整部被跳过的剧也计入进度）", got, want)
		}
		wantWarnings := []string{
			"找不到媒体库「动画」，已跳过",
			"雾港谜案：集「雾港谜案」（第1季，第 1 集）没有季号，已跳过",
			"雾港谜案：没有有效的集，整部跳过",
			"标题空白：标题为空，整部跳过",
			"长夜灯塔：集号范围异常",
			"两集的电影：电影只能有第 1 季第 1 集，整部跳过",
		}
		if !slices.Equal(run.Warnings, wantWarnings) || run.WarningCount != int32(len(wantWarnings)) {
			t.Errorf("警告 = %q（共 %d 条）\nwant %q", run.Warnings, run.WarningCount, wantWarnings)
		}
		if got, want := texts(readCatalog(t, pool)), []string{"movie|长夜灯塔|-|- / 1|- / 1|-|5400"}; !slices.Equal(got, want) {
			t.Errorf("目录 = %q, want %q", got, want)
		}
	})
}

func TestSyncKeepsFirst200Warnings(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		var warnings []string
		for i := range 150 {
			warnings = append(warnings, fmt.Sprintf("警告 %d", i))
		}
		src := &testenv.FakeCatalog{
			Warnings: warnings[:50],
			Items:    []catalog.Item{{Name: "甲", Warnings: warnings[50:]}, {Name: "乙", Warnings: warnings[50:]}},
		}
		svc := testenv.StartSync(t, pool, src)

		run := testenv.SyncOnce(t, svc)

		if run.WarningCount != 250 {
			t.Errorf("警告总数 = %d, want 250", run.WarningCount)
		}
		if len(run.Warnings) != 200 || run.Warnings[0] != "警告 0" || run.Warnings[199] != "乙：警告 99" {
			t.Errorf("应只保存前 200 条，实际 %d 条，首尾为 %q、%q", len(run.Warnings), run.Warnings[0], run.Warnings[len(run.Warnings)-1])
		}
	})
}

func TestSyncKeepsLatest20Runs(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		svc := testenv.StartSync(t, pool, &testenv.FakeCatalog{})
		for range 25 {
			testenv.SyncOnce(t, svc)
		}

		runs, err := svc.ListRuns(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for _, r := range runs {
			ids = append(ids, r.ID)
		}
		want := []int64{25, 24, 23, 22, 21, 20, 19, 18, 17, 16, 15, 14, 13, 12, 11, 10, 9, 8, 7, 6}
		if !slices.Equal(ids, want) {
			t.Errorf("同步记录 = %v, want %v", ids, want)
		}
		if _, err := svc.GetRun(t.Context(), 5); !errors.Is(err, apierr.ErrNotFound) {
			t.Errorf("第 20 次以前的记录应被删掉，GetRun(5) error = %v", err)
		}
	})
}

func TestSyncFailures(t *testing.T) {
	t.Parallel()
	items := []catalog.Item{
		testenv.Item(testenv.TV("甲", nil, testenv.Season(1, "", testenv.Episode(1, "", 30)))),
		testenv.Item(testenv.TV("乙", nil, testenv.Season(1, "", testenv.Episode(1, "", 200)))),
		testenv.Item(testenv.TV("丙", nil, testenv.Season(1, "", testenv.Episode(1, "", 30)))),
	}
	tests := []struct {
		name       string
		src        *testenv.FakeCatalog
		setup      string // 同步前执行的 SQL
		wantCounts string
		wantError  string
		wantSeries []string // 失败之前已提交的剧
	}{
		{
			name:       "列清单失败",
			src:        &testenv.FakeCatalog{ListErr: &catalog.Error{Message: "配置的媒体库都不可用：找不到媒体库「番剧」"}},
			wantCounts: "failed -/0 新增剧 0 季 0 集 0",
			wantError:  "配置的媒体库都不可用：找不到媒体库「番剧」",
		},
		{
			name:       "中途请求失败",
			src:        &testenv.FakeCatalog{Items: items, FailAt: 3},
			wantCounts: "failed 3/2 新增剧 2 季 2 集 2",
			wantError:  "目录源请求失败",
			wantSeries: []string{"甲", "乙"},
		},
		{
			name:       "数据库出错",
			src:        &testenv.FakeCatalog{Items: items},
			setup:      "ALTER TABLE episodes ADD CONSTRAINT short_episode CHECK (duration < 100)",
			wantCounts: "failed 3/1 新增剧 1 季 1 集 1",
			wantError:  "服务器内部错误，详见日志", // 写库的错误不展示细节，完整的错误进日志
			wantSeries: []string{"甲"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
				if tt.setup != "" {
					if _, err := pool.Exec(t.Context(), tt.setup); err != nil {
						t.Fatal(err)
					}
				}
				svc := testenv.StartSync(t, pool, tt.src)

				run := testenv.SyncOnce(t, svc)

				if got := runCounts(run); got != tt.wantCounts {
					t.Errorf("%s, want %s", got, tt.wantCounts)
				}
				if run.Error == nil || *run.Error != tt.wantError {
					t.Errorf("失败原因 = %v, want %q", run.Error, tt.wantError)
				}
				if run.FinishedAt == nil {
					t.Error("失败的同步应有结束时间")
				}
				var series []string
				if err := pool.QueryRow(t.Context(), "SELECT coalesce(array_agg(title ORDER BY id), '{}') FROM series").Scan(&series); err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(series, tt.wantSeries) {
					t.Errorf("保留的剧 = %q, want %q", series, tt.wantSeries)
				}
			})
		})
	}
}

func TestSyncProgress(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCatalog{
			Items: []catalog.Item{
				testenv.Item(testenv.TV("甲", nil, testenv.Season(1, "", testenv.Episode(1, "", 30)))),
				{Name: "乙", Warnings: []string{"没有有效的集，整部跳过"}},
				testenv.Item(testenv.TV("丙", nil, testenv.Season(1, "", testenv.Episode(1, "", 30)))),
			},
			Gate: make(chan struct{}),
		}
		svc := testenv.StartSync(t, pool, src)

		id := testenv.TriggerSync(t, svc)
		skipped := []string{"乙：没有有效的集，整部跳过"}
		for i, want := range []struct {
			counts   string
			warnings []string // 警告随进度写入，进行中的详情就能看到
		}{
			{"running 3/0 新增剧 0 季 0 集 0", []string{}}, // 列完清单就有总数
			{"running 3/1 新增剧 1 季 1 集 1", []string{}}, // 每提交一部剧已完成数加一
			{"running 3/2 新增剧 1 季 1 集 1", skipped},    // 跳过的剧也算
			{"succeeded 3/3 新增剧 2 季 2 集 2", skipped},
		} {
			if i > 0 {
				src.Gate <- struct{}{}
				synctest.Wait()
			}
			run := testenv.GetRun(t, svc, id)
			if got := runCounts(run); got != want.counts {
				t.Errorf("放行 %d 部后：%s, want %s", i, got, want.counts)
			}
			if !slices.Equal(run.Warnings, want.warnings) || run.WarningCount != int32(len(want.warnings)) {
				t.Errorf("放行 %d 部后：警告 = %q（共 %d 条）, want %q", i, run.Warnings, run.WarningCount, want.warnings)
			}
		}
	})
}

func TestTriggerRejected(t *testing.T) {
	t.Parallel()

	t.Run("未配置目录源", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			svc := testenv.StartSync(t, pool, nil)

			if _, err := svc.Trigger(t.Context()); !errors.Is(err, service.ErrNoCatalogSource) {
				t.Errorf("Trigger() error = %v, want catalog.ErrNoCatalogSource", err)
			}
		})
	})

	t.Run("同步正在进行", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			src := &testenv.FakeCatalog{Items: []catalog.Item{testenv.Item(testenv.TV("甲", nil, testenv.Season(1, "", testenv.Episode(1, "", 30))))}, Gate: make(chan struct{})}
			svc := testenv.StartSync(t, pool, src)
			first, err := svc.Trigger(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			synctest.Wait()

			if _, err := svc.Trigger(t.Context()); !errors.Is(err, service.ErrSyncRunning) {
				t.Errorf("Trigger() error = %v, want catalog.ErrSyncRunning", err)
			}

			src.Gate <- struct{}{}
			synctest.Wait()
			if got := testenv.GetRun(t, svc, first).Status; got != "succeeded" {
				t.Errorf("第一次同步 %s, want succeeded", got)
			}
		})
	})

	t.Run("服务正在关闭", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			bg := background.NewManager()
			svc := service.NewSyncService(pool, testutil.Static[catalog.Source](&testenv.FakeCatalog{}), testutil.Static(settings.Defaults().Sync), bg, testenv.Logger(t))
			stop := testenv.StartBackground(t, bg, svc)
			stop() // 后台管理器已停止：不再接收触发

			_, err := svc.Trigger(t.Context())
			testutil.AssertAppError(t, err, http.StatusServiceUnavailable, "服务正在关闭")
		})
	})

	t.Run("其他实例持有同步锁", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			svc := testenv.StartSync(t, pool, &testenv.FakeCatalog{})
			unlock := holdSyncLock(t, pool)

			if _, err := svc.Trigger(t.Context()); !errors.Is(err, service.ErrSyncRunning) {
				t.Errorf("Trigger() error = %v, want catalog.ErrSyncRunning", err)
			}

			unlock()
			if run := testenv.SyncOnce(t, svc); run.Status != "succeeded" {
				t.Errorf("释放锁后同步 %s, want succeeded", run.Status)
			}
		})
	})
}

// hourly 定时同步间隔为 1 小时的配置。
func hourly() settings.Sync {
	cfg := settings.Defaults().Sync
	cfg.Interval = time.Hour
	return cfg
}

func TestScheduledSync(t *testing.T) {
	t.Parallel()
	// startScheduled 构造并启动定时同步间隔为 1 小时的 catalog.SyncService，返回服务和按时间先后列出同步记录的检查函数
	startScheduled := func(t *testing.T, pool *pgxpool.Pool, src catalog.Source, logs io.Writer) (*service.SyncService, func(when string, want ...string)) {
		bg := background.NewManager()
		svc := service.NewSyncService(pool, testutil.Static[catalog.Source](src), testutil.Static(hourly()), bg, testenv.SlogTo(logs))
		testenv.StartBackground(t, bg, svc)
		check := func(when string, want ...string) {
			t.Helper()
			synctest.Wait()
			runs, err := svc.ListRuns(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, r := range slices.Backward(runs) {
				got = append(got, r.Trigger+" "+r.Status)
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s：同步记录 = %q, want %q", when, got, want)
			}
		}
		return svc, check
	}
	src := func() *testenv.FakeCatalog {
		return &testenv.FakeCatalog{Items: []catalog.Item{testenv.Item(testenv.TV("甲", nil, testenv.Season(1, "", testenv.Episode(1, "", 30))))}}
	}

	t.Run("从没同步过时启动即同步，之后每隔一个间隔", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			src := src()
			src.Gate = make(chan struct{})
			var logs testenv.LockedBuffer
			_, check := startScheduled(t, pool, src, &logs)

			check("启动时", "schedule running")
			time.Sleep(time.Hour)
			check("有同步在跑时定时触发被跳过", "schedule running")
			if !strings.Contains(logs.String(), `level=INFO msg="sync already running, skipped" trigger=schedule`) {
				t.Errorf("跳过定时同步应记 info 日志，实际日志：\n%s", logs.String())
			}

			src.Gate <- struct{}{}
			check("第一次同步结束", "schedule succeeded")
			time.Sleep(time.Hour - time.Second)
			check("间隔未到", "schedule succeeded")
			time.Sleep(time.Second)
			src.Gate <- struct{}{}
			check("下一个间隔", "schedule succeeded", "schedule succeeded")
		})
	})

	t.Run("重启后从最近一次同步算", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			insertRun(t, pool, "succeeded", time.Now().Add(-40*time.Minute))
			_, check := startScheduled(t, pool, src(), t.Output())

			check("启动时间隔未到", "manual succeeded")
			time.Sleep(20*time.Minute - time.Second)
			check("间隔未到", "manual succeeded")
			time.Sleep(time.Second)
			check("距上次同步满一个间隔", "manual succeeded", "schedule succeeded")
		})
	})

	t.Run("启动时已经到期就立即同步", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			insertRun(t, pool, "succeeded", time.Now().Add(-3*time.Hour))
			_, check := startScheduled(t, pool, src(), t.Output())

			check("启动时", "manual succeeded", "schedule succeeded")
		})
	})

	t.Run("手动同步推迟定时同步", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			insertRun(t, pool, "succeeded", time.Now())
			svc, check := startScheduled(t, pool, src(), t.Output())

			time.Sleep(30 * time.Minute)
			testenv.TriggerSync(t, svc)
			time.Sleep(time.Hour - time.Second)
			check("距手动同步不满一个间隔", "manual succeeded", "manual succeeded")
			time.Sleep(time.Second)
			check("距手动同步满一个间隔", "manual succeeded", "manual succeeded", "schedule succeeded")
		})
	})

	t.Run("拿到锁之后已经不到期时跳过", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			insertRun(t, pool, "succeeded", time.Now().Add(-3*time.Hour))
			// 启动时到期、定时同步拿到锁之前，另一个实例做完了一次同步：先拿走锁，插入它的记录，再放开
			unlock := holdSyncLock(t, pool)
			svc, check := startScheduled(t, pool, src(), t.Output())
			insertRun(t, pool, "succeeded", time.Now())
			unlock()

			if err := svc.StartScheduled(); err != nil {
				t.Fatal(err)
			}
			check("拿到锁之后", "manual succeeded", "manual succeeded")
		})
	})
}

func TestNoScheduleWithoutSource(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		bg := background.NewManager()
		svc := service.NewSyncService(pool, nil, testutil.Static(hourly()), bg, testenv.Logger(t))
		testenv.StartBackground(t, bg, svc)

		time.Sleep(3 * time.Hour)
		synctest.Wait()
		if runs, err := svc.ListRuns(t.Context()); err != nil || len(runs) != 0 {
			t.Errorf("未配置目录源时不应定时同步：%v, %v", runs, err)
		}
	})
}

func TestSyncInterruptedOnShutdown(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCatalog{
			Items: []catalog.Item{
				testenv.Item(testenv.TV("甲", nil, testenv.Season(1, "", testenv.Episode(1, "", 30)))),
				testenv.Item(testenv.TV("乙", nil, testenv.Season(1, "", testenv.Episode(1, "", 30)))),
			},
			Gate: make(chan struct{}),
		}
		bg := background.NewManager()
		svc := service.NewSyncService(pool, testutil.Static[catalog.Source](src), testutil.Static(settings.Defaults().Sync), bg, testenv.Logger(t))
		stop := testenv.StartBackground(t, bg, svc)
		id := testenv.TriggerSync(t, svc)
		src.Gate <- struct{}{}
		synctest.Wait()

		stop() // 应用的 ctx 取消：Run 等这次同步写完最终状态才返回

		run := testenv.GetRun(t, svc, id)
		if got, want := runCounts(run), "interrupted 2/1 新增剧 1 季 1 集 1"; got != want {
			t.Errorf("%s, want %s", got, want)
		}
		if run.FinishedAt == nil || run.Error != nil {
			t.Errorf("finishedAt = %v, error = %v, want 有结束时间、没有失败原因", run.FinishedAt, run.Error)
		}
		if got := texts(readCatalog(t, pool)); len(got) != 1 {
			t.Errorf("已提交的部分应保留，目录 = %q", got)
		}
	})
}

func TestStaleRunningRuns(t *testing.T) {
	t.Parallel()
	t.Run("启动时清理", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			stale := insertRun(t, pool, "running", time.Now())
			done := insertRun(t, pool, "succeeded", time.Now())

			svc := testenv.StartSync(t, pool, &testenv.FakeCatalog{})

			if got := testenv.GetRun(t, svc, stale).Status; got != "interrupted" {
				t.Errorf("残留的 running 应改为 interrupted，实际 %s", got)
			}
			if got := testenv.GetRun(t, svc, done).Status; got != "succeeded" {
				t.Errorf("已结束的记录不应改动，实际 %s", got)
			}
		})
	})

	t.Run("拿不到锁时不清理，新同步拿到锁后清理", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			// 另一个实例正在同步：它持有锁，它的记录是 running
			unlock := holdSyncLock(t, pool)
			other := insertRun(t, pool, "running", time.Now())

			svc := testenv.StartSync(t, pool, &testenv.FakeCatalog{})
			if got := testenv.GetRun(t, svc, other).Status; got != "running" {
				t.Errorf("其他实例正在进行的同步不应被清理，实际 %s", got)
			}

			// 那个实例被杀：锁随连接释放，记录残留为 running
			unlock()
			run := testenv.SyncOnce(t, svc)
			if got := testenv.GetRun(t, svc, other).Status; got != "interrupted" {
				t.Errorf("新同步拿到锁后应清理残留的 running，实际 %s", got)
			}
			if run.Status != "succeeded" {
				t.Errorf("新同步 %s, want succeeded", run.Status)
			}
		})
	})
}

// TestSyncStaleWriteRejectedAfterTakeover 旧实例在写出前租约被新实例接管并写入新元数据：
// 即使旧实例的后台续约尚未取消 Context，writeSeries 的 fencing token 校验也必须拒绝提交，绝不覆盖新剧名。
func TestSyncStaleWriteRejectedAfterTakeover(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		gate := make(chan struct{})
		staleCat := &testenv.FakeCatalog{
			Gate: gate,
			Items: []catalog.Item{{
				Name: "旧剧名",
				Series: withTMDB(&catalog.Series{
					Type:    naming.TypeTV,
					Title:   "旧剧名",
					Seasons: []catalog.Season{{Number: 1, Episodes: []catalog.Episode{{Number: 1}}}},
				}, 100),
			}},
		}
		staleSvc := testenv.StartSync(t, pool, staleCat)
		staleRunID, err := staleSvc.Trigger(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait() // 旧实例已拿租约、建好 sync_run，停在 Gate 上

		// 租约过期并由新实例接管，新实例写入新剧名并释放租约（假时间未到 10s 续约点）。
		if _, err := pool.Exec(t.Context(), `UPDATE leases SET expires_at = now() - interval '1 second'`); err != nil {
			t.Fatal(err)
		}
		freshCat := &testenv.FakeCatalog{
			Items: []catalog.Item{{
				Name: "新剧名",
				Series: withTMDB(&catalog.Series{
					Type:    naming.TypeTV,
					Title:   "新剧名",
					Seasons: []catalog.Season{{Number: 1, Episodes: []catalog.Episode{{Number: 1}}}},
				}, 100),
			}},
		}
		freshSvc := testenv.StartSync(t, pool, freshCat)
		if run := testenv.SyncOnce(t, freshSvc); run.Status != "succeeded" {
			t.Fatalf("新实例同步状态 = %s，want succeeded", run.Status)
		}

		// 放行旧实例进入 writeSeries：必须因 token 失效被拦下，不覆盖新剧名。
		close(gate)
		synctest.Wait()

		var title string
		if err := pool.QueryRow(t.Context(), `SELECT title FROM series WHERE tmdb_id = 100`).Scan(&title); err != nil {
			t.Fatal(err)
		}
		if title != "新剧名" {
			t.Fatalf("剧名被失锁旧实例覆盖：got %q, want %q", title, "新剧名")
		}
		if got := testenv.GetRun(t, staleSvc, staleRunID).Status; got != "interrupted" {
			t.Errorf("失锁旧同步状态 = %s，want interrupted", got)
		}
	})
}

// insertRun 直接插入一条手动触发的同步记录，返回它的 ID。
func insertRun(t *testing.T, pool *pgxpool.Pool, status string, startedAt time.Time) int64 {
	t.Helper()
	var finishedAt *time.Time
	if status == "succeeded" || status == "failed" {
		finishedAt = &startedAt
	}
	var id int64
	err := pool.QueryRow(t.Context(),
		"INSERT INTO sync_runs (trigger, status, started_at, finished_at) VALUES ('manual', $1, $2, $3) RETURNING id",
		status, startedAt, finishedAt).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// dynamicFakeCatalogSource 根据 settings 内存快照实时决定是否返回 fake 目录源。
func dynamicFakeCatalogSource(settings *settingssvc.Service, fake catalog.Source) catalog.SourceProvider {
	return func() catalog.Source {
		if settings.Current().CatalogSource.Kind == "" {
			return nil
		}
		return fake
	}
}

func enableFakeJellyfin(t *testing.T, svc *settingssvc.Service) {
	t.Helper()
	apiKey := "test-key"
	err := svc.UpdateCatalogSource(t.Context(), settingssvc.UpdateCatalogSourceInput{
		Kind: settings.KindJellyfin,
		Jellyfin: &settingssvc.UpdateJellyfinInput{
			URL:           "http://jellyfin:8096",
			APIKey:        &apiKey,
			Libraries:     []string{"番剧"},
			ListTimeout:   time.Minute,
			PosterTimeout: 30 * time.Second,
		},
	})
	if err != nil {
		t.Fatalf("enable catalog source: %v", err)
	}
}

func disableFakeJellyfin(t *testing.T, settings *settingssvc.Service) {
	t.Helper()
	if err := settings.UpdateCatalogSource(t.Context(), settingssvc.UpdateCatalogSourceInput{Kind: ""}); err != nil {
		t.Fatalf("disable catalog source: %v", err)
	}
}

func TestScheduledSyncHotReload(t *testing.T) {
	t.Parallel()

	newItemSrc := func() *testenv.FakeCatalog {
		return &testenv.FakeCatalog{Items: []catalog.Item{
			testenv.Item(testenv.TV("甲", nil, testenv.Season(1, "", testenv.Episode(1, "", 30)))),
		}}
	}

	checkRuns := func(t *testing.T, svc *service.SyncService, when string, want ...string) {
		t.Helper()
		synctest.Wait()
		runs, err := svc.ListRuns(t.Context())
		if err != nil {
			t.Fatalf("%s ListRuns: %v", when, err)
		}
		var got []string
		for _, r := range slices.Backward(runs) {
			got = append(got, r.Trigger+" "+r.Status)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s：同步记录 = %q, want %q", when, got, want)
		}
	}

	t.Run("本机唤醒：定时同步启停与缩短间隔立即触发", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			env := testenv.NewWithPool(t, pool)
			enableFakeJellyfin(t, env.Settings)

			bg := background.NewManager()
			svc := service.NewSyncService(pool, dynamicFakeCatalogSource(env.Settings, newItemSrc()), env.Settings.Sync, bg, testenv.Logger(t))
			env.Settings.Subscribe(settingssvc.GroupSync, func(settingssvc.Snapshot) { svc.Wake() })
			env.Settings.Subscribe(settingssvc.GroupCatalogSource, func(settingssvc.Snapshot) { svc.Wake() })
			testenv.StartBackground(t, bg, svc)

			// 初始 interval=0 关闭：推进 2 小时不应触发
			time.Sleep(2 * time.Hour)
			checkRuns(t, svc, "初始关闭 2 小时后")

			// 从关闭改为每 2 小时同步一次：本机 wake 立即生效并同步（从未同步过）
			if err := env.Settings.UpdateSync(t.Context(), settings.Sync{Interval: 2 * time.Hour, KeepRuns: 20}); err != nil {
				t.Fatal(err)
			}
			checkRuns(t, svc, "开启每 2 小时后立即触发", "schedule succeeded")

			// 推进 30 分钟尚未到 2 小时
			time.Sleep(30 * time.Minute)
			checkRuns(t, svc, "30 分钟后尚未到期", "schedule succeeded")

			// 缩短间隔为 20 分钟：距上次同步已满 30 分钟，wake 立即触发第二次同步
			if err := env.Settings.UpdateSync(t.Context(), settings.Sync{Interval: 20 * time.Minute, KeepRuns: 20}); err != nil {
				t.Fatal(err)
			}
			checkRuns(t, svc, "缩短间隔为 20 分钟后立即触发", "schedule succeeded", "schedule succeeded")

			// 再次关闭定时同步：推进 2 小时不再触发
			if err := env.Settings.UpdateSync(t.Context(), settings.Sync{Interval: 0, KeepRuns: 20}); err != nil {
				t.Fatal(err)
			}
			time.Sleep(2 * time.Hour)
			checkRuns(t, svc, "重新关闭 2 小时后", "schedule succeeded", "schedule succeeded")
		})
	})

	t.Run("无目录源安全休眠不报错，配好目录源后本机唤醒自动同步", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			env := testenv.NewWithPool(t, pool)
			// 未配置目录源时允许先开启定时同步
			if err := env.Settings.UpdateSync(t.Context(), settings.Sync{Interval: time.Hour, KeepRuns: 20}); err != nil {
				t.Fatal(err)
			}

			var logs testenv.LockedBuffer
			bg := background.NewManager()
			svc := service.NewSyncService(pool, dynamicFakeCatalogSource(env.Settings, newItemSrc()), env.Settings.Sync, bg, testenv.SlogTo(&logs))
			env.Settings.Subscribe(settingssvc.GroupSync, func(settingssvc.Snapshot) { svc.Wake() })
			env.Settings.Subscribe(settingssvc.GroupCatalogSource, func(settingssvc.Snapshot) { svc.Wake() })
			testenv.StartBackground(t, bg, svc)

			time.Sleep(3 * time.Hour)
			checkRuns(t, svc, "无目录源休眠 3 小时")
			if strings.Contains(logs.String(), "level=ERROR") {
				t.Errorf("无目录源休眠不应产生错误日志，实际日志：\n%s", logs.String())
			}

			// 启用目录源：GroupCatalogSource 订阅通知 -> Wake 立即自动触发同步
			enableFakeJellyfin(t, env.Settings)
			checkRuns(t, svc, "启用目录源后立即自动同步", "schedule succeeded")

			// 停用目录源：安全休眠且不报错
			disableFakeJellyfin(t, env.Settings)
			time.Sleep(2 * time.Hour)
			checkRuns(t, svc, "停用目录源 2 小时后", "schedule succeeded")
			if strings.Contains(logs.String(), "level=ERROR") {
				t.Errorf("停用目录源休眠不应产生错误日志，实际日志：\n%s", logs.String())
			}
		})
	})

	t.Run("重调度不打断正在进行的定时同步与手动同步", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			env := testenv.NewWithPool(t, pool)
			enableFakeJellyfin(t, env.Settings)
			if err := env.Settings.UpdateSync(t.Context(), settings.Sync{Interval: time.Hour, KeepRuns: 20}); err != nil {
				t.Fatal(err)
			}

			src := newItemSrc()
			src.Gate = make(chan struct{})
			bg := background.NewManager()
			svc := service.NewSyncService(pool, dynamicFakeCatalogSource(env.Settings, src), env.Settings.Sync, bg, testenv.Logger(t))
			env.Settings.Subscribe(settingssvc.GroupSync, func(settingssvc.Snapshot) { svc.Wake() })
			env.Settings.Subscribe(settingssvc.GroupCatalogSource, func(settingssvc.Snapshot) { svc.Wake() })
			testenv.StartBackground(t, bg, svc)

			// 定时同步 #1 正在进行中（停在 Gate 上）
			checkRuns(t, svc, "定时同步进行中", "schedule running")

			// 在途期间连续变更定时同步间隔、关闭定时同步并停用目录源
			if err := env.Settings.UpdateSync(t.Context(), settings.Sync{Interval: 10 * time.Minute, KeepRuns: 20}); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			if err := env.Settings.UpdateSync(t.Context(), settings.Sync{Interval: 0, KeepRuns: 20}); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			disableFakeJellyfin(t, env.Settings)
			synctest.Wait()

			// 放行在途定时同步：必须完整结束为 succeeded，不被重调度打断
			src.Gate <- struct{}{}
			checkRuns(t, svc, "放行在途定时同步后", "schedule succeeded")

			// 重新启用目录源后手动触发同步 #2，期间打开定时同步并再次停用目录源
			enableFakeJellyfin(t, env.Settings)
			manualID := testenv.TriggerSync(t, svc)
			if got := testenv.GetRun(t, svc, manualID).Status; got != "running" {
				t.Fatalf("手动同步状态 = %s, want running", got)
			}

			if err := env.Settings.UpdateSync(t.Context(), settings.Sync{Interval: 5 * time.Minute, KeepRuns: 20}); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			disableFakeJellyfin(t, env.Settings)
			synctest.Wait()

			src.Gate <- struct{}{}
			synctest.Wait()
			if got := testenv.GetRun(t, svc, manualID).Status; got != "succeeded" {
				t.Errorf("重调度后在途手动同步状态 = %s, want succeeded", got)
			}
		})
	})

	t.Run("多实例路径：直接改库后经 settings:refresh 1 分钟自动收敛", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			env := testenv.NewWithPool(t, pool)
			svc := service.NewSyncService(pool, dynamicFakeCatalogSource(env.Settings, newItemSrc()), env.Settings.Sync, env.Background, testenv.Logger(t))
			env.Settings.Subscribe(settingssvc.GroupSync, func(settingssvc.Snapshot) { svc.Wake() })
			env.Settings.Subscribe(settingssvc.GroupCatalogSource, func(settingssvc.Snapshot) { svc.Wake() })
			testenv.StartBackground(t, env.Background, env.Settings, svc)

			// 1. 模拟另一实例直接 SQL 写入非零间隔但无目录源：推进 5 分钟安全休眠
			if _, err := pool.Exec(t.Context(), `UPDATE sync_settings SET interval_ms = $1, updated_at = now() WHERE id = 1`, (2 * time.Hour).Milliseconds()); err != nil {
				t.Fatal(err)
			}
			time.Sleep(5 * time.Minute)
			checkRuns(t, svc, "无目录源推进 5 分钟")

			// 2. 另一实例直接 SQL 启用目录源：经 settings:refresh 最迟 1 分钟自动感知并同步
			if _, err := pool.Exec(t.Context(), `
				UPDATE catalog_source_settings SET kind = 'jellyfin', updated_at = now() WHERE id = 1;
				INSERT INTO catalog_source_jellyfin_settings
					(catalog_source_id, kind, url, public_url, api_key, libraries, list_timeout_ms, poster_timeout_ms, updated_at)
				VALUES (1, 'jellyfin', 'http://jellyfin:8096', '', 'test-key', ARRAY['番剧'], 60000, 30000, now());
			`); err != nil {
				t.Fatal(err)
			}
			time.Sleep(settingssvc.RefreshInterval)
			checkRuns(t, svc, "其他实例启用目录源 1 分钟后收敛", "schedule succeeded")

			// 3. 推进 30 分钟后，另一实例直接 SQL 将间隔从 2 小时缩短为 20 分钟：经 settings:refresh 最迟 1 分钟自动触发
			time.Sleep(30 * time.Minute)
			if _, err := pool.Exec(t.Context(), `UPDATE sync_settings SET interval_ms = $1, updated_at = now() WHERE id = 1`, (20 * time.Minute).Milliseconds()); err != nil {
				t.Fatal(err)
			}
			time.Sleep(settingssvc.RefreshInterval)
			checkRuns(t, svc, "其他实例缩短间隔 1 分钟后收敛", "schedule succeeded", "schedule succeeded")
		})
	})
}

func TestSyncKeepRunsLiveUpdate(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		env := testenv.NewWithPool(t, pool)
		bg := background.NewManager()
		svc := service.NewSyncService(pool, testutil.Static[catalog.Source](&testenv.FakeCatalog{}), env.Settings.Sync, bg, testenv.Logger(t))
		testenv.StartBackground(t, bg, svc)

		for range 5 {
			testenv.SyncOnce(t, svc)
		}

		// 在线调小 keep_runs 为 3：ListRuns 立刻只返回最新 3 条
		if err := env.Settings.UpdateSync(t.Context(), settings.Sync{Interval: 0, KeepRuns: 3}); err != nil {
			t.Fatal(err)
		}
		runs, err := svc.ListRuns(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if got := runIDs(runs); !slices.Equal(got, []int64{5, 4, 3}) {
			t.Fatalf("调小 keepRuns 后 ListRuns = %v, want [5 4 3]", got)
		}

		// 再执行一次同步（#6）：createRun 实时按 keep_runs=3 清理旧记录，只保留 #6 #5 #4
		testenv.SyncOnce(t, svc)
		runs, err = svc.ListRuns(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if got := runIDs(runs); !slices.Equal(got, []int64{6, 5, 4}) {
			t.Fatalf("同步 #6 后 ListRuns = %v, want [6 5 4]", got)
		}
		if _, err := svc.GetRun(t.Context(), 3); !errors.Is(err, apierr.ErrNotFound) {
			t.Errorf("旧记录 #3 应按最新 keep_runs=3 被清理，GetRun(3) err = %v", err)
		}

		// 在线调大 keep_runs 为 10 后再执行 2 次同步（#7、#8）：全部 5 条均保留
		if err := env.Settings.UpdateSync(t.Context(), settings.Sync{Interval: 0, KeepRuns: 10}); err != nil {
			t.Fatal(err)
		}
		testenv.SyncOnce(t, svc)
		testenv.SyncOnce(t, svc)
		runs, err = svc.ListRuns(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if got := runIDs(runs); !slices.Equal(got, []int64{8, 7, 6, 5, 4}) {
			t.Fatalf("调大 keepRuns 后 ListRuns = %v, want [8 7 6 5 4]", got)
		}
	})
}

func runIDs(runs []service.SyncRunSummary) []int64 {
	ids := make([]int64, len(runs))
	for i, r := range runs {
		ids[i] = r.ID
	}
	return ids
}
