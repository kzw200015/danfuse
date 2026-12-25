package testutil

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/infra/logger"
)

// FakeResponse FakeTransport 按队列回放的单条预设 HTTP 响应。
type FakeResponse struct {
	Status      int
	ContentType string
	Body        []byte
	Err         error
}

// RecordedRequest FakeTransport 记录的每次请求摘要，供测试断言请求头与路径。
type RecordedRequest struct {
	Method     string
	RequestURI string
	Header     http.Header
}

// FakeTransport 按 RequestURI 队列回放预设响应的 http.RoundTripper：
// 同一 URI 队列长度大于 1 时逐次消费，仅剩最后一条时重复返回；收到未预设请求直接终止测试。
type FakeTransport struct {
	t         *testing.T
	mu        sync.Mutex
	responses map[string][]FakeResponse
	calls     map[string]int
	requests  []RecordedRequest
}

var _ http.RoundTripper = (*FakeTransport)(nil)

// NewFakeTransport 构造一个线程安全的 HTTP 回放测试桩。
func NewFakeTransport(t *testing.T, responses map[string][]FakeResponse) *FakeTransport {
	t.Helper()
	return &FakeTransport{
		t:         t,
		responses: responses,
		calls:     make(map[string]int),
	}
}

func (f *FakeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	key := req.URL.RequestURI()
	f.mu.Lock()
	f.calls[key]++
	f.requests = append(f.requests, RecordedRequest{
		Method:     req.Method,
		RequestURI: key,
		Header:     req.Header.Clone(),
	})
	queue := f.responses[key]
	var r FakeResponse
	switch len(queue) {
	case 0:
		f.mu.Unlock()
		f.t.Errorf("unexpected request: %s %s", req.Method, req.URL.String())
		return nil, fmt.Errorf("unexpected request: %s %s", req.Method, req.URL.String())
	case 1:
		r = queue[0]
	default:
		r = queue[0]
		f.responses[key] = queue[1:]
	}
	f.mu.Unlock()

	if r.Err != nil {
		return nil, r.Err
	}
	status := r.Status
	if status == 0 {
		status = http.StatusOK
	}
	ct := r.ContentType
	if ct == "" {
		ct = "application/json; charset=utf-8"
	}
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     http.Header{"Content-Type": []string{ct}},
		Body:       io.NopCloser(bytes.NewReader(r.Body)),
		Request:    req,
	}, nil
}

// Count 返回指定 RequestURI 被请求的次数。
func (f *FakeTransport) Count(uri string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[uri]
}

// TotalCalls 返回已发出的总请求次数。
func (f *FakeTransport) TotalCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

// LastRequest 返回最近一次发出的请求摘要。
func (f *FakeTransport) LastRequest() RecordedRequest {
	f.t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		f.t.Fatalf("no requests recorded")
	}
	return f.requests[len(f.requests)-1]
}

// LoadFixture 从当前测试包的 testdata/ 目录读取样本文件。
func LoadFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return b
}

// JSONResponse 构造 200 OK 的 JSON 预设响应。
func JSONResponse(body []byte) FakeResponse {
	return FakeResponse{Status: http.StatusOK, ContentType: "application/json; charset=utf-8", Body: body}
}

// Serve 用完整的 HTTP 处理器处理一个请求，返回记录下的响应。body 不为空时作为 JSON 请求体。
func Serve(t *testing.T, h http.Handler, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// CallAPI 用 Serve 处理一个请求，检查状态码，返回解出的统一响应。
func CallAPI(t *testing.T, h http.Handler, method, target, body string, wantStatus int) (code int, message string, data json.RawMessage) {
	t.Helper()
	return DecodeAPIResponse(t, method+" "+target+" "+body, Serve(t, h, method, target, body), wantStatus)
}

// DecodeAPIResponse 检查状态码，返回解出的统一响应；what 写进失败信息，说明是哪个请求。
func DecodeAPIResponse(t *testing.T, what string, rec *httptest.ResponseRecorder, wantStatus int) (code int, message string, data json.RawMessage) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("%s: status = %d, want %d, body %s", what, rec.Code, wantStatus, rec.Body)
	}
	var resp struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("%s: 不是统一响应：%s", what, rec.Body)
	}
	return resp.Code, resp.Message, resp.Data
}

// APIErrorCase 一个应当失败的 API 请求：期望的状态码和提示，业务码一律为 1。
type APIErrorCase struct {
	Method, Target, Body string
	WantStatus           int
	WantMessage          string
}

// AssertAPIErrors 逐个发出 cases 里的请求，检查状态码、业务码和提示。
func AssertAPIErrors(t *testing.T, h http.Handler, cases []APIErrorCase) {
	t.Helper()
	for _, tt := range cases {
		if code, message, _ := CallAPI(t, h, tt.Method, tt.Target, tt.Body, tt.WantStatus); code != 1 || message != tt.WantMessage {
			t.Errorf("%s %s %s: code=%d message=%q, want %q", tt.Method, tt.Target, tt.Body, code, message, tt.WantMessage)
		}
	}
}

// ErrorLogEntry 一条 JSON 日志里 response.LogServerError 写的字段。
type ErrorLogEntry struct {
	Level     string `json:"level"`
	Msg       string `json:"msg"`
	RequestID string `json:"request_id"`
	Method    string `json:"method"`
	Route     string `json:"route"`
	Error     string `json:"error"`
}

// NewJSONLogger 构造带 ContextHandler 的 JSON 日志器，确保 request_id 随请求上下文写入日志。
func NewJSONLogger(w io.Writer) *slog.Logger {
	return slog.New(logger.NewContextHandler(slog.NewJSONHandler(w, nil)))
}

// DecodeErrorLogEntry 解出 raw 里恰好一条非请求日志（剔除 requestLogger 写的 msg=="request"）。
func DecodeErrorLogEntry(t *testing.T, raw string) ErrorLogEntry {
	t.Helper()
	var entries []ErrorLogEntry
	dec := json.NewDecoder(bytes.NewBufferString(raw))
	for dec.More() {
		var entry ErrorLogEntry
		if err := dec.Decode(&entry); err != nil {
			t.Fatalf("解析日志失败：%v\n%s", err, raw)
		}
		if entry.Msg == "request" {
			continue
		}
		entries = append(entries, entry)
	}
	if len(entries) != 1 {
		t.Fatalf("应恰好记录 1 条错误日志，实际 %d 条：\n%s", len(entries), raw)
	}
	return entries[0]
}

// DecodeObject 把 JSON 对象解成字段名到原始值的映射。
func DecodeObject(t *testing.T, data json.RawMessage) map[string]json.RawMessage {
	t.Helper()
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		t.Fatal(err)
	}
	return obj
}

// PopTime 检查 obj 里有 key 且不为 null（取决于当前时间的字段），再把它删掉，方便与固定的 JSON 比较其余字段。
func PopTime(t *testing.T, obj map[string]json.RawMessage, key string) {
	t.Helper()
	if v, ok := obj[key]; !ok || string(v) == "null" {
		t.Errorf("%s = %s，want 一个时间", key, v)
	}
	delete(obj, key)
}
