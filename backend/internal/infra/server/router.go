package server

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// RegisterFunc 向路由器注册业务路由，并通过 s 使用绑定到当前 Server logger 的 Handle / BodyLimit / NotFound；
// 为 nil 时不注册任何业务路由。
type RegisterFunc func(r chi.Router, s *Server)

// Mount 描述一组按前缀挂载的后端路由（例如 /api）；Prefix 为空时直接挂载到根路由器。
type Mount struct {
	Prefix   string
	Register RegisterFunc
}

// HandlerFunc 返回 error 的业务处理函数，通过 (*Server).Handle 适配为标准 http.HandlerFunc 并走全局错误出口。
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// Handle 把返回 error 的 HandlerFunc 适配为标准 http.HandlerFunc，出错时交给当前 Server 的全局错误处理器。
func (s *Server) Handle(fn HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := fn(w, r); err != nil {
			s.errorHandler(w, r, err)
		}
	}
}
