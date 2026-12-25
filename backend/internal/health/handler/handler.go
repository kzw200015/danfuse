// Package handler 健康检查：k8s 的存活、就绪探针。
package handler

import (
	"log/slog"
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/health/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
)

// Handler 健康检查入口，不经过业务鉴权。
type Handler struct {
	svc    *service.Service
	logger *slog.Logger
}

// NewHandler 只组装对象。logger 必须非 nil。
func NewHandler(svc *service.Service, logger *slog.Logger) *Handler {
	if logger == nil {
		panic("health: nil logger")
	}
	return &Handler{svc: svc, logger: logger}
}

// Livez GET /api/livez：k8s 的存活探针。进程能处理请求就算存活，不检查数据库等依赖：
// 依赖故障时重启进程无济于事，只会让所有实例一起重启。
func (h *Handler) Livez(w http.ResponseWriter, _ *http.Request) error {
	return response.Text(w, http.StatusOK, "ok")
}

// Readyz GET /api/readyz：k8s 的就绪探针。能连上数据库才接收流量；不通时返回 503，k8s 把实例从 Service 的端点里摘掉，
// 恢复后自动加回。探针只看状态码，响应是纯文本，不用统一的 {code, message, data}。
func (h *Handler) Readyz(w http.ResponseWriter, r *http.Request) error {
	if err := h.svc.Check(r.Context()); err != nil {
		response.LogServerError(h.logger, r, err)
		return response.Text(w, http.StatusServiceUnavailable, "database unavailable")
	}
	return response.Text(w, http.StatusOK, "ok")
}
