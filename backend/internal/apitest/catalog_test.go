package apitest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/app"
	bindinghandler "github.com/kzw200015/danfuse/backend/internal/binding/handler"
	cataloghandler "github.com/kzw200015/danfuse/backend/internal/catalog/handler"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/server"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	seasonbindinghandler "github.com/kzw200015/danfuse/backend/internal/seasonbinding/handler"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// uploadLimits 上传弹幕文件的上限：单集上传的与默认值一致（TestFileBindingUploadErrors 断言这几个数）；
// 按季上传的比默认值小（上传文件夹的用例断言），免得测试发出几百 MB 的请求，又与单集上传的不同，能看出用的是哪组。
var uploadLimits = config.DanmakuFile{MaxFiles: 50, MaxFileMB: 10, MaxUploadMB: 50, SeasonMaxFiles: 60, SeasonMaxUploadMB: 60}

// catalogServer 起完整的 HTTP 服务，目录、绑定与季绑定接口连到 pool，源适配器只注册了 fakeAdapter；季绑定的后台循环不运行。
func catalogServer(t *testing.T, pool *pgxpool.Pool) *server.Server {
	t.Helper()
	env := testenv.NewWithPool(t, pool, &fakeAdapter{})
	return newServer(app.Handlers{
		Catalog:       cataloghandler.NewHandler(env.Catalog),
		Binding:       bindinghandler.NewHandler(env.Bindings, bindinghandler.StaticUploadLimits(uploadLimits)),
		SeasonBinding: seasonbindinghandler.NewHandler(env.SeasonBindings, seasonbindinghandler.StaticUploadLimits(uploadLimits)),
	}, nil)
}

// posterPNG 种子目录里星海旅人的内联海报及其版本哈希（SHA-256 前 16 位 hex）。
var (
	posterPNG     = []byte("\x89PNG\r\n\x1a\n星海旅人的海报")
	posterPNGHash = func() string {
		sum := sha256.Sum256(posterPNG)
		return hex.EncodeToString(sum[:8])
	}()
)

// seedCatalog 写入一个小目录和几个绑定。每个测试的库都从模板新建，ID 从 1 开始，按插入顺序分配（注释里标出）。
// 季和集故意不按编号顺序插入，用来检查接口按编号排序，而不是按 ID。
func seedCatalog(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	_, err := pool.Exec(t.Context(), `
		INSERT INTO series (type, title, original_title, year, premiere_date, tmdb_id, catalog_source_id, poster_content_type, poster_data, poster_sha256) VALUES
			('tv', '星海旅人', 'Star Voyager', 2019, '2019-04-06', 60735, 'jf-1', 'image/png', $1, sha256($1)), -- 剧 1：有首播日期、TMDB ID、海报、目录源 ID
			('movie', '长夜灯塔', NULL, 2020, NULL, NULL, NULL, NULL, NULL, NULL),                             -- 剧 2：没有首播日期、TMDB ID、海报、目录源 ID
			('tv', '空无一季', NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL)                                 -- 剧 3：没有季
	`, posterPNG)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(t.Context(), `
		INSERT INTO seasons (series_id, number, title, bangumi_subject_id) VALUES
			(1, 1, '第 1 季', 400101), -- 季 1
			(1, 0, NULL, NULL),       -- 季 2：特别篇
			(1, 2, '第 2 季', 400102), -- 季 3：没有集
			(2, 1, NULL, 400201);     -- 季 4
		INSERT INTO episodes (season_id, number, title, duration, bangumi_episode_id) VALUES
			(1, 2, '归航', 1440, 800102), -- 集 1
			(1, 1, '启程', 1420, 800101), -- 集 2
			(2, 1, NULL, NULL, NULL),     -- 集 3
			(4, 1, NULL, 5400, NULL);     -- 集 4
		-- 集 1 有两个绑定（一个失效），集 3 的绑定失效，集 2 没有绑定
		INSERT INTO bindings (episode_id, kind, title, offset_ms, danmaku_count, max_time_ms) VALUES
			(1, 'remote', '弹幕源 a', 1500, 2, 1500),  -- 绑定 1
			(1, 'remote', '弹幕源 b', 0, 0, 0),        -- 绑定 2
			(3, 'remote', '弹幕源 c', 0, 0, 0),        -- 绑定 3
			(4, 'remote', '弹幕源 d', -2000, 0, 0);    -- 绑定 4
		INSERT INTO binding_remotes (binding_id, episode_id, kind, adapter, ref, duration, status, last_fetched_at, fetch_attempted_at)
		SELECT b.id, b.episode_id, 'remote', 'fake', v.ref, v.duration, v.status, '2026-01-01T00:00:00Z'::timestamptz, '2026-01-01T00:00:00Z'::timestamptz
		FROM bindings b
		JOIN (VALUES
			(1::bigint, '{"name": "a"}'::jsonb, 1440, 'active'),
			(2::bigint, '{"name": "b"}'::jsonb, 1380, 'dead'),
			(3::bigint, '{"name": "c"}'::jsonb, 600, 'dead'),
			(4::bigint, '{"name": "d"}'::jsonb, 5400, 'active')
		) AS v(id, ref, duration, status) ON v.id = b.id;
		INSERT INTO danmaku (binding_id, platform, source_id, time_ms, mode, color, text) VALUES
			(1, '', '1', 0, 1, 0, '前排'),
			(1, '', '2', 1500, 1, 16777215, '来了');
	`)
	if err != nil {
		t.Fatal(err)
	}
}

func TestListSeries(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	srv := catalogServer(t, pool)

	if _, _, data := call(t, srv, http.MethodGet, "/api/series", "", http.StatusOK); string(data) != "[]" {
		t.Errorf("目录为空时 = %s, want []", data)
	}

	seedCatalog(t, pool)
	_, _, data := call(t, srv, http.MethodGet, "/api/series", "", http.StatusOK)
	testutil.AssertJSON(t, data, fmt.Sprintf(`[
		{"id": 1, "type": "tv", "title": "星海旅人", "originalTitle": "Star Voyager", "year": 2019, "premiereDate": "2019-04-06", "tmdbId": 60735,
		 "posterHash": %q, "seasonCount": 3, "episodeCount": 3,
		 "boundEpisodeCount": 2, "bindingCount": 3, "deadSourceCount": 2, "seasonBindingFailureCount": 0, "following": false},
		{"id": 2, "type": "movie", "title": "长夜灯塔", "originalTitle": null, "year": 2020, "premiereDate": null, "tmdbId": null,
		 "posterHash": null, "seasonCount": 1, "episodeCount": 1,
		 "boundEpisodeCount": 1, "bindingCount": 1, "deadSourceCount": 0, "seasonBindingFailureCount": 0, "following": false},
		{"id": 3, "type": "tv", "title": "空无一季", "originalTitle": null, "year": null, "premiereDate": null, "tmdbId": null,
		 "posterHash": null, "seasonCount": 0, "episodeCount": 0,
		 "boundEpisodeCount": 0, "bindingCount": 0, "deadSourceCount": 0, "seasonBindingFailureCount": 0, "following": false}
	]`, posterPNGHash))
}

func TestGetSeries(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	seedCatalog(t, pool)
	srv := catalogServer(t, pool)

	tests := []struct {
		target string
		want   string
	}{
		// 季按季号、集按集号、绑定按创建顺序排序；没有集的季、没有季的剧、没有绑定的集输出空数组。
		// 绑定的弹幕源链接和标签由适配器生成，不输出 ref 和 contentVersion；剧的链接由目录源按目录源 ID 生成，没有目录源 ID 时为 null
		{"/api/series/1", fmt.Sprintf(`{
			"id": 1, "type": "tv", "title": "星海旅人", "originalTitle": "Star Voyager", "year": 2019, "premiereDate": "2019-04-06", "tmdbId": 60735, "posterHash": %q,
			"sourceLink": {"url": "https://catalog.test/jf-1", "label": "假目录源"},
			"seasons": [
				{"id": 2, "number": 0, "title": null, "bangumiSubjectId": null, "seasonBindings": [], "episodes": [
					{"id": 3, "number": 1, "title": null, "duration": null, "bangumiEpisodeId": null, "bindings": [
						{"id": 3, "kind": "remote", "adapter": "fake", "sourceUrl": "https://fake.test/c", "sourceLabel": "假弹幕源 c",
						 "title": "弹幕源 c", "duration": 600, "offset": 0, "status": "dead", "contentVersion": 0, "danmakuCount": 0, "maxTimeMs": 0, "seasonBindingId": null,
						 "lastFetchedAt": "2026-01-01T00:00:00Z", "fetchAttemptedAt": "2026-01-01T00:00:00Z", "lastError": null}
					]}
				]},
				{"id": 1, "number": 1, "title": "第 1 季", "bangumiSubjectId": 400101, "seasonBindings": [], "episodes": [
					{"id": 2, "number": 1, "title": "启程", "duration": 1420, "bangumiEpisodeId": 800101, "bindings": []},
					{"id": 1, "number": 2, "title": "归航", "duration": 1440, "bangumiEpisodeId": 800102, "bindings": [
						{"id": 1, "kind": "remote", "adapter": "fake", "sourceUrl": "https://fake.test/a", "sourceLabel": "假弹幕源 a",
						 "title": "弹幕源 a", "duration": 1440, "offset": 1.5, "status": "active", "contentVersion": 0, "danmakuCount": 2, "maxTimeMs": 1500, "seasonBindingId": null,
						 "lastFetchedAt": "2026-01-01T00:00:00Z", "fetchAttemptedAt": "2026-01-01T00:00:00Z", "lastError": null},
						{"id": 2, "kind": "remote", "adapter": "fake", "sourceUrl": "https://fake.test/b", "sourceLabel": "假弹幕源 b",
						 "title": "弹幕源 b", "duration": 1380, "offset": 0, "status": "dead", "contentVersion": 0, "danmakuCount": 0, "maxTimeMs": 0, "seasonBindingId": null,
						 "lastFetchedAt": "2026-01-01T00:00:00Z", "fetchAttemptedAt": "2026-01-01T00:00:00Z", "lastError": null}
					]}
				]},
				{"id": 3, "number": 2, "title": "第 2 季", "bangumiSubjectId": 400102, "seasonBindings": [], "episodes": []}
			]
		}`, posterPNGHash)},
		{"/api/series/2", `{
			"id": 2, "type": "movie", "title": "长夜灯塔", "originalTitle": null, "year": 2020, "premiereDate": null, "tmdbId": null, "posterHash": null,
			"sourceLink": null,
			"seasons": [
				{"id": 4, "number": 1, "title": null, "bangumiSubjectId": 400201, "seasonBindings": [], "episodes": [
					{"id": 4, "number": 1, "title": null, "duration": 5400, "bangumiEpisodeId": null, "bindings": [
						{"id": 4, "kind": "remote", "adapter": "fake", "sourceUrl": "https://fake.test/d", "sourceLabel": "假弹幕源 d",
						 "title": "弹幕源 d", "duration": 5400, "offset": -2, "status": "active", "contentVersion": 0, "danmakuCount": 0, "maxTimeMs": 0, "seasonBindingId": null,
						 "lastFetchedAt": "2026-01-01T00:00:00Z", "fetchAttemptedAt": "2026-01-01T00:00:00Z", "lastError": null}
					]}
				]}
			]
		}`},
		{"/api/series/3", `{
			"id": 3, "type": "tv", "title": "空无一季", "originalTitle": null, "year": null, "premiereDate": null, "tmdbId": null, "posterHash": null,
			"sourceLink": null, "seasons": []
		}`},
	}
	for _, tt := range tests {
		_, _, data := call(t, srv, http.MethodGet, tt.target, "", http.StatusOK)
		testutil.AssertJSON(t, data, tt.want)
	}

	assertAPIErrors(t, srv, []apiError{
		{http.MethodGet, "/api/series/4", "", http.StatusNotFound, "剧不存在"},
		{http.MethodGet, "/api/series/0", "", http.StatusBadRequest, "剧 ID 不合法"},
		{http.MethodGet, "/api/series/abc", "", http.StatusBadRequest, "剧 ID 不合法"},
	})
}

// TestGetSeriesPoster 海报接口是统一响应约定的例外：成功时直接返回原始字节；出错时照常是统一结构。
func TestGetSeriesPoster(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	seedCatalog(t, pool)
	srv := catalogServer(t, pool)

	// 携带匹配版本哈希：永久不可变缓存
	rec := serve(t, srv, http.MethodGet, "/api/series/1/poster?v="+posterPNGHash, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); got != "image/png" {
		t.Errorf("Content-Type = %q, want image/png", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("Cache-Control = %q, want 永久缓存", got)
	}
	if !bytes.Equal(rec.Body.Bytes(), posterPNG) {
		t.Errorf("body = %q, want 原始字节 %q", rec.Body.Bytes(), posterPNG)
	}

	// 未携带 v 或 v 不匹配：返回当前海报但不强缓存
	for _, target := range []string{"/api/series/1/poster", "/api/series/1/poster?v=0000000000000000"} {
		rec := serve(t, srv, http.MethodGet, target, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", target, rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("GET %s Cache-Control = %q, want no-cache", target, got)
		}
	}

	failures := []apiError{
		{http.MethodGet, "/api/series/2/poster", "", http.StatusNotFound, "海报不存在"},
		{http.MethodGet, "/api/series/99/poster", "", http.StatusNotFound, "海报不存在"},
		{http.MethodGet, "/api/series/0/poster", "", http.StatusBadRequest, "剧 ID 不合法"},
		{http.MethodGet, "/api/series/abc/poster", "", http.StatusBadRequest, "剧 ID 不合法"},
	}
	assertAPIErrors(t, srv, failures)
	for _, tt := range failures {
		if got := serve(t, srv, tt.method, tt.target, "").Header().Get("Cache-Control"); got != "" {
			t.Errorf("GET %s: 出错时不应缓存，Cache-Control = %q", tt.target, got)
		}
	}
}

// TestDeleteCatalog 删除剧、季、集返回 200 和 null。级联删除的结果（含海报）见 service 的 TestDeleteCatalog。
func TestDeleteCatalog(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	seedCatalog(t, pool)
	srv := catalogServer(t, pool)

	// 集 1 在季 1 里，季 1 在剧 1 里：由下往上删
	for _, target := range []string{"/api/episodes/1", "/api/seasons/1", "/api/series/1"} {
		if code, _, data := call(t, srv, http.MethodDelete, target, "", http.StatusOK); code != 0 || string(data) != "null" {
			t.Errorf("DELETE %s: code=%d data=%s, want 0 null", target, code, data)
		}
	}
	assertAPIErrors(t, srv, []apiError{
		{http.MethodDelete, "/api/series/1", "", http.StatusNotFound, "剧不存在"},
		{http.MethodDelete, "/api/seasons/1", "", http.StatusNotFound, "季不存在"},
		{http.MethodDelete, "/api/episodes/1", "", http.StatusNotFound, "集不存在"},
		{http.MethodDelete, "/api/series/0", "", http.StatusBadRequest, "剧 ID 不合法"},
		{http.MethodDelete, "/api/seasons/0", "", http.StatusBadRequest, "季 ID 不合法"},
		{http.MethodDelete, "/api/episodes/0", "", http.StatusBadRequest, "集 ID 不合法"},
		{http.MethodDelete, "/api/seasons/abc", "", http.StatusBadRequest, "季 ID 不合法"},
	})
}
