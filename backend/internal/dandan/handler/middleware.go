package handler

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/server"
)

// RequireNoToken 挂载在 /dandanplay/api/v2：仅当实时令牌为空时放行，否则按路由不存在返回 404。
// 将本次读取到的令牌快照写入请求上下文，供 requestLogger 脱敏复用，避免单次请求重复查库。
func (h *Handler) RequireNoToken(notFound http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, err := h.token(r.Context())
			if err != nil {
				_ = h.serverError(w, r, err, failed)
				return
			}
			server.SetRedactionHint(r.Context(), token)
			if token != "" {
				notFound.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireToken 挂载在 /dandanplay/{token}/api/v2：仅当实时令牌非空且与路径段常数时间比对一致时放行，否则返回 404。
// 将本次读取到的令牌快照写入请求上下文，确保即便处理期间令牌被修改或清空，请求日志仍按本请求快照正确脱敏。
func (h *Handler) RequireToken(notFound http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, err := h.token(r.Context())
			if err != nil {
				_ = h.serverError(w, r, err, failed)
				return
			}
			server.SetRedactionHint(r.Context(), token)
			if token == "" || subtle.ConstantTimeCompare([]byte(request.PathParam(r, "token")), []byte(token)) != 1 {
				notFound.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// CORS 仅作用于弹弹 API：允许浏览器插件从 Jellyfin 等源跨域调用（GET/POST/OPTIONS），
// 预检直接返回 204 并回显 Access-Control-Request-Headers，缓存 86400 秒。
func (h *Handler) CORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			w.Header().Add("Vary", "Origin")
			w.Header().Add("Vary", "Access-Control-Request-Method")
			w.Header().Add("Vary", "Access-Control-Request-Headers")
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			if reqHeaders := r.Header.Get("Access-Control-Request-Headers"); reqHeaders != "" {
				w.Header().Set("Access-Control-Allow-Headers", reqHeaders)
			}
			w.Header().Set("Access-Control-Max-Age", "86400")
			w.WriteHeader(http.StatusNoContent)
			return
		}

		w.Header().Add("Vary", "Origin")
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		next.ServeHTTP(w, r)
	})
}

// RedactPath 在配置了实时令牌时脱敏 /dandanplay/<token>/... 中的令牌段，防止访问令牌写入请求日志。
// 非 /dandanplay/ 路径零开销直接返回；已过前置中间件的请求直接复用当次请求快照；
// 未过前置中间件的 /dandanplay/* 路径按需查库；读库失败时按保守策略脱敏非 "api" 首段，防止故障期泄露令牌。
func (h *Handler) RedactPath(ctx context.Context, p string) string {
	rest, ok := strings.CutPrefix(p, Prefix+"/")
	if !ok {
		return p
	}
	seg, after, hasSlash := strings.Cut(rest, "/")
	if seg == "" {
		return p
	}

	var (
		token string
		err   error
	)
	if hint, ok := server.RedactionHint(ctx); ok {
		token, _ = hint.(string)
	} else {
		token, err = h.token(ctx)
	}
	if err != nil {
		if seg == "api" {
			return p
		}
		if hasSlash {
			return Prefix + "/{token}/" + after
		}
		return Prefix + "/{token}"
	}
	if token == "" || (seg == "api" && token != "api") {
		return p
	}
	if hasSlash {
		return Prefix + "/{token}/" + after
	}
	return Prefix + "/{token}"
}
