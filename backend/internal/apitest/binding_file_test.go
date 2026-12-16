package apitest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/server"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// danmakuXML 一份 B 站 XML 弹幕文件，每条弹幕的 dmid 依次为 ids。
func danmakuXML(name string, ids ...string) danmakufile.File {
	ds := make([]string, 0, len(ids)*2)
	for _, id := range ids {
		ds = append(ds, "1.5,1,25,16777215,1373250214,0,d9df08a7,"+id, "弹幕 "+id)
	}
	return testenv.XMLFile(name, ds...)
}

// upload 以 multipart 发出文件（字段 files），检查状态码，返回解出的统一响应。
func upload(t *testing.T, srv *server.Server, target string, files []danmakufile.File, wantStatus int) (message string, data json.RawMessage) {
	t.Helper()
	return sendMultipart(t, srv, http.MethodPost, target, files, nil, wantStatus)
}

// sendMultipart 以 method 发出 multipart 请求：普通字段 fields 和文件（字段 files，可以没有），检查状态码，返回解出的统一响应。
func sendMultipart(t *testing.T, srv *server.Server, method, target string, files []danmakufile.File, fields map[string]string, wantStatus int) (message string, data json.RawMessage) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for name, value := range fields {
		if err := w.WriteField(name, value); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range files {
		part, err := w.CreateFormFile("files", f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(f.Data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), method, target, &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	_, message, data = decodeResponse(t, method+" "+target, rec, wantStatus)
	return message, data
}

func TestFileBinding(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	seedCatalog(t, pool)
	srv := catalogServer(t, pool)

	// 创建：201 和绑定，没有适配器、链接和时长
	_, data := upload(t, srv, "/api/episodes/2/file-bindings",
		[]danmakufile.File{danmakuXML("20130709.xml", "1", "2"), danmakuXML("20130711.xml", "2", "3")}, http.StatusCreated)
	testutil.AssertJSON(t, data, `{
		"id": 5, "kind": "file", "adapter": null, "sourceUrl": null, "sourceLabel": "弹幕文件 · 2 份",
		"title": "20130709", "duration": null, "offset": 0, "status": "active", "contentVersion": 1, "danmakuCount": 3, "maxTimeMs": 1500,
		"lastFetchedAt": null, "fetchAttemptedAt": null, "lastError": null, "seasonBindingId": null
	}`)

	// 追加文件：已有的跳过
	_, data = upload(t, srv, "/api/bindings/5/files",
		[]danmakufile.File{danmakuXML("20130711.xml", "2", "3"), danmakuXML("20150111.xml", "3", "4")}, http.StatusOK)
	var appended struct {
		Binding map[string]json.RawMessage `json:"binding"`
		Files   int                        `json:"files"`
		Skipped int                        `json:"skipped"`
		Added   int                        `json:"added"`
	}
	if err := json.Unmarshal(data, &appended); err != nil {
		t.Fatal(err)
	}
	if appended.Files != 1 || appended.Skipped != 1 || appended.Added != 1 || string(appended.Binding["danmakuCount"]) != "4" {
		t.Errorf("追加文件 = %s", data)
	}

	// 文件列表：不含内容
	_, _, data = call(t, srv, http.MethodGet, "/api/bindings/5/files", "", http.StatusOK)
	var files []map[string]json.RawMessage
	if err := json.Unmarshal(data, &files); err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 || string(files[0]["name"]) != `"20130709.xml"` || string(files[2]["name"]) != `"20150111.xml"` ||
		len(files[0]) != 4 || files[0]["id"] == nil || files[0]["size"] == nil || files[0]["uploadedAt"] == nil {
		t.Errorf("文件列表 = %s", data)
	}

	// 重新解析
	_, _, data = call(t, srv, http.MethodPost, "/api/bindings/5/reparse", "", http.StatusOK)
	if b := decodeObject(t, data); string(b["danmakuCount"]) != "4" || string(b["kind"]) != `"file"` {
		t.Errorf("重新解析 = %s", data)
	}

	// 用弹幕文件建的绑定不能重新拉取；贴链接建的不能追加文件
	assertAPIErrors(t, srv, []apiError{{http.MethodPost, "/api/bindings/5/refetch", `{}`, http.StatusBadRequest, "用弹幕文件建的绑定不能重新拉取"}})
	if message, _ := upload(t, srv, "/api/bindings/1/files", []danmakufile.File{danmakuXML("1.xml", "1")}, http.StatusBadRequest); message != "这个绑定不是用弹幕文件建的" {
		t.Errorf("给贴链接建的绑定追加文件：message=%q", message)
	}
}

func TestFileBindingUploadErrors(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	seedCatalog(t, pool)
	srv := catalogServer(t, pool)

	many := make([]danmakufile.File, 51)
	for i := range many {
		many[i] = danmakuXML("1.xml", "1")
	}
	big := danmakufile.File{Name: "大.xml", Data: bytes.Repeat([]byte("a"), 10<<20+1)}
	nineMB := danmakufile.File{Name: "9.xml", Data: bytes.Repeat([]byte("a"), 9<<20)}

	for _, tt := range []struct {
		name        string
		target      string
		files       []danmakufile.File
		wantStatus  int
		wantMessage string
	}{
		{"没有文件", "/api/episodes/2/file-bindings", nil, http.StatusBadRequest, "请选择要上传的文件"},
		{"超过 50 份", "/api/episodes/2/file-bindings", many, http.StatusBadRequest, "一次最多上传 50 份文件"},
		{"单份超过 10 MB", "/api/episodes/2/file-bindings", []danmakufile.File{big}, http.StatusBadRequest, "「大.xml」超过 10 MB"},
		{
			"合计超过 50 MB", "/api/episodes/2/file-bindings",
			[]danmakufile.File{nineMB, nineMB, nineMB, nineMB, nineMB, nineMB},
			http.StatusRequestEntityTooLarge, "一次上传的文件合计不能超过 50 MB",
		},
		{
			"认不出", "/api/episodes/2/file-bindings",
			[]danmakufile.File{danmakuXML("1.xml", "1"), {Name: "README.html", Data: []byte("<html></html>")}},
			http.StatusUnprocessableEntity, "无法识别「README.html」：不支持的弹幕文件格式或文件不完整（支持：.xml、.json）",
		},
		{"集不存在", "/api/episodes/99/file-bindings", []danmakufile.File{danmakuXML("1.xml", "1")}, http.StatusNotFound, "集不存在"},
		{"集 ID 不合法", "/api/episodes/0/file-bindings", []danmakufile.File{danmakuXML("1.xml", "1")}, http.StatusBadRequest, "集 ID 不合法"},
		{"绑定不存在", "/api/bindings/99/files", []danmakufile.File{danmakuXML("1.xml", "1")}, http.StatusNotFound, "绑定不存在"},
	} {
		if message, _ := upload(t, srv, tt.target, tt.files, tt.wantStatus); message != tt.wantMessage {
			t.Errorf("%s：message = %q, want %q", tt.name, message, tt.wantMessage)
		}
	}
	if n := testenv.QueryInt(t, pool, `SELECT count(*) FROM bindings WHERE kind = 'file'`); n != 0 {
		t.Errorf("建出了 %d 个用弹幕文件建的绑定", n)
	}
}

// TestFileBindingTitleAndDeleteFile 验证上传 XML + 弹弹play JSON 创建独立文件绑定后，
// 可修改标题、按文件 ID 删除单份文件，并在仅剩最后一份文件时拒绝删除（409）。
func TestFileBindingTitleAndDeleteFile(t *testing.T) {
	t.Parallel()
	env := testenv.New(t)
	testenv.SeedEpisodes(t, env.Pool)
	srv := catalogServer(t, env.Pool)

	b, err := env.Bindings.CreateFromFiles(t.Context(), 1, []danmakufile.File{
		testenv.XMLFile("snap1.xml",
			"10.0,1,25,16777215,1700000000,0,u1,101", "OP 開始了",
			"20.0,1,25,16777215,1700000000,0,u2,102", "廣告垃圾",
		),
		{Name: "snap2.json", Data: []byte(`{"comments":[{"cid":201,"p":"30.5,5,16711680,u3","m":"正片高能"}]}`)},
	})
	if err != nil {
		t.Fatalf("CreateFromFiles(xml+json): %v", err)
	}

	_, _, data := call(t, srv, http.MethodPatch, fmt.Sprintf("/api/bindings/%d", b.ID), `{"title":"自定义弹幕标题"}`, http.StatusOK)
	var updated struct {
		Title string `json:"title"`
	}
	if err := json.Unmarshal(data, &updated); err != nil || updated.Title != "自定义弹幕标题" {
		t.Fatalf("update title got %s (%v)", data, err)
	}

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
}
