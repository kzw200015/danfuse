// Package handler 导出的管理 API：显式解析路径参数、调用 service，把导出的文件直接作为响应体下载。
// 成功时不走统一响应，出错时（写出响应头之前）照常 return error，由全局 errorHandler 输出统一结构。
package handler

import (
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/export/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
)

// Handler 导出的管理 API，导出的响应头在 download.go。
type Handler struct {
	svc *service.Service
}

func NewHandler(svc *service.Service) *Handler {
	return &Handler{svc: svc}
}

// ExportBinding GET /api/bindings/{id}/export
// 导出一个绑定的弹幕：application/xml，文件名为 <绑定标题>.xml。绑定不存在时 404。
func (h *Handler) ExportBinding(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "绑定 ID 不合法")
	if err != nil {
		return err
	}
	return h.svc.ExportBinding(r.Context(), id, open(w, "application/xml"))
}

// ExportEpisode GET /api/episodes/{id}/export
// 导出一集的弹幕：application/zip，文件名为 <剧名> S01E03.zip（电影为 <片名>.zip），里面平铺各绑定的 <绑定标题>.xml。
// 集不存在、这一集没有可导出的弹幕时 404。
func (h *Handler) ExportEpisode(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "集 ID 不合法")
	if err != nil {
		return err
	}
	return h.svc.ExportEpisode(r.Context(), id, open(w, "application/zip"))
}

// ExportSeason GET /api/seasons/{id}/export
// 导出一季的弹幕：application/zip，文件名为 <剧名> S01.zip，里面是 <剧名> S01/S01E03/<绑定标题>.xml。
// 季不存在、这一季没有可导出的弹幕时 404。zip 边读边写，写出响应头之后出错时中止连接（见 open）。
func (h *Handler) ExportSeason(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "季 ID 不合法")
	if err != nil {
		return err
	}
	return h.svc.ExportSeason(r.Context(), id, open(w, "application/zip"))
}
