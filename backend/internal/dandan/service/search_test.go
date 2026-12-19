package service_test

import (
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/catalog"
	"github.com/kzw200015/danfuse/backend/internal/dandan/service"
	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func searchSeasons(t *testing.T, pool *pgxpool.Pool, q service.SearchQuery) (seasons []string, hasMore bool) {
	t.Helper()
	result, err := testenv.NewWithPool(t, pool).Dandan.Search(t.Context(), q)
	if err != nil {
		t.Fatalf("Search(%+v): %v", q, err)
	}
	for _, s := range result.Seasons {
		seasons = append(seasons, describe(s))
	}
	return seasons, result.HasMore
}

func TestSearch(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		testenv.SyncOnce(t, testenv.StartSync(t, pool, &testenv.FakeCatalog{Items: searchCatalog()}))
		// 剧名完全相同的在前（剧名短）；同名剧按年份降序，无年份最后，同年的按剧 ID；同一部剧按季号，特别篇最后
		starSea := []string{
			"星海旅人 · 剧集 2023 · 共 1 集 · 1",
			"星海旅人 · 电影 2019 · 共 1 集 · 1",
			"星海旅人 · 剧集 2019 · 共 2 集 · 1, 2",
			"星海旅人 第2季 · 剧集 2019 · 共 2 集 · 13 启程, 14",
			"星海旅人 特别篇 · 特别篇 2019 · 共 1 集 · 1 番外",
			"星海旅人 · 剧集 - · 共 1 集 · 1",
			"星海旅人外传 · 剧集 2021 · 共 1 集 · 1",
		}

		tests := []struct {
			name    string
			keyword string
			want    []string
		}{
			{"剧名", "星海旅人", starSea},
			{"中文标题中间的一段", "海旅", starSea},
			{"剧名紧跟季号命中那一季", "星海旅人2", []string{"星海旅人 第2季 · 剧集 2019 · 共 2 集 · 13 启程, 14"}},
			{"自己输出的季名称", "星海旅人 特别篇", []string{"星海旅人 特别篇 · 特别篇 2019 · 共 1 集 · 1 番外"}},
			{"季标题", "归航", []string{"星海旅人 第2季 · 剧集 2019 · 共 2 集 · 13 启程, 14"}},
			{"日文标题中的一段", "君にな", []string{"やがて君になる · 剧集 2018 · 共 1 集 · 1"}},
			{"带长音符的假名与季号", "オーバーロード2", []string{"オーバーロード 第2季 · 剧集 2015 · 共 1 集 · 1"}},
			{"日文原名中的一段", "ほしうみ", []string{
				"星海旅人 · 剧集 2023 · 共 1 集 · 1",
				"星海旅人 · 剧集 2019 · 共 2 集 · 1, 2",
				"星海旅人 第2季 · 剧集 2019 · 共 2 集 · 13 启程, 14",
				"星海旅人 特别篇 · 特别篇 2019 · 共 1 集 · 1 番外",
			}},
			{"英文原名，不区分大小写", "night LIGHTHOUSE", []string{"长夜灯塔 · 电影 2020 · 共 1 集 · 1"}},
			{"剧名命中排在原名命中之前，剧名再长也一样", "night", []string{
				"Night Watch · 剧集 2010 · 共 1 集 · 1",
				"长夜灯塔 · 电影 2020 · 共 1 集 · 1",
			}},
			{"英文词前缀匹配", "light", []string{"长夜灯塔 · 电影 2020 · 共 1 集 · 1"}},
			{"中文数字季号", "星海旅人 第二季", []string{"星海旅人 第2季 · 剧集 2019 · 共 2 集 · 13 启程, 14"}},
			{"英文季号", "星海旅人 Season 2", []string{"星海旅人 第2季 · 剧集 2019 · 共 2 集 · 13 启程, 14"}},
			{"英文特别篇", "星海旅人 Specials", []string{"星海旅人 特别篇 · 特别篇 2019 · 共 1 集 · 1 番外"}},
			{"带年份筛选同名剧", "星海旅人 2023", []string{"星海旅人 · 剧集 2023 · 共 1 集 · 1"}},
			{"跨字段组合（剧名 + 季标题）", "星海旅人 归航", []string{"星海旅人 第2季 · 剧集 2019 · 共 2 集 · 13 启程, 14"}},
			{"所有词都要命中", "星海旅人 灯塔", nil},
			{"切不出词", "・！", nil},
		}
		for _, tt := range tests {
			got, hasMore := searchSeasons(t, pool, service.SearchQuery{Keyword: tt.keyword, MaxSeasons: 50})
			if !slices.Equal(got, tt.want) || hasMore {
				t.Errorf("%s：Search(%q) = %q, hasMore %v\nwant %q", tt.name, tt.keyword, got, hasMore, tt.want)
			}
		}
	})
}

func TestSearchHasMore(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		seasons := make([]catalog.Season, 51)
		for i := range seasons {
			seasons[i] = testenv.Season(i+1, "", testenv.Episode(1, "", 1440))
		}
		testenv.SyncOnce(t, testenv.StartSync(t, pool, &testenv.FakeCatalog{Items: []catalog.Item{testenv.Item(testenv.TV("长篇连载", nil, seasons...))}}))

		for _, tt := range []struct {
			maxSeasons  int
			wantLen     int
			wantHasMore bool
		}{
			{50, 50, true},
			{51, 51, false},
		} {
			got, hasMore := searchSeasons(t, pool, service.SearchQuery{Keyword: "长篇连载", MaxSeasons: tt.maxSeasons})
			if len(got) != tt.wantLen || hasMore != tt.wantHasMore {
				t.Errorf("最多 %d 季：返回 %d 季，hasMore %v；want %d 季，hasMore %v", tt.maxSeasons, len(got), hasMore, tt.wantLen, tt.wantHasMore)
			}
			if len(got) > 0 && got[0] != "长篇连载 · 剧集 - · 共 1 集 · 1" {
				t.Errorf("最多 %d 季：第一季 = %q, want 第 1 季", tt.maxSeasons, got[0])
			}
		}
	})
}

// TestSearchSeasonEpisode 关键词里写明的季号、集号（catalog.ParseName）按季号、集号精确过滤，集号以参数优先；
// 按集号过滤时只返回有这一集的季，每季只带这一集，过滤在截断之前。季带着所属剧的标题，有原名时加上原名。
func TestSearchSeasonEpisode(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		testenv.SyncOnce(t, testenv.StartSync(t, pool, &testenv.FakeCatalog{Items: searchCatalog()}))
		episodeOne := []string{
			"星海旅人 · 剧集 2023 · 共 1 集 · 1",
			"星海旅人 · 电影 2019 · 共 1 集 · 1",
			"星海旅人 · 剧集 2019 · 共 2 集 · 1",
			"星海旅人 特别篇 · 特别篇 2019 · 共 1 集 · 1 番外",
			"星海旅人 · 剧集 - · 共 1 集 · 1",
			"星海旅人外传 · 剧集 2021 · 共 1 集 · 1",
		}
		secondSeason := "星海旅人 第2季 · 剧集 2019 · 共 2 集 · 13 启程, 14"
		episode13 := []string{"星海旅人 第2季 · 剧集 2019 · 共 2 集 · 13 启程"}
		tests := []struct {
			name    string
			q       service.SearchQuery
			want    []string
			hasMore bool
		}{
			{"集号参数", service.SearchQuery{Keyword: "星海旅人", Episode: new(1)}, episodeOne, false},
			{"截断之前过滤", service.SearchQuery{Keyword: "星海旅人", Episode: new(13), MaxSeasons: 1}, episode13, false},
			{"截断之后还有", service.SearchQuery{Keyword: "星海旅人", Episode: new(1), MaxSeasons: 2}, episodeOne[:2], true},
			{"没有这一集", service.SearchQuery{Keyword: "星海旅人", Episode: new(99)}, nil, false},
			{"关键词里的集号", service.SearchQuery{Keyword: "星海旅人 第13话"}, episode13, false},
			{"集号参数优先", service.SearchQuery{Keyword: "星海旅人 第13话", Episode: new(1)}, episodeOne, false},
			{"关键词里的季号", service.SearchQuery{Keyword: "星海旅人 第2季"}, []string{secondSeason}, false},
			{"关键词里的季号和集号", service.SearchQuery{Keyword: "星海旅人 S02E13"}, episode13, false},
			{"这一季没有这一集", service.SearchQuery{Keyword: "星海旅人 第2季 第1话"}, nil, false},
			// 电影唯一的一季也是第 1 季
			{"只写季号", service.SearchQuery{Keyword: "星海旅人 S01"}, []string{
				"星海旅人 · 剧集 2023 · 共 1 集 · 1",
				"星海旅人 · 电影 2019 · 共 1 集 · 1",
				"星海旅人 · 剧集 2019 · 共 2 集 · 1, 2",
				"星海旅人 · 剧集 - · 共 1 集 · 1",
				"星海旅人外传 · 剧集 2021 · 共 1 集 · 1",
			}, false},
			{"没有标题", service.SearchQuery{Keyword: "第2季 第13话"}, nil, false},
		}
		for _, tt := range tests {
			if tt.q.MaxSeasons == 0 {
				tt.q.MaxSeasons = 50
			}
			got, hasMore := searchSeasons(t, pool, tt.q)
			if !slices.Equal(got, tt.want) || hasMore != tt.hasMore {
				t.Errorf("%s：Search(%+v) = %q, hasMore %v\nwant %q, hasMore %v", tt.name, tt.q, got, hasMore, tt.want, tt.hasMore)
			}
		}

		// 按集号过滤时总集数不变
		svc := testenv.NewWithPool(t, pool).Dandan
		result, err := svc.Search(t.Context(), service.SearchQuery{Keyword: "星海旅人 S02E13", MaxSeasons: 50})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Seasons) != 1 || len(result.Seasons[0].Episodes) != 1 || result.Seasons[0].EpisodeCount != 2 {
			t.Errorf("Search(星海旅人 S02E13) = %+v, want 一季，带着一集，总集数 2", result.Seasons)
		}

		for keyword, want := range map[string][]string{
			"长夜灯塔":   {"长夜灯塔", "Night Lighthouse"},
			"星海旅人外传": {"星海旅人外传"},
		} {
			result, err := svc.Search(t.Context(), service.SearchQuery{Keyword: keyword, MaxSeasons: 50})
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Seasons) != 1 || !slices.Equal(result.Seasons[0].Titles, want) {
				t.Errorf("Search(%q) 的标题 = %+v, want 一季，标题 %q", keyword, result.Seasons, want)
			}
		}
	})
}

// TestSyncUpdatesSearchMetadata 同步更新一部剧的原名后，所有季（含未出现在本次同步里的季）搜索立即生效。
func TestSyncUpdatesSearchMetadata(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCatalog{}
		svc := testenv.StartSync(t, pool, src)
		starSea := testenv.TV("星海旅人", new(2019), testenv.Season(1, "", testenv.Episode(1, "", 1440)), testenv.Season(2, "归航篇", testenv.Episode(1, "", 1440)))
		starSea.OriginalTitle = "Star Voyager"
		src.Items = []catalog.Item{testenv.Item(starSea)}
		testenv.SyncOnce(t, svc)

		// 原名变了，这次目录源只给出第 1 季：第 2 季也能按新原名搜到
		starSea = testenv.TV("星海旅人", new(2019), testenv.Season(1, "", testenv.Episode(1, "", 1440)))
		starSea.OriginalTitle = "Star Traveler"
		src.Items = []catalog.Item{testenv.Item(starSea)}
		testenv.SyncOnce(t, svc)

		bothSeasons := []string{"星海旅人 · 剧集 2019 · 共 1 集 · 1", "星海旅人 第2季 · 剧集 2019 · 共 1 集 · 1"}
		for keyword, want := range map[string][]string{
			"Star Traveler": bothSeasons,
			"Star Voyager":  nil,
			"归航":            {"星海旅人 第2季 · 剧集 2019 · 共 1 集 · 1"}, // 这次没有给出的季保留原来的季标题
		} {
			if got, _ := searchSeasons(t, pool, service.SearchQuery{Keyword: keyword, MaxSeasons: 50}); !slices.Equal(got, want) {
				t.Errorf("Search(%q) = %q, want %q", keyword, got, want)
			}
		}
	})
}

// TestSearchBindingPriorityPreservesSeasonOrder 同一部剧第 2 季有绑定、第 1 季无绑定时，搜剧名仍应让第 1 季排在首位。
func TestSearchBindingPriorityPreservesSeasonOrder(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		testenv.SyncOnce(t, testenv.StartSync(t, pool, &testenv.FakeCatalog{Items: []catalog.Item{
			testenv.Item(testenv.TV("星海旅人", new(2019),
				testenv.Season(1, "", testenv.Episode(1, "", 1440)),
				testenv.Season(2, "", testenv.Episode(1, "", 1440)),
			)),
		}}))
		// 仅给第 2 季的第 1 集建立一条真实弹幕文件绑定
		var s2EpID int64
		if err := pool.QueryRow(t.Context(), `
			SELECT e.id
			FROM episodes e
			JOIN seasons se ON se.id = e.season_id
			WHERE se.number = 2 AND e.number = 1`).Scan(&s2EpID); err != nil {
			t.Fatal(err)
		}
		env := testenv.NewWithPool(t, pool)
		if _, err := env.Bindings.CreateFromFiles(t.Context(), s2EpID, []danmakufile.File{
			testenv.XMLFile("s2e1.xml", "10.0,1,25,16777215,1700000000,0,u1,101", "测试"),
		}); err != nil {
			t.Fatalf("CreateFromFiles: %v", err)
		}

		got, _ := searchSeasons(t, pool, service.SearchQuery{Keyword: "星海旅人", MaxSeasons: 50})
		want := []string{
			"星海旅人 · 剧集 2019 · 共 1 集 · 1",
			"星海旅人 第2季 · 剧集 2019 · 共 1 集 · 1",
		}
		if !slices.Equal(got, want) {
			t.Errorf("Search(星海旅人) = %q, want %q", got, want)
		}
	})
}

// TestSearchPgTrgmRecallAndRanking 在真实 PostgreSQL 18 上验证 pg_trgm 搜索的核心召回与排序行为：
// 去标点连写、词边界防误召回、相邻数字、日文新字体、跨字段连写、匹配等级优先于字段档位、原名长度公平与零命中容错。
func TestSearchPgTrgmRecallAndRanking(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		conan := testenv.TV("名侦探 柯南", new(1996), testenv.Season(1, "", testenv.Episode(1, "", 1440)))
		conan.OriginalTitle = "Conan"
		sword := testenv.TV("Sword Art", new(2012), testenv.Season(1, "", testenv.Episode(1, "", 1440)))
		sword.OriginalTitle = "剣の物語"
		longTitleExactOrig := testenv.TV("这是一个非常长的中文标题", new(2020), testenv.Season(1, "", testenv.Episode(1, "", 1440)))
		longTitleExactOrig.OriginalTitle = "Night Lighthouse"
		shortTitleLongOrig := testenv.TV("短", new(2020), testenv.Season(1, "", testenv.Episode(1, "", 1440)))
		shortTitleLongOrig.OriginalTitle = "Very Long Night Lighthouse Story"

		items := []catalog.Item{
			testenv.Item(testenv.TV("星海旅人", new(2019),
				testenv.Season(1, "", testenv.Episode(1, "", 1440)),
				testenv.Season(2, "归航篇", testenv.Episode(1, "", 1440)),
			)),
			testenv.Item(testenv.TV("星海旅人", nil, testenv.Season(1, "", testenv.Episode(1, "", 1440)))),
			testenv.Item(testenv.TV("星海旅人10", new(2024), testenv.Season(1, "", testenv.Episode(1, "", 1440)))),
			testenv.Item(testenv.TV("Overlord 10", new(2024), testenv.Season(1, "", testenv.Episode(1, "", 1440)))),
			testenv.Item(conan),
			testenv.Item(sword),
			testenv.Item(testenv.TV("葬送的芙莉莲", new(2023), testenv.Season(1, "", testenv.Episode(1, "", 1440)))),
			testenv.Item(testenv.TV("Frieren", new(2023), testenv.Season(1, "", testenv.Episode(1, "", 1440)))),
			testenv.Item(testenv.TV("Steins;Gate 0", new(2018), testenv.Season(1, "", testenv.Episode(1, "", 1440)))),
			testenv.Item(testenv.TV("R.E.D.", new(2010), testenv.Season(1, "", testenv.Episode(1, "", 1440)))),
			testenv.Item(testenv.TV("Re:Zero - Starting Life in Another World", new(2016), testenv.Season(1, "", testenv.Episode(1, "", 1440)))),
			testenv.Item(testenv.TV("China Story", new(2021), testenv.Season(1, "", testenv.Episode(1, "", 1440)))),
			testenv.Item(testenv.TV("Special A", new(2008), testenv.Season(1, "", testenv.Episode(1, "", 1440)))),
			testenv.Item(testenv.TV("Ranma 1/2", new(1989), testenv.Season(1, "", testenv.Episode(1, "", 1440)))),
			testenv.Item(testenv.TV("2020-2021 纪录片", new(2021), testenv.Season(1, "", testenv.Episode(1, "", 1440)))),
			testenv.Item(testenv.TV("The Starlight Moon", new(2020), testenv.Season(1, "", testenv.Episode(1, "", 1440)))),
			testenv.Item(testenv.TV("The Starlight Star", new(2020), testenv.Season(1, "", testenv.Episode(1, "", 1440)))),
			testenv.Item(testenv.TV("Lighthouse of the Long Night", new(2020), testenv.Season(1, "", testenv.Episode(1, "", 1440)))),
			testenv.Item(shortTitleLongOrig),
			testenv.Item(longTitleExactOrig),
		}
		highOrigSim := testenv.TV("魔法之旅", new(2022), testenv.Season(1, "", testenv.Episode(1, "", 1440)))
		highOrigSim.OriginalTitle = "Sousouno"
		lowTitleSim := testenv.TV("Sousouno Extra Story", new(2022), testenv.Season(1, "", testenv.Episode(1, "", 1440)))
		items = append(items, testenv.Item(highOrigSim), testenv.Item(lowTitleSim))
		testenv.SyncOnce(t, testenv.StartSync(t, pool, &testenv.FakeCatalog{Items: items}))

		tests := []struct {
			name    string
			keyword string
			want    []string
		}{
			{"带括号年份时精确年份排在无年份同名剧之前（防 NULLS FIRST 反转）", "星海旅人 (2019)", []string{
				"星海旅人 · 剧集 2019 · 共 1 集 · 1",
				"星海旅人 第2季 · 剧集 2019 · 共 1 集 · 1",
				"星海旅人 · 剧集 - · 共 1 集 · 1",
				"星海旅人10 · 剧集 2024 · 共 1 集 · 1",
			}},
			{"CJK 末尾数字不误命中更长数字（星海旅人1 不命中 星海旅人10）", "星海旅人1", []string{
				"星海旅人 · 剧集 2019 · 共 1 集 · 1",
				"星海旅人 · 剧集 - · 共 1 集 · 1",
			}},
			{"英文末尾数字不误命中更长数字（Overlord 1 不命中 Overlord 10）", "Overlord 1", nil},
			{"去空格连写命中带空格剧名", "名侦探柯南", []string{"名侦探 柯南 · 剧集 1996 · 共 1 集 · 1"}},
			{"去标点连写命中带后缀英文剧", "SteinsGate", []string{"Steins;Gate 0 · 剧集 2018 · 共 1 集 · 1"}},
			{"去标点连写命中短英文缩写剧名（R.E.D.）", "red", []string{"R.E.D. · 剧集 2010 · 共 1 集 · 1"}},
			{"去标点连写命中长英文剧前缀", "ReZero", []string{"Re:Zero - Starting Life in Another World · 剧集 2016 · 共 1 集 · 1"}},
			{"短英文单字不误命中单词内部", "in", []string{"Re:Zero - Starting Life in Another World · 剧集 2016 · 共 1 集 · 1"}},
			{"短英文多词不误命中单词内部", "on a", nil},
			{"含单数 Special 的正片剧名", "Special A", []string{"Special A · 剧集 2008 · 共 1 集 · 1"}},
			{"分隔符隔开的相邻数字", "Ranma 2", []string{"Ranma 1/2 · 剧集 1989 · 共 1 集 · 1"}},
			{"分隔符隔开的相邻年份", "2021", []string{"2020-2021 纪录片 · 剧集 2021 · 共 1 集 · 1"}},
			{"无空格跨字段连写", "星海旅人归航篇", []string{"星海旅人 第2季 · 剧集 2019 · 共 1 集 · 1"}},
			{"日文新字体归一", "剑の物语", []string{"Sword Art · 剧集 2012 · 共 1 集 · 1"}},
			{"整词命中优先于半词前缀", "Star", []string{
				"The Starlight Star · 剧集 2020 · 共 1 集 · 1",
				"The Starlight Moon · 剧集 2020 · 共 1 集 · 1",
				"Re:Zero - Starting Life in Another World · 剧集 2016 · 共 1 集 · 1",
			}},
			{"原名精确命中压过原名子串与主标题跨词弱命中", "Night Lighthouse", []string{
				"这是一个非常长的中文标题 · 剧集 2020 · 共 1 集 · 1",
				"短 · 剧集 2020 · 共 1 集 · 1",
				"Lighthouse of the Long Night · 剧集 2020 · 共 1 集 · 1",
			}},
			{"末尾无标注季号不存在时不误模糊召回第1季", "星海旅人3", nil},
			{"pg_trgm 容错：漏打助词", "葬送芙莉莲", []string{"葬送的芙莉莲 · 剧集 2023 · 共 1 集 · 1"}},
			{"pg_trgm 容错：错别字 1 字", "葬送的芙丽莲", []string{"葬送的芙莉莲 · 剧集 2023 · 共 1 集 · 1"}},
			{"pg_trgm 容错：英文拼写错 1 字母", "Frieran", []string{"Frieren · 剧集 2023 · 共 1 集 · 1"}},
			{"pg_trgm 容错：原名高相似度压过主标题低相似度", "Sousouna", []string{
				"魔法之旅 · 剧集 2022 · 共 1 集 · 1",
				"Sousouno Extra Story · 剧集 2022 · 共 1 集 · 1",
			}},
			{"不相关多词不误召回", "星海旅人 灯塔", nil},
		}
		for _, tt := range tests {
			got, _ := searchSeasons(t, pool, service.SearchQuery{Keyword: tt.keyword, MaxSeasons: 50})
			if !slices.Equal(got, tt.want) {
				t.Errorf("%s：Search(%q) = %q\nwant %q", tt.name, tt.keyword, got, tt.want)
			}
		}
	})
}
