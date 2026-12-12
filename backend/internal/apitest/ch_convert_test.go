package apitest

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/app"
	bindinghandler "github.com/kzw200015/danfuse/backend/internal/binding/handler"
	blockwordhandler "github.com/kzw200015/danfuse/backend/internal/blockword/handler"
	chconverthandler "github.com/kzw200015/danfuse/backend/internal/chconvert/handler"
	dandanhandler "github.com/kzw200015/danfuse/backend/internal/dandan/handler"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	exporthandler "github.com/kzw200015/danfuse/backend/internal/export/handler"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestChConvertAPI(t *testing.T) {
	t.Parallel()
	env := testenv.New(t)
	srv := newServer(app.Handlers{
		ChConvert: chconverthandler.NewHandler(env.ChConvert),
	}, nil)

	_, _, data := call(t, srv, http.MethodGet, "/api/ch-convert", "", http.StatusOK)
	testutil.AssertJSON(t, data, `{"default": 0}`)

	_, _, data = call(t, srv, http.MethodPut, "/api/ch-convert", `{"default": 1}`, http.StatusOK)
	testutil.AssertJSON(t, data, `{"default": 1}`)

	_, _, data = call(t, srv, http.MethodGet, "/api/ch-convert", "", http.StatusOK)
	testutil.AssertJSON(t, data, `{"default": 1}`)

	_, _, data = call(t, srv, http.MethodPut, "/api/ch-convert", `{"default": 2}`, http.StatusOK)
	testutil.AssertJSON(t, data, `{"default": 2}`)

	assertAPIErrors(t, srv, []apiError{
		{http.MethodPut, "/api/ch-convert", `{}`, http.StatusBadRequest, "缺少 default 参数"},
		{http.MethodPut, "/api/ch-convert", `{"default": 3}`, http.StatusBadRequest, "简繁转换模式必须是 0、1 或 2"},
		{http.MethodPut, "/api/ch-convert", `{"default": -1}`, http.StatusBadRequest, "简繁转换模式必须是 0、1 或 2"},
		{http.MethodPut, "/api/ch-convert", `{"default": "1"}`, http.StatusBadRequest, "请求参数错误"},
		{http.MethodPut, "/api/ch-convert", `{`, http.StatusBadRequest, "请求参数错误"},
	})
}

// TestDandanBahamutPrefixAndChConvert 验证：
//  1. 动画疯弹幕输出 [Gamer] 前缀；
//  2. chConvert 显式传参优先于服务端默认，未传/空/非法回退服务端默认；
//  3. 简繁转换发生在 Merge（屏蔽词与跨源去重）之后，条数与屏蔽结果不随 chConvert 漂移；
//  4. 落库原文、管理界面查看弹幕与导出 XML 不受服务端默认简繁转换影响。
func TestDandanBahamutPrefixAndChConvert(t *testing.T) {
	t.Parallel()
	bahaAdapter := &testenv.FakeLinkAdapter{
		AdapterID:   "bahamut",
		DisplayName: "动画疯",
		Prefix:      "bahamut://",
		Videos: map[string]source.Fetched{
			"ep1": {
				Title: "動畫瘋 [1]",
				Danmaku: []danmaku.Danmaku{
					{Platform: danmaku.PlatformBahamut, SourceID: "101", TimeMs: 1000, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "動畫瘋厲害了"},
					{Platform: danmaku.PlatformBahamut, SourceID: "102", TimeMs: 2000, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "劇透警告"},
				},
			},
		},
	}
	biliAdapter := &testenv.FakeLinkAdapter{
		AdapterID:   "bilibili",
		DisplayName: "B 站",
		Prefix:      "bilibili://",
		Videos: map[string]source.Fetched{
			"ep1": {
				Title: "B 站 [1]",
				Danmaku: []danmaku.Danmaku{
					{Platform: danmaku.PlatformBilibili, SourceID: "201", TimeMs: 1000, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "动画疯厉害了"},
					{Platform: danmaku.PlatformBilibili, SourceID: "202", TimeMs: 3000, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "剧透警告"},
				},
			},
		},
	}
	env := testenv.New(t, bahaAdapter, biliAdapter)
	testenv.SeedEpisodes(t, env.Pool)

	// 创建两个远端绑定（动画疯与 B 站），并加一条简体屏蔽词「剧透」
	bahaBinding, err := env.Bindings.Create(t.Context(), 1, "bahamut://ep1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.Bindings.Create(t.Context(), 1, "bilibili://ep1"); err != nil {
		t.Fatal(err)
	}

	srv := newServer(app.Handlers{
		Binding:   bindinghandler.NewHandler(env.Bindings, config.Defaults().DanmakuFile),
		BlockWord: blockwordhandler.NewHandler(env.BlockedWords),
		ChConvert: chconverthandler.NewHandler(env.ChConvert),
		Export:    exporthandler.NewHandler(env.Export),
		Dandan:    dandanhandler.NewHandler(env.Dandan, config.Dandanplay{}),
	}, nil)

	call(t, srv, http.MethodPost, "/api/blocked-words", `{"kind":"keyword","pattern":"剧透"}`, http.StatusCreated)

	fetchComments := func(query string) []struct {
		P string `json:"p"`
		M string `json:"m"`
	} {
		t.Helper()
		rec, body := pluginGet(t, srv, "/dandanplay/api/v2/comment/1"+query, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET comment%s: status %d, body %s", query, rec.Code, body)
		}
		var resp struct {
			Count    int `json:"count"`
			Comments []struct {
				P string `json:"p"`
				M string `json:"m"`
			} `json:"comments"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Count != len(resp.Comments) {
			t.Errorf("count = %d, len = %d", resp.Count, len(resp.Comments))
		}
		return resp.Comments
	}

	texts := func(query string) ([]string, []string) {
		cs := fetchComments(query)
		ms := make([]string, len(cs))
		prefixes := make([]string, len(cs))
		for i, c := range cs {
			ms[i] = c.M
			parts := strings.Split(c.P, ",")
			prefixes[i] = parts[3]
		}
		return ms, prefixes
	}

	// 服务端默认 0（不转换）：「剧透警告」被简体屏蔽词过滤，「劇透警告」因 Merge 在转换前执行得以保留；
	// 两条「動畫瘋厲害了」/「动画疯厉害了」也均保留，且前缀分别为 [Gamer] 与 [BiliBili]。
	gotM, gotP := texts("")
	if diff := cmp.Diff([]string{"動畫瘋厲害了", "动画疯厉害了", "劇透警告"}, gotM); diff != "" {
		t.Errorf("default=0 texts (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"[Gamer]", "[BiliBili]", "[Gamer]"}, gotP); diff != "" {
		t.Errorf("prefixes (-want +got):\n%s", diff)
	}

	// 显式 chConvert=1：全部转为简体，但条数仍为 3（证明转换在 Merge 之后）
	gotM, _ = texts("?chConvert=1")
	if diff := cmp.Diff([]string{"动画疯厉害了", "动画疯厉害了", "剧透警告"}, gotM); diff != "" {
		t.Errorf("chConvert=1 texts (-want +got):\n%s", diff)
	}

	// 显式 chConvert=2：全部转为繁体
	gotM, _ = texts("?chConvert=2")
	if diff := cmp.Diff([]string{"動畫瘋厲害了", "動畫瘋厲害了", "劇透警告"}, gotM); diff != "" {
		t.Errorf("chConvert=2 texts (-want +got):\n%s", diff)
	}

	// 把服务端默认改为 1（转简体）：未传、空值、非法值均回退默认转简体；显式 chConvert=0 尊重客户端返回原文
	call(t, srv, http.MethodPut, "/api/ch-convert", `{"default": 1}`, http.StatusOK)

	for _, q := range []string{"", "?chConvert=", "?chConvert=abc", "?chConvert=9"} {
		gotM, _ = texts(q)
		if diff := cmp.Diff([]string{"动画疯厉害了", "动画疯厉害了", "剧透警告"}, gotM); diff != "" {
			t.Errorf("default=1 query=%q texts (-want +got):\n%s", q, diff)
		}
	}
	gotM, _ = texts("?chConvert=0")
	if diff := cmp.Diff([]string{"動畫瘋厲害了", "动画疯厉害了", "劇透警告"}, gotM); diff != "" {
		t.Errorf("explicit chConvert=0 with default=1 (-want +got):\n%s", diff)
	}

	// 管理界面查看弹幕与导出 XML 均保留原文（繁体），不受服务端默认简繁转换影响
	_, _, viewData := call(t, srv, http.MethodGet, "/api/bindings/1/danmaku", "", http.StatusOK)
	if !strings.Contains(string(viewData), "動畫瘋厲害了") {
		t.Errorf("GET /api/bindings/%d/danmaku should keep original Traditional text, got: %s", bahaBinding.ID, viewData)
	}
	rec := serve(t, srv, http.MethodGet, "/api/bindings/1/export", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "動畫瘋厲害了") {
		t.Errorf("GET /api/bindings/1/export status=%d body=%s, want original Traditional text", rec.Code, rec.Body.String())
	}
}
