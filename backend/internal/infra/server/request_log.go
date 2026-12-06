package server

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/infra/logger"
)

const headerRequestID = "X-Request-Id"

// requestID 生成或复用请求 ID，将当前 server 的 logger 与 request_id 放进 context，并用 statusResponseWriter 包装响应。
func requestID(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := r.Header.Get(headerRequestID)
			if id == "" {
				id = newRequestID()
			}
			w.Header().Set(headerRequestID, id)

			ctx := logger.WithLogger(r.Context(), log)
			ctx = logger.WithAttrs(ctx, slog.String("request_id", id))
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
func requestLogger(log *slog.Logger, backendPrefixes, skipPaths []string, redactPath func(string) string) func(http.Handler) http.Handler {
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
				path = redactPath(path)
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

// recoverMiddleware 捕获下游未处理的 panic 并交由 errorHandler 记日志与响应 500；
// http.ErrAbortHandler 用于主动中止已提交的流式响应，必须原样继续 panic 给 net/http。
func recoverMiddleware() func(http.Handler) http.Handler {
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
				errorHandler(w, r, fmt.Errorf("panic recovered: %v\n%s", rec, debug.Stack()))
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// BodyLimit 限制请求体最大字节数：maxBytes <= 0 时不限制；带 Content-Length 且超限时直接返回 413，
// 其余（含 chunked）通过 http.MaxBytesReader 在读取时触发 *http.MaxBytesError 由 request.BindJSON 返回 413。
func BodyLimit(maxBytes int64) func(http.Handler) http.Handler {
	if maxBytes <= 0 {
		return func(next http.Handler) http.Handler { return next }
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength > maxBytes {
				errorHandler(w, r, apierr.ErrRequestEntityTooLarge)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			next.ServeHTTP(w, r)
		})
	}
}
