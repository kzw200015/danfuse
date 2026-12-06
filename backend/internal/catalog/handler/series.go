package handler

import (
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
)

// ListSeries GET /api/series
// 全部剧，不分页，每项带海报的图片 ID、季数、集数与绑定统计。
func (h *Handler) ListSeries(w http.ResponseWriter, r *http.Request) error {
	series, err := h.svc.ListSeries(r.Context())
	if err != nil {
		return err
	}
	return response.OK(w, series)
}

// GetSeries GET /api/series/{id}
// 一部剧的完整子树：季 → 季绑定、集 → 绑定。
func (h *Handler) GetSeries(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "剧 ID 不合法")
	if err != nil {
		return err
	}
	series, err := h.svc.GetSeries(r.Context(), id)
	if err != nil {
		return err
	}
	return response.OK(w, series)
}

// GetImage GET /api/images/{id}
// 统一响应约定的例外：成功时直接返回原始字节和 content-type；出错时照常 return error，由全局 errorHandler 输出统一结构。
// 海报内容变了会换成新的图片 ID，同一个 ID 的内容不会变，所以可以永久缓存。
func (h *Handler) GetImage(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "图片 ID 不合法")
	if err != nil {
		return err
	}
	img, err := h.svc.GetImage(r.Context(), id)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", img.ContentType)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.WriteHeader(http.StatusOK)
	_, err = w.Write(img.Data)
	return err
}

// DeleteSeries DELETE /api/series/{id}
// 它的季、集、季绑定、绑定、弹幕和海报一起删除。
func (h *Handler) DeleteSeries(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "剧 ID 不合法")
	if err != nil {
		return err
	}
	if err := h.svc.DeleteSeries(r.Context(), id); err != nil {
		return err
	}
	return response.OK(w, nil)
}

// DeleteSeason DELETE /api/seasons/{id}
// 它的集、季绑定、绑定和弹幕一起删除。
func (h *Handler) DeleteSeason(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "季 ID 不合法")
	if err != nil {
		return err
	}
	if err := h.svc.DeleteSeason(r.Context(), id); err != nil {
		return err
	}
	return response.OK(w, nil)
}

// DeleteEpisode DELETE /api/episodes/{id}
// 它的绑定和弹幕一起删除。
func (h *Handler) DeleteEpisode(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "集 ID 不合法")
	if err != nil {
		return err
	}
	if err := h.svc.DeleteEpisode(r.Context(), id); err != nil {
		return err
	}
	return response.OK(w, nil)
}
