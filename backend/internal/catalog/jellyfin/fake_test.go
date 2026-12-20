package jellyfin

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
)

// versions 样本覆盖的 Jellyfin 版本（对应 testdata/ 下的子目录名）。
var versions = []string{"10.11", "12.1"}

const testAPIKey = "test-api-key"

// fakeJellyfin 假的 Jellyfin：检查收到的每个请求都符合适配的约定，按请求对应的样本名返回 JSON 或图片，并记下请求顺序。
type fakeJellyfin struct {
	t       *testing.T
	url     string
	respond respondFunc

	mu       sync.Mutex
	requests []string // 收到的请求，记的是样本名
	failOn   string   // 请求的样本名等于它时返回 500，模拟请求失败
}

// respondFunc 按样本名给出响应体和 Content-Type，找不到时 body 返回 nil。
// contentType 为空时按样本给出：JSON 样本为 JSON，图片样本由 http.DetectContentType 按内容识别（回放的样本没有记下响应头）。
type respondFunc func(name string, r *http.Request) (body []byte, contentType string)

func startFake(t *testing.T, respond respondFunc) *fakeJellyfin {
	t.Helper()
	f := &fakeJellyfin{t: t, respond: respond}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	f.url = srv.URL
	return f
}

func (f *fakeJellyfin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	checkRequest(f.t, r)
	name := sampleName(r)
	f.mu.Lock()
	f.requests = append(f.requests, name)
	fail := name == f.failOn
	f.mu.Unlock()

	if fail {
		http.Error(w, `"boom"`, http.StatusInternalServerError)
		return
	}
	body, contentType := f.respond(name, r)
	if body == nil {
		f.t.Errorf("没有请求 %s 对应的样本 %s", r.URL, name)
		http.NotFound(w, r)
		return
	}
	switch {
	case contentType != "":
	case strings.HasSuffix(name, ".json"):
		contentType = "application/json; charset=utf-8"
	default:
		contentType = http.DetectContentType(body)
	}
	w.Header().Set("Content-Type", contentType)
	_, _ = w.Write(body)
}

// newFake 回放 samples（样本名 → 响应体）的假 Jellyfin，用于构造静态样本里没有的情形。
// Content-Type 按样本给出，见 respondFunc。
func newFake(t *testing.T, samples map[string]string) *fakeJellyfin {
	t.Helper()
	return startFake(t, func(name string, _ *http.Request) ([]byte, string) {
		if body, ok := samples[name]; ok {
			return []byte(body), ""
		}
		return nil, ""
	})
}

// replayFake 回放 testdata/<version>/ 里抓取的样本，Content-Type 按样本给出，见 respondFunc。
func replayFake(t *testing.T, version string) *fakeJellyfin {
	t.Helper()
	dir := filepath.Join("testdata", version)
	return startFake(t, func(name string, _ *http.Request) ([]byte, string) {
		body, err := os.ReadFile(samplePath(dir, name))
		if err != nil {
			return nil, ""
		}
		return body, ""
	})
}

// samplePath 样本名对应的文件：JSON 样本就是样本名本身；图片样本的文件名是样本名加上原始图片扩展名（.jpg / .png）。
func samplePath(dir, name string) string {
	if strings.HasSuffix(name, ".json") {
		return filepath.Join(dir, name)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, name+".*"))
	if len(matches) != 1 {
		return filepath.Join(dir, name)
	}
	return matches[0]
}

// sampleName 请求对应的样本名：每个请求由路径和 ParentId（海报为条目 Id）唯一确定。
func sampleName(r *http.Request) string {
	switch r.URL.Path {
	case "/Library/VirtualFolders":
		return "virtual-folders.json"
	case "/Items":
		return "items-" + r.URL.Query().Get("ParentId") + ".json"
	}
	if id, ok := posterItemID(r.URL.Path); ok {
		return "image-" + id
	}
	return r.URL.Path
}

// posterItemID 从海报的请求路径 /Items/{Id}/Images/Primary 里取出条目 Id。
func posterItemID(path string) (string, bool) {
	rest, ok := strings.CutPrefix(path, "/Items/")
	if !ok {
		return "", false
	}
	id, ok := strings.CutSuffix(rest, "/Images/Primary")
	return id, ok && id != "" && !strings.Contains(id, "/")
}

func authorization(apiKey string) string { return `MediaBrowser Token="` + apiKey + `"` }

// checkRequest 检查适配发出的请求：鉴权只用请求头；不带 userId、不分页；显式递归；每一步的参数与 spec 一致；
// 不声明接受 WebP（否则 Jellyfin 会把海报都转成 WebP）。
func checkRequest(t *testing.T, r *http.Request) {
	t.Helper()
	if r.Method != http.MethodGet {
		t.Errorf("%s %s：只应发 GET", r.Method, r.URL)
	}
	if got, want := r.Header.Get("Authorization"), authorization(testAPIKey); got != want {
		t.Errorf("%s：Authorization = %q, want %q", r.URL.Path, got, want)
	}
	if accept := r.Header.Get("Accept"); strings.Contains(accept, "image/webp") {
		t.Errorf("%s：不应声明接受 WebP（Accept: %s）", r.URL.Path, accept)
	}

	query := r.URL.Query()
	switch r.URL.Path {
	case "/Library/VirtualFolders":
		if len(query) != 0 {
			t.Errorf("/Library/VirtualFolders 不应带参数：%s", r.URL.RawQuery)
		}
	case "/Items":
		want := url.Values{
			"ParentId":  {query.Get("ParentId")},
			"Recursive": {"true"},
			"IsMissing": {"false"},
		}
		switch query.Get("IncludeItemTypes") {
		case "Series,Movie": // 列出媒体库里的剧和电影
			want.Set("IncludeItemTypes", "Series,Movie")
			want["Fields"] = []string{"OriginalTitle", "ProviderIds"}
		case "Season,Episode": // 按剧取季和集
			want.Set("IncludeItemTypes", "Season,Episode")
			want["Fields"] = []string{"ProviderIds"}
		}
		if query.Get("ParentId") == "" || query.Encode() != want.Encode() {
			t.Errorf("/Items 的参数 = %s, want %s", query.Encode(), want.Encode())
		}
	default:
		if _, ok := posterItemID(r.URL.Path); !ok {
			t.Errorf("不应请求 %s", r.URL.Path)
		} else if want := (url.Values{"maxWidth": {"400"}}); query.Encode() != want.Encode() {
			t.Errorf("%s 的参数 = %s, want %s", r.URL.Path, query.Encode(), want.Encode())
		}
	}
}

// source 连到这个假 Jellyfin 的目录源。
func (f *fakeJellyfin) source(libraries ...string) *Source {
	return New(config.Jellyfin{URL: f.url, APIKey: testAPIKey, Libraries: libraries, ListTimeout: time.Minute, PosterTimeout: time.Minute})
}

func (f *fakeJellyfin) requested() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

func (f *fakeJellyfin) failRequest(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failOn = name
}
