package service_test

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/binding/service"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/infra/background"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestCreateBinding(t *testing.T) {
	tests := []struct {
		name         string
		emptyURL     bool
		fetched      source.Fetched
		wantURL      *string
		wantDuration *int32
		wantDanmaku  []danmaku.Danmaku // 按 (platform, source_id) 排序
		wantVersion  int32
		wantMaxTime  int32
	}{
		{
			name:         "有弹幕：源内重复的只留一条，content_version 为 1",
			fetched:      video,
			wantURL:      new("https://fake.test/s1"),
			wantDuration: new(int32(1418)),
			wantDanmaku: []danmaku.Danmaku{
				video.Danmaku[2], video.Danmaku[3], video.Danmaku[0],
			},
			wantVersion: 1,
			wantMaxTime: 61000,
		},
		{
			name:         "弹幕已关闭：0 条，content_version 为 0",
			fetched:      source.Fetched{Title: "关闭了弹幕的视频", Duration: new(600)},
			wantURL:      new("https://fake.test/s1"),
			wantDuration: new(int32(600)),
			wantVersion:  0,
		},
		{
			name:     "无时长、无网页链接、多平台字符串 SourceID",
			emptyURL: true,
			fetched: source.Fetched{
				Title:    "外部源视频",
				Duration: nil,
				Danmaku: []danmaku.Danmaku{
					{Platform: danmaku.Platform("other"), SourceID: "fp:abc", TimeMs: 5000, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "外部1"},
					{Platform: danmaku.Platform("other"), SourceID: "fp:def", TimeMs: 8000, Mode: danmaku.ModeTop, Color: 0xFF0000, Text: "外部2"},
				},
			},
			wantURL:      nil,
			wantDuration: nil,
			wantDanmaku: []danmaku.Danmaku{
				{Platform: danmaku.Platform("other"), SourceID: "fp:abc", TimeMs: 5000, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "外部1"},
				{Platform: danmaku.Platform("other"), SourceID: "fp:def", TimeMs: 8000, Mode: danmaku.ModeTop, Color: 0xFF0000, Text: "外部2"},
			},
			wantVersion: 1,
			wantMaxTime: 8000,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var logs testenv.LockedBuffer
			adapter := &fakeAdapter{sources: map[string]source.Fetched{"s1": tt.fetched}, emptyURL: tt.emptyURL}
			svc, pool := newBindingService(t, adapter, testenv.SlogTo(&logs))

			got, err := svc.Create(t.Context(), 1, "fake/s1")
			if err != nil {
				t.Fatalf("Create: %v", err)
			}

			if got.LastFetchedAt == nil || got.FetchAttemptedAt == nil {
				t.Errorf("lastFetchedAt=%v fetchAttemptedAt=%v, want 都不为空", got.LastFetchedAt, got.FetchAttemptedAt)
			}
			got.LastFetchedAt = nil
			got.FetchAttemptedAt = nil
			want := service.View{
				ID:             1,
				Kind:           service.KindRemote,
				Adapter:        new("fake"),
				SourceURL:      tt.wantURL,
				SourceLabel:    "假弹幕源 s1",
				Title:          tt.fetched.Title,
				Duration:       tt.wantDuration,
				Status:         "active",
				DanmakuCount:   int32(len(tt.wantDanmaku)),
				ContentVersion: tt.wantVersion,
				MaxTimeMs:      tt.wantMaxTime,
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("Create() (-want +got):\n%s", diff)
			}
			if items := readDanmaku(t, pool, got.ID); !slices.Equal(items, tt.wantDanmaku) {
				t.Errorf("落库的弹幕 = %+v\nwant %+v", items, tt.wantDanmaku)
			}

			// 拉取结束的 info 日志：适配器的统计加上新增条数和总条数
			wantLog := fetchedLog(tt.fetched, len(tt.wantDanmaku), len(tt.wantDanmaku))
			if !strings.Contains(logs.String(), wantLog) {
				t.Errorf("日志 = %s\nwant 含 %s", logs.String(), wantLog)
			}
		})
	}
}

func TestCreateBindingFailed(t *testing.T) {
	tests := []struct {
		name        string
		episodeID   int64
		link        string
		err         error // 适配器 Fetch 返回的错误
		wantStatus  int
		wantMessage string
		wantFetches int32
	}{
		{
			name: "无法识别的链接", episodeID: 1, link: "https://example.com/v/1",
			wantStatus: http.StatusBadRequest, wantMessage: "无法识别的链接",
		},
		{
			name: "集不存在：不拉取", episodeID: 3, link: "fake/s1",
			wantStatus: http.StatusNotFound, wantMessage: "集不存在",
		},
		{
			name: "弹幕源不存在", episodeID: 1, link: "fake/gone",
			wantStatus: http.StatusUnprocessableEntity, wantMessage: "视频不存在、已删除或不可见", wantFetches: 1,
		},
		{
			name: "其他上游错误", episodeID: 1, link: "fake/s1",
			err:        &source.Error{Kind: source.Upstream, Message: "B 站接口异常", Err: errors.New("HTTP 503")},
			wantStatus: http.StatusBadGateway, wantMessage: "B 站接口异常", wantFetches: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			adapter := &fakeAdapter{sources: map[string]source.Fetched{"s1": video}, err: tt.err}
			svc, pool := newBindingService(t, adapter, testenv.Logger(t))

			_, err := svc.Create(t.Context(), tt.episodeID, tt.link)

			testutil.AssertAppError(t, err, tt.wantStatus, tt.wantMessage)
			assertSourceCause(t, err, tt.err)
			if n := adapter.fetches.Load(); n != tt.wantFetches {
				t.Errorf("拉取了 %d 次，want %d", n, tt.wantFetches)
			}
			assertNothingWritten(t, pool)
		})
	}
}

// TestCreateBindingDuplicate 同一集用两种写法贴同一个弹幕源：第二次在拉取之前就返回 409；别的集照常可以绑定。
func TestCreateBindingDuplicate(t *testing.T) {
	t.Parallel()
	adapter := &fakeAdapter{sources: map[string]source.Fetched{"s1": video}}
	svc, pool := newBindingService(t, adapter, testenv.Logger(t))

	if _, err := svc.Create(t.Context(), 1, "fake/s1"); err != nil {
		t.Fatalf("第一次 Create: %v", err)
	}
	_, err := svc.Create(t.Context(), 1, "alias/s1")
	testutil.AssertAppError(t, err, http.StatusConflict, "这一集已经绑定过这个弹幕源")
	if n := adapter.fetches.Load(); n != 1 {
		t.Errorf("拉取了 %d 次，want 1：重复的不拉取", n)
	}

	if _, err := svc.Create(t.Context(), 2, "alias/s1"); err != nil {
		t.Errorf("另一集绑定同一个弹幕源：%v", err)
	}
	if n := testenv.QueryInt(t, pool, `SELECT count(*) FROM bindings`); n != 2 {
		t.Errorf("库里有 %d 个绑定，want 2", n)
	}
}

// TestCreateBindingTimeout 上游一直不响应：到总时限 source.FetchTimeout 时按 Upstream 返回 502，库里什么都不留。
// 解析链接（例如跟随短链）也要联网：解析与拉取共用总时限，从解析开始计时。在 synctest 气泡里用假时间，不真等 25 秒。
func TestCreateBindingTimeout(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		adapter *fakeAdapter
	}{
		{"拉取一直不响应", &fakeAdapter{hang: true}},
		{"解析链接一直不返回", &fakeAdapter{parseHang: true}},
		{"解析链接用了 20 秒，拉取一直不响应：25 秒时失败，不是 45 秒", &fakeAdapter{parseDelay: 20 * time.Second, hang: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
				testenv.SeedEpisodes(t, pool)
				bg := background.NewManager()
				t.Cleanup(bg.Shutdown)
				svc := service.NewService(pool, source.NewRegistry(tt.adapter), bg, testenv.Logger(t))

				start := time.Now()
				_, err := svc.Create(t.Context(), 1, "fake/s1")

				testutil.AssertAppError(t, err, http.StatusBadGateway, "B 站接口异常")
				if elapsed := time.Since(start); elapsed != source.FetchTimeout {
					t.Errorf("%v 后才失败，want 总时限 %v", elapsed, source.FetchTimeout)
				}
				assertNothingWritten(t, pool)
			})
		})
	}
}

// TestCreateBindingEpisodeDeleted 拉取期间这一集被删除：404"这一集已被删除"，库里不留绑定和弹幕。
func TestCreateBindingEpisodeDeleted(t *testing.T) {
	t.Parallel()
	adapter := &fakeAdapter{sources: map[string]source.Fetched{"s1": video}}
	adapter.gate()
	svc, pool := newBindingService(t, adapter, testenv.Logger(t))

	errc := make(chan error, 1)
	go func() {
		_, err := svc.Create(t.Context(), 1, "fake/s1")
		errc <- err
	}()
	waitFetching(t, adapter, errc)
	if _, err := pool.Exec(t.Context(), `DELETE FROM episodes WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	close(adapter.release)

	testutil.AssertAppError(t, <-errc, http.StatusNotFound, "这一集已被删除")
	assertNothingWritten(t, pool)
}

// TestCreateBindingConcurrently 同时两次给同一集贴同一个弹幕源：两次都过了拉取前的查重，
// 后写入的撞上唯一约束，一个成功、一个 409，且不留孤儿主表行。
func TestCreateBindingConcurrently(t *testing.T) {
	t.Parallel()
	adapter := &fakeAdapter{sources: map[string]source.Fetched{"s1": video}}
	adapter.gate()
	svc, pool := newBindingService(t, adapter, testenv.Logger(t))

	errc := make(chan error, 2)
	for _, link := range []string{"fake/s1", "alias/s1"} {
		go func() {
			_, err := svc.Create(t.Context(), 1, link)
			errc <- err
		}()
	}
	waitFetching(t, adapter, errc)
	waitFetching(t, adapter, errc)
	close(adapter.release)

	errs := []error{<-errc, <-errc}
	if errs[0] != nil {
		errs[0], errs[1] = errs[1], errs[0]
	}
	if errs[0] != nil {
		t.Errorf("两次都失败：%v；%v", errs[0], errs[1])
	}
	testutil.AssertAppError(t, errs[1], http.StatusConflict, "这一集已经绑定过这个弹幕源")
	if n := testenv.QueryInt(t, pool, `SELECT count(*) FROM bindings`); n != 1 {
		t.Errorf("库里有 %d 个绑定，want 1", n)
	}
	if n := testenv.QueryInt(t, pool, `SELECT count(*) FROM binding_remotes`); n != 1 {
		t.Errorf("库里有 %d 个远端绑定子表行，want 1", n)
	}
}

// TestRefetch 同一个绑定依次重新拉取、清空后重新拉取：新增条数、落库的弹幕与 content_version；
// 每次都用最新的标题和时长、更新拉取时间、记一条 info 日志，不覆盖偏移。
func TestRefetch(t *testing.T) {
	t.Parallel()
	var logs testenv.LockedBuffer
	adapter := &fakeAdapter{sources: map[string]source.Fetched{"s1": video}}
	svc, pool := newBindingService(t, adapter, testenv.SlogTo(&logs))
	id := createS1(t, svc)
	if _, err := svc.Update(t.Context(), id, new(int32(1500)), nil); err != nil {
		t.Fatalf("Update offset: %v", err)
	}
	closed := source.Fetched{Title: "关闭了弹幕的视频", Duration: new(1418)}

	steps := []struct {
		name        string
		fetched     source.Fetched
		replace     bool
		wantAdded   int64
		wantIDs     []string
		wantVersion int32
		wantMaxTime int32 // 最晚一条弹幕的时间
	}{
		{"重新拉取：只插入新弹幕，B 站上删掉的继续保留", videoV2, false, 2, []string{"10", "20", "30", "40", "50"}, 2, 1_200_000},
		{"重新拉取没有新弹幕：content_version 不变", videoV2, false, 0, []string{"10", "20", "30", "40", "50"}, 2, 1_200_000},
		{"清空后重新拉取：恰好是这次的结果，新增条数为总条数", videoV2, true, 4, []string{"20", "30", "40", "50"}, 3, 1_200_000},
		{"清空后重新拉取结果没变：content_version 照样加 1", videoV2, true, 4, []string{"20", "30", "40", "50"}, 4, 1_200_000},
		{"清空后重新拉取，弹幕已关闭：0 条", closed, true, 0, nil, 5, 0},
		{"重新拉取又有了弹幕", video, false, 3, []string{"10", "20", "30"}, 6, 61000},
	}
	prev := getBinding(t, pool, id)
	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			adapter.sources["s1"] = step.fetched

			got, added, err := svc.Refetch(t.Context(), id, step.replace)
			if err != nil {
				t.Fatalf("Refetch: %v", err)
			}

			if added != step.wantAdded {
				t.Errorf("added = %d, want %d", added, step.wantAdded)
			}
			if got.LastFetchedAt == nil || !got.LastFetchedAt.After(*prev.LastFetchedAt) {
				t.Errorf("lastFetchedAt = %v, want 晚于上次拉取的 %v", got.LastFetchedAt, prev.LastFetchedAt)
			}
			got.LastFetchedAt = nil
			got.FetchAttemptedAt = nil
			var wantDuration *int32
			if step.fetched.Duration != nil {
				wantDuration = new(int32(*step.fetched.Duration))
			}
			want := service.View{
				ID:             id,
				Kind:           service.KindRemote,
				Adapter:        new("fake"),
				SourceURL:      new("https://fake.test/s1"),
				SourceLabel:    "假弹幕源 s1",
				Title:          step.fetched.Title,
				Duration:       wantDuration,
				Offset:         1.5,
				Status:         "active",
				DanmakuCount:   int32(len(step.wantIDs)),
				ContentVersion: step.wantVersion,
				MaxTimeMs:      step.wantMaxTime,
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("Refetch() (-want +got):\n%s", diff)
			}
			if ids := sourceIDs(t, pool, id); !slices.Equal(ids, step.wantIDs) {
				t.Errorf("落库的弹幕 = %v, want %v", ids, step.wantIDs)
			}
			prev = getBinding(t, pool, id)

			wantLog := fetchedLog(step.fetched, int(step.wantAdded), len(step.wantIDs))
			if last := strings.TrimSpace(logs.String()); !strings.HasSuffix(last, wantLog) {
				t.Errorf("日志 = %s\nwant 最后一行以 %s 结尾", last, wantLog)
			}
		})
	}
}

// TestRefetchFailed 拉取失败：弹幕源不存在时把绑定标为失效、保留弹幕；其余错误只记下尝试拉取的时间。
// 清空后重新拉取失败时同样不动已有的弹幕。
func TestRefetchFailed(t *testing.T) {
	tests := []struct {
		name        string
		id          int64
		err         error // 适配器 Fetch 返回的错误
		wantStatus  int
		wantMessage string
		wantFetches int32
		wantDead    bool
	}{
		{
			name: "绑定不存在：不拉取", id: 2,
			wantStatus: http.StatusNotFound, wantMessage: "绑定不存在",
		},
		{
			name: "弹幕源不存在：标为失效", id: 1,
			err:        &source.Error{Kind: source.NotFound, Message: "视频不存在、已删除或不可见", Err: errors.New("code -404")},
			wantStatus: http.StatusUnprocessableEntity, wantMessage: "视频不存在、已删除或不可见", wantFetches: 1, wantDead: true,
		},
		{
			name: "其他上游错误", id: 1,
			err:        &source.Error{Kind: source.Upstream, Message: "B 站接口异常", Err: errors.New("HTTP 503")},
			wantStatus: http.StatusBadGateway, wantMessage: "B 站接口异常", wantFetches: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			adapter := &fakeAdapter{sources: map[string]source.Fetched{"s1": video}}
			svc, pool := newBindingService(t, adapter, testenv.Logger(t))
			id := createS1(t, svc)
			before := getBinding(t, pool, id)
			adapter.sources["s1"] = videoV2 // 万一拉取成功了，会多出新弹幕
			adapter.err = tt.err
			adapter.fetches.Store(0)

			_, _, err := svc.Refetch(t.Context(), tt.id, true)

			testutil.AssertAppError(t, err, tt.wantStatus, tt.wantMessage)
			assertSourceCause(t, err, tt.err)
			if n := adapter.fetches.Load(); n != tt.wantFetches {
				t.Errorf("拉取了 %d 次，want %d", n, tt.wantFetches)
			}
			after := getBinding(t, pool, id)
			want := before
			if tt.wantFetches > 0 {
				// 拉取过就记下尝试拉取的时间和失败原因
				if !after.FetchAttemptedAt.After(*before.FetchAttemptedAt) {
					t.Errorf("fetch_attempted_at = %v, want 晚于创建时的 %v", after.FetchAttemptedAt, before.FetchAttemptedAt)
				}
				want.FetchAttemptedAt = after.FetchAttemptedAt
				want.LastError = new(tt.wantMessage)
			}
			if tt.wantDead {
				// 另外只改状态和拉取时间；弹幕、计数、标题、时长、content_version 都不动
				if !after.LastFetchedAt.Equal(*after.FetchAttemptedAt) {
					t.Errorf("last_fetched_at = %v, want 同尝试拉取的时间 %v", after.LastFetchedAt, after.FetchAttemptedAt)
				}
				want.Status, want.LastFetchedAt = new("dead"), after.LastFetchedAt
			}
			if diff := cmp.Diff(want, after); diff != "" {
				t.Errorf("绑定 (-want +got):\n%s", diff)
			}
			if ids := sourceIDs(t, pool, id); !slices.Equal(ids, []string{"10", "20", "30"}) {
				t.Errorf("落库的弹幕 = %v, want 不变", ids)
			}
		})
	}
}

// TestRefetchDeadAndRecover 弹幕源不存在时标为失效；失效期间遇到临时错误，状态不变；弹幕源恢复后拉取成功即恢复正常。
func TestRefetchDeadAndRecover(t *testing.T) {
	t.Parallel()
	var logs testenv.LockedBuffer
	adapter := &fakeAdapter{sources: map[string]source.Fetched{"s1": video}}
	svc, pool := newBindingService(t, adapter, testenv.SlogTo(&logs))
	id := createS1(t, svc)
	// 标为失效时记一条 info 日志，带上适配器给的原因
	wantLog := `level=INFO msg="binding marked dead" binding_id=1 adapter=fake reason="视频不存在、已删除或不可见: code -404"`

	adapter.err = &source.Error{Kind: source.NotFound, Message: "视频不存在、已删除或不可见", Err: errors.New("code -404")}
	_, _, err := svc.Refetch(t.Context(), id, false)
	testutil.AssertAppError(t, err, http.StatusUnprocessableEntity, "视频不存在、已删除或不可见")
	if b := getBinding(t, pool, id); b.Status == nil || *b.Status != "dead" || b.Binding.DanmakuCount != 3 {
		t.Errorf("状态 %v、%d 条弹幕，want dead、保留 3 条", b.Status, b.Binding.DanmakuCount)
	}
	if !strings.Contains(logs.String(), wantLog) {
		t.Errorf("日志 = %s\nwant 含 %s", logs.String(), wantLog)
	}

	adapter.err = &source.Error{Kind: source.Upstream, Message: "B 站接口异常"}
	_, _, err = svc.Refetch(t.Context(), id, true)
	testutil.AssertAppError(t, err, http.StatusBadGateway, "B 站接口异常")
	if b := getBinding(t, pool, id); b.Status == nil || *b.Status != "dead" || b.Binding.DanmakuCount != 3 {
		t.Errorf("状态 %v、%d 条弹幕，want 仍然失效、保留 3 条", b.Status, b.Binding.DanmakuCount)
	}
	if n := strings.Count(logs.String(), "binding marked dead"); n != 1 {
		t.Errorf("标为失效的日志有 %d 条，want 1：临时错误不改状态，也不记", n)
	}

	adapter.err = nil
	adapter.sources["s1"] = videoV2
	got, added, err := svc.Refetch(t.Context(), id, false)
	if err != nil {
		t.Fatalf("Refetch: %v", err)
	}
	if got.Status != "active" || added != 2 || got.DanmakuCount != 5 {
		t.Errorf("状态 %s、新增 %d、共 %d 条，want 恢复正常、新增 2、共 5 条", got.Status, added, got.DanmakuCount)
	}
}

// TestRefetchTimeout 上游一直不响应：拉取到总时限 source.FetchTimeout 时按 Upstream 返回 502，绑定只记下尝试拉取的时间。
func TestRefetchTimeout(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		testenv.SeedEpisodes(t, pool)
		adapter := &fakeAdapter{sources: map[string]source.Fetched{"s1": video}}
		bg := background.NewManager()
		t.Cleanup(bg.Shutdown)
		svc := service.NewService(pool, source.NewRegistry(adapter), bg, testenv.Logger(t))
		id := createS1(t, svc)
		before := getBinding(t, pool, id)
		adapter.hang = true

		start := time.Now()
		_, _, err := svc.Refetch(t.Context(), id, true)

		testutil.AssertAppError(t, err, http.StatusBadGateway, "B 站接口异常")
		if elapsed := time.Since(start); elapsed != source.FetchTimeout {
			t.Errorf("%v 后才失败，want 总时限 %v", elapsed, source.FetchTimeout)
		}
		after := getBinding(t, pool, id)
		if at := after.FetchAttemptedAt; at == nil || !at.Equal(start.Add(source.FetchTimeout)) {
			t.Errorf("fetch_attempted_at = %v, want 超时的时间 %v", at, start.Add(source.FetchTimeout))
		}
		want := before
		want.FetchAttemptedAt = after.FetchAttemptedAt
		want.LastError = new("B 站接口异常")
		if diff := cmp.Diff(want, after); diff != "" {
			t.Errorf("绑定 (-want +got):\n%s", diff)
		}
	})
}

// TestRefetchBindingDeleted 拉取期间绑定被删除：写回时返回 404"绑定已被删除"，拉取结果丢弃，库里不留它的弹幕。
// 弹幕源不存在、要标为失效时也一样。
func TestRefetchBindingDeleted(t *testing.T) {
	tests := []struct {
		name    string
		replace bool
		err     error // 适配器 Fetch 返回的错误
	}{
		{name: "重新拉取"},
		{name: "清空后重新拉取", replace: true},
		{name: "弹幕源不存在", err: &source.Error{Kind: source.NotFound, Message: "视频不存在、已删除或不可见"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			adapter := &fakeAdapter{sources: map[string]source.Fetched{"s1": video}}
			svc, pool := newBindingService(t, adapter, testenv.Logger(t))
			id := createS1(t, svc)
			adapter.sources["s1"] = videoV2
			adapter.err = tt.err
			adapter.gate()

			errc := make(chan error, 1)
			go func() {
				_, _, err := svc.Refetch(t.Context(), id, tt.replace)
				errc <- err
			}()
			waitFetching(t, adapter, errc)
			if _, err := pool.Exec(t.Context(), `DELETE FROM bindings WHERE id = $1`, id); err != nil {
				t.Fatal(err)
			}
			close(adapter.release)

			testutil.AssertAppError(t, <-errc, http.StatusNotFound, "绑定已被删除")
			assertNothingWritten(t, pool)
		})
	}
}

// TestRefetchConcurrently 同一个绑定上的两次拉取同时写回：写入事务先锁住绑定，排队执行，两次都成功、不死锁。
// content_version 只在清空后重新拉取、或真正插入了新弹幕时加 1；danmaku_count 与实际条数一致（由 newBindingService 检查）。
func TestRefetchConcurrently(t *testing.T) {
	// 只少了原始 ID 10 的那条（B 站上删掉了），没有新弹幕：重新拉取不论先写回还是后写回，都插不进新弹幕
	trimmed := source.Fetched{
		Title:    video.Title,
		Duration: video.Duration,
		Danmaku:  []danmaku.Danmaku{video.Danmaku[0], video.Danmaku[3]},
	}
	// 期望不随写回的先后变化；创建时 content_version 为 1，弹幕为 10、20、30
	tests := []struct {
		name        string
		replaces    [2]bool
		fetched     source.Fetched
		wantIDs     []string
		wantVersion int32
	}{
		// 先写回的插入 40、50，后写回的没有新弹幕
		{"两次重新拉取", [2]bool{false, false}, videoV2, []string{"10", "20", "30", "40", "50"}, 2},
		{"重新拉取与清空后重新拉取", [2]bool{false, true}, trimmed, []string{"20", "30"}, 2},
		{"两次清空后重新拉取", [2]bool{true, true}, videoV2, []string{"20", "30", "40", "50"}, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			adapter := &fakeAdapter{sources: map[string]source.Fetched{"s1": video}}
			svc, pool := newBindingService(t, adapter, testenv.Logger(t))
			id := createS1(t, svc)
			adapter.sources["s1"] = tt.fetched
			adapter.gate()

			errc := make(chan error, 2)
			for _, replace := range tt.replaces {
				go func() {
					_, _, err := svc.Refetch(t.Context(), id, replace)
					errc <- err
				}()
			}
			waitFetching(t, adapter, errc)
			waitFetching(t, adapter, errc)
			close(adapter.release)
			for range 2 {
				if err := <-errc; err != nil {
					t.Errorf("Refetch: %v", err)
				}
			}

			if v := getBinding(t, pool, id).Binding.ContentVersion; v != tt.wantVersion {
				t.Errorf("content_version = %d, want %d", v, tt.wantVersion)
			}
			if ids := sourceIDs(t, pool, id); !slices.Equal(ids, tt.wantIDs) {
				t.Errorf("落库的弹幕 = %v, want %v", ids, tt.wantIDs)
			}
		})
	}
}

// TestDifferentBindingsDoNotBlockEachOther 不同绑定的日常写入（共享结构锁 + 各自绑定对象锁）互不阻塞：
// 当 b1 的真实 Refetch 事务停在更新自身 bindings 行上（已持结构共享锁与 b1 对象锁）时，b2 的 Refetch 仍能直接完成。
func TestDifferentBindingsDoNotBlockEachOther(t *testing.T) {
	t.Parallel()
	adapter := &fakeAdapter{sources: map[string]source.Fetched{"s1": video, "s2": video}}
	svc, pool := newBindingService(t, adapter, testenv.Logger(t))
	b1, err := svc.Create(t.Context(), 1, "fake/s1")
	if err != nil {
		t.Fatal(err)
	}
	b2, err := svc.Create(t.Context(), 1, "fake/s2")
	if err != nil {
		t.Fatal(err)
	}

	// 锁住 b1 的物理行，使真实 Refetch(b1) 进入事务并持锁后停在 RecordDanmaku 更新行处
	release := dbtest.HoldRowLock(t, pool, `SELECT id FROM bindings WHERE id = $1 FOR UPDATE`, b1.ID)

	adapter.sources["s1"] = videoV2
	adapter.sources["s2"] = videoV2
	done1 := make(chan error, 1)
	go func() {
		_, _, err := svc.Refetch(t.Context(), b1.ID, false)
		done1 <- err
	}()
	dbtest.WaitLockWaiters(t, pool, 1)

	if _, added, err := svc.Refetch(t.Context(), b2.ID, false); err != nil {
		t.Fatalf("Refetch(b2) blocked or failed: %v", err)
	} else if added != 2 {
		t.Errorf("added = %d, want 2", added)
	}

	release()
	if err := <-done1; err != nil {
		t.Fatalf("Refetch(b1): %v", err)
	}
}

// TestBindingOutOfRangeIDReturns404 极端大 ID（如 math.MaxInt64）在删除与改标题时仍保持 404 契约，而不是返回 500。
func TestBindingOutOfRangeIDReturns404(t *testing.T) {
	t.Parallel()
	svc, _ := newBindingService(t, &fakeAdapter{}, testenv.Logger(t))

	testutil.AssertAppError(t, svc.Delete(t.Context(), math.MaxInt64), http.StatusNotFound, "绑定不存在")
	_, err := svc.Update(t.Context(), math.MaxInt64, nil, new("新标题"))
	testutil.AssertAppError(t, err, http.StatusNotFound, "绑定不存在")
}

// TestRefetchKeepsOffset 拉取期间改了偏移：写回只更新拉取相关的列，不覆盖新的偏移。
func TestRefetchKeepsOffset(t *testing.T) {
	t.Parallel()
	adapter := &fakeAdapter{sources: map[string]source.Fetched{"s1": video}}
	svc, pool := newBindingService(t, adapter, testenv.Logger(t))
	id := createS1(t, svc)
	adapter.gate()

	var got service.View
	errc := make(chan error, 1)
	go func() {
		var err error
		got, _, err = svc.Refetch(t.Context(), id, true)
		errc <- err
	}()
	waitFetching(t, adapter, errc)
	if _, err := svc.Update(t.Context(), id, new(int32(3500)), nil); err != nil {
		t.Fatalf("Update offset: %v", err)
	}
	close(adapter.release)

	if err := <-errc; err != nil {
		t.Fatalf("Refetch: %v", err)
	}
	if got.Offset != 3.5 {
		t.Errorf("Refetch() 的偏移 = %v, want 3.5", got.Offset)
	}
	if b := getBinding(t, pool, id); b.Binding.OffsetMs != 3500 {
		t.Errorf("库里的偏移 = %dms, want 3500ms", b.Binding.OffsetMs)
	}
}

// waitFetching 等一次 Create 或 Refetch 进入拉取（在 started 上报到）；它在拉取之前就返回时立即失败，不挂住测试。
func waitFetching(t *testing.T, adapter *fakeAdapter, errc <-chan error) {
	t.Helper()
	select {
	case <-adapter.started:
	case err := <-errc:
		t.Fatalf("拉取之前就返回了：%v", err)
	}
}

// assertSourceCause adapterErr 是 *source.Error 时，err 带着它的底层原因（只进日志），错误文本里提示只出现一次。
func assertSourceCause(t *testing.T, err, adapterErr error) {
	t.Helper()
	srcErr, ok := errors.AsType[*source.Error](adapterErr)
	if !ok {
		return
	}
	if !errors.Is(err, srcErr.Err) || strings.Count(err.Error(), srcErr.Message) != 1 {
		t.Errorf("err = %v, want 带着底层原因 %v、提示只出现一次", err, srcErr.Err)
	}
}

// videoV2 同一个弹幕源之后再拉取的结果：标题、时长变了；原始 ID 10 的弹幕已在 B 站删除，新增了 40、50。
var videoV2 = source.Fetched{
	Title:    "星海旅人 / 第 1 话（修正版）",
	Duration: new(1420),
	Danmaku: []danmaku.Danmaku{
		video.Danmaku[3],
		video.Danmaku[0],
		{SourceID: "40", TimeMs: 300000, Mode: danmaku.ModeBottom, Color: 0x00FF00, Text: "新来的"},
		{SourceID: "50", TimeMs: 1200000, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "完结撒花"},
	},
	LogAttrs: []slog.Attr{slog.Int("protobuf", 4)},
}

// fetchedLog 绑定 1（集 1）拉取结束时的 info 日志：适配器的统计加上新增条数和拉取后的总条数。
func fetchedLog(f source.Fetched, added, total int) string {
	log := `level=INFO msg="danmaku fetched" binding_id=1 episode_id=1 adapter=fake`
	for _, attr := range f.LogAttrs {
		log += " " + attr.String()
	}
	return log + fmt.Sprintf(" added=%d total=%d", added, total)
}

// sourceIDs 一个绑定落库的弹幕的原始 ID，按 (platform, source_id) 排序。
func sourceIDs(t *testing.T, pool *pgxpool.Pool, bindingID int64) []string {
	t.Helper()
	items := readDanmaku(t, pool, bindingID)
	ids := make([]string, len(items))
	for i, d := range items {
		ids[i] = d.SourceID
	}
	return ids
}

func TestCreateFromTarget(t *testing.T) {
	t.Parallel()
	searcher := &testenv.FakeSearcher{
		AdapterID:   "dandanplay",
		DisplayName: "弹弹play",
		Auth:        &source.AuthStatus{Configured: true},
		Videos: map[string]source.Fetched{
			"ep1": {
				Title:    "第1话 冒险的终点",
				Duration: nil,
				Danmaku: []danmaku.Danmaku{
					{Platform: danmaku.PlatformDandanplay, SourceID: "1001", TimeMs: 1200, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "弹弹弹幕"},
				},
			},
		},
	}
	linkOnly := &testenv.FakeLinkAdapter{
		AdapterID: "linkonly",
		EmptyURL:  true,
		Videos: map[string]source.Fetched{
			"ep1": {
				Title:    "非搜索源正片",
				Duration: new(5400),
				Danmaku: []danmaku.Danmaku{
					{Platform: danmaku.PlatformAnimeko, SourceID: "a-1", TimeMs: 900, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "非搜索源弹幕"},
				},
			},
		},
	}
	env := testenv.New(t, linkOnly, searcher)
	testenv.SeedEpisodes(t, env.Pool)

	got, err := env.Bindings.CreateFromTarget(t.Context(), 1, "dandanplay", "ep:ep1")
	if err != nil {
		t.Fatalf("CreateFromTarget: %v", err)
	}
	if got.Adapter == nil || *got.Adapter != "dandanplay" || got.SourceURL != nil || got.SourceLabel != "弹弹play ep1" || got.DanmakuCount != 1 {
		t.Errorf("got = %+v", got)
	}

	// 非搜索源（仅实现 Adapter 目标编解码）同样支持经 CreateFromTarget 创建绑定
	gotNonSearch, err := env.Bindings.CreateFromTarget(t.Context(), 1, "linkonly", "ep:ep1")
	if err != nil {
		t.Fatalf("CreateFromTarget(non-searcher): %v", err)
	}
	if gotNonSearch.Adapter == nil || *gotNonSearch.Adapter != "linkonly" || gotNonSearch.DanmakuCount != 1 {
		t.Errorf("gotNonSearch = %+v", gotNonSearch)
	}

	// 同集同目标重复绑定返回 409
	_, err = env.Bindings.CreateFromTarget(t.Context(), 1, "dandanplay", "ep:ep1")
	testutil.AssertAppError(t, err, http.StatusConflict, "这一集已经绑定过这个弹幕源")
	_, err = env.Bindings.CreateFromTarget(t.Context(), 1, "linkonly", "ep:ep1")
	testutil.AssertAppError(t, err, http.StatusConflict, "这一集已经绑定过这个弹幕源")

	// 错误边界
	_, err = env.Bindings.CreateFromTarget(t.Context(), 1, "missing", "ep:ep1")
	testutil.AssertAppError(t, err, http.StatusBadRequest, "找不到指定的弹幕源")

	_, err = env.Bindings.CreateFromTarget(t.Context(), 1, "linkonly", "bad-target")
	testutil.AssertAppError(t, err, http.StatusBadRequest, "无效的分集目标")

	_, err = env.Bindings.CreateFromTarget(t.Context(), 1, "dandanplay", "bad-target")
	testutil.AssertAppError(t, err, http.StatusBadRequest, "无效的分集目标")

	_, err = env.Bindings.CreateFromTarget(t.Context(), 999, "dandanplay", "ep:ep1")
	testutil.AssertAppError(t, err, http.StatusNotFound, "集不存在")

	_, err = env.Bindings.CreateFromTarget(t.Context(), 2, "dandanplay", "ep:missing")
	testutil.AssertAppError(t, err, http.StatusUnprocessableEntity, "分集不存在")

	testenv.AssertInvariants(t, env.Pool)
}
