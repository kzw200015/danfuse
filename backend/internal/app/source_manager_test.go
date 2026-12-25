package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

// trackedFakeAdapter 带实例编号、凭据健康追踪、空闲连接关闭计数与可控阻塞 Fetch 的假适配器。
type trackedFakeAdapter struct {
	id         string
	name       string
	generation int
	configured bool
	auth       *source.AuthTracker
	closed     atomic.Int32
	fetchFn    func(ctx context.Context, generation int) (source.Fetched, error)
}

var (
	_ source.Adapter       = (*trackedFakeAdapter)(nil)
	_ source.EpisodeLinker = (*trackedFakeAdapter)(nil)
	_ source.Authenticator = (*trackedFakeAdapter)(nil)
	_ idleConnectionCloser = (*trackedFakeAdapter)(nil)
)

func (a *trackedFakeAdapter) ID() string   { return a.id }
func (a *trackedFakeAdapter) Name() string { return a.name }
func (a *trackedFakeAdapter) Describe(source.Ref) (source.Display, error) {
	return source.Display{Label: a.name}, nil
}

func (a *trackedFakeAdapter) EncodeTarget(r source.Ref) (string, error) {
	return string(r), nil
}

func (a *trackedFakeAdapter) ResolveTarget(target string) (source.Ref, error) {
	return source.Ref(target), nil
}

func (a *trackedFakeAdapter) ParseEpisodeLink(_ context.Context, link string) (source.Ref, error) {
	prefix := a.id + "://"
	if rest, ok := strings.CutPrefix(link, prefix); ok {
		return source.Ref(rest), nil
	}
	return nil, source.ErrUnrecognized
}

func (a *trackedFakeAdapter) Fetch(ctx context.Context, _ source.Ref) (source.Fetched, error) {
	if a.fetchFn != nil {
		return a.fetchFn(ctx, a.generation)
	}
	return source.Fetched{Title: a.id}, nil
}

func (a *trackedFakeAdapter) AuthStatus() *source.AuthStatus {
	if a.auth == nil {
		return nil
	}
	return a.auth.Status(a.configured, "未配置")
}

func (a *trackedFakeAdapter) CheckAuth(context.Context) (*source.AuthStatus, error) {
	if a.auth == nil {
		return nil, source.ErrAuthCheckUnsupported
	}
	if !a.configured {
		return a.AuthStatus(), nil
	}
	seq := a.auth.NextSeq()
	return a.auth.Update(seq, source.AuthHealthValid, "凭据有效"), nil
}

func (a *trackedFakeAdapter) CloseIdleConnections() {
	a.closed.Add(1)
}

func TestSourceManagerLazyRebuildAndInflightSafety(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	discard := slog.New(slog.DiscardHandler)
	settings := settingssvc.NewService(pool, discard)
	defaults := config.Defaults()
	defaults.Sources.Bilibili.Sessdata = "init-sessdata"
	defaults.Sources.Dandanplay.AppID = "dd-id"
	defaults.Sources.Dandanplay.AppSecret = "dd-secret"
	if err := settings.Bootstrap(t.Context(), &defaults); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	var (
		mu             sync.Mutex
		biliInstances  []*trackedFakeAdapter
		bahaInstances  []*trackedFakeAdapter
		aniInstances   []*trackedFakeAdapter
		ddInstances    []*trackedFakeAdapter
		inflightEnter  = make(chan struct{})
		inflightResume = make(chan struct{})
	)

	factory := SourceAdapterFactory{
		NewBilibili: func(cfg config.Bilibili, _ *slog.Logger) source.Adapter {
			mu.Lock()
			defer mu.Unlock()
			gen := len(biliInstances) + 1
			inst := &trackedFakeAdapter{
				id:         "bilibili",
				name:       "B 站",
				generation: gen,
				configured: cfg.Sessdata != "",
				auth:       &source.AuthTracker{},
				fetchFn: func(_ context.Context, g int) (source.Fetched, error) {
					if g == 1 {
						close(inflightEnter)
						<-inflightResume
					}
					return source.Fetched{Title: "bili-gen-" + string(rune('0'+g))}, nil
				},
			}
			biliInstances = append(biliInstances, inst)
			return inst
		},
		NewBahamut: func(config.Bahamut, *slog.Logger) source.Adapter {
			mu.Lock()
			defer mu.Unlock()
			inst := &trackedFakeAdapter{id: "bahamut", name: "动画疯", generation: len(bahaInstances) + 1}
			bahaInstances = append(bahaInstances, inst)
			return inst
		},
		NewAnimeko: func(config.Animeko, *slog.Logger) source.Adapter {
			mu.Lock()
			defer mu.Unlock()
			inst := &trackedFakeAdapter{id: "animeko", name: "Animeko", generation: len(aniInstances) + 1}
			aniInstances = append(aniInstances, inst)
			return inst
		},
		NewDandanplay: func(cfg config.DandanplaySource, _ *slog.Logger) source.Adapter {
			mu.Lock()
			defer mu.Unlock()
			inst := &trackedFakeAdapter{
				id:         "dandanplay",
				name:       "弹弹play",
				generation: len(ddInstances) + 1,
				configured: cfg.AppID != "" && cfg.AppSecret != "",
				auth:       &source.AuthTracker{},
			}
			ddInstances = append(ddInstances, inst)
			return inst
		},
	}

	reg := source.NewDynamicRegistry(newSourceManager(settings, discard, factory))

	// 1. 构造阶段不做 IO，未创建任何适配器
	if len(biliInstances) != 0 || len(bahaInstances) != 0 || len(aniInstances) != 0 || len(ddInstances) != 0 {
		t.Fatalf("manager construction should be lazy, got counts=(%d,%d,%d,%d)",
			len(biliInstances), len(bahaInstances), len(aniInstances), len(ddInstances))
	}

	// 2. 首次读取后分别将 B 站与弹弹play 的健康态标为 valid
	stBili, err := reg.CheckAuth(t.Context(), "bilibili")
	if err != nil || stBili == nil || stBili.Health != source.AuthHealthValid {
		t.Fatalf("CheckAuth(bilibili) = (%+v, %v), want valid", stBili, err)
	}
	stDD, err := reg.CheckAuth(t.Context(), "dandanplay")
	if err != nil || stDD == nil || stDD.Health != source.AuthHealthValid {
		t.Fatalf("CheckAuth(dandanplay) = (%+v, %v), want valid", stDD, err)
	}

	// 3. 配置未变时重复调用 Get / Descriptors / ResolveLink：全部复用原实例并保留健康态
	if _, err := reg.Get(t.Context(), "bilibili"); err != nil {
		t.Fatalf("Get(bilibili): %v", err)
	}
	if _, err := reg.ResolveLink(t.Context(), "bilibili://ep1", ""); err != nil {
		t.Fatalf("ResolveLink: %v", err)
	}
	descs, err := reg.Descriptors(t.Context())
	if err != nil {
		t.Fatalf("Descriptors: %v", err)
	}
	if len(descs) != 4 || descs[0].Auth.Health != source.AuthHealthValid || descs[3].Auth.Health != source.AuthHealthValid {
		t.Fatalf("unchanged config should preserve AuthTracker state, got descs = %+v", descs)
	}
	if len(biliInstances) != 1 || len(bahaInstances) != 1 || len(aniInstances) != 1 || len(ddInstances) != 1 {
		t.Fatalf("unchanged config rebuilt adapters: counts=(%d,%d,%d,%d), want (1,1,1,1)",
			len(biliInstances), len(bahaInstances), len(aniInstances), len(ddInstances))
	}

	// 4. 启动一个持旧 B 站实例的在途 Fetch，在它阻塞期间修改 B 站配置
	oldBili, err := reg.Get(t.Context(), "bilibili")
	if err != nil {
		t.Fatalf("Get(bilibili) before update: %v", err)
	}
	inflightDone := make(chan source.Fetched, 1)
	inflightErr := make(chan error, 1)
	go func() {
		f, err := oldBili.Fetch(t.Context(), source.Ref("1"))
		if err != nil {
			inflightErr <- err
			return
		}
		inflightDone <- f
	}()
	<-inflightEnter

	// 仅修改 B 站配置（其余 3 个源不动）
	newCookie := "updated-sessdata"
	if err := settings.UpdateSourceBilibili(t.Context(), settingssvc.UpdateSourceBilibiliParams{
		Sessdata:          &newCookie,
		RequestsPerSecond: 5,
		Burst:             12,
		FetchConcurrency:  8,
		RequestTimeout:    20 * time.Second,
	}); err != nil {
		t.Fatalf("UpdateSourceBilibili: %v", err)
	}

	// 新请求立刻拿到第 2 代 B 站实例，旧实例收到 CloseIdleConnections，其余 3 源零重建且弹弹play 保留健康态
	descs, err = reg.Descriptors(t.Context())
	if err != nil {
		t.Fatalf("Descriptors after update: %v", err)
	}
	if len(biliInstances) != 2 {
		t.Fatalf("bilibili build count = %d, want 2", len(biliInstances))
	}
	if len(bahaInstances) != 1 || len(aniInstances) != 1 || len(ddInstances) != 1 {
		t.Fatalf("unchanged sources rebuilt: baha=%d ani=%d dd=%d, want (1,1,1)",
			len(bahaInstances), len(aniInstances), len(ddInstances))
	}
	if got := biliInstances[0].closed.Load(); got != 1 {
		t.Errorf("old bilibili CloseIdleConnections calls = %d, want 1", got)
	}
	if bahaInstances[0].closed.Load() != 0 || aniInstances[0].closed.Load() != 0 || ddInstances[0].closed.Load() != 0 {
		t.Errorf("unchanged sources should not close idle connections")
	}
	if descs[0].Auth == nil || !descs[0].Auth.Configured || descs[0].Auth.Health != "" {
		t.Errorf("rebuilt bilibili auth = %+v, want configured=true and reset health", descs[0].Auth)
	}
	if descs[3].Auth == nil || descs[3].Auth.Health != source.AuthHealthValid {
		t.Errorf("unchanged dandanplay auth = %+v, want preserved valid health", descs[3].Auth)
	}

	// 新发起的 Fetch 立刻走第 2 代实例
	newBili, err := reg.Get(t.Context(), "bilibili")
	if err != nil {
		t.Fatalf("Get(bilibili) after update: %v", err)
	}
	newFetched, err := newBili.Fetch(t.Context(), source.Ref("2"))
	if err != nil || newFetched.Title != "bili-gen-2" {
		t.Fatalf("new Fetch = (%+v, %v), want bili-gen-2", newFetched, err)
	}

	// 放行在途旧请求，确认平稳完成
	close(inflightResume)
	select {
	case err := <-inflightErr:
		t.Fatalf("inflight Fetch err = %v", err)
	case oldFetched := <-inflightDone:
		if oldFetched.Title != "bili-gen-1" {
			t.Fatalf("inflight Fetch title = %q, want bili-gen-1", oldFetched.Title)
		}
	}
}

type failingSourceSettingsReader struct {
	sourceSettingsReader
	failBili atomic.Bool
}

func (r *failingSourceSettingsReader) SourceBilibili(ctx context.Context) (config.Bilibili, error) {
	if r.failBili.Load() {
		return config.Bilibili{}, errors.New("db temporarily unavailable")
	}
	return r.sourceSettingsReader.SourceBilibili(ctx)
}

func TestSourceManagerPropagatesDBErrorWithoutCorruptingCache(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	discard := slog.New(slog.DiscardHandler)
	settings := settingssvc.NewService(pool, discard)
	defaults := config.Defaults()
	if err := settings.Bootstrap(t.Context(), &defaults); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	reader := &failingSourceSettingsReader{sourceSettingsReader: settings}
	var builds atomic.Int32
	factory := SourceAdapterFactory{
		NewBilibili: func(config.Bilibili, *slog.Logger) source.Adapter {
			builds.Add(1)
			return &trackedFakeAdapter{id: "bilibili", name: "B 站"}
		},
	}
	reg := source.NewDynamicRegistry(newSourceManager(reader, discard, factory))

	first, err := reg.Get(t.Context(), "bilibili")
	if err != nil {
		t.Fatalf("initial Get: %v", err)
	}

	reader.failBili.Store(true)
	if _, err := reg.Get(t.Context(), "bilibili"); err == nil {
		t.Fatal("Get during DB failure = nil, want error")
	}
	if _, err := reg.Descriptors(t.Context()); err == nil {
		t.Fatal("Descriptors during DB failure = nil, want error")
	}

	// 数据库恢复后配置未变，仍复用先前缓存的实例
	reader.failBili.Store(false)
	again, err := reg.Get(t.Context(), "bilibili")
	if err != nil {
		t.Fatalf("Get after recovery: %v", err)
	}
	if again != first || builds.Load() != 1 {
		t.Errorf("recovery should reuse cached adapter: same=%v builds=%d", again == first, builds.Load())
	}
}

// TestAppNewBilibiliHotReload 通过完整 app.New HTTP 管道验证：
// 在线更新与清空 B 站 SESSDATA 及限流超时后，响应与后续 GET /api/settings 立即反映最新配置与动态重建后的凭据状态。
func TestAppNewBilibiliHotReload(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	discard := slog.New(slog.DiscardHandler)
	cfg := config.Defaults()
	if err := settingssvc.NewService(pool, discard).Bootstrap(t.Context(), &cfg); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	a := New(&cfg, discard, nil, pool)
	h := a.server.(http.Handler)

	// 1. 在线写入 SESSDATA 与新参数
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/api/settings/sources/bilibili",
		strings.NewReader(`{"sessdata":"hot-cookie%2C1","requestsPerSecond":4,"burst":15,"fetchConcurrency":8,"requestTimeout":12}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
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
			"requestTimeout": 12
		}
	}`)

	// 2. 在线清空 SESSDATA，动态管理器原子重建后 auth.configured 立刻变回 false
	clearReq := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/api/settings/sources/bilibili",
		strings.NewReader(`{"sessdata":"","requestsPerSecond":4,"burst":15,"fetchConcurrency":8,"requestTimeout":12}`))
	clearReq.Header.Set("Content-Type", "application/json")
	clearRec := httptest.NewRecorder()
	h.ServeHTTP(clearRec, clearReq)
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
			"requestTimeout": 12
		}
	}`)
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

// trackedSharedCollector 在 trackedFakeAdapter 上补充共享链接认领能力，用于验证多源消歧随凭据热变更联动。
type trackedSharedCollector struct {
	*trackedFakeAdapter
	sharedPrefix string
}

var (
	_ source.Collector         = (*trackedSharedCollector)(nil)
	_ source.SharedLinkMatcher = (*trackedSharedCollector)(nil)
)

func (a *trackedSharedCollector) MatchCollectionLink(link string) bool {
	return strings.HasPrefix(link, a.sharedPrefix)
}

func (a *trackedSharedCollector) ParseCollectionLink(_ context.Context, link string) ([]source.CollectionCandidate, error) {
	if !a.MatchCollectionLink(link) {
		return nil, source.ErrUnrecognized
	}
	return []source.CollectionCandidate{{Kind: "MAIN", Ref: source.CollectionRef(`"c1"`)}}, nil
}

func (a *trackedSharedCollector) ListCollection(context.Context, source.CollectionRef) (source.Collection, error) {
	return source.Collection{Title: a.name}, nil
}

func (a *trackedSharedCollector) DescribeCollection(source.CollectionRef) (source.Display, error) {
	return source.Display{Label: a.name}, nil
}

func TestSourceManagerRebuildsBahamutAnimekoDandanplayIndependently(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	discard := slog.New(slog.DiscardHandler)
	settings := settingssvc.NewService(pool, discard)
	defaults := config.Defaults()
	defaults.Sources.Bilibili.Sessdata = "bili-cookie"
	defaults.Sources.Dandanplay.AppID = "dd-id"
	defaults.Sources.Dandanplay.AppSecret = "dd-secret"
	if err := settings.Bootstrap(t.Context(), &defaults); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	var (
		mu            sync.Mutex
		biliInstances []*trackedFakeAdapter
		bahaInstances []*trackedFakeAdapter
		aniInstances  []*trackedFakeAdapter
		ddInstances   []*trackedFakeAdapter
	)

	const bgmLink = "https://bgm.tv/subject/400602"

	factory := SourceAdapterFactory{
		NewBilibili: func(cfg config.Bilibili, _ *slog.Logger) source.Adapter {
			mu.Lock()
			defer mu.Unlock()
			inst := &trackedFakeAdapter{
				id:         "bilibili",
				name:       "B 站",
				generation: len(biliInstances) + 1,
				configured: cfg.Sessdata != "",
				auth:       &source.AuthTracker{},
			}
			biliInstances = append(biliInstances, inst)
			return inst
		},
		NewBahamut: func(config.Bahamut, *slog.Logger) source.Adapter {
			mu.Lock()
			defer mu.Unlock()
			inst := &trackedFakeAdapter{id: "bahamut", name: "动画疯", generation: len(bahaInstances) + 1}
			bahaInstances = append(bahaInstances, inst)
			return inst
		},
		NewAnimeko: func(config.Animeko, *slog.Logger) source.Adapter {
			mu.Lock()
			defer mu.Unlock()
			base := &trackedFakeAdapter{id: "animeko", name: "Animeko", generation: len(aniInstances) + 1}
			aniInstances = append(aniInstances, base)
			return &trackedSharedCollector{trackedFakeAdapter: base, sharedPrefix: "https://bgm.tv/subject/"}
		},
		NewDandanplay: func(cfg config.DandanplaySource, _ *slog.Logger) source.Adapter {
			mu.Lock()
			defer mu.Unlock()
			base := &trackedFakeAdapter{
				id:         "dandanplay",
				name:       "弹弹play",
				generation: len(ddInstances) + 1,
				configured: cfg.AppID != "" && cfg.AppSecret != "",
				auth:       &source.AuthTracker{},
			}
			ddInstances = append(ddInstances, base)
			return &trackedSharedCollector{trackedFakeAdapter: base, sharedPrefix: "https://bgm.tv/subject/"}
		},
	}

	reg := source.NewDynamicRegistry(newSourceManager(settings, discard, factory))

	// 初始：初始化全部 4 源，将 B 站与弹弹play 标为 valid
	if _, err := reg.Descriptors(t.Context()); err != nil {
		t.Fatalf("Descriptors: %v", err)
	}
	if _, err := reg.CheckAuth(t.Context(), "bilibili"); err != nil {
		t.Fatalf("CheckAuth(bilibili): %v", err)
	}
	if _, err := reg.CheckAuth(t.Context(), "dandanplay"); err != nil {
		t.Fatalf("CheckAuth(dandanplay): %v", err)
	}

	// 1. 仅修改动画疯：只重建动画疯，关闭旧连接池，其余 3 源保留实例与健康态
	if err := settings.UpdateSourceBahamut(t.Context(), settingssvc.UpdateSourceBahamutParams{
		RequestsPerSecond: 3.5,
		Burst:             7,
		RequestTimeout:    15 * time.Second,
		Proxy:             new("http://127.0.0.1:7890"),
	}); err != nil {
		t.Fatalf("UpdateSourceBahamut: %v", err)
	}
	descs, err := reg.Descriptors(t.Context())
	if err != nil {
		t.Fatalf("Descriptors after bahamut: %v", err)
	}
	if len(biliInstances) != 1 || len(bahaInstances) != 2 || len(aniInstances) != 1 || len(ddInstances) != 1 {
		t.Fatalf("counts after bahamut = (%d,%d,%d,%d), want (1,2,1,1)",
			len(biliInstances), len(bahaInstances), len(aniInstances), len(ddInstances))
	}
	if bahaInstances[0].closed.Load() != 1 {
		t.Errorf("old bahamut CloseIdleConnections = %d, want 1", bahaInstances[0].closed.Load())
	}
	if descs[0].Auth.Health != source.AuthHealthValid || descs[3].Auth.Health != source.AuthHealthValid {
		t.Errorf("bahamut update should preserve bilibili and dandanplay auth health: %+v", descs)
	}

	// 2. 仅修改 Animeko：只重建 Animeko，其余 3 源不受影响
	if err := settings.UpdateSourceAnimeko(t.Context(), settingssvc.UpdateSourceAnimekoParams{
		BaseURL:   "https://mirror.animeko.org",
		RateLimit: 350 * time.Millisecond,
		Proxy:     new("socks5://127.0.0.1:1080"),
	}); err != nil {
		t.Fatalf("UpdateSourceAnimeko: %v", err)
	}
	descs, err = reg.Descriptors(t.Context())
	if err != nil {
		t.Fatalf("Descriptors after animeko: %v", err)
	}
	if len(biliInstances) != 1 || len(bahaInstances) != 2 || len(aniInstances) != 2 || len(ddInstances) != 1 {
		t.Fatalf("counts after animeko = (%d,%d,%d,%d), want (1,2,2,1)",
			len(biliInstances), len(bahaInstances), len(aniInstances), len(ddInstances))
	}
	if aniInstances[0].closed.Load() != 1 {
		t.Errorf("old animeko CloseIdleConnections = %d, want 1", aniInstances[0].closed.Load())
	}
	if descs[0].Auth.Health != source.AuthHealthValid || descs[3].Auth.Health != source.AuthHealthValid {
		t.Errorf("animeko update should preserve bilibili and dandanplay auth health: %+v", descs)
	}

	// 3. 变更弹弹play 代理或基地址：只重建弹弹play 并重置其凭据健康态，B 站仍保留 valid
	if err := settings.UpdateSourceDandanplay(t.Context(), settingssvc.UpdateSourceDandanplayParams{
		WithRelated: true,
		BaseURL:     "https://proxy.dandanplay.example",
		RateLimit:   200 * time.Millisecond,
		Proxy:       new("http://127.0.0.1:8080"),
	}); err != nil {
		t.Fatalf("UpdateSourceDandanplay(baseUrl/proxy): %v", err)
	}
	descs, err = reg.Descriptors(t.Context())
	if err != nil {
		t.Fatalf("Descriptors after dandanplay: %v", err)
	}
	if len(biliInstances) != 1 || len(bahaInstances) != 2 || len(aniInstances) != 2 || len(ddInstances) != 2 {
		t.Fatalf("counts after dandanplay = (%d,%d,%d,%d), want (1,2,2,2)",
			len(biliInstances), len(bahaInstances), len(aniInstances), len(ddInstances))
	}
	if ddInstances[0].closed.Load() != 1 {
		t.Errorf("old dandanplay CloseIdleConnections = %d, want 1", ddInstances[0].closed.Load())
	}
	if descs[3].Auth == nil || !descs[3].Auth.Configured || descs[3].Auth.Health != "" {
		t.Errorf("dandanplay auth after rebuild = %+v, want configured=true and reset health", descs[3].Auth)
	}
	if descs[0].Auth.Health != source.AuthHealthValid {
		t.Errorf("bilibili auth should remain valid, got %+v", descs[0].Auth)
	}

	// 4. 多源链接消歧随弹弹play 凭据清空/恢复实时切换
	resBoth, err := reg.ResolveCollectionLink(t.Context(), bgmLink, "")
	if err != nil {
		t.Fatalf("ResolveCollectionLink(both): %v", err)
	}
	if len(resBoth.Adapters) != 2 || resBoth.Adapters[0].ID != "animeko" || resBoth.Adapters[1].ID != "dandanplay" {
		t.Fatalf("ResolveCollectionLink(both) adapters = %+v, want [animeko, dandanplay]", resBoth.Adapters)
	}

	// 清空弹弹play 凭据后仅剩 Animeko，不触发多源消歧
	if err := settings.UpdateSourceDandanplay(t.Context(), settingssvc.UpdateSourceDandanplayParams{
		AppID:       new(""),
		AppSecret:   new(""),
		WithRelated: true,
		BaseURL:     "https://proxy.dandanplay.example",
		RateLimit:   200 * time.Millisecond,
	}); err != nil {
		t.Fatalf("UpdateSourceDandanplay(clear creds): %v", err)
	}
	resSingle, err := reg.ResolveCollectionLink(t.Context(), bgmLink, "")
	if err != nil {
		t.Fatalf("ResolveCollectionLink(cleared): %v", err)
	}
	if len(resSingle.Adapters) != 0 || resSingle.Adapter == nil || resSingle.Adapter.ID() != "animeko" {
		t.Fatalf("ResolveCollectionLink(cleared) = %+v, want single animeko", resSingle)
	}
}

// TestAppNewBahamutAnimekoDandanplayHotReload 通过完整 app.New HTTP 管道验证：
//  1. 动画疯、Animeko、弹弹play 三源在线更新立即生效、代理脱敏且不覆写含账密原值；
//  2. 弹弹play 凭据热配置/热清空实时联动 POST /api/sources/dandanplay/auth-check、健康态重置与
//     POST /api/sources/resolve-link 的 Bangumi 多源消歧。
func TestAppNewBahamutAnimekoDandanplayHotReload(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	discard := slog.New(slog.DiscardHandler)
	cfg := config.Defaults()
	if err := settingssvc.NewService(pool, discard).Bootstrap(t.Context(), &cfg); err != nil {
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

	a := New(&cfg, discard, nil, pool)
	h := a.server.(http.Handler)

	doJSON := func(method, target, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 1. 动画疯：保存含账密代理并验证脱敏，再省略 proxy 更新非代理字段不覆写
	rec := doJSON(http.MethodPut, "/api/settings/sources/bahamut",
		`{"requestsPerSecond":1.5,"burst":4,"requestTimeout":15,"proxy":"socks5h://bu:bp@127.0.0.1:1080"}`)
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
			"requestTimeout": 15,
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
