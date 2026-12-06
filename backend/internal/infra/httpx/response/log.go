package response

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/kzw200015/danfuse/backend/internal/infra/logger"
)

// LogServerError 按 error 级别记录一次服务端错误（5xx）：方法、路由和完整的错误链，request_id 由日志 handler 从 ctx 取。
// 全局错误处理器写 5xx 响应时调用；自己写 5xx 响应、不经过它的 handler 也要调用。
// 路由是注册时的路径模式（如 /api/series/{id}），不记录请求的实际 URL，资源 ID 等细节由错误链携带。
// 请求的 ctx 已经取消（客户端断开，例如关掉了还在等响应的页面）时，错误多半就是取消本身，响应也发不出去，
// 不算服务端故障：改记 info 级别的 "request canceled"，字段相同。
func LogServerError(r *http.Request, err error) {
	ctx := r.Context()
	level, msg := slog.LevelError, "request failed"
	if ctx.Err() != nil {
		level, msg = slog.LevelInfo, "request canceled"
	}
	var route string
	if rctx := chi.RouteContext(ctx); rctx != nil {
		route = rctx.RoutePattern()
	}
	logger.FromContext(ctx).Log(ctx, level, msg,
		"method", r.Method,
		"route", route,
		"error", err,
	)
}
