// Package handler 内存日志的管理 API（GET /api/logs、DELETE /api/logs）：
// 直接读取与清空内存环形日志缓冲，没有持久化业务逻辑，不设 service。
package handler

import (
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
	"github.com/kzw200015/danfuse/backend/internal/infra/logger"
)

// Handler 读取并清空内存日志缓冲。
type Handler struct {
	buf *logger.Buffer
}

// NewHandler 构造日志接口处理器；buf 必须非空。
func NewHandler(buf *logger.Buffer) *Handler {
	if buf == nil {
		panic("logs/handler: buffer must not be nil")
	}
	return &Handler{buf: buf}
}

// List GET /api/logs
// 返回内存中当前保存的全部日志（按时间从旧到新）、容量上限、配置级别与已淘汰条数。
func (h *Handler) List(w http.ResponseWriter, _ *http.Request) error {
	return response.OK(w, h.buf.Snapshot())
}

// Clear DELETE /api/logs
// 清空内存日志缓冲（不影响已输出到 stdout 的日志）。
func (h *Handler) Clear(w http.ResponseWriter, _ *http.Request) error {
	h.buf.Clear()
	return response.OK(w, nil)
}
