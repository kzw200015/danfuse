package apitest

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/app"
	"github.com/kzw200015/danfuse/backend/internal/catalog"
	dandanhandler "github.com/kzw200015/danfuse/backend/internal/dandan/handler"
	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	healthhandler "github.com/kzw200015/danfuse/backend/internal/health/handler"
	healthsvc "github.com/kzw200015/danfuse/backend/internal/health/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/server"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	"github.com/kzw200015/danfuse/backend/internal/naming"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// 弹弹 API 的测试。插件契约测试按 jellyfin-danmaku 插件实际的调用方式原样重放请求，按插件的读法断言结果；
// 插件不调用的 search/anime、bangumi、match 按官方 Swagger 的结构断言。

// jellyfinOrigin 插件运行在 Jellyfin Web 的页面里，对 danfuse 的请求都是跨域的。
const jellyfinOrigin = "https://jellyfin.example.com"

// syncCatalog 用一次真实的同步把 items 写进 cfg 指向的库，搜索列由同步核心算出。
// 同步在 synctest 气泡里进行，连接池在气泡里创建和关闭。
func syncCatalog(t *testing.T, cfg *pgxpool.Config, items ...catalog.Item) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		svc := testenv.StartSync(t, dbtest.Open(t, cfg), &testenv.FakeCatalog{Items: items})
		if _, err := svc.Trigger(t.Context()); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if run, err := svc.LatestRun(t.Context()); err != nil || run == nil || run.Status != "succeeded" {
			t.Fatalf("同步没有成功：%+v, %v", run, err)
		}
	})
}

// pluginCatalog 契约测试用的目录。每个测试的库都从模板新建，同步按顺序写入，ID 从 1 开始（注释里标出）。
// 没有同名的剧：同名剧的自动匹配可能选错，是插件的已知限制。季都没有绑定。
func pluginCatalog() []catalog.Item {
	series := []*catalog.Series{
		{Type: naming.TypeTV, Title: "星海旅人", OriginalTitle: "ほしうみの旅人", Year: new(2019), Seasons: []catalog.Season{
			{Number: 1, Episodes: []catalog.Episode{{Number: 1, Title: "启程"}, {Number: 2, Title: "归航"}}}, // 季 1：集 1、2
			{Number: 2, Episodes: []catalog.Episode{{Number: 13, Title: "新的航程"}, {Number: 14}}},          // 季 2：集 3、4，集号接着第 1 季往下数
			{Number: 0, Title: "Specials", Episodes: []catalog.Episode{{Number: 1, Title: "番外"}}},        // 季 3：集 5
		}},
		{Type: naming.TypeTV, Title: "Night Watch", Year: new(2010), Seasons: []catalog.Season{
			{Number: 1, Episodes: []catalog.Episode{{Number: 1}, {Number: 2}}}, // 季 4：集 6、7
			{Number: 2, Episodes: []catalog.Episode{{Number: 1}}},              // 季 5：集 8
		}},
		{Type: naming.TypeMovie, Title: "长夜灯塔", OriginalTitle: "Night Lighthouse", Year: new(2020), Seasons: []catalog.Season{
			{Number: 1, Episodes: []catalog.Episode{{Number: 1}}}, // 季 6：集 9
		}},
		{Type: naming.TypeTV, Title: "无名之旅", Seasons: []catalog.Season{ // 没有年份
			{Number: 1, Episodes: []catalog.Episode{{Number: 1}}}, // 季 7：集 10
		}},
		{Type: naming.TypeTV, Title: "Steins;Gate", Year: new(2011), Seasons: []catalog.Season{
			{Number: 1, Episodes: []catalog.Episode{{Number: 1}}}, // 季 8：集 11
		}},
	}
	items := make([]catalog.Item, len(series))
	for i, s := range series {
		items[i] = catalog.Item{Name: s.Title, Series: s}
	}
	return items
}

// dandanServer 起完整的 HTTP 服务，弹弹 API 连到 pool。
func dandanServer(t *testing.T, pool *pgxpool.Pool, token string) *server.Server {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	env := testenv.NewWithPool(t, pool, fakeAdapter{})
	if token != "" {
		if err := env.Settings.UpdateDandanplay(t.Context(), token); err != nil {
			t.Fatalf("UpdateDandanplay(%q): %v", token, err)
		}
	}
	return newServerWithOptions(app.Handlers{
		Health: healthhandler.NewHandler(healthsvc.NewService(pool), log),
		Dandan: dandanhandler.NewHandler(env.Dandan, env.Settings.DandanplayToken, log),
	}, log, server.Options{
		PathRedactor: dandanhandler.NewPathRedactor(env.Settings.DandanplayToken).Redact,
	})
}

// newDandanServer 新建一个库，用同步写入 items，再起弹弹 API。要在同步之外补写数据（例如绑定和弹幕）时，
// 照这里的写法组合 dbtest.Config、syncCatalog、dbtest.Open 和 dandanServer，自己留着连接池。
func newDandanServer(t *testing.T, token string, items ...catalog.Item) *server.Server {
	t.Helper()
	cfg := dbtest.Config(t)
	syncCatalog(t, cfg, items...)
	return dandanServer(t, dbtest.Open(t, cfg), token)
}

// browserURL 插件直接把关键词拼进地址，不做 URL 编码（ede.js 的 getEpisodeInfo），由浏览器按 URL 标准处理：
// # 之后是片段，不发给服务端；查询串里空白、引号、尖括号和非 ASCII 字符按 UTF-8 百分号编码，& + = 原样保留。
func browserURL(raw string) string {
	raw, _, _ = strings.Cut(raw, "#")
	var b strings.Builder
	for _, c := range []byte(raw) {
		if c <= ' ' || c >= 0x7f || strings.IndexByte(`"'<>`, c) >= 0 {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// pluginGet 像插件在浏览器里那样发一个 GET：跨域，带 Accept 和浏览器自己加的 Accept-Encoding；
// header 是额外的请求头。返回响应和解压后的响应体。
func pluginGet(t *testing.T, srv *server.Server, target string, header http.Header) (*httptest.ResponseRecorder, []byte) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, browserURL(target), nil)
	req.Header.Set("Origin", jellyfinOrigin)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Encoding", "gzip, deflate, br")
	for k, vs := range header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	body := rec.Body.Bytes()
	if rec.Header().Get("Content-Encoding") == "gzip" {
		zr, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			t.Fatalf("GET %s: 响应不是 gzip：%v", target, err)
		}
		if body, err = io.ReadAll(zr); err != nil {
			t.Fatalf("GET %s: 解压响应：%v", target, err)
		}
	}
	return rec, body
}

// dandanPost 发一个带 JSON 请求体的 POST（match）：跨域，像浏览器里的客户端，不要求压缩。返回响应和响应体。
func dandanPost(t *testing.T, srv *server.Server, target, body string) (*httptest.ResponseRecorder, []byte) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, target, strings.NewReader(body))
	req.Header.Set("Origin", jellyfinOrigin)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec, rec.Body.Bytes()
}

// pluginAnime 插件从 search/episodes 的响应里读的字段。
type pluginAnime struct {
	AnimeID         int64  `json:"animeId"`
	AnimeTitle      string `json:"animeTitle"`
	Type            string `json:"type"`
	TypeDescription string `json:"typeDescription"`
	Episodes        []struct {
		EpisodeID    int64  `json:"episodeId"`
		EpisodeTitle string `json:"episodeTitle"`
	} `json:"episodes"`
}

// searchEpisodes 插件的搜索请求：base 后固定拼 /api/v2，关键词原样拼进查询串。
func searchEpisodes(t *testing.T, srv *server.Server, base, keyword string) []pluginAnime {
	t.Helper()
	rec, body := pluginGet(t, srv, base+"/api/v2/search/episodes?anime="+keyword, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("搜索 %q：status = %d, body %s", keyword, rec.Code, body)
	}
	var resp struct {
		Animes []pluginAnime `json:"animes"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("搜索 %q：响应不是 JSON：%s", keyword, body)
	}
	return resp.Animes
}

// jellyfinItem 插件从 Jellyfin 读到的正在播放的条目。
type jellyfinItem struct {
	SeriesName    string // 电影没有 SeriesName，插件用 Name
	OriginalTitle string
	Season        int // ParentIndexNumber，电影为 0
	Episode       int // IndexNumber，电影为 1
}

var episodeNumberPattern = regexp.MustCompile(`第(\d+)话`)

// pluginMatch 插件自动匹配一集（ede.js 的 getEpisodeInfo）：关键词取剧名，第 2 季起直接在后面拼季号；
// 搜不到时改用原名再搜一次，不带季号。选 animes[0]，按"集号 − initialep"作为下标取集，
// initialep 从首集标题的"第N话"解析，解析不到时为 1。返回选中的季和集，没有匹配上时为 0。
func pluginMatch(t *testing.T, srv *server.Server, base string, item jellyfinItem) (animeID, episodeID int64) {
	t.Helper()
	keyword := item.SeriesName
	if item.Season > 1 {
		keyword += strconv.Itoa(item.Season)
	}
	animes := searchEpisodes(t, srv, base, keyword)
	if len(animes) == 0 {
		animes = searchEpisodes(t, srv, base, item.OriginalTitle)
	}
	if len(animes) == 0 {
		return 0, 0
	}
	anime := animes[0]
	initialEp := 1
	if m := episodeNumberPattern.FindStringSubmatch(anime.Episodes[0].EpisodeTitle); m != nil {
		initialEp, _ = strconv.Atoi(m[1])
	}
	index := item.Episode - initialEp
	if item.Episode < initialEp {
		index = item.Episode - 1
	}
	if index+1 > len(anime.Episodes) {
		return anime.AnimeID, 0
	}
	return anime.AnimeID, anime.Episodes[index].EpisodeID
}

func TestPluginMatchesEpisode(t *testing.T) {
	t.Parallel()
	srv := newDandanServer(t, "", pluginCatalog()...)

	tests := []struct {
		name          string
		item          jellyfinItem
		wantAnimeID   int64
		wantEpisodeID int64
	}{
		{"第 1 季", jellyfinItem{"星海旅人", "ほしうみの旅人", 1, 2}, 1, 2},
		{"第 2 季起拼上季号，首集不是第 1 话", jellyfinItem{"星海旅人", "ほしうみの旅人", 2, 14}, 2, 4},
		{"剧名带空格，原样拼进地址", jellyfinItem{"Night Watch", "", 2, 1}, 5, 8},
		{"电影", jellyfinItem{"长夜灯塔", "Night Lighthouse", 0, 1}, 6, 9},
		// 例如 Jellyfin 里改了剧名、还没同步：插件改用原名再搜一次
		{"剧名搜不到时用原名回退", jellyfinItem{"星海の旅人", "ほしうみの旅人", 1, 1}, 1, 1},
		// 浏览器不转义 ;，表单编码里它也不是分隔符
		{"剧名带分号", jellyfinItem{"Steins;Gate", "", 1, 1}, 8, 11},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			animeID, episodeID := pluginMatch(t, srv, "/dandanplay", tt.item)
			if animeID != tt.wantAnimeID || episodeID != tt.wantEpisodeID {
				t.Errorf("选中季 %d 集 %d, want 季 %d 集 %d", animeID, episodeID, tt.wantAnimeID, tt.wantEpisodeID)
			}
		})
	}
}

// TestPluginManualSearch 手动选过的季，插件之后拿我们返回的 animeTitle 作为这一季其他集的关键词，要能搜回同一季。
// 列出的 animeTitle、typeDescription 的格式见 TestSearchEpisodesResponse，排序规则见 service 的 TestSearch。
func TestPluginManualSearch(t *testing.T) {
	t.Parallel()
	srv := newDandanServer(t, "", pluginCatalog()...)

	for _, tt := range []struct {
		keyword     string
		wantAnimeID int64
	}{
		{"星海旅人 特别篇", 3},
		{"星海旅人 第2季", 2},
		{"Night Watch 第2季", 5},
	} {
		t.Run(tt.keyword, func(t *testing.T) {
			animes := searchEpisodes(t, srv, "/dandanplay", tt.keyword)
			if len(animes) == 0 || animes[0].AnimeID != tt.wantAnimeID {
				t.Errorf("animes = %+v, want animes[0] 为季 %d", animes, tt.wantAnimeID)
			}
		})
	}
}

func TestSearchEpisodesResponse(t *testing.T) {
	t.Parallel()
	srv := newDandanServer(t, "", pluginCatalog()...)

	empty := `{"errorCode": 0, "success": true, "errorMessage": null, "errorDetail": null, "hasMore": false, "animes": []}`
	tests := []struct {
		name    string
		keyword string
		want    string
	}{
		{
			// 第 1 季为"剧名"，第 N 季为"剧名 第N季"，特别篇排在最后；集按集号升序，没有集标题时只写"第N话"
			"剧集", "星海旅人", `{"errorCode": 0, "success": true, "errorMessage": null, "errorDetail": null, "hasMore": false, "animes": [
				{"animeId": 1, "animeTitle": "星海旅人", "type": "tvseries", "typeDescription": "剧集 · 2019", "episodes": [
					{"episodeId": 1, "episodeTitle": "第1话 启程"}, {"episodeId": 2, "episodeTitle": "第2话 归航"}]},
				{"animeId": 2, "animeTitle": "星海旅人 第2季", "type": "tvseries", "typeDescription": "剧集 · 2019", "episodes": [
					{"episodeId": 3, "episodeTitle": "第13话 新的航程"}, {"episodeId": 4, "episodeTitle": "第14话"}]},
				{"animeId": 3, "animeTitle": "星海旅人 特别篇", "type": "tvspecial", "typeDescription": "特别篇 · 2019", "episodes": [
					{"episodeId": 5, "episodeTitle": "第1话 番外"}]}
			]}`,
		},
		{
			"电影", "长夜灯塔", `{"errorCode": 0, "success": true, "errorMessage": null, "errorDetail": null, "hasMore": false, "animes": [
				{"animeId": 6, "animeTitle": "长夜灯塔", "type": "movie", "typeDescription": "电影 · 2020", "episodes": [
					{"episodeId": 9, "episodeTitle": "第1话"}]}
			]}`,
		},
		{
			"没有年份时省略年份", "无名之旅", `{"errorCode": 0, "success": true, "errorMessage": null, "errorDetail": null, "hasMore": false, "animes": [
				{"animeId": 7, "animeTitle": "无名之旅", "type": "tvseries", "typeDescription": "剧集", "episodes": [
					{"episodeId": 10, "episodeTitle": "第1话"}]}
			]}`,
		},
		{"搜不到", "搜不到", empty},
		{"不足 2 个字符", "星", empty},
		{"去掉首尾空白后不足 2 个字符", " 星 ", empty},
		{"切不出词", "！？", empty},
		{"空关键词", "", empty},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, body := pluginGet(t, srv, "/dandanplay/api/v2/search/episodes?anime="+tt.keyword, nil)
			if rec.Code != http.StatusOK {
				t.Errorf("status = %d, want 200", rec.Code)
			}
			testutil.AssertJSON(t, body, tt.want)
		})
	}

	// 没有 anime 参数时 episode、tmdbId 不起作用
	for _, target := range []string{"/dandanplay/api/v2/search/episodes", "/dandanplay/api/v2/search/episodes?tmdbId=1&episode=1"} {
		_, body := pluginGet(t, srv, target, nil)
		testutil.AssertJSON(t, body, empty)
	}
}

// TestSearchEpisodesTMDBAndBoundPriority 验证弹弹搜索的简繁互搜、有绑定剧优先排序以及 tmdbId 精确过滤。
func TestSearchEpisodesTMDBAndBoundPriority(t *testing.T) {
	t.Parallel()
	env := testenv.New(t)
	testenv.SeedEpisodes(t, env.Pool)

	normTitle := catalog.SearchTextWords("進擊的巨人")
	if _, err := env.Pool.Exec(t.Context(), `UPDATE series SET title = '進擊的巨人', search_title = $1, tmdb_id = 1429 WHERE id = 1`, normTitle); err != nil {
		t.Fatal(err)
	}
	var unboundSeriesID, unboundSeasonID int64
	if err := env.Pool.QueryRow(t.Context(), `INSERT INTO series (type, title, search_title, tmdb_id) VALUES ('tv', '進擊的巨人', $1, 2429) RETURNING id`, normTitle).Scan(&unboundSeriesID); err != nil {
		t.Fatal(err)
	}
	if err := env.Pool.QueryRow(t.Context(), `INSERT INTO seasons (series_id, number) VALUES ($1, 1) RETURNING id`, unboundSeriesID).Scan(&unboundSeasonID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.Pool.Exec(t.Context(), `INSERT INTO episodes (season_id, number, title) VALUES ($1, 1, '第 1 集')`, unboundSeasonID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.Bindings.CreateFromFiles(t.Context(), 1, []danmakufile.File{
		testenv.XMLFile("ep1.xml", "10.0,1,25,16777215,1700000000,0,u1,101", "测试"),
	}); err != nil {
		t.Fatalf("CreateFromFiles: %v", err)
	}

	srv := dandanServer(t, env.Pool, "")

	// 简体关键词命中繁体剧名，且有绑定的季排在同名无绑定季前面
	animes := searchEpisodes(t, srv, "/dandanplay", "进击")
	if len(animes) < 2 || animes[0].AnimeID != 1 {
		t.Fatalf("有绑定的季应排在同名无绑定季前面，got = %+v", animes)
	}

	// anime + tmdbId 精确过滤（search/episodes 与 search/anime 共用）
	recHit, bodyHit := pluginGet(t, srv, "/dandanplay/api/v2/search/episodes?anime=進擊&tmdbId=1429", nil)
	if recHit.Code != http.StatusOK || !strings.Contains(string(bodyHit), "進擊的巨人") {
		t.Fatalf("dandan search tmdbId+繁简 got %d %s", recHit.Code, bodyHit)
	}
	recMiss, bodyMiss := pluginGet(t, srv, "/dandanplay/api/v2/search/episodes?tmdbId=999999", nil)
	if recMiss.Code != http.StatusOK || strings.Contains(string(bodyMiss), "進擊的巨人") {
		t.Fatalf("dandan search wrong tmdbId should be empty: %s", bodyMiss)
	}
	recAnimeHit, bodyAnimeHit := pluginGet(t, srv, "/dandanplay/api/v2/search/anime?tmdbId=1429", nil)
	if recAnimeHit.Code != http.StatusOK || !strings.Contains(string(bodyAnimeHit), `"animeId":1`) {
		t.Fatalf("dandan search/anime tmdbId got %d %s", recAnimeHit.Code, bodyAnimeHit)
	}
	recAnimeMiss, bodyAnimeMiss := pluginGet(t, srv, "/dandanplay/api/v2/search/anime?keyword=进击&tmdbId=999999", nil)
	if recAnimeMiss.Code != http.StatusOK || strings.Contains(string(bodyAnimeMiss), "進擊的巨人") {
		t.Fatalf("dandan search/anime wrong tmdbId should be empty: %s", bodyAnimeMiss)
	}
}

// TestSearchEpisodesEpisode episode 参数为正整数时交给搜索，只保留这一集，优先于 anime 里写明的集号；其他值的 episode 忽略。
// 关键词里的季号、集号怎样过滤见 service 的 TestSearchSeasonEpisode。
func TestSearchEpisodesEpisode(t *testing.T) {
	t.Parallel()
	srv := newDandanServer(t, "", pluginCatalog()...)

	secondSeason := func(episodes string) string {
		return `{"errorCode": 0, "success": true, "errorMessage": null, "errorDetail": null, "hasMore": false, "animes": [
			{"animeId": 2, "animeTitle": "星海旅人 第2季", "type": "tvseries", "typeDescription": "剧集 · 2019", "episodes": [` + episodes + `]}]}`
	}
	only13 := secondSeason(`{"episodeId": 3, "episodeTitle": "第13话 新的航程"}`)
	for _, tt := range []struct {
		query string
		want  string
	}{
		{"anime=星海旅人&episode=13", only13},
		{"anime=星海旅人 第1话&episode=13", only13},
		{"anime=星海旅人 第2季&episode=C1", secondSeason(`{"episodeId": 3, "episodeTitle": "第13话 新的航程"}, {"episodeId": 4, "episodeTitle": "第14话"}`)},
		{"anime=星海旅人 第2季&episode=0", secondSeason(`{"episodeId": 3, "episodeTitle": "第13话 新的航程"}, {"episodeId": 4, "episodeTitle": "第14话"}`)},
	} {
		t.Run(tt.query, func(t *testing.T) {
			_, body := pluginGet(t, srv, "/dandanplay/api/v2/search/episodes?"+tt.query, nil)
			testutil.AssertJSON(t, body, tt.want)
		})
	}
}

func TestSearchEpisodesHasMore(t *testing.T) {
	t.Parallel()
	seasons := make([]catalog.Season, 51)
	for i := range seasons {
		seasons[i] = catalog.Season{Number: i + 1, Episodes: []catalog.Episode{{Number: 1}}}
	}
	srv := newDandanServer(t, "", catalog.Item{Name: "长篇连载", Series: &catalog.Series{Type: naming.TypeTV, Title: "长篇连载", Seasons: seasons}})

	_, body := pluginGet(t, srv, "/dandanplay/api/v2/search/episodes?anime=长篇连载", nil)
	var resp struct {
		HasMore bool              `json:"hasMore"`
		Animes  []json.RawMessage `json:"animes"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Animes) != 50 || !resp.HasMore {
		t.Errorf("返回 %d 季，hasMore %v；want 50 季，hasMore true", len(resp.Animes), resp.HasMore)
	}

	// search/anime 的响应没有 hasMore，同样最多 50 季
	_, body = pluginGet(t, srv, "/dandanplay/api/v2/search/anime?keyword=长篇连载", nil)
	var animeResp struct {
		Animes []json.RawMessage `json:"animes"`
	}
	if err := json.Unmarshal(body, &animeResp); err != nil {
		t.Fatal(err)
	}
	if len(animeResp.Animes) != 50 {
		t.Errorf("search/anime 返回 %d 季，want 50", len(animeResp.Animes))
	}
}

// searchAnimeJSON search/anime 里的一个作品：目录里没有的海报、上映日期、评分、关注状态为固定的值。
func searchAnimeJSON(id int, title, animeType, typeDescription string, episodeCount int) string {
	return fmt.Sprintf(`{"animeId": %d, "bangumiId": "%d", "animeTitle": %q, "type": %q, "typeDescription": %q,
		"imageUrl": null, "startDate": null, "episodeCount": %d, "rating": 0, "isFavorited": false}`,
		id, id, title, animeType, typeDescription, episodeCount)
}

func TestSearchAnimeResponse(t *testing.T) {
	t.Parallel()
	srv := newDandanServer(t, "", pluginCatalog()...)

	animes := func(items ...string) string {
		return `{"errorCode": 0, "success": true, "errorMessage": null, "errorDetail": null, "animes": [` + strings.Join(items, ",") + `]}`
	}
	tests := []struct {
		name   string
		target string
		want   string
	}{
		{
			// 与 search/episodes 是同一个搜索：季的名称、类型、排序都相同，不带集，只给集数
			"剧集", "?keyword=星海旅人", animes(
				searchAnimeJSON(1, "星海旅人", "tvseries", "剧集 · 2019", 2),
				searchAnimeJSON(2, "星海旅人 第2季", "tvseries", "剧集 · 2019", 2),
				searchAnimeJSON(3, "星海旅人 特别篇", "tvspecial", "特别篇 · 2019", 1),
			),
		},
		{"电影", "?keyword=长夜灯塔", animes(searchAnimeJSON(6, "长夜灯塔", "movie", "电影 · 2020", 1))},
		{"没有年份时省略年份", "?keyword=无名之旅", animes(searchAnimeJSON(7, "无名之旅", "tvseries", "剧集", 1))},
		{"关键词带分号", "?keyword=Steins;Gate", animes(searchAnimeJSON(8, "Steins;Gate", "tvseries", "剧集 · 2011", 1))},
		{"type 按电影过滤命中", "?keyword=长夜灯塔&type=movie", animes(searchAnimeJSON(6, "长夜灯塔", "movie", "电影 · 2020", 1))},
		{"type 按剧集过滤排除电影", "?keyword=长夜灯塔&type=tvseries", animes()},
		{"type 按特别篇过滤", "?keyword=星海旅人&type=tvspecial", animes(searchAnimeJSON(3, "星海旅人 特别篇", "tvspecial", "特别篇 · 2019", 1))},
		{"未知 type 忽略", "?keyword=长夜灯塔&type=unknown", animes(searchAnimeJSON(6, "长夜灯塔", "movie", "电影 · 2020", 1))},
		// 只要有这一集的季，集数仍是总集数
		{"写明集号", "?keyword=星海旅人 第13话", animes(searchAnimeJSON(2, "星海旅人 第2季", "tvseries", "剧集 · 2019", 2))},
		{"搜不到", "?keyword=星海旅人 灯塔", animes()},
		{"不足 2 个字符（与 search/episodes 同一套关键词规则）", "?keyword=星", animes()},
		{"没有 keyword 参数", "?anime=星海旅人", animes()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, body := pluginGet(t, srv, "/dandanplay/api/v2/search/anime"+tt.target, nil)
			if rec.Code != http.StatusOK {
				t.Errorf("status = %d, want 200", rec.Code)
			}
			testutil.AssertJSON(t, body, tt.want)
		})
	}
}

// bangumiJSON 作品详情的响应：字段按官方 Swagger 一个不少，目录里没有的信息为固定的零值。
func bangumiJSON(id int, title, animeType, typeDescription string, episodes ...string) string {
	return fmt.Sprintf(`{"errorCode": 0, "success": true, "errorMessage": null, "errorDetail": null, "bangumi": {
		"animeId": %d, "bangumiId": "%d", "animeTitle": %q, "imageUrl": null, "searchKeyword": null,
		"isOnAir": false, "airDay": 0, "isFavorited": false, "isRestricted": false, "rating": 0,
		"type": %q, "typeDescription": %q, "titles": [], "seasons": [], "episodes": [%s],
		"summary": null, "intro": null, "metadata": [], "bangumiUrl": null, "userRating": 0, "favoriteStatus": null,
		"comment": null, "ratingDetails": {}, "relateds": [], "similars": [], "tags": [], "onlineDatabases": [], "trailers": []
	}}`, id, id, title, animeType, typeDescription, strings.Join(episodes, ","))
}

// bangumiEpisodeJSON 作品详情里的一集：集标题与 search/episodes 相同，episodeNumber 是集号。
func bangumiEpisodeJSON(id, number int, title string) string {
	return fmt.Sprintf(`{"seasonId": null, "episodeId": %d, "episodeTitle": %q, "episodeNumber": "%d", "lastWatched": null, "airDate": null}`,
		id, title, number)
}

func TestBangumiResponse(t *testing.T) {
	t.Parallel()
	srv := newDandanServer(t, "", pluginCatalog()...)

	for _, tt := range []struct {
		id   string
		want string
	}{
		{"2", bangumiJSON(2, "星海旅人 第2季", "tvseries", "剧集 · 2019",
			bangumiEpisodeJSON(3, 13, "第13话 新的航程"), bangumiEpisodeJSON(4, 14, "第14话"))},
		{"3", bangumiJSON(3, "星海旅人 特别篇", "tvspecial", "特别篇 · 2019", bangumiEpisodeJSON(5, 1, "第1话 番外"))},
		{"6", bangumiJSON(6, "长夜灯塔", "movie", "电影 · 2020", bangumiEpisodeJSON(9, 1, "第1话"))},
		{"7", bangumiJSON(7, "无名之旅", "tvseries", "剧集", bangumiEpisodeJSON(10, 1, "第1话"))},
	} {
		rec, body := pluginGet(t, srv, "/dandanplay/api/v2/bangumi/"+tt.id, nil)
		if rec.Code != http.StatusOK {
			t.Errorf("bangumi/%s: status = %d, want 200", tt.id, rec.Code)
		}
		testutil.AssertJSON(t, body, tt.want)
	}

	// 找不到作品：HTTP 200、success 为 false、bangumi 为 null。
	notFound := `{"errorCode": 404, "success": false, "errorMessage": "作品不存在", "errorDetail": null, "bangumi": null}`
	for _, id := range []string{"999999", "0", "-1", "10000000000000", "abc", "tmdb-movie-21832"} {
		rec, body := pluginGet(t, srv, "/dandanplay/api/v2/bangumi/"+id, nil)
		if rec.Code != http.StatusOK {
			t.Errorf("bangumi/%s: status = %d, want 200", id, rec.Code)
		}
		testutil.AssertJSON(t, body, notFound)
	}
}

// newCommentServer 契约测试用的目录（pluginCatalog）加上星海旅人第 1 集（集 1）的绑定与弹幕，起弹弹 API。
// 绑定与弹幕在同步之外补写。
func newCommentServer(t *testing.T) *server.Server {
	t.Helper()
	cfg := dbtest.Config(t)
	syncCatalog(t, cfg, pluginCatalog()...)
	pool := dbtest.Open(t, cfg)
	_, err := pool.Exec(t.Context(), `
		INSERT INTO bindings (episode_id, kind, title, offset_ms, danmaku_count) VALUES
			(1, 'remote', '星海旅人 / 第 1 话', 0, 4),   -- 绑定 1
			(1, 'remote', '星海旅人 启程', 10000, 3),    -- 绑定 2：失效，弹幕延后 10 秒
			(1, 'remote', '没有平台的弹幕源', 0, 1);     -- 绑定 3
		INSERT INTO binding_remotes (binding_id, episode_id, kind, adapter, ref, duration, status, last_fetched_at, fetch_attempted_at)
		SELECT b.id, b.episode_id, 'remote', v.adapter, v.ref, v.duration, v.status, b.created_at, b.created_at
		FROM bindings b
		JOIN (VALUES
			(1::bigint, 'bilibili', '{"kind": "video", "aid": 1, "page": 1}'::jsonb, 1420, 'active'),
			(2::bigint, 'bilibili', '{"kind": "episode", "epId": 2}'::jsonb, 1422, 'dead'),
			(3::bigint, 'fake', '{"name": "local"}'::jsonb, 1420, 'active')
		) AS v(id, adapter, ref, duration, status) ON v.id = b.id;
		INSERT INTO danmaku (binding_id, platform, source_id, time_ms, mode, color, text) VALUES
			(1, 'bilibili', '1983745621937266688', 0, 1, 16777215, '前排'),
			(1, 'bilibili', '102', 61000, 6, 15138834, '逆向'),
			(1, 'bilibili', '103', 120500, 4, 0, '底部'),
			(1, 'bilibili', '104', 130000, 5, 255, '顶部 &<>"'),
			(2, 'bilibili', '1983745621937266688', 0, 1, 16777215, '前排'), -- (platform, source_id) 与绑定 1 的那条相同；校正后相差 10 秒，只靠按 ID 去掉
			(2, 'bilibili', '201', 51500, 1, 0, '逆向'),                    -- 校正后 61.5 秒，与绑定 1 的那条相差 0.5 秒，按文本去掉
			(2, 'bilibili', '202', 300000, 1, 16777215, '失效绑定的弹幕'),
			(3, '', '1', 5000, 1, 0, '没有平台');`)
	if err != nil {
		t.Fatal(err)
	}
	return dandanServer(t, pool, "")
}

// pluginComment 插件从 comment 的响应里读出的一条弹幕。
type pluginComment struct {
	Time   float64 // 秒
	Mode   int
	Color  int
	Source string // 插件按用户名前缀分的来源
	Text   string
}

// pluginComments 插件取一集的弹幕（ede.js 的 getComments 与 preProcessDanmaku）：固定带 withRelated=true 和用户设置的
// chConvert，只读 comments[].p 和 m。p 按逗号拆成时间、模式、颜色、用户四段，时间按浮点数、模式和颜色按整数读出，
// 用户名前缀决定来源。插件只认模式 1、4、5、6，协议只定义了 1、4、5，出现别的模式时测试失败。
func pluginComments(t *testing.T, srv *server.Server, base string, episodeID int64) []pluginComment {
	t.Helper()
	target := fmt.Sprintf("%s/api/v2/comment/%d?withRelated=true&chConvert=1", base, episodeID)
	rec, body := pluginGet(t, srv, target, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: status = %d, body %s", target, rec.Code, body)
	}
	var resp struct {
		Comments []struct {
			P string `json:"p"`
			M string `json:"m"`
		} `json:"comments"`
	}
	if err := json.Unmarshal(body, &resp); err != nil || resp.Comments == nil {
		t.Fatalf("GET %s: 读不到 comments（插件会显示无弹幕）：%s", target, body)
	}

	var result []pluginComment
	for _, c := range resp.Comments {
		parts := strings.Split(c.P, ",")
		if len(parts) != 4 {
			t.Fatalf("p = %q，want 时间、模式、颜色、用户四段", c.P)
		}
		seconds, errTime := strconv.ParseFloat(parts[0], 64)
		mode, errMode := strconv.Atoi(parts[1])
		color, errColor := strconv.Atoi(parts[2])
		if err := errors.Join(errTime, errMode, errColor); err != nil {
			t.Fatalf("p = %q：%v", c.P, err)
		}
		if !slices.Contains([]int{1, 4, 5}, mode) {
			t.Errorf("p = %q：模式 %d，want 只有 1、4、5", c.P, mode)
		}
		result = append(result, pluginComment{Time: seconds, Mode: mode, Color: color, Source: pluginSource(parts[3]), Text: c.M})
	}
	return result
}

// pluginSource 插件按用户名前缀分来源：[BiliBili] 是 B 站，[Gamer] 是巴哈，不以 [ 开头的是弹弹，其余是其他。
func pluginSource(user string) string {
	switch {
	case strings.HasPrefix(user, "[BiliBili]"):
		return "B 站"
	case strings.HasPrefix(user, "[Gamer]"):
		return "巴哈"
	case !strings.HasPrefix(user, "["):
		return "弹弹"
	default:
		return "其他"
	}
}

// TestPluginComments 插件自动匹配到一集后取弹幕：所有绑定校正、去重后合并，B 站的弹幕归为 B 站来源，
// 失效绑定的弹幕照常输出，逆向弹幕输出为滚动。
func TestPluginComments(t *testing.T) {
	t.Parallel()
	srv := newCommentServer(t)

	_, episodeID := pluginMatch(t, srv, "/dandanplay", jellyfinItem{"星海旅人", "ほしうみの旅人", 1, 1})
	got := pluginComments(t, srv, "/dandanplay", episodeID)

	want := []pluginComment{
		{0, 1, 0xFFFFFF, "B 站", "前排"},
		{5, 1, 0, "弹弹", "没有平台"},
		{61, 1, 0xE70012, "B 站", "逆向"},
		{120.5, 4, 0, "B 站", "底部"},
		{130, 5, 0xFF, "B 站", `顶部 &<>"`},
		{310, 1, 0xFFFFFF, "B 站", "失效绑定的弹幕"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("集 %d 的弹幕 (-want +got):\n%s", episodeID, diff)
	}
}

func TestCommentResponse(t *testing.T) {
	t.Parallel()
	srv := newCommentServer(t)

	// cid 由平台与 UTF-8 source_id 算出，与 dandan/handler 的 cid 单元测试固定的值一致
	full := `{"count": 6, "comments": [
		{"cid": 5958626551780941, "p": "0.00,1,16777215,[BiliBili]", "m": "前排"},
		{"cid": 6166801254418204, "p": "5.00,1,0,", "m": "没有平台"},
		{"cid": 5824025486864859, "p": "61.00,1,15138834,[BiliBili]", "m": "逆向"},
		{"cid": 3024367248895955, "p": "120.50,4,0,[BiliBili]", "m": "底部"},
		{"cid": 8349189841501178, "p": "130.00,5,255,[BiliBili]", "m": "顶部 &<>\""},
		{"cid": 5456662389338178, "p": "310.00,1,16777215,[BiliBili]", "m": "失效绑定的弹幕"}
	]}`
	empty := `{"count": 0, "comments": []}`
	tests := []struct {
		name   string
		target string
		want   string
	}{
		{"插件的请求", "/comment/1?withRelated=true&chConvert=1", full},
		{"withRelated、from 忽略", "/comment/1?withRelated=false&from=5", full},
		{"没有参数", "/comment/1", full},
		{"没有绑定的集", "/comment/2", empty},
		{"不存在的集", "/comment/999999", empty},
		{"不是整数的 ID", "/comment/abc", empty},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, body := pluginGet(t, srv, "/dandanplay/api/v2"+tt.target, nil)
			if rec.Code != http.StatusOK {
				t.Errorf("status = %d, want 200", rec.Code)
			}
			testutil.AssertJSON(t, body, tt.want)
		})
	}
}

// TestCommentSingleBindingMultiPlatform 验证单个绑定内混有多个平台与非整数 UTF-8 source_id 时，
// comment 接口按每条弹幕自带平台输出前缀并采用统一 UTF-8 cid 算法。
func TestCommentSingleBindingMultiPlatform(t *testing.T) {
	t.Parallel()
	cfg := dbtest.Config(t)
	syncCatalog(t, cfg, pluginCatalog()...)
	pool := dbtest.Open(t, cfg)
	_, err := pool.Exec(t.Context(), `
		INSERT INTO bindings (episode_id, kind, title, danmaku_count) VALUES
			(2, 'remote', '单绑定多平台', 4); -- 绑定 1
		INSERT INTO binding_remotes (binding_id, episode_id, kind, adapter, ref, last_fetched_at, fetch_attempted_at)
		SELECT id, episode_id, 'remote', 'multi', '{"id":1}'::jsonb, created_at, created_at FROM bindings WHERE id = 1;
		INSERT INTO danmaku (binding_id, platform, source_id, time_ms, mode, color, text) VALUES
			(1, 'bilibili', '1', 1000, 1, 16777215, 'B站'),
			(1, 'animeko', '07eae9c6-c2a1-458a-b31f-af08f3010d23', 1500, 1, 16777215, 'Animeko弹幕'),
			(1, '', 'fp:deadbeef', 2000, 4, 0, '无平台指纹'),
			(1, 'other', '弹幕_1', 3000, 5, 255, '其他平台');`)
	if err != nil {
		t.Fatal(err)
	}
	srv := dandanServer(t, pool, "")

	rec, body := pluginGet(t, srv, "/dandanplay/api/v2/comment/2?withRelated=true", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, body)
	}
	want := `{"count": 4, "comments": [
		{"cid": 1015479446402330, "p": "1.00,1,16777215,[BiliBili]", "m": "B站"},
		{"cid": 8285726924729985, "p": "1.50,1,16777215,[Animeko]", "m": "Animeko弹幕"},
		{"cid": 1918217834184718, "p": "2.00,4,0,", "m": "无平台指纹"},
		{"cid": 762500012278671, "p": "3.00,5,255,", "m": "其他平台"}
	]}`
	testutil.AssertJSON(t, body, want)
}

// TestSearchAnimeBangumiComment 先搜作品、再取作品详情、再取弹幕：前一步给出的 ID 能用于下一步；
// 作品详情列出的集与 search/episodes 里同一季的集相同，集数与 search/anime 给出的一致。
func TestSearchAnimeBangumiComment(t *testing.T) {
	t.Parallel()
	srv := newCommentServer(t)

	_, body := pluginGet(t, srv, "/dandanplay/api/v2/search/anime?keyword=星海旅人", nil)
	var search struct {
		Animes []struct {
			AnimeID      int64  `json:"animeId"`
			BangumiID    string `json:"bangumiId"`
			EpisodeCount int    `json:"episodeCount"`
		} `json:"animes"`
	}
	if err := json.Unmarshal(body, &search); err != nil || len(search.Animes) == 0 {
		t.Fatalf("search/anime: %s", body)
	}
	anime := search.Animes[0]

	_, body = pluginGet(t, srv, "/dandanplay/api/v2/bangumi/"+anime.BangumiID, nil)
	var detail struct {
		Bangumi struct {
			AnimeID  int64 `json:"animeId"`
			Episodes []struct {
				EpisodeID    int64  `json:"episodeId"`
				EpisodeTitle string `json:"episodeTitle"`
			} `json:"episodes"`
		} `json:"bangumi"`
	}
	if err := json.Unmarshal(body, &detail); err != nil || detail.Bangumi.AnimeID != anime.AnimeID {
		t.Fatalf("bangumi/%s: %s", anime.BangumiID, body)
	}
	episodes := detail.Bangumi.Episodes
	if len(episodes) != anime.EpisodeCount {
		t.Errorf("作品详情有 %d 集，search/anime 给出 %d 集", len(episodes), anime.EpisodeCount)
	}
	for _, a := range searchEpisodes(t, srv, "/dandanplay", "星海旅人") {
		if a.AnimeID != anime.AnimeID {
			continue
		}
		if len(a.Episodes) != len(episodes) {
			t.Fatalf("search/episodes 有 %d 集，作品详情有 %d 集", len(a.Episodes), len(episodes))
		}
		for i, e := range a.Episodes {
			if e.EpisodeID != episodes[i].EpisodeID || e.EpisodeTitle != episodes[i].EpisodeTitle {
				t.Errorf("第 %d 集：search/episodes 为 %+v，作品详情为 %+v", i, e, episodes[i])
			}
		}
	}

	if got := pluginComments(t, srv, "/dandanplay", episodes[0].EpisodeID); len(got) != 6 {
		t.Errorf("集 %d 的弹幕有 %d 条，want 6", episodes[0].EpisodeID, len(got))
	}
}

// matchResultJSON match 的一个候选：作品与集的名称和格式同搜索结果，shift 为 0，没有海报。
func matchResultJSON(episodeID, animeID int, animeTitle, episodeTitle, animeType, typeDescription string) string {
	return fmt.Sprintf(`{"episodeId": %d, "animeId": %d, "animeTitle": %q, "episodeTitle": %q, "type": %q, "typeDescription": %q,
		"shift": 0, "imageUrl": null}`, episodeID, animeID, animeTitle, episodeTitle, animeType, typeDescription)
}

// TestMatch match 只按文件名识别：认出集号，其余部分交给搜索；候选唯一且标题与剧名或原名相同时 isMatched 为 true。
func TestMatch(t *testing.T) {
	t.Parallel()
	srv := newDandanServer(t, "", pluginCatalog()...)

	response := func(isMatched bool, matches ...string) string {
		return fmt.Sprintf(`{"errorCode": 0, "success": true, "errorMessage": null, "errorDetail": null, "isMatched": %v, "matches": [%s]}`,
			isMatched, strings.Join(matches, ","))
	}
	request := func(fileName string) string {
		return fmt.Sprintf(`{"fileName": %q, "fileSize": 0, "matchMode": "fileNameOnly", "fileHash": "123d05841b9456ccc7420b3f0bb21c3b", "videoDuration": 0}`, fileName)
	}
	firstEpisode := matchResultJSON(1, 1, "星海旅人", "第1话 启程", "tvseries", "剧集 · 2019")
	tests := []struct {
		name string
		body string
		want string
	}{
		{"剧名加季号和集号", request("星海旅人 S01E02"), response(true, matchResultJSON(2, 1, "星海旅人", "第2话 归航", "tvseries", "剧集 · 2019"))},
		{"集号接着上一季往下数", request("星海旅人 S02E13"), response(true, matchResultJSON(3, 2, "星海旅人 第2季", "第13话 新的航程", "tvseries", "剧集 · 2019"))},
		{"第 0 季是特别篇", request("星海旅人 S00E01"), response(true, matchResultJSON(5, 3, "星海旅人 特别篇", "第1话 番外", "tvspecial", "特别篇 · 2019"))},
		{"原名", request("ほしうみの旅人 S01E01"), response(true, firstEpisode)},
		{"标题带分号", request("Steins;Gate S01E01"), response(true, matchResultJSON(11, 8, "Steins;Gate", "第1话", "tvseries", "剧集 · 2011"))},
		{"不区分大小写", request("night watch S02E01"), response(true, matchResultJSON(8, 5, "Night Watch 第2季", "第1话", "tvseries", "剧集 · 2010"))},
		{"季号和集号分开写", request("星海旅人 第2季 第13话"), response(true, matchResultJSON(3, 2, "星海旅人 第2季", "第13话 新的航程", "tvseries", "剧集 · 2019"))},
		{"电影唯一的一季是第 1 季", request("长夜灯塔 S01E01"), response(true, matchResultJSON(9, 6, "长夜灯塔", "第1话", "movie", "电影 · 2020"))},
		{"官方默认的匹配模式同样按文件名", `{"fileName": "星海旅人 S01E01", "fileHash": "658d05841b9456ccc7420b3f0bb21c3b", "fileSize": 1073741824}`, response(true, firstEpisode)},
		// 搜索命中的是剧名中的一段：候选唯一也不算确定
		{"标题只是剧名的一段", request("旅人 S01E01"), response(false, firstEpisode)},
		// 只有集号时，这部剧有这一集的季都是候选，按搜索的排序
		{"只有集号", request("星海旅人 第1话"), response(false, firstEpisode, matchResultJSON(5, 3, "星海旅人 特别篇", "第1话 番外", "tvspecial", "特别篇 · 2019"))},
		{"这一季没有这一集", request("星海旅人 S02E01"), response(false)},
		{"没有这一季", request("Night Watch S03E01"), response(false)},
		{"电影名无集号直接匹配电影", request("长夜灯塔"), response(true, matchResultJSON(9, 6, "长夜灯塔", "第1话", "movie", "电影 · 2020"))},
		{"字幕组标签文件名匹配", request("[LoliHouse] 星海旅人 / ほしうみの旅人 - 13 [WebRip 1080p HEVC-10bit AAC].mkv"), response(true, matchResultJSON(3, 2, "星海旅人 第2季", "第13话 新的航程", "tvseries", "剧集 · 2019"))},
		{"只按 hash 匹配", `{"fileName": "星海旅人 S01E01", "fileHash": "658d05841b9456ccc7420b3f0bb21c3b", "matchMode": "hashOnly"}`, response(false)},
		{"没有文件名", `{}`, response(false)},
		{"空请求体", ``, response(false)},
		{"不是 JSON", `不是 JSON`, response(false)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, got := dandanPost(t, srv, "/dandanplay/api/v2/match", tt.body)
			if rec.Code != http.StatusOK {
				t.Errorf("status = %d, want 200", rec.Code)
			}
			testutil.AssertJSON(t, got, tt.want)
		})
	}
}

func TestRelated(t *testing.T) {
	t.Parallel()
	srv := newDandanServer(t, "", pluginCatalog()...)

	// 插件只读 relateds[].url，为空就不会再调 extcomment
	for _, target := range []string{"/dandanplay/api/v2/related/1", "/dandanplay/api/v2/related/999999"} {
		rec, body := pluginGet(t, srv, target, nil)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s: status = %d, want 200", target, rec.Code)
		}
		testutil.AssertJSON(t, body, `{"errorCode": 0, "success": true, "errorMessage": null, "errorDetail": null, "relateds": []}`)
	}
}

func TestDandanUnregisteredEndpoints(t *testing.T) {
	t.Parallel()
	srv := newDandanServer(t, "", pluginCatalog()...)

	for _, target := range []string{
		"/dandanplay/api/v2/extcomment?chConvert=0&url=https://www.bilibili.com/video/BV1xx411c7XX",
		"/dandanplay/api/v2/search/tmdb?keyword=星海旅人",
		"/dandanplay/api/v2/bangumi/bgmtv/975",
	} {
		rec, body := pluginGet(t, srv, target, nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: status = %d, want 404", target, rec.Code)
		}
		testutil.AssertJSON(t, body, `{"code": 1, "message": "资源不存在", "data": null}`) // 前缀下没命中的路由走全局处理
	}
	if rec, body := dandanPost(t, srv, "/dandanplay/api/v2/match/batch", `{"requests": []}`); rec.Code != http.StatusNotFound {
		t.Errorf("POST match/batch: status = %d, want 404, body %s", rec.Code, body)
	}
}

// dandanGets 注册了的 GET 接口，各取一个有结果的请求。
var dandanGets = []string{
	"/dandanplay/api/v2/search/episodes?anime=星海旅人",
	"/dandanplay/api/v2/search/anime?keyword=星海旅人",
	"/dandanplay/api/v2/bangumi/1",
	"/dandanplay/api/v2/comment/1?withRelated=true&chConvert=1",
	"/dandanplay/api/v2/related/1",
}

func TestDandanCORS(t *testing.T) {
	t.Parallel()
	srv := newDandanServer(t, "", pluginCatalog()...)

	// 带 Origin 的请求（浏览器的跨域请求都带），响应都带 Access-Control-Allow-Origin，包括出错的
	for _, target := range append(slices.Clone(dandanGets), "/dandanplay/api/v2/extcomment") {
		if rec, _ := pluginGet(t, srv, target, nil); rec.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("GET %s: Access-Control-Allow-Origin = %q, want *", target, rec.Header().Get("Access-Control-Allow-Origin"))
		}
	}
	if rec, _ := dandanPost(t, srv, "/dandanplay/api/v2/match", `{}`); rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("POST match: Access-Control-Allow-Origin = %q, want *", rec.Header().Get("Access-Control-Allow-Origin"))
	}

	// 插件设置了 User-Agent 请求头，保留它的浏览器会先发预检；POST JSON 请求体（match）也要先预检
	type preflight struct{ target, method, headers string }
	preflights := []preflight{{"/dandanplay/api/v2/match", http.MethodPost, "content-type"}}
	for _, target := range dandanGets {
		preflights = append(preflights, preflight{target, http.MethodGet, "user-agent"})
	}
	for _, tt := range preflights {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodOptions, browserURL(tt.target), nil)
		req.Header.Set("Origin", jellyfinOrigin)
		req.Header.Set("Access-Control-Request-Method", tt.method)
		req.Header.Set("Access-Control-Request-Headers", tt.headers)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)

		if rec.Code != http.StatusNoContent {
			t.Errorf("OPTIONS %s: status = %d, want 204", tt.target, rec.Code)
		}
		h := rec.Header()
		if got := strings.ReplaceAll(h.Get("Access-Control-Allow-Methods"), " ", ""); got != "GET,POST,OPTIONS" {
			t.Errorf("OPTIONS %s: Allow-Methods = %q, want GET, POST, OPTIONS", tt.target, h.Get("Access-Control-Allow-Methods"))
		}
		for name, want := range map[string]string{
			"Access-Control-Allow-Origin":      "*",
			"Access-Control-Allow-Headers":     tt.headers, // 回显请求的 Access-Control-Request-Headers
			"Access-Control-Max-Age":           "86400",
			"Access-Control-Allow-Credentials": "",
		} {
			if got := h.Get(name); got != want {
				t.Errorf("OPTIONS %s: %s = %q, want %q", tt.target, name, got, want)
			}
		}
	}

	// 管理 API 不加 CORS
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/livez", nil)
	req.Header.Set("Origin", jellyfinOrigin)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); rec.Code != http.StatusOK || got != "" {
		t.Errorf("GET /api/livez: status = %d, Access-Control-Allow-Origin = %q, want 200 且没有 CORS 头", rec.Code, got)
	}
}

func TestDandanGzip(t *testing.T) {
	t.Parallel()
	srv := newCommentServer(t)

	for _, target := range dandanGets {
		rec, body := pluginGet(t, srv, target, nil)
		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Errorf("GET %s: Content-Encoding = %q, want gzip", target, got)
		}
		if !json.Valid(body) {
			t.Errorf("GET %s: 解压后不是 JSON：%s", target, body)
		}
	}
}

func TestDandanToken(t *testing.T) {
	t.Parallel()
	srv := newDandanServer(t, "s3cret", pluginCatalog()...)

	if animeID, episodeID := pluginMatch(t, srv, "/dandanplay/s3cret", jellyfinItem{"星海旅人", "", 2, 13}); animeID != 2 || episodeID != 3 {
		t.Errorf("带 token 的地址：选中季 %d 集 %d, want 季 2 集 3", animeID, episodeID)
	}
	for _, target := range []string{"/dandanplay/s3cret/api/v2/related/1", "/dandanplay/s3cret/api/v2/bangumi/1"} {
		if rec, _ := pluginGet(t, srv, target, nil); rec.Code != http.StatusOK {
			t.Errorf("GET %s: status = %d, want 200", target, rec.Code)
		}
	}
	if rec, _ := dandanPost(t, srv, "/dandanplay/s3cret/api/v2/match", `{}`); rec.Code != http.StatusOK {
		t.Errorf("带 token 的 match: status = %d, want 200", rec.Code)
	}
	if rec, _ := dandanPost(t, srv, "/dandanplay/api/v2/match", `{}`); rec.Code != http.StatusNotFound {
		t.Errorf("不带 token 的 match: status = %d, want 404", rec.Code)
	}
	for _, target := range []string{
		"/dandanplay/api/v2/search/episodes?anime=星海旅人",
		"/dandanplay/wrong/api/v2/search/episodes?anime=星海旅人",
		"/dandanplay/S3CRET/api/v2/related/1",
		"/dandanplay/s3cre/api/v2/related/1",
	} {
		rec, body := pluginGet(t, srv, target, nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: status = %d, want 404", target, rec.Code)
		}
		testutil.AssertJSON(t, body, `{"code": 1, "message": "资源不存在", "data": null}`)
	}
}

// TestDandanIgnoresAppHeaders 官方的鉴权头（插件默认的 CORS 代理会注入）一律忽略，带与不带响应相同。
func TestDandanIgnoresAppHeaders(t *testing.T) {
	t.Parallel()
	srv := newCommentServer(t)
	appHeaders := http.Header{
		"X-AppId":     {"app"},
		"X-AppSecret": {"secret"},
		"X-Timestamp": {"1759536000"},
		"X-Signature": {"c2lnbmF0dXJl"},
	}

	for _, target := range dandanGets {
		plain, plainBody := pluginGet(t, srv, target, nil)
		withApp, withAppBody := pluginGet(t, srv, target, appHeaders)
		if withApp.Code != plain.Code || !bytes.Equal(withAppBody, plainBody) {
			t.Errorf("GET %s: 带 X-App* 头时 %d %s\n不带时 %d %s", target, withApp.Code, withAppBody, plain.Code, plainBody)
		}
	}
}

// TestDandanServerError 服务端故障返回 500 和弹弹play 结构的响应体（各接口按官方 Swagger 的 schema），
// 按全局 errorHandler 的字段记日志；日志里的路由与请求日志里的 path 都不含 token。
func TestDandanServerError(t *testing.T) {
	t.Parallel()
	const token = "s3cret"
	pool := dbtest.Pool(t)
	env := testenv.NewWithPool(t, pool, fakeAdapter{})
	pool.Close() // 数据库不可用

	tests := []struct {
		target    string
		post      string // 不为空时发 POST，这是请求体
		wantRoute string
		wantBody  string
	}{
		{
			"/match", `{"fileName": "星海旅人 S01E01"}`, "/dandanplay/{token}/api/v2/match",
			`{"errorCode": 1, "success": false, "errorMessage": "服务器内部错误", "errorDetail": null, "isMatched": false, "matches": []}`,
		},
		{
			"/search/episodes?anime=星海旅人", "", "/dandanplay/{token}/api/v2/search/episodes",
			`{"errorCode": 1, "success": false, "errorMessage": "服务器内部错误", "errorDetail": null, "hasMore": false, "animes": []}`,
		},
		{
			"/search/anime?keyword=星海旅人", "", "/dandanplay/{token}/api/v2/search/anime",
			`{"errorCode": 1, "success": false, "errorMessage": "服务器内部错误", "errorDetail": null, "animes": []}`,
		},
		{
			"/bangumi/1", "", "/dandanplay/{token}/api/v2/bangumi/{bangumiId}",
			`{"errorCode": 1, "success": false, "errorMessage": "服务器内部错误", "errorDetail": null, "bangumi": null}`,
		},
		// 官方的 CommentResponseV2 只有 count 和 comments，不加 success、errorCode
		{"/comment/1?withRelated=true&chConvert=1", "", "/dandanplay/{token}/api/v2/comment/{episodeId}", `{"count": 0, "comments": []}`},
	}
	for _, tt := range tests {
		t.Run(tt.wantRoute, func(t *testing.T) {
			var logs bytes.Buffer
			log := newJSONLogger(&logs)
			srv := newServerWithOptions(app.Handlers{
				Health: healthhandler.NewHandler(healthsvc.NewService(pool), log),
				Dandan: dandanhandler.NewHandler(env.Dandan, dandanhandler.StaticToken(token), log),
			}, log, server.Options{
				PathRedactor: dandanhandler.NewPathRedactor(dandanhandler.StaticToken(token)).Redact,
			})

			target := "/dandanplay/" + token + "/api/v2" + tt.target
			method := http.MethodGet
			var rec *httptest.ResponseRecorder
			var body []byte
			if tt.post != "" {
				method = http.MethodPost
				rec, body = dandanPost(t, srv, target, tt.post)
			} else {
				rec, body = pluginGet(t, srv, target, nil)
			}

			if rec.Code != http.StatusInternalServerError {
				t.Errorf("status = %d, want 500", rec.Code)
			}
			testutil.AssertJSON(t, body, tt.wantBody)
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
				t.Errorf("Access-Control-Allow-Origin = %q, want *", got)
			}

			entry := decodeErrorLogEntry(t, logs.String())
			if want := rec.Header().Get("X-Request-Id"); entry.Level != "ERROR" || entry.RequestID == "" || entry.RequestID != want ||
				entry.Method != method || entry.Route != tt.wantRoute || entry.Error == "" {
				t.Errorf("日志 = %+v, want ERROR、request_id %q、%s、路由模式 %s 和错误链", entry, want, method, tt.wantRoute)
			}
			if strings.Contains(logs.String(), token) {
				t.Errorf("日志里出现了 token：%s", logs.String())
			}
		})
	}
}
