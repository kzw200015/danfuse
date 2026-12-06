package handler

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
)

// CheckToken 弹弹 API 路径里的 token 不对时按路由不存在处理（交由 notFound 写出 404）。
// 常数时间比较，不从响应时间泄露 token。
func (h *Handler) CheckToken(notFound http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(request.PathParam(r, "token")), []byte(h.cfg.Token)) != 1 {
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

// RedactPath 在配置了 token 时脱敏 /dandanplay/<token>/... 中的 token 段，防止访问令牌写入请求日志。
func (h *Handler) RedactPath(p string) string {
	if h.cfg.Token == "" {
		return p
	}
	rest, ok := strings.CutPrefix(p, Prefix+"/")
	if !ok {
		return p
	}
	seg, after, hasSlash := strings.Cut(rest, "/")
	if seg == "" || (seg == "api" && h.cfg.Token != "api") {
		return p
	}
	if hasSlash {
		return Prefix + "/{token}/" + after
	}
	return Prefix + "/{token}"
}
