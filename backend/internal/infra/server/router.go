package server

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// RegisterFunc 向路由器注册业务路由，并通过 s 使用绑定到当前 Server logger 的 Handle / Middleware / BodyLimit / Error / NotFound；
// 为 nil 时不注册任何业务路由。
type RegisterFunc func(r chi.Router, s *Server)

// Mount 描述一组按前缀挂载的后端路由（例如 /api）；Prefix 为空时直接挂载到根路由器。
type Mount struct {
	Prefix   string
	Register RegisterFunc
}

// HandlerFunc 返回 error 的业务处理函数，通过 (*Server).Handle 适配为标准 http.HandlerFunc 并走全局错误出口。
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// MiddlewareFunc 返回 error 的中间件处理函数，通过 (*Server).Middleware 适配为标准 HTTP 中间件并走全局错误出口。
type MiddlewareFunc func(w http.ResponseWriter, r *http.Request, next http.Handler) error

// Handle 把返回 error 的 HandlerFunc 适配为标准 http.HandlerFunc，出错时交给当前 Server 的全局错误处理器。
func (s *Server) Handle(fn HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := fn(w, r); err != nil {
			s.Error(w, r, err)
		}
	}
}

// Middleware 把返回 error 的 MiddlewareFunc 适配为标准 HTTP 中间件，出错时交给当前 Server 的全局错误处理器。
func (s *Server) Middleware(fn MiddlewareFunc) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := fn(w, r, next); err != nil {
				s.Error(w, r, err)
			}
		})
	}
}
