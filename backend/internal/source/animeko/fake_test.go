package animeko

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

type fakeResponse struct {
	status      int
	contentType string
	body        []byte
	err         error
}

type fakeTransport struct {
	t         *testing.T
	mu        sync.Mutex
	responses map[string][]fakeResponse
	calls     map[string]int
}

var _ http.RoundTripper = (*fakeTransport)(nil)

func newFakeTransport(t *testing.T, responses map[string][]fakeResponse) *fakeTransport {
	t.Helper()
	return &fakeTransport{
		t:         t,
		responses: responses,
		calls:     make(map[string]int),
	}
}

func (f *fakeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	key := req.URL.RequestURI()
	f.mu.Lock()
	f.calls[key]++
	queue := f.responses[key]
	var r fakeResponse
	switch len(queue) {
	case 0:
		f.mu.Unlock()
		f.t.Fatalf("unexpected request: %s %s", req.Method, req.URL.String())
	case 1:
		r = queue[0]
	default:
		r = queue[0]
		f.responses[key] = queue[1:]
	}
	f.mu.Unlock()

	if r.err != nil {
		return nil, r.err
	}
	status := r.status
	if status == 0 {
		status = http.StatusOK
	}
	ct := r.contentType
	if ct == "" {
		ct = "application/json; charset=utf-8"
	}
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     http.Header{"Content-Type": []string{ct}},
		Body:       io.NopCloser(bytes.NewReader(r.body)),
		Request:    req,
	}, nil
}

func (f *fakeTransport) count(uri string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[uri]
}

func (f *fakeTransport) adapter() *Adapter {
	return f.adapterWithBaseURL("")
}

func (f *fakeTransport) adapterWithBaseURL(baseURL string) *Adapter {
	a := testAdapter(f.t, baseURL, "")
	a.client.http.Transport = f
	return a
}

func loadFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return b
}

func jsonResp(body []byte) fakeResponse {
	return fakeResponse{status: http.StatusOK, contentType: "application/json; charset=utf-8", body: body}
}
