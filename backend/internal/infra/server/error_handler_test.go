package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/logger"
)

type logEntry struct {
	Level     string `json:"level"`
	Msg       string `json:"msg"`
	RequestID string `json:"request_id"`
	Method    string `json:"method"`
	Route     string `json:"route"`
	Error     string `json:"error"`
}

func newJSONLogger(logs *bytes.Buffer) *slog.Logger {
	return slog.New(logger.NewContextHandler(slog.NewJSONHandler(logs, nil)))
}

// decodeErrorLogEntries 解出非请求日志（剔除 requestLogger 写的 msg=="request"）。
func decodeErrorLogEntries(t *testing.T, logs *bytes.Buffer) []logEntry {
	t.Helper()
	var entries []logEntry
	dec := json.NewDecoder(logs)
	for dec.More() {
		var entry logEntry
		if err := dec.Decode(&entry); err != nil {
			t.Fatalf("decode log entry: %v\n%s", err, logs.String())
		}
		if entry.Msg == "request" {
			continue
		}
		entries = append(entries, entry)
	}
	return entries
}

func TestErrorHandlerLogsServerErrors(t *testing.T) {
	t.Parallel()
	cause := errors.New("connection refused")
	fail := func(err error) HandlerFunc {
		return func(http.ResponseWriter, *http.Request) error { return err }
	}

	tests := []struct {
		name       string
		handler    HandlerFunc // 注册在 /items/{id} 上
		target     string
		wantStatus int
		wantError  string // 日志里错误链应包含的内容，为空表示不记错误日志
	}{
		{"未知错误", fail(fmt.Errorf("list items: %w", cause)), "/items/42", http.StatusInternalServerError, "list items: connection refused"},
		{"带底层原因的 5xx", fail(apierr.ErrBadGateway.WithMessage("上游超时").Wrap(cause)), "/items/42", http.StatusBadGateway, "上游超时: connection refused"},
		{"panic", func(http.ResponseWriter, *http.Request) error { panic("boom") }, "/items/42", http.StatusInternalServerError, "boom"},
		{"4xx 不记录", fail(apierr.ErrNotFound.WithMessage("条目不存在")), "/items/42", http.StatusNotFound, ""},
		{"参数错误不记录", fail(apierr.ErrBadRequest), "/items/42", http.StatusBadRequest, ""},
		{"路由不存在不记录", fail(nil), "/api/missing", http.StatusNotFound, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var logs bytes.Buffer
			srv := New(config.Server{}, newJSONLogger(&logs), []Mount{{
				Register: func(r chi.Router, s *Server) {
					r.Get("/items/{id}", s.Handle(tt.handler))
				},
			}}, nil, Options{})

			rec := serve(t, srv, http.MethodGet, tt.target, "")

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			entries := decodeErrorLogEntries(t, &logs)
			if tt.wantError == "" {
				if len(entries) != 0 {
					t.Errorf("不应记录错误日志，实际：%+v", entries)
				}
				return
			}
			if len(entries) != 1 {
				t.Fatalf("应恰好记录 1 条错误日志，实际 %d 条：%s", len(entries), logs.String())
			}
			entry := entries[0]
			if entry.RequestID == "" {
				t.Error("request_id 为空")
			}
			// 错误链只要求包含 wantError：panic 的错误链里还有调用栈
			want := logEntry{Level: "ERROR", Msg: "request failed", RequestID: rec.Header().Get(headerRequestID), Method: http.MethodGet, Route: "/items/{id}"}
			if diff := cmp.Diff(want, entry, cmpopts.IgnoreFields(logEntry{}, "Error")); diff != "" {
				t.Errorf("日志 (-want +got):\n%s", diff)
			}
			if !strings.Contains(entry.Error, tt.wantError) {
				t.Errorf("error = %q, want containing %q", entry.Error, tt.wantError)
			}
		})
	}
}

// TestErrorHandlerClientGone 客户端断开（请求的 ctx 已取消）时出的 5xx 不算服务端故障：记 info 级别的 "request canceled"。
func TestErrorHandlerClientGone(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	srv := New(config.Server{}, newJSONLogger(&logs), []Mount{{
		Register: func(r chi.Router, s *Server) {
			r.Get("/items/{id}", s.Handle(func(_ http.ResponseWriter, r *http.Request) error {
				return fmt.Errorf("list items: %w", r.Context().Err())
			}))
		},
	}}, nil, Options{})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/items/42", nil)

	srv.ServeHTTP(httptest.NewRecorder(), req)

	entries := decodeErrorLogEntries(t, &logs)
	if len(entries) != 1 {
		t.Fatalf("应恰好记录 1 条日志，实际：%s", logs.String())
	}
	want := logEntry{Level: "INFO", Msg: "request canceled", Method: http.MethodGet, Route: "/items/{id}", Error: "list items: context canceled"}
	if diff := cmp.Diff(want, entries[0], cmpopts.IgnoreFields(logEntry{}, "RequestID")); diff != "" {
		t.Errorf("日志 (-want +got):\n%s", diff)
	}
}

// TestErrorHandlerAbortsCommittedResponse 响应头已经输出后出错时改不成错误响应：5xx 照常记日志，再 panic(http.ErrAbortHandler) 中止连接；
// 4xx 同样中止，但不记日志。
func TestErrorHandlerAbortsCommittedResponse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		err       error
		wantError string // 日志里的错误链，为空表示不记日志
	}{
		{"5xx", errors.New("stream items: connection reset"), "stream items: connection reset"},
		{"4xx", apierr.ErrBadRequest, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var logs bytes.Buffer
			srv := New(config.Server{}, newJSONLogger(&logs), []Mount{{
				Register: func(r chi.Router, s *Server) {
					r.Get("/items/{id}", s.Handle(func(w http.ResponseWriter, _ *http.Request) error {
						w.WriteHeader(http.StatusOK)
						if _, err := w.Write([]byte("partial")); err != nil {
							return err
						}
						return tt.err
					}))
				},
			}}, nil, Options{})

			defer func() {
				r := recover()
				if err, _ := r.(error); !errors.Is(err, http.ErrAbortHandler) {
					t.Errorf("recover() = %v, want http.ErrAbortHandler", r)
				}
				entries := decodeErrorLogEntries(t, &logs)
				if tt.wantError == "" {
					if len(entries) != 0 {
						t.Errorf("不应记录错误日志，实际：%+v", entries)
					}
					return
				}
				if len(entries) != 1 {
					t.Fatalf("应恰好记录 1 条错误日志，实际：%s", logs.String())
				}
				want := logEntry{Level: "ERROR", Msg: "request failed", Method: http.MethodGet, Route: "/items/{id}", Error: tt.wantError}
				if diff := cmp.Diff(want, entries[0], cmpopts.IgnoreFields(logEntry{}, "RequestID")); diff != "" {
					t.Errorf("日志 (-want +got):\n%s", diff)
				}
			}()
			serve(t, srv, http.MethodGet, "/items/42", "")
		})
	}
}

type payloadRequest struct {
	Name string `json:"name"`
}

func (*payloadRequest) Validate() error { return nil }

// TestBodyLimitReturns413 请求体超限时（无论是否带 Content-Length）均返回 413，不被 request.BindJSON 吞成 400。
func TestBodyLimitReturns413(t *testing.T) {
	t.Parallel()
	srv := New(config.Server{}, slog.New(slog.DiscardHandler), []Mount{{
		Prefix: "/api",
		Register: func(api chi.Router, s *Server) {
			api.Use(s.BodyLimit(16))
			api.Post("/echo", s.Handle(func(_ http.ResponseWriter, r *http.Request) error {
				_, err := request.BindJSON[payloadRequest](r)
				return err
			}))
		},
	}}, nil, Options{})

	body := `{"name":"this payload is way over 16 bytes"}`
	for _, tt := range []struct {
		name    string
		chunked bool
	}{
		{"带 Content-Length", false},
		{"无 Content-Length (chunked)", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var rec *httptest.ResponseRecorder
			if tt.chunked {
				req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/echo", strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.ContentLength = -1
				rec = httptest.NewRecorder()
				srv.ServeHTTP(rec, req)
			} else {
				rec = serve(t, srv, http.MethodPost, "/api/echo", body)
			}

			if rec.Code != http.StatusRequestEntityTooLarge {
				t.Errorf("status = %d, want %d, body = %s", rec.Code, http.StatusRequestEntityTooLarge, rec.Body.String())
			}
		})
	}
}
