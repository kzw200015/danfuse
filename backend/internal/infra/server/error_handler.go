package server

import (
	"errors"
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
)

// statusResponseWriter 追踪响应是否已提交（status != 0）及最终状态码，并实现 Unwrap 兼容 http.ResponseController。
type statusResponseWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusResponseWriter) WriteHeader(code int) {
	if w.status != 0 {
		return
	}
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusResponseWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func unwrapStatusWriter(w http.ResponseWriter) *statusResponseWriter {
	for w != nil {
		if sw, ok := w.(*statusResponseWriter); ok {
			return sw
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return nil
		}
		w = u.Unwrap()
	}
	return nil
}

// Error 全局错误处理：把任意 error 转换为统一响应结构，5xx 用 s.logger 记 error 日志，4xx 不记录。
//   - *apierr.Error：按其 HTTP 状态码与业务码返回
//   - 其他错误：500 + CodeFail，不向客户端暴露细节（细节只进日志）
//
// 响应头已经输出（例如边读边写的流式响应中途出错）时响应改不成错误了：5xx 照常记日志，再中止连接（http.ErrAbortHandler，
// net/http 不记录它），客户端把这次请求标为失败，而不是收下一份看着正常、实际不完整的响应体。
// 业务 handler 与中间件通常经 Handle / Middleware 返回 error，标准 http.Handler 中间件也可直接调用本方法走统一错误出口。
func (s *Server) Error(w http.ResponseWriter, r *http.Request, err error) {
	appErr := toAppError(err)
	if appErr.HTTPStatus >= http.StatusInternalServerError {
		response.LogServerError(s.logger, r, err)
	}
	if sw := unwrapStatusWriter(w); sw != nil && sw.status != 0 {
		panic(http.ErrAbortHandler)
	}

	var writeErr error
	if r.Method == http.MethodHead {
		w.WriteHeader(appErr.HTTPStatus)
	} else {
		writeErr = response.Fail(w, appErr)
	}
	if writeErr != nil {
		s.logger.ErrorContext(r.Context(), "write error response failed", "error", writeErr)
	}
}

func toAppError(err error) *apierr.Error {
	if appErr, ok := errors.AsType[*apierr.Error](err); ok {
		return appErr
	}
	return apierr.ErrInternal
}

// NotFound 按全局统一错误格式返回 404 响应（HEAD 仅写状态码）。
func (s *Server) NotFound(w http.ResponseWriter, r *http.Request) {
	s.Error(w, r, apierr.ErrNotFound)
}
