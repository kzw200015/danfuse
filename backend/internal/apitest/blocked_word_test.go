package apitest

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/app"
	blockwordhandler "github.com/kzw200015/danfuse/backend/internal/blockword/handler"
	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// TestBlockedWords 屏蔽词的增删查：响应结构、状态码与参数校验。判断重复、生效的规则见 blockword 与 danmaku 包的测试。
func TestBlockedWords(t *testing.T) {
	t.Parallel()
	env := testenv.New(t)
	srv := newServer(app.Handlers{
		BlockWord: blockwordhandler.NewHandler(env.BlockedWords),
	}, nil)

	_, _, data := call(t, srv, http.MethodGet, "/api/blocked-words", "", http.StatusOK)
	testutil.AssertJSON(t, data, `[]`)

	_, _, data = call(t, srv, http.MethodPost, "/api/blocked-words", `{"kind": "keyword", "pattern": " 剧透 "}`, http.StatusCreated)
	obj := decodeObject(t, data)
	popTime(t, obj, "createdAt")
	testutil.AssertJSON(t, obj, `{"id": 1, "kind": "keyword", "pattern": "剧透"}`)
	call(t, srv, http.MethodPost, "/api/blocked-words", `{"kind": "regex", "pattern": "^\\d+$"}`, http.StatusCreated)

	_, _, data = call(t, srv, http.MethodGet, "/api/blocked-words", "", http.StatusOK)
	var words []map[string]json.RawMessage
	if err := json.Unmarshal(data, &words); err != nil {
		t.Fatal(err)
	}
	for _, w := range words {
		popTime(t, w, "createdAt")
	}
	testutil.AssertJSON(t, words, `[
		{"id": 2, "kind": "regex", "pattern": "^\\d+$"},
		{"id": 1, "kind": "keyword", "pattern": "剧透"}
	]`)

	_, _, data = call(t, srv, http.MethodDelete, "/api/blocked-words/1", "", http.StatusOK)
	testutil.AssertJSON(t, data, `null`)

	assertAPIErrors(t, srv, []apiError{
		{http.MethodPost, "/api/blocked-words", `{"kind": "regex", "pattern": "^\\d+$"}`, http.StatusConflict, "已有相同的屏蔽词"},
		{http.MethodPost, "/api/blocked-words", `{"kind": "regex", "pattern": "(前排"}`, http.StatusBadRequest, "不是合法的正则：missing closing )"},
		{http.MethodPost, "/api/blocked-words", `{"kind": "keyword", "pattern": "  "}`, http.StatusBadRequest, "屏蔽词不能为空"},
		{http.MethodPost, "/api/blocked-words", `{"pattern": "前排"}`, http.StatusBadRequest, "屏蔽词的类型只能是关键词或正则"},
		{http.MethodPost, "/api/blocked-words", `{"kind": `, http.StatusBadRequest, "请求参数错误"},
		{http.MethodDelete, "/api/blocked-words/1", "", http.StatusNotFound, "屏蔽词不存在"},
		{http.MethodDelete, "/api/blocked-words/0", "", http.StatusBadRequest, "屏蔽词 ID 不合法"},
		{http.MethodDelete, "/api/blocked-words/abc", "", http.StatusBadRequest, "屏蔽词 ID 不合法"},
	})
}

// TestBlockedWordsBatchAndTest 验证批量导入屏蔽词（含重复跳过）与按集试测接口。
func TestBlockedWordsBatchAndTest(t *testing.T) {
	t.Parallel()
	env := testenv.New(t)
	testenv.SeedEpisodes(t, env.Pool)
	if _, err := env.Bindings.CreateFromFiles(t.Context(), 1, []danmakufile.File{
		testenv.XMLFile("snap1.xml",
			"10.0,1,25,16777215,1700000000,0,u1,101", "OP 開始了",
			"20.0,1,25,16777215,1700000000,0,u2,102", "廣告垃圾",
		),
		{Name: "snap2.json", Data: []byte(`{"comments":[{"cid":201,"p":"30.5,5,16711680,u3","m":"正片高能"}]}`)},
	}); err != nil {
		t.Fatalf("CreateFromFiles: %v", err)
	}
	srv := newServer(app.Handlers{
		BlockWord: blockwordhandler.NewHandler(env.BlockedWords),
	}, nil)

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
}
