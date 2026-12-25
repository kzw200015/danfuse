package handler

import (
	"crypto/subtle"
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
)

// RequireNoToken 挂载在 /dandanplay/api/v2：仅当实时令牌为空时放行，否则按路由不存在返回 404。
func (h *Handler) RequireNoToken(notFound http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if h.token() != "" {
				notFound.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireToken 挂载在 /dandanplay/{token}/api/v2：仅当实时令牌非空且与路径段常数时间比对一致时放行，否则返回 404。
func (h *Handler) RequireToken(notFound http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := h.token()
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
