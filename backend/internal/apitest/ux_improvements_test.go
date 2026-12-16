package apitest

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/app"
	bindinghandler "github.com/kzw200015/danfuse/backend/internal/binding/handler"
	blockwordhandler "github.com/kzw200015/danfuse/backend/internal/blockword/handler"
	chconverthandler "github.com/kzw200015/danfuse/backend/internal/chconvert/handler"
	dandanhandler "github.com/kzw200015/danfuse/backend/internal/dandan/handler"
	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	exporthandler "github.com/kzw200015/danfuse/backend/internal/export/handler"
	"github.com/kzw200015/danfuse/backend/internal/fulltext"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/naming"
	seasonbindinghandler "github.com/kzw200015/danfuse/backend/internal/seasonbinding/handler"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestUXImprovementsHTTPContracts(t *testing.T) {
	t.Parallel()
	env := testenv.New(t)
	testenv.SeedEpisodes(t, env.Pool)

	// 为第 1 部剧补上 TMDB ID 与繁体标题，同时新增一部同名但无绑定的剧用于验证“有绑定优先排序”
	vec := fulltext.SearchVector(naming.TypeTV, "進擊的巨人", "", 1, "")
	if _, err := env.Pool.Exec(t.Context(), `UPDATE series SET title = '進擊的巨人', tmdb_id = 1429 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := env.Pool.Exec(t.Context(), `UPDATE seasons SET search_vector = $1::tsvector WHERE id = 1`, vec); err != nil {
		t.Fatal(err)
	}
	var unboundSeriesID, unboundSeasonID int64
	if err := env.Pool.QueryRow(t.Context(), `INSERT INTO series (type, title, tmdb_id) VALUES ('tv', '進擊的巨人', 2429) RETURNING id`).Scan(&unboundSeriesID); err != nil {
		t.Fatal(err)
	}
	if err := env.Pool.QueryRow(t.Context(), `INSERT INTO seasons (series_id, number, search_vector) VALUES ($1, 1, $2::tsvector) RETURNING id`, unboundSeriesID, vec).Scan(&unboundSeasonID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.Pool.Exec(t.Context(), `INSERT INTO episodes (season_id, number, title) VALUES ($1, 1, '第 1 集')`, unboundSeasonID); err != nil {
		t.Fatal(err)
	}

	srv := newServer(app.Handlers{
		Binding:   bindinghandler.NewHandler(env.Bindings, config.Defaults().DanmakuFile),
		BlockWord: blockwordhandler.NewHandler(env.BlockedWords),
		ChConvert: chconverthandler.NewHandler(env.ChConvert),
		Export:    exporthandler.NewHandler(env.Export),
		Dandan:    dandanhandler.NewHandler(env.Dandan, config.Dandanplay{}),
	}, nil)

	// 1. 上传两份文件（XML + 弹弹play JSON）创建独立文件绑定，验证改标题、删单文件与最后一份拒绝
	b, err := env.Bindings.CreateFromFiles(t.Context(), 1, []danmakufile.File{
		testenv.XMLFile("snap1.xml",
			`<d p="10.0,1,25,16777215,1700000000,0,u1,101">OP 開始了</d>`,
			`<d p="20.0,1,25,16777215,1700000000,0,u2,102">廣告垃圾</d>`,
		),
		{Name: "snap2.json", Data: []byte(`{"comments":[{"cid":201,"p":"30.5,5,16711680,u3","m":"正片高能"}]}`)},
	})
	if err != nil {
		t.Fatalf("CreateFromFiles(xml+json): %v", err)
	}

	// 改独立文件绑定标题
	_, _, data := call(t, srv, http.MethodPatch, fmt.Sprintf("/api/bindings/%d", b.ID), `{"title":"自定义弹幕标题"}`, http.StatusOK)
	var updated struct {
		Title string `json:"title"`
	}
	if err := json.Unmarshal(data, &updated); err != nil || updated.Title != "自定义弹幕标题" {
		t.Fatalf("update title got %s (%v)", data, err)
	}

	// 弹幕关键词检索 q
	_, _, pageData := call(t, srv, http.MethodGet, fmt.Sprintf("/api/bindings/%d/danmaku?q=高能", b.ID), "", http.StatusOK)
	var page struct {
		Items []struct {
			Text string `json:"text"`
		} `json:"items"`
	}
	if err := json.Unmarshal(pageData, &page); err != nil || len(page.Items) != 1 || page.Items[0].Text != "正片高能" {
		t.Fatalf("list danmaku ?q=高能 got %s (%v)", pageData, err)
	}

	// 屏蔽词批量导入（含重复跳过）与按集试测
	_, _, batchData := call(t, srv, http.MethodPost, "/api/blocked-words/batch",
		`{"items":[{"kind":"keyword","pattern":"廣告"},{"kind":"keyword","pattern":"廣告"},{"kind":"regex","pattern":"^无命中$"}]}`, http.StatusOK)
	var batchRes struct {
		Created int `json:"created"`
		Skipped int `json:"skipped"`
	}
	if err := json.Unmarshal(batchData, &batchRes); err != nil || batchRes.Created != 2 || batchRes.Skipped != 1 {
		t.Fatalf("batch blocked words = %s (%v)", batchData, err)
	}
	_, _, testData := call(t, srv, http.MethodPost, "/api/blocked-words/test",
		`{"kind":"keyword","pattern":"廣告","episodeId":1}`, http.StatusOK)
	var testRes struct {
		Total   int `json:"total"`
		Matched int `json:"matched"`
	}
	if err := json.Unmarshal(testData, &testRes); err != nil || testRes.Total != 3 || testRes.Matched != 1 {
		t.Fatalf("test blocked word = %s (%v)", testData, err)
	}

	// 设为强制转简体，验证合并导出（单集 XML 与单季 ZIP）已屏蔽 "廣告垃圾" 并将 "OP 開始了" 转为 "OP 开始了"
	call(t, srv, http.MethodPut, "/api/ch-convert", `{"mode":"simplified"}`, http.StatusOK)

	rec := serve(t, srv, http.MethodGet, "/api/episodes/1/export?merged=true", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "application/xml") {
		t.Fatalf("merged episode export status=%d ct=%q body=%s", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
	xmlBody := rec.Body.String()
	if strings.Contains(xmlBody, "廣告") || !strings.Contains(xmlBody, "OP 开始了") || !strings.Contains(xmlBody, "正片高能") {
		t.Errorf("merged episode xml unexpected: %s", xmlBody)
	}

	recSeason := serve(t, srv, http.MethodGet, "/api/seasons/1/export?merged=true", "")
	if recSeason.Code != http.StatusOK || !strings.Contains(recSeason.Header().Get("Content-Type"), "application/zip") {
		t.Fatalf("merged season export status=%d ct=%q", recSeason.Code, recSeason.Header().Get("Content-Type"))
	}
	zr, err := zip.NewReader(bytes.NewReader(recSeason.Body.Bytes()), int64(recSeason.Body.Len()))
	if err != nil || len(zr.File) != 1 || !strings.HasSuffix(zr.File[0].Name, "/S01E01.xml") {
		t.Fatalf("merged season zip entries unexpected: err=%v files=%d", err, len(zr.File))
	}
	rc, _ := zr.File[0].Open()
	entryBytes, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !strings.Contains(string(entryBytes), "OP 开始了") {
		t.Errorf("merged season xml entry missing converted text: %s", entryBytes)
	}

	// 列出文件（含 id）→ 删除 1 份文件成功 → 删除最后 1 份拒绝 409
	_, _, filesData := call(t, srv, http.MethodGet, fmt.Sprintf("/api/bindings/%d/files", b.ID), "", http.StatusOK)
	var files []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(filesData, &files); err != nil || len(files) != 2 || files[0].ID == 0 {
		t.Fatalf("list files got %s (%v)", filesData, err)
	}
	call(t, srv, http.MethodDelete, fmt.Sprintf("/api/bindings/%d/files/%d", b.ID, files[1].ID), "", http.StatusOK)
	call(t, srv, http.MethodDelete, fmt.Sprintf("/api/bindings/%d/files/%d", b.ID, files[0].ID), "", http.StatusConflict)

	// 弹弹 API：简繁互搜 + 有绑定优先排序 + tmdbId 精确过滤
	recOrder := serve(t, srv, http.MethodGet, "/dandanplay/api/v2/search/episodes?anime=%E8%BF%9B%E5%87%BB", "")
	if recOrder.Code != http.StatusOK {
		t.Fatalf("dandan search order got %d %s", recOrder.Code, recOrder.Body)
	}
	var searchResp struct {
		Animes []struct {
			AnimeID int64 `json:"animeId"`
		} `json:"animes"`
	}
	if err := json.Unmarshal(recOrder.Body.Bytes(), &searchResp); err != nil || len(searchResp.Animes) < 2 {
		t.Fatalf("dandan search order response unexpected: %s (%v)", recOrder.Body, err)
	}
	if searchResp.Animes[0].AnimeID != 1 {
		t.Errorf("有绑定的季应排在同名无绑定季前面，got order = %+v", searchResp.Animes)
	}

	recDandan := serve(t, srv, http.MethodGet, "/dandanplay/api/v2/search/episodes?anime=%E9%80%B2%E6%93%8A&tmdbId=1429", "")
	if recDandan.Code != http.StatusOK || !strings.Contains(recDandan.Body.String(), "進擊的巨人") {
		t.Fatalf("dandan search tmdbId+繁简 got %d %s", recDandan.Code, recDandan.Body)
	}
	recMiss := serve(t, srv, http.MethodGet, "/dandanplay/api/v2/search/episodes?tmdbId=999999", "")
	if recMiss.Code != http.StatusOK || strings.Contains(recMiss.Body.String(), "進擊的巨人") {
		t.Fatalf("dandan search wrong tmdbId should be empty: %s", recMiss.Body)
	}
}

func TestSeasonRefetchAndSeasonBindingOffsetHTTPContracts(t *testing.T) {
	t.Parallel()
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
	env := testenv.New(t, src)
	testenv.SeedEpisodes(t, env.Pool)

	runCtx, cancelRun := context.WithCancel(t.Context())
	doneRefetch := make(chan struct{})
	go func() {
		defer close(doneRefetch)
		env.Bindings.Run(runCtx)
	}()
	doneSB := make(chan struct{})
	go func() {
		defer close(doneSB)
		env.SeasonBindings.Run(runCtx)
	}()
	t.Cleanup(func() {
		cancelRun()
		<-doneRefetch
		<-doneSB
	})

	srv := newServer(app.Handlers{
		Binding:       bindinghandler.NewHandler(env.Bindings, config.Defaults().DanmakuFile),
		SeasonBinding: seasonbindinghandler.NewHandler(env.SeasonBindings, config.Defaults().DanmakuFile),
	}, nil)

	// 1. 创建合集季绑定（初始偏移 10s），等待补建出 2 条槽位绑定
	_, _, createdData := call(t, srv, http.MethodPost, "/api/seasons/1/season-bindings/collection",
		`{"link":"list/c1","episodePatterns":["(\\d+)"],"mappingFrom":1,"mappingTo":1,"defaultOffset":10}`, http.StatusCreated)
	var created struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(createdData, &created); err != nil || created.ID == 0 {
		t.Fatalf("create season binding: %s (%v)", createdData, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var count int
		if err := env.Pool.QueryRow(t.Context(), `SELECT count(*) FROM bindings WHERE season_binding_id = $1`, created.ID).Scan(&count); err == nil && count == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for season binding backfill")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// 2. PATCH /api/season-bindings/{id}/offset：delta +2.5 成功；越界 delta +86400 整体拒绝 400 且原值不变
	_, _, offsetData := call(t, srv, http.MethodPatch, fmt.Sprintf("/api/season-bindings/%d/offset", created.ID),
		`{"mode":"delta","value":2.5,"updateDefault":true,"applyToSlots":true}`, http.StatusOK)
	var offsetDetail struct {
		DefaultOffset float64 `json:"defaultOffset"`
	}
	if err := json.Unmarshal(offsetData, &offsetDetail); err != nil || offsetDetail.DefaultOffset != 12.5 {
		t.Fatalf("delta offset got %s (%v)", offsetData, err)
	}
	call(t, srv, http.MethodPatch, fmt.Sprintf("/api/season-bindings/%d/offset", created.ID),
		`{"mode":"delta","value":86400,"updateDefault":false,"applyToSlots":true}`, http.StatusBadRequest)
	var slotOffset float64
	if err := env.Pool.QueryRow(t.Context(), `SELECT "offset" FROM bindings WHERE season_binding_id = $1 ORDER BY id LIMIT 1`, created.ID).Scan(&slotOffset); err != nil {
		t.Fatal(err)
	}
	if slotOffset != 12.5 {
		t.Errorf("越界拒绝后槽位偏移应保持 12.5，got %v", slotOffset)
	}

	// 3. POST /api/seasons/{id}/refetch：限流中止（第 1 条限流后不继续拉第 2 条）与单季租约并发 409
	src.SetFetchErrs(map[string]error{"v1": &source.Error{Kind: source.RateLimited, Message: "限流"}})
	beforeFetches := len(src.FetchedNames())
	_, _, refetchData := call(t, srv, http.MethodPost, "/api/seasons/1/refetch", `{"scope":"all"}`, http.StatusAccepted)
	var refetchResp struct {
		Queued  int  `json:"queued"`
		Running bool `json:"running"`
	}
	if err := json.Unmarshal(refetchData, &refetchResp); err != nil || refetchResp.Queued != 2 || !refetchResp.Running {
		t.Fatalf("season refetch response = %s (%v)", refetchData, err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for len(src.FetchedNames()) <= beforeFetches {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for season refetch")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// 给后台一小段时间确认已因限流中止而不再拉 v2
	time.Sleep(100 * time.Millisecond)
	if got := len(src.FetchedNames()) - beforeFetches; got != 1 {
		t.Errorf("遇限流后应中止该平台剩余绑定，实际拉取了 %d 次，want 1", got)
	}

	// 模拟单季租约仍被占用时再次触发应返回 409
	src.SetFetchErrs(nil)
	src.Gate()
	call(t, srv, http.MethodPost, "/api/seasons/1/refetch", `{"scope":"all"}`, http.StatusAccepted)
	<-src.Started
	call(t, srv, http.MethodPost, "/api/seasons/1/refetch", `{"scope":"all"}`, http.StatusConflict)
	close(src.Release)
	<-src.Started
}
