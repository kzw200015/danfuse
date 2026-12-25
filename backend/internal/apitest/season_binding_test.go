package apitest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"

	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/app"
	bindinghandler "github.com/kzw200015/danfuse/backend/internal/binding/handler"
	cataloghandler "github.com/kzw200015/danfuse/backend/internal/catalog/handler"
	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/infra/server"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding"
	seasonbindinghandler "github.com/kzw200015/danfuse/backend/internal/seasonbinding/handler"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// seasonBindingServer 在 pool 上写入 seedCatalog 的目录，在后台运行 SeasonBindingService，
// 起完整的 HTTP 服务（目录、绑定、季绑定接口），源适配器只注册了 adapter。
func seasonBindingServer(t *testing.T, pool *pgxpool.Pool, adapter source.Adapter) *server.Server {
	t.Helper()
	seedCatalog(t, pool)

	env := testenv.NewWithPool(t, pool, adapter)
	testenv.StartBackground(t, env.Background, env.SeasonBindings)

	return newServer(app.Handlers{
		Catalog:       cataloghandler.NewHandler(env.Catalog),
		Binding:       bindinghandler.NewHandler(env.Bindings, bindinghandler.StaticUploadLimits(uploadLimits)),
		SeasonBinding: seasonbindinghandler.NewHandler(env.SeasonBindings, seasonbindinghandler.StaticUploadLimits(uploadLimits)),
	}, nil)
}

// TestSeasonBindingAPI 合集的季绑定：创建、详情、开关追更、立即补建、删除，以及剧详情、剧列表里的季绑定。
// 种子目录的第 1 季（季 1）有第 1 集（集 2，没有绑定）和第 2 集（集 1，已有两个绑定）。
func TestSeasonBindingAPI(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		adapter := &fakeAdapter{}
		srv := seasonBindingServer(t, pool, adapter)
		defaultPatterns := jsonString(seasonbinding.DefaultEpisodeRule().Patterns())

		// 默认的集号规则
		_, _, data := call(t, srv, http.MethodGet, "/api/episode-rules/default", "", http.StatusOK)
		testutil.AssertJSON(t, data, `{"episodePatterns": `+defaultPatterns+`}`)

		// 创建：201 和详情，只有合集的字段，不含原始 ref；补建在后台进行
		_, _, data = call(t, srv, http.MethodPost, "/api/seasons/1/season-bindings/collection",
			`{"link": " fakelist/s ", "mappingFrom": 1, "mappingTo": 1, "episodePatterns": `+defaultPatterns+`}`, http.StatusCreated)
		wantFields := []string{
			"adapter", "bindingCount", "createdAt", "defaultOffset", "emptySlots", "episodePatterns", "failedItemCount", "finished", "follow", "id", "items", "kind", "lastCheckedAt", "lastError",
			"link", "mappingFrom", "mappingTo", "numberedByRule", "overrides", "pendingItemCount", "running", "seasonId", "sourceLabel", "sourceUrl", "status", "title",
		}
		if diff := cmp.Diff(wantFields, slices.Sorted(maps.Keys(decodeObject(t, data)))); diff != "" {
			t.Errorf("季绑定的字段 (-want +got):\n%s", diff)
		}
		synctest.Wait()

		_, _, data = call(t, srv, http.MethodGet, "/api/season-bindings/1", "", http.StatusOK)
		detail := decodeObject(t, data)
		popTime(t, detail, "lastCheckedAt") // 这一轮的开始时间
		popTime(t, detail, "createdAt")
		testutil.AssertJSON(t, detail, `{
			"id": 1, "seasonId": 1, "kind": "collection", "adapter": "fake", "link": "fakelist/s",
			"sourceUrl": "https://fake.test/list/s", "sourceLabel": "假合集 s",
			"title": "合集 s", "mappingFrom": 1, "mappingTo": 1, "overrides": [], "defaultOffset": 0, "numberedByRule": false, "episodePatterns": `+defaultPatterns+`,
			"finished": false, "follow": true, "status": "active", "lastError": null, "running": false, "bindingCount": 2, "failedItemCount": 0, "pendingItemCount": 0,
			"items": [
				{"entryKey": "{\"name\":\"s1\"}", "label": "s1", "number": 1, "episodeNumber": 1, "status": "keep", "matchSource": "auto", "reason": null, "replaces": null, "lastError": null, "lastErrorAt": null},
				{"entryKey": "{\"name\":\"s2\"}", "label": "s2", "number": 2, "episodeNumber": 2, "status": "keep", "matchSource": "auto", "reason": null, "replaces": null, "lastError": null, "lastErrorAt": null},
				{"entryKey": "{\"name\":\"ssp\"}", "label": "ssp", "number": null, "episodeNumber": null, "status": "unmatched", "matchSource": "", "reason": "平台没有给出整数集号", "replaces": null,
				 "lastError": null, "lastErrorAt": null}
			],
			"emptySlots": []
		}`)

		// 剧详情：季带着季绑定（不含条目表），建出的绑定带着季绑定 ID；剧列表带追更标记
		_, _, data = call(t, srv, http.MethodGet, "/api/series/1", "", http.StatusOK)
		var series struct {
			Seasons []struct {
				Number         int               `json:"number"`
				SeasonBindings []json.RawMessage `json:"seasonBindings"`
				Episodes       []struct {
					Bindings []struct {
						SeasonBindingID *int64 `json:"seasonBindingId"`
					} `json:"bindings"`
				} `json:"episodes"`
			} `json:"seasons"`
		}
		if err := json.Unmarshal(data, &series); err != nil {
			t.Fatal(err)
		}
		season := series.Seasons[1]
		if season.Number != 1 || len(season.SeasonBindings) != 1 {
			t.Fatalf("第 1 季的季绑定 = %s", season.SeasonBindings)
		}
		if _, ok := decodeObject(t, season.SeasonBindings[0])["items"]; ok {
			t.Error("剧详情里的季绑定不应带条目表")
		}
		var sources []string
		for _, e := range season.Episodes {
			for _, b := range e.Bindings {
				sources = append(sources, jsonString(b.SeasonBindingID))
			}
		}
		if diff := cmp.Diff([]string{"1", "null", "null", "1"}, sources); diff != "" {
			t.Errorf("第 1 季各绑定的 seasonBindingId (-want +got):\n%s", diff)
		}
		following := func() string {
			t.Helper()
			_, _, data := call(t, srv, http.MethodGet, "/api/series", "", http.StatusOK)
			var list []struct {
				Following bool `json:"following"`
			}
			if err := json.Unmarshal(data, &list); err != nil {
				t.Fatal(err)
			}
			return jsonString(list)
		}
		if got := following(); got != `[{"following":true},{"following":false},{"following":false}]` {
			t.Errorf("剧列表的追更标记 = %s", got)
		}

		// 关掉追更：返回详情
		_, _, data = call(t, srv, http.MethodPatch, "/api/season-bindings/1", `{"follow": false}`, http.StatusOK)
		if got := decodeObject(t, data); string(got["follow"]) != "false" || string(got["mappingFrom"]) != "1" {
			t.Errorf("PATCH 之后 follow = %s, mappingFrom = %s", got["follow"], got["mappingFrom"])
		}
		if got := following(); got != `[{"following":false},{"following":false},{"following":false}]` {
			t.Errorf("关掉追更后的追更标记 = %s", got)
		}

		// 立即补建：202 和详情（补建刚开始，停在列出合集上）；正在补建时 409
		adapter.gate = make(chan struct{})
		_, _, data = call(t, srv, http.MethodPost, "/api/season-bindings/1/backfill", "", http.StatusAccepted)
		if got := decodeObject(t, data); string(got["running"]) != "true" || string(got["id"]) != "1" {
			t.Errorf("立即补建返回 running = %s、id = %s", got["running"], got["id"])
		}
		assertAPIErrors(t, srv, []apiError{{http.MethodPost, "/api/season-bindings/1/backfill", "", http.StatusConflict, "正在补建"}})
		adapter.gate <- struct{}{}
		synctest.Wait()

		// 删除：它建出的绑定一起删掉，见 service 的 TestDeleteSeasonBinding
		if code, _, data := call(t, srv, http.MethodDelete, "/api/season-bindings/1", "", http.StatusOK); code != 0 || string(data) != "null" {
			t.Errorf("DELETE: code=%d data=%s, want 0 null", code, data)
		}
		call(t, srv, http.MethodGet, "/api/season-bindings/1", "", http.StatusNotFound)
	})
}

// sha256s 文件内容的 SHA-256（十六进制）的 JSON 数组，文件夹的预览里代替文件本身。
func sha256s(files ...danmakufile.File) string {
	sums := make([]string, len(files))
	for i, f := range files {
		sum := sha256.Sum256(f.Data)
		sums[i] = hex.EncodeToString(sum[:])
	}
	return jsonString(sums)
}

// fileBindingCounts 从剧详情里列出各集用弹幕文件建的绑定的弹幕条数（键为集 ID），没有这种绑定的集不列出。
func fileBindingCounts(t *testing.T, srv *server.Server, seriesID int64) map[int64][]int32 {
	t.Helper()
	_, _, data := call(t, srv, http.MethodGet, fmt.Sprintf("/api/series/%d", seriesID), "", http.StatusOK)
	var series struct {
		Seasons []struct {
			Episodes []struct {
				ID       int64 `json:"id"`
				Bindings []struct {
					Kind         string `json:"kind"`
					DanmakuCount int32  `json:"danmakuCount"`
				} `json:"bindings"`
			} `json:"episodes"`
		} `json:"seasons"`
	}
	if err := json.Unmarshal(data, &series); err != nil {
		t.Fatal(err)
	}
	counts := make(map[int64][]int32)
	for _, season := range series.Seasons {
		for _, ep := range season.Episodes {
			for _, b := range ep.Bindings {
				if b.Kind == "file" {
					counts[ep.ID] = append(counts[ep.ID], b.DanmakuCount)
				}
			}
		}
	}
	return counts
}

// folderRules 文件夹的表单里的集号规则（默认规则）与集号对应（第 1 集为本地第 to 集），不带花括号。
func folderRules(to int) string {
	return fmt.Sprintf(`"episodePatterns": %s, "mappingFrom": 1, "mappingTo": %d`, jsonString(seasonbinding.DefaultEpisodeRule().Patterns()), to)
}

// TestCollectionPreviewAndSaveAPI 合集的新建预览、编辑预览和保存表单。种子目录同 TestSeasonBindingAPI，
// 创建后合集的 s1、s2 分别建在第 1 集（绑定 5）、第 2 集（绑定 6）。
func TestCollectionPreviewAndSaveAPI(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		srv := seasonBindingServer(t, pool, &fakeAdapter{})
		patterns := jsonString(seasonbinding.DefaultEpisodeRule().Patterns())

		// 新建的预览：每个候选一组，条目里没有失败原因的字段
		_, _, data := call(t, srv, http.MethodPost, "/api/seasons/1/season-bindings/collection/preview",
			`{"link": " fakelist/s ", "mappingFrom": 1, "mappingTo": 1, "episodePatterns": `+patterns+`}`, http.StatusOK)
		testutil.AssertJSON(t, data, `{"fromSavedItems": false, "candidates": [{
			"collectionKind": "list", "title": "合集 s", "sourceUrl": "https://fake.test/list/s", "sourceLabel": "假合集 s",
			"finished": false, "numberedByRule": false, "current": false, "defaultSelected": true,
			"items": [
				{"entryKey": "{\"name\":\"s1\"}", "label": "s1", "number": 1, "episodeNumber": 1, "status": "create", "matchSource": "auto", "reason": null, "replaces": null},
				{"entryKey": "{\"name\":\"s2\"}", "label": "s2", "number": 2, "episodeNumber": 2, "status": "create", "matchSource": "auto", "reason": null, "replaces": null},
				{"entryKey": "{\"name\":\"ssp\"}", "label": "ssp", "number": null, "episodeNumber": null, "status": "unmatched", "matchSource": "", "reason": "集号「SP」不是整数", "replaces": null}
			],
			"removed": [],
			"overrides": [],
			"hasPinConflict": false,
			"summary": {"create": 2, "replace": 0, "remove": 0, "keep": 0}
		}]}`)

		call(t, srv, http.MethodPost, "/api/seasons/1/season-bindings/collection",
			`{"link": "fakelist/s", "mappingFrom": 1, "mappingTo": 1, "episodePatterns": `+patterns+`}`, http.StatusCreated)
		synctest.Wait()

		// 编辑的预览：链接未变且未传 refresh 时基于已保存条目本地预览；传 refresh=true 时重新请求平台
		shifted := `{"link": "fakelist/s", "mappingFrom": 2, "mappingTo": 1, "episodePatterns": ` + patterns + `}`
		_, _, data = call(t, srv, http.MethodPost, "/api/season-bindings/1/collection/preview", shifted, http.StatusOK)
		testutil.AssertJSON(t, data, `{"fromSavedItems": true, "candidates": [{
			"collectionKind": null, "title": "合集 s", "sourceUrl": "https://fake.test/list/s", "sourceLabel": "假合集 s",
			"finished": false, "numberedByRule": false, "current": true, "defaultSelected": true,
			"items": [
				{"entryKey": "{\"name\":\"s1\"}", "label": "s1", "number": 1, "episodeNumber": null, "status": "beforeStart", "matchSource": "", "reason": null, "replaces": null},
				{"entryKey": "{\"name\":\"s2\"}", "label": "s2", "number": 2, "episodeNumber": 1, "status": "replace", "matchSource": "auto", "reason": null,
				 "replaces": {"episodeNumber": 1, "bindingId": 5, "title": "弹幕源 s1", "dead": false}},
				{"entryKey": "{\"name\":\"ssp\"}", "label": "ssp", "number": null, "episodeNumber": null, "status": "unmatched", "matchSource": "", "reason": "平台没有给出整数集号", "replaces": null}
			],
			"removed": [{"episodeNumber": 2, "bindingId": 6, "title": "弹幕源 s2", "dead": false}],
			"overrides": [],
			"hasPinConflict": false,
			"summary": {"create": 0, "replace": 1, "remove": 1, "keep": 0}
		}]}`)
		shiftedRefresh := `{"link": "fakelist/s", "refresh": true, "mappingFrom": 2, "mappingTo": 1, "episodePatterns": ` + patterns + `}`
		_, _, data = call(t, srv, http.MethodPost, "/api/season-bindings/1/collection/preview", shiftedRefresh, http.StatusOK)
		testutil.AssertJSON(t, data, `{"fromSavedItems": false, "candidates": [{
			"collectionKind": "list", "title": "合集 s", "sourceUrl": "https://fake.test/list/s", "sourceLabel": "假合集 s",
			"finished": false, "numberedByRule": false, "current": true, "defaultSelected": true,
			"items": [
				{"entryKey": "{\"name\":\"s1\"}", "label": "s1", "number": 1, "episodeNumber": null, "status": "beforeStart", "matchSource": "", "reason": null, "replaces": null},
				{"entryKey": "{\"name\":\"s2\"}", "label": "s2", "number": 2, "episodeNumber": 1, "status": "replace", "matchSource": "auto", "reason": null,
				 "replaces": {"episodeNumber": 1, "bindingId": 5, "title": "弹幕源 s1", "dead": false}},
				{"entryKey": "{\"name\":\"ssp\"}", "label": "ssp", "number": null, "episodeNumber": null, "status": "unmatched", "matchSource": "", "reason": "集号「SP」不是整数", "replaces": null}
			],
			"removed": [{"episodeNumber": 2, "bindingId": 6, "title": "弹幕源 s2", "dead": false}],
			"overrides": [],
			"hasPinConflict": false,
			"summary": {"create": 0, "replace": 1, "remove": 1, "keep": 0}
		}]}`)

		// 保存：返回详情；删掉第 2 集的槽位，替换交给随后的补建
		_, _, data = call(t, srv, http.MethodPut, "/api/season-bindings/1/collection", shifted, http.StatusOK)
		if got := decodeObject(t, data); string(got["mappingFrom"]) != "2" || string(got["emptySlots"]) != "[]" {
			t.Errorf("保存返回 mappingFrom = %s、emptySlots = %s", got["mappingFrom"], got["emptySlots"])
		}
		synctest.Wait()
		bound := testenv.QueryInt(t, pool, `SELECT count(*) FROM bindings b JOIN binding_remotes br ON br.binding_id = b.id WHERE b.season_binding_id = 1 AND b.episode_id = 2 AND br.ref->>'name' = 's2'`)
		if n := testenv.QueryInt(t, pool, `SELECT count(*) FROM bindings WHERE season_binding_id = 1`); n != 1 || bound != 1 {
			t.Errorf("补建之后季绑定有 %d 个绑定、第 1 集上 s2 的 %d 个，want 1、1", n, bound)
		}

		// 保存时正在补建：409
		lease, ok, err := database.TryLease(t.Context(), pool, slog.New(slog.DiscardHandler), database.LeaseSeasonBackfill(1))
		if err != nil || !ok {
			t.Fatalf("TryLease = %v, %v", ok, err)
		}
		assertAPIErrors(t, srv, []apiError{{http.MethodPut, "/api/season-bindings/1/collection", shifted, http.StatusConflict, "正在补建或保存，稍后再试"}})
		lease.Release()

		folder, _ := testenv.InsertFolderSeasonBinding(t, pool, 1, "来自新世界", 1, 1,
			testenv.FolderEntry{Label: "1", Files: []danmakufile.File{testenv.Snapshot1("1.xml")}})
		folderPath := fmt.Sprintf("/api/season-bindings/%d", folder)
		assertAPIErrors(t, srv, []apiError{
			{http.MethodPost, "/api/seasons/0/season-bindings/collection/preview", shifted, http.StatusBadRequest, "季 ID 不合法"},
			{http.MethodPost, "/api/seasons/1/season-bindings/collection/preview", `{"link": " "}`, http.StatusBadRequest, "请粘贴合集的链接"},
			{http.MethodPost, "/api/seasons/1/season-bindings/collection/preview", `{"link": "fakelist/s", "mappingFrom": 1}`, http.StatusBadRequest, "集号对应必须是不小于 0 的整数"},
			{http.MethodPost, "/api/seasons/99/season-bindings/collection/preview", shifted, http.StatusNotFound, "季不存在"},
			{http.MethodPost, "/api/seasons/1/season-bindings/collection/preview", `{"link": "fakelist/gone", "mappingFrom": 1, "mappingTo": 1, "episodePatterns": ["(\\d+)"]}`, http.StatusUnprocessableEntity, "合集不存在或已删除"},

			{http.MethodPost, "/api/season-bindings/0/collection/preview", shifted, http.StatusBadRequest, "季绑定 ID 不合法"},
			{http.MethodPost, "/api/season-bindings/1/collection/preview", `{"link": "fakelist/s", "mappingFrom": 1, "mappingTo": 1}`, http.StatusBadRequest, "至少要有一条集号规则"},
			{http.MethodPost, "/api/season-bindings/99/collection/preview", shifted, http.StatusNotFound, "季绑定不存在"},
			{http.MethodPost, folderPath + "/collection/preview", shifted, http.StatusBadRequest, "这不是合集的季绑定"},

			{http.MethodPut, "/api/season-bindings/0/collection", shifted, http.StatusBadRequest, "季绑定 ID 不合法"},
			{http.MethodPut, "/api/season-bindings/1/collection", `{"link": "", "mappingFrom": 1, "mappingTo": 1, "episodePatterns": ["(\\d+)"]}`, http.StatusBadRequest, "请粘贴合集的链接"},
			{http.MethodPut, "/api/season-bindings/1/collection", `{"link": "fakelist/s", "collectionKind": "pages", "mappingFrom": 1, "mappingTo": 1, "episodePatterns": ["(\\d+)"]}`, http.StatusBadRequest, "链接里没有这种合集，请重新预览"},
			{http.MethodPut, "/api/season-bindings/99/collection", shifted, http.StatusNotFound, "季绑定不存在"},
			{http.MethodPut, folderPath + "/collection", shifted, http.StatusBadRequest, "这不是合集的季绑定"},
		})
	})
}

// TestFolderSeasonBindingAPI 文件夹的季绑定：预览新建、创建（multipart）、详情、预览编辑（换或不换文件夹）、保存（带或不带文件）、
// 立即补建（200）、删除。只有文件夹的字段，条目名称是"季绑定标题 / 条目名称"；没有追更。各种写入的语义见 seasonbinding 的 folder_test。
// 种子目录的第 1 季（季 1）有第 1 集（集 2）和第 2 集（集 1，已有两个手动的绑定）。
func TestFolderSeasonBindingAPI(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		srv := seasonBindingServer(t, pool, &fakeAdapter{})
		files := []danmakufile.File{
			danmakuXML("来自新世界/01.xml", "1", "2"),
			danmakuXML("来自新世界/02/a.xml", "3"),
			danmakuXML("来自新世界/02/b.XML", "3", "4"),
			danmakuXML("来自新世界/花絮.xml", "5"),
		}
		entries := `[{"label": "01", "sha256s": ` + sha256s(files[0]) + `}, {"label": "02", "sha256s": ` + sha256s(files[1], files[2]) + `},
			{"label": "花絮", "sha256s": ` + sha256s(files[3]) + `}]`

		// 预览新建：只传文件夹名、条目名称和文件哈希
		_, _, data := call(t, srv, http.MethodPost, "/api/seasons/1/season-bindings/folder/preview",
			`{"folder": "来自新世界", "entries": `+entries+`, `+folderRules(1)+`}`, http.StatusOK)
		testutil.AssertJSON(t, data, `{"fromSavedItems": false, "candidates": [{
			"collectionKind": null, "title": "来自新世界", "sourceUrl": null, "sourceLabel": null, "finished": false,
			"numberedByRule": true, "current": false, "defaultSelected": true,
			"items": [
				{"entryKey": "01", "label": "来自新世界 / 01", "number": 1, "episodeNumber": 1, "status": "create", "matchSource": "auto", "reason": null, "replaces": null},
				{"entryKey": "02", "label": "来自新世界 / 02", "number": 2, "episodeNumber": 2, "status": "create", "matchSource": "auto", "reason": null, "replaces": null},
				{"entryKey": "花絮", "label": "来自新世界 / 花絮", "number": null, "episodeNumber": null, "status": "unmatched", "matchSource": "", "reason": "不符合集号规则", "replaces": null}
			],
			"removed": [], "overrides": [], "hasPinConflict": false, "summary": {"create": 2, "replace": 0, "remove": 0, "keep": 0}
		}]}`)

		// 创建：201 和详情，只有文件夹的字段；当场建出了绑定
		_, data = sendMultipart(t, srv, http.MethodPost, "/api/seasons/1/season-bindings/folder", files,
			map[string]string{"form": `{` + folderRules(1) + `}`}, http.StatusCreated)
		detail := decodeObject(t, data)
		wantFields := []string{
			"bindingCount", "createdAt", "defaultOffset", "emptySlots", "entryCount", "episodePatterns", "id", "items", "kind",
			"mappingFrom", "mappingTo", "overrides", "seasonId", "title",
		}
		if diff := cmp.Diff(wantFields, slices.Sorted(maps.Keys(detail))); diff != "" {
			t.Errorf("季绑定的字段 (-want +got):\n%s", diff)
		}
		popTime(t, detail, "createdAt")
		testutil.AssertJSON(t, detail, `{
			"id": 1, "seasonId": 1, "kind": "folder", "title": "来自新世界",
			"episodePatterns": `+jsonString(seasonbinding.DefaultEpisodeRule().Patterns())+`, "mappingFrom": 1, "mappingTo": 1, "overrides": [], "defaultOffset": 0,
			"bindingCount": 2, "entryCount": 3,
			"items": [
				{"entryKey": "01", "label": "来自新世界 / 01", "number": 1, "episodeNumber": 1, "status": "keep", "matchSource": "auto", "reason": null, "replaces": null,
				 "lastError": null, "lastErrorAt": null},
				{"entryKey": "02", "label": "来自新世界 / 02", "number": 2, "episodeNumber": 2, "status": "keep", "matchSource": "auto", "reason": null, "replaces": null,
				 "lastError": null, "lastErrorAt": null},
				{"entryKey": "花絮", "label": "来自新世界 / 花絮", "number": null, "episodeNumber": null, "status": "unmatched", "matchSource": "", "reason": "不符合集号规则",
				 "replaces": null, "lastError": null, "lastErrorAt": null}
			],
			"emptySlots": []
		}`)
		// 条目 02 的两份文件合成一个绑定（弹幕 3、4），到了第 2 集（集 1）；01 到了第 1 集（集 2）
		if diff := cmp.Diff(map[int64][]int32{1: {2}, 2: {2}}, fileBindingCounts(t, srv, 1)); diff != "" {
			t.Errorf("各集用弹幕文件建的绑定的弹幕条数 (-want +got):\n%s", diff)
		}

		// 预览编辑，不换文件夹：按保存的条目算，current 为 true，removed 是保存后删除的槽位
		_, _, data = call(t, srv, http.MethodPost, "/api/season-bindings/1/folder/preview", `{`+folderRules(2)+`}`, http.StatusOK)
		var preview struct {
			Candidates []struct {
				Title   string          `json:"title"`
				Current bool            `json:"current"`
				Removed json.RawMessage `json:"removed"`
				Summary json.RawMessage `json:"summary"`
			} `json:"candidates"`
		}
		if err := json.Unmarshal(data, &preview); err != nil {
			t.Fatal(err)
		}
		if c := preview.Candidates[0]; c.Title != "来自新世界" || !c.Current {
			t.Errorf("预览编辑 = %+v", c)
		}
		testutil.AssertJSON(t, preview.Candidates[0].Summary, `{"create": 0, "replace": 1, "remove": 1, "keep": 0}`)

		// 预览编辑，换文件夹：条目按名称和文件哈希对上
		_, _, data = call(t, srv, http.MethodPost, "/api/season-bindings/1/folder/preview",
			`{"folder": "来自新世界 BD", "entries": `+entries+`, `+folderRules(1)+`}`, http.StatusOK)
		if err := json.Unmarshal(data, &preview); err != nil {
			t.Fatal(err)
		}
		testutil.AssertJSON(t, preview.Candidates[0].Summary, `{"create": 0, "replace": 0, "remove": 0, "keep": 2}`)

		// 保存，不带文件：只改集号对应，返回 200 和详情
		_, data = sendMultipart(t, srv, http.MethodPut, "/api/season-bindings/1/folder", nil,
			map[string]string{"form": `{` + folderRules(2) + `}`}, http.StatusOK)
		if got := decodeObject(t, data); string(got["mappingTo"]) != "2" || string(got["bindingCount"]) != "1" {
			t.Errorf("保存后 mappingTo = %s、bindingCount = %s", got["mappingTo"], got["bindingCount"])
		}

		// 保存，带文件：换文件夹，标题改为新的文件夹名
		bd := []danmakufile.File{danmakuXML("来自新世界 BD/01.xml", "1", "2"), danmakuXML("来自新世界 BD/02.xml", "6")}
		_, data = sendMultipart(t, srv, http.MethodPut, "/api/season-bindings/1/folder", bd,
			map[string]string{"form": `{` + folderRules(1) + `}`}, http.StatusOK)
		if got := decodeObject(t, data); string(got["title"]) != `"来自新世界 BD"` || string(got["entryCount"]) != "2" ||
			string(got["bindingCount"]) != "2" {
			t.Errorf("换文件夹后 title = %s、entryCount = %s、bindingCount = %s", got["title"], got["entryCount"], got["bindingCount"])
		}

		// 立即补建：当场完成，200 和详情
		_, _, data = call(t, srv, http.MethodPost, "/api/season-bindings/1/backfill", "", http.StatusOK)
		if got := decodeObject(t, data); string(got["kind"]) != `"folder"` || string(got["bindingCount"]) != "2" {
			t.Errorf("立即补建返回 kind = %s、bindingCount = %s", got["kind"], got["bindingCount"])
		}

		assertAPIErrors(t, srv, []apiError{
			{http.MethodPatch, "/api/season-bindings/1", `{"follow": true}`, http.StatusBadRequest, "这不是合集的季绑定"},
		})
		call(t, srv, http.MethodDelete, "/api/season-bindings/1", "", http.StatusOK)
		if got := fileBindingCounts(t, srv, 1); len(got) != 0 {
			t.Errorf("删除季绑定后还有用弹幕文件建的绑定：%v", got)
		}
	})
}

// TestCollectionNullableLinkAndSourceURL 验证合集季绑定在 link=NULL 与 DescribeCollection 返回空 URL 时，
// 详情、预览与剧详情接口均正确返回 null。
func TestCollectionNullableLinkAndSourceURL(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		srv := seasonBindingServer(t, pool, &fakeAdapter{id: "emptyurl", listPrefix: "nourl/", emptyURL: true})
		_, err := pool.Exec(t.Context(), `
			INSERT INTO season_bindings (season_id, kind, title, mapping_from, mapping_to, episode_patterns)
			VALUES (1, 'collection', '合集 s', 1, 1, ARRAY['(\d+)']);
			INSERT INTO season_binding_collections (season_binding_id, kind, adapter, ref, link, numbered_by_rule)
			VALUES (1, 'collection', 'emptyurl', '{"list":"s"}'::jsonb, NULL, false);`)
		if err != nil {
			t.Fatal(err)
		}

		_, _, data := call(t, srv, http.MethodGet, "/api/season-bindings/1", "", http.StatusOK)
		detail := decodeObject(t, data)
		if string(detail["link"]) != "null" || string(detail["sourceUrl"]) != "null" {
			t.Errorf("detail link=%s sourceUrl=%s, want both null", detail["link"], detail["sourceUrl"])
		}

		_, _, data = call(t, srv, http.MethodPost, "/api/seasons/1/season-bindings/collection/preview",
			`{"link": "nourl/s", "mappingFrom": 1, "mappingTo": 1, "episodePatterns": ["(\\d+)"]}`, http.StatusOK)
		var preview struct {
			Candidates []struct {
				SourceURL *string `json:"sourceUrl"`
			} `json:"candidates"`
		}
		if err := json.Unmarshal(data, &preview); err != nil {
			t.Fatal(err)
		}
		if len(preview.Candidates) != 1 || preview.Candidates[0].SourceURL != nil {
			t.Errorf("preview candidates = %+v, want single candidate with nil SourceURL", preview.Candidates)
		}
	})
}

// TestFolderSeasonBindingAPIErrors 文件夹的季绑定的接口：上限、文件夹的结构、表单不对时 400（合计超限为 413），文件解析失败时 422，
// 什么都不保存；对合集的季绑定调用 /folder 为 400。
func TestFolderSeasonBindingAPIErrors(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		srv := seasonBindingServer(t, pool, &fakeAdapter{})
		const create = "/api/seasons/1/season-bindings/folder"
		form := map[string]string{"form": `{` + folderRules(1) + `}`}
		one := []danmakufile.File{danmakuXML("星海旅人/1.xml", "1")}

		many := make([]danmakufile.File, 61)
		for i := range many {
			many[i] = danmakuXML("星海旅人/1/"+strconv.Itoa(i)+".xml", "1")
		}
		big := danmakufile.File{Name: "星海旅人/1/大.xml", Data: bytes.Repeat([]byte("a"), 10<<20+1)}
		nineMB := make([]danmakufile.File, 7)
		for i := range nineMB {
			nineMB[i] = danmakufile.File{Name: "星海旅人/1/" + strconv.Itoa(i) + ".xml", Data: bytes.Repeat([]byte("a"), 9<<20)}
		}
		for _, tt := range []struct {
			name        string
			target      string
			files       []danmakufile.File
			fields      map[string]string
			wantStatus  int
			wantMessage string
		}{
			{"没有文件", create, nil, form, http.StatusBadRequest, "请选择要上传的文件"},
			{"超过 60 份", create, many, form, http.StatusBadRequest, "一次最多上传 60 份文件"},
			{"单份超过 10 MB", create, []danmakufile.File{big}, form, http.StatusBadRequest, "「星海旅人/1/大.xml」超过 10 MB"},
			{"合计超过 60 MB", create, nineMB, form, http.StatusRequestEntityTooLarge, "一次上传的文件合计不能超过 60 MB"},
			{
				"超过两层", create,
				[]danmakufile.File{danmakuXML("星海旅人/1/a/1.xml", "1")},
				form,
				http.StatusBadRequest, "目录最多两层（文件夹 / 子目录 / 文件），这份文件超出了：星海旅人/1/a/1.xml",
			},
			{"没有文件夹", create, []danmakufile.File{danmakuXML("1.xml", "1")}, form, http.StatusBadRequest, "文件路径不合法：1.xml"},
			{"扩展名不在支持清单", create, []danmakufile.File{danmakuXML("星海旅人/1/1.ass", "1")}, form, http.StatusBadRequest, "不支持的弹幕文件格式（仅支持 .xml、.json）：星海旅人/1/1.ass"},
			{
				"文件夹名不一致", create,
				[]danmakufile.File{danmakuXML("星海旅人/1/1.xml", "1"), danmakuXML("别的/2.xml", "1")},
				form,
				http.StatusBadRequest, "文件要在同一个文件夹里：别的/2.xml",
			},
			{
				"条目名称重复", create,
				[]danmakufile.File{danmakuXML("星海旅人/1/a.xml", "1"), danmakuXML("星海旅人/1.xml", "1")},
				form,
				http.StatusBadRequest, "条目名称重复：1",
			},
			{"没有表单", create, one, nil, http.StatusBadRequest, "表单格式不对，请刷新页面后重试"},
			{"集号对应不对", create, one, map[string]string{"form": `{"mappingFrom": 1}`}, http.StatusBadRequest, "集号对应必须是不小于 0 的整数"},
			{"form 不是 JSON", create, one, map[string]string{"form": `{`}, http.StatusBadRequest, "表单格式不对，请刷新页面后重试"},
			{"季 ID 不合法", "/api/seasons/0/season-bindings/folder", one, form, http.StatusBadRequest, "季 ID 不合法"},
			{"季不存在", "/api/seasons/99/season-bindings/folder", one, form, http.StatusNotFound, "季不存在"},
			{
				"解析失败", create,
				[]danmakufile.File{danmakuXML("星海旅人/1.xml", "1"), {Name: "星海旅人/2/坏.xml", Data: []byte("<i><d")}},
				form,
				http.StatusUnprocessableEntity, "无法识别「星海旅人/2/坏.xml」：不支持的弹幕文件格式或文件不完整（支持：.xml、.json）",
			},
		} {
			if message, _ := sendMultipart(t, srv, http.MethodPost, tt.target, tt.files, tt.fields, tt.wantStatus); message != tt.wantMessage {
				t.Errorf("%s：message = %q, want %q", tt.name, message, tt.wantMessage)
			}
		}
		if n := testenv.QueryInt(t, pool, `SELECT count(*) FROM season_bindings`); n != 0 {
			t.Errorf("保存了 %d 个季绑定", n)
		}

		collection := testenv.InsertCollectionSeasonBinding(t, pool, 1, "s", 1, 1)
		collectionPath := fmt.Sprintf("/api/season-bindings/%d", collection)
		if message, _ := sendMultipart(t, srv, http.MethodPut, collectionPath+"/folder", nil, form,
			http.StatusBadRequest); message != "这不是文件夹的季绑定" {
			t.Errorf("保存合集的季绑定的文件夹表单：message = %q", message)
		}
		if message, _ := sendMultipart(t, srv, http.MethodPut, "/api/season-bindings/99/folder", nil, form, http.StatusNotFound); message != "季绑定不存在" {
			t.Errorf("保存不存在的季绑定：message = %q", message)
		}

		const preview = "/api/seasons/1/season-bindings/folder/preview"
		hash := sha256s(one[0])
		assertAPIErrors(t, srv, []apiError{
			{http.MethodPost, preview, `{` + folderRules(1) + `}`, http.StatusBadRequest, "请选择弹幕文件夹"},
			{http.MethodPost, preview, `{"folder": "星海旅人", "entries": [], ` + folderRules(1) + `}`, http.StatusBadRequest, "请选择弹幕文件夹"},
			{http.MethodPost, preview, `{"folder": " ", "entries": [{"label": "1", "sha256s": ` + hash + `}], ` + folderRules(1) + `}`, http.StatusBadRequest, "请选择弹幕文件夹"},
			{
				http.MethodPost, preview, `{"folder": "星海旅人", "entries": [{"label": "1", "sha256s": ` + hash + `}, {"label": "1", "sha256s": ` + hash + `}], ` + folderRules(1) + `}`,
				http.StatusBadRequest, "条目名称重复：1",
			},
			{http.MethodPost, preview, `{"folder": "星海旅人", "entries": [{"label": "", "sha256s": ` + hash + `}], ` + folderRules(1) + `}`, http.StatusBadRequest, "条目名称不能为空"},
			{http.MethodPost, preview, `{"folder": "星海旅人", "entries": [{"label": "1", "sha256s": []}], ` + folderRules(1) + `}`, http.StatusBadRequest, "条目「1」没有文件"},
			{http.MethodPost, preview, `{"folder": "星海旅人", "entries": [{"label": "1", "sha256s": ["xyz"]}], ` + folderRules(1) + `}`, http.StatusBadRequest, "文件哈希不合法：xyz"},
			{http.MethodPost, preview, `{"folder": "星海旅人", "entries": [{"label": "1", "sha256s": ` + hash + `}]}`, http.StatusBadRequest, "集号对应必须是不小于 0 的整数"},
			{http.MethodPost, "/api/seasons/99/season-bindings/folder/preview", `{"folder": "星海旅人", "entries": [{"label": "1", "sha256s": ` + hash + `}], ` + folderRules(1) + `}`, http.StatusNotFound, "季不存在"},

			{http.MethodPost, "/api/season-bindings/99/folder/preview", `{` + folderRules(1) + `}`, http.StatusNotFound, "季绑定不存在"},
			{http.MethodPost, collectionPath + "/folder/preview", `{` + folderRules(1) + `}`, http.StatusBadRequest, "这不是文件夹的季绑定"},
			{http.MethodPost, collectionPath + "/folder/preview", `{"folder": "星海旅人", ` + folderRules(1) + `}`, http.StatusBadRequest, "文件夹名和条目要同时给出"},
		})
	})
}

func TestSeasonBindingAPIErrors(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		srv := seasonBindingServer(t, pool, &fakeAdapter{})
		const create = "/api/seasons/1/season-bindings/collection"
		call(t, srv, http.MethodPost, create, `{"link": "fakelist/s", "mappingFrom": 1, "mappingTo": 1, "episodePatterns": ["(\\d+)"]}`, http.StatusCreated)
		synctest.Wait()

		assertAPIErrors(t, srv, []apiError{
			{http.MethodPost, "/api/seasons/0/season-bindings/collection", `{"link": "fakelist/s"}`, http.StatusBadRequest, "季 ID 不合法"},
			{http.MethodPost, create, `{"link": "  "}`, http.StatusBadRequest, "请粘贴合集的链接"},
			{http.MethodPost, create, `{"link": `, http.StatusBadRequest, "请求参数错误"},
			{http.MethodPost, create, `{"link": "fakelist/t", "mappingTo": 1}`, http.StatusBadRequest, "集号对应必须是不小于 0 的整数"},
			{http.MethodPost, create, `{"link": "fakelist/t", "mappingFrom": 1, "mappingTo": -1}`, http.StatusBadRequest, "集号对应必须是不小于 0 的整数"},
			{http.MethodPost, create, `{"link": "fakelist/t", "mappingFrom": 1.5, "mappingTo": 1}`, http.StatusBadRequest, "请求参数错误"},
			{http.MethodPost, create, `{"link": "fakelist/t", "mappingFrom": 1, "mappingTo": 1}`, http.StatusBadRequest, "至少要有一条集号规则"},
			{http.MethodPost, create, `{"link": "fakelist/t", "mappingFrom": 1, "mappingTo": 1, "episodePatterns": ["(("]}`, http.StatusBadRequest, "第 1 条集号规则不是合法的正则：missing closing )"},
			{http.MethodPost, create, `{"link": "fakelist/t", "collectionKind": "pages", "mappingFrom": 1, "mappingTo": 1, "episodePatterns": ["(\\d+)"]}`, http.StatusBadRequest, "链接里没有这种合集，请重新预览"},
			{http.MethodPost, create, `{"link": "https://example.com/v/1", "mappingFrom": 1, "mappingTo": 1, "episodePatterns": ["(\\d+)"]}`, http.StatusBadRequest, "无法识别的链接"},
			{http.MethodPost, create, `{"link": "fakelist/gone", "mappingFrom": 1, "mappingTo": 1, "episodePatterns": ["(\\d+)"]}`, http.StatusUnprocessableEntity, "合集不存在或已删除"},
			{http.MethodPost, create, `{"link": "fakelist/down", "mappingFrom": 1, "mappingTo": 1, "episodePatterns": ["(\\d+)"]}`, http.StatusBadGateway, "B 站接口异常"},
			{http.MethodPost, "/api/seasons/99/season-bindings/collection", `{"link": "fakelist/s", "mappingFrom": 1, "mappingTo": 1, "episodePatterns": ["(\\d+)"]}`, http.StatusNotFound, "季不存在"},

			{http.MethodGet, "/api/season-bindings/0", "", http.StatusBadRequest, "季绑定 ID 不合法"},
			{http.MethodGet, "/api/season-bindings/abc", "", http.StatusBadRequest, "季绑定 ID 不合法"},
			{http.MethodGet, "/api/season-bindings/99", "", http.StatusNotFound, "季绑定不存在"},

			{http.MethodPatch, "/api/season-bindings/1", `{}`, http.StatusBadRequest, "没有要修改的内容"},
			{http.MethodPatch, "/api/season-bindings/1", `{"follow": "yes"}`, http.StatusBadRequest, "请求参数错误"},
			{http.MethodPatch, "/api/season-bindings/99", `{"follow": true}`, http.StatusNotFound, "季绑定不存在"},

			{http.MethodPost, "/api/season-bindings/0/backfill", "", http.StatusBadRequest, "季绑定 ID 不合法"},
			{http.MethodPost, "/api/season-bindings/99/backfill", "", http.StatusNotFound, "季绑定不存在"},

			{http.MethodDelete, "/api/season-bindings/0", "", http.StatusBadRequest, "季绑定 ID 不合法"},
			{http.MethodDelete, "/api/season-bindings/99", "", http.StatusNotFound, "季绑定不存在"},
		})
	})
}

// TestSeasonBindingOffsetAPI 验证合集季绑定创建时继承 defaultOffset，以及 PATCH /api/season-bindings/{id}/offset
// 的批量叠加更新与越界整体拒绝（400 且原值不变）。
func TestSeasonBindingOffsetAPI(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{
				"c1": {
					Title: "合集",
					Items: []source.CollectionItem{
						{Ref: source.Ref(`{"name":"v1"}`), Number: 1, Label: "第 1 集"},
						{Ref: source.Ref(`{"name":"v2"}`), Number: 2, Label: "第 2 集"},
					},
				},
			},
			Videos: testenv.FakeVideos("v1", "v2"),
		}
		env := testenv.NewWithPool(t, pool, src)
		testenv.SeedEpisodes(t, pool)
		testenv.StartBackground(t, env.Background, env.SeasonBindings)

		srv := newServer(app.Handlers{
			SeasonBinding: seasonbindinghandler.NewHandler(env.SeasonBindings, seasonbindinghandler.StaticUploadLimits(uploadLimits)),
		}, nil)

		_, _, createdData := call(t, srv, http.MethodPost, "/api/seasons/1/season-bindings/collection",
			`{"link":"list/c1","episodePatterns":["(\\d+)"],"mappingFrom":1,"mappingTo":1,"defaultOffset":10}`, http.StatusCreated)
		var created struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(createdData, &created); err != nil || created.ID == 0 {
			t.Fatalf("create season binding: %s (%v)", createdData, err)
		}
		synctest.Wait()
		if got := testenv.QueryInt(t, pool, `SELECT count(*) FROM bindings WHERE season_binding_id = $1`, created.ID); got != 2 {
			t.Fatalf("补建槽位绑定数 = %d, want 2", got)
		}

		// delta +2.5 成功，默认偏移与槽位偏移同步变为 12.5
		_, _, offsetData := call(t, srv, http.MethodPatch, fmt.Sprintf("/api/season-bindings/%d/offset", created.ID),
			`{"mode":"delta","value":2.5,"updateDefault":true,"applyToSlots":true}`, http.StatusOK)
		var offsetDetail struct {
			DefaultOffset float64 `json:"defaultOffset"`
		}
		if err := json.Unmarshal(offsetData, &offsetDetail); err != nil || offsetDetail.DefaultOffset != 12.5 {
			t.Fatalf("delta offset got %s (%v)", offsetData, err)
		}

		// 越界 delta +86400 整体拒绝 400 且槽位偏移保持 12.5
		call(t, srv, http.MethodPatch, fmt.Sprintf("/api/season-bindings/%d/offset", created.ID),
			`{"mode":"delta","value":86400,"updateDefault":false,"applyToSlots":true}`, http.StatusBadRequest)
		var slotOffsetMs int32
		if err := pool.QueryRow(t.Context(), `SELECT offset_ms FROM bindings WHERE season_binding_id = $1 ORDER BY id LIMIT 1`, created.ID).Scan(&slotOffsetMs); err != nil {
			t.Fatal(err)
		}
		if slotOffsetMs != 12500 {
			t.Errorf("越界拒绝后槽位偏移应保持 12500ms，got %v", slotOffsetMs)
		}
	})
}

// TestSeasonBindingOverridesAndBangumiMatchAPI 验证合集与文件夹接口对 overrides 与 Bangumi ID 精确匹配的 HTTP 契约：
//   - 预览接口允许同层 pin 撞车并标冲突，创建/保存接口拒绝同层 pin 撞车与非法 overrides（400）；
//   - 合集与文件夹均返回 entryKey、matchSource 与当前生效 overrides，保存自动清理过期覆盖。
func TestSeasonBindingOverridesAndBangumiMatchAPI(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{
				"bgm": {
					Title: "三层匹配番",
					Items: []source.CollectionItem{
						{Ref: source.Ref(`{"name":"sp"}`), Unmatched: "集号「29.1」不是整数", Label: "SP 29.1", BangumiEpisodeID: 800101},
						{Ref: source.Ref(`{"name":"e2"}`), Number: 2, Label: "第2话", BangumiEpisodeID: 800102},
						{Ref: source.Ref(`{"name":"extra"}`), Unmatched: "集号「OVA」不是整数", Label: "OVA"},
					},
				},
			},
			Videos: testenv.FakeVideos("sp", "e2", "extra"),
		}
		srv := seasonBindingServer(t, pool, src)

		// 1. 预览：同层 pin 撞车返回 200 并把两条都标 unmatched("手动指定的集号重复")
		_, _, data := call(t, srv, http.MethodPost, "/api/seasons/1/season-bindings/collection/preview", `{
			"link": "list/bgm", "mappingFrom": 1, "mappingTo": 1, "episodePatterns": ["(\\d+)"],
			"overrides": [
				{"entryKey": "{\"name\":\"sp\"}", "action": "pin", "episode": 1},
				{"entryKey": "{\"name\":\"extra\"}", "action": "pin", "episode": 1}
			]
		}`, http.StatusOK)
		var preview struct {
			Candidates []struct {
				HasPinConflict bool `json:"hasPinConflict"`
				Items          []struct {
					EntryKey    string  `json:"entryKey"`
					Status      string  `json:"status"`
					MatchSource string  `json:"matchSource"`
					Reason      *string `json:"reason"`
				} `json:"items"`
			} `json:"candidates"`
		}
		if err := json.Unmarshal(data, &preview); err != nil {
			t.Fatal(err)
		}
		if !preview.Candidates[0].HasPinConflict {
			t.Errorf("预览同层 pin 撞车时 hasPinConflict = false, want true")
		}
		if got := preview.Candidates[0].Items; got[0].Status != "unmatched" || got[0].Reason == nil || *got[0].Reason != "手动指定的集号重复" ||
			got[2].Status != "unmatched" || got[2].Reason == nil || *got[2].Reason != "手动指定的集号重复" {
			t.Errorf("预览同层 pin 撞车结果 = %+v", got)
		}

		// 2. 创建合集：允许 Bangumi ID 精确匹配（sp -> 第 1 集）+ ignore（e2）+ pin（extra -> 第 2 集）+ 自动清理过期覆盖
		_, _, createdData := call(t, srv, http.MethodPost, "/api/seasons/1/season-bindings/collection", `{
			"link": "list/bgm", "mappingFrom": 1, "mappingTo": 1, "episodePatterns": ["(\\d+)"],
			"overrides": [
				{"entryKey": "{\"name\":\"e2\"}", "action": "ignore"},
				{"entryKey": "{\"name\":\"extra\"}", "action": "pin", "episode": 2},
				{"entryKey": "{\"name\":\"gone\"}", "action": "ignore"}
			]
		}`, http.StatusCreated)
		synctest.Wait()
		var created struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(createdData, &created); err != nil {
			t.Fatal(err)
		}
		_, _, detailData := call(t, srv, http.MethodGet, fmt.Sprintf("/api/season-bindings/%d", created.ID), "", http.StatusOK)
		detailObj := decodeObject(t, detailData)
		testutil.AssertJSON(t, detailObj["overrides"], `[
			{"entryKey": "{\"name\":\"e2\"}", "action": "ignore"},
			{"entryKey": "{\"name\":\"extra\"}", "action": "pin", "episode": 2}
		]`)
		testutil.AssertJSON(t, detailObj["items"], `[
			{"entryKey": "{\"name\":\"sp\"}", "label": "SP 29.1", "number": null, "episodeNumber": 1, "status": "keep", "matchSource": "bangumiId", "reason": null, "replaces": null, "lastError": null, "lastErrorAt": null},
			{"entryKey": "{\"name\":\"e2\"}", "label": "第2话", "number": 2, "episodeNumber": null, "status": "ignored", "matchSource": "override", "reason": null, "replaces": null, "lastError": null, "lastErrorAt": null},
			{"entryKey": "{\"name\":\"extra\"}", "label": "OVA", "number": null, "episodeNumber": 2, "status": "keep", "matchSource": "override", "reason": null, "replaces": null, "lastError": null, "lastErrorAt": null}
		]`)

		// 3. 文件夹 multipart 创建与保存支持 overrides
		files := []danmakufile.File{
			danmakuXML("星海旅人/01.xml", "1"),
			danmakuXML("星海旅人/花絮.xml", "2"),
		}
		_, folderData := sendMultipart(t, srv, http.MethodPost, "/api/seasons/1/season-bindings/folder", files, map[string]string{
			"form": `{` + folderRules(1) + `, "overrides": [{"entryKey": "01", "action": "ignore"}, {"entryKey": "花絮", "action": "pin", "episode": 2}]}`,
		}, http.StatusCreated)
		folderObj := decodeObject(t, folderData)
		testutil.AssertJSON(t, folderObj["overrides"], `[
			{"entryKey": "01", "action": "ignore"},
			{"entryKey": "花絮", "action": "pin", "episode": 2}
		]`)
		testutil.AssertJSON(t, folderObj["items"], `[
			{"entryKey": "01", "label": "星海旅人 / 01", "number": 1, "episodeNumber": null, "status": "ignored", "matchSource": "override", "reason": null, "replaces": null, "lastError": null, "lastErrorAt": null},
			{"entryKey": "花絮", "label": "星海旅人 / 花絮", "number": null, "episodeNumber": 2, "status": "keep", "matchSource": "override", "reason": null, "replaces": null, "lastError": null, "lastErrorAt": null}
		]`)

		// 4. 非法 overrides 与创建/保存时的同层 pin 撞车统一返回 400
		assertAPIErrors(t, srv, []apiError{
			{http.MethodPost, "/api/seasons/1/season-bindings/collection/preview", `{"link":"list/bgm","mappingFrom":1,"mappingTo":1,"episodePatterns":["(\\d+)"],"overrides":[{"entryKey":" ","action":"ignore"}]}`, http.StatusBadRequest, "条目覆盖的 entryKey 不能为空"},
			{http.MethodPost, "/api/seasons/1/season-bindings/collection/preview", `{"link":"list/bgm","mappingFrom":1,"mappingTo":1,"episodePatterns":["(\\d+)"],"overrides":[{"entryKey":"a","action":"ignore"},{"entryKey":"a","action":"pin","episode":1}]}`, http.StatusBadRequest, "条目覆盖中存在重复的条目"},
			{http.MethodPost, "/api/seasons/1/season-bindings/collection/preview", `{"link":"list/bgm","mappingFrom":1,"mappingTo":1,"episodePatterns":["(\\d+)"],"overrides":[{"entryKey":"a","action":"drop"}]}`, http.StatusBadRequest, "条目覆盖的 action 只能为 pin 或 ignore"},
			{http.MethodPost, "/api/seasons/1/season-bindings/collection/preview", `{"link":"list/bgm","mappingFrom":1,"mappingTo":1,"episodePatterns":["(\\d+)"],"overrides":[{"entryKey":"a","action":"pin"}]}`, http.StatusBadRequest, "手动指定的本地集号必须是不小于 0 的整数"},
			{http.MethodPost, "/api/seasons/1/season-bindings/collection/preview", `{"link":"list/bgm","mappingFrom":1,"mappingTo":1,"episodePatterns":["(\\d+)"],"overrides":[{"entryKey":"a","action":"pin","episode":-1}]}`, http.StatusBadRequest, "手动指定的本地集号必须是不小于 0 的整数"},
			{http.MethodPost, "/api/seasons/1/season-bindings/collection/preview", `{"link":"list/bgm","mappingFrom":1,"mappingTo":1,"episodePatterns":["(\\d+)"],"overrides":[{"entryKey":"a","action":"ignore","episode":1}]}`, http.StatusBadRequest, "忽略条目不能指定本地集号"},
			{http.MethodPost, "/api/seasons/1/season-bindings/collection", `{"link":"list/bgm","mappingFrom":1,"mappingTo":1,"episodePatterns":["(\\d+)"],"overrides":[{"entryKey":"a","action":"pin","episode":1},{"entryKey":"b","action":"pin","episode":1}]}`, http.StatusBadRequest, "手动指定的集号重复"},
			{http.MethodPut, fmt.Sprintf("/api/season-bindings/%d/collection", created.ID), `{"link":"list/bgm","mappingFrom":1,"mappingTo":1,"episodePatterns":["(\\d+)"],"overrides":[{"entryKey":"{\"name\":\"sp\"}","action":"pin","episode":1},{"entryKey":"{\"name\":\"extra\"}","action":"pin","episode":1}]}`, http.StatusBadRequest, "手动指定的集号重复"},
		})
		// 编辑保存携带过期覆盖 pin:1 与有效覆盖 pin:1 时，应清理过期覆盖并正常保存
		_, _, savedData := call(t, srv, http.MethodPut, fmt.Sprintf("/api/season-bindings/%d/collection", created.ID), `{
			"link": "list/bgm", "mappingFrom": 1, "mappingTo": 1, "episodePatterns": ["(\\d+)"],
			"overrides": [
				{"entryKey": "{\"name\":\"stale\"}", "action": "pin", "episode": 1},
				{"entryKey": "{\"name\":\"extra\"}", "action": "pin", "episode": 1}
			]
		}`, http.StatusOK)
		synctest.Wait()
		testutil.AssertJSON(t, decodeObject(t, savedData)["overrides"], `[
			{"entryKey": "{\"name\":\"extra\"}", "action": "pin", "episode": 1}
		]`)
		if msg, _ := sendMultipart(t, srv, http.MethodPost, "/api/seasons/1/season-bindings/folder", files, map[string]string{
			"form": `{` + folderRules(1) + `, "overrides": [{"entryKey": "01", "action": "pin", "episode": 1}, {"entryKey": "花絮", "action": "pin", "episode": 1}]}`,
		}, http.StatusBadRequest); msg != "手动指定的集号重复" {
			t.Errorf("文件夹创建同层 pin 撞车 message = %q, want 手动指定的集号重复", msg)
		}
	})
}

func TestSeasonBindingSearchAndDisambiguationAPI(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		seedCatalog(t, pool)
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
				"sub400602:MAIN": {Title: "Animeko 芙莉莲", Items: []source.CollectionItem{{Ref: source.Ref(`{"name":"ani1"}`), Number: 1, Label: "第1话"}}},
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
			CollectionsByWork: map[string][]source.CollectionCandidate{
				"17617": {{Kind: "MAIN", Ref: dandanRef}},
			},
			Collections: map[string]source.Collection{
				"17617:MAIN": {Title: "弹弹play 芙莉莲", Items: []source.CollectionItem{{Ref: source.Ref(`{"name":"dd1"}`), Number: 1, Label: "第1话"}}},
			},
			Videos: testenv.FakeVideos("dd1"),
		}
		env := testenv.NewWithPool(t, pool, animeko, dandan)
		testenv.StartBackground(t, env.Background, env.SeasonBindings)
		srv := newServer(app.Handlers{
			SeasonBinding: seasonbindinghandler.NewHandler(env.SeasonBindings, seasonbindinghandler.StaticUploadLimits(uploadLimits)),
		}, nil)

		// 1. 共享链接未指定 adapter：预览返回 200 + adapters 列表 + candidates: []
		_, _, data := call(t, srv, http.MethodPost, "/api/seasons/1/season-bindings/collection/preview",
			`{"link":"`+bgmLink+`","mappingFrom":1,"mappingTo":1,"episodePatterns":["(\\d+)"]}`, http.StatusOK)
		testutil.AssertJSON(t, data, `{
			"candidates": [],
			"adapters": [{"id": "animeko", "name": "Animeko"}, {"id": "dandanplay", "name": "弹弹play"}],
			"fromSavedItems": false
		}`)

		// 2. 共享链接未指定 adapter 创建：返回 400
		assertAPIErrors(t, srv, []apiError{
			{
				http.MethodPost, "/api/seasons/1/season-bindings/collection",
				`{"link":"` + bgmLink + `","mappingFrom":1,"mappingTo":1,"episodePatterns":["(\\d+)"]}`,
				http.StatusBadRequest, "该链接对应多个弹幕源，请先选择来源",
			},
			{
				http.MethodPost, "/api/seasons/1/season-bindings/collection/preview",
				`{"link":"` + bgmLink + `","adapter":"dandanplay","workId":"17617","mappingFrom":1,"mappingTo":1,"episodePatterns":["(\\d+)"]}`,
				http.StatusBadRequest, "不能同时提供链接和作品标识",
			},
			{
				http.MethodPost, "/api/seasons/1/season-bindings/collection/preview",
				`{"workId":"17617","mappingFrom":1,"mappingTo":1,"episodePatterns":["(\\d+)"]}`,
				http.StatusBadRequest, "按作品绑定时必须指定弹幕源",
			},
		})

		// 3. 无链接搜索定位创建（link: null, sourceUrl: null）并补建
		_, _, createdData := call(t, srv, http.MethodPost, "/api/seasons/1/season-bindings/collection",
			`{"adapter":"dandanplay","workId":"17617","mappingFrom":1,"mappingTo":1,"episodePatterns":["(\\d+)"]}`, http.StatusCreated)
		synctest.Wait()
		createdObj := decodeObject(t, createdData)
		if string(createdObj["link"]) != "null" || string(createdObj["sourceUrl"]) != "null" || string(createdObj["adapter"]) != `"dandanplay"` {
			t.Fatalf("created linkless = %s", createdData)
		}

		// 4. 编辑保持无链接季绑定（link="" workId=""）：离线预览与保存均成功
		_, _, editPrev := call(t, srv, http.MethodPost, "/api/season-bindings/1/collection/preview",
			`{"mappingFrom":1,"mappingTo":1,"episodePatterns":["(\\d+)"]}`, http.StatusOK)
		if string(decodeObject(t, editPrev)["fromSavedItems"]) != "true" {
			t.Fatalf("expected fromSavedItems=true, got %s", editPrev)
		}
		_, _, savedData := call(t, srv, http.MethodPut, "/api/season-bindings/1/collection",
			`{"mappingFrom":1,"mappingTo":1,"episodePatterns":["(\\d+)"]}`, http.StatusOK)
		synctest.Wait()
		if string(decodeObject(t, savedData)["link"]) != "null" {
			t.Fatalf("saved linkless should keep link=null, got %s", savedData)
		}
	})
}

func TestMovieSeasonBindingRejectedAndLegacyCleanable(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		srv := seasonBindingServer(t, pool, &fakeAdapter{})

		// 写入一部电影及其唯一的第 1 季与第 1 集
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
		base := fmt.Sprintf("/api/seasons/%d/season-bindings", movieSeasonID)
		one := []danmakufile.File{danmakuXML("长夜灯塔/1.xml", "1")}
		hash := sha256s(one[0])

		assertAPIErrors(t, srv, []apiError{
			{http.MethodPost, base + "/collection/preview", `{"link":"fakelist/s","mappingFrom":1,"mappingTo":1,"episodePatterns":["(\\d+)"]}`, http.StatusBadRequest, wantMsg},
			{http.MethodPost, base + "/collection", `{"link":"fakelist/s","mappingFrom":1,"mappingTo":1,"episodePatterns":["(\\d+)"]}`, http.StatusBadRequest, wantMsg},
			{http.MethodPost, base + "/folder/preview", `{"folder":"长夜灯塔","entries":[{"label":"1","sha256s":` + hash + `}],` + folderRules(1) + `}`, http.StatusBadRequest, wantMsg},
		})
		if msg, _ := sendMultipart(t, srv, http.MethodPost, base+"/folder", one, map[string]string{"form": `{` + folderRules(1) + `}`}, http.StatusBadRequest); msg != wantMsg {
			t.Errorf("POST %s/folder message = %q, want %q", base, msg, wantMsg)
		}

		// 历史已存在的电影季绑定仍可正常读取与删除
		legacyID := testenv.InsertCollectionSeasonBinding(t, pool, movieSeasonID, "legacy", 1, 1)
		legacyPath := fmt.Sprintf("/api/season-bindings/%d", legacyID)
		call(t, srv, http.MethodGet, legacyPath, "", http.StatusOK)
		call(t, srv, http.MethodDelete, legacyPath, "", http.StatusOK)
		testenv.AssertInvariants(t, pool)
	})
}
