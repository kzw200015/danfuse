package apitest

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/app"
	healthhandler "github.com/kzw200015/danfuse/backend/internal/health/handler"
	"github.com/kzw200015/danfuse/backend/internal/infra/logger"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	logshandler "github.com/kzw200015/danfuse/backend/internal/logs/handler"
)

func TestLogsAPI(t *testing.T) {
	t.Parallel()

	buf := logger.NewBuffer(3, slog.LevelInfo)
	log := slog.New(logger.NewContextHandler(buf.Handler()))
	srv := newServer(app.Handlers{
		Health: healthhandler.NewHandler(nil, log),
		Logs:   logshandler.NewHandler(buf),
	}, log)

	// 初始为空时返回空数组 []，且请求 /api/logs 本身不写入请求日志（防止轮询自我刷屏）
	rec := serve(t, srv, http.MethodGet, "/api/logs", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/logs status = %d, body = %s", rec.Code, rec.Body)
	}
	testutil.AssertJSON(t, rec.Body.Bytes(), `{
		"code": 0,
		"message": "ok",
		"data": {
			"capacity": 3,
			"level": "info",
			"dropped": 0,
			"entries": []
		}
	}`)

	// 再次轮询日志与最新同步状态依然为空，确认高频轮询接口均不触发 request 日志
	_ = serve(t, srv, http.MethodGet, "/api/sync-runs/latest", "")
	rec = serve(t, srv, http.MethodGet, "/api/logs", "")
	testutil.AssertJSON(t, rec.Body.Bytes(), `{
		"code": 0,
		"message": "ok",
		"data": {
			"capacity": 3,
			"level": "info",
			"dropped": 0,
			"entries": []
		}
	}`)

	// 写入超过上限的日志：超出部分淘汰，保留最新 3 条；包含无字段日志以校验 attrs 编码为 [] 而非 null
	log.Debug("skip debug")
	log.Info("first", "step", 1)
	log.Info("second")
	log.Warn("third", "reason", "timeout")
	log.Error("fourth", "code", 502)

	_, _, raw := call(t, srv, http.MethodGet, "/api/logs", "", http.StatusOK)
	var data struct {
		Capacity int    `json:"capacity"`
		Level    string `json:"level"`
		Dropped  int64  `json:"dropped"`
		Entries  []struct {
			Seq     int64           `json:"seq"`
			Time    string          `json:"time"`
			Level   string          `json:"level"`
			Message string          `json:"message"`
			Attrs   json.RawMessage `json:"attrs"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatalf("unmarshal logs: %v", err)
	}
	if data.Capacity != 3 || data.Level != "info" || data.Dropped != 1 || len(data.Entries) != 3 {
		t.Fatalf("meta = (cap=%d level=%q dropped=%d len=%d), want (3, info, 1, 3)", data.Capacity, data.Level, data.Dropped, len(data.Entries))
	}
	if data.Entries[0].Seq != 2 || data.Entries[0].Message != "second" || data.Entries[0].Time == "" {
		t.Errorf("entry[0] = %+v, want seq=2 message=second with time", data.Entries[0])
	}
	if string(data.Entries[0].Attrs) != "[]" {
		t.Errorf("empty attrs JSON = %s, want []", data.Entries[0].Attrs)
	}
	if data.Entries[2].Seq != 4 || data.Entries[2].Level != "error" {
		t.Errorf("entry[2] = %+v, want seq=4 error", data.Entries[2])
	}
	testutil.AssertJSON(t, data.Entries[2].Attrs, `[{"key":"code","value":"502"}]`)

	// 普通后端请求（如 404）仍会经 requestLogger 写入内存日志并携带 request_id
	_ = serve(t, srv, http.MethodGet, "/api/not-found-path", "")
	_, _, raw = call(t, srv, http.MethodGet, "/api/logs", "", http.StatusOK)
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatalf("unmarshal logs after 404: %v", err)
	}
	last := data.Entries[len(data.Entries)-1]
	if last.Message != "request" {
		t.Fatalf("last entry message = %q, want request", last.Message)
	}
	var lastAttrs []struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if err := json.Unmarshal(last.Attrs, &lastAttrs); err != nil {
		t.Fatalf("unmarshal last attrs: %v", err)
	}
	hasRequestID := false
	for _, a := range lastAttrs {
		if a.Key == "request_id" && a.Value != "" {
			hasRequestID = true
		}
	}
	if !hasRequestID {
		t.Errorf("request log missing request_id attr: %+v", lastAttrs)
	}

	// DELETE /api/logs 清空缓冲且自身不产生请求日志
	call(t, srv, http.MethodDelete, "/api/logs", "", http.StatusOK)
	rec = serve(t, srv, http.MethodGet, "/api/logs", "")
	testutil.AssertJSON(t, rec.Body.Bytes(), `{
		"code": 0,
		"message": "ok",
		"data": {
			"capacity": 3,
			"level": "info",
			"dropped": 0,
			"entries": []
		}
	}`)
}
