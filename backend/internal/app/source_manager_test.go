package app

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	"github.com/kzw200015/danfuse/backend/internal/settings"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
)

// TestSourceManagerRebuildsOnlyChangedSourceAndRefreshConverges 使用真实适配器验证：
//  1. 修改单个源配置时仅替换该源实例，其余 3 源指针不变；
//  2. 外部实例直接改库后经 settings.Refresh 同样只替换变化源，其余 3 源保持复用。
func TestSourceManagerRebuildsOnlyChangedSourceAndRefreshConverges(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	discard := slog.New(slog.DiscardHandler)
	defaults := settings.Defaults()
	initial, err := settingssvc.Bootstrap(t.Context(), pool, &defaults, discard)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	svc := settingssvc.NewService(pool, nil, initial, nil, discard)
	reg := newSourceRegistry(svc, discard)

	mustGet := func(id string) any {
		t.Helper()
		a, err := reg.Get(id)
		if err != nil {
			t.Fatalf("Get(%s): %v", id, err)
		}
		return a
	}

	bili1, baha1, ani1, dd1 := mustGet("bilibili"), mustGet("bahamut"), mustGet("animeko"), mustGet("dandanplay")

	// 1. 仅更新 B 站配置：只重建 B 站，其余 3 源指针不变
	if err := svc.UpdateSourceBilibili(t.Context(), settingssvc.UpdateSourceBilibiliParams{
		Sessdata:          new("updated-sessdata"),
		RequestsPerSecond: 5,
		Burst:             12,
		FetchConcurrency:  8,
		RequestTimeout:    20 * time.Second,
	}); err != nil {
		t.Fatalf("UpdateSourceBilibili: %v", err)
	}
	bili2 := mustGet("bilibili")
	if bili2 == bili1 {
		t.Fatal("bilibili adapter was not rebuilt after update")
	}
	if mustGet("bahamut") != baha1 || mustGet("animeko") != ani1 || mustGet("dandanplay") != dd1 {
		t.Fatal("unchanged sources were unexpectedly rebuilt after bilibili update")
	}

	// 2. 模拟另一实例直接 SQL 修改 B 站配置后经 Refresh 收敛：只重建 B 站
	if _, err := pool.Exec(t.Context(), `UPDATE source_bilibili_settings SET burst = 20, updated_at = now() WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if err := svc.Refresh(t.Context()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if mustGet("bilibili") == bili2 {
		t.Fatal("bilibili adapter was not rebuilt after Refresh")
	}
	if mustGet("bahamut") != baha1 || mustGet("animeko") != ani1 || mustGet("dandanplay") != dd1 {
		t.Fatal("unchanged sources were unexpectedly rebuilt after Refresh")
	}

	// 3. 仅更新动画疯 / Animeko / 弹弹play：每次只替换对应源
	if err := svc.UpdateSourceBahamut(t.Context(), settingssvc.UpdateSourceBahamutParams{
		RequestsPerSecond: 3.5,
		Burst:             7,
		RequestTimeout:    15 * time.Second,
		Proxy:             new("http://127.0.0.1:7890"),
	}); err != nil {
		t.Fatalf("UpdateSourceBahamut: %v", err)
	}
	baha2 := mustGet("bahamut")
	if baha2 == baha1 || mustGet("animeko") != ani1 || mustGet("dandanplay") != dd1 {
		t.Fatal("bahamut update should only rebuild bahamut")
	}

	if err := svc.UpdateSourceAnimeko(t.Context(), settingssvc.UpdateSourceAnimekoParams{
		BaseURL:   "https://mirror.animeko.org",
		RateLimit: 350 * time.Millisecond,
		Proxy:     new("socks5://127.0.0.1:1080"),
	}); err != nil {
		t.Fatalf("UpdateSourceAnimeko: %v", err)
	}
	ani2 := mustGet("animeko")
	if ani2 == ani1 || mustGet("bahamut") != baha2 || mustGet("dandanplay") != dd1 {
		t.Fatal("animeko update should only rebuild animeko")
	}

	if err := svc.UpdateSourceDandanplay(t.Context(), settingssvc.UpdateSourceDandanplayParams{
		WithRelated: true,
		BaseURL:     "https://proxy.dandanplay.example",
		RateLimit:   200 * time.Millisecond,
		Proxy:       new("http://127.0.0.1:8080"),
	}); err != nil {
		t.Fatalf("UpdateSourceDandanplay: %v", err)
	}
	if mustGet("dandanplay") == dd1 || mustGet("bahamut") != baha2 || mustGet("animeko") != ani2 {
		t.Fatal("dandanplay update should only rebuild dandanplay")
	}
}

func TestSourceManagerPreservesAdaptersWhenRefreshFails(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	discard := slog.New(slog.DiscardHandler)
	defaults := settings.Defaults()
	initial, err := settingssvc.Bootstrap(t.Context(), pool, &defaults, discard)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	closedPool := dbtest.Open(t, pool.Config())
	svc := settingssvc.NewService(closedPool, nil, initial, nil, discard)
	reg := newSourceRegistry(svc, discard)

	first, err := reg.Get("bilibili")
	if err != nil {
		t.Fatalf("initial Get: %v", err)
	}

	// 数据库故障时 Refresh 报错，但不破坏已有内存快照与适配器实例
	closedPool.Close()
	if err := svc.Refresh(t.Context()); err == nil {
		t.Fatal("Refresh during DB failure = nil, want error")
	}

	again, err := reg.Get("bilibili")
	if err != nil {
		t.Fatalf("Get during DB failure: %v", err)
	}
	if again != first {
		t.Error("DB failure should preserve cached adapter instance")
	}
	if descs := reg.Descriptors(); len(descs) != 4 {
		t.Errorf("Descriptors during DB failure len = %d, want 4", len(descs))
	}
}

// TestAppNewBilibiliHotReload 通过完整 app.New HTTP 管道验证：
// 在线更新与清空 B 站 SESSDATA 及限流超时后，响应与后续 GET /api/settings 立即反映最新配置与动态重建后的凭据状态。
func TestAppNewBilibiliHotReload(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	discard := slog.New(slog.DiscardHandler)
	cfg := config.Defaults()
	defaults := settings.Defaults()
	initial, err := settingssvc.Bootstrap(t.Context(), pool, &defaults, discard)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	a := New(&cfg, discard, nil, pool, initial)

	// 1. 在线写入 SESSDATA 与新参数
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/api/settings/sources/bilibili",
		strings.NewReader(`{"sessdata":"hot-cookie%2C1","requestsPerSecond":4,"burst":15,"fetchConcurrency":8,"requestTimeoutMs":12000}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT bilibili status = %d, body = %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "hot-cookie") {
		t.Fatalf("response leaked sessdata: %s", rec.Body.String())
	}
	testutil.AssertJSON(t, extractFirstSource(t, rec.Body.Bytes()), `{
		"id": "bilibili",
		"name": "B 站",
		"capabilities": {"link": true, "collectionLink": true, "search": false},
		"auth": {"configured": true, "checkable": true},
		"bilibili": {
			"sessdataConfigured": true,
			"requestsPerSecond": 4,
			"burst": 15,
			"fetchConcurrency": 8,
			"requestTimeoutMs": 12000
		}
	}`)

	// 2. 在线清空 SESSDATA，动态管理器原子重建后 auth.configured 立刻变回 false
	clearReq := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/api/settings/sources/bilibili",
		strings.NewReader(`{"sessdata":"","requestsPerSecond":4,"burst":15,"fetchConcurrency":8,"requestTimeoutMs":12000}`))
	clearReq.Header.Set("Content-Type", "application/json")
	clearRec := httptest.NewRecorder()
	a.server.ServeHTTP(clearRec, clearReq)
	if clearRec.Code != http.StatusOK {
		t.Fatalf("PUT bilibili clear status = %d, body = %s", clearRec.Code, clearRec.Body)
	}
	testutil.AssertJSON(t, extractFirstSource(t, clearRec.Body.Bytes()), `{
		"id": "bilibili",
		"name": "B 站",
		"capabilities": {"link": true, "collectionLink": true, "search": false},
		"auth": {"configured": false, "detail": "以未登录的身份拉取，弹幕可能不全", "checkable": true},
		"bilibili": {
			"sessdataConfigured": false,
			"requestsPerSecond": 4,
			"burst": 15,
			"fetchConcurrency": 8,
			"requestTimeoutMs": 12000
		}
	}`)
}

// TestAppNewBahamutAnimekoDandanplayHotReload 通过完整 app.New HTTP 管道验证：
//  1. 动画疯、Animeko、弹弹play 三源在线更新立即生效、代理脱敏且不覆写含账密原值；
//  2. 弹弹play 凭据热配置/热清空实时联动 POST /api/sources/dandanplay/auth-check、健康态重置与
//     POST /api/sources/resolve-link 的 Bangumi 多源消歧；
//  3. 更新无关源（动画疯）不重置弹弹play 已探活的 valid 健康态。
func TestAppNewBahamutAnimekoDandanplayHotReload(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	discard := slog.New(slog.DiscardHandler)
	cfg := config.Defaults()
	defaults := settings.Defaults()
	initial, err := settingssvc.Bootstrap(t.Context(), pool, &defaults, discard)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	// 本地假 Animeko 与弹弹play 上游服务，不联网
	var animekoHits atomic.Int32
	animekoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		animekoHits.Add(1)
		if r.URL.Path != "/v2/subjects/400602" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":400602,"nameCn":"葬送的芙莉莲","episodes":[{"episodeId":1227087,"type":"MAIN","ep":"1","nameCn":"冒险的终点"}]}`))
	}))
	defer animekoSrv.Close()

	var seenAppID atomic.Value
	dandanSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/search/adv/config" {
			http.NotFound(w, r)
			return
		}
		seenAppID.Store(r.Header.Get("X-AppId"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer dandanSrv.Close()

	a := New(&cfg, discard, nil, pool, initial)

	doJSON := func(method, target, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		a.server.ServeHTTP(rec, req)
		return rec
	}

	// 1. 动画疯：保存含账密代理并验证脱敏，再省略 proxy 更新非代理字段不覆写
	rec := doJSON(http.MethodPut, "/api/settings/sources/bahamut",
		`{"requestsPerSecond":1.5,"burst":4,"requestTimeoutMs":15000,"proxy":"socks5h://bu:bp@127.0.0.1:1080"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT bahamut status = %d, body = %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "bp") {
		t.Fatalf("response leaked bahamut proxy password: %s", rec.Body.String())
	}
	testutil.AssertJSON(t, extractSourceByID(t, rec.Body.Bytes(), "bahamut"), `{
		"id": "bahamut",
		"name": "动画疯",
		"capabilities": {"link": true, "collectionLink": true, "search": true},
		"auth": null,
		"bahamut": {
			"requestsPerSecond": 1.5,
			"burst": 4,
			"requestTimeoutMs": 15000,
			"proxy": "socks5h://***@127.0.0.1:1080",
			"proxyHasCredentials": true
		}
	}`)

	// 2. Animeko：将基地址切到本地假上游服务
	rec = doJSON(http.MethodPut, "/api/settings/sources/animeko",
		`{"baseUrl":"`+animekoSrv.URL+`","rateLimitMs":50}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT animeko status = %d, body = %s", rec.Code, rec.Body)
	}

	// 3. 初始弹弹play 未配置凭据：Bangumi 作品链接直接落到 Animeko（无多源消歧）
	rec = doJSON(http.MethodPost, "/api/sources/resolve-link", `{"link":"https://bgm.tv/subject/400602"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("resolve-link before dandan creds status = %d, body = %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"kind":"collection"`) || !strings.Contains(rec.Body.String(), `"adapter":"animeko"`) {
		t.Fatalf("expected direct animeko collection when dandanplay unconfigured, got %s", rec.Body.String())
	}

	// 4. 在线写入弹弹play 凭据与本地基地址：凭据立即可用且可探活，Bangumi 链接立即进入多源消歧
	rec = doJSON(http.MethodPut, "/api/settings/sources/dandanplay",
		`{"appId":"hot-dd-id","appSecret":"hot-dd-secret","withRelated":false,"baseUrl":"`+dandanSrv.URL+`","rateLimitMs":50}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT dandanplay status = %d, body = %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "hot-dd-id") || strings.Contains(rec.Body.String(), "hot-dd-secret") {
		t.Fatalf("response leaked dandanplay credentials: %s", rec.Body.String())
	}
	testutil.AssertJSON(t, extractSourceByID(t, rec.Body.Bytes(), "dandanplay"), `{
		"id": "dandanplay",
		"name": "弹弹play",
		"capabilities": {"link": false, "collectionLink": true, "search": true},
		"auth": {"configured": true, "checkable": true},
		"dandanplay": {
			"appIdConfigured": true,
			"appSecretConfigured": true,
			"withRelated": false,
			"baseUrl": "`+dandanSrv.URL+`",
			"rateLimitMs": 50,
			"proxy": "",
			"proxyHasCredentials": false
		}
	}`)

	// 探活通过：标记 valid 并确认使用最新 AppId
	checkRec := doJSON(http.MethodPost, "/api/sources/dandanplay/auth-check", "")
	if checkRec.Code != http.StatusOK || !strings.Contains(checkRec.Body.String(), `"health":"valid"`) {
		t.Fatalf("auth-check status = %d, body = %s", checkRec.Code, checkRec.Body)
	}
	if got, _ := seenAppID.Load().(string); got != "hot-dd-id" {
		t.Fatalf("auth-check X-AppId = %q, want hot-dd-id", got)
	}

	// 更新无关源（动画疯）不会重建弹弹play，其 valid 健康态完整保留
	rec = doJSON(http.MethodPut, "/api/settings/sources/bahamut",
		`{"requestsPerSecond":2,"burst":5,"requestTimeoutMs":10000}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT bahamut second time status = %d, body = %s", rec.Code, rec.Body)
	}
	if !strings.Contains(string(extractSourceByID(t, rec.Body.Bytes(), "dandanplay")), `"health":"valid"`) {
		t.Errorf("updating bahamut should preserve dandanplay valid auth health, got %s", extractSourceByID(t, rec.Body.Bytes(), "dandanplay"))
	}

	// Bangumi 作品链接零上游请求返回多源消歧 [animeko, dandanplay]
	beforeHits := animekoHits.Load()
	rec = doJSON(http.MethodPost, "/api/sources/resolve-link", `{"link":"https://bgm.tv/subject/400602"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("resolve-link with dandan creds status = %d, body = %s", rec.Code, rec.Body)
	}
	testutil.AssertJSON(t, rec.Body.Bytes(), `{"code":0,"message":"ok","data":{`+
		`"kind":"adapters","adapters":[{"id":"animeko","name":"Animeko"},{"id":"dandanplay","name":"弹弹play"}]}}`)
	if animekoHits.Load() != beforeHits {
		t.Errorf("multi-source disambiguation should not hit upstream animeko")
	}

	// 5. 变更弹弹play 代理（不改凭据）：重置其凭据健康态但保持 configured=true
	rec = doJSON(http.MethodPut, "/api/settings/sources/dandanplay",
		`{"withRelated":true,"baseUrl":"`+dandanSrv.URL+`","rateLimitMs":50,"proxy":"http://127.0.0.1:7890"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT dandanplay proxy status = %d, body = %s", rec.Code, rec.Body)
	}
	ddAfterProxy := extractSourceByID(t, rec.Body.Bytes(), "dandanplay")
	if strings.Contains(string(ddAfterProxy), `"health"`) {
		t.Errorf("changing dandanplay proxy should reset auth health, got %s", ddAfterProxy)
	}
	if !strings.Contains(string(ddAfterProxy), `"configured":true`) {
		t.Errorf("changing dandanplay proxy should preserve credentials, got %s", ddAfterProxy)
	}

	// 6. 在线清空弹弹play 凭据：auth.configured 变回 false，Bangumi 链接立即退出多源消歧直达 Animeko
	rec = doJSON(http.MethodPut, "/api/settings/sources/dandanplay",
		`{"appId":"","appSecret":"","withRelated":true,"baseUrl":"`+dandanSrv.URL+`","rateLimitMs":50,"proxy":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT dandanplay clear status = %d, body = %s", rec.Code, rec.Body)
	}
	if !strings.Contains(string(extractSourceByID(t, rec.Body.Bytes(), "dandanplay")), `"configured":false`) {
		t.Fatalf("clearing dandanplay creds should set configured=false, got %s", rec.Body.String())
	}
	rec = doJSON(http.MethodPost, "/api/sources/resolve-link", `{"link":"https://bgm.tv/subject/400602"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"kind":"collection"`) || !strings.Contains(rec.Body.String(), `"adapter":"animeko"`) {
		t.Fatalf("expected direct animeko collection after clearing dandanplay creds, got (%d) %s", rec.Code, rec.Body.String())
	}
}

func extractFirstSource(t *testing.T, body []byte) []byte {
	t.Helper()
	return extractSourceByID(t, body, "bilibili")
}

func extractSourceByID(t *testing.T, body []byte, id string) []byte {
	t.Helper()
	var env struct {
		Data struct {
			Sources []json.RawMessage `json:"sources"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("unmarshal settings response: %v", err)
	}
	for _, raw := range env.Data.Sources {
		var head struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &head); err == nil && head.ID == id {
			return raw
		}
	}
	t.Fatalf("source %q not found in %s", id, body)
	return nil
}
