package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"slices"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/infra/logger"
)

const headerRequestID = "X-Request-Id"

type redactionHintKey struct{}

// redactionSlot 供下游中间件把本请求已读取的脱敏上下文值回传给外层 requestLogger，
// 避免 r.WithContext 生成副本后外层中间件看不到下游写入的上下文值。
type redactionSlot struct {
	val atomic.Pointer[any]
}

// SetRedactionHint 在当前请求上下文记录供 PathRedactor 复用的脱敏上下文值；未挂载 PathRedactor 时为空操作。
func SetRedactionHint(ctx context.Context, v any) {
	if slot, ok := ctx.Value(redactionHintKey{}).(*redactionSlot); ok {
		slot.val.Store(&v)
	}
}

// RedactionHint 读取当前请求上下文经 SetRedactionHint 记录的脱敏上下文值。
func RedactionHint(ctx context.Context) (any, bool) {
	if slot, ok := ctx.Value(redactionHintKey{}).(*redactionSlot); ok {
		if p := slot.val.Load(); p != nil {
			return *p, true
		}
	}
	return nil, false
}

// requestID 生成或复用请求 ID，将 request_id 放进 context 供日志 handler 输出，并用 statusResponseWriter 包装响应。
// withRedaction 为 true 时同步在同一副本上挂载 redactionSlot，避免下游中间件再做 WithContext 副本导致 MultipartForm 清理失效。
func requestID(log *slog.Logger, withRedaction bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := r.Header.Get(headerRequestID)
			if id == "" {
				id = newRequestID()
			}
			w.Header().Set(headerRequestID, id)

			ctx := logger.WithAttrs(r.Context(), slog.String("request_id", id))
			if withRedaction {
				ctx = context.WithValue(ctx, redactionHintKey{}, &redactionSlot{})
			}
			req := r.WithContext(ctx)

			// net/http 在请求结束时只清理原请求上的 MultipartForm。下游在 WithContext 的副本上
			// 解析表单时，临时文件只登记在副本上（https://go.dev/issue/58809）。
			defer func() {
				if req.MultipartForm == nil {
					return
				}
				if err := req.MultipartForm.RemoveAll(); err != nil {
					log.WarnContext(ctx, "remove multipart temporary files failed", "error", err)
				}
			}()

			sw := &statusResponseWriter{ResponseWriter: w}
			next.ServeHTTP(sw, req)
		})
	}
}

func newRequestID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// requestLogger 在后端请求结束时记一条 info 日志，前端静态资源和 skipPaths 中的路径不记。
// 命中已注册路由（route != ""）或落在已挂载后端前缀下的未命中路径均会记录；
// 只记路径不记查询串：查询串可能带有敏感参数；配置了 redactPath 时在写日志前脱敏路径。
func requestLogger(log *slog.Logger, backendPrefixes, skipPaths []string, redactPath func(context.Context, string) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			next.ServeHTTP(w, r)

			if slices.Contains(skipPaths, r.URL.Path) {
				return
			}
			var route string
			if rctx := chi.RouteContext(r.Context()); rctx != nil {
				route = rctx.RoutePattern()
			}
			if route == "" && !isBackendPath(backendPrefixes, r.URL.Path) {
				return
			}
			status := http.StatusOK
			if sw := unwrapStatusWriter(w); sw != nil && sw.status != 0 {
				status = sw.status
			}
			path := r.URL.Path
			if redactPath != nil {
				path = redactPath(r.Context(), path)
			}
			log.LogAttrs(r.Context(), slog.LevelInfo, "request",
				slog.String("method", r.Method),
				slog.String("route", route),
				slog.String("path", path),
				slog.Int("status", status),
				slog.Int64("latency_ms", time.Since(start).Milliseconds()),
			)
		})
	}
}

// recoverMiddleware 捕获下游未处理的 panic 并交由 Error 记日志与响应 500；
// http.ErrAbortHandler 用于主动中止已提交的流式响应，必须原样继续 panic 给 net/http。
func (s *Server) recoverMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				rec := recover()
				if rec == nil {
					return
				}
				if err, ok := rec.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(http.ErrAbortHandler)
				}
				s.Error(w, r, fmt.Errorf("panic recovered: %v\n%s", rec, debug.Stack()))
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// BodyLimit 限制请求体最大字节数：maxBytes <= 0 时不限制；带 Content-Length 且超限时直接返回 413，
// 其余（含 chunked）通过 http.MaxBytesReader 在读取时触发 *http.MaxBytesError 由 request.BindJSON 返回 413。
func (s *Server) BodyLimit(maxBytes int64) func(http.Handler) http.Handler {
	if maxBytes <= 0 {
		return func(next http.Handler) http.Handler { return next }
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength > maxBytes {
				s.Error(w, r, apierr.ErrRequestEntityTooLarge)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			next.ServeHTTP(w, r)
		})
	}
}
