package request_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
)

type sampleReq struct {
	Name string `json:"name"`
}

func (r *sampleReq) Validate() error {
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		return request.InvalidParam("名称不能为空")
	}
	return nil
}

func TestBindJSON(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(`{"name":"  hello  "}`))
	got, err := request.BindJSON[sampleReq](req)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "hello" {
		t.Errorf("Name = %q, want %q", got.Name, "hello")
	}

	// 非法 JSON 与多余尾部均返回 400
	for _, body := range []string{``, `{"name":`, `{"name":"a"}{"name":"b"}`} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
		_, err := request.BindJSON[sampleReq](r)
		testutil.AssertAppError(t, err, http.StatusBadRequest, "请求参数错误")
	}

	// 业务校验失败返回对应 400 提示
	blank := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(`{"name":"   "}`))
	_, err = request.BindJSON[sampleReq](blank)
	testutil.AssertAppError(t, err, http.StatusBadRequest, "名称不能为空")

	// 超出 MaxBytesReader 限制返回 413
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(`{"name":"way too long"}`))
	r.Body = http.MaxBytesReader(httptest.NewRecorder(), r.Body, 8)
	_, err = request.BindJSON[sampleReq](r)
	testutil.AssertAppError(t, err, http.StatusRequestEntityTooLarge, "请求体过大")
}

func TestPathParamAndPathID(t *testing.T) {
	t.Parallel()

	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/items/42", nil)
	r.SetPathValue("id", "42")
	if got := request.PathParam(r, "id"); got != "42" {
		t.Errorf("PathParam = %q, want %q", got, "42")
	}
	id, err := request.PathID(r, "id", "条目 ID 不合法")
	if err != nil || id != 42 {
		t.Fatalf("PathID = (%d, %v), want (42, nil)", id, err)
	}

	for _, raw := range []string{"", "0", "-1", "abc"} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/items/"+raw, nil)
		r.SetPathValue("id", raw)
		_, err := request.PathID(r, "id", "条目 ID 不合法")
		testutil.AssertAppError(t, err, http.StatusBadRequest, "条目 ID 不合法")
	}
}

func TestQueryInt(t *testing.T) {
	t.Parallel()

	empty := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/items", nil)
	if v, err := request.QueryInt(empty, "fromMs", -1, "起始时间不合法"); err != nil || v != -1 {
		t.Fatalf("QueryInt(empty) = (%d, %v), want (-1, nil)", v, err)
	}

	okReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/items?fromMs=%201200%20", nil)
	if v, err := request.QueryInt(okReq, "fromMs", 0, "起始时间不合法"); err != nil || v != 1200 {
		t.Fatalf("QueryInt(1200) = (%d, %v), want (1200, nil)", v, err)
	}

	bad := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/items?fromMs=abc", nil)
	_, err := request.QueryInt(bad, "fromMs", 0, "起始时间不合法")
	testutil.AssertAppError(t, err, http.StatusBadRequest, "起始时间不合法")
}
