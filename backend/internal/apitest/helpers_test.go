package apitest

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/app"
	"github.com/kzw200015/danfuse/backend/internal/catalog"
	catalogsvc "github.com/kzw200015/danfuse/backend/internal/catalog/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/logger"
	"github.com/kzw200015/danfuse/backend/internal/infra/server"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

// newServer 按 app.Handlers 装配测试用的 HTTP 服务（跳过未提供的 handler）。
func newServer(h app.Handlers, log *slog.Logger) *server.Server {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	cfg := config.Defaults().Server
	return server.New(cfg, log, h.Mounts(cfg.MaxBodyBytes), nil, h.ServerOptions())
}

// newJSONLogger 构造带 ContextHandler 的 JSON 日志器，确保 request_id 随请求上下文写入日志。
func newJSONLogger(w io.Writer) *slog.Logger {
	return slog.New(logger.NewContextHandler(slog.NewJSONHandler(w, nil)))
}

// serve 用完整的 HTTP 管道（中间件、全局错误处理与路由）处理一个请求，返回记录下的响应。body 不为空时作为 JSON 请求体。
func serve(t *testing.T, srv *server.Server, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

// call 用 serve 处理一个请求，检查状态码，返回解出的统一响应。
func call(t *testing.T, srv *server.Server, method, target, body string, wantStatus int) (code int, message string, data json.RawMessage) {
	t.Helper()
	return decodeResponse(t, method+" "+target+" "+body, serve(t, srv, method, target, body), wantStatus)
}

// decodeResponse 检查状态码，返回解出的统一响应；what 写进失败信息，说明是哪个请求。
func decodeResponse(t *testing.T, what string, rec *httptest.ResponseRecorder, wantStatus int) (code int, message string, data json.RawMessage) {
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

// apiError 一个应当失败的管理 API 请求：期望的状态码和提示，业务码一律为 1。
type apiError struct {
	method, target, body string
	wantStatus           int
	wantMessage          string
}

// assertAPIErrors 逐个发出 cases 里的请求，检查状态码、业务码和提示。
func assertAPIErrors(t *testing.T, srv *server.Server, cases []apiError) {
	t.Helper()
	for _, tt := range cases {
		if code, message, _ := call(t, srv, tt.method, tt.target, tt.body, tt.wantStatus); code != 1 || message != tt.wantMessage {
			t.Errorf("%s %s %s: code=%d message=%q, want %q", tt.method, tt.target, tt.body, code, message, tt.wantMessage)
		}
	}
}

// logEntry 一条 JSON 日志里 response.LogServerError 写的字段。
type logEntry struct {
	Level     string `json:"level"`
	Msg       string `json:"msg"`
	RequestID string `json:"request_id"`
	Method    string `json:"method"`
	Route     string `json:"route"`
	Error     string `json:"error"`
}

// decodeErrorLogEntry 解出 logs 里恰好一条非请求日志（剔除 requestLogger 写的 msg=="request"）。
func decodeErrorLogEntry(t *testing.T, raw string) logEntry {
	t.Helper()
	var entries []logEntry
	dec := json.NewDecoder(bytes.NewBufferString(raw))
	for dec.More() {
		var entry logEntry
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

// decodeObject 把 JSON 对象解成字段名到原始值的映射。
func decodeObject(t *testing.T, data json.RawMessage) map[string]json.RawMessage {
	t.Helper()
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		t.Fatal(err)
	}
	return obj
}

// popTime 检查 obj 里有 key 且不为 null（取决于当前时间的字段），再把它删掉，方便与固定的 JSON 比较其余字段。
func popTime(t *testing.T, obj map[string]json.RawMessage, key string) {
	t.Helper()
	if v, ok := obj[key]; !ok || string(v) == "null" {
		t.Errorf("%s = %s，want 一个时间", key, v)
	}
	delete(obj, key)
}

func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// startSync 在 synctest 气泡里新建连接池和不开定时同步的 SyncService，在后台运行 Run，等它停下来再返回。
// src 为 nil 表示未配置目录源。连接池在气泡里创建、在气泡里关闭：测试结束时先取消 Run 并等它返回，再关闭连接池。
func startSync(t *testing.T, cfg *pgxpool.Config, src catalog.Source) (*catalogsvc.SyncService, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.Open(t, cfg)
	return testenv.StartSync(t, pool, src), pool
}
