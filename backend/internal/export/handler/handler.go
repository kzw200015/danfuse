// Package handler 导出的管理 API：显式解析路径参数、调用 service，把导出的文件直接作为响应体下载。
// 成功时不走统一响应，出错时（写出响应头之前）照常 return error，由全局 errorHandler 输出统一结构。
package handler

import (
	"net/http"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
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

func parseExportOptions(r *http.Request) (service.Options, error) {
	q := r.URL.Query()
	var opts service.Options
	if raw := strings.TrimSpace(q.Get("merged")); raw != "" {
		switch strings.ToLower(raw) {
		case "true", "1":
			opts.Merged = true
		case "false", "0":
			opts.Merged = false
		default:
			return service.Options{}, request.InvalidParam("merged 参数不合法")
		}
	}
	if raw := strings.TrimSpace(q.Get("chConvert")); raw != "" {
		mode, ok := chconvert.ParseQuery(raw)
		if !ok {
			return service.Options{}, request.InvalidParam("chConvert 参数只能为 0、1 或 2")
		}
		opts.ChConvert = &mode
	}
	return opts, nil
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

// ExportEpisode GET /api/episodes/{id}/export[?merged=true&chConvert=0|1|2]
// 导出一集的弹幕：默认 application/zip（平铺各绑定 XML）；merged=true 时返回单份合并后的 application/xml。
// 集不存在、这一集没有可导出的弹幕时 404。
func (h *Handler) ExportEpisode(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "集 ID 不合法")
	if err != nil {
		return err
	}
	opts, err := parseExportOptions(r)
	if err != nil {
		return err
	}
	contentType := "application/zip"
	if opts.Merged {
		contentType = "application/xml"
	}
	return h.svc.ExportEpisode(r.Context(), id, opts, open(w, contentType))
}

// ExportSeason GET /api/seasons/{id}/export[?merged=true&chConvert=0|1|2]
// 导出一季的弹幕：application/zip；默认每集子目录放各绑定 XML，merged=true 时每集单份 S01E03.xml。
// 季不存在、这一季没有可导出的弹幕时 404。
func (h *Handler) ExportSeason(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "季 ID 不合法")
	if err != nil {
		return err
	}
	opts, err := parseExportOptions(r)
	if err != nil {
		return err
	}
	return h.svc.ExportSeason(r.Context(), id, opts, open(w, "application/zip"))
}
