package apitest

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/app"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/server"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

// newServer 按 app.Handlers 装配测试用的 HTTP 服务（跳过未提供的 handler）。
func newServer(h app.Handlers, log *slog.Logger) *server.Server {
	return newServerWithOptions(h, log, server.Options{})
}

// newServerWithOptions 按 app.Handlers 与自定义 server.Options 装配测试用 HTTP 服务。
func newServerWithOptions(h app.Handlers, log *slog.Logger, opts server.Options) *server.Server {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if opts.SkipLogPaths == nil {
		opts.SkipLogPaths = app.SkipLogPaths()
	}
	cfg := config.Defaults().Server
	return server.New(cfg, log, h.Mounts(cfg.MaxBodyBytes), opts)
}

// newJSONLogger 构造带 ContextHandler 的 JSON 日志器，确保 request_id 随请求上下文写入日志。
func newJSONLogger(w io.Writer) *slog.Logger {
	return testutil.NewJSONLogger(w)
}

// serve 用完整的 HTTP 管道（中间件、全局错误处理与路由）处理一个请求，返回记录下的响应。body 不为空时作为 JSON 请求体。
func serve(t *testing.T, srv *server.Server, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	return testutil.Serve(t, srv, method, target, body)
}

// call 用 serve 处理一个请求，检查状态码，返回解出的统一响应。
func call(t *testing.T, srv *server.Server, method, target, body string, wantStatus int) (code int, message string, data json.RawMessage) {
	t.Helper()
	return testutil.CallAPI(t, srv, method, target, body, wantStatus)
}

// decodeResponse 检查状态码，返回解出的统一响应；what 写进失败信息，说明是哪个请求。
func decodeResponse(t *testing.T, what string, rec *httptest.ResponseRecorder, wantStatus int) (code int, message string, data json.RawMessage) {
	t.Helper()
	return testutil.DecodeAPIResponse(t, what, rec, wantStatus)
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
	mapped := make([]testutil.APIErrorCase, len(cases))
	for i, tt := range cases {
		mapped[i] = testutil.APIErrorCase{
			Method:      tt.method,
			Target:      tt.target,
			Body:        tt.body,
			WantStatus:  tt.wantStatus,
			WantMessage: tt.wantMessage,
		}
	}
	testutil.AssertAPIErrors(t, srv, mapped)
}

// logEntry 一条 JSON 日志里 response.LogServerError 写的字段。
type logEntry = testutil.ErrorLogEntry

// decodeErrorLogEntry 解出 logs 里恰好一条非请求日志（剔除 requestLogger 写的 msg=="request"）。
func decodeErrorLogEntry(t *testing.T, raw string) logEntry {
	t.Helper()
	return testutil.DecodeErrorLogEntry(t, raw)
}

// decodeObject 把 JSON 对象解成字段名到原始值的映射。
func decodeObject(t *testing.T, data json.RawMessage) map[string]json.RawMessage {
	t.Helper()
	return testutil.DecodeObject(t, data)
}

// popTime 检查 obj 里有 key 且不为 null（取决于当前时间的字段），再把它删掉，方便与固定的 JSON 比较其余字段。
func popTime(t *testing.T, obj map[string]json.RawMessage, key string) {
	t.Helper()
	testutil.PopTime(t, obj, key)
}

func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
