package testutil

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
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
